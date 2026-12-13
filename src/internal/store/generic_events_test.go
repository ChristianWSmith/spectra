package store

import (
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// TestGetEventsFilterMatrix: every optional filter ANDs into the shared
// eventWhere builder — each narrows the base result set to the expected
// rows, and an empty one adds no clause.
func TestGetEventsFilterMatrix(t *testing.T) {
	s := openMem(t)
	id := saveTestMatch(t, s, "/d/ev.dem", "sha-event-filters", time.Now())

	base := func() models.EventFilter {
		return models.EventFilter{MatchID: id, Limit: 0}
	}
	// Fixture: kill(ak47, hs, dmg 100), damage(ak47, 30), kill(awp, hs),
	// bomb_planted, round_end — all round 1.
	cases := []struct {
		name string
		f    models.EventFilter
		want int
	}{
		{"all rounds (both bounds open)", base(), 5},
		{"kind kill", func() models.EventFilter { f := base(); f.Kind = "kill"; return f }(), 2},
		{"steam id attacker/victim", func() models.EventFilter { f := base(); f.SteamID = "100"; return f }(), 3},
		{"limit 2", func() models.EventFilter { f := base(); f.Limit = 2; return f }(), 2},
		// Kinds: the multi-kind form the Replay landmark feed's categories
		// use. Non-empty Kinds takes precedence over the single Kind.
		{"kinds kill+bomb", func() models.EventFilter {
			f := base()
			f.Kinds = []string{models.EventKill, models.EventBombPlant}
			return f
		}(), 3},
		{"kinds overrides kind", func() models.EventFilter {
			f := base()
			f.Kind = models.EventKill
			f.Kinds = []string{models.EventRoundEnd}
			return f
		}(), 1},
		{"kinds empty = no clause", func() models.EventFilter {
			f := base()
			f.Kinds = []string{}
			return f
		}(), 5},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := s.GetEvents(tc.f)
			if err != nil {
				t.Fatalf("GetEvents: %v", err)
			}
			if len(got) != tc.want {
				t.Fatalf("rows = %d, want %d", len(got), tc.want)
			}
		})
	}
}
