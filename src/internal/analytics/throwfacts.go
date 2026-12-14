package analytics

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"github.com/ChristianWSmith/spectra/internal/store"
	"github.com/ChristianWSmith/spectra/internal/thresholds"
)

// ThrowFacts interprets each grenade throw's raw import facts (the grenade_throw detail_json
// extract stores: the thrower's last observed snapshot, with the m_flThrowStrength value, the
// view angles ang = [pitch, yaw], the feet origin pos at snapTick, the holder's previous origin
// prevPos at prevTick and the grenade type snapType, beside the thrown grenade's throwType)
// into the throw_facts row: the strength bucket, the 45° direction sector of the horizontal
// velocity relative to the view yaw, and the horizontal speed. The snapshot describes the throw
// only when it is of the thrown grenade's type and at most thresholds.ThrowSnapMaxTicks before
// the throw (pairSnapshot); otherwise the throw has no snapshot facts. The velocity differences the two
// origins over their tick gap, which must be positive and at most thresholds.ThrowVelMaxGapTicks.
// A value the raw facts cannot support is absent, never guessed: a still throw has speed 0 and
// no direction. Every row is written, so a throw with no derived value still has its row.
func ThrowFacts(rows []store.ThrowRaw, cfg Config) ([]store.ThrowFact, error) {
	tickRate := cfg.tr()
	out := make([]store.ThrowFact, 0, len(rows))
	for _, r := range rows {
		stored, err := parseRawThrow(r.DetailJSON)
		if err != nil {
			return nil, fmt.Errorf("throw seq %d: %w", r.Seq, err)
		}
		raw, _ := pairSnapshot(stored, r.Tick)
		f := store.ThrowFact{Seq: r.Seq}
		if raw.Strength != nil {
			f.Strength = throwStrength(*raw.Strength)
		}
		if raw.hasVelocitySample() {
			vx, vy, ok := displacementVelocity(raw.PrevPos, raw.Pos, *raw.PrevTick, *raw.SnapTick, tickRate)
			if ok {
				speed := math.Hypot(vx, vy)
				f.Speed = &speed
				if d, ok := throwDirection(raw.Ang[1], vx, vy); ok {
					f.Dir = d
				}
			}
		}
		out = append(out, f)
	}
	return out, nil
}

// rawThrow is the import facts of one grenade_throw detail_json, as extract writes them: the
// thrower's observed snapshot (its fields) and the grenade types of the snapshot and the throw.
type rawThrow struct {
	Strength  *float64  `json:"throwStrengthRaw"`
	Pos       []float64 `json:"pos"`
	Ang       []float64 `json:"ang"`
	SnapTick  *int      `json:"snapTick"`
	PrevPos   []float64 `json:"prevPos"`
	PrevTick  *int      `json:"prevTick"`
	SnapType  *int      `json:"snapType"`
	ThrowType *int      `json:"throwType"`
}

// pairSnapshot picks the snapshot that describes a throw at throwTick: the thrower's last
// observed snapshot when it is of the thrown grenade's type and at most
// thresholds.ThrowSnapMaxTicks before the throw. ok is false when the throw has no such
// snapshot, and the returned raw throw is then empty (no facts).
func pairSnapshot(r rawThrow, throwTick int) (rawThrow, bool) {
	if r.SnapTick == nil || r.SnapType == nil || r.ThrowType == nil {
		return rawThrow{}, false
	}
	gap := throwTick - *r.SnapTick
	if *r.SnapType != *r.ThrowType || gap < 0 || gap > thresholds.ThrowSnapMaxTicks {
		return rawThrow{}, false
	}
	return r, true
}

// parseRawThrow reads one detail_json. An empty or non-object payload is an empty raw throw
// (no facts); a malformed one is an error, since a stored payload extract wrote must parse.
func parseRawThrow(detail string) (rawThrow, error) {
	var r rawThrow
	if detail == "" {
		return r, nil
	}
	if err := json.Unmarshal([]byte(detail), &r); err != nil {
		return rawThrow{}, fmt.Errorf("couldn't read the throw's facts: %w", err)
	}
	return r, nil
}

// hasVelocitySample reports whether the raw throw carries the two origins and ticks a
// velocity needs, and the angles the direction needs.
func (r rawThrow) hasVelocitySample() bool {
	return len(r.Pos) >= 3 && len(r.PrevPos) >= 3 && len(r.Ang) >= 2 && r.SnapTick != nil && r.PrevTick != nil
}

// throwStrength buckets m_flThrowStrength: at or above the left-click value is left, at or
// below the right-click value is right, anything strictly between is middle.
func throwStrength(v float64) string {
	switch {
	case v >= thresholds.ThrowStrengthLeft:
		return "left"
	case v <= thresholds.ThrowStrengthRight:
		return "right"
	default:
		return "middle"
	}
}

// throwDirNames are the eight 45° sectors of the horizontal velocity relative to the view yaw,
// starting at forward and turning left.
var throwDirNames = [8]string{"f", "fl", "l", "bl", "b", "br", "r", "fr"}

// throwSectorCanonical is the fingerprint form of the sector table (its count and its names):
// ThrowFacts declares it as its input (InThrowSectors), so a change to the sector count or
// names moves the fingerprint.
func throwSectorCanonical() string {
	return fmt.Sprintf("sectors=%d;names=%s;", len(throwDirNames), strings.Join(throwDirNames[:], ","))
}

// displacementVelocity differences two sampled feet origins into the horizontal velocity (u/s).
// ok is false for a non-positive or too-wide tick gap, so a stale pair never reads as a standstill.
func displacementVelocity(p0, p1 []float64, t0, t1 int, tickRate float64) (vx, vy float64, ok bool) {
	dt := t1 - t0
	if dt <= 0 || dt > thresholds.ThrowVelMaxGapTicks || tickRate <= 0 {
		return 0, 0, false
	}
	k := tickRate / float64(dt)
	return (p1[0] - p0[0]) * k, (p1[1] - p0[1]) * k, true
}

// throwDirection is the horizontal velocity's sector relative to the view yaw (degrees). Forward
// is (cos yaw, sin yaw) and left is (-sin yaw, cos yaw), so yaw 0 faces +X and left is +Y. ok is
// false when the velocity is zero (a still throw has no direction).
func throwDirection(yaw, vx, vy float64) (string, bool) {
	if vx == 0 && vy == 0 {
		return "", false
	}
	rad := yaw * math.Pi / 180
	fx, fy := math.Cos(rad), math.Sin(rad)
	lx, ly := -fy, fx
	ang := math.Atan2(vx*lx+vy*ly, vx*fx+vy*fy)
	n := len(throwDirNames)
	k := int(math.Round(ang/(2*math.Pi/float64(n)))) % n
	if k < 0 {
		k += n
	}
	return throwDirNames[k], true
}
