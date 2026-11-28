package analytics

import (
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// PlayerRounds stat-gate rulings: no self-kill is ever kill credit (lead
// 2026-11-17), a disconnect-time World self-kill is the leaver's death and a
// leaver has rows only for the rounds they were in (ruling 2026-11-28), and
// bots carry no per-round rows. Seeded []models.Event only — the repro demo is never a
// test dependency.

// TestPlayerRoundsLeaverDeathAndPresence pins the leaver rules (ruling
// 2026-11-28). L (t) leaves in round 1: a World self-kill on the disconnect
// tick is L's death in round 1 (not a kill credit for anyone, not a suicide
// row that would hide the death), and L has a row for round 1 only, because
// the freeze-end sample of round 2 no longer lists L. K (ct) is present in
// both rounds.
func TestPlayerRoundsLeaverDeathAndPresence(t *testing.T) {
	players := []PlayerRef{
		{SteamID: "K", Name: "Kim", Side: "ct"},
		{SteamID: "L", Name: "Lee", Side: "t"},
	}
	rounds := []RoundInfo{{Number: 1, Winner: "ct"}, {Number: 2, Winner: "ct"}}
	events := []models.Event{
		ev(0, 400, 1, models.EventKill, "L", "L", withWeapon(WorldWeapon)),
		ev(1, 400, 1, models.EventDisconnect, "L", ""),
	}
	sides := map[int]map[string]string{
		1: {"K": "ct", "L": "t"}, // L was in round 1 (left mid-round)
		2: {"K": "ct"},           // L is gone by round 2's freeze end
	}
	got := PlayerRounds(events, rounds, players, testCfg, sides, nil)

	var leaver []PlayerRound
	var kim []PlayerRound
	for _, r := range got {
		switch r.SteamID {
		case "L":
			leaver = append(leaver, r)
		case "K":
			kim = append(kim, r)
		}
	}
	if len(leaver) != 1 || leaver[0].Round != 1 {
		t.Fatalf("leaver rows = %+v, want exactly round 1 (present for the round they left in only)", leaver)
	}
	if leaver[0].KAST {
		t.Errorf("leaver round 1 KAST = true, want false (the self-kill is their death, not survival)")
	}
	if len(kim) != 2 {
		t.Fatalf("K rows = %d, want 2 (present in both rounds)", len(kim))
	}
	// K survives both rounds (the leaver's self-kill is not K's death), so
	// K is KAST by survival in both; K gets no kill from the self-kill.
	for _, r := range kim {
		if !r.KAST {
			t.Errorf("K round %d KAST = false, want true (survived: the self-kill is not K's death)", r.Round)
		}
	}
}
