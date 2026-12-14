package integration_test

import (
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"testing"

	_ "modernc.org/sqlite"
)

// goldenCaptureFixture is the committed compact summary of the stored analysis
// rows of every golden demo (one map of counts per demo, keyed by the demo file).
//
// Trade-rule change (TradeOpps v2): de_ancient round 15, tick 83160, the death of
// a CT player killed by a T at that tick. A CT teammate of the victim killed that
// same T at the SAME tick (83160), so the strict rule (tradeopps.go, window
// inclusive at both edges, lo = death tick) credits the trade; the old loose
// predicate required a kill strictly after the death tick and missed it. The
// +1 traded death (traded_rounds, trade_traded, kt_traded, and kt_untraded -1) is
// that single answer: the strict rule as written, not a regression.
const goldenCaptureFixture = "testdata/golden_capture.json"

// goldenCaptureQueries are the stored-row totals of one match. Each is a plain
// sum or count over a derivation's table; no rule is re-derived here.
var goldenCaptureQueries = map[string]string{
	"kast":            "SELECT COALESCE(SUM(kast),0) FROM player_round_stats WHERE match_id = ?",
	"traded_rounds":   "SELECT COALESCE(SUM(traded),0) FROM player_round_stats WHERE match_id = ?",
	"trade_opps":      "SELECT COALESCE(SUM(opps),0) FROM match_trade_opps WHERE match_id = ?",
	"trade_attempts":  "SELECT COALESCE(SUM(attempts),0) FROM match_trade_opps WHERE match_id = ?",
	"trade_traded":    "SELECT COALESCE(SUM(traded),0) FROM match_trade_opps WHERE match_id = ?",
	"trade_forced":    "SELECT COALESCE(SUM(forced_opps),0) FROM match_trade_forced_opps WHERE match_id = ?",
	"mate_deaths":     "SELECT COALESCE(SUM(mate_deaths),0) FROM match_trade_opps WHERE match_id = ?",
	"trade_kill_rows": "SELECT COUNT(*) FROM trade_kill_tags WHERE match_id = ?",
	"kt_opening":      "SELECT COUNT(*) FROM kill_tags WHERE match_id = ? AND kind = 'opening'",
	"kt_traded":       "SELECT COUNT(*) FROM kill_tags WHERE match_id = ? AND kind = 'traded'",
	"kt_untraded":     "SELECT COUNT(*) FROM kill_tags WHERE match_id = ? AND kind = 'untraded'",
	"util_rows":       "SELECT COUNT(*) FROM utility_events WHERE match_id = ?",
	"util_damage":     "SELECT COALESCE(SUM(damage),0) FROM utility_events WHERE match_id = ?",
	"flash_blinds":    "SELECT COUNT(*) FROM utility_flash_blinds WHERE match_id = ?",
	"flash_counted":   "SELECT COUNT(*) FROM utility_flash_blinds WHERE match_id = ? AND counts = 1",
	// The multi-kill tiers (2K..5K): tier_old_N is the rounds with N counted kills
	// by the human attackers, counted from kill_credit as the metrics did before the
	// stored tier (5 is five or more); tier_new_N is the stored kill_tier. The two
	// must agree on every golden match.
	"tier_old_2": tierOldQuery("= 2"),
	"tier_old_3": tierOldQuery("= 3"),
	"tier_old_4": tierOldQuery("= 4"),
	"tier_old_5": tierOldQuery(">= 5"),
	"tier_new_2": "SELECT COUNT(*) FROM player_round_stats WHERE match_id = ?1 AND kill_tier = 2",
	"tier_new_3": "SELECT COUNT(*) FROM player_round_stats WHERE match_id = ?1 AND kill_tier = 3",
	"tier_new_4": "SELECT COUNT(*) FROM player_round_stats WHERE match_id = ?1 AND kill_tier = 4",
	"tier_new_5": "SELECT COUNT(*) FROM player_round_stats WHERE match_id = ?1 AND kill_tier = 5",
}

