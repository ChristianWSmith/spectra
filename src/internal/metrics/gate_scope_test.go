package metrics

import (
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/store"
)

// TestGateScopeBinds: the live-only binds pass the gate when supplied,
// refuse as unsupplied otherwise, and are refused at save.
func TestGateScopeBinds(t *testing.T) {
	q := "SELECT :steam_id AS subject_key, '' AS dim, COUNT(*) AS value FROM matches WHERE :map = 'all' OR map = :map AND :window = 'all' AND :side = :side AND :mode = :mode"
	supplied := map[string]bool{":steam_id": true, ":map": true, ":window": true, ":side": true, ":mode": true}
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

	_, perr, err = GateSQL(q, lookupOf(), map[string]bool{":steam_id": true, ":window": true, ":side": true, ":mode": true})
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
