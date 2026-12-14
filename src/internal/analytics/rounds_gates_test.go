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
	rounds := []RoundInfo{{Number: 1, Winner: "ct", StartTick: 100}, {Number: 2, Winner: "ct", StartTick: 500}}
	events := []models.Event{
		ev(0, 400, 1, models.EventKill, "L", "L", withWeapon(models.WorldWeapon)),
		ev(1, 400, 1, models.EventDisconnect, "L", ""),
	}
	sides := map[int]map[string]string{
		1: {"K": "ct", "L": "t"}, // L was in round 1 (left mid-round)
		2: {"K": "ct"},           // L is gone by round 2's freeze end
	}
	got := testPlayerRounds(events, rounds, players, testCfg, sides, nil)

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

// TestPlayerRoundsNonLeaverKeepsRowWithoutSample pins that the presence gate
// is leaver-only: J never disconnected, so a counted round whose freeze-end
// sample omits J still keeps J's row (the pre-2026-11-28 behaviour).
func TestPlayerRoundsNonLeaverKeepsRowWithoutSample(t *testing.T) {
	players := []PlayerRef{
		{SteamID: "K", Name: "Kim", Side: "ct"},
		{SteamID: "J", Name: "Jo", Side: "t"},
	}
	rounds := []RoundInfo{{Number: 1, Winner: "ct", StartTick: 100}, {Number: 2, Winner: "ct", StartTick: 500}}
	sides := map[int]map[string]string{
		1: {"K": "ct", "J": "t"},
		2: {"K": "ct"}, // J missing from a sampled round, but J never left
	}
	got := testPlayerRounds(nil, rounds, players, testCfg, sides, nil)

	var j []int
	for _, r := range got {
		if r.SteamID == "J" {
			j = append(j, r.Round)
		}
	}
	if len(j) != 2 || j[0] != 1 || j[1] != 2 {
		t.Fatalf("non-leaver J rounds = %v, want [1 2] (no presence gate for non-leavers)", j)
	}
}

// TestPlayerRoundsLeaverPresentUntilDisconnect pins partial attendance: L
// disconnects mid-round 2 (tick 700). L keeps rows for rounds 1 and 2 (round 2
// started before the disconnect) and has none for round 3, which starts after
// it and has no sample for L. K is present throughout.
func TestPlayerRoundsLeaverPresentUntilDisconnect(t *testing.T) {
	players := []PlayerRef{
		{SteamID: "K", Name: "Kim", Side: "ct"},
		{SteamID: "L", Name: "Lee", Side: "t"},
	}
	rounds := []RoundInfo{
		{Number: 1, Winner: "ct", StartTick: 100},
		{Number: 2, Winner: "t", StartTick: 500},
		{Number: 3, Winner: "ct", StartTick: 900},
	}
	events := []models.Event{
		ev(0, 700, 2, models.EventDisconnect, "L", ""),
	}
	sides := map[int]map[string]string{
		1: {"K": "ct", "L": "t"},
		2: {"K": "ct", "L": "t"},
		3: {"K": "ct"},
	}
	got := testPlayerRounds(events, rounds, players, testCfg, sides, nil)

	var l, k []int
	for _, r := range got {
		switch r.SteamID {
		case "L":
			l = append(l, r.Round)
		case "K":
			k = append(k, r.Round)
		}
	}
	if len(l) != 2 || l[0] != 1 || l[1] != 2 {
		t.Errorf("leaver L rounds = %v, want [1 2] (present until the disconnect, absent after)", l)
	}
	if len(k) != 3 {
		t.Errorf("K rounds = %v, want [1 2 3]", k)
	}
}

// TestPlayerRoundsLeaverSelfKillGivesNoAssist pins owner ruling 2026-11-28:
// the leaver's disconnect self-kill gives NO assist credit to anyone, even a
// cross-team assister on the row. The assister A (ct) dies later in round 1
// to E (t), so A's KAST depends only on the assist: with no assist credit A
// has no K, A, T or S and KAST is false. (PlayerRounds feeds the assist map
// into KAST's A component; Assists itself is a store fold.)
func TestPlayerRoundsLeaverSelfKillGivesNoAssist(t *testing.T) {
	players := []PlayerRef{
		{SteamID: "A", Name: "Ava", Side: "ct"},
		{SteamID: "E", Name: "Eve", Side: "t"},
		{SteamID: "L", Name: "Lee", Side: "t"},
	}
	rounds := []RoundInfo{{Number: 1, Winner: "t", StartTick: 100}}
	events := []models.Event{
		ev(0, 400, 1, models.EventKill, "L", "L", withWeapon(models.WorldWeapon), withAssister("A")),
		ev(1, 400, 1, models.EventDisconnect, "L", ""),
		ev(2, 600, 1, models.EventKill, "E", "A"),
	}
	sides := map[int]map[string]string{1: {"A": "ct", "E": "t", "L": "t"}}
	got := testPlayerRounds(events, rounds, players, testCfg, sides, nil)
	byID := map[string]PlayerRound{}
	for _, r := range got {
		byID[r.SteamID] = r
	}
	if a, ok := byID["A"]; !ok {
		t.Fatalf("no row for assister A")
	} else if a.KAST {
		t.Errorf("assister A KAST = true, want false: the leaver's self-kill must give A no assist")
	}
	if l, ok := byID["L"]; !ok {
		t.Fatalf("no row for leaver L")
	} else if l.KAST {
		t.Errorf("leaver L KAST = true, want false (the self-kill is their death, not survival)")
	}
}
