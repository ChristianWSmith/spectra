package radartiles

import (
	"math"

	"github.com/ChristianWSmith/spectra/internal/raster"
)

// Port of radar/border.py: where the picture ends. Ground goes on from the walkable floor until a
// wall or a ledge closes it off. Low walls that close it off are drawn, high ground behind them is
// not. Things that stand there are drawn whole or not at all. Decided once on a picture of the
// whole map (Decide), then laid over a picture of any zoom (Apply).

// Units of the border rules (border.py).
const (
	Ledge   = 40.0 // ground this far below the nearest floor is not part of the place
	WallW   = 44.0 // raised ground wider than this is terrain or a roof, not a wall
	Reach   = 60.0 // units a wall may reach away from the floor
	Hair    = 8.0  // thinner things are dropped ...
	HairOut = 12.0 // ... if they are further than this from the floor
	Touch   = 6.0  // units
	Slit    = 48.0 // units: a smaller gap (as a square) inside the picture is dark, not a hole one sees through
)

// Decision is what Decide keeps for the whole map: the drawn ground and walls at K px per radar px,
// the things per piece and which of them are drawn whole.
type Decision struct {
	W, H   int
	K      float64 // px per radar px of Keep
	Keep   []bool
	Things []bool // per piece
	Use    []bool // per piece: drawn whole
	// Gap is the whole-map plan of the small gaps (Edge.Slit of the whole-map Apply, W x H). It is
	// nil while the plan itself is made. A block asks it about the gaps that touch its own edge.
	Gap []bool
}

// disc is the research program's disc(r): an ellipse of (2r+1) square, r at least 1 px.
func disc(r float64) raster.Kernel {
	return raster.Disc(max(int(math.RoundToEven(r)), 1))
}

// Morphology on row-major bool slices of w x h. Edges: erosion sees the outside as set, dilation as
// clear (raster rules, as cv2 does).
func dilateAt(a []bool, w, h int, k raster.Kernel) []bool {
	return raster.Dilate(raster.Grid[bool]{W: w, H: h, Pix: a}, k, raster.Grid[bool]{}).Pix
}

func openAt(a []bool, w, h int, k raster.Kernel) []bool {
	return raster.Open(raster.Grid[bool]{W: w, H: h, Pix: a}, k, raster.Grid[bool]{}, raster.Grid[bool]{}).Pix
}

func closeAt(a []bool, w, h int, k raster.Kernel) []bool {
	return raster.Close(raster.Grid[bool]{W: w, H: h, Pix: a}, k, raster.Grid[bool]{}, raster.Grid[bool]{}).Pix
}

// andAll is the pixel-wise AND of the masks. It runs one mask at a time over the output, so the inner
// loop is a plain pass over two slices.
func andAll(a ...[]bool) []bool {
	out := make([]bool, len(a[0]))
	copy(out, a[0])
	for _, s := range a[1:] {
		s = s[:len(out)]
		for i := range out {
			out[i] = out[i] && s[i]
		}
	}
	return out
}

func or(a, b []bool) []bool {
	out := make([]bool, len(a))
	for i := range out {
		out[i] = a[i] || b[i]
	}
	return out
}

func not(a []bool) []bool {
	out := make([]bool, len(a))
	for i := range out {
		out[i] = !a[i]
	}
	return out
}

// pieceOf is the piece of every pixel: the piece of its triangle, or the sentinel P (len of the
// pieces) for nothing seen, so that per-piece tables of length P+1 can be indexed with it.
func pieceOf(sh *Shot, pc *Pieces) []int32 {
	P := int32(len(pc.Lo))
	c := make([]int32, sh.W*sh.H)
	for i, id := range sh.ID {
		if id >= 0 {
			c[i] = pc.Of[id]
		} else {
			c[i] = P
		}
	}
	return c
}

// withFalse is a per-piece table with the sentinel entry for nothing seen.
func withFalse(a []bool) []bool {
	return append(append(make([]bool, 0, len(a)+1), a...), false)
}

// lookup is per pixel: table[c], with the sentinel False (table has P+1 entries).
func lookup(table []bool, c []int32) []bool {
	out := make([]bool, len(c))
	for i, p := range c {
		out[i] = table[p]
	}
	return out
}

