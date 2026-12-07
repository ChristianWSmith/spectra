package elevzone

import (
	"crypto/sha256"
	"encoding/hex"
	"strconv"
)

// Zone IDs (owner ruling, 2026-12-07): every generated region carries a
// deterministic content hash so a zone can be named exactly — "nuke
// a3f2c1d4" — and both sides mean the same rectangle, across runs AND
// across configs (the ID depends only on the box, never on the map, the
// gap, or the pipeline that produced it).
//
// The hashed tuple is the region's canonical geometry, in this fixed
// order: x,y,w,h,reference_z,above,below,z_min,z_max.
//
// SERIALIZATION (the canonical form — floats are the hazard, so the rule
// is exact and mechanical):
//
//   - every float is formatted with strconv.FormatFloat(v, 'f', -1, 64):
//     the shortest decimal that round-trips back to the same float64
//     exactly, NEVER exponential form. 'f' + shortest-round-trip is
//     specified behavior of the Go standard library, so the same box
//     hashes identically on every platform and Go version;
//   - −0.0 is normalized to 0.0 first (a box that computed −0 would
//     otherwise hash differently from its twin);
//   - no rounding: the values are already canonical (stage 4 emits
//     integer lattice geometry and ZQuantum-quantized thresholds; the
//     midpoint may be a half — .5 serializes as ".5" verbatim);
//   - a nil z_min/z_max serializes as the empty token (the field is
//     omitempty in JSON and stage 4 always sets it today — the token
//     keeps the tuple 9-wide regardless);
//   - fields are joined with "," — no field contains a comma under the
//     rules above, so the encoding is injective;
//   - ID = the FIRST 10 hex characters of sha256(join). 40 bits: with
//     ~10³ regions per map the birthday collision probability is ~4e-6
//     per map — negligible for a naming handle, while staying short
//     enough to say out loud.
func (r Region) ContentID() string {
	var buf [160]byte
	b := buf[:0]
	for i, v := range []float64{r.X, r.Y, r.W, r.H, r.ReferenceZ, r.Above, r.Below} {
		if i > 0 {
			b = append(b, ',')
		}
		b = appendCanonFloat(b, v)
	}
	b = append(b, ',')
	if r.ZMin != nil {
		b = appendCanonFloat(b, *r.ZMin)
	}
	b = append(b, ',')
	if r.ZMax != nil {
		b = appendCanonFloat(b, *r.ZMax)
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])[:10]
}

// appendCanonFloat writes v in the canonical ID form (see ContentID):
// shortest round-trip decimal, no exponent, −0 normalized to 0.
func appendCanonFloat(b []byte, v float64) []byte {
	if v == 0 {
		v = 0 // kills −0.0
	}
	return strconv.AppendFloat(b, v, 'f', -1, 64)
}

// AssignRegionIDs stamps every region with its ContentID. Call it on the
// final region list right before serialization (zones_*.json, the eval's
// id table, the provenance dump) so every surface speaks of the same box
// by the same name. Order is untouched; IDs never feed any computation.
func AssignRegionIDs(rs []Region) {
	for i := range rs {
		rs[i].ID = rs[i].ContentID()
	}
}
