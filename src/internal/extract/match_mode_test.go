package extract

import (
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// TestMatchMode: the mode is the larger side's count of distinct non-bot
// players, as NvN. Bots, unsided players and duplicates do not count.
func TestMatchMode(t *testing.T) {
	side := func(n int, s string) []models.Player {
		out := make([]models.Player, 0, n)
		for i := range n {
			out = append(out, models.Player{SteamID: s + string(rune('a'+i)), Side: s})
		}
		return out
	}
	cases := []struct {
		name    string
		players []models.Player
		want    string
	}{
		{"5v5", append(side(5, "ct"), side(5, "t")...), "5v5"},
		{"wingman", append(side(2, "ct"), side(2, "t")...), "2v2"},
		{"bots do not count", append(append(side(5, "ct"), side(4, "t")...), models.Player{SteamID: "b", Side: "t", IsBot: true}), "5v5"},
		{"no sided players", []models.Player{{SteamID: "x"}}, ""},
		{"no players", nil, ""},
	}
	for _, c := range cases {
		if got := matchMode(c.players); got != c.want {
			t.Errorf("%s: matchMode = %q, want %q", c.name, got, c.want)
		}
	}
}
