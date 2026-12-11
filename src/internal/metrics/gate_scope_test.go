package metrics

import (
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/store"
)

// TestGateScopeBinds: the live-only binds pass the gate when supplied,
// refuse as unsupplied otherwise, and are refused at save.
func TestGateScopeBinds(t *testing.T) {
	q := "SELECT :steam_id AS subject_key, '' AS dim, COUNT(*) AS value FROM matches WHERE :map = 'all' OR map = :map AND :window = 'all' AND :side = :side"
	supplied := map[string]bool{":steam_id": true, ":map": true, ":window": true, ":side": true}
	g, perr, err := GateSQL(q, lookupOf(), supplied)
	if err != nil || perr != nil {
		t.Fatalf("(a) refused: %v %v", perr, err)
	}
	seen := map[string]bool{}
	for _, b := range g.Binds {
		seen[b] = true
	}
	for b := range supplied {
		if !seen[b] {
			t.Fatalf("(a) bind %s not in gate binds %v", b, g.Binds)
		}
	}

	_, perr, err = GateSQL(q, lookupOf(), map[string]bool{":steam_id": true, ":window": true, ":side": true})
	if err != nil || perr == nil || !strings.Contains(perr.Message, "isn't supplied") {
		t.Fatalf("(b) want unsupplied refusal, got %v %v", perr, err)
	}

	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	_, perr, err = CheckRawSave(st, "SELECT COUNT(*) AS value, '' AS subject_key, '' AS dim FROM matches WHERE map = :map")
	if err != nil || perr == nil || !strings.Contains(perr.Message, "isn't supplied") {
		t.Fatalf("(c) want save refusal for :map, got %v %v", perr, err)
	}
	// (d) :baseline is a live-only bind: the save refuses it the same way.
	_, perr, err = CheckRawSave(st, "SELECT COUNT(*) AS value, '' AS subject_key, '' AS dim FROM matches WHERE :baseline = 'none'")
	if err != nil || perr == nil || !strings.Contains(perr.Message, "isn't supplied") {
		t.Fatalf("(d) want save refusal for :baseline, got %v %v", perr, err)
	}
	// (e) the gate accepts :baseline when a live run supplies it.
	if _, perr, err := GateSQL("SELECT COUNT(*) AS value FROM matches WHERE :baseline = 'none'", lookupOf(), map[string]bool{":baseline": true}); err != nil || perr != nil {
		t.Fatalf("(e) live :baseline refused: %v %v", perr, err)
	}
}

// TestCheckRawShapeScopeRules pins all four scope rules checkRawShape
// documents (raw.go): the map-bind combination, the live-shape combination
// (a live bind without :steam_id, and a live bind with :match_id), the
// career-shape combination, and ":round needs :match_id" — each refused
// with ITS OWN message, so a rule that silently stops firing (or a case
// that falls through to another rule's message) fails. The accept half is
// the four legal shapes beside them: match, round grain, career, and the
// live profile shape (:steam_id with live binds and no :match_id/:round).
func TestCheckRawShapeScopeRules(t *testing.T) {
	cases := []struct {
		name    string
		binds   []string
		wantErr string // "" = accepted
	}{
		{"a map bind combined with another scope",
			[]string{":map_name", ":match_id"},
			"a map metric reads :map_name, is map-scoped, and can't also bind :steam_id, :match_id, :round or a live bind"},
		{"a live bind without :steam_id",
			[]string{":window"},
			"a live metric reads :steam_id with its window binds, and can't also bind :match_id or :round"},
		{"a live bind combined with :match_id",
			[]string{":steam_id", ":window", ":match_id"},
			"a live metric reads :steam_id with its window binds, and can't also bind :match_id or :round"},
		{":steam_id with :match_id",
			[]string{":steam_id", ":match_id"},
			"a metric that reads :steam_id is career-scoped and can't also bind :match_id or :round"},
		{":round without :match_id",
			[]string{":round"},
			":round needs :match_id (a round is one round of one match)"},
		{"match grain", []string{":match_id"}, ""},
		{"round grain", []string{":match_id", ":round"}, ""},
		{"career", []string{":steam_id"}, ""},
		{"the live profile shape", []string{":steam_id", ":window"}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := checkRawShape(tc.binds)
			if tc.wantErr == "" {
				if err != nil {
					t.Errorf("checkRawShape(%v) refused a legal scope shape: %v", tc.binds, err)
				}
				return
			}
			if err == nil {
				t.Errorf("checkRawShape(%v) accepted an out-of-scope bind combination (want %q)", tc.binds, tc.wantErr)
				return
			}
			if err.Error() != tc.wantErr {
				t.Errorf("checkRawShape(%v) = %q, want the rule's own message %q", tc.binds, err, tc.wantErr)
			}
		})
	}
}
