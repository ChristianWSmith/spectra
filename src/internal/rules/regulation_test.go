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