// spread grows seed into room by at most units; it goes around things, never through them.
//
// The set only grows, and the dilation of a union is the union of the dilations. So a step only
// needs the pixels set in the last one (the front): a pixel that comes into the set is next to a
// front pixel, because the dilation of the older pixels was already in the set before. The steps are
// the same as the whole-set dilation of the research program, with the work of the front only.
func spread(seed, room []bool, w, h int, units, upp float64) []bool {
	a := make([]bool, len(seed))
	copy(a, seed)
	r := or(room, seed)
	k := disc(2)
	var front []int32
	for i, s := range a {
		if s {
			front = append(front, int32(i))
		}
	}
	for i := 0; i < max(int(math.RoundToEven(units/upp/2)), 1) && len(front) > 0; i++ {
		var next []int32
		for _, p := range front {
			x, y := int(p)%w, int(p)/w
			for dy := -k.R; dy <= k.R; dy++ {
				yy := y + dy
				if yy < 0 || yy >= h {
					continue
				}
				hw := k.Half[dy+k.R]
				for xx := max(0, x-hw); xx <= min(w-1, x+hw); xx++ {
					if q := yy*w + xx; r[q] && !a[q] {
						a[q] = true
						next = append(next, int32(q))
					}
				}
			}
		}
		front = next
	}
	return a
}

// Decide is border.decide(): sh is the shot of the whole map (K px per radar px, upp units per px),
// pc the pieces, things the standing pieces, gaps the picture where nothing was cut and something
// is seen between things (the second uncut call). Drawn pieces are returned with the mask.
func Decide(sh *Shot, pc *Pieces, things, gaps []bool, upp float64, k float64) *Decision {
	w, h := sh.W, sh.H
	P := len(pc.Lo)
	C := pieceOf(sh, pc)
	F := make([]bool, w*h)
	solid := make([]bool, w*h)
	for i := range F {
		F[i] = sh.Dist[i] == 0
		solid[i] = sh.ID[i] >= 0 && !sh.Inside[i] && sh.Z[i] > -1e8
	}
	tb := withFalse(things)
	// a shell without a top (a tower, a sawn-off trunk) is seen as a mere outline with nothing in it
	thing := andAll(solid, lookup(tb, C))
	body := openAt(solid, w, h, disc(Hair/2/upp))
	seen := make([]int, P)
	full := make([]int, P)
	for i := range thing {
		if thing[i] {
			seen[C[i]]++
			if body[i] {
				full[C[i]]++
			}
		}
	}
	for p := range things {
		things[p] = things[p] && float64(full[p]) > .3*float64(seen[p])
	}
	tb = withFalse(things)
	thing = andAll(solid, lookup(tb, C))
	low := make([]bool, w*h)
	high := make([]bool, w*h)
	plantTab := withFalse(pc.Plant)
	plant := lookup(plantTab, C)
	compactTab := withFalse(pc.Compact)
	for i := range low {
		over := float64(sh.Over[i])
		low[i] = solid[i] && !thing[i] && over <= Step && over > -Ledge
		high[i] = solid[i] && !thing[i] && over > Step && !plant[i]
	}
	ground := spread(F, low, w, h, Around, upp)
	notCompact := not(lookup(compactTab, C))
	wide := openAt(andAll(high, notCompact), w, h, disc(WallW/2/upp))
	beside := andAll(thing, dilateAt(ground, w, h, disc(Touch/upp)))
	walls := andAll(spread(or(ground, beside), andAll(high, not(wide)), w, h, Reach, upp), high)
	keep := or(ground, walls)
	d := raster.EDTDistance(raster.Grid[bool]{W: w, H: h, Pix: F}, raster.Grid[float32]{}).Pix
	thick := openAt(or(keep, thing), w, h, disc(Hair/2/upp))
	for i := range keep {
		keep[i] = keep[i] && (thick[i] || float64(d[i])*upp < HairOut)
	}
	over := closeAt(keep, w, h, disc(20/upp))
	keep = or(keep, andAll(over, plant, solid)) // leaves hanging over a wall leave no hole in it
	keep = or(keep, andAll(gaps, solid, not(thing)))
	keep = joined(keep, thing, F, w, h)
	// things close to the floor that touch the drawn part, then what touches those (stacks)
	closest := make([]float64, P+1)
	for p := range closest {
		closest[p] = 1e9
	}
	for i := range thing {
		if thing[i] && float64(sh.Dist[i]) < closest[C[i]] {
			closest[C[i]] = float64(sh.Dist[i])
		}
	}
	use := make([]bool, P+1)
	area := append([]bool(nil), keep...)
	for {
		near := dilateAt(area, w, h, disc(Touch/upp))
		var fresh []int32
		for i := range near {
			if near[i] && thing[i] && !use[C[i]] && closest[C[i]] < Around {
				fresh = append(fresh, C[i])
			}
		}
		if len(fresh) == 0 {
			break
		}
		for _, p := range fresh {
			use[p] = true
		}
		useTab := append([]bool(nil), use...)
		useTab[P] = false
		area = or(area, andAll(thing, lookup(useTab, C)))
	}
	// a gap in the middle of what is drawn, where something can be seen: draw it (the load of a truck)
	gapMask := make([]bool, w*h)
	for i := range gapMask {
		gapMask[i] = !area[i] && !F[i]
	}
	lab, st := raster.Components(raster.Grid[bool]{W: w, H: h, Pix: gapMask}, 4, raster.Grid[int32]{}, nil)
	solidIn := make([]int, len(st))
	for i := range solid {
		if solid[i] && lab.Pix[i] > 0 {
			solidIn[lab.Pix[i]]++
		}
	}
	gapOK := make([]bool, len(st))
	for l := 1; l < len(st); l++ {
		size := float64(st[l].Area)
		gapOK[l] = float64(solidIn[l]) > .95*size && size*upp*upp < Big*Big
	}
	gap := make([]bool, w*h)
	for i := range gap {
		gap[i] = gapMask[i] && gapOK[lab.Pix[i]]
	}
	for i := range gap {
		if gap[i] && thing[i] {
			use[C[i]] = true
		}
	}
	return &Decision{W: w, H: h, K: k, Keep: or(keep, gap), Things: things, Use: use[:P]}
}

