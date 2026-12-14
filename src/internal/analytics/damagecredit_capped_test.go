package analytics

import (
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// TestDamageCreditCappedReplay pins the HP-capped credit DamageCredit replays
// over the stored facts (raw dmg, victim health after the hit):
//   - a hit credits at most the victim's remaining HP, replayed in seq order
//     (60 on a full-HP victim, then 80 into 40 HP credits 40, then a downed
//     victim credits 0);
//   - a row with no victim, or no damage, moves nothing;
//   - the health of a new round starts every player back at 100.
func TestDamageCreditCappedReplay(t *testing.T) {
	ev := func(seq, round int, atk, vic string, dmg, healthAfter int) models.Event {
		return models.Event{Seq: seq, Round: round, Kind: models.EventDamage, Attacker: atk, Victim: vic, Dmg: dmg, VictimHealth: healthAfter}
	}
	events := []models.Event{
		ev(1, 1, "a", "v", 60, 40),
		ev(2, 1, "b", "v", 80, 0),
		ev(3, 1, "a", "v", 50, 0),
		ev(4, 1, "a", "", 30, 0),
		ev(5, 2, "a", "v", 50, 50),
	}
	got := DamageCredit(events, nil, nil)
	want := []int{60, 40, 0, 0, 50}
	if len(got) != len(want) {
		t.Fatalf("rows = %d, want %d", len(got), len(want))
	}
	for i, w := range want {
		if got[i].Capped != w {
			t.Errorf("row %d Capped = %d, want %d", i, got[i].Capped, w)
		}
	}
}
