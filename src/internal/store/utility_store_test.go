package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/writeback"
)

// seedThrow inserts one grenade_throw event (the throw a pin snapshots) with its zone and facing.
func seedThrow(t *testing.T, s *Store, matchID, seq int64, tick int, attacker, weapon string) {
	t.Helper()
	const detail = `{"pos":[100,200,30],"ang":[-5,90]}`
	if _, err := s.db.Exec(`INSERT INTO events (match_id, seq, tick, observed_round, round, kind, attacker, weapon, detail_json)
		VALUES (?, ?, ?, 1, 1, ?, ?, ?, ?)`, matchID, seq, tick, models.EventGrenadeThrow, attacker, weapon, detail); err != nil {
		t.Fatalf("seed throw: %v", err)
	}
	if _, err := s.db.Exec(`INSERT INTO event_zones (match_id, src, seq, role, zone) VALUES (?, 'event', ?, 'throw', 'A Site')`,
		matchID, seq); err != nil {
		t.Fatalf("seed throw zone: %v", err)
	}
	if _, err := s.db.Exec(`INSERT OR IGNORE INTO players (match_id, steam_id, name) VALUES (?, ?, 'Alice')`, matchID, attacker); err != nil {
		t.Fatalf("seed thrower: %v", err)
	}
}

// seedDetonation inserts the utility_events row a throw pairs with (damage, blind and affected).
func seedDetonation(t *testing.T, s *Store, matchID int64, throwTick int, thrower, kind string) {
	t.Helper()
	if _, err := s.db.Exec(`INSERT INTO utility_events (match_id, seq, tick, throw_tick, round, thrower, kind, damage, flash_ms, affected)
		VALUES (?, 1, ?, ?, 1, ?, ?, 42, 1500, '["76561198000000002"]')`, matchID, throwTick+100, throwTick, thrower, kind); err != nil {
		t.Fatalf("seed detonation: %v", err)
	}
}

const testThrower = "76561198000000001"

func settle(t *testing.T, s *Store) {
	t.Helper()
	if err := s.Fence(context.Background(), writeback.AllTables); err != nil {
		t.Fatalf("settle: %v", err)
	}
}