// joined drops the scraps that hang together with no floor.
func joined(keep, thing, F []bool, w, h int) []bool {
	lab, st := raster.Components(raster.Grid[bool]{W: w, H: h, Pix: or(keep, thing)}, 4, raster.Grid[int32]{}, nil)
	good := make([]bool, len(st))
	for i, f := range F {
		if f && lab.Pix[i] > 0 {
			good[lab.Pix[i]] = true
		}
	}
	out := make([]bool, len(keep))
	for i := range out {
		out[i] = keep[i] && good[lab.Pix[i]]
	}
	return out
}

// Edge is what Apply lays over one shot.
type Edge struct {
	Shown []bool // what is drawn at all
	Cap   []bool // dark cut walls (the colour CAP is written into the shot)
	Thing []bool // a thing that is drawn whole
	Slit  []bool // the small gaps drawn dark (see Apply)
}

// CutRGB is the colour of a cut wall (the research program's BGR (38, 33, 30)).
var CutRGB = [3]uint8{30, 33, 38}

// softOf is the soft mask of the decision: Keep blurred on its grid. It is made once for each decision
// and kept while the Work is used with that decision (a block reads it row by row).
func (wk *Work) softOf(d *Decision) []float32 {
	if wk.softD != d || len(wk.soft) != d.W*d.H {
		wk.soft = raster.GaussianBlur(raster.Grid[float32]{W: d.W, H: d.H, Pix: boolFloat(d.Keep)}, 1.0,
			raster.Grid[float32]{W: d.W, H: d.H, Pix: wk.soft}).Pix
		wk.softD = d
	}
	return wk.soft
}

