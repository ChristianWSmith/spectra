package metrics

import (
	"reflect"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// upstreamUnits must agree with the pairing rule the save-side invalidation
// consults (store.RefPairReads): the read gate lists upstream units for a
// pairing exactly when the rule calls it readable, and the units it lists
// are the ones that pairing names. The rule itself is pinned against the
// reference read in store's ref_pairing_test.go, so these two pins chain:
// reference read ⇄ rule ⇄ read gate.
func TestUpstreamUnitsFollowThePairingMatrix(t *testing.T) {
	const (
		matchID = 95
		steam   = "76561198000000951"
		mapName = "de_pairx"
	)
	st := seededStoreWith(t, `
INSERT INTO matches (id, path, sha256, size, map, status) VALUES
 (95, '/seed/pair95.dem', 'p95', 1, 'de_pairx', 'ready');
INSERT INTO players (match_id, steam_id, name, is_bot, side) VALUES (95, '76561198000000951', 'pair', 0, 'ct');
`)
	g := InstallReadGate(st)

	downs := []struct {
		name string
		sc   store.RawScope
	}{
		{"library", store.RawScope{}},
		{"match", store.RawScope{MatchID: matchID}},
		{"round", store.RawScope{MatchID: matchID, Round: 3}},
		{"map", store.RawScope{Map: mapName}},
		{"steam", store.RawScope{SteamID: steam}},
	}
	ups := []struct {
		name  string
		binds []string
		shape store.RefShape
	}{
		{"library", nil, store.RefShapeLibrary},
		{"match", []string{":match_id"}, store.RefShapeMatch},
		{"round", []string{":match_id", ":round"}, store.RefShapeRound},
		{"map", []string{":map_name"}, store.RefShapeMap},
		{"steam", []string{":steam_id"}, store.RefShapeSteam},
	}
	// The enumeration each readable pairing must name (the fixtures above:
	// one ready match on the map, one human player in it).
	wantUnits := map[string][]store.RawScope{
		"library|library": {{}},
		"match|match":     {{MatchID: matchID}},
		"round|match":     {{MatchID: matchID}},
		"round|round":     {{MatchID: matchID, Round: 3}},
		"map|map":         {{Map: mapName}},
		"map|match":       {{MatchID: matchID}},
		"steam|steam":     {{SteamID: steam}},
		"steam|match":     {{MatchID: matchID}},
	}

	for _, d := range downs {
		for _, u := range ups {
			up := &unitPlan{row: models.MetricRow{Name: "up_" + u.name}, binds: u.binds}
			units, err := g.upstreamUnits(up, d.sc)
			if err != nil {
				t.Fatalf("upstreamUnits(down=%s, up=%s): %v", d.name, u.name, err)
			}
			want, readable := wantUnits[d.name+"|"+u.name]
			// The pairing rule and the test's own table must both call it.
			if rule := store.RefPairReads(store.ScopeShape(d.sc), u.shape); rule != readable {
				t.Fatalf("pairing rule (down=%s, up=%s) = %v, want %v (test table)", d.name, u.name, rule, readable)
			}
			if (len(units) > 0) != readable {
				t.Errorf("upstreamUnits(down=%s, up=%s) = %v, want readable=%v", d.name, u.name, units, readable)
				continue
			}
			if readable && !reflect.DeepEqual(units, want) {
				t.Errorf("upstreamUnits(down=%s, up=%s) = %v, want %v", d.name, u.name, units, want)
			}
		}
	}
}
