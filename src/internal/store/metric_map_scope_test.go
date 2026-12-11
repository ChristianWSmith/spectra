package store

import "testing"

// TestScopeOfBindsMap: a statement that reads :map_name is map-scoped; the
// career and match scopes keep their binds.
func TestScopeOfBindsMap(t *testing.T) {
	cases := []struct {
		binds []string
		want  string
	}{
		{[]string{":map_name"}, "map"},
		{[]string{":steam_id"}, "profile"},
		{[]string{":match_id"}, "match"},
		{nil, "match"},
	}
	for _, c := range cases {
		if got := ScopeOfBinds(c.binds); got != c.want {
			t.Errorf("ScopeOfBinds(%v) = %q, want %q", c.binds, got, c.want)
		}
	}
}

// TestRefShapeOfExprMapKey: a statement that reads :map_name classifies as
// the map shape — keyed by map, not by match or player.
func TestRefShapeOfExprMapKey(t *testing.T) {
	got := refShapeOfExpr("SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM matches WHERE status = 'ready' AND map = :map_name")
	if got != RefShapeMap {
		t.Errorf("refShapeOfExpr(map) = %v, want the map shape", got)
	}
}
