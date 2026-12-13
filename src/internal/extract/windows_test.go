package extract

import (
	"math"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

func TestTickSpeedRule(t *testing.T) {
	if v, ok := models.TickSpeed(100, 1, 0, 0, 101, 1, 3, 4, 64); !ok || math.Abs(v-320) > 1e-9 {
		t.Errorf("5 u in one tick at 64 Hz = %v, %v; want 320, true", v, ok)
	}
	if _, ok := models.TickSpeed(100, 1, 0, 0, 101, 2, 3, 4, 64); ok {
		t.Errorf("round change: ok = true, want false")
	}
	if _, ok := models.TickSpeed(100, 1, 0, 0, 100, 1, 3, 4, 64); ok {
		t.Errorf("non-positive step: ok = true, want false")
	}
	if _, ok := models.TickSpeed(100, 1, 0, 0, 101, 1, 3, 4, 0); ok {
		t.Errorf("unknown tick rate: ok = true, want false")
	}
}
