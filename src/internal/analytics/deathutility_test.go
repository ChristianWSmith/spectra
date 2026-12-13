package analytics

import (
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// TestDeathUtilityValuesAtExtractedPrices: every counted death gets a row;
// a held kind is valued at the extracted price, a death holding nothing is
// 0 in every column, and an unpriced held kind is NULL (never $0) with the
// total NULL too.
func TestDeathUtilityValuesAtExtractedPrices(t *testing.T) {
	cfg := Config{UtilityPrices: map[string]int{"Flashbang": 200, "HE Grenade": 300}}
	deaths := []models.DeathRef{{Round: 2, SteamID: "b"}, {Round: 1, SteamID: "a"}, {Round: 1, SteamID: "a"}}
	inv := []models.DeathInventoryItem{
		{Round: 1, SteamID: "a", Kind: "util", Item: "Flashbang"},
		{Round: 1, SteamID: "a", Kind: "util", Item: "Flashbang"},
		{Round: 1, SteamID: "a", Kind: "util", Item: "HE Grenade"},
		{Round: 1, SteamID: "a", Kind: "primary", Item: "AK-47"},
		{Round: 2, SteamID: "b", Kind: "util", Item: "Smoke Grenade"},
	}
	got := DeathUtility(cfg, deaths, inv)
	if len(got) != 2 {
		t.Fatalf("rows = %d, want one per counted death (the duplicate collapses)", len(got))
	}
	a := got[0]
	if a.SteamID != "a" || a.Counts[0] != 2 || a.Counts[2] != 1 {
		t.Fatalf("player a counts = %+v", a)
	}
	if *a.Values[0] != 400 || *a.Values[2] != 300 || *a.Total != 700 {
		t.Errorf("player a values %v total %v, want 400/300 total 700", derefAll(a.Values[:]), *a.Total)
	}
	b := got[1]
	if b.Values[1] != nil || b.Total != nil {
		t.Errorf("unpriced smoke held: value %v total %v, want NULL/NULL", b.Values[1], b.Total)
	}
	if *b.Values[0] != 0 || b.Counts[1] != 1 {
		t.Errorf("player b flash value %v counts %v", *b.Values[0], b.Counts)
	}
}

func derefAll(ps []*int) []int {
	out := make([]int, len(ps))
	for i, p := range ps {
		if p != nil {
			out[i] = *p
		}
	}
	return out
}
