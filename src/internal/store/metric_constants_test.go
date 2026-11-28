package store

import "testing"

func TestExpandMetricMacrosConstants(t *testing.T) {
	got, err := ExpandMetricMacros("SELECT {{CONST:TEAMMATE_MIN_ROUNDS}} AS a, {{CONST:MATCHUP_MIN_MATCHES}} AS b")
	if err != nil {
		t.Fatalf("expand: %v", err)
	}
	if want := "SELECT 30 AS a, 3 AS b"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if _, err := ExpandMetricMacros("SELECT {{CONST:NO_SUCH_CONST}}"); err == nil {
		t.Fatal("unknown constant name: want error, got nil")
	}
}
