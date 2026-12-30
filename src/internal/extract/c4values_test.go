package extract

import (
	"encoding/json"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// detailOf decodes one stored event's detail_json into a map.
func detailOf(t *testing.T, ev models.Event) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(ev.DetailJSON), &m); err != nil {
		t.Fatalf("detail %q: %v", ev.DetailJSON, err)
	}
	return m
}

func floatPtr(v float64) *float64 { return &v }

// TestPlantTimerStampedAtFrameEnd: the plant timer is read when the planted
// entity exists (the frame end), and lands on the bomb_planted row's detail as
// c4TimerS. A non-default timer (45) is honoured, not replaced by 40.
func TestPlantTimerStampedAtFrameEnd(t *testing.T) {
	a := newAgg()
	a.bombPlanted(500, "A", 76561198000000001, "planter", true, nil, nil, nil)
	a.resolvePlantedC4(floatPtr(45))

	var plant *models.Event
	for i := range a.events {
		if a.events[i].Kind == models.EventBombPlant {
			plant = &a.events[i]
		}
	}
	if plant == nil {
		t.Fatal("no bomb_planted row")
	}
	if got := detailOf(t, *plant)["c4TimerS"]; got != 45.0 {
		t.Errorf("c4TimerS = %v, want 45", got)
	}
}

// TestPlantTimerUnknownHasNoKey: a timer that is not readable at the frame end
// leaves the row without c4TimerS (unknown), never a default of 40.
func TestPlantTimerUnknownHasNoKey(t *testing.T) {
	a := newAgg()
	a.bombPlanted(500, "A", 76561198000000001, "planter", true, nil, nil, nil)
	a.resolvePlantedC4(nil)

	if _, ok := detailOf(t, a.events[0])["c4TimerS"]; ok {
		t.Errorf("c4TimerS present on an unknown timer: %s", a.events[0].DetailJSON)
	}
}

// TestDefuseLengthPerAttempt: each defuse start carries its own defuseS (10 for
// a no-kit attempt, 5 with a kit, or a non-default value); nil leaves the key
// out.
func TestDefuseLengthPerAttempt(t *testing.T) {
	a := newAgg()
	a.bombDefuseStart(900, "B", 76561198000000002, "defuser", false, floatPtr(10))
	a.bombDefuseStart(950, "B", 76561198000000002, "defuser", true, floatPtr(7))
	a.bombDefuseStart(980, "B", 76561198000000002, "defuser", false, nil)

	if got := detailOf(t, a.events[0])["defuseS"]; got != 10.0 {
		t.Errorf("no-kit defuseS = %v, want 10", got)
	}
	if got := detailOf(t, a.events[1])["defuseS"]; got != 7.0 {
		t.Errorf("kit defuseS = %v, want 7 (not the golden 5)", got)
	}
	if _, ok := detailOf(t, a.events[2])["defuseS"]; ok {
		t.Errorf("defuseS present on an unknown length: %s", a.events[2].DetailJSON)
	}
}
