package mappack

import (
	"math"
	"sort"
	"strings"

	"github.com/ChristianWSmith/spectra/internal/source2"
	"github.com/ChristianWSmith/spectra/internal/thresholds"
)

// Ladders for the flood (radar/ladders.py): the collision triangles tagged
// "ladder" form ladder volumes, and each ladder links the surfaces a player
// on it can step onto. The coarse flood itself (ladders.flood, which runs the
// flood's own run(seeds) until no ladder leads anywhere new) is not ported
// here: it needs the coarse flood. LadderLandings gives the inputs it needs.

// Ladder is one ladder volume: the centre of its plane in xy, the unit
// normal of that plane in xy (the wall it hangs on faces along it), the half
// width along the plane, and the foot and top heights.
type Ladder struct {
	Centre    [2]float64
	Normal    [2]float64
	HalfWidth float64
	Foot, Top float64
}

// Ladder constants, in world units (radar/ladders.py).
const (
	ladderStep = thresholds.FloorStepHeight      // the game's step (sv_stepsize)
	ladderHead = 54.0                            // a crouched player
	ladderHalf = 16.0                            // half a player
	ladderArm  = 48.0                            // from the climber to where he lands
	ladderGap  = 64.0                            // a crouch jump gets a player onto a ladder that starts higher, or to the next ladder
	ladderCos  = thresholds.FloorWalkableNormalZ // the steepest walkable slope (normal z), flood.COS
)

// LadderAttrs returns the attribute indices whose interact_as carries the
// "ladder" tag.
func LadderAttrs(attrs []source2.CollisionAttribute) map[int32]bool {
	out := map[int32]bool{}
	for i, a := range attrs {
		for _, t := range a.InteractAs {
			if strings.EqualFold(t, "ladder") {
				out[int32(i)] = true
			}
		}
	}
	return out
}

// Ladders returns the ladder volumes of col, one per connected group of
// ladder triangles. Vertices are welded after rounding to 0.1 units, as the
// research extractor does.
func Ladders(col *source2.Collision) []Ladder {
	attrs := LadderAttrs(col.Attributes)
	var idx []int
	for i, t := range col.Tris {
		if attrs[t.Attr] {
			idx = append(idx, i)
		}
	}
	if len(idx) == 0 {
		return nil
	}
	weld := map[[3]float64]int{}
	var pts [][3]float64
	tri := make([][3]int, len(idx))
	for k, i := range idx {
		for v := 0; v < 3; v++ {
			p := col.Tris[i].Pos[v]
			key := [3]float64{math.Round(float64(p[0])*10) / 10, math.Round(float64(p[1])*10) / 10, math.Round(float64(p[2])*10) / 10}
			id, ok := weld[key]
			if !ok {
				id = len(pts)
				weld[key] = id
				pts = append(pts, key)
			}
			tri[k][v] = id
		}
	}
	parent := make([]int, len(pts))
	for i := range parent {
		parent[i] = i
	}
	find := func(x int) int {
		for parent[x] != x {
			parent[x] = parent[parent[x]]
			x = parent[x]
		}
		return x
	}
	for _, t := range tri {
		for _, e := range [2][2]int{{t[0], t[1]}, {t[1], t[2]}} {
			a, b := find(e[0]), find(e[1])
			if a != b {
				parent[a] = b
			}
		}
	}
	group := map[int][]int{} // root -> point ids
	for id := range pts {
		r := find(id)
		group[r] = append(group[r], id)
	}
	roots := make([]int, 0, len(group))
	for r := range group {
		roots = append(roots, r)
	}
	sort.Ints(roots)
	var out []Ladder
	for _, r := range roots {
		ids := group[r]
		var mean [2]float64
		lo, hi := math.Inf(1), math.Inf(-1)
		for _, id := range ids {
			mean[0] += pts[id][0]
			mean[1] += pts[id][1]
			lo = math.Min(lo, pts[id][2])
			hi = math.Max(hi, pts[id][2])
		}
		mean[0] /= float64(len(ids))
		mean[1] /= float64(len(ids))
		// Principal axis of the xy points; the normal is the perpendicular.
		var sxx, sxy, syy float64
		for _, id := range ids {
			qx, qy := pts[id][0]-mean[0], pts[id][1]-mean[1]
			sxx += qx * qx
			sxy += qx * qy
			syy += qy * qy
		}
		th := .5 * math.Atan2(2*sxy, sxx-syy)
		ax0 := [2]float64{math.Cos(th), math.Sin(th)}
		normal := [2]float64{-ax0[1], ax0[0]}
		half := 0.0
		for _, id := range ids {
			qx, qy := pts[id][0]-mean[0], pts[id][1]-mean[1]
			half = math.Max(half, math.Abs(qx*ax0[0]+qy*ax0[1]))
		}
		out = append(out, Ladder{Centre: mean, Normal: normal, HalfWidth: half, Foot: lo, Top: hi})
	}
	return out
}

