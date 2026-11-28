package models

import "testing"

// TestRowInsufficient pins the Q20 flag: only an explicit 1, true or "1"
// marks a NULL as insufficient data; absent, zero and malformed JSON do not.
func TestRowInsufficient(t *testing.T) {
	cases := map[string]bool{
		``:                      false,
		`{}`:                    false,
		`{"insufficient":0}`:    false,
		`{"insufficient":1}`:    true,
		`{"insufficient":true}`: true,
		`{"insufficient":"1"}`:  true,
		`{"insufficient":"no"}`: false,
		`not json`:              false,
		`{"other":1}`:           false,
	}
	for in, want := range cases {
		if got := RowInsufficient(in); got != want {
			t.Errorf("RowInsufficient(%q) = %v, want %v", in, got, want)
		}
	}
}
