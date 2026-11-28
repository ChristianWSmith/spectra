package extract

import (
	"testing"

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
