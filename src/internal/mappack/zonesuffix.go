package mappack

import (
	"math"
	"strconv"
)

// zonesuffix.go — the extraction-time duplicate-name rule for a map's places.
//
// Valve ships several env_cs_place entities under one place name (de_inferno
// has two "Banana"), so the extracted zone set would hand several zones the
// same name and the radar would label them as one. dedupPlaceNames gives every
// duplicated name its own form while the set is assembled — the ONE funnel
// (recordFromMeta, which the extractor passes through).
//
// The rule (owner-ruled):
//
//   - Places group by exact Name; a group of one is untouched (the output
//     stays byte-identical). Only places ZonesFromPlaces keeps take part:
//     a dropped member cannot hold the kept name (it would vanish from the
//     set) or a number (it would leave a gap).
//   - The member closest to the map center keeps the original name. The
//     center is the radar image's middle mapped to world space through the
//     pack transform (packCenter); ties keep the first position.
//   - Every other member takes a prefix from its direction measured FROM THE
//     CENTRAL MEMBER's centroid: the horizontal bearing atan2(dy, dx) into
//     half-open 45° octants (compassLetters), plus the vertical elevation
//     atan2(dz, hypot(dx, dy)) as U above +45°, L below −45°, nothing within
//     ±45° (elevLetter). Marks concatenate NS → EW → UL with no separators,
//     then one space and the name: "NWL Zonename", "NE Banana". A member
//     directly above or below the central one (zero horizontal offset) gets
//     no compass letters — U or L alone; coincident entirely (no mark at
//     all) falls through to the numbering.
//   - Members claiming the same resulting name are numbered at the name end
//     through suffixNames: the first claimant keeps the clean form —
//     "NW Banana", "NW Banana 2", "NW Banana 3". The central member claims
//     its name first, so it can never be numbered away.
//   - Both Name and Label take the prefix and the number, so the two stay
//     mirrored the way ValidateZoneSet assumes.
//
// The rename is IN PLACE and never reorders: zone_key is a zone's POSITION
// in the set, so moving a row would move every metric dimension that names a
// zone. Order preservation is the load-bearing invariant of this function.
//
// centerOK is false when the manifest carries no radar size or transform to
// map the center through (community packs without an overview; a legacy
// meta.json): every name is then left unchanged.
func dedupPlaceNames(places []packPlace, center [2]float64, centerOK bool) {
	if !centerOK || len(places) < 2 {
		return
	}
	// Group the zone-bound places by exact Name, in position order (group
	// order and member order are both position order — determinism without
	// ever moving an element).
	var groups [][]int
	byName := map[string]int{}
	for i := range places {
		p := places[i]
		if p.Name == "" || placeLabel(p) == "" || len(zoneOutline(p)) < 3 {
			continue // dropped by ZonesFromPlaces, or a nameless zone that cannot collide
		}
		if g, ok := byName[p.Name]; ok {
			groups[g] = append(groups[g], i)
		} else {
			byName[p.Name] = len(groups)
			groups = append(groups, []int{i})
		}
	}
	// One claim counter for the whole set, keyed by the name a member wants:
	// a group of one claims its name first and is never renamed, so a
	// colliding rename elsewhere numbers itself around it.
	claims := map[string]int{}
	for _, g := range groups {
		if len(g) == 1 {
			claims[places[g[0]].Name]++
		}
	}
	for _, g := range groups {
		if len(g) < 2 {
			continue
		}
		// The member closest to the map center keeps the name; a tie keeps
		// the first position (strict < over members in position order).
		central := -1
		var c placePt
		for _, i := range g {
			m, ok := placePtOf(places[i])
			if !ok {
				continue
			}
			if central == -1 || distSq(m, center) < distSq(c, center) {
				central, c = i, m
			}
		}
		if central == -1 {
			continue // no member can be measured; leave the group alone
		}
		// The central member claims its clean name first, so it can never be
		// numbered away by the members below (suffixNames returns the base
		// for the first claimant, so this is byte-identical for every name
		// the rule can meet — only a place key that already reads as another
		// key's prefixed form could claim it earlier, and keys carry no
		// spaces).
		claims[places[central].Name]++
		cn := claims[places[central].Name]
		for _, i := range g {
			if i == central {
				cp := &places[i]
				cp.Name = suffixNames(cp.Name, cn)
				if cp.Label != "" {
					cp.Label = suffixNames(cp.Label, cn)
				}
				continue
			}
			m, ok := placePtOf(places[i])
			if !ok {
				continue
			}
			prefix := memberPrefix(m, c)
			p := &places[i]
			base := p.Name
			if prefix != "" {
				base = prefix + " " + p.Name
			}
			claims[base]++
			n := claims[base]
			p.Name = suffixNames(base, n)
			if p.Label != "" {
				lbase := p.Label
				if prefix != "" {
					lbase = prefix + " " + p.Label
				}
				p.Label = suffixNames(lbase, n) // the same ordinal: a group shares one label
			}
		}
	}
}

