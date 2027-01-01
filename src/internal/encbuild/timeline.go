package encbuild

import (
	"github.com/ChristianWSmith/spectra/internal/encounter"
	"github.com/ChristianWSmith/spectra/internal/models"
)

// ShotsOf returns the weapon_fire events the build seeds from: a counted round
// with a parseable shooter (the rule the import's shot seeds applied).
func ShotsOf(events []models.Event) []encounter.Shot {
	var shots []encounter.Shot
	for _, e := range events {
		if e.Kind != "weapon_fire" || e.Round <= 0 || e.Attacker == "" {
			continue
		}
		id, ok := parseSteamID(e.Attacker)
		if !ok {
			continue
		}
		shots = append(shots, encounter.Shot{Round: e.Round, Tick: e.Tick, Shooter: id})
	}
	return shots
}

// KillsOf returns the kills the kill seeds read: a counted round, a killer and
// a victim that parse as steam ids and differ, and a weapon the player fires or
// a knife (models.IsPrimaryWeapon, IsSecondaryWeapon, KnifeWeapon). A utility
// grenade (HE, fire), the world and the bomb do not seed: a grenade kill says
// nothing about the victim being in view. Sides and sight are decided by the
// window build, not here.
func KillsOf(events []models.Event) []encounter.Kill {
	var kills []encounter.Kill
	for _, e := range events {
		if e.Kind != models.EventKill || e.Round <= 0 || e.Attacker == "" || e.Victim == "" || e.Attacker == e.Victim {
			continue
		}
		if !models.IsPrimaryWeapon(e.Weapon) && !models.IsSecondaryWeapon(e.Weapon) && e.Weapon != models.KnifeWeapon {
			continue
		}
		killer, ok1 := parseSteamID(e.Attacker)
		victim, ok2 := parseSteamID(e.Victim)
		if !ok1 || !ok2 {
			continue
		}
		kills = append(kills, encounter.Kill{Round: e.Round, Tick: e.Tick, Killer: killer, Victim: victim})
	}
	return kills
}

// RoundSpan is one round's stored number and tick range (the rounds table).
type RoundSpan struct {
	Number       int
	StartTick    int
	RoundEndTick int
}

// RoundRangesOf maps each counted round to its tick span: the stored
// round_end_tick (the tick before the next round's start; the last round to
// the match's final tick). The win tick never bounds a round.
func RoundRangesOf(rounds []RoundSpan) map[int]encounter.Range {
	out := make(map[int]encounter.Range, len(rounds))
	for _, r := range rounds {
		out[r.Number] = encounter.Range{Start: r.StartTick, End: r.RoundEndTick}
	}
	return out
}
