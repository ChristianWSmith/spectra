package extract

import (
	"math"

	"github.com/golang/geo/r3"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/common"
)

// Throw facts are what the demo says about how a grenade was thrown. Each
// is read from the thrower's pawn at the last FrameDone before the
// projectile is created (the held grenade, not the projectile, carries
// the throw strength). A fact the demo cannot say is absent, never guessed.

const (
	// throwFactMaxAge is the widest gap (ticks) between the thrower's
	// snapshot and the throw event that still describes the throw.
	throwFactMaxAge = 4

	// throwVelMaxGap is the widest gap (ticks) between two snapshots that
	// is differenced into a velocity; wider spans may cross a pause in
	// holding or a teleport.
	throwVelMaxGap = 4
)

// throwDirNames are the eight 45° sectors of the horizontal velocity
// relative to the view yaw, starting at forward and turning left.
var throwDirNames = [8]string{"f", "fl", "l", "bl", "b", "br", "r", "fr"}

// heldGrenade is one grenade holder's state at a FrameDone.
type heldGrenade struct {
	tick     int
	eq       common.EquipmentType
	pos      r3.Vector
	yaw      float64
	pitch    float64
	air      bool
	crouch   bool
	strength string // "" when m_flThrowStrength is unreadable
	vx, vy   float64
	hasVel   bool // vx, vy differenced from the previous snapshot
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
			if s, ok := throwStrength(float64(v.Float())); ok {
				h.strength = s
			}
		}
	}
	return h, true
}

// throwStrength classifies m_flThrowStrength: 1 is a left click (full),
// 0 a right click (lob), anything strictly between a middle throw.
func throwStrength(v float64) (string, bool) {
	switch {
	case math.IsNaN(v):
		return "", false
	case v >= 1:
		return "left", true
	case v <= 0:
		return "right", true
	default:
		return "middle", true
	}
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

// displacementVelocity differences two snapshots' feet origins into the
// horizontal velocity (u/s). ok is false for a non-positive or too-wide
// tick gap, so a stale pair never reads as a standstill.
func displacementVelocity(p0, p1 r3.Vector, t0, t1 int, tickRate float64) (vx, vy float64, ok bool) {
	dt := t1 - t0
	if dt <= 0 || dt > throwVelMaxGap || tickRate <= 0 {
		return 0, 0, false
	}
	k := tickRate / float64(dt)
	return (p1.X - p0.X) * k, (p1.Y - p0.Y) * k, true
}

// throwDirection is the horizontal velocity's sector relative to the view
// yaw (degrees). Forward is (cos yaw, sin yaw) and left is (-sin yaw,
// cos yaw), so yaw 0 faces +X and left is +Y. ok is false when the
// velocity is zero (a still throw has no direction).
func throwDirection(yaw, vx, vy float64) (string, bool) {
	if vx == 0 && vy == 0 {
		return "", false
	}
	rad := yaw * math.Pi / 180
	fx, fy := math.Cos(rad), math.Sin(rad)
	lx, ly := -fy, fx
	ang := math.Atan2(vx*lx+vy*ly, vx*fx+vy*fy)
	k := int(math.Round(ang/(math.Pi/4))) % 8
	if k < 0 {
		k += 8
	}
	return throwDirNames[k], true
}

// noteHeldGrenade stores one holder's snapshot and differences its origin
// against the holder's previous snapshot for the velocity. The velocity is
// never read from Velocity(): that value is zero until the parser has
// tracked the player, so a running thrower could read as still.
func (a *agg) noteHeldGrenade(key uint64, h heldGrenade, tickRate float64) {
	if a.heldGrenades == nil {
		a.heldGrenades = map[uint64]heldGrenade{}
	}
	if prev, ok := a.heldGrenades[key]; ok {
		h.vx, h.vy, h.hasVel = displacementVelocity(prev.pos, h.pos, prev.tick, h.tick, tickRate)
	}
	a.heldGrenades[key] = h
}

// throwFacts returns the throw row's fact keys from the thrower's last
// snapshot. nil when there is no snapshot, it is stale, or it is of another
// grenade type (the held weapon must be the one thrown).
func (a *agg) throwFacts(key uint64, tick int, eq common.EquipmentType) map[string]any {
	h, ok := a.heldGrenades[key]
	if !ok || h.eq != eq || h.tick > tick || tick-h.tick > throwFactMaxAge {
		return nil
	}
	f := map[string]any{
		"crouch": h.crouch,
		"jump":   h.air,
		"pos":    []float64{h.pos.X, h.pos.Y, h.pos.Z},
		"ang":    []float64{h.pitch, h.yaw},
	}
	if h.strength != "" {
		f["strength"] = h.strength
	}
	if h.hasVel {
		f["speed"] = math.Hypot(h.vx, h.vy)
		if d, ok := throwDirection(h.yaw, h.vx, h.vy); ok {
			f["dir"] = d
		}
	}
	return f
}
