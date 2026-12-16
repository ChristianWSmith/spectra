package metrics

import (
	"database/sql"
	"fmt"
	"math"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/store"
)

// weaponHitLocationStore is a one-match synthetic library: player 1 lands ak47 hits
// (Head, Head, Chest, Stomach), awp hits (Head, Generic) and one HE Grenade hit that
// the utility filter must drop; player 2 lands one m4a1 Head hit; one post-match
// damage row for player 1 must drop too.
func weaponHitLocationStore(t *testing.T) *store.Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), "hitloc.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() {
		_ = st.CloseRO()
		_ = st.Close()
	})
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatalf("open write conn: %v", err)
	}
	defer func() { _ = db.Close() }()
	// One transaction for the whole seed: this ad-hoc connection carries no
	// synchronous pragma, so an autocommit INSERT per row costs one full WAL
	// fsync apiece — the trap seedKillCreditAll documents
	// (killcredit_fixture_test.go).
	tx, err := db.Begin()
	if err != nil {
		t.Fatalf("seed begin: %v", err)
	}
	defer func() { _ = tx.Rollback() }()
	must := func(q string, args ...any) {
		t.Helper()
		if _, err := tx.Exec(q, args...); err != nil {
			t.Fatalf("exec %q: %v", q, err)
		}
	}
	must(`INSERT INTO matches (id, path, sha256, status) VALUES (1, '/synthetic/hitloc.dem', 'synthetic-hitloc', 'ready')`)
	type hit struct {
		attacker, victim int
		weapon, hitgroup string
		postMatch        int
	}
	hits := []hit{
		{1, 2, "ak47", "Head", 0},
		{1, 2, "ak47", "Head", 0},
		{1, 2, "ak47", "Chest", 0},
		{1, 2, "ak47", "Stomach", 0},
		{1, 2, "awp", "Head", 0},
		{1, 2, "awp", "Generic", 0},
		{1, 2, "HE Grenade", "Generic", 0},
		{1, 2, "ak47", "Head", 1},
		{2, 1, "m4a1", "Head", 0},
	}
	for i, h := range hits {
		must(`INSERT INTO events (match_id, seq, tick, round, kind, attacker, victim, weapon, hitgroup, post_match) VALUES (1, ?, ?, 1, 'damage', ?, ?, ?, ?, ?)`,
			i+1, (i+1)*10, weaponHitSteam(h.attacker), weaponHitSteam(h.victim), h.weapon, h.hitgroup, h.postMatch)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("seed commit: %v", err)
	}
	seedKillCreditAll(t, db)
	return st
}

func weaponHitSteam(n int) string { return fmt.Sprintf("7656119800000000%d", n) }

// TestWeaponHitLocationKnownAnswer checks the per weapon hit-group share: each weapon's
// hits in a group over all of that weapon's counted hits, utility and post-match rows
// excluded, with no denominator floor.
func TestWeaponHitLocationKnownAnswer(t *testing.T) {
	st := weaponHitLocationStore(t)
	def, err := st.GetMetricByName("career_weapon_hit_location")
	if err != nil {
		t.Fatalf("GetMetricByName: %v", err)
	}
	want := map[string]float64{
		// player 1: ak47 4 hits, awp 2 hits
		weaponHitSteam(1) + "|ak47 · Head":    0.5,
		weaponHitSteam(1) + "|ak47 · Chest":   0.25,
		weaponHitSteam(1) + "|ak47 · Stomach": 0.25,
		weaponHitSteam(1) + "|awp · Head":     0.5,
		weaponHitSteam(1) + "|awp · Generic":  0.5,
		// player 2: one m4a1 hit
		weaponHitSteam(2) + "|m4a1 · Head": 1.0,
	}
	got := map[string]float64{}
	for _, steam := range []string{weaponHitSteam(1), weaponHitSteam(2)} {
		for k, v := range openingRowsByKey(rawPreviewSteamRows(t, st, def.RunExpr, steam)) {
			got[k] = v
		}
	}
	if len(got) != len(want) {
		t.Errorf("rows = %v, want %d rows", got, len(want))
	}
	for k, wv := range want {
		gv, ok := got[k]
		if !ok {
			t.Errorf("missing row %s", k)
			continue
		}
		if math.IsNaN(gv) || math.Abs(gv-wv) > 1e-9 {
			t.Errorf("%s = %v, want %v", k, gv, wv)
		}
	}
}
