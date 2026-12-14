package store

import (
	"strings"
	"testing"
)

// TestMacroAdoptionBatch3ExpandsToRawText pins the value-identical macro adoption of batch 3:
// each existing macro, once expanded, is the exact raw fragment the builtin seeds used to write
// inline. Expected strings are plain SQL (the run form).
func TestMacroAdoptionBatch3ExpandsToRawText(t *testing.T) {
	cases := []struct {
		macro string
		raw   string
	}{
		{"{{KILLS_EK}}", "ek AS (SELECT * FROM k WHERE counts_as_kill = 1)"},
		{"{{KILLS_AK}}", "ak AS (SELECT * FROM k WHERE assist_kind <> '')"},
		{"{{SIDE_DOMAIN}}", "sd AS (SELECT 'ct' AS side UNION ALL SELECT 't')"},
		{"{{FOLD_PIVOT:two_k}}", "SELECT match_id, steam_id, SUM(CASE WHEN f = 'two_k' THEN n END) AS two_k FROM fold GROUP BY match_id, steam_id"},
		{"{{CLUTCH_STAT:COUNT(*)}}", "SELECT c.steam_id AS subject_key, '' AS dim, COUNT(*) AS value FROM clutch c WHERE c.steam_id <> '' AND NOT is_bot_key(c.steam_id) GROUP BY c.steam_id"},
		{"{{ROLLUP_OPEN}}", "SELECT grp AS subject_key, '' AS dim, v AS value FROM (SELECT "},
		{"{{ROLLUP_CLOSE}}", "GROUP BY mid, grp ORDER BY mid, grp) WHERE mid = :match_id"},
	}
	for _, c := range cases {
		got, err := ExpandMetricMacros(c.macro)
		if err != nil {
			t.Fatalf("expand %s: %v", c.macro, err)
		}
		if got != c.raw {
			t.Errorf("expand %s =\n%q\nwant\n%q", c.macro, got, c.raw)
		}
	}
}

// TestMacroAdoptionBatch3RewrittenRowsUseMacros checks representative rows rewritten in batch 3:
// the stored form carries the macro, and the run form still contains the raw SQL it replaced.
func TestMacroAdoptionBatch3RewrittenRowsUseMacros(t *testing.T) {
	s := mustOpenMemory(t)
	rows := []struct {
		name    string
		macro   string
		runText string
	}{
		// The kill_tier change moved 2K onto the stored tier (kill_tier = 2 per round),
		// no longer the fold pivot.
		{"match_two_k", "prs.kill_tier = 2", "AS n FROM player_round_stats AS prs WHERE prs.match_id = :match_id AND prs.kill_tier = 2 GROUP BY prs.steam_id"},
		{"match_clutches", "{{CLUTCH_STAT:COUNT(*)}}", "SELECT c.steam_id AS subject_key, '' AS dim, COUNT(*) AS value FROM clutch c WHERE c.steam_id <> '' AND NOT is_bot_key(c.steam_id) GROUP BY c.steam_id"},
		{"match_kast", "{{ROLLUP_OPEN}}", "SELECT grp AS subject_key, '' AS dim, v AS value FROM (SELECT "},
		{"match_round_score", "{{SIDE_DOMAIN}}", "sd AS (SELECT 'ct' AS side UNION ALL SELECT 't')"},
		{"profile_style_assist_share", "{{KILLS_AK}}", "ak AS (SELECT * FROM k WHERE assist_kind <> '')"},
		// The flash change moved this row onto the stored flash set (FLASH_SET over the stored
		// blind rule, kill_seq per pair); the kill-credit macro it used is no longer in its text.
		{"profile_utility_blind_kills", "{{FLASH_SET:union_set}}", "SELECT DISTINCT fb.match_id, fb.kill_seq FROM fb JOIN window_set s"},
	}
	for _, r := range rows {
		var expr, run string
		if err := s.db.QueryRow(`SELECT expr, run_expr FROM metrics WHERE name = ? AND origin = 'builtin'`, r.name).Scan(&expr, &run); err != nil {
			t.Fatalf("%s: %v", r.name, err)
		}
		if !strings.Contains(expr, r.macro) {
			t.Errorf("%s: expr lacks macro %s", r.name, r.macro)
		}
		if !strings.Contains(run, r.runText) {
			t.Errorf("%s: run_expr lacks %q", r.name, r.runText)
		}
	}
}