// LadderLandings returns, for each group of ladders that stack or sit next to
// each other (radar/ladders.py landings), the surfaces it links: a point list
// of (x, y, z) world positions a player on the ladder can reach, and the
// ladders of each group. The solids used are the player-clip solids, minus
// the ladders' own triangles.
func LadderLandings(col *source2.Collision) ([][][3]float64, [][]Ladder) {
	lad := Ladders(col)
	if len(lad) == 0 {
		return nil, nil
	}
	// The player-clip solids without the ladders' own triangles (every ladder
	// triangle carries a ladder attribute).
	ladAttr := LadderAttrs(col.Attributes)
	var tri [][3][3]float64
	for _, t := range Solids(col, true) {
		if !ladAttr[t.Attr] {
			tri = append(tri, [3][3]float64{toF(t.Pos[0]), toF(t.Pos[1]), toF(t.Pos[2])})
		}
	}
	type spot struct {
		mid    [2]float64
		z0, z1 float64
		out    [][3]float64
	}
	spots := make([]spot, len(lad))
	for li, l := range lad {
		spots[li] = spot{mid: l.Centre, z0: l.Foot, z1: l.Top}
		r := l.HalfWidth + ladderArm + 2*ladderHalf
		var near [][3][3]float64
		for _, t := range tri {
			if math.Min(math.Min(t[0][0], t[1][0]), t[2][0]) < l.Centre[0]+r && math.Max(math.Max(t[0][0], t[1][0]), t[2][0]) > l.Centre[0]-r &&
				math.Min(math.Min(t[0][1], t[1][1]), t[2][1]) < l.Centre[1]+r && math.Max(math.Max(t[0][1], t[1][1]), t[2][1]) > l.Centre[1]-r {
				near = append(near, t)
			}
		}
		nrm := make([][3]float64, len(near))
		for i, t := range near {
			nrm[i] = unitNormal(t)
		}
		got := map[[3]float64]bool{}
		for _, sgn := range []float64{1, -1} {
			free, total := 0, 0
			for h := l.Foot + 8; h < l.Top-4; h += 12 {
				total++
				a := [3]float64{l.Centre[0] + sgn*l.Normal[0]*.5, l.Centre[1] + sgn*l.Normal[1]*.5, h}
				b := [3]float64{l.Centre[0] + sgn*l.Normal[0]*1.4*ladderHalf, l.Centre[1] + sgn*l.Normal[1]*1.4*ladderHalf, h}
				if clearSegment(near, a, b) {
					free++
				}
			}
			if total == 0 || float64(free)/float64(total) < .7 {
				continue
			}
			me := [2]float64{l.Centre[0] + sgn*l.Normal[0]*(ladderHalf+1), l.Centre[1] + sgn*l.Normal[1]*(ladderHalf+1)}
			for dx := -ladderArm; dx <= ladderArm; dx += 8 {
				for dy := -ladderArm; dy <= ladderArm; dy += 8 {
					if math.Hypot(dx, dy) > ladderArm {
						continue
					}
					x, y := me[0]+dx, me[1]+dy
					for _, z := range groundHeights(near, nrm, x, y) {
						if z < l.Foot-ladderGap || z > l.Top+ladderStep {
							continue
						}
						ok := true
						for _, h := range []float64{ladderStep + 1, 36, ladderHead - 2} {
							a := [3]float64{me[0], me[1], math.Max(z, l.Foot) + h}
							b := [3]float64{x, y, z + h}
							if !clearSegment(near, a, b) {
								ok = false
								break
							}
						}
						if ok {
							got[[3]float64{round1(x), round1(y), round1(z)}] = true
						}
					}
				}
			}
		}
		for p := range got {
			spots[li].out = append(spots[li].out, p)
		}
		sort.Slice(spots[li].out, func(i, j int) bool {
			a, b := spots[li].out[i], spots[li].out[j]
			if a[0] != b[0] {
				return a[0] < b[0]
			}
			if a[1] != b[1] {
				return a[1] < b[1]
			}
			return a[2] < b[2]
		})
	}
	// Join ladders that stand side by side and within a crouch jump of each other.
	parent := make([]int, len(spots))
	for i := range parent {
		parent[i] = i
	}
	find := func(x int) int {
		for parent[x] != x {
			parent[x] = parent[parent[x]]
			x = parent[x]
		}
		return x
	}
	for i := range spots {
		for j := i + 1; j < len(spots); j++ {
			p, q := spots[i], spots[j]
			if math.Hypot(p.mid[0]-q.mid[0], p.mid[1]-q.mid[1]) < 2*ladderHalf &&
				math.Max(p.z0, q.z0)-math.Min(p.z1, q.z1) <= ladderGap {
				a, b := find(i), find(j)
				if a != b {
					parent[a] = b
				}
			}
		}
	}
	groups := map[int][]int{}
	var order []int
	for i := range spots {
		r := find(i)
		if _, ok := groups[r]; !ok {
			order = append(order, r)
		}
		groups[r] = append(groups[r], i)
	}
	var points [][][3]float64
	var ladders [][]Ladder
	for _, r := range order {
		var pts [][3]float64
		var ls []Ladder
		for _, i := range groups[r] {
			pts = append(pts, spots[i].out...)
			ls = append(ls, lad[i])
		}
		points = append(points, pts)
		ladders = append(ladders, ls)
	}
	return points, ladders
}

