package store

import (
	"database/sql"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/writeback"
)

// TestThrowFactsMergeIntoEventDetail pins the read contract of the interpreted throw facts: a
// grenade_throw row's detail carries the throw_facts values (strength, dir, speed) beside its raw
// import keys, a throw with no facts row keeps its stored detail, and an absent fact (a NULL
// column) is an absent key, never a null.
func TestThrowFactsMergeIntoEventDetail(t *testing.T) {
	s := openMem(t)
	id, err := s.CreateMatchRow("/d/throwfacts.dem", "sha-throw-facts", 9)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	em := &models.ExtractedMatch{
		Players: []models.Player{{SteamID: "100", Name: "alice", Side: "ct"}},
		Events: []models.Event{
			{Tick: 100, Round: 1, Kind: models.EventGrenadeThrow, Attacker: "100", Weapon: "Flashbang",
				DetailJSON: `{"thrower":"alice","throwStrengthRaw":1,"pos":[1,2,3],"ang":[0,90],"snapTick":100}`},
			{Tick: 200, Round: 1, Kind: models.EventGrenadeThrow, Attacker: "100", Weapon: "Flashbang",
				DetailJSON: `{"thrower":"alice","pos":[4,5,6],"ang":[0,0],"snapTick":200}`},
			{Tick: 300, Round: 1, Kind: models.EventKill, Attacker: "100", Weapon: "ak47", DetailJSON: `{"entity":0}`},
		},
	}
	if err := s.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	raws, err := s.ThrowRaws(id)
	if err != nil {
		t.Fatalf("ThrowRaws: %v", err)
	}
	if len(raws) != 2 {
		t.Fatalf("ThrowRaws = %d rows; want the 2 grenade_throw rows", len(raws))
	}
	speed := 128.0
	if err := s.runOpSync(writeback.Op{Tenant: "test", Class: writeback.ClassDerived, Writes: append([]string{"throw_facts"}, metricMarkTables...), Apply: func(tx *sql.Tx, _ any) error {
		return ReplaceThrowFactsTx(tx, id, []ThrowFact{{Seq: raws[0].Seq, Strength: "left", Dir: "fl", Speed: &speed}})
	}}); err != nil {
		t.Fatalf("ReplaceThrowFactsTx: %v", err)
	}

	merged, err := s.EventDetailJSON(eventIDAt(t, s, id, raws[0].Seq))
	if err != nil {
		t.Fatalf("EventDetailJSON: %v", err)
	}
	var d map[string]any
	if err := json.Unmarshal([]byte(merged), &d); err != nil {
		t.Fatalf("merged detail is not JSON: %v", err)
	}
	want := map[string]any{"thrower": "alice", "throwStrengthRaw": 1.0, "pos": []any{1.0, 2.0, 3.0},
		"ang": []any{0.0, 90.0}, "snapTick": 100.0, "strength": "left", "dir": "fl", "speed": 128.0}
	if !reflect.DeepEqual(d, want) {
		t.Errorf("merged detail = %v; want %v", d, want)
	}

	ev, err := eventDetail(s, eventIDAt(t, s, id, raws[0].Seq))
	if err != nil || ev == nil {
		t.Fatalf("GetEvent: %v", err)
	}
	if ev.DetailJSON != merged {
		t.Errorf("GetEvent detail = %q; want the merged %q", ev.DetailJSON, merged)
	}

	// The second throw has no facts row: its stored detail reads unchanged.
	plain, err := s.EventDetailJSON(eventIDAt(t, s, id, raws[1].Seq))
	if err != nil {
		t.Fatalf("EventDetailJSON: %v", err)
	}
	if plain != raws[1].DetailJSON {
		t.Errorf("throw without facts = %q; want its stored %q", plain, raws[1].DetailJSON)
	}

	// A NULL fact column is an absent key: the row's dir and speed stay out of the detail.
	if err := s.runOpSync(writeback.Op{Tenant: "test", Class: writeback.ClassDerived, Writes: append([]string{"throw_facts"}, metricMarkTables...), Apply: func(tx *sql.Tx, _ any) error {
		return ReplaceThrowFactsTx(tx, id, []ThrowFact{{Seq: raws[0].Seq, Strength: "middle"}})
	}}); err != nil {
		t.Fatalf("ReplaceThrowFactsTx: %v", err)
	}
	merged, err = s.EventDetailJSON(eventIDAt(t, s, id, raws[0].Seq))
	if err != nil {
		t.Fatalf("EventDetailJSON: %v", err)
	}
	d = map[string]any{}
	if err := json.Unmarshal([]byte(merged), &d); err != nil {
		t.Fatalf("merged detail is not JSON: %v", err)
	}
	if d["strength"] != "middle" {
		t.Errorf("strength = %v; want middle", d["strength"])
	}
	for _, k := range []string{"dir", "speed"} {
		if _, has := d[k]; has {
			t.Errorf("%s present for an absent fact: %v", k, d)
		}
	}

	// A kill row is never merged: its detail is its own.
	var killID int64
	if err := s.db.QueryRow(`SELECT id FROM events WHERE match_id = ? AND kind = ?`, id, models.EventKill).Scan(&killID); err != nil {
		t.Fatalf("kill row: %v", err)
	}
	kill, err := s.EventDetailJSON(killID)
	if err != nil {
		t.Fatalf("EventDetailJSON: %v", err)
	}
	if kill != `{"entity":0}` {
		t.Errorf("kill detail = %q; want its stored payload", kill)
	}
}

// eventIDAt finds one event row's id by its seq in a match.
func eventIDAt(t *testing.T, s *Store, matchID, seq int64) int64 {
	t.Helper()
	var id int64
	if err := s.db.QueryRow(`SELECT id FROM events WHERE match_id = ? AND seq = ?`, matchID, seq).Scan(&id); err != nil {
		t.Fatalf("event seq %d: %v", seq, err)
	}
	return id
}
