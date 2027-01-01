package integration_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/analytics"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// TestGoldenClutchesStayInTheLiveRound pins the clutch rule to the round's live
// ticks on every golden demo (owner report, de_nuke round 2: a T player's 1v1
// "won" with the bomb column a dash). The round ended on the bomb's detonation
// (tick 16892); the world kill of the last T came 35 ticks later, and that
// post-round death made the 1v1 that starts it. No clutch may start after its
// round's end tick, and the round-2 row the report names is gone; the 1v2 the
// round really had (Magnojezzz, from the T's 2nd death) stays, ending at the
// round end.
func TestGoldenClutchesStayInTheLiveRound(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping golden-demo parse in -short mode")
	}
	path := "../../../golden/de_nuke.dem.zst"
	if skip, reason := shouldSkip(path); skip {
		t.Skip(reason)
	}
	m := parseGoldenDemo(t, path)
	st, err := store.Open(filepath.Join(t.TempDir(), "clutch_postround.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = st.Close() }()
	id, err := st.CreateMatchRow(path, "sha-clutch-postround", 0)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	if err := st.SaveExtracted(id, m); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	cfg := analytics.ConfigFrom(models.AnalysisConfig{
		TradeWindowS:     5.0,
		TradeOppDistance: store.DefaultConfig.TradeOppDistance,
		VisGridN:         store.DefaultConfig.VisGridN, VisRequired: store.DefaultConfig.VisRequired, VisMaxDistance: store.DefaultConfig.VisMaxDistance,
	}, defaultBuy(), 0)
	if err := analytics.PublishLiveFingerprints(st); err != nil {
		t.Fatalf("PublishLiveFingerprints: %v", err)
	}
	if err := analytics.ComputeContextDeferCareer(context.Background(), st, id, cfg, nil); err != nil {
		t.Fatalf("ComputeContextDeferCareer: %v", err)
	}
	clutches, err := st.ClutchRows(id)
	if err != nil {
		t.Fatalf("ClutchRows: %v", err)
	}
	rounds, err := st.GetRoundInfos(id)
	if err != nil {
		t.Fatalf("GetRoundInfos: %v", err)
	}
	endOf := make(map[int]int, len(rounds))
	for _, r := range rounds {
		endOf[r.Number] = r.EndTick
	}
	var round2 []models.Clutch
	for _, c := range clutches {
		if end := endOf[c.Round]; end > 0 && c.StartTick > end {
			t.Errorf("round %d: clutch of %s starts at tick %d, after the round's end tick %d", c.Round, c.Name, c.StartTick, end)
		}
		if c.Round == 2 {
			round2 = append(round2, c)
		}
	}
	if len(round2) != 1 || round2[0].Name != "Magnojezzz" || round2[0].Size != 2 || round2[0].StartTick != 13840 {
		t.Fatalf("round 2 clutches = %+v, want only Magnojezzz's 1v2 from tick 13840", round2)
	}
	if round2[0].EndTick != 16892 || round2[0].Won {
		t.Errorf("round 2 1v2 ends at %d won=%v, want the round end 16892, lost", round2[0].EndTick, round2[0].Won)
	}
}
