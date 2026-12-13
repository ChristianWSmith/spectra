package integration_test

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/library"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/sidecar"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// TestGoldenReplayRowsEqualDatabase pins the replay row stream (rows.json)
// to the store reads Replay used before it: on every golden demo, the rows
// written to disk, decoded, deep-equal the store's GetEvents for
// sidecar.ReplayRowKinds projected to the fields Replay reads, compared by seq
// and in the store's order. The read happens after SaveExtracted and before any
// analysis, so the kill-credit fields are absent and are not in the stream.
// weapon_drop rows (death_drops, analysis) never appear in it.
func TestGoldenReplayRowsEqualDatabase(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping golden-demo parse in -short mode")
	}
	files, err := filepath.Glob("../../../golden/*.dem.zst")
	if err != nil {
		t.Fatalf("glob golden demos: %v", err)
	}
	if len(files) == 0 {
		t.Skip("no golden demos present")
	}
	for _, path := range files {
		name := filepath.Base(path)
		if skip, reason := shouldSkip(path); skip {
			t.Logf("%s: %s", name, reason)
			continue
		}
		m := parseGoldenDemo(t, path)
		dbDir := t.TempDir()
		st, err := store.Open(filepath.Join(dbDir, "replayrows.db"))
		if err != nil {
			t.Fatalf("open store: %v", err)
		}
		id, err := st.CreateMatchRow(path, "sha-"+name, 0)
		if err != nil {
			t.Fatalf("CreateMatchRow: %v", err)
		}
		if err := st.SaveExtracted(id, m); err != nil {
			t.Fatalf("%s: SaveExtracted: %v", name, err)
		}

		got, err := library.ReplayRows(st, id)
		if err != nil {
			t.Fatalf("%s: ReplayRows: %v", name, err)
		}
		if err := sidecar.WriteRows(dbDir, got); err != nil {
			t.Fatalf("%s: WriteRows: %v", name, err)
		}
		raw, err := sidecar.ReadRows(dbDir)
		if err != nil {
			t.Fatalf("%s: ReadRows: %v", name, err)
		}
		decoded, err := sidecar.DecodeRows(raw)
		if err != nil {
			t.Fatalf("%s: DecodeRows: %v", name, err)
		}
		t.Logf("%s: %d rows, rows.json %d bytes", name, len(decoded), len(raw))

		want := oracleRows(t, st, id)
		if len(decoded) == 0 && len(want) == 0 {
			_ = st.Close()
			continue
		}
		if !reflect.DeepEqual(decoded, want) {
			t.Errorf("%s: rows.json differs from the store reads (got %d, want %d rows)", name, len(decoded), len(want))
		}
		_ = st.Close()
	}
}

// oracleRows reads the store the way Replay did (GetEvents over the stream's
// kinds, every page) and projects each row to the fields rows.json carries.
// The grenade entity is read from the detail payload with the frontend's rule.
func oracleRows(t *testing.T, st *store.Store, matchID int64) []sidecar.RowFact {
	t.Helper()
	events, err := st.GetEvents(models.EventFilter{MatchID: matchID, Kinds: sidecar.ReplayRowKinds, Limit: store.MaxEventLimit})
	if err != nil {
		t.Fatalf("GetEvents: %v", err)
	}
	var out []sidecar.RowFact
	var lastSeq int
	for _, e := range events {
		if e.Kind == "weapon_drop" {
			t.Errorf("GetEvents returned a weapon_drop row (seq %d): death drops must stay out of rows.json", e.Seq)
		}
		if e.Seq < lastSeq {
			t.Errorf("GetEvents order: seq %d after %d", e.Seq, lastSeq)
		}
		lastSeq = e.Seq
		f := sidecar.RowFact{
			Seq: e.Seq, Tick: e.Tick, Round: e.Round, Kind: e.Kind,
			Attacker: e.Attacker, AttackerName: e.AttackerName, Victim: e.Victim, VictimName: e.VictimName,
			Assister: e.Assister, AssisterName: e.AssisterName, Weapon: e.Weapon,
			Headshot: e.Headshot, Wallbang: e.Wallbang, Noscope: e.Noscope,
			AttackerInAir: e.AttackerInAir, PostMatch: e.PostMatch,
			Distance: e.Distance, Hitgroup: e.Hitgroup, Dmg: e.Dmg, Site: e.Site,
			PosX: e.PosX, PosY: e.PosY, PosZ: e.PosZ,
			AttackerPosX: e.AttackerPosX, AttackerPosY: e.AttackerPosY, AttackerPosZ: e.AttackerPosZ,
		}
		if e.Kind == "grenade" || e.Kind == "grenade_throw" || e.Kind == "grenade_bounce" {
			dets, err := st.GetEventDetails([]int64{e.ID})
			if err != nil {
				t.Fatalf("GetEventDetails: %v", err)
			}
			if len(dets) == 1 {
				f.Entity = oracleEntity(dets[0].DetailJSON)
			}
		}
		out = append(out, f)
	}
	return out
}

// oracleEntity is world.js grenadeEntity: Number(entity), kept when positive.
func oracleEntity(detail string) *int {
	var p map[string]any
	if detail == "" || json.Unmarshal([]byte(detail), &p) != nil {
		return nil
	}
	n, ok := p["entity"].(float64)
	if !ok || !(n > 0) {
		return nil
	}
	e := int(n)
	return &e
}
