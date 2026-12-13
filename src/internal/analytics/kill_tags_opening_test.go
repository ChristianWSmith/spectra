package analytics

import (
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// TestKillTagsOpeningCarriesTradedAndWeapon: the opening row stores whether its
// kill was answered (Traded: a traded row of the same kill exists) and the kill's
// weapon (kill_tags.traded / weapon, read by the opening metrics in place of the
// traded self-join and the events join). Answered and unanswered openings.
func TestKillTagsOpeningCarriesTradedAndWeapon(t *testing.T) {
	players := []PlayerRef{
		{SteamID: "A", Side: "ct"}, {SteamID: "B", Side: "ct"},
		{SteamID: "X", Side: "t"}, {SteamID: "Y", Side: "t"},
	}
	// Round 1: A opens on X with an AWP; Y (X's teammate) answers A inside the window.
	// Round 2: B opens on Y with a deagle and nobody answers.
	rounds := []RoundInfo{{Number: 1, Winner: "ct"}, {Number: 2, Winner: "ct"}}
	events := []models.Event{
		ev(0, 100, 1, models.EventKill, "A", "X", withWeapon("AWP")),
		ev(1, 150, 1, models.EventKill, "Y", "A", withWeapon("AK-47")),
		ev(2, 1000, 2, models.EventKill, "B", "Y", withWeapon("Deagle")),
	}
	got := allKillTags(events, rounds, testCfg, players, exactSides(rounds, players))
	openings := map[int]KillTag{}
	for _, e := range got {
		if e.Kind == KindOpening {
			openings[e.Round] = e
		}
	}
	if o, ok := openings[1]; !ok || !o.Traded || o.Weapon != "AWP" {
		t.Errorf("round 1 opening = %+v, want traded with weapon AWP", o)
	}
	if o, ok := openings[2]; !ok || o.Traded || o.Weapon != "Deagle" {
		t.Errorf("round 2 opening = %+v, want untraded with weapon Deagle", o)
	}
}
