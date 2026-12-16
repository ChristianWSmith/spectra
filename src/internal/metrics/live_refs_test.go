package metrics

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/store"
)

// openMetricStore opens a temp store file, seeds two matches on two maps and
// the given metric rows (name, run_expr) through a second handle, and returns
// the store with the read gate installed. The read-only connection needs a
// file, as in TestLiveScopeMapBind.
func openMetricStore(t *testing.T, metrics map[string]string) *store.Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), "live_refs.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() {
		_ = st.CloseRO()
		_ = st.Close()
	})
	InstallReadGate(st)
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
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
	for i, mp := range []string{"de_mirage", "de_dust2"} {
		if _, err := tx.Exec(`INSERT INTO matches (id, path, sha256, size, map, status, side_switches) VALUES (?, ?, ?, 1024, ?, 'ready', 0)`, i+1, "live-refs-"+mp+".dem", "live-refs-sha-"+mp, mp); err != nil {
			t.Fatalf("seed match: %v", err)
		}
	}
	for name, runExpr := range metrics {
		if _, err := tx.Exec(`INSERT INTO metrics (name, title, expr, run_expr, origin) VALUES (?, ?, ?, ?, 'user')`, name, name, runExpr, runExpr); err != nil {
			t.Fatalf("seed metric %s: %v", name, err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("seed commit: %v", err)
	}
	return st
}

// TestLiveMetricRefRefused (was TestRunLiveRefExpandsMapFilter,
// TestExpandLiveRefsText and TestRunLiveRefCycle). The live engine inlined a
// metric('x') reference's SQL under the live binds. A stored reference carries
// no live scope (refScopeSQL reads a value for the player, whatever its window,
// map, side or baseline), so a live read of a metric that references another
// metric is refused, and so is a self-reference. The map filter's known answers
// (2 for all, 1 for de_mirage) are asserted on the stored metric in
// TestLiveScopeMapBind.
func TestLiveMetricRefRefused(t *testing.T) {
	st := openMetricStore(t, map[string]string{
		"mapcount": "SELECT :steam_id AS subject_key, '' AS dim, COUNT(*) AS value FROM matches WHERE :map = 'all' OR map = :map",
		"viaref":   "SELECT subject_key, dim, value FROM metric('mapcount')",
		"selfref":  "SELECT :steam_id AS subject_key, '' AS dim, COUNT(*) AS value FROM metric('selfref')",
	})
	scope := LiveScope{SteamID: "76561198000000001", Window: "all", Map: "all", Side: "all", Baseline: "none"}
	for _, name := range []string{"viaref", "selfref"} {
		_, err := readLiveRows(st, name, scope)
		if err == nil || !strings.Contains(err.Error(), "a live metric can't read metric(") {
			t.Fatalf("read %s err = %v, want the live metric() refusal", name, err)
		}
	}
}
