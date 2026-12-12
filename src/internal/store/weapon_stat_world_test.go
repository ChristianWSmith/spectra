package store

import (
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// The World boundary (models.WorldWeapon): a STATISTIC partitioned by
// weapon never yields a "World" row — every by-weapon seed carries the
// NOT_WORLD exclusion — while an EVENT read keeps its World rows: they
// record what happened (the round-detail kill rows, the feed, the kill
// tags). Both halves run over ONE fixture that contains the World
// pseudo-weapon, so the criterion is pinned mechanically on each side.
// The macro's own byte-exact expansion is pinned in
// seed_macro_catalog_test.go (NOT_WORLD).

// worldEvents appends the two shapes a demo stores for the World
// pseudo-weapon to a fixture's events: a World self-kill (attacker ==
// victim, the fall/environmental death) and fall damage (attacker
// empty). The self-kill is the row that USED to surface: the loose
// by-weapon seeds group every event of a human attacker, so the
// (player, "World") group existed with a zero value.
func worldEvents(evs []aimEvent) []aimEvent {
	return append(evs,
		aimEvent{tick: 70000, round: 1, kind: "kill", attacker: "100", victim: "100", weapon: models.WorldWeapon},
		aimEvent{tick: 70100, round: 1, kind: "damage", attacker: "", victim: "100", weapon: models.WorldWeapon},
	)
}

// TestWeaponStatSeedsExcludeWorld runs every match-scope statistic
// partitioned by weapon over the fixture with the World rows and
// requires no subject's dims to contain World — while the real weapon
// still comes out (the filter drops World, not the table).
func TestWeaponStatSeedsExcludeWorld(t *testing.T) {
	s := openMem(t)
	wins, evs := aimFixture()
	seedAimMatch(t, s, wins, worldEvents(evs))
	id := onlyMatchID(t, s)

	byWeapon := []string{
		"match_weapon_kills",
		"match_weapon_headshots",
		"match_weapon_damage",
		"match_weapon_shots",
		"match_weapon_hits",
		"match_weapon_head_accuracy",
		"match_kills_by_weapon",
		"match_aim_ttd_ms_by_weapon",
		"match_aim_ttk_ms_by_weapon",
		"match_opening_best_weapon",
	}
	sawRealWeapon := false
	for _, name := range byWeapon {
		rows := matchAimWeaponRows(t, s, name, id)
		for subj, dims := range rows {
			if _, ok := dims[models.WorldWeapon]; ok {
				t.Errorf("%s yields a World row for subject %s", name, subj)
			}
			for w := range dims {
				if w != models.WorldWeapon {
					sawRealWeapon = true
				}
			}
		}
	}
	// The pin must not pass vacuously: the fixture's AK-47 rows come out.
	if !sawRealWeapon {
		t.Fatal("no by-weapon seed yielded a real weapon row — the fixture is empty")
	}
	kills := matchAimWeaponRows(t, s, "match_weapon_kills", id)
	if _, ok := kills["100"]["AK-47"]; !ok {
		t.Errorf("match_weapon_kills has no AK-47 row for the shooter: %v", kills["100"])
	}
}

// TestEventReadsKeepWorldRows is the other half of the boundary: the
// event read (the kill rows the round detail and the feed render)
// returns the World self-kill — an event surface records what happened.
func TestEventReadsKeepWorldRows(t *testing.T) {
	s := openMem(t)
	wins, evs := aimFixture()
	seedAimMatch(t, s, wins, worldEvents(evs))
	id := onlyMatchID(t, s)

	rows, err := s.GetEvents(models.EventFilter{MatchID: id, Kind: models.EventKill})
	if err != nil {
		t.Fatalf("GetEvents: %v", err)
	}
	found := false
	for _, r := range rows {
		if r.Weapon == models.WorldWeapon && r.Attacker == r.Victim && r.Victim == "100" {
			found = true
		}
	}
	if !found {
		t.Errorf("the event read dropped the World self-kill: %d kill rows returned", len(rows))
	}
}
