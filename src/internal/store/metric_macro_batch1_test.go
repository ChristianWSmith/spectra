package store

import (
	"strings"
	"testing"
)

// TestMacroAdoptionBatch1ExpandsToRawText pins the value-identical macro adoption: each
// existing macro, once expanded, is the exact raw fragment the builtin seeds used to write
// inline. Expansion is compared in the run form (unquoted SQL), so the expected strings
// are plain SQL.
func TestMacroAdoptionBatch1ExpandsToRawText(t *testing.T) {
	cases := []struct {
		macro string
		raw   string
	}{
		{"{{LIVE_EVENT:e:kill}}", "e.kind = 'kill' AND e.post_match = 0"},
		{"{{TEAM_FREE}}", "NOT (COALESCE(a_side, '') <> '' AND a_side = v_side)"},
		{"{{PLAYER_FOLD_JOIN}}", "f ON f.match_id = ps.match_id AND f.steam_id = ps.steam_id"},
		{"{{SIDE_JOIN:sa:e:attacker}}", "LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker"},
		{"{{CAREER_HEAD}}", "SELECT :steam_id AS subject_key, '' AS dim, "},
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

// TestMacroAdoptionBatch1RewrittenRowsRunRawText checks representative rows rewritten in
// batch 1: the stored form uses the macro, and the run form is the raw SQL it replaced.
func TestMacroAdoptionBatch1RewrittenRowsRunRawText(t *testing.T) {
	s := mustOpenMemory(t)
	rows := []struct {
		name    string
		macro   string
		runText string
	}{
		// The flash change moved this row onto the stored flash pairs (FLASH_PAIR_CTE over the
		// blind rule's assist_seq); the kill_credit join it used to inline is gone.
		{"match_flash_assists", "{{FLASH_PAIR_CTE}}", "DISTINCT fb.thrower AS steam_id, fb.assist_seq AS assist_seq FROM fb"},
		{"match_side_kills", "{{KILLS_CTE}}", "FROM k WHERE counts_as_kill = 1 GROUP BY round, attacker"},
		{"match_adr", "{{PLAYER_FOLD_JOIN}}", "f ON f.match_id = ps.match_id AND f.steam_id = ps.steam_id"},
		{"career_aim_accuracy", "{{CAREER_HEAD}}", "SELECT :steam_id AS subject_key, '' AS dim, "},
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
