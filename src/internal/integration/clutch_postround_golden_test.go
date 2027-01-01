package integration_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/analytics"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// TestGoldenClutchesRoundTwoBombOutcome pins the golden de_nuke round 2 to the
// owner's report: rinory wins a 1v1 there, and the bomb column reads the
// detonation that ended the round (exploded), not a dash. The round ends when
// the next round starts or the match ends, not at the point's tick, so a kill
// after the detonation is still part of the round.
func TestGoldenClutchesRoundTwoBombOutcome(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping golden-demo parse in -short mode")
	}
	path := "../../../golden/de_nuke.dem.zst"
	if skip, reason := shouldSkip(path); skip {
		t.Skip(reason)
	}
	m := parseGoldenDemo(t, path)
	st, err := store.Open(filepath.Join(t.TempDir(), "clutch_round2.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = st.Close() }()
	id, err := st.CreateMatchRow(path, "sha-clutch-round2", 0)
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
	var found *models.Clutch
	for i, c := range clutches {
		if c.Round == 2 && c.Name == "rinory" && c.Size == 1 && c.Won {
			found = &clutches[i]
		}
	}
	if found == nil {
		t.Fatalf("round 2 has no won 1v1 for rinory; clutches = %+v", clutches)
	}
	if found.BombState != "exploded" {
		t.Errorf("round 2 rinory 1v1 bomb state = %q, want %q (the bomb detonated that round)", found.BombState, "exploded")
	}
}
