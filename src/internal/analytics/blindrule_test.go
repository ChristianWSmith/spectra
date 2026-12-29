package analytics

import (
	"reflect"
	"slices"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// blindRuleFixture: thrower T (t side) flashes E1 and E2 (ct side). E2 is blinded by two
// overlapping blinds of the same flash; T kills E2 inside the window (the blind kill), M
// (teammate on t) kills E1 inside it (the flash assist).
func blindRuleFixture() ([]models.FlashBlind, []models.Event, map[int]map[string]string) {
	dur := func(ms int) *int { return &ms }
	pairs := []models.FlashBlind{
		{FlashSeq: 1, BlindSeq: 10, Round: 1, Thrower: "T", Victim: "E1", BlindTick: 100, FlashEndTick: 500, DurMs: dur(200)},
		{FlashSeq: 1, BlindSeq: 11, Round: 1, Thrower: "T", Victim: "E2", BlindTick: 100, FlashEndTick: 500, DurMs: dur(4000)},
		{FlashSeq: 1, BlindSeq: 12, Round: 1, Thrower: "T", Victim: "E2", BlindTick: 120, FlashEndTick: 500, DurMs: dur(2000)},
		{FlashSeq: 1, BlindSeq: 13, Round: 1, Thrower: "T", Victim: "E3", BlindTick: 100, FlashEndTick: 500},
	}
	evs := []models.Event{
		{Seq: 50, Kind: models.EventKill, Tick: 300, Round: 1, Attacker: "T", Victim: "E2"},
		{Seq: 51, Kind: models.EventKill, Tick: 350, Round: 1, Attacker: "M", Victim: "E1"},
	}
	sides := map[int]map[string]string{1: {"T": "t", "M": "t", "E1": "ct", "E2": "ct", "E3": "ct"}}
	return pairs, evs, sides
}

// TestApplyBlindRuleFlags: the floor flag, the (flash, victim) group time and the
// blind / assist kill of every stored blind row.
func TestApplyBlindRuleFlags(t *testing.T) {
	pairs, evs, sides := blindRuleFixture()
	got := ApplyBlindRule(pairs, evs, sides, Config{BlindFloorMS: 300})
	seq := func(v int) *int { return &v }
	want := []models.FlashBlind{
		{FlashSeq: 1, BlindSeq: 10, Round: 1, Thrower: "T", Victim: "E1", BlindTick: 100, FlashEndTick: 500, DurMs: pairs[0].DurMs,
			Counts: false, CappedMS: 200, KilledWhileBlind: true, AssistSeq: seq(51), Killer: "M", KillerOnThrowerSide: true},
		{FlashSeq: 1, BlindSeq: 11, Round: 1, Thrower: "T", Victim: "E2", BlindTick: 100, FlashEndTick: 500, DurMs: pairs[1].DurMs,
			Counts: true, CappedMS: 6000, KilledWhileBlind: true, KillSeq: seq(50), Killer: "T", KillerIsThrower: true},
		{FlashSeq: 1, BlindSeq: 12, Round: 1, Thrower: "T", Victim: "E2", BlindTick: 120, FlashEndTick: 500, DurMs: pairs[2].DurMs,
			Counts: true, CappedMS: 6000, KilledWhileBlind: true, KillSeq: seq(50), Killer: "T", KillerIsThrower: true},
		{FlashSeq: 1, BlindSeq: 13, Round: 1, Thrower: "T", Victim: "E3", BlindTick: 100, FlashEndTick: 500, CappedMS: 0},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ApplyBlindRule =\n %+v\nwant\n %+v", got, want)
	}
}

// TestBlindFloorIsAnInputOfFlashBlindsOnly: a floor change moves the FlashBlinds
// fingerprint and no other per-match derivation's.
func TestBlindFloorIsAnInputOfFlashBlindsOnly(t *testing.T) {
	base := Config{TickRate: 64, BlindFloorMS: 300}
	moved := Config{TickRate: 64, BlindFloorMS: 450}
	before, err := Fingerprints(base)
	if err != nil {
		t.Fatal(err)
	}
	after, err := Fingerprints(moved)
	if err != nil {
		t.Fatal(err)
	}
	var changed []string
	for name := range before {
		if before[name] != after[name] {
			changed = append(changed, name)
		}
	}
	slices.Sort(changed)
	if want := []string{"FlashBlinds"}; !reflect.DeepEqual(changed, want) {
		t.Fatalf("a floor change moved %v, want %v", changed, want)
	}
}

// TestBlindTimeIsNotCapped: a single blind longer than the old 4870 ms cap keeps its
// recorded duration in the (flash, victim) group time.
func TestBlindTimeIsNotCapped(t *testing.T) {
	ms := 5170
	pairs := []models.FlashBlind{
		{FlashSeq: 7, BlindSeq: 20, Round: 1, Thrower: "T", Victim: "E1", BlindTick: 100, FlashEndTick: 500, DurMs: &ms},
	}
	got := ApplyBlindRule(pairs, nil, nil, Config{BlindFloorMS: 300})
	if len(got) != 1 || got[0].CappedMS != 5170 || !got[0].Counts {
		t.Fatalf("ApplyBlindRule = %+v, want the 5170 ms blind kept whole and counted", got)
	}
}