// Apply lays the decision over the shot sh (box in radar px, sh made at k px per radar px).
// It writes Cap into sh.RGB where a cut wall is, and returns what is shown. The returned Edge lives
// in the shot's Work, like the shot.
func Apply(sh *Shot, pc *Pieces, d *Decision, box Box, k float64, upp float64) *Edge {
	wk := sh.work
	if wk == nil {
		wk = &Work{}
	}
	W, H := sh.W, sh.H
	soft := wk.softOf(d)
	c0, r0 := blockPx(box, k) // the block's first px of the map (see blockPx)
	// the soft mask sampled per row (the x of every px is the same on every row, the y is one per row)
	wk.edgeMx = fit(wk.edgeMx, W)
	mxRow := wk.edgeMx
	for x := range mxRow {
		mxRow[x] = float32(((float64(c0+x)+.5)/k)*d.K - .5)
	}
	// the piece of every pixel: the sentinel P for nothing seen (pieceOf)
	P := int32(len(pc.Lo))
	wk.piece = fit(wk.piece, W*H)
	C := wk.piece
	for i, id := range sh.ID {
		if id >= 0 {
			C[i] = pc.Of[id]
		} else {
			C[i] = P
		}
	}
	thingTab := withFalse(d.Things)
	useTab := withFalse(d.Use)
	// thing is lookupInt(ID) and lookup(thingTab, C) at once
	wk.thing = fit(wk.thing, W*H)
	thing := wk.thing
	for i := range thing {
		thing[i] = sh.ID[i] >= 0 && thingTab[C[i]]
	}
	wk.out = fit(wk.out, W*H)
	out := wk.out
	for y := 0; y < H; y++ {
		my := float32(((float64(r0+y)+.5)/k)*d.K - .5)
		wk.rowA = raster.RemapRow(raster.Grid[float32]{W: d.W, H: d.H, Pix: soft}, mxRow, my, wk.rowA)
		a := wk.rowA
		for x := 0; x < W; x++ {
			i := y*W + x
			on := a[x] > .5 || sh.Dist[i] == 0
			if thing[i] {
				on = useTab[C[i]]
			}
			out[i] = !on || sh.Inside[i]
		}
	}
	// shown is the mask of what is drawn before the slits are added
	wk.shown = fit(wk.shown, W*H)
	shown := wk.shown
	for i := range shown {
		shown[i] = !out[i] || sh.Near[i]
	}
	// gaps in the shown part too small to be a hole one sees through are dark
	wk.notShown = fit(wk.notShown, W*H)
	for i := range wk.notShown {
		wk.notShown[i] = !shown[i]
	}
	wk.lab = fit(wk.lab, W*H)
	lab, st := raster.Components(raster.Grid[bool]{W: W, H: H, Pix: wk.notShown}, 4,
		raster.Grid[int32]{W: W, H: H, Pix: wk.lab}, nil)
	slitOK := make([]bool, len(st))
	// a component that touches the canvas edge is cut off by the canvas, so its size here says
	// nothing about the gap: the whole-map plan decides it (planGaps)
	touch := make([]bool, len(st))
	for l := 1; l < len(st); l++ {
		s := st[l]
		area := float64(s.Area)
		if s.X0 > 0 && s.Y0 > 0 && s.X1+1 < W && s.Y1+1 < H {
			slitOK[l] = area*upp*upp < Slit*Slit
		} else {
			touch[l] = true
		}
	}
	planGaps(d, box, k, W, H, lab.Pix, wk.notShown, touch, slitOK)
	wk.slit = fit(wk.slit, W*H)
	slit := wk.slit
	for i := range slit {
		slit[i] = slitOK[lab.Pix[i]]
	}
	// Shown is shown or slit: shown is not read again, so it takes the union in place
	for i := range shown {
		shown[i] = shown[i] || slit[i]
	}
	wk.capW = fit(wk.capW, W*H)
	wk.thingOut = fit(wk.thingOut, W*H)
	edge := &Edge{Shown: shown, Cap: wk.capW, Thing: wk.thingOut, Slit: slit}
	for i := range edge.Cap {
		edge.Cap[i] = (out[i] && sh.Near[i]) || slit[i]
		edge.Thing[i] = thing[i] && !out[i]
		if edge.Cap[i] {
			sh.RGB[3*i], sh.RGB[3*i+1], sh.RGB[3*i+2] = CutRGB[0], CutRGB[1], CutRGB[2]
		}
	}
	return edge
}

// planGaps decides the small gaps that touch the canvas edge (touch, by label) from the whole-map plan
// d.Gap: such a gap is small when most of its px lie on a small gap of the plan. The plan is made on
// the whole map, where a gap is only cut by the map's own edge, so a gap that crosses a block's edge
// gets the same answer on both sides. Without a plan (d.Gap nil, while the plan is made) these gaps
// stay see-through. ok is set per label.
func planGaps(d *Decision, box Box, k float64, W, H int, lab []int32, notShown, touch, ok []bool) {
	if len(d.Gap) != d.W*d.H {
		return
	}
	c0, r0 := blockPx(box, k)
	some := false
	for _, t := range touch {
		some = some || t
	}
	if !some {
		return
	}
	yes := make([]int, len(touch))
	all := make([]int, len(touch))
	for y := 0; y < H; y++ {
		py := clampInt(int(math.Floor(((float64(r0+y)+.5)/k)*d.K)), 0, d.H-1)
		for x := 0; x < W; x++ {
			i := y*W + x
			if !notShown[i] || !touch[lab[i]] {
				continue
			}
			px := clampInt(int(math.Floor(((float64(c0+x)+.5)/k)*d.K)), 0, d.W-1)
			all[lab[i]]++
			if d.Gap[py*d.W+px] {
				yes[lab[i]]++
			}
		}
	}
	for l := range touch {
		if touch[l] {
			ok[l] = all[l] > 0 && 2*yes[l] > all[l]
		}
	}
}

func boolFloat(a []bool) []float32 {
	out := make([]float32, len(a))
	for i, v := range a {
		if v {
			out[i] = 1
		}
	}
	return out
}