// suffixNames is THE numbering format: the first claimant of a name keeps it,
// later ones take " 2", " 3", … at the name end. Numbering funnels through
// here so a future format change is one line.
func suffixNames(base string, n int) string {
	if n <= 1 {
		return base
	}
	return base + " " + strconv.Itoa(n)
}

// mapFrame is the side, in logical units, of the square the overview
// transform (pos_x, pos_y, scale) is defined on. Valve's overview is a 1024 x
// 1024 square for every map whatever the radar texture's size (the official
// defuse textures are all 1024 x 1024), so the frame never comes from the image.
const mapFrame = 1024

// packCenter maps the middle of the overview frame (mapFrame/2 on both axes)
// to world space through the pack transform — the inverse of the world→radar
// mapping (px = (x − pos_x)/scale, py = (pos_y − y)/scale): x = pos_x +
// px·scale, y = pos_y − py·scale. The transform is translate + uniform scale +
// Y-flip only (packXform carries no rotation), so world space keeps its
// compass: +x east, +y north. ok is false without a radar (the pack's frame)
// and a transform to map through, or with a degenerate one.
func packCenter(meta packMeta) (c [2]float64, ok bool) {
	if meta.Radar == nil || meta.Transform == nil {
		return c, false
	}
	t := meta.Transform
	if !finiteFloat(t.PosX) || !finiteFloat(t.PosY) || !finiteFloat(t.Scale) ||
		t.Scale == 0 {
		return c, false
	}
	c[0] = t.PosX + mapFrame/2*t.Scale
	c[1] = t.PosY - mapFrame/2*t.Scale
	if !finiteFloat(c[0]) || !finiteFloat(c[1]) {
		return [2]float64{}, false
	}
	return c, true
}

// placePt is one place's measurable world position for the rule: x/y always,
// z only when it is known. hasZ is false for the vertex-mean fallback below,
// which carries no height — such a member takes no U/L mark.
type placePt struct {
	x, y, z float64
	hasZ    bool
}

// placePtOf is the position the rule measures from: the hull centroid when it
// is finite (the extractor always writes one — a place with no origin is
// skipped at ingest), else the mean of the place's finite outline vertices,
// with no z (the spec's no-centroid fallback). ok is false when neither
// exists — such a place has no outline either, so ZonesFromPlaces drops it.
func placePtOf(p packPlace) (placePt, bool) {
	if finiteFloat(p.Centroid[0]) && finiteFloat(p.Centroid[1]) && finiteFloat(p.Centroid[2]) {
		return placePt{x: p.Centroid[0], y: p.Centroid[1], z: p.Centroid[2], hasZ: true}, true
	}
	poly := zoneOutline(p)
	if len(poly) < 3 {
		return placePt{}, false
	}
	var sx, sy float64
	for _, v := range poly {
		sx += v[0]
		sy += v[1]
	}
	n := float64(len(poly))
	return placePt{x: sx / n, y: sy / n}, true
}

func distSq(p placePt, center [2]float64) float64 {
	dx, dy := p.x-center[0], p.y-center[1]
	return dx*dx + dy*dy
}

