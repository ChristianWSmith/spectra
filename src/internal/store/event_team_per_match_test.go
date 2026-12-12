package store

import (
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// TestEventTeamFilterUsesEachRowsMatchSwitches pins the Team clause of a
// multi-match event read (ForEachEventsForMatches). Two matches carry the
// same player ending on ct; match A has an even side-switch count (ct is
// the start identity) and match B an odd one (ct started as t). A Team=ct
// filter over both matches must keep only A's kill, never apply B's parity
// to A (or A's to B).
func TestEventTeamFilterUsesEachRowsMatchSwitches(t *testing.T) {
	s := openMem(t)
	ids := make([]int64, 0, 2)
	for _, c := range []struct {
		path, sha string
		switches  int
	}{
		{"/d/team-even.dem", "sha-team-even", 0},
		{"/d/team-odd.dem", "sha-team-odd", 1},
	} {
		id := saveTestMatch(t, s, c.path, c.sha, time.Now())
		em := testExtracted(c.sha, time.Now())
		em.Match.SideSwitches = c.switches
		em.Players = []models.Player{{SteamID: "100", Name: "alice", Side: "ct"}}
		em.PlayerStats = []models.PlayerStats{{SteamID: "100", Name: "alice", Side: "ct"}}
		em.Events = []models.Event{
			{Tick: 10, Round: 1, Kind: models.EventKill, Attacker: "100", Victim: "200", Weapon: "ak47"},
		}
		if err := s.SaveExtracted(id, em); err != nil {
			t.Fatalf("SaveExtracted(%s): %v", c.sha, err)
		}
		ids = append(ids, id)
	}
	evenID, oddID := ids[0], ids[1]

	collect := func(f models.EventFilter) map[int64]int {
		t.Helper()
		got := map[int64]int{}
		err := s.ForEachEventsForMatches(f, ids, func(rows []MatchEventRow) error {
			for _, r := range rows {
				got[r.MatchID]++
			}
			return nil
		})
		if err != nil {
			t.Fatalf("ForEachEventsForMatches(%+v): %v", f, err)
		}
		return got
	}

	// ct is the identity of the even match's ct-ender and not of the odd
	// match's (whose ct-ender started as t).
	if got := collect(models.EventFilter{Team: "ct"}); got[evenID] != 1 || got[oddID] != 0 {
		t.Errorf("Team=ct over both matches = %v, want only match %d", got, evenID)
	}
	if got := collect(models.EventFilter{Team: "t"}); got[oddID] != 1 || got[evenID] != 0 {
		t.Errorf("Team=t over both matches = %v, want only match %d", got, oddID)
	}

	// The single-match read agrees with the multi-match one.
	for _, c := range []struct {
		id   int64
		team string
		want int
	}{{evenID, "ct", 1}, {oddID, "ct", 0}, {oddID, "t", 1}, {evenID, "t", 0}} {
		rows, err := s.GetEvents(models.EventFilter{MatchID: c.id, Team: c.team})
		if err != nil {
			t.Fatalf("GetEvents(match %d, team %s): %v", c.id, c.team, err)
		}
		if len(rows) != c.want {
			t.Errorf("GetEvents(match %d, team %s) = %d rows, want %d", c.id, c.team, len(rows), c.want)
		}
	}
}
