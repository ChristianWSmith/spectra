package metrics

import (
	"testing"

	"github.com/ChristianWSmith/spectra/internal/store"
)

// Known-answer test for the profile utility career rows (DESIGN.md 5.11, P7).
//
// Corpus A is the utility fixture (utility_metrics_test.go header): one match
// (id 1), four rounds for F (utilSubject) and M (utilMate). Its hand-derived
// per-match inputs for F are: flash successes 2, enemies blinded 4, enemy blind
// time 15270 ms, flashes thrown 10, HE damage 40 over five HE, utility damage
// 41 (HE 40 + en-route 1), blind kills 2, flash assists 3, self-flashes 1. M
// threw no flashes and no HE, so M has no stored utility damage row.
//
// With one match, each career ratio is the per-match numerator over the
// per-match denominator (sum over one match). Expected:
//
//	career_flash_success_rate          F 2 / 10 = 0.2     M NULL (no flashes)
//	career_enemies_blinded_per_flash   F 4 / 10 = 0.4     M NULL
//	career_team_flash_rate             F 1 / 10 = 0.1     M NULL
//	career_enemy_blind_time_per_flash  F 15270 ms / 1000 / 10 = 1.527   M NULL
//	career_blind_kills                 F 2               M 0
//	career_flash_assists               F 3               M 0
//	career_self_flashes                F 1               M 0
//	career_he_damage_per_he            F 40 / 5 = 8      M NULL (no HE)
//	career_utility_damage_per_round    F 40 / 4 = 10  M NULL (no utility thrown — the same dash as career_he_damage_per_he)
//	career_flashes_thrown              F 10              M 0
//
// Corpus B is the thrown fixture (utility_thrown_test.go header): one match,
// two rounds, players A and B. Expected:
//
//	career_smokes_thrown     A 3   B 1
//	career_he_thrown         A 2   B 0
//	career_molotovs_thrown   A 0   B 1
//	career_decoys_thrown     A 1   B 0
//	career_flashes_thrown    A 0   B 0
//	career_unused_utility_per_round
//	    A: list value held at its two deaths 300 + 50 + 300 + 400 = 1050, over
//	       two rounds = 525.
//	    B: no deaths, so 0 held over two rounds = 0 (a sum, not a NULL dash).
//
// Each subject is read through the career statement the way the profile reads
// it: the stored match values first, then one run per player.
func TestProfileUtilityCareerKnownAnswer(t *testing.T) {
	st := utilStore(t)
	cases := []struct {
		name string
		want map[string]*float64
	}{
		{"career_flash_success_rate", clutchDims(
			utilSubject+"|", 0.2, utilMate+"|", nil)},
		{"career_enemies_blinded_per_flash", clutchDims(
			utilSubject+"|", 0.4, utilMate+"|", nil)},
		{"career_team_flash_rate", clutchDims(
			utilSubject+"|", 0.1, utilMate+"|", nil)},
		{"career_enemy_blind_time_per_flash", clutchDims(
			utilSubject+"|", 1.527, utilMate+"|", nil)},
		{"career_blind_kills", clutchDims(utilSubject+"|", 2, utilMate+"|", 0)},
		{"career_flash_assists", clutchDims(utilSubject+"|", 3, utilMate+"|", 0)},
		{"career_self_flashes", clutchDims(utilSubject+"|", 1, utilMate+"|", 0)},
		{"career_he_damage_per_he", clutchDims(
			utilSubject+"|", 8.0, utilMate+"|", nil)},
		{"career_utility_damage_per_round", clutchDims(
			utilSubject+"|", 10, utilMate+"|", nil)},
		{"career_flashes_thrown", clutchDims(utilSubject+"|", 10, utilMate+"|", 0)},
	}
	for _, c := range cases {
		expr := clutchRunExpr(t, st, c.name, "", "")
		storeMatchChain(t, st, expr, []int64{1})
		var rows []store.RawMetricRow
		for _, who := range []string{utilSubject, utilMate} {
			rows = append(rows, rawPreviewSteamRows(t, st, expr, who)...)
		}
		wantClutch(t, c.name, clutchValues(rows, ""), c.want)
	}
}

func TestProfileUtilityCareerThrownKnownAnswer(t *testing.T) {
	st := thrownStore(t)
	cases := []struct {
		name string
		want map[string]*float64
	}{
		{"career_smokes_thrown", clutchDims(thrownA+"|", 3, thrownB+"|", 1)},
		{"career_he_thrown", clutchDims(thrownA+"|", 2, thrownB+"|", 0)},
		{"career_molotovs_thrown", clutchDims(thrownA+"|", 0, thrownB+"|", 1)},
		{"career_decoys_thrown", clutchDims(thrownA+"|", 1, thrownB+"|", 0)},
		{"career_flashes_thrown", clutchDims(thrownA+"|", 0, thrownB+"|", 0)},
		{"career_unused_utility_per_round", clutchDims(thrownA+"|", 525.0, thrownB+"|", 0.0)},
	}
	for _, c := range cases {
		expr := clutchRunExpr(t, st, c.name, "", "")
		storeMatchChain(t, st, expr, []int64{1})
		var rows []store.RawMetricRow
		for _, who := range []string{thrownA, thrownB} {
			rows = append(rows, rawPreviewSteamRows(t, st, expr, who)...)
		}
		wantClutch(t, c.name, clutchValues(rows, ""), c.want)
	}
}