// memberPrefix is one member's mark: the compass octant letters (skipped for
// zero horizontal offset — atan2(0, 0) is due east, but a member directly
// above or below the central one has no direction) followed by the elevation
// mark, U/L only when both centroids carry a height.
func memberPrefix(m, central placePt) string {
	dx, dy := m.x-central.x, m.y-central.y
	dz := m.z - central.z
	horiz := math.Hypot(dx, dy)
	prefix := ""
	if horiz > 0 {
		prefix = compassLetters(math.Atan2(dy, dx))
	}
	if m.hasZ && central.hasZ {
		prefix += elevLetter(math.Atan2(dz, horiz))
	}
	return prefix
}

// octantLetters are the eight compass marks in bearing order from due east,
// counter-clockwise (+y north): E, NE, N, NW, W, SW, S, SE.
var octantLetters = [8]string{"E", "NE", "N", "NW", "W", "SW", "S", "SE"}

// compassEdges are the octant bands' lower edges over [0, 2π): band i is
// [edges[i], edges[i+1]) — (2k+1)·π/8, the boundary of a 45° band centred on
// its direction — with the fall-through closing the last band at 2π (the
// wrapped tail of the E band). compassEdgesNeg mirror the ladder over
// [−π, 0): W = [−π, −7π/8), SW = [−7π/8, −5π/8), …, E = [−π/8, 0).
//
// Membership is a comparison against these edges — never arithmetic on the
// bearing — and a bearing exactly on an edge lands in the UPPER band, so an
// exact boundary is a deterministic decision: exactly 22.5° is NE, exactly
// −22.5° is E. (The edges and a test's boundary bearings are the same
// constant expressions, so equality is bit-exact; atan2's whole range
// (−π, π] lies inside (−2π, 2π), where math.Mod returns its input unchanged,
// so no normalisation can round a boundary a different way.)
var compassEdges = [8]float64{
	math.Pi / 8, 3 * math.Pi / 8, 5 * math.Pi / 8, 7 * math.Pi / 8,
	9 * math.Pi / 8, 11 * math.Pi / 8, 13 * math.Pi / 8, 15 * math.Pi / 8,
}

// compassEdgesNeg / octantLettersNeg are the southern-and-western half of
// the ladder, walked from −π upward (band = [edges[i], edges[i+1])).
var compassEdgesNeg = [5]float64{
	-7 * math.Pi / 8, -5 * math.Pi / 8, -3 * math.Pi / 8, -math.Pi / 8, 0,
}
var octantLettersNeg = [5]string{"W", "SW", "S", "SE", "E"}

// compassLetters maps a world-space bearing — atan2(dy, dx), +x east, +y
// north — to its octant's letters. The eight octants are half-open 45° bands
// centred on their directions: E = [−22.5°, 22.5°), NE = [22.5°, 67.5°),
// N = [67.5°, 112.5°), NW = [112.5°, 157.5°), W = [157.5°, 202.5°), and the
// southern mirrors — so the example's 56.9° bearing is NE.
func compassLetters(bearing float64) string {
	b := math.Mod(bearing, 2*math.Pi) // exact on (−2π, 2π): atan2's whole range
	if b < 0 {
		for i, edge := range compassEdgesNeg {
			if b < edge {
				return octantLettersNeg[i]
			}
		}
		return octantLettersNeg[len(octantLettersNeg)-1] // b ≥ 0: unreachable
	}
	for i, edge := range compassEdges {
		if b < edge {
			return octantLetters[i]
		}
	}
	return octantLetters[0] // the wrapped tail of the E band: [15π/8, 2π)
}

// elevLetter is the vertical mark: U above +45°, L below −45°, nothing
// within ±45° — the bound itself counts as within, so exactly ±45° is
// unmarked (strict comparisons).
func elevLetter(elev float64) string {
	switch {
	case elev > math.Pi/4:
		return "U"
	case elev < -math.Pi/4:
		return "L"
	}
	return ""
}
