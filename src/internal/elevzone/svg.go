package elevzone

import (
	"fmt"
	"strings"
)

// SVG overlay — the intermediate-visualization deliverable. One image in the
// pack's radar pixel space (world→pixel via the pack transform, the same
// formula as frontend/public/maps/README.md) with distinguishable layers:
//
//   - walkable surfaces (base gray) — every node with a walkable floor;
//   - clearance-rejected occupancy (red = mesh, orange = hull blocking);
//   - occupancy: reachable (green) vs occupied-but-unreachable (blue);
//   - jump transitions (violet lines; subsampled above a size cap, noted
//     in the SVG <desc>);
//   - ambiguity cells (yellow overlay);
//   - generated boxes (magenta fill) vs hand reference boxes (black
//     dashed outline).
//
// Node cells run-length-encode per row so a 250k-node lattice stays a
// readable file. Priority when a node holds several surfaces:
// reachable > occupied-unreachable > mesh-rejected > hull-rejected > bare
// walkable (the layers JSON carries the full per-surface detail).

// svgJumpCap is the largest number of jump-edge lines drawn; beyond it the
// edges are evenly subsampled (and the SVG says so) so the file stays
// openable in a browser.
const svgJumpCap = 20000

// SVGInput is the visualization frame: the pack transform, logical pixel
// size, and a title (the map name).
type SVGInput struct {
	PosX, PosY, Scale float64
	Width, Height     int
	Title             string
}

// nodeState is the layered classification of one lattice node (the
// exported NodeState type — the tooling read surface in layers.go shares
// it with this overlay).
type NodeState = int32

const (
	StateWalkable   NodeState = iota // has a walkable floor, nothing else
	StateRejectMesh                  // clearance blocked by mesh geometry
	StateRejectHull                  // clearance blocked by hull geometry
	StateOccUnreach                  // occupied, no seed reaches it
	StateReach                       // reachable from a seed (directed traversal)
	StateIsland                      // island-admitted: reachable only through the undirected closure
)

var svgColors = [...]string{
	"#e6e6e6", "#e05a5a", "#f0a032", "#6aa9ff", "#4cc94c", "#c77dff",
}

func (a *Analysis) nodeState(ni int) NodeState {
	nd := &a.Nodes[ni]
	st := StateWalkable
	island, reach := false, false
	for j := nd.surfStart; j < nd.surfEnd; j++ {
		s := &a.Surfaces[j]
		if s.island {
			island = true // an island-admitted surface stands here
			continue
		}
		if s.reach {
			reach = true
			continue
		}
		if s.occ {
			st = maxState(st, StateOccUnreach)
		} else if s.reason == ReasonHull {
			st = maxState(st, StateRejectHull)
		} else {
			st = maxState(st, StateRejectMesh)
		}
	}
	// An island-admitted surface wins the node: the cell is where the
	// post-processing changed reachability, and a directed-reachable
	// floor stacked under it would otherwise hide the island entirely
	// (Mini's roof sits over a reachable floor — the meshlab A/B must
	// still flip that cell).
	if island {
		return StateIsland
	}
	if reach {
		return StateReach
	}
	return st
}

func maxState(a, b NodeState) NodeState {
	if a > b {
		return a
	}
	return b
}

