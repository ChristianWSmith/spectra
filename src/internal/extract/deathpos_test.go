package extract

import (
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/golang/geo/r3"
)

// The death-position rows of one kill: the victim (alive false) at the death
// position, then each living participant at the death tick. A dead teammate
// has no row, and an alive teammate with an unknown position keeps a row
// with NULL coordinates (still alive for the traded-death denominator).
func TestKillStoresDeathPositions(t *testing.T) {
	px, py, pz := pos3(100, 200, 0)
	a := newAgg()
	a.roundStart(0, false, false, 115, "BOMB TARGET")
	a.kill(killInfo{
		tick: 100, tickRate: 64, real: true,
		killerKey: 3, killerName: "killer", killerSide: "t",
		victimKey: 2, victimName: "victim", victimSide: "ct",
		weapon: "AK-47",
		posX:   px, posY: py, posZ: pz,
		alivePos: []livingPos{
			{key: 4, pos: r3.Vector{X: 100, Y: 350, Z: 0}, known: true},
			{key: 5, known: false},
		},
	})
	if len(a.deathPositions) != 3 {
		t.Fatalf("death positions = %d rows, want 3 (victim + two alive)", len(a.deathPositions))
	}
	v := a.deathPositions[0]
	if v.SteamID != "2" || v.Alive || v.Tick != 100 || v.Round != 1 || v.X == nil || *v.X != 100 || *v.Y != 200 {
		t.Errorf("victim row = %+v, want steam 2, dead, at (100,200) on tick 100", v)
	}
	mate := a.deathPositions[1]
	if mate.SteamID != "4" || !mate.Alive || mate.X == nil || *mate.Y != 350 {
		t.Errorf("alive teammate row = %+v, want steam 4 alive at y=350", mate)
	}
	unknown := a.deathPositions[2]
	if unknown.SteamID != "5" || !unknown.Alive || unknown.X != nil || unknown.Y != nil || unknown.Z != nil {
		t.Errorf("unknown-position row = %+v, want steam 5 alive with NULL coordinates", unknown)
	}
}

// renumber maps death-position rounds onto the same dense 1..N numbering as
// the events. A discarded knife round precedes two counted rounds, so the
// counted rounds are chronological 2 and 3 until renumber; every death row
// must land in 1..N and a known death's round must equal its event round.
func TestRenumberRemapsDeathPositions(t *testing.T) {
	a := newAgg()
	a.roundStart(0, true, false, 115, "BOMB TARGET") // knife: discarded
	a.roundEnd(500, "t", "TerroristsWin", "", 64)
	a.roundStart(1000, false, false, 115, "BOMB TARGET")
	a.kill(killInfo{
		tick: 1100, tickRate: 64, real: true,
		killerKey: 3, killerName: "killer", killerSide: "t",
		victimKey: 2, victimName: "victim", victimSide: "ct",
		weapon:   "AK-47",
		alivePos: []livingPos{{key: 4, known: false}},
	})
	a.roundEnd(1500, "t", "TerroristsWin", "", 64)
	a.roundStart(2000, false, false, 115, "BOMB TARGET")
	a.kill(killInfo{
		tick: 2100, tickRate: 64, real: true,
		killerKey: 3, killerName: "killer", killerSide: "t",
		victimKey: 2, victimName: "victim", victimSide: "ct",
		weapon: "AK-47",
	})
	a.roundEnd(2500, "t", "TerroristsWin", "", 64)

	a.renumber()

	n := len(a.rounds)
	if n != 2 {
		t.Fatalf("counted rounds = %d, want 2", n)
	}
	for _, d := range a.deathPositions {
		if d.Round < 1 || d.Round > n {
			t.Errorf("death position %+v round outside 1..%d after renumber", d, n)
		}
	}
	var killRound int
	for _, e := range a.events {
		if e.Kind == models.EventKill && e.Tick == 1100 {
			killRound = e.Round
		}
	}
	if killRound != 1 {
		t.Fatalf("kill at tick 1100 round = %d, want 1", killRound)
	}
	found := false
	for _, d := range a.deathPositions {
		if d.SteamID == "2" && !d.Alive && d.Tick == 1100 {
			found = true
			if d.Round != killRound {
				t.Errorf("death round = %d, want the kill's event round %d", d.Round, killRound)
			}
		}
	}
	if !found {
		t.Error("no victim death position at tick 1100")
	}
}

// A discarded (knife/warmup) round writes no death positions.
func TestKillDiscardedWritesNoDeathPositions(t *testing.T) {
	a := newAgg()
	a.roundStart(0, true, false, 115, "BOMB TARGET")
	a.kill(killInfo{
		tick: 100, tickRate: 64, real: false,
		killerKey: 3, victimKey: 2, victimSide: "ct", killerSide: "t",
		alivePos: []livingPos{{key: 4, known: true, pos: r3.Vector{X: 1, Y: 1, Z: 1}}},
	})
	if len(a.deathPositions) != 0 {
		t.Errorf("discarded round wrote %d death positions, want 0", len(a.deathPositions))
	}
}
