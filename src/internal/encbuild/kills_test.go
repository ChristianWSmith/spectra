package encbuild

import (
	"testing"

	"github.com/ChristianWSmith/spectra/internal/encounter"
	"github.com/ChristianWSmith/spectra/internal/models"
)

// TestKillsOfSeedsFiredWeaponsAndKnives: a kill by a fired weapon or a knife seeds;
// a utility grenade, fire, the world and the bomb do not.
func TestKillsOfSeedsFiredWeaponsAndKnives(t *testing.T) {
	events := []models.Event{
		{Kind: models.EventKill, Round: 1, Tick: 10, Attacker: "100", Victim: "200", Weapon: "AK-47"},
		{Kind: models.EventKill, Round: 1, Tick: 11, Attacker: "100", Victim: "200", Weapon: models.KnifeWeapon},
		{Kind: models.EventKill, Round: 1, Tick: 12, Attacker: "100", Victim: "200", Weapon: "USP-S"},
		{Kind: models.EventKill, Round: 1, Tick: 13, Attacker: "100", Victim: "200", Weapon: "Zeus x27"},
		{Kind: models.EventKill, Round: 1, Tick: 14, Attacker: "100", Victim: "200", Weapon: "HE Grenade"},
		{Kind: models.EventKill, Round: 1, Tick: 15, Attacker: "100", Victim: "200", Weapon: "Molotov"},
		{Kind: models.EventKill, Round: 1, Tick: 16, Attacker: "100", Victim: "200", Weapon: "Incendiary Grenade"},
		{Kind: models.EventKill, Round: 1, Tick: 17, Attacker: "100", Victim: "200", Weapon: models.WorldWeapon},
		{Kind: models.EventKill, Round: 1, Tick: 18, Attacker: "100", Victim: "200", Weapon: "C4"},
		{Kind: models.EventKill, Round: 0, Tick: 19, Attacker: "100", Victim: "200", Weapon: "AK-47"},
		{Kind: models.EventKill, Round: 1, Tick: 20, Attacker: "100", Victim: "100", Weapon: "AK-47"},
		{Kind: models.EventKill, Round: 1, Tick: 21, Attacker: "", Victim: "200", Weapon: "AK-47"},
		{Kind: models.EventDamage, Round: 1, Tick: 22, Attacker: "100", Victim: "200", Weapon: "AK-47"},
	}
	got := KillsOf(events)
	want := []encounter.Kill{
		{Round: 1, Tick: 10, Killer: 100, Victim: 200},
		{Round: 1, Tick: 11, Killer: 100, Victim: 200},
		{Round: 1, Tick: 12, Killer: 100, Victim: 200},
		{Round: 1, Tick: 13, Killer: 100, Victim: 200},
	}
	if len(got) != len(want) {
		t.Fatalf("kills = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("kill %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}
