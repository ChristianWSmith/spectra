package analytics

import (
	"github.com/ChristianWSmith/spectra/internal/models"
)

// EntryStreaks derives the round_entries and player_streaks rows from the live
// kill events and their KillCredit rows. It is THE entry and streak rule the
// scoreboard's Open K / Open D / Streak columns read.
//
// A kill counts for the streak and the entry when KillCredit says counts_as_kill
// (a real enemy kill: attacker set, attacker not the victim, not same-side on the
// round's freeze-end sides). Every kill's victim, counted or not, ends the
// victim's streak (a death resets it, a teamkill and a suicide too). Within a
// round, in event order:
//
//	first kill       the round's first counted kill: round_entries gets the
//	                 killer and the victim, and the killer gets an entry kill
//	entry death      a counted kill whose victim is the round's first-kill victim
//	                 (the first kill itself included) gives that victim an entry death
//	streak           the killer's streak grows; best_streak is its maximum
//
// Event order is seq order (the caller passes the live events in seq order).
func EntryStreaks(events []models.Event, kills []models.KillCredit) ([]models.RoundEntry, []models.PlayerStreak) {
	credit := map[int]models.KillCredit{}
	for _, c := range kills {
		credit[c.Seq] = c
	}
	type roundState struct{ firstKill, firstDeath string }
	rounds := map[int]*roundState{}
	var roundOrder []int
	streak := map[string]int{}
	type playerAgg struct{ ek, ed, best int }
	players := map[string]*playerAgg{}
	var playerOrder []string
	touch := func(steam string) *playerAgg {
		p := players[steam]
		if p == nil {
			p = &playerAgg{}
			players[steam] = p
			playerOrder = append(playerOrder, steam)
		}
		return p
	}
	for _, e := range events {
		if e.Kind != models.EventKill {
			continue
		}
		if e.Victim != "" {
			touch(e.Victim)
			streak[e.Victim] = 0
		}
		c := credit[e.Seq]
		if !c.CountsAsKill {
			continue
		}
		kp := touch(e.Attacker)
		r := rounds[e.Round]
		if r == nil {
			r = &roundState{}
			rounds[e.Round] = r
			roundOrder = append(roundOrder, e.Round)
		}
		if r.firstKill == "" {
			r.firstKill = e.Attacker
			r.firstDeath = e.Victim
			kp.ek++
		}
		if r.firstDeath != "" && r.firstDeath == e.Victim {
			touch(e.Victim).ed++
		}
		streak[e.Attacker]++
		if streak[e.Attacker] > kp.best {
			kp.best = streak[e.Attacker]
		}
	}
	entries := make([]models.RoundEntry, 0, len(roundOrder))
	for _, n := range roundOrder {
		if r := rounds[n]; r.firstKill != "" {
			entries = append(entries, models.RoundEntry{Round: n, FirstKill: r.firstKill, FirstDeath: r.firstDeath})
		}
	}
	out := make([]models.PlayerStreak, 0, len(playerOrder))
	for _, steam := range playerOrder {
		p := players[steam]
		out = append(out, models.PlayerStreak{SteamID: steam, EntryKills: p.ek, EntryDeaths: p.ed, BestStreak: p.best})
	}
	return entries, out
}
