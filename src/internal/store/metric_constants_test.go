package store

import (
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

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

// TestUtilityPriceConstantsMatchModels pins the six UTIL_PRICE_* constants (the SQL
// side of unused_utility_at_death) to models.UtilityPrice, the Go price table, so the
// two tables cannot drift apart.
func TestUtilityPriceConstantsMatchModels(t *testing.T) {
	cases := map[string]string{
		"UTIL_PRICE_FLASH":      "Flashbang",
		"UTIL_PRICE_SMOKE":      "Smoke Grenade",
		"UTIL_PRICE_HE":         "HE Grenade",
		"UTIL_PRICE_MOLOTOV":    "Molotov",
		"UTIL_PRICE_INCENDIARY": "Incendiary Grenade",
		"UTIL_PRICE_DECOY":      "Decoy Grenade",
	}
	for constName, item := range cases {
		c, ok := metricConstants[constName]
		if !ok {
			t.Errorf("constant %s missing from metricConstants", constName)
			continue
		}
		if want := models.UtilityPrice(item); c.Value != float64(want) {
			t.Errorf("%s = %v, models.UtilityPrice(%q) = %d", constName, c.Value, item, want)
		}
	}
}
