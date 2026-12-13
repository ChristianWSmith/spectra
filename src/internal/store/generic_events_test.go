package store

import (
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// TestGetEventsFilterMatrix: every optional filter ANDs into the shared
// whereClause builder — each narrows the base result set to the expected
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
		{"weapon ak47", func() models.EventFilter { f := base(); f.Weapon = "ak47"; return f }(), 2},
		{"steam id attacker/victim", func() models.EventFilter { f := base(); f.SteamID = "100"; return f }(), 3},
		{"headshot only", func() models.EventFilter { f := base(); f.HeadshotOnly = true; return f }(), 2},
		// Round range: inclusive, partial, 0 = open on that side (round 0
		// is never a bound to clamp to — see TestGetEventsRoundRange for
		// the negative/partial behavior over multi-round data).
		{"round 1..1", func() models.EventFilter { f := base(); f.RoundFrom, f.RoundTo = 1, 1; return f }(), 5},
		{"round min only", func() models.EventFilter { f := base(); f.RoundFrom = 1; return f }(), 5},
		{"round max only", func() models.EventFilter { f := base(); f.RoundTo = 1; return f }(), 5},
		{"round bounds open (0/0)", func() models.EventFilter { f := base(); f.RoundFrom, f.RoundTo = 0, 0; return f }(), 5},
		{"round range past the data", func() models.EventFilter { f := base(); f.RoundFrom = 2; return f }(), 0},
		// Distance range: same partial-range rule over the event's own
		// distance column (fixture distances: 12.5, 0, 0, 0, 0).
		{"distance min only", func() models.EventFilter { f := base(); f.DistanceMin = 12.5; return f }(), 1},
		{"distance max only", func() models.EventFilter { f := base(); f.DistanceMax = 12; return f }(), 4},
		{"distance both bounds", func() models.EventFilter { f := base(); f.DistanceMin = 1; f.DistanceMax = 20; return f }(), 1},
		{"limit 2", func() models.EventFilter { f := base(); f.Limit = 2; return f }(), 2},
		{"offset 3", func() models.EventFilter { f := base(); f.Offset = 3; return f }(), 2},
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
