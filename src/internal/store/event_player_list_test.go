package store

import (
	"reflect"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// TestGetEventsSteamIDList pins the list form of the player filter (the
// team drill-down): SteamIDs with one id is exactly the single SteamID
// clause, several ids match attacker OR victim over the set, blanks drop,
// and KillRole narrows kill rows to the listed attackers/victims only.
// Fixture (store_test.go TestGetEventsFilters): 100 attacks 200 in seq 0,
// 1 (kill, damage) and 200 kills 100 in seq 2; seq 3 is damage by 200.
func TestGetEventsSteamIDList(t *testing.T) {
	s := openMem(t)
	id := saveTestMatch(t, s, "/d/list.dem", "sha-events-list", time.Now())

	seqs := func(f models.EventFilter) []int {
		t.Helper()
		f.MatchID = id
		rows, err := s.GetEvents(f)
		if err != nil {
			t.Fatalf("GetEvents(%+v): %v", f, err)
		}
		out := []int{}
		for _, r := range rows {
			out = append(out, r.Seq)
		}
		return out
	}

	single := seqs(models.EventFilter{SteamID: "100"})
	if len(single) != 3 {
		t.Fatalf("single steam=100 seqs = %v, want 3 rows", single)
	}
	cases := []struct {
		name string
		f    models.EventFilter
		want []int
	}{
		{"one-element list == single id", models.EventFilter{SteamIDs: []string{"100"}}, single},
		{"list with blanks drops them", models.EventFilter{SteamIDs: []string{"", "100", ""}}, single},
		{"player AND team must agree (player on list)", models.EventFilter{SteamID: "100", SteamIDs: []string{"100", "200"}}, single},
		{"player AND team must agree (player off list)", models.EventFilter{SteamID: "200", SteamIDs: []string{"100"}}, []int{}},
		{"empty non-nil list admits nobody", models.EventFilter{SteamIDs: []string{}}, []int{}},
		{"blank-only list admits nobody", models.EventFilter{SteamIDs: []string{""}}, []int{}},
		{"both players = every involved row (round_end has no player)", models.EventFilter{SteamIDs: []string{"100", "200"}}, []int{0, 1, 2, 3}},
		{"list of an absent id = empty", models.EventFilter{SteamIDs: []string{"999"}}, []int{}},
		{"kills by listed attackers", models.EventFilter{SteamIDs: []string{"100"}, Kind: models.EventKill, KillRole: "attacker"}, []int{0}},
		{"kills by a listed victim role", models.EventFilter{SteamIDs: []string{"100"}, Kind: models.EventKill, KillRole: "victim"}, []int{2}},
		{"kill role with player off list", models.EventFilter{SteamID: "200", SteamIDs: []string{"100"}, Kind: models.EventKill, KillRole: "attacker"}, []int{}},
		{"kill role, both listed players", models.EventFilter{SteamIDs: []string{"100", "200"}, Kind: models.EventKill, KillRole: "attacker"}, []int{0, 2}},
		{"kill role keeps damage either-endpoint", models.EventFilter{SteamIDs: []string{"100"}, KillRole: "victim"}, seqs(models.EventFilter{SteamID: "100", KillRole: "victim"})},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := seqs(tc.f)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("seqs = %v, want %v", got, tc.want)
			}
		})
	}
}
