package rules

import (
	"reflect"
	"testing"
)

func TestMoneyResetIndexes(t *testing.T) {
	cases := map[int][]int{
		0:  nil,
		12: nil,
		13: {12},
		24: {12},
		25: {12, 24},
		28: {12, 24, 27},
		31: {12, 24, 27, 30},
	}
	for n, want := range cases {
		if got := MoneyResetIndexes(n); !reflect.DeepEqual(got, want) {
			t.Errorf("MoneyResetIndexes(%d) = %v, want %v", n, got, want)
		}
	}
}
