package analytics

import (
	"reflect"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// TestEntryStreaksRule pins the entry and streak rule over two rounds:
//   - round 1: 10 (ct) kills 20 (t), the round's first kill: 10 takes the entry
//     kill and 20 the entry death; 10 kills 21 (streak 2); the teamkill 11 over
//     10 is no kill credit and still ends 10's streak; 21 kills 10 (no entry death
//     for 10, since 20 is the first-death victim);
//   - round 2: 20 kills 10 first, so 20 takes the entry kill and 10 the entry
//     death; 10 kills 20 after, keeping 10's best streak at 2.
func TestEntryStreaksRule(t *testing.T) {
	ev := func(seq, round int, atk, vic string) models.Event {
		return models.Event{Seq: seq, Round: round, Kind: models.EventKill, Attacker: atk, Victim: vic, Weapon: "AK-47"}
	}
	sides := map[int]map[string]string{
		1: {"10": "ct", "11": "ct", "20": "t", "21": "t"},
		2: {"10": "ct", "11": "ct", "20": "t", "21": "t"},
	}
	events := []models.Event{
		ev(1, 1, "10", "20"),
		ev(2, 1, "10", "21"),
		ev(3, 1, "11", "10"),
		ev(4, 1, "21", "10"),
		ev(5, 2, "20", "10"),
		ev(6, 2, "10", "20"),
	}
	credits := KillCredit(events, sides)
	rounds, players := EntryStreaks(events, credits)
	wantRounds := []models.RoundEntry{
		{Round: 1, FirstKill: "10", FirstDeath: "20"},
		{Round: 2, FirstKill: "20", FirstDeath: "10"},
	}
	if !reflect.DeepEqual(rounds, wantRounds) {
		t.Fatalf("round entries = %+v, want %+v", rounds, wantRounds)
	}
	got := map[string]models.PlayerStreak{}
	for _, p := range players {
		got[p.SteamID] = p
	}
	want := map[string]models.PlayerStreak{
		"10": {SteamID: "10", EntryKills: 1, EntryDeaths: 1, BestStreak: 2},
		"20": {SteamID: "20", EntryKills: 1, EntryDeaths: 1, BestStreak: 1},
		"21": {SteamID: "21", EntryKills: 0, EntryDeaths: 0, BestStreak: 1},
	}
	for steam, w := range want {
		if got[steam] != w {
			t.Errorf("player %s = %+v, want %+v", steam, got[steam], w)
		}
	}
}