func TestPinUtilityRoundTripJoinsDetonation(t *testing.T) {
	s := openMem(t)
	id := seedMapMatch(t, s, "pin-a", "de_mirage", 20, "ready")
	seedThrow(t, s, id, 7, 500, testThrower, "Smoke Grenade")

	if err := s.PinUtility(id, 500, testThrower, "smoke"); err != nil {
		t.Fatalf("PinUtility: %v", err)
	}
	rows, err := s.ListUtilityPins("smoke")
	if err != nil {
		t.Fatalf("ListUtilityPins: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("pins = %d, want 1", len(rows))
	}
	r := rows[0]
	if r.MatchID != id || r.ThrowSeq != 7 || r.ThrowTick != 500 || r.Kind != "smoke" || r.Map != "de_mirage" ||
		r.Round != 1 || r.Zone != "A Site" || r.ThrowerName != "Alice" {
		t.Errorf("snapshot = %+v", r)
	}
	if len(r.Pos) != 3 || r.Pos[0] != 100 || len(r.Ang) != 2 || r.Ang[1] != 90 {
		t.Errorf("pos/ang = %v / %v", r.Pos, r.Ang)
	}
	if r.State != models.UtilityPinCurrent || r.Damage != nil {
		t.Errorf("state = %q damage = %v, want current with no detonation yet", r.State, r.Damage)
	}

	seedDetonation(t, s, id, 500, testThrower, "smoke")
	rows, err = s.ListUtilityPins("smoke")
	if err != nil {
		t.Fatalf("ListUtilityPins: %v", err)
	}
	if rows[0].Damage == nil || *rows[0].Damage != 42 || rows[0].FlashMs == nil || *rows[0].FlashMs != 1500 ||
		rows[0].Affected == nil || *rows[0].Affected != `["76561198000000002"]` {
		t.Errorf("live join = %+v", rows[0])
	}
}

func TestPinUtilityDuplicateRefused(t *testing.T) {
	s := openMem(t)
	id := seedMapMatch(t, s, "pin-dup", "de_dust2", 16, "ready")
	seedThrow(t, s, id, 3, 900, testThrower, "Flashbang")
	if err := s.PinUtility(id, 900, testThrower, "flash"); err != nil {
		t.Fatalf("first pin: %v", err)
	}
	if err := s.PinUtility(id, 900, testThrower, "flash"); err == nil {
		t.Fatal("second pin of the same throw: want a duplicate refusal")
	}
	settle(t, s)
	rows, _ := s.ListUtilityPins("")
	if len(rows) != 1 {
		t.Errorf("pins after duplicate = %d, want 1", len(rows))
	}
}

func TestPinUtilityRefusesStaleTriple(t *testing.T) {
	s := openMem(t)
	id := seedMapMatch(t, s, "pin-stale-in", "de_inferno", 16, "ready")
	seedThrow(t, s, id, 4, 700, testThrower, "HE Grenade")
	cases := []struct {
		name    string
		tick    int
		thrower string
		kind    string
	}{
		{"tick moved", 701, testThrower, "he"},
		{"thrower changed", 700, "76561198000000009", "he"},
		{"kind changed", 700, testThrower, "smoke"},
	}
	for _, c := range cases {
		if err := s.PinUtility(id, c.tick, c.thrower, c.kind); err == nil {
			t.Errorf("%s: want a stale refusal", c.name)
		}
	}
	if err := s.PinUtility(id, 700, testThrower, "he"); err != nil {
		t.Errorf("the listed triple still names the throw: %v", err)
	}
	settle(t, s)
	rows, _ := s.ListUtilityPins("")
	if len(rows) != 1 || rows[0].ThrowTick != 700 {
		t.Errorf("stored pins = %+v, want only the listed triple (tick 700)", rows)
	}
}

func TestUtilityPinStaleAfterReprocess(t *testing.T) {
	s := openMem(t)
	id := seedMapMatch(t, s, "pin-reproc", "de_mirage", 16, "ready")
	seedThrow(t, s, id, 5, 300, testThrower, "Molotov")
	if err := s.PinUtility(id, 300, testThrower, "molotov"); err != nil {
		t.Fatalf("PinUtility: %v", err)
	}
	seedDetonation(t, s, id, 300, testThrower, "molotov")
	// A reprocess re-numbers the throw: the event at the pinned seq now carries another tick.
	if _, err := s.db.Exec(`UPDATE events SET tick = 350 WHERE match_id = ? AND seq = 5`, id); err != nil {
		t.Fatalf("reprocess seed: %v", err)
	}
	rows, err := s.ListUtilityPins("fire")
	if err != nil {
		t.Fatalf("ListUtilityPins: %v", err)
	}
	if len(rows) != 1 || rows[0].State != models.UtilityPinStale || rows[0].Damage != nil {
		t.Errorf("stale pin = %+v, want state stale with no live join", rows)
	}
}

func TestUtilityPinSurvivesDeleteMatch(t *testing.T) {
	s := openMem(t)
	id := seedMapMatch(t, s, "pin-del", "de_nuke", 16, "ready")
	seedThrow(t, s, id, 6, 800, testThrower, "Decoy Grenade")
	seedDetonation(t, s, id, 800, testThrower, "decoy")
	if err := s.PinUtility(id, 800, testThrower, "decoy"); err != nil {
		t.Fatalf("PinUtility: %v", err)
	}
	if err := s.DeleteMatchData(id); err != nil {
		t.Fatalf("DeleteMatchData: %v", err)
	}
	rows, err := s.ListUtilityPins("decoy")
	if err != nil {
		t.Fatalf("ListUtilityPins: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("pins after match delete = %d, want 1", len(rows))
	}
	if rows[0].State != models.UtilityPinMissing || rows[0].Map != "de_nuke" || rows[0].Damage != nil {
		t.Errorf("orphaned pin = %+v, want state missing, snapshot kept, live values dashed", rows[0])
	}
}

func TestUnpinUtility(t *testing.T) {
	s := openMem(t)
	id := seedMapMatch(t, s, "pin-unpin", "de_ancient", 16, "ready")
	seedThrow(t, s, id, 8, 1200, testThrower, "Incendiary Grenade")
	if err := s.PinUtility(id, 1200, testThrower, "molotov"); err != nil {
		t.Fatalf("PinUtility: %v", err)
	}
	if rows, _ := s.ListUtilityPins("fire"); len(rows) != 1 {
		t.Fatalf("fire tab before unpin = %d, want 1", len(rows))
	}
	if err := s.UnpinUtility(id, 1200, testThrower, "molotov"); err != nil {
		t.Fatalf("UnpinUtility: %v", err)
	}
	if rows, _ := s.ListUtilityPins(""); len(rows) != 0 {
		t.Errorf("pins after unpin = %d, want 0", len(rows))
	}
	if err := s.UnpinUtility(id, 1200, testThrower, "molotov"); !errors.Is(err, ErrNotFound) {
		t.Errorf("second unpin = %v, want ErrNotFound", err)
	}
}

func TestListUtilityPinsEmptyAndKindTabs(t *testing.T) {
	s := openMem(t)
	for _, k := range []string{"", "flash", "smoke", "he", "fire", "decoy"} {
		rows, err := s.ListUtilityPins(k)
		if err != nil || rows == nil || len(rows) != 0 {
			t.Errorf("empty library, kind %q: rows=%v err=%v, want an empty non-nil list", k, rows, err)
		}
	}
	if _, err := s.ListUtilityPins("grenade"); err == nil {
		t.Error("an unknown kind tab: want an error")
	}
}

// TestListUtilityPinsCarriesDetonationTick: a current pin reads its detonation's tick (the
// replay window's end) only once the throw has detonated; before that DetTick is nil.
func TestListUtilityPinsCarriesDetonationTick(t *testing.T) {
	s := openMem(t)
	id := seedMapMatch(t, s, "pin-dettick", "de_mirage", 20, "ready")
	seedThrow(t, s, id, 9, 700, testThrower, "Flashbang")
	if err := s.PinUtility(id, 700, testThrower, "flash"); err != nil {
		t.Fatalf("PinUtility: %v", err)
	}
	rows, err := s.ListUtilityPins("flash")
	if err != nil || len(rows) != 1 {
		t.Fatalf("ListUtilityPins: rows=%d err=%v", len(rows), err)
	}
	if rows[0].DetTick != nil {
		t.Errorf("DetTick before the detonation = %d, want nil", *rows[0].DetTick)
	}
	seedDetonation(t, s, id, 700, testThrower, "flash")
	rows, err = s.ListUtilityPins("flash")
	if err != nil || len(rows) != 1 {
		t.Fatalf("ListUtilityPins: rows=%d err=%v", len(rows), err)
	}
	if rows[0].DetTick == nil || *rows[0].DetTick != 800 {
		t.Errorf("DetTick = %v, want 800 (the seeded detonation tick)", rows[0].DetTick)
	}
}

// seedDecoyActivation inserts the decoy_activated row (the decoy's rest) for one thrower and round.
func seedDecoyActivation(t *testing.T, s *Store, matchID, seq int64, tick, round int, thrower string) {
	t.Helper()
	if _, err := s.db.Exec(`INSERT INTO events (match_id, seq, tick, observed_round, round, kind, attacker, weapon, detail_json)
		VALUES (?, ?, ?, ?, ?, ?, ?, 'Decoy Grenade', '{}')`, matchID, seq, tick, round, round, models.EventDecoyActivated, thrower); err != nil {
		t.Fatalf("seed decoy activation: %v", err)
	}
}

// tickStr renders an optional tick for a failure message.
func tickStr(p *int) string {
	if p == nil {
		return "nil"
	}
	return fmt.Sprint(*p)
}

// TestListUtilityPinsDecoyDetonationIsRest: a decoy pin's detonation tick is the decoy_activated
// row at or after the throw (the rest), not the explosion in utility_events; an earlier activation
// and another round's are ignored.
func TestListUtilityPinsDecoyDetonationIsRest(t *testing.T) {
	s := openMem(t)
	id := seedMapMatch(t, s, "pin-decoy-rest", "de_mirage", 20, "ready")
	seedThrow(t, s, id, 11, 900, testThrower, "Decoy Grenade")
	seedDecoyActivation(t, s, id, 40, 850, 1, testThrower)
	seedDecoyActivation(t, s, id, 41, 950, 1, testThrower)
	seedDecoyActivation(t, s, id, 42, 920, 2, testThrower)
	if err := s.PinUtility(id, 900, testThrower, "decoy"); err != nil {
		t.Fatalf("PinUtility: %v", err)
	}
	seedDetonation(t, s, id, 900, testThrower, "decoy") // explosion at 1000
	rows, err := s.ListUtilityPins("decoy")
	if err != nil || len(rows) != 1 {
		t.Fatalf("ListUtilityPins: rows=%d err=%v", len(rows), err)
	}
	if rows[0].DetTick == nil || *rows[0].DetTick != 950 {
		t.Errorf("DetTick = %s, want 950 (the decoy's rest, not the explosion at 1000)", tickStr(rows[0].DetTick))
	}
}

// TestListUtilityPinsDecoyWithoutActivationKeepsExplosion: with no decoy_activated row for the
// throw, the decoy pin falls back to the detonation tick it had before.
func TestListUtilityPinsDecoyWithoutActivationKeepsExplosion(t *testing.T) {
	s := openMem(t)
	id := seedMapMatch(t, s, "pin-decoy-fallback", "de_mirage", 20, "ready")
	seedThrow(t, s, id, 12, 900, testThrower, "Decoy Grenade")
	if err := s.PinUtility(id, 900, testThrower, "decoy"); err != nil {
		t.Fatalf("PinUtility: %v", err)
	}
	seedDetonation(t, s, id, 900, testThrower, "decoy")
	rows, err := s.ListUtilityPins("decoy")
	if err != nil || len(rows) != 1 {
		t.Fatalf("ListUtilityPins: rows=%d err=%v", len(rows), err)
	}
	if rows[0].DetTick == nil || *rows[0].DetTick != 1000 {
		t.Errorf("DetTick = %v, want 1000 (the explosion, no activation)", rows[0].DetTick)
	}
}

// TestListUtilityPinsCarriesMatchNameScoreDetailAndDetZone: a pin row carries the match's team
// names and final score, the throw's grenade_throw detail JSON, and the detonation's zone (the
// utility event's det linkage) once the pin is current and the throw detonated.
func TestListUtilityPinsCarriesMatchNameScoreDetailAndDetZone(t *testing.T) {
	s := openMem(t)
	id := seedMapMatch(t, s, "pin-names", "de_mirage", 20, "ready")
	if _, err := s.db.Exec(`UPDATE matches SET score_ct = 13, score_t = 7 WHERE id = ?`, id); err != nil {
		t.Fatalf("seed score: %v", err)
	}
	if _, err := s.db.Exec(`INSERT INTO teams (match_id, side, name) VALUES (?, 'ct', 'Alpha'), (?, 't', 'Bravo')`, id, id); err != nil {
		t.Fatalf("seed teams: %v", err)
	}
	seedThrow(t, s, id, 7, 500, testThrower, "Smoke Grenade")
	seedDetonation(t, s, id, 500, testThrower, "smoke")
	if _, err := s.db.Exec(`INSERT INTO event_zones (match_id, src, seq, role, zone) VALUES (?, 'utility', 1, 'det', 'B Site')`, id); err != nil {
		t.Fatalf("seed det zone: %v", err)
	}
	if err := s.PinUtility(id, 500, testThrower, "smoke"); err != nil {
		t.Fatalf("PinUtility: %v", err)
	}
	rows, err := s.ListUtilityPins("smoke")
	if err != nil {
		t.Fatalf("ListUtilityPins: %v", err)
	}
	r := rows[0]
	if r.CtName != "Alpha" || r.TName != "Bravo" || r.ScoreCt != 13 || r.ScoreT != 7 {
		t.Errorf("match = %q %d-%d %q, want Alpha 13-7 Bravo", r.CtName, r.ScoreCt, r.ScoreT, r.TName)
	}
	if r.Detail != `{"pos":[100,200,30],"ang":[-5,90]}` {
		t.Errorf("detail = %q", r.Detail)
	}
	if r.DetZone != "B Site" {
		t.Errorf("detZone = %q, want B Site", r.DetZone)
	}
}

// TestListUtilityPinsCarriesMergedThrowFacts: a pin's detail is the throw's grenade_throw detail with
// its throw_facts values merged in (strength, dir, speed), the same read the match throw log uses,
// so the library's chips match the match view's for the same throw. Raw keys (crouch, jump) stay.
func TestListUtilityPinsCarriesMergedThrowFacts(t *testing.T) {
	s := openMem(t)
	id := seedMapMatch(t, s, "pin-facts", "de_mirage", 20, "ready")
	seedThrow(t, s, id, 7, 500, testThrower, "Smoke Grenade")
	seedDetonation(t, s, id, 500, testThrower, "smoke")
	if _, err := s.db.Exec(`UPDATE events SET detail_json = ? WHERE match_id = ? AND seq = 7`,
		`{"pos":[100,200,30],"ang":[-5,90],"crouch":true,"jump":false}`, id); err != nil {
		t.Fatalf("seed detail: %v", err)
	}
	if _, err := s.db.Exec(`INSERT INTO throw_facts (match_id, seq, strength, dir, speed) VALUES (?, 7, 'left', 'fl', 128)`, id); err != nil {
		t.Fatalf("seed throw facts: %v", err)
	}
	if err := s.PinUtility(id, 500, testThrower, "smoke"); err != nil {
		t.Fatalf("PinUtility: %v", err)
	}
	rows, err := s.ListUtilityPins("smoke")
	if err != nil {
		t.Fatalf("ListUtilityPins: %v", err)
	}
	var d map[string]any
	if err := json.Unmarshal([]byte(rows[0].Detail), &d); err != nil {
		t.Fatalf("pin detail is not JSON: %v (%q)", err, rows[0].Detail)
	}
	want := map[string]any{"pos": []any{100.0, 200.0, 30.0}, "ang": []any{-5.0, 90.0}, "crouch": true, "jump": false,
		"strength": "left", "dir": "fl", "speed": 128.0}
	if !reflect.DeepEqual(d, want) {
		t.Errorf("pin detail = %v\nwant %v", d, want)
	}
}

// TestPinFireFromHeatmapKindPinsIncendiary: the heatmap popup names every fire throw "molotov"
// (heatkinds union), so a "molotov" pin of an Incendiary Grenade throw must find it and store it.
func TestPinFireFromHeatmapKindPinsIncendiary(t *testing.T) {
	s := openMem(t)
	id := seedMapMatch(t, s, "pin-heat-inc", "de_inferno", 16, "ready")
	seedThrow(t, s, id, 9, 700, testThrower, "Incendiary Grenade")
	if err := s.PinUtility(id, 700, testThrower, "molotov"); err != nil {
		t.Fatalf("PinUtility(molotov) of an incendiary throw: %v", err)
	}
	settle(t, s)
	rows, err := s.ListUtilityPins("fire")
	if err != nil {
		t.Fatalf("ListUtilityPins: %v", err)
	}
	if len(rows) != 1 || rows[0].ThrowSeq != 9 || rows[0].Kind != "molotov" {
		t.Fatalf("fire tab = %+v, want the incendiary throw as kind molotov", rows)
	}
}

// TestPinFireListsMolotovAndIncendiary: a match with one Molotov and one Incendiary throw, both
// pinned from the match view (kind molotov, the utility_events kind of either), lists both in the
// fire tab, each with the stored kind, and a refused stale kind never stores a row.
func TestPinFireListsMolotovAndIncendiary(t *testing.T) {
	s := openMem(t)
	id := seedMapMatch(t, s, "pin-fire-pair", "de_mirage", 16, "ready")
	seedThrow(t, s, id, 5, 300, testThrower, "Molotov")
	seedThrow(t, s, id, 6, 900, testThrower, "Incendiary Grenade")
	if err := s.PinUtility(id, 300, testThrower, "molotov"); err != nil {
		t.Fatalf("pin molotov: %v", err)
	}
	if err := s.PinUtility(id, 900, testThrower, "molotov"); err != nil {
		t.Fatalf("pin incendiary: %v", err)
	}
	if err := s.PinUtility(id, 900, testThrower, "incendiary"); err == nil {
		t.Errorf("pin incendiary under the retired kind succeeded, want refused")
	}
	settle(t, s)
	rows, err := s.ListUtilityPins("fire")
	if err != nil {
		t.Fatalf("ListUtilityPins(fire): %v", err)
	}
	got := map[int64]string{}
	for _, r := range rows {
		got[r.ThrowSeq] = r.Kind
	}
	if len(rows) != 2 || got[5] != "molotov" || got[6] != "molotov" {
		t.Errorf("fire tab = %v (%d rows), want seq 5 and 6 both molotov", got, len(rows))
	}
	if rows, _ := s.ListUtilityPins("molotov"); len(rows) != 0 {
		t.Errorf("molotov is not a tab; ListUtilityPins(molotov) = %d rows", len(rows))
	}
}
