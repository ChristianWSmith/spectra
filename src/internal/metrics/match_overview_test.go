package metrics

import (
	"fmt"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/store"
)

// zLiteral is a raw statement of one match z-score: the given (subject, value) rows, dim ”.
// The overview seeds read the eight z-scores through metric(), so the test stores them first.
func zLiteral(rows map[string]float64) string {
	var parts []string
	for subj, v := range rows {
		parts = append(parts, fmt.Sprintf("SELECT '%s' AS subject_key, '' AS dim, %v AS value", subj, v))
	}
	if len(parts) == 0 {
		return "SELECT '' AS subject_key, '' AS dim, NULL AS value WHERE 0"
	}
	return strings.Join(parts, " UNION ALL ")
}

// TestMatchOverviewKnownAnswer pins the Overview's stored composite on the weapon duels fixture
// (match 1 subjects A, B and C). The eight z-scores are stored as known values:
//
//	A: kpr 1.5, dpr 0, adr -0.5, kast 0.5      -> score 1.5 (0 and -0.5 count in the sum)
//	B: adr 2                                    -> score 2
//	C: no z-score                               -> no score row, no favourable row
//
// match_overview_fav keeps the z-scores above zero, dim = the z metric: A kpr 1.5 and kast 0.5, B adr 2.
func TestMatchOverviewKnownAnswer(t *testing.T) {
	st := weaponDuelsStore(t)
	cfg, err := st.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	z := map[string]map[string]float64{
		"match_kpr_z":  {wdA: 1.5},
		"match_dpr_fz": {wdA: 0},
		"match_adr_z":  {wdA: -0.5, wdB: 2},
		"match_kast_z": {wdA: 0.5},
	}
	for _, name := range []string{"match_kpr_z", "match_dpr_fz", "match_apr_z", "match_adr_z", "match_kast_z", "match_opening_success_z", "match_trade_rate_z", "match_clutch_wins_z"} {
		def, err := st.GetMetricByName(name)
		if err != nil {
			t.Fatalf("GetMetricByName %s: %v", name, err)
		}
		if err := RunRaw(t.Context(), st, def.ID, def.Version, cfg.RuleVersion, zLiteral(z[name]), store.RawScope{MatchID: 1}); err != nil {
			t.Fatalf("RunRaw(%s): %v", name, err)
		}
	}
	f := func(v float64) *float64 { return &v }
	wantWeaponDuels(t, "match_overview_score", runWeaponDuelsSeed(t, st, "match_overview_score"), map[string]*float64{
		wdA + "|": f(1.5),
		wdB + "|": f(2),
	})
	wantWeaponDuels(t, "match_overview_fav", runWeaponDuelsSeed(t, st, "match_overview_fav"), map[string]*float64{
		wdA + "|match_kpr_z":  f(1.5),
		wdA + "|match_kast_z": f(0.5),
		wdB + "|match_adr_z":  f(2),
	})
}
