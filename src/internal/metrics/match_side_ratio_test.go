package metrics

import (
	"math"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/store"
)

// TestMatchSideRatioKnownAnswers pins the per-side ratio metrics (match_side_adr,
// match_side_kast_pct, match_side_kd, match_side_kda) on the rate fixture, match 1. S's
// rounds are 12 on ct (rounds 1-12) and 13 on t (rounds 13-25); S's kills by side are ct 3
// (rounds 1, 2, 4) and t 6 (13, 15, 16, 18, 21, 22); deaths ct 2 (3, 5) and t 4 (14, 17,
// 19, 20); assists ct 0 and t 1 (round 23). The ratios must equal those inputs.
func TestMatchSideRatioKnownAnswers(t *testing.T) {
	st := rateStore(t)
	storeSideRatioBases(t, st)
	ct, tt := openingKey(rateSubject, "ct"), openingKey(rateSubject, "t")

	rounds := runWeaponDuelsSeed(t, st, "match_side_rounds")
	if rounds[ct] == nil || *rounds[ct] != 12 || rounds[tt] == nil || *rounds[tt] != 13 {
		t.Fatalf("match_side_rounds S = %v, want ct 12 and t 13", rounds)
	}
	wantKnown := map[string]map[string]float64{
		"match_side_kd":  {ct: 3.0 / 2, tt: 6.0 / 4},
		"match_side_kda": {ct: 3.0 / 2, tt: 7.0 / 4},
	}
	for name, want := range wantKnown {
		got := runWeaponDuelsSeed(t, st, name)
		for k, wv := range want {
			if gv := got[k]; gv == nil || math.Abs(*gv-wv) > 1e-9 {
				t.Errorf("%s %s = %v, want %v", name, k, gv, wv)
			}
		}
	}

	// Parity with the inputs: the ratio is the numerator over the side's rounds.
	for _, p := range []struct{ metric, num string }{
		{"match_side_adr", "match_side_dmg"},
		{"match_side_kast_pct", "match_side_kast"},
	} {
		num := runWeaponDuelsSeed(t, st, p.num)
		got := runWeaponDuelsSeed(t, st, p.metric)
		for k, r := range rounds {
			if r == nil || *r <= 0 {
				continue
			}
			nv := num[k]
			gv := got[k]
			if nv == nil || gv == nil {
				t.Errorf("%s %s: missing numerator or value (num %v, got %v)", p.metric, k, nv, gv)
				continue
			}
			if want := *nv / *r; math.Abs(*gv-want) > 1e-9 {
				t.Errorf("%s %s = %v, want %v = %s / rounds", p.metric, k, *gv, want, p.num)
			}
		}
	}
}

// storeSideRatioBases stores the per-side input reads of match 1 (the ratios read them).
func storeSideRatioBases(t *testing.T, st *store.Store) {
	t.Helper()
	cfg, err := st.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	for _, name := range []string{"match_side_rounds", "match_side_kills", "match_side_deaths", "match_side_assists", "match_side_dmg", "match_side_kast"} {
		def, err := st.GetMetricByName(name)
		if err != nil {
			t.Fatalf("GetMetricByName %s: %v", name, err)
		}
		if err := RunRaw(t.Context(), st, def.ID, def.Version, cfg.RuleVersion, def.RunExpr, store.RawScope{MatchID: 1}); err != nil {
			t.Fatalf("RunRaw(%s): %v", name, err)
		}
	}
}
