package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/writeback"
)

// seedThrow inserts one grenade_throw event (the throw a pin snapshots) with its zone and facing.
func seedThrow(t *testing.T, s *Store, matchID, seq int64, tick int, attacker, weapon string) {
	t.Helper()
	seedThrowDetail(t, s, matchID, seq, tick, attacker, weapon, `{"pos":[100,200,30],"ang":[-5,90]}`)
}

// seedThrowDetail is seedThrow with the throw's detail_json given (the facts the pin snapshots).
func seedThrowDetail(t *testing.T, s *Store, matchID, seq int64, tick int, attacker, weapon, detail string) {
	t.Helper()
	if _, err := s.db.Exec(`INSERT INTO events (match_id, seq, tick, observed_round, round, kind, attacker, weapon, detail_json)
		VALUES (?, ?, ?, 1, 1, ?, ?, ?, ?)`, matchID, seq, tick, models.EventGrenadeThrow, attacker, weapon, detail); err != nil {
		t.Fatalf("seed throw: %v", err)
	}
	if _, err := s.db.Exec(`INSERT OR IGNORE INTO players (match_id, steam_id, name) VALUES (?, ?, 'Alice')`, matchID, attacker); err != nil {
		t.Fatalf("seed thrower: %v", err)
	}
}

// seedDetonation inserts the utility_events row a throw pairs with (damage, blind and affected),
// and the utility-side throw zone zonelinks writes on that row's seq (src 'utility', role 'throw').
// The row exists only once the throw has a detonation, as the real writer's does.
func seedDetonation(t *testing.T, s *Store, matchID int64, throwTick int, thrower, kind string) {
	t.Helper()
	if _, err := s.db.Exec(`INSERT INTO utility_events (match_id, seq, tick, throw_tick, round, thrower, kind, damage, flash_ms, affected)
		VALUES (?, 1, ?, ?, 1, ?, ?, 42, 1500, '["76561198000000002"]')`, matchID, throwTick+100, throwTick, thrower, kind); err != nil {
		t.Fatalf("seed detonation: %v", err)
	}
	if _, err := s.db.Exec(`INSERT INTO event_zones (match_id, src, seq, role, zone) VALUES (?, 'utility', 1, 'throw', 'A Site')`,
		matchID); err != nil {
		t.Fatalf("seed throw zone: %v", err)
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
	seedDetonation(t, s, id, 500, testThrower, "smoke")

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
	if r.State != models.UtilityPinCurrent || r.Damage == nil || *r.Damage != 42 {
		t.Errorf("state = %q damage = %v, want current with the live detonation", r.State, r.Damage)
	}

	rows, err = s.ListUtilityPins("smoke")
	if err != nil {
		t.Fatalf("ListUtilityPins: %v", err)
	}
	if rows[0].Damage == nil || *rows[0].Damage != 42 || rows[0].FlashMs == nil || *rows[0].FlashMs != 1500 ||
		rows[0].Affected == nil || *rows[0].Affected != `["76561198000000002"]` {
		t.Errorf("live join = %+v", rows[0])
	}
}

// TestListUtilityPinsZoneResolvesLive: a pin made before its throw had a utility row (the throw
// zone unlinked, so the snapshot is empty) reads the zone the link wrote once it exists, the live
// join's COALESCE; the snapshot itself stays empty.
func TestListUtilityPinsZoneResolvesLive(t *testing.T) {
	s := openMem(t)
	id := seedMapMatch(t, s, "pin-zone-live", "de_cache", 16, "ready")
	seedThrow(t, s, id, 11, 1000, testThrower, "Flashbang")
	if err := s.PinUtility(id, 1000, testThrower, "flash"); err != nil {
		t.Fatalf("PinUtility: %v", err)
	}
	rows, err := s.ListUtilityPins("flash")
	if err != nil || len(rows) != 1 || rows[0].Zone != "" {
		t.Fatalf("unlinked pin = %+v err %v, want an empty zone (the dash)", rows, err)
	}
	seedDetonation(t, s, id, 1000, testThrower, "flash")
	rows, err = s.ListUtilityPins("flash")
	if err != nil || len(rows) != 1 || rows[0].Zone != "A Site" {
		t.Errorf("linked pin = %+v err %v, want zone A Site from the live link", rows, err)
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

// pinCount reads the utility_pins rows of one match straight from the table.
func pinCount(t *testing.T, s *Store, matchID int64) int {
	t.Helper()
	settle(t, s)
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM utility_pins WHERE match_id = ?`, matchID).Scan(&n); err != nil {
		t.Fatalf("count pins: %v", err)
	}
	return n
}

func TestDeleteMatchDeletesItsPinsOnly(t *testing.T) {
	s := openMem(t)
	gone := seedMapMatch(t, s, "pin-del", "de_nuke", 16, "ready")
	kept := seedMapMatch(t, s, "pin-keep", "de_nuke", 16, "ready")
	seedThrow(t, s, gone, 6, 800, testThrower, "Decoy Grenade")
	seedDetonation(t, s, gone, 800, testThrower, "decoy")
	seedThrow(t, s, kept, 6, 800, testThrower, "Decoy Grenade")
	if err := s.PinUtility(gone, 800, testThrower, "decoy"); err != nil {
		t.Fatalf("PinUtility gone: %v", err)
	}
	if err := s.PinUtility(kept, 800, testThrower, "decoy"); err != nil {
		t.Fatalf("PinUtility kept: %v", err)
	}
	if err := s.DeleteMatchData(gone); err != nil {
		t.Fatalf("DeleteMatchData: %v", err)
	}
	if n := pinCount(t, s, gone); n != 0 {
		t.Errorf("pins of the deleted match = %d, want 0", n)
	}
	rows, err := s.ListUtilityPins("decoy")
	if err != nil {
		t.Fatalf("ListUtilityPins: %v", err)
	}
	if len(rows) != 1 || rows[0].MatchID != kept || rows[0].State != models.UtilityPinCurrent {
		t.Errorf("pins after deleting the other match = %+v, want only the kept match's current pin", rows)
	}
}

func TestReprocessKeepsPins(t *testing.T) {
	s := openMem(t)
	id := seedMapMatch(t, s, "pin-reproc-keep", "de_mirage", 16, "ready")
	seedThrow(t, s, id, 5, 300, testThrower, "Molotov")
	if err := s.PinUtility(id, 300, testThrower, "molotov"); err != nil {
		t.Fatalf("PinUtility: %v", err)
	}
	if err := s.SaveExtracted(id, &models.ExtractedMatch{Events: []models.Event{{Seq: 0, Kind: "kill"}}}); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	if n := pinCount(t, s, id); n != 1 {
		t.Errorf("pins after a reprocess = %d, want 1 (childTables must not clear pins)", n)
	}
}

func TestDeleteMatchPinReplayAfterCrash(t *testing.T) {
	dbPath, journal := markerTestStore(t)
	s, err := Open(dbPath)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	id := seedMapMatch(t, s, "pin-replay", "de_nuke", 16, "ready")
	seedThrow(t, s, id, 6, 800, testThrower, "Decoy Grenade")
	if err := s.PinUtility(id, 800, testThrower, "decoy"); err != nil {
		t.Fatalf("PinUtility: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	// The delete was journaled (fsynced) but the process died before it applied: the
	// markers sit below its record, so Open must replay it and remove the pin.
	setMarkersRaw(t, dbPath, 10, 12)
	writeJournalRecords(t, journal, 10, []uint64{13}, "delete-match-data", []byte(fmt.Sprintf(`{"ID":%d}`, id)))
	s2, err := Open(dbPath)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer func() { _ = s2.Close() }()
	if n := pinCount(t, s2, id); n != 0 {
		t.Errorf("pins after replaying the delete = %d, want 0", n)
	}
}

func TestPinRacingDeleteLeavesNoPin(t *testing.T) {
	for i := 0; i < 20; i++ {
		s := openMem(t)
		id := seedMapMatch(t, s, fmt.Sprintf("pin-race-%d", i), "de_nuke", 16, "ready")
		seedThrow(t, s, id, 6, 800, testThrower, "Decoy Grenade")
		done := make(chan error, 2)
		go func() { done <- s.PinUtility(id, 800, testThrower, "decoy") }()
		go func() { done <- s.DeleteMatchData(id) }()
		for j := 0; j < 2; j++ {
			if err := <-done; err != nil {
				t.Logf("round %d: refused: %v", i, err) // a refused pin (the throw is gone) is an expected answer
			}
		}
		if n := pinCount(t, s, id); n != 0 {
			t.Fatalf("round %d: pins of a deleted match = %d, want 0", i, n)
		}
		_ = s.Close()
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
	if rows[0].State != models.UtilityPinCurrent || rows[0].Damage != nil {
		t.Errorf("state = %q damage = %v, want current with no detonation yet", rows[0].State, rows[0].Damage)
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

// TestListUtilityPinsDecoyCarriesExplosionTick: a decoy pin carries its explosion (the utility
// event's tick) in DecoyDetTick, apart from the rest DetTick; with no activation row the two
// agree. A flash pin's DecoyDetTick stays nil.
func TestListUtilityPinsDecoyCarriesExplosionTick(t *testing.T) {
	s := openMem(t)
	id := seedMapMatch(t, s, "pin-decoy-explode", "de_mirage", 20, "ready")
	seedThrow(t, s, id, 13, 900, testThrower, "Decoy Grenade")
	seedDecoyActivation(t, s, id, 43, 950, 1, testThrower)
	if err := s.PinUtility(id, 900, testThrower, "decoy"); err != nil {
		t.Fatalf("PinUtility: %v", err)
	}
	seedDetonation(t, s, id, 900, testThrower, "decoy") // explosion at 1000
	rows, err := s.ListUtilityPins("decoy")
	if err != nil || len(rows) != 1 {
		t.Fatalf("ListUtilityPins: rows=%d err=%v", len(rows), err)
	}
	if rows[0].DetTick == nil || *rows[0].DetTick != 950 {
		t.Errorf("DetTick = %s, want 950 (the rest)", tickStr(rows[0].DetTick))
	}
	if rows[0].DecoyDetTick == nil || *rows[0].DecoyDetTick != 1000 {
		t.Errorf("DecoyDetTick = %s, want 1000 (the explosion)", tickStr(rows[0].DecoyDetTick))
	}

	// No activation row: the detonation is the only tick, so both carry it.
	s2 := openMem(t)
	id2 := seedMapMatch(t, s2, "pin-decoy-noact", "de_mirage", 20, "ready")
	seedThrow(t, s2, id2, 14, 900, testThrower, "Decoy Grenade")
	if err := s2.PinUtility(id2, 900, testThrower, "decoy"); err != nil {
		t.Fatalf("PinUtility: %v", err)
	}
	seedDetonation(t, s2, id2, 900, testThrower, "decoy")
	rows, err = s2.ListUtilityPins("decoy")
	if err != nil || len(rows) != 1 {
		t.Fatalf("ListUtilityPins: rows=%d err=%v", len(rows), err)
	}
	if rows[0].DecoyDetTick == nil || *rows[0].DecoyDetTick != 1000 {
		t.Errorf("DecoyDetTick = %s, want 1000 (no activation)", tickStr(rows[0].DecoyDetTick))
	}

	// A non-decoy kind never carries the field.
	s3 := openMem(t)
	id3 := seedMapMatch(t, s3, "pin-flash-nodecoy", "de_mirage", 20, "ready")
	seedThrow(t, s3, id3, 15, 700, testThrower, "Flashbang")
	if err := s3.PinUtility(id3, 700, testThrower, "flash"); err != nil {
		t.Fatalf("PinUtility: %v", err)
	}
	seedDetonation(t, s3, id3, 700, testThrower, "flash")
	rows, err = s3.ListUtilityPins("flash")
	if err != nil || len(rows) != 1 {
		t.Fatalf("ListUtilityPins: rows=%d err=%v", len(rows), err)
	}
	if rows[0].DetTick == nil || *rows[0].DetTick != 800 || rows[0].DecoyDetTick != nil {
		t.Errorf("flash: DetTick = %s, DecoyDetTick = %s, want 800 and nil", tickStr(rows[0].DetTick), tickStr(rows[0].DecoyDetTick))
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

func TestUtilityKindGroup(t *testing.T) {
	cases := []struct {
		group string
		want  []string
	}{
		{"", nil},
		{"fire", []string{"molotov", "incendiary"}},
		{"flash", []string{"flash"}},
		{"smoke", []string{"smoke"}},
		{"he", []string{"he"}},
		{"decoy", []string{"decoy"}},
	}
	for _, c := range cases {
		got, err := utilityKindGroup(c.group)
		if err != nil || !reflect.DeepEqual(got, c.want) {
			t.Errorf("utilityKindGroup(%q) = %v, %v; want %v", c.group, got, err, c.want)
		}
	}
	// The fire tab is the only group that names a pair; the kind "molotov" is not a tab.
	for _, bad := range []string{"molotov", "incendiary", "grenade", "FIRE"} {
		if _, err := utilityKindGroup(bad); err == nil {
			t.Errorf("utilityKindGroup(%q): want an unknown-kind error", bad)
		}
	}
}

func TestUtilityKindOfWeapon(t *testing.T) {
	cases := map[string]string{
		"Molotov":            "molotov",
		"Incendiary Grenade": "molotov",
		"Flashbang":          "flash",
		"Smoke Grenade":      "smoke",
		"HE Grenade":         "he",
		"Decoy Grenade":      "decoy",
		"AK-47":              "",
		"World":              "",
		"":                   "",
	}
	for weapon, want := range cases {
		if got := utilityKindOfWeapon(weapon); got != want {
			t.Errorf("utilityKindOfWeapon(%q) = %q, want %q", weapon, got, want)
		}
	}
}

func TestParseFloatsEmptyAndMalformed(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want []float64
	}{
		{"empty", "", nil},
		{"truncated array", "[1,2", nil},
		{"not json", "pos:1,2", nil},
		{"object instead of array", `{"x":1}`, nil},
		{"string elements", `["a","b"]`, nil},
		{"null", "null", nil},
		{"empty array", "[]", []float64{}},
		{"numbers", "[1.5,-2,0]", []float64{1.5, -2, 0}},
	}
	for _, c := range cases {
		got := parseFloats(c.in)
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: parseFloats(%q) = %#v, want %#v", c.name, c.in, got, c.want)
		}
	}
}

func TestJSONOrEmpty(t *testing.T) {
	if got := jsonOrEmpty(nil); got != "" {
		t.Errorf("jsonOrEmpty(nil) = %q, want empty", got)
	}
	if got := jsonOrEmpty([]float64{}); got != "" {
		t.Errorf("jsonOrEmpty(empty) = %q, want empty", got)
	}
	if got := jsonOrEmpty([]float64{1, 2.5}); got != "[1,2.5]" {
		t.Errorf("jsonOrEmpty([1 2.5]) = %q, want [1,2.5]", got)
	}
	// JSON cannot encode NaN: the encoder fails and the value reads as absent, not as a broken array.
	if got := jsonOrEmpty([]float64{math.NaN()}); got != "" {
		t.Errorf("jsonOrEmpty(NaN) = %q, want empty", got)
	}
	// What jsonOrEmpty writes, parseFloats reads back.
	in := []float64{100, 200, 30}
	if out := parseFloats(jsonOrEmpty(in)); !reflect.DeepEqual(out, in) {
		t.Errorf("round trip = %v, want %v", out, in)
	}
}

func TestUtilityPinFreeMissingSeq(t *testing.T) {
	s := openMem(t)
	id := seedMapMatch(t, s, "pin-free", "de_mirage", 16, "ready")
	seedThrow(t, s, id, 21, 400, testThrower, "Smoke Grenade")
	if err := utilityPinFree(s.db, id, 21); err != nil {
		t.Errorf("unpinned seq: utilityPinFree = %v, want nil", err)
	}
	// A seq with no pin row (and no event at all) is free too: the check reads the pin table only.
	if err := utilityPinFree(s.db, id, 999); err != nil {
		t.Errorf("missing seq: utilityPinFree = %v, want nil", err)
	}
	if err := s.PinUtility(id, 400, testThrower, "smoke"); err != nil {
		t.Fatalf("PinUtility: %v", err)
	}
	settle(t, s)
	if err := utilityPinFree(s.db, id, 21); err == nil {
		t.Error("pinned seq: utilityPinFree = nil, want an already-pinned refusal")
	}
	if err := utilityPinFree(s.db, id, 999); err != nil {
		t.Errorf("another missing seq after a pin: utilityPinFree = %v, want nil", err)
	}
}

func TestUtilityThrowSeqResolution(t *testing.T) {
	s := openMem(t)
	id := seedMapMatch(t, s, "throw-seq", "de_inferno", 16, "ready")
	// Two throws on the same tick by the same thrower: a smoke and a molotov (seq order decides
	// only among matching kinds). A fire throw under the incendiary name resolves to kind molotov.
	seedThrow(t, s, id, 30, 600, testThrower, "Smoke Grenade")
	seedThrow(t, s, id, 31, 600, testThrower, "Incendiary Grenade")
	seedThrow(t, s, id, 32, 600, testThrower, "Molotov")
	seedThrow(t, s, id, 33, 650, testThrower, "Flashbang")

	seq, ok, err := utilityThrowSeq(s.db, id, 600, testThrower, "smoke")
	if err != nil || !ok || seq != 30 {
		t.Errorf("smoke at 600: seq=%d ok=%v err=%v, want 30", seq, ok, err)
	}
	seq, ok, err = utilityThrowSeq(s.db, id, 600, testThrower, "molotov")
	if err != nil || !ok || seq != 31 {
		t.Errorf("molotov at 600: seq=%d ok=%v err=%v, want the first fire throw (31)", seq, ok, err)
	}
	if _, ok, err := utilityThrowSeq(s.db, id, 650, testThrower, "smoke"); err != nil || ok {
		t.Errorf("flash tick read as smoke: ok=%v err=%v, want not found", ok, err)
	}
	if _, ok, err := utilityThrowSeq(s.db, id, 601, testThrower, "smoke"); err != nil || ok {
		t.Errorf("no throw at tick 601: ok=%v err=%v, want not found", ok, err)
	}
	if _, ok, err := utilityThrowSeq(s.db, id, 600, "76561198000000009", "smoke"); err != nil || ok {
		t.Errorf("another thrower: ok=%v err=%v, want not found", ok, err)
	}
	if _, ok, err := utilityThrowSeq(s.db, id, 600, testThrower, "decoy"); err != nil || ok {
		t.Errorf("no decoy at 600: ok=%v err=%v, want not found", ok, err)
	}
}

// seedPin inserts a utility_pins row directly, with an explicit pinned_at so the order is fixed.
func seedPin(t *testing.T, s *Store, matchID, seq int64, tick int, kind string, pinnedAt time.Time, pos, ang string) {
	t.Helper()
	if _, err := s.db.Exec(`INSERT INTO utility_pins (match_id, throw_seq, throw_tick, thrower, thrower_name,
		kind, map, round, zone, pos_json, ang_json, pinned_at) VALUES (?, ?, ?, ?, 'Alice', ?, 'de_mirage', 1, 'A Site', ?, ?, ?)`,
		matchID, seq, tick, testThrower, kind, pos, ang, pinnedAt); err != nil {
		t.Fatalf("seed pin: %v", err)
	}
}

// TestScanUtilityPinsOrdering: pins read newest first by pinned_at, and equal times fall back to
// the higher match id, then the higher throw seq.
func TestScanUtilityPinsOrdering(t *testing.T) {
	s := openMem(t)
	m1 := seedMapMatch(t, s, "order-a", "de_mirage", 16, "ready")
	m2 := seedMapMatch(t, s, "order-b", "de_dust2", 16, "ready")
	t0 := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	seedPin(t, s, m1, 1, 100, "flash", t0, "[1,2,3]", "[0,0]")                  // A
	seedPin(t, s, m1, 2, 200, "flash", t0.Add(time.Hour), "[1,2,3]", "[0,0]")   // B: newest
	seedPin(t, s, m2, 1, 300, "flash", t0, "[1,2,3]", "[0,0]")                  // C: tie, higher match
	seedPin(t, s, m1, 3, 400, "flash", t0, "[1,2,3]", "[0,0]")                  // D: tie, same match, higher seq
	seedPin(t, s, m1, 4, 500, "smoke", t0.Add(2*time.Hour), "[1,2,3]", "[0,0]") // other kind, filtered out

	rows, err := s.ListUtilityPins("flash")
	if err != nil {
		t.Fatalf("ListUtilityPins: %v", err)
	}
	type key struct {
		match int64
		seq   int64
	}
	got := make([]key, len(rows))
	for i, r := range rows {
		got[i] = key{r.MatchID, r.ThrowSeq}
	}
	want := []key{{m1, 2}, {m2, 1}, {m1, 3}, {m1, 1}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("order = %v, want %v (newest, then match id desc, then seq desc)", got, want)
	}
}

// TestScanUtilityPinsMalformedJSONReadsAbsent: a pin whose stored position or facing is not a
// numeric array still lists, with the value absent (nil), not an error.
func TestScanUtilityPinsMalformedJSONReadsAbsent(t *testing.T) {
	s := openMem(t)
	id := seedMapMatch(t, s, "scan-bad-json", "de_mirage", 16, "ready")
	seedPin(t, s, id, 1, 100, "flash", time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), "[1,", "")
	rows, err := s.ListUtilityPins("flash")
	if err != nil {
		t.Fatalf("ListUtilityPins: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("rows = %d, want 1 (a malformed pin still lists)", len(rows))
	}
	if rows[0].Pos != nil || rows[0].Ang != nil {
		t.Errorf("pos/ang = %v / %v, want both absent", rows[0].Pos, rows[0].Ang)
	}
}

// TestPinUtilityCarriesEyeZ: the throw's recorded eye height is snapshotted on the pin, like the
// position and facing.
func TestPinUtilityCarriesEyeZ(t *testing.T) {
	s := openMem(t)
	id := seedMapMatch(t, s, "pin-eye", "de_mirage", 20, "ready")
	seedThrowDetail(t, s, id, 7, 500, testThrower, "Smoke Grenade", `{"pos":[100,200,30],"ang":[-5,90],"eyeZ":46.5}`)
	seedDetonation(t, s, id, 500, testThrower, "smoke")
	if err := s.PinUtility(id, 500, testThrower, "smoke"); err != nil {
		t.Fatalf("PinUtility: %v", err)
	}
	rows, err := s.ListUtilityPins("smoke")
	if err != nil || len(rows) != 1 {
		t.Fatalf("ListUtilityPins = %d rows, err %v; want 1", len(rows), err)
	}
	if rows[0].EyeZ == nil || *rows[0].EyeZ != 46.5 {
		t.Fatalf("eyeZ = %v; want 46.5 from the throw", rows[0].EyeZ)
	}
}

// TestPinUtilityWithoutEyeZIsUnknown: a throw the demo recorded no eye height for pins with the
// eye unknown (NULL, nil), never a guessed height.
func TestPinUtilityWithoutEyeZIsUnknown(t *testing.T) {
	s := openMem(t)
	id := seedMapMatch(t, s, "pin-noeye", "de_mirage", 20, "ready")
	seedThrow(t, s, id, 7, 500, testThrower, "Smoke Grenade")
	seedDetonation(t, s, id, 500, testThrower, "smoke")
	if err := s.PinUtility(id, 500, testThrower, "smoke"); err != nil {
		t.Fatalf("PinUtility: %v", err)
	}
	rows, err := s.ListUtilityPins("smoke")
	if err != nil || len(rows) != 1 {
		t.Fatalf("ListUtilityPins = %d rows, err %v; want 1", len(rows), err)
	}
	if rows[0].EyeZ != nil {
		t.Errorf("eyeZ = %v; want unknown (nil) when the throw records none", *rows[0].EyeZ)
	}
}
