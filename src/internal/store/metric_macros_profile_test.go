package store

import (
	"strings"
	"testing"
)

// TestMacroExpansions pins the text of the macros added with the profile and team metrics,
// in the run form (plain SQL), and checks that each one expands to no unknown macro.
func TestMacroExpansions(t *testing.T) {
	cases := []struct {
		macro string
		want  string
	}{
		{"{{NOT_SAME_SIDE:sa:sv}}", "NOT (COALESCE(sa.side, '') <> '' AND sa.side = sv.side)"},
		{"{{TEAM_FREE:fb}}", "NOT (COALESCE(fb.a_side, '') <> '' AND fb.a_side = fb.v_side)"},
		{"{{PROFILE_WINDOW_LIMIT}}", "CASE WHEN :window = 'all' THEN 2147483647 ELSE CAST(:window AS INTEGER) END"},
		{"{{BUY_RANK:own.class}}", "CASE own.class WHEN 'pistol' THEN 0 WHEN 'eco' THEN 1 WHEN 'hero' THEN 2 WHEN 'force' THEN 3 WHEN 'full' THEN 4 END"},
	}
	for _, c := range cases {
		got, err := ExpandMetricMacros(c.macro)
		if err != nil {
			t.Fatalf("expand %s: %v", c.macro, err)
		}
		if got != c.want {
			t.Errorf("expand %s =\n%q\nwant\n%q", c.macro, got, c.want)
		}
	}
	for _, macro := range []string{
		"{{ZSCORE:match_kpr}}",
		"{{DIM_RATE_ZERO_FILL:match_map_rounds:match_map_kills}}",
		"{{TEAM_CLASS_WIN:force}}",
		"{{PROFILE_WINDOW_SET}}",
		"{{PROFILE_BASELINE_SET}}",
		"{{PROFILE_STYLE_FOLD_CTES}}",
		"{{UNUSED_UTIL_FOLD:SMOKE}}",
	} {
		got, err := ExpandMetricMacros(macro)
		if err != nil {
			t.Fatalf("expand %s: %v", macro, err)
		}
		if strings.Contains(got, "{{") {
			t.Errorf("expand %s left a macro: %q", macro, got)
		}
	}
	if _, err := ExpandMetricMacros("{{UNUSED_UTIL_FOLD:NOPE}}"); err == nil {
		t.Errorf("an unknown UNUSED_UTIL_FOLD key expanded")
	}
}
