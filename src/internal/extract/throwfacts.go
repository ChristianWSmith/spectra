package extract

import (
	"math"

	"github.com/golang/geo/r3"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/common"
)

// Throw facts are the raw observations of how a grenade was thrown, read from the
// thrower's pawn at the last FrameDone before the projectile is created (the held
// grenade, not the projectile, carries the throw strength). Import stores only what
// the demo sampled: the raw m_flThrowStrength value, the view angles, the feet origin
// and tick, and the holder's previous sampled origin and tick. Interpretation (the
// strength bucket, the direction sector, the speed) is the analytics ThrowFacts
// derivation's. A fact the demo cannot say is absent, never guessed.

// throwFactMaxAge is the widest gap (ticks) between the thrower's snapshot and the
// throw event that still describes the throw. It picks the snapshot; it is not an
// interpretation, so it stays here.
const throwFactMaxAge = 4

// heldGrenade is one grenade holder's state at a FrameDone.
type heldGrenade struct {
	tick     int
	eq       common.EquipmentType
	pos      r3.Vector
	yaw      float64
	pitch    float64
	air      bool
	crouch   bool
	strength *float64 // m_flThrowStrength; nil when unreadable
	prevTick int      // the holder's previous snapshot's tick (hasPrev)
	prevPos  r3.Vector
	hasPrev  bool
}

// readHeldGrenade reads one holder's facts from the pawn that holds the
// grenade. ok is false only for a missing pawn or weapon.
func readHeldGrenade(pawn *common.Player, w *common.Equipment, tick int) (heldGrenade, bool) {
	if pawn == nil || w == nil {
		return heldGrenade{}, false
	}
	h := heldGrenade{
		tick:   tick,
		eq:     w.Type,
		pos:    pawn.Position(),
		yaw:    wrapDegrees(float64(pawn.ViewDirectionX())),
		pitch:  wrapDegrees(float64(pawn.ViewDirectionY())),
		air:    pawn.IsAirborne(),
		crouch: pawn.Flags().Ducking(),
	}
	if pe := pawn.PlayerPawnEntity(); pe != nil {
		if v, ok := pe.PropertyValue("m_pMovementServices.m_flDuckAmount"); ok && v.Float() != 0 {
			h.crouch = true
		}
	}
	if w.Entity != nil {
		if v, ok := w.Entity.PropertyValue("m_flThrowStrength"); ok {
			if s := float64(v.Float()); !math.IsNaN(s) && !math.IsInf(s, 0) {
				h.strength = &s
			}
		}
	}
	return h, true
}

// wrapDegrees maps an angle in degrees into [-180, 180). The engine's
// yaw is 0..360 and its pitch 270..90 (270 = -90), so both land on the
// signed range the sidecar and the throw facts use.
func wrapDegrees(a float64) float64 {
	a = math.Mod(a+180, 360)
	if a < 0 {
		a += 360
	}
	return a - 180
}

// noteHeldGrenade stores one holder's snapshot and keeps the one before it, so the
// analysis can difference the origins into a velocity. The velocity is never read
// from Velocity(): that value is zero until the parser has tracked the player, so a
// running thrower could read as still.
func (a *agg) noteHeldGrenade(key uint64, h heldGrenade) {
	if a.heldGrenades == nil {
		a.heldGrenades = map[uint64]heldGrenade{}
	}
	if prev, ok := a.heldGrenades[key]; ok {
		h.prevTick, h.prevPos, h.hasPrev = prev.tick, prev.pos, true
	}
	a.heldGrenades[key] = h
}

// throwFacts returns the throw row's raw fact keys from the thrower's last
// snapshot. nil when there is no snapshot, it is stale, or it is of another
// grenade type (the held weapon must be the one thrown).
func (a *agg) throwFacts(key uint64, tick int, eq common.EquipmentType) map[string]any {
	h, ok := a.heldGrenades[key]
	if !ok || h.eq != eq || h.tick > tick || tick-h.tick > throwFactMaxAge {
		return nil
	}
	f := map[string]any{
		"crouch":   h.crouch,
		"jump":     h.air,
		"pos":      []float64{h.pos.X, h.pos.Y, h.pos.Z},
		"ang":      []float64{h.pitch, h.yaw},
		"snapTick": h.tick,
	}
	if h.strength != nil {
		f["throwStrengthRaw"] = *h.strength
	}
	if h.hasPrev {
		f["prevTick"] = h.prevTick
		f["prevPos"] = []float64{h.prevPos.X, h.prevPos.Y, h.prevPos.Z}
	}
	return f
}
