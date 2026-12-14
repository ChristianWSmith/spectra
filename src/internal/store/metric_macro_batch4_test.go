package store

import (
	"strings"
	"testing"
)

// TestMacroSideClassJoinExpandsToRawText pins the side-class join macro to the join the builtin
// seeds used to spell inline (the team and class joins of a round_player_sides-shaped row).
func TestMacroSideClassJoinExpandsToRawText(t *testing.T) {
	const raw = "JOIN round_side_classes AS rsc ON rsc.match_id = rps.match_id AND rsc.round = rps.round AND rsc.side = rps.side"
	got, err := ExpandMetricMacros("{{SIDE_CLASS_JOIN:rsc:rps}}")
	if err != nil {
		t.Fatalf("expand: %v", err)
	}
	if got != raw {
		t.Errorf("expand =\n%q\nwant\n%q", got, raw)
	}
}

// TestMacroSideClassJoinAdoptionRewritesSeeds: the seeds that spelled the join inline now name the
// macro, and no inline copy is left in schema.sql. The run form of a rewritten row is unchanged.
func TestMacroSideClassJoinAdoptionRewritesSeeds(t *testing.T) {
	if strings.Contains(schemaSQL, "JOIN round_side_classes AS rsc ON rsc.match_id = rps.match_id") {
		t.Error("schema.sql still spells the side-class join inline")
	}
	s := mustOpenMemory(t)
	for _, name := range []string{"team_clutch_wins", "team_clutch_situations", "team_clutch_win_rate"} {
		var expr, run string
		if err := s.db.QueryRow(`SELECT expr, run_expr FROM metrics WHERE name = ? AND origin = 'builtin'`, name).Scan(&expr, &run); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !strings.Contains(expr, "{{SIDE_CLASS_JOIN:") {
			t.Errorf("%s: expr lacks the side-class join macro", name)
		}
		if !strings.Contains(run, "JOIN round_side_classes AS rsc ON rsc.match_id = rps.match_id AND rsc.round = rps.round AND rsc.side = rps.side") {
			t.Errorf("%s: run_expr lost the raw join", name)
		}
	}
}

// TestMacroTeamRoundUtilExpandsAndStores: the team-by-round utility statement expands with its
// aggregate, drives from the side classes (so a counted round keeps a row, 0 included), and the three
// utility metrics store the macro, not the expansion.
func TestMacroTeamRoundUtilExpandsAndStores(t *testing.T) {
	got, err := ExpandMetricMacros("{{TEAM_ROUND_UTIL:SUM(CASE WHEN ue.kind = 'smoke' THEN 1 ELSE 0 END)}}")
	if err != nil {
		t.Fatalf("expand: %v", err)
	}
	for _, want := range []string{
		"SUM(CASE WHEN ue.kind = 'smoke' THEN 1 ELSE 0 END) AS v",
		"FROM round_side_classes AS rsc LEFT JOIN tu ON tu.round = rsc.round AND tu.team = rsc.team",
		"WHERE rsc.match_id = :match_id AND rsc.team <> ''",
		"WHERE ue.match_id = :match_id AND rsc.team <> '' AND ue.thrower <> '' AND NOT is_bot_key(ue.thrower)",
		"COALESCE(tu.v, 0) AS value",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("expansion lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "{{") {
		t.Errorf("expansion left a macro: %s", got)
	}

	s := mustOpenMemory(t)
	for _, name := range []string{"team_round_util_damage", "team_round_util_blind_ms", "team_round_smokes_thrown"} {
		var expr, run string
		if err := s.db.QueryRow(`SELECT expr, run_expr FROM metrics WHERE name = ? AND origin = 'builtin'`, name).Scan(&expr, &run); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !strings.HasPrefix(expr, "{{TEAM_ROUND_UTIL:") {
			t.Errorf("%s: expr = %q, want the macro form", name, expr)
		}
		if strings.Contains(run, "{{") || !strings.Contains(run, "tu.v") {
			t.Errorf("%s: run_expr is not the expanded statement", name)
		}
	}
}