// SVG renders the overlay.
func (a *Analysis) SVG(in SVGInput, cells []AmbCell, boxes []Region, ref []Rect, gap int) []byte {
	px := func(wx, wy float64) (float64, float64) {
		return (wx - in.PosX) / in.Scale, (in.PosY - wy) / in.Scale
	}
	var b strings.Builder
	b.Grow(1 << 20)
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d">`+"\n",
		in.Width, in.Height, in.Width, in.Height)
	fmt.Fprintf(&b, "<title>%s — elevation zone prototype layers</title>\n", xmlEsc(in.Title))
	fmt.Fprintf(&b, "<desc>gap=%du; layers: walkable gray, mesh-rejected red, hull-rejected orange, occupied-unreachable blue, reachable green, island-admitted purple, jump edges violet, ambiguity yellow, generated boxes magenta fill, hand reference black dashed. </desc>\n", gap)
	fmt.Fprintf(&b, `<rect width="100%%" height="100%%" fill="#ffffff"/>`+"\n")

	// 1. Node cells, run-length-encoded per row (nodes are sorted gy,gx).
	ambSet := make(map[int32]bool, len(cells))
	for _, c := range cells {
		if k, ok := a.nodeAt[nodeKey{int32(c.GX), int32(c.GY)}]; ok {
			ambSet[k] = true
		}
	}
	for i := 0; i < len(a.Nodes); {
		nd := &a.Nodes[i]
		st := a.nodeState(i)
		runStart := i
		j := i + 1
		for j < len(a.Nodes) && a.Nodes[j].gy == nd.gy && a.Nodes[j].gx == a.Nodes[runStart].gx+(int32(j-runStart)) {
			if a.nodeState(j) != st {
				break
			}
			j++
		}
		x0, y0 := px(float64(nd.gx)*CellSize, float64(nd.gy+1)*CellSize)
		x1, _ := px(float64(a.Nodes[j-1].gx+1)*CellSize, 0)
		fmt.Fprintf(&b, `<rect x="%.1f" y="%.1f" width="%.1f" height="%.1f" fill="%s" fill-opacity="0.9"/>`+"\n",
			x0, y0, x1-x0+0.5, CellSize/in.Scale+0.5, svgColors[st])
		i = j
	}

	// 2. Ambiguity cells (yellow overlay).
	for _, c := range cells {
		x0, y0 := px(float64(c.GX)*CellSize, float64(c.GY+1)*CellSize)
		x1, _ := px(float64(c.GX+1)*CellSize, 0)
		fmt.Fprintf(&b, `<rect x="%.1f" y="%.1f" width="%.1f" height="%.1f" fill="#ffd800" fill-opacity="0.45"/>`+"\n",
			x0, y0, x1-x0+0.5, CellSize/in.Scale+0.5)
	}

	// 3. Jump transitions (subsampled over the cap).
	stride := 1
	if len(a.Jumps) > svgJumpCap {
		stride = (len(a.Jumps) + svgJumpCap - 1) / svgJumpCap
		fmt.Fprintf(&b, "<desc>jump edges subsampled %dx (%d of %d drawn)</desc>\n", stride, (len(a.Jumps)+stride-1)/stride, len(a.Jumps))
	}
	b.WriteString(`<g stroke="#7a3fd0" stroke-width="0.7" stroke-opacity="0.5">` + "\n")
	for e := 0; e < len(a.Jumps); e += stride {
		jp := &a.Jumps[e]
		sx, sy := a.Nodes[a.Surfaces[jp.from].node].x, a.Nodes[a.Surfaces[jp.from].node].y
		tx, ty := a.Nodes[a.Surfaces[jp.to].node].x, a.Nodes[a.Surfaces[jp.to].node].y
		x0, y0 := px(sx, sy)
		x1, y1 := px(tx, ty)
		fmt.Fprintf(&b, `<line x1="%.1f" y1="%.1f" x2="%.1f" y2="%.1f"/>`+"\n", x0, y0, x1, y1)
	}
	b.WriteString("</g>\n")

	// 4. Generated boxes (magenta fill) and hand reference (black dashed).
	b.WriteString("<g>\n")
	for _, r := range boxes {
		x0, y0 := px(r.X, r.Y+r.H)
		x1, y1 := px(r.X+r.W, r.Y)
		fmt.Fprintf(&b, `<rect x="%.1f" y="%.1f" width="%.1f" height="%.1f" fill="#d24bd2" fill-opacity="0.16" stroke="#d24bd2" stroke-width="1.4"/>`+"\n",
			x0, y0, x1-x0, y1-y0)
	}
	for _, r := range ref {
		x0, y0 := px(r.X, r.Y+r.H)
		x1, y1 := px(r.X+r.W, r.Y)
		fmt.Fprintf(&b, `<rect x="%.1f" y="%.1f" width="%.1f" height="%.1f" fill="none" stroke="#101010" stroke-width="1.6" stroke-dasharray="7,4"/>`+"\n",
			x0, y0, x1-x0, y1-y0)
	}
	b.WriteString("</g>\n")

	// 5. Legend.
	legend := [][2]string{
		{svgColors[StateWalkable], "walkable surface"},
		{svgColors[StateRejectMesh], "clearance rejected (mesh)"},
		{svgColors[StateRejectHull], "clearance rejected (hull)"},
		{svgColors[StateOccUnreach], "occupied, unreachable"},
		{svgColors[StateReach], "reachable from seed"},
		{svgColors[StateIsland], "island-admitted (drop-only reach)"},
		{"#ffd800", "ambiguous cell (≥2 same-band clusters)"},
		{"#d24bd2", "generated box"},
		{"#101010", "hand reference box"},
		{"#7a3fd0", "jump transition"},
	}
	b.WriteString(`<g font-family="monospace" font-size="13">` + "\n")
	y := 18.0
	for _, item := range legend {
		fmt.Fprintf(&b, `<rect x="8" y="%.0f" width="14" height="14" fill="%s" stroke="#333" stroke-width="0.7"/>`+"\n", y-11, item[0])
		fmt.Fprintf(&b, `<text x="28" y="%.0f">%s</text>`+"\n", y, item[1])
		y += 18
	}
	b.WriteString("</g>\n")
	b.WriteString("</svg>\n")
	return []byte(b.String())
}

func xmlEsc(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
	return r.Replace(s)
}
