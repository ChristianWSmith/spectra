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

// TestBindsOfMapKey: a map-bound metric is keyed by map, not by match or player.
func TestBindsOfMapKey(t *testing.T) {
	m, s, mp := bindsOf("SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM matches WHERE status = 'ready' AND map = :map_name")
	if m || s || !mp {
		t.Errorf("bindsOf(map) = match %v steam %v map %v, want only map", m, s, mp)
	}
}
