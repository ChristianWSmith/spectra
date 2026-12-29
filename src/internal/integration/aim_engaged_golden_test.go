package integration_test

// The aim-engagement counts on the golden demo, captured per derivation:
// AimFacts' stored facts (the "before" population — knob-free rows an audit
// once reported and never pinned) and AimRules' outcomes over them (the
// "after" — engaged encounters, in-burst shots, in-grace kills). Each count
// is a plain COUNT over a stored row set; no rule is re-derived here, so a
// moved number means the derivation's population or outcome moved and the
// commit must say why.
//
// Regenerate (only when the counts are meant to change):
//
//	../scripts/heavy-test go test ./internal/integration -run '^TestGoldenAimEngagedCounts$' -count=1 -update-aim-counts

import (
	"database/sql"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

const aimEngagedCountsFixture = "testdata/aim_engaged_counts.json"

var updateAimCounts = flag.Bool("update-aim-counts", false, "regenerate testdata/aim_engaged_counts.json")

// aimEngagedCountQueries is the stored-row count of one aim table (or one
// outcome flag over it) for one match. The AimFacts block is the population
// AimRules reads; the AimRules block is that population's rule outcomes.
var aimEngagedCountQueries = map[string]string{
	// AimFacts (knob-free).
	"aim_shots":           "SELECT COUNT(*) FROM aim_shots WHERE match_id = ?",
	"aim_hits":            "SELECT COUNT(*) FROM aim_hits WHERE match_id = ?",
	"aim_encounters":      "SELECT COUNT(*) FROM aim_encounters WHERE match_id = ?",
	"aim_encounter_shots": "SELECT COUNT(*) FROM aim_encounter_shots WHERE match_id = ?",
	"aim_kills":           "SELECT COUNT(*) FROM aim_kills WHERE match_id = ?",
	// AimRules (the five aim settings' outcomes over those rows).
	"aim_shot_rules":              "SELECT COUNT(*) FROM aim_shot_rules WHERE match_id = ?",
	"aim_shot_rules_in_burst":     "SELECT COUNT(*) FROM aim_shot_rules WHERE match_id = ? AND in_burst = 1",
	"aim_encounter_rules":         "SELECT COUNT(*) FROM aim_encounter_rules WHERE match_id = ?",
	"aim_encounter_rules_engaged": "SELECT COUNT(*) FROM aim_encounter_rules WHERE match_id = ? AND engaged = 1",
	"aim_kill_rules":              "SELECT COUNT(*) FROM aim_kill_rules WHERE match_id = ?",
	"aim_kill_rules_in_grace":     "SELECT COUNT(*) FROM aim_kill_rules WHERE match_id = ? AND in_grace = 1",
}

// aimEngagedCounts reads every count above for one match in the analytics
// database at dbPath.
func aimEngagedCounts(t *testing.T, dbPath string, matchID int64) map[string]int64 {
	t.Helper()
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open %s: %v", dbPath, err)
	}
	defer func() { _ = db.Close() }()
	out := map[string]int64{}
	for name, q := range aimEngagedCountQueries {
		var v int64
		if err := db.QueryRow(q, matchID).Scan(&v); err != nil {
			t.Fatalf("%s for match %d: %v", name, matchID, err)
		}
		out[name] = v
	}
	return out
}

// TestGoldenAimEngagedCounts stores and analyses the golden demo through the
// real pipeline and pins the aim facts and the aim rule outcomes it leaves
// stored. Without -update-aim-counts it compares against the fixture.
func TestGoldenAimEngagedCounts(t *testing.T) {
	requireRenderGeometry(t)
	if testing.Short() {
		t.Skip("skipping golden-demo aim counts in -short mode")
	}
	if skip, reason := shouldSkip(demoPath); skip {
		t.Skip(reason)
	}
	_, gid, _, _, dbPath := loadDemoStore(t, demoPath, filepath.Join(t.TempDir(), "aim.db"))
	got := aimEngagedCounts(t, dbPath, gid)
	if *updateAimCounts {
		raw, err := json.MarshalIndent(got, "", "  ")
		if err != nil {
			t.Fatalf("encode aim counts: %v", err)
		}
		if err := os.WriteFile(aimEngagedCountsFixture, append(raw, '\n'), 0o644); err != nil {
			t.Fatalf("write fixture: %v", err)
		}
		return
	}
	raw, err := os.ReadFile(aimEngagedCountsFixture) //nolint:gosec // fixed testdata path
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	var want map[string]int64
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatalf("parse fixture: %v", err)
	}
	for name, w := range want {
		if g := got[name]; g != w {
			t.Errorf("%s: got %d, want %d", name, g, w)
		}
	}
	for name, g := range got {
		if _, ok := want[name]; !ok {
			t.Errorf("%s: got %d, not pinned in the fixture", name, g)
		}
	}
}