// tierOldQuery counts the (attacker, round) pairs whose counted kills satisfy cmp
// (the pre-stored-tier multi-kill rule). Human attackers only: those with a
// per-round row, the HUMAN filter the metrics applied.
func tierOldQuery(cmp string) string {
	return "SELECT COUNT(*) FROM (SELECT e.attacker AS a, e.round AS r, COUNT(*) AS c FROM events e " +
		"JOIN kill_credit kc ON kc.match_id = e.match_id AND kc.seq = e.seq " +
		"WHERE e.match_id = ?1 AND kc.counts_as_kill = 1 AND e.attacker IN (SELECT steam_id FROM player_round_stats WHERE match_id = ?1) " +
		"GROUP BY e.attacker, e.round) WHERE c " + cmp
}

// goldenCaptureSummary reads the stored totals of every match in the analysis
// database at dbPath, keyed by match id.
func goldenCaptureSummary(t *testing.T, dbPath string) map[string]map[string]int64 {
	t.Helper()
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open %s: %v", dbPath, err)
	}
	defer func() { _ = db.Close() }()
	var ids []int64
	rows, err := db.Query("SELECT id FROM matches ORDER BY id")
	if err != nil {
		t.Fatalf("list matches: %v", err)
	}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			t.Fatalf("scan match id: %v", err)
		}
		ids = append(ids, id)
	}
	_ = rows.Close()
	out := map[string]map[string]int64{}
	for _, id := range ids {
		vals := map[string]int64{}
		for name, q := range goldenCaptureQueries {
			var v int64
			if err := db.QueryRow(q, id).Scan(&v); err != nil {
				t.Fatalf("%s for match %d: %v", name, id, err)
			}
			vals[name] = v
		}
		out[strconv.FormatInt(id, 10)] = vals
	}
	return out
}

// TestGoldenCapture stores and analyses every golden demo (golden/*.dem.zst)
// through the real pipeline and compares the stored totals with
// testdata/golden_capture.json. SPECTRA_GOLDEN_UPDATE=1 rewrites the fixture.
// Skipped unless SPECTRA_GOLDEN_CAPTURE=1 (it parses seven demos).
func TestGoldenCapture(t *testing.T) {
	if os.Getenv("SPECTRA_GOLDEN_CAPTURE") == "" {
		t.Skip("SPECTRA_GOLDEN_CAPTURE unset: parses all seven golden demos")
	}
	demos, err := filepath.Glob(filepath.Join("..", "..", "..", "golden", "*.dem.zst"))
	if err != nil || len(demos) == 0 {
		t.Skipf("no golden demos: %v", err)
	}
	sort.Strings(demos)
	got := map[string]map[string]map[string]int64{}
	for _, demo := range demos {
		name := filepath.Base(demo)
		_, _, _, _, dbPath := loadDemoStore(t, demo, filepath.Join(t.TempDir(), "capture.db"))
		got[name] = goldenCaptureSummary(t, dbPath)
	}
	if os.Getenv("SPECTRA_GOLDEN_UPDATE") != "" {
		raw, err := json.MarshalIndent(got, "", "  ")
		if err != nil {
			t.Fatalf("encode capture: %v", err)
		}
		if err := os.WriteFile(goldenCaptureFixture, append(raw, '\n'), 0o644); err != nil {
			t.Fatalf("write fixture: %v", err)
		}
		return
	}
	raw, err := os.ReadFile(goldenCaptureFixture) //nolint:gosec // fixed testdata path
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	var want map[string]map[string]map[string]int64
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatalf("parse fixture: %v", err)
	}
	for demo, matches := range want {
		for id, w := range matches {
			for name, v := range w {
				if g := got[demo][id][name]; g != v {
					t.Errorf("%s match %s %s: got %d, want %d", demo, id, name, g, v)
				}
			}
		}
	}
}
