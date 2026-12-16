package store

import (
	"database/sql"
	"fmt"
	"sort"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// The pairing rule's two spellings must agree with the read itself: the
// matrix below is the audit's hand-verified cross-shape table, RefPairReads
// is the rule the save-side invalidation consults, and the rows a
// reference scope actually serves are what both sides describe. One
// disagreement fails here, so neither side can drift silently.

// pairingMatrix lists, per downstream shape, the upstream unit shapes a
// metric('…') reference under that downstream reads (the 5 x 5 cell set:
// every downstream x every upstream, readable or not).
var pairingMatrix = map[RefShape][]RefShape{
	RefShapeLibrary: {RefShapeLibrary},
	RefShapeMatch:   {RefShapeMatch},
	RefShapeRound:   {RefShapeMatch, RefShapeRound},
	RefShapeMap:     {RefShapeMap, RefShapeMatch},
	RefShapeSteam:   {RefShapeSteam, RefShapeMatch},
}

// pairingMarker names one upstream unit's stored row in the fixture below:
// the (subject_key, match_id) pair a reference-scope read returns for it.
func pairingMarker(up RefShape) string {
	switch up {
	case RefShapeLibrary:
		return "u_library|0"
	case RefShapeMap:
		return "u_map|0"
	case RefShapeSteam:
		return "u_steam|0"
	case RefShapeMatch:
		return "u_steam|7701" // the player's per-match row of the ready match
	case RefShapeRound:
		return "u_round|7701"
	}
	return ""
}

// pairingDownScopes are the five downstream shapes as the reads spell them.
func pairingDownScopes() []struct {
	name  string
	binds map[string]sqlVal
} {
	return []struct {
		name  string
		binds map[string]sqlVal
	}{
		{"library", map[string]sqlVal{}},
		{"match", map[string]sqlVal{"match_id": {expr: "7701"}}},
		{"round", map[string]sqlVal{"match_id": {expr: "7701"}, "round": {expr: "3"}}},
		{"map", map[string]sqlVal{"map_name": {expr: "'de_pair'"}}},
		{"steam", map[string]sqlVal{"steam_id": {expr: "'u_steam'"}}},
	}
}

// pairingShapeOf binds the downstream scope's shape to the shape its binds
// select (the precedence refScopeSQL applies).
func pairingShapeOf(name string) RefShape {
	switch name {
	case "library":
		return RefShapeLibrary
	case "match":
		return RefShapeMatch
	case "round":
		return RefShapeRound
	case "map":
		return RefShapeMap
	default:
		return RefShapeSteam
	}
}

// TestRefScopeServesExactlyThePairingMatrix pins the pairing rule against
// the READ side: for every downstream shape x upstream unit shape, the rows
// freshValueSQL's reference scope serves over one stored row per unit shape
// are exactly the cells the matrix calls readable — and RefPairReads says
// the same for all 25 cells.
func TestRefScopeServesExactlyThePairingMatrix(t *testing.T) {
	s := mustOpenMemory(t)
	up, err := s.SaveMetricWithDeps(models.MetricRow{
		Name: "pairing_upstream", Title: "pairing_upstream", Expr: rawLibExpr, Origin: "user",
	}, nil, false)
	if err != nil {
		t.Fatalf("SaveMetricWithDeps: %v", err)
	}
	if err := s.SetMetricTouched(up.ID, []string{"events"}); err != nil {
		t.Fatalf("SetMetricTouched: %v", err)
	}
	// The ready match the map reference's match pool reads.
	if _, err := s.db.Exec(`INSERT INTO matches (id, path, sha256, size, map, status)
		VALUES (7701, '/seed/pairing.dem', 'pairing', 1, 'de_pair', 'ready')`); err != nil {
		t.Fatalf("seed match: %v", err)
	}
	// One fresh row per upstream unit shape. The match unit's subject is the
	// player the steam-shaped read binds, so a steam reference reads that
	// per-match row (the matrix's steam x match cell) exactly as a career
	// reference reads its own unit.
	insert := func(subject string, matchID int64, steam string, round int, mapName string) {
		t.Helper()
		if _, err := s.db.Exec(
			`INSERT INTO metric_values (metric_id, match_id, subject_key, dim, value, metric_version,
			 scope_steam_id, scope_round, scope_map) VALUES (?, ?, ?, '', 1, ?, ?, ?, ?)`,
			up.ID, matchID, subject, up.Version, steam, round, mapName); err != nil {
			t.Fatalf("insert unit row %s/%d: %v", subject, matchID, err)
		}
	}
	insert("u_library", 0, "", 0, "")
	insert("u_map", 0, "", 0, "de_pair")
	insert("u_steam", 0, "u_steam", 0, "")
	insert("u_steam", 7701, "", 0, "")
	insert("u_round", 7701, "", 3, "")

	for _, down := range pairingDownScopes() {
		q, args := freshValueSQL(freshRead{
			scope:      scopeRef,
			metricName: "pairing_upstream",
			binds:      down.binds,
		})
		// The scopeRef builder returns the reference as an expression
		// (production embeds it as a subquery); wrap it to run standalone.
		// s.query is the fenced read (SetMetricTouched above enqueues
		// without waiting): the fresh-value predicate reads metrics.version.
		rows, err := s.query("SELECT * FROM "+q, args...)
		if err != nil {
			t.Fatalf("reference read (%s): %v", down.name, err)
		}
		got := map[string]bool{}
		for rows.Next() {
			var subject string
			var matchID sql.NullInt64
			var dim, value, patch, extracted any
			if err := rows.Scan(&subject, &dim, &value, &matchID, &patch, &extracted); err != nil {
				rows.Close()
				t.Fatalf("scan (%s): %v", down.name, err)
			}
			got[fmt.Sprintf("%s|%d", subject, matchID.Int64)] = true
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			t.Fatalf("reference read (%s): %v", down.name, err)
		}
		rows.Close()

		want := map[string]bool{}
		for _, up := range pairingMatrix[pairingShapeOf(down.name)] {
			want[pairingMarker(up)] = true
		}
		if !sameStringSet(got, want) {
			t.Errorf("reference scope (%s) served %v, want %v", down.name, keysOf(got), keysOf(want))
		}
	}

	// The rule itself says the same for every one of the 25 cells.
	downs := []RefShape{RefShapeLibrary, RefShapeMatch, RefShapeRound, RefShapeMap, RefShapeSteam}
	ups := []RefShape{RefShapeLibrary, RefShapeMatch, RefShapeRound, RefShapeMap, RefShapeSteam}
	for _, d := range downs {
		for _, u := range ups {
			want := false
			for _, readable := range pairingMatrix[d] {
				if readable == u {
					want = true
				}
			}
			if got := RefPairReads(d, u); got != want {
				t.Errorf("RefPairReads(down=%v, up=%v) = %v, want %v", d, u, got, want)
			}
		}
	}
}

func sameStringSet(a, b map[string]bool) bool {
	if len(a) != len(b) {
		return false
	}
	for k := range a {
		if !b[k] {
			return false
		}
	}
	return true
}

func keysOf(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
