package metrics

import "testing"

// TestParseWindow: a window is a positive integer or 'all'. Durations, zero,
// signs, leading zeros and values past MaxWindow are refused.
func TestParseWindow(t *testing.T) {
	ok := []string{"all", "1", "30", "2147483647"}
	for _, w := range ok {
		got, err := ParseWindow(w)
		if err != nil || got != w {
			t.Fatalf("ParseWindow(%q) = %q, %v; want it accepted", w, got, err)
		}
	}
	bad := []string{"", "0", "-1", "+5", "030", "30m", "90d", "last 30", "ALL", "2147483648", "99999999999999999999", "3.5", " 30"}
	for _, w := range bad {
		if _, err := ParseWindow(w); err == nil {
			t.Fatalf("ParseWindow(%q) accepted; want a refusal", w)
		}
	}
}

// TestParseBaseline: the four baseline values, nothing else.
func TestParseBaseline(t *testing.T) {
	for _, b := range []string{"all_other", "previous", "same_map", "none"} {
		if got, err := ParseBaseline(b); err != nil || got != b {
			t.Fatalf("ParseBaseline(%q) = %q, %v", b, got, err)
		}
	}
	for _, b := range []string{"", "own", "own-map", "All_Other", "all"} {
		if _, err := ParseBaseline(b); err == nil {
			t.Fatalf("ParseBaseline(%q) accepted", b)
		}
	}
}

// TestScopeBindCombinations: previous needs a window count, same_map needs a
// map, and the other pairings are fine.
func TestScopeBindCombinations(t *testing.T) {
	base := LiveScope{Window: "30", Map: "de_mirage", Side: "all", Mode: "all", Baseline: "previous"}
	if err := checkLiveScopeBinds(base); err != nil {
		t.Fatalf("previous after 30: %v", err)
	}
	w := base
	w.Window = "all"
	if err := checkLiveScopeBinds(w); err == nil {
		t.Fatal("previous after all accepted")
	}
	m := LiveScope{Window: "all", Map: "all", Side: "all", Mode: "all", Baseline: "same_map"}
	if err := checkLiveScopeBinds(m); err == nil {
		t.Fatal("same_map with map all accepted")
	}
	m.Map = "de_mirage"
	if err := checkLiveScopeBinds(m); err != nil {
		t.Fatalf("same_map on a map: %v", err)
	}
}
