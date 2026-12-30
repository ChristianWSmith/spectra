package rules

import (
	"reflect"
	"testing"
)

// TestRegulationLengthIsTheMatchsOwn: the switch, team and money-reset cadence follow the match's
// mp_maxrounds. A non-default value (30) moves the half and the OT boundaries; the golden value
// (24) keeps the cadence the goldens were pinned on.
func TestRegulationLengthIsTheMatchsOwn(t *testing.T) {
	if got := FlipIndexes(40, 1, 30); !reflect.DeepEqual(got, []int{15}) {
		t.Errorf("FlipIndexes(40, 1, 30) = %v, want [15] (the half of 30)", got)
	}
	if got := FlipIndexes(40, 2, 30); !reflect.DeepEqual(got, []int{15, 33}) {
		t.Errorf("FlipIndexes(40, 2, 30) = %v, want [15 33] (OT starts after 30 + 3)", got)
	}
	if got := MoneyResetIndexes(40, 30); !reflect.DeepEqual(got, []int{15, 30, 33, 36, 39}) {
		t.Errorf("MoneyResetIndexes(40, 30) = %v, want [15 30 33 36 39]", got)
	}
	if got := FlipIndexes(40, 2, 24); !reflect.DeepEqual(got, []int{12, 27}) {
		t.Errorf("golden FlipIndexes(40, 2, 24) = %v, want [12 27]", got)
	}
}

// TestUnknownRegulationDerivesNothing: an unknown regulation length (reg 0, the convar absent from
// the demo) derives no switch, no team and no money reset: nothing is assumed.
func TestUnknownRegulationDerivesNothing(t *testing.T) {
	if got := FlipIndexes(40, 2, 0); got != nil {
		t.Errorf("FlipIndexes with unknown regulation = %v, want nil", got)
	}
	if got := MoneyResetIndexes(40, 0); got != nil {
		t.Errorf("MoneyResetIndexes with unknown regulation = %v, want nil", got)
	}
	for _, side := range []string{"ct", "t"} {
		if got := TeamKeyAt(side, 20, 40, 2, 0); got != "" {
			t.Errorf("TeamKeyAt(%s) with unknown regulation = %q, want empty (no guessed team)", side, got)
		}
	}
}

// TestIsSwitchRoundFollowsTheRegulation: the online switch check takes the match's own
// regulation length. At 30 rounds the half switch is index 15 and the OT switch 33 (30 + 3);
// the golden 24 keeps 12 and 27. An unknown regulation assumes no switch round.
func TestIsSwitchRoundFollowsTheRegulation(t *testing.T) {
	for _, idx := range []int{15, 33, 36} {
		if !IsSwitchRound(idx, 30) {
			t.Errorf("IsSwitchRound(%d, 30) = false, want true", idx)
		}
	}
	for _, idx := range []int{12, 27} {
		if IsSwitchRound(idx, 30) {
			t.Errorf("IsSwitchRound(%d, 30) = true, want false (not a switch for 30 rounds)", idx)
		}
	}
	if !IsSwitchRound(12, 24) || !IsSwitchRound(27, 24) || IsSwitchRound(15, 24) {
		t.Errorf("golden 24 cadence changed: want 12 and 27 switches only")
	}
	if IsSwitchRound(15, 0) || IsSwitchRound(12, 0) {
		t.Errorf("unknown regulation (0) must assume no switch round")
	}
}
