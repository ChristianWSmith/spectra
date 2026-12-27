package mappack

import (
	"math"
	"strings"

	"github.com/ChristianWSmith/spectra/internal/source2"
)

// Solids: the world collision triangles that stop a player. This is the
// solids rule of the research flood (radar/flood.py solids), ported as it is:
// the attribute filter, outward faces, and the turning round of small closed
// meshes that the game ships inside out.

// solidNotSolid lists the interaction tags that never stop a player on their
// own (grenade and sound clips, sky, nav clips and NPC clips).
var solidNotSolid = map[string]bool{
	"csgo_grenadeclip": true, "sky": true, "blocksound": true, "npcclip": true, "navclip": true,
}

// solidGlass is whether glass (the "window" tag) stops a player.
const solidGlass = false

// Solids returns the triangles of col that stop a player, in col's order.
// clips adds the player clips (the ladder landings need them). Each returned
// triangle is a copy: Pos is reordered where a face had to be turned.
//
// Hull faces already run outwards (source2.PhysicsCollision). A mesh whose
// shape is a small closed box with inside-out faces (negative volume, no open
// edges) is turned round as a whole; the faces that were not closed (open
// meshes, and any mesh larger than 700 units across) are left alone.
func Solids(col *source2.Collision, clips bool) []source2.CollisionTri {
	ok := solidAttrs(col.Attributes, clips)
	tris := make([]source2.CollisionTri, 0, len(col.Tris))
	for _, t := range col.Tris {
		if ok[t.Attr] {
			tris = append(tris, t)
		}
	}
	solidTurnMeshes(tris)
	return tris
}

// solidAttrs marks the attribute indices whose triangles stop a player.
func solidAttrs(attrs []source2.CollisionAttribute, clips bool) map[int32]bool {
	ok := map[int32]bool{}
	for i, a := range attrs {
		tags := map[string]bool{}
		for _, t := range a.InteractAs {
			tags[strings.ToLower(t)] = true
		}
		excluded := false
		for _, t := range a.InteractExclude {
			if strings.EqualFold(t, "player") {
				excluded = true
			}
		}
		if (tags["window"] && !solidGlass) || (tags["playerclip"] && !clips) {
			excluded = true
		}
		if excluded {
			continue
		}
		if len(tags) == 0 {
			ok[int32(i)] = true
			continue
		}
		for t := range tags {
			if !solidNotSolid[t] {
				ok[int32(i)] = true
				break
			}
		}
	}
	return ok
}

// solidTurnMeshes turns round the closed, small, inside-out meshes among the
// mesh triangles of tris (Hull == false). Vertices are welded by exact
// position, and the triangles are grouped by connected component of the
// welded graph (plain union-find). A component is turned when its signed
// volume is negative, it has under 1% boundary edges, and it spans under 700
// units.
func solidTurnMeshes(tris []source2.CollisionTri) {
	weld := map[source2.Vec3]int32{}
	id := func(p source2.Vec3) int32 {
		if i, ok := weld[p]; ok {
			return i
		}
		i := int32(len(weld))
		weld[p] = i
		return i
	}
	var mesh []int // indices into tris
	var wv [][3]int32
	for i := range tris {
		if tris[i].Hull {
			continue
		}
		mesh = append(mesh, i)
		var w [3]int32
		for k := 0; k < 3; k++ {
			w[k] = id(tris[i].Pos[k])
		}
		wv = append(wv, w)
	}
	if len(mesh) == 0 {
		return
	}
	nv := len(weld)
	parent := make([]int32, nv)
	for i := range parent {
		parent[i] = int32(i)
	}
	var find func(int32) int32
	find = func(x int32) int32 {
		for parent[x] != x {
			parent[x] = parent[parent[x]]
			x = parent[x]
		}
		return x
	}
	for _, w := range wv {
		for _, e := range [3][2]int32{{w[0], w[1]}, {w[1], w[2]}, {w[2], w[0]}} {
			a, b := find(e[0]), find(e[1])
			if a != b {
				parent[a] = b
			}
		}
	}
	// Boundary edges: an undirected edge seen once.
	edgeCount := map[[2]int32]int{}
	for _, w := range wv {
		for _, e := range [3][2]int32{{w[0], w[1]}, {w[1], w[2]}, {w[2], w[0]}} {
			edgeCount[[2]int32{min(e[0], e[1]), max(e[0], e[1])}]++
		}
	}
	type comp struct {
		n        int
		lo, hi   [3]float64
		vol      float64
		boundary int
		tris     []int // indices into wv
	}
	comps := map[int32]*comp{}
	for k, w := range wv {
		r := find(w[0])
		c := comps[r]
		if c == nil {
			c = &comp{lo: [3]float64{math.Inf(1), math.Inf(1), math.Inf(1)}, hi: [3]float64{math.Inf(-1), math.Inf(-1), math.Inf(-1)}}
			comps[r] = c
		}
		c.n++
		c.tris = append(c.tris, k)
		for _, e := range [3][2]int32{{w[0], w[1]}, {w[1], w[2]}, {w[2], w[0]}} {
			if edgeCount[[2]int32{min(e[0], e[1]), max(e[0], e[1])}] == 1 {
				c.boundary++
			}
		}
		for _, p := range tris[mesh[k]].Pos {
			for a := 0; a < 3; a++ {
				c.lo[a] = math.Min(c.lo[a], float64(p[a]))
				c.hi[a] = math.Max(c.hi[a], float64(p[a]))
			}
		}
	}
	for _, c := range comps {
		var mid [3]float64
		for a := 0; a < 3; a++ {
			mid[a] = (c.lo[a] + c.hi[a]) / 2
		}
		for _, k := range c.tris {
			p := tris[mesh[k]].Pos
			var d [3][3]float64
			for v := 0; v < 3; v++ {
				for a := 0; a < 3; a++ {
					d[v][a] = float64(p[v][a]) - mid[a]
				}
			}
			c.vol += d[0][0]*(d[1][1]*d[2][2]-d[1][2]*d[2][1]) - d[0][1]*(d[1][0]*d[2][2]-d[1][2]*d[2][0]) + d[0][2]*(d[1][0]*d[2][1]-d[1][1]*d[2][0])
		}
	}
	for _, c := range comps {
		extent := 0.0
		for a := 0; a < 3; a++ {
			extent = math.Max(extent, c.hi[a]-c.lo[a])
		}
		if c.vol >= 0 || float64(c.boundary)/float64(3*c.n) >= .01 || extent >= 700 {
			continue
		}
		for _, k := range c.tris {
			t := &tris[mesh[k]]
			t.Pos[0], t.Pos[2] = t.Pos[2], t.Pos[0]
		}
	}
}
