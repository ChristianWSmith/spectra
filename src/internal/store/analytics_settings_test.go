package store

import (
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// TestBlindFloorSettingRoundTrip: the blind floor is an analysis_settings row, seeded to
// the registry default and saved (with the rules) through SetConfig.
func TestBlindFloorSettingRoundTrip(t *testing.T) {
	s := openMem(t)
	c, err := s.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	if c.BlindFloorMS != 300 {
		t.Fatalf("seeded BlindFloorMS = %v, want the 300 ms default", c.BlindFloorMS)
	}
	c.BlindFloorMS = 450
	saved, _, err := s.setConfigT(c, models.DefaultBuyLoadouts())
	if err != nil {
		t.Fatalf("SetConfig: %v", err)
	}
	if saved.BlindFloorMS != 450 {
		t.Fatalf("saved BlindFloorMS = %v, want 450", saved.BlindFloorMS)
	}
	if again, err := s.GetConfig(); err != nil || again.BlindFloorMS != 450 {
		t.Fatalf("re-read BlindFloorMS = %v, %v", again.BlindFloorMS, err)
	}
}