func toF(v source2.Vec3) [3]float64 { return [3]float64{float64(v[0]), float64(v[1]), float64(v[2])} }

func round1(v float64) float64 { return math.Round(v*10) / 10 }

func unitNormal(t [3][3]float64) [3]float64 {
	e1 := [3]float64{t[1][0] - t[0][0], t[1][1] - t[0][1], t[1][2] - t[0][2]}
	e2 := [3]float64{t[2][0] - t[0][0], t[2][1] - t[0][1], t[2][2] - t[0][2]}
	n := cross3(e1, e2)
	l := math.Sqrt(dot3(n, n))
	if l < 1e-9 {
		l = 1e-9
	}
	return [3]float64{n[0] / l, n[1] / l, n[2] / l}
}

// clearSegment reports whether no triangle of tri meets the segment a-b
// (the two-sided segment test of radar/ladders.py clear).
func clearSegment(tri [][3][3]float64, a, b [3]float64) bool {
	d := [3]float64{b[0] - a[0], b[1] - a[1], b[2] - a[2]}
	for _, t := range tri {
		e1 := [3]float64{t[1][0] - t[0][0], t[1][1] - t[0][1], t[1][2] - t[0][2]}
		e2 := [3]float64{t[2][0] - t[0][0], t[2][1] - t[0][1], t[2][2] - t[0][2]}
		h := cross3(d, e2)
		det := dot3(e1, h)
		if math.Abs(det) <= 1e-9 {
			continue
		}
		s := [3]float64{a[0] - t[0][0], a[1] - t[0][1], a[2] - t[0][2]}
		u := dot3(s, h) / det
		q := cross3(s, e1)
		v := dot3(q, d) / det
		w := dot3(e2, q) / det
		if u >= 0 && v >= 0 && u+v <= 1 && w >= 0 && w <= 1 {
			return false
		}
	}
	return true
}

// groundHeights returns the heights a player can stand on at x, y: the
// flood's rules for a surface (slope, head room, not buried).
func groundHeights(tri [][3][3]float64, nrm [][3]float64, x, y float64) []float64 {
	type cand struct{ z, nz float64 }
	var cs []cand
	for i, t := range tri {
		n := nrm[i]
		if math.Abs(n[2]) <= 1e-3 {
			continue
		}
		side := [3]float64{}
		for k, e := range [3][2][3]float64{{t[0], t[1]}, {t[1], t[2]}, {t[2], t[0]}} {
			side[k] = (e[1][0]-e[0][0])*(y-e[0][1]) - (e[1][1]-e[0][1])*(x-e[0][0])
		}
		inside := (side[0] >= 0 && side[1] >= 0 && side[2] >= 0) || (side[0] <= 0 && side[1] <= 0 && side[2] <= 0)
		if !inside {
			continue
		}
		z := t[0][2] - (n[0]*(x-t[0][0])+n[1]*(y-t[0][1]))/n[2]
		cs = append(cs, cand{z, n[2]})
	}
	sort.Slice(cs, func(i, j int) bool { return cs[i].z < cs[j].z })
	var out []float64
	for i := range cs {
		if cs[i].nz < ladderCos {
			continue
		}
		above := -1
		for j := range cs {
			if cs[j].z > cs[i].z+2 {
				above = j
				break
			}
		}
		if above >= 0 && (cs[above].z < cs[i].z+ladderHead || cs[above].nz > 0) {
			continue
		}
		out = append(out, cs[i].z)
	}
	return out
}

func cross3(a, b [3]float64) [3]float64 {
	return [3]float64{a[1]*b[2] - a[2]*b[1], a[2]*b[0] - a[0]*b[2], a[0]*b[1] - a[1]*b[0]}
}

func dot3(a, b [3]float64) float64 { return a[0]*b[0] + a[1]*b[1] + a[2]*b[2] }
