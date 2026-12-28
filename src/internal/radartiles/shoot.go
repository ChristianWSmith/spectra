package radartiles

import (
	"math"

	"github.com/ChristianWSmith/spectra/internal/orthodraw"
	"github.com/ChristianWSmith/spectra/internal/raster"
)

// Port of radar/cut.py shoot() and fill(). The picture is the map seen from straight above with the
// cut heights (Heights.Cut) applied; over the floor nothing higher than HEAD is seen. Colours are RGB
// here (the research program keeps BGR).

// Wall is the band of wall drawn around the visible part (cut.py WALL, units).
const Wall = 28.0

// Box is a rectangle of the radar picture in radar px: x, y of its north west corner, w, h.
type Box struct{ X, Y, W, H float64 }

// Shot is one shoot(): what is seen in the box and what it is. Arrays are row-major, row 0 north.
type Shot struct {
	W, H   int
	RGB    []uint8   // 3 bytes per px: the colour of what is seen (zero where nothing is)
	Z      []float32 // height of what is seen (-1e9 for nothing)
	NZ     []float32 // its up component (negative: a back side)
	ID     []int32   // triangle seen, -1 for nothing
	Over   []float32 // height over the floor of the cell (Z minus the floor)
	Dist   []float32 // distance to the floor, units
	Inside []bool    // of a cut wall, or of nothing, or of a room nobody gets to
	Near   []bool    // the floor and the band of wall around it

	work *Work // the buffers the shot lives in
}

// FillFunc paints the floors that have no visible geometry. hole marks the pixels to paint, ground
// the pixels whose colour may be used, floor holds the height they get. It writes RGB, Z and NZ.
type FillFunc func(sh *Shot, hole, ground []bool, floor []float32)

// Level is what the shots of one level need: the frame, the walkable grid, the cut heights and the
// scene of the materials in use. Work is the buffer set the shots reuse; nil allocates a fresh one
// per shot.
type Level struct {
	In   *Input
	W    *Walk
	H    *Heights
	S    *orthodraw.Scene
	Work *Work
}

// Work is the working buffers of a map: one set serves every shot made on it, so the garbage of the
// shots is the first use of each buffer only. The arrays of a Shot alias the Work until the next shot
// made on it (and Top's result until the next Top), so a caller finishes with one shot before it makes
// the next. A Work is used by one caller at a time.
type Work struct {
	frame, top orthodraw.Frame
	base, dist []float32
	over       []float32
	hole       []bool
	ground     []bool
	onFloor    []bool
	inside     []bool
	near       []bool
	cellX      []int
	mx, tall   []float32
	// the ground colours of fillFromGround
	gray   []float32
	gsrc   []float32
	gsmall [3][]float32
	gw     []float32
	gcc    []float32
	gww    []float32
	ga     []float32
	gdone  []float32
	got    [3][]float32
	// the soft mask and the edge of Apply
	softD              *Decision
	soft, edgeMx, rowA []float32
	piece              []int32
	thing, out         []bool
	notShown, slit     []bool
	shown, capW        []bool
	thingOut           []bool
	lab                []int32
	free               []bool
	ortho              orthodraw.Scratch // Light and Shrink of the blocks
}

// dropShot gives back the buffers of a shot that the shot does not keep: the cell of every pixel, the
// scratch of the fill and the floor. The shot's own arrays (frame, Dist, Over, Inside, Near) stay.
func (wk *Work) dropShot() {
	wk.base, wk.hole, wk.ground, wk.onFloor = nil, nil, nil, nil
	wk.cellX, wk.mx, wk.tall = nil, nil, nil
}

// dropBlur gives back the full-size buffers of groundBlur (the grey picture and the colour channel
// being resized); the small ones it returns stay.
func (wk *Work) dropBlur() {
	wk.gray, wk.gsrc = nil, nil
}

// dropApply gives back the scratch of Apply: the pieces, the soft mask, the labels and the masks that
// are not part of its Edge (Shown, Cap and Thing stay).
func (wk *Work) dropApply() {
	wk.soft, wk.piece, wk.lab = nil, nil, nil
	wk.thing, wk.out, wk.notShown, wk.slit = nil, nil, nil, nil
	wk.rowA, wk.edgeMx = nil, nil
}

// fit returns s with length n, reusing its memory when it has room. The contents are not cleared.
func fit[T any](s []T, n int) []T {
	if cap(s) < n {
		return make([]T, n)
	}
	return s[:n]
}

// blockPx is the first column and row of box in whole px at k px per radar px. A block's box starts at a
// whole px of the map at any k (its origin is (bx-margin)/k radar px), so the rounding only removes the
// float error of the division; every position of a px is then the map's, not the block's.
func blockPx(box Box, k float64) (c0, r0 int) {
	return int(math.Round(box.X * k)), int(math.Round(box.Y * k))
}

// pxPos is the picture coordinate of the centre of px (c0+x) on an axis whose origin is org, px upp
// units wide; a negative upp runs the other way (y: the origin is the north edge). It is the same
// expression as orthodraw's pixel centres, so the positions agree bit for bit.
func pxPos(org float64, c0, x int, upp float64) float64 {
	return org + (float64(c0+x)+.5)*upp
}

// Shoot draws box at k px per radar px, cut at the heights of the map. fill (nil: fillFromGround)
// paints the floors without visible geometry. One Scene is used by one caller at a time.
func (l *Level) Shoot(box Box, k float64, fill FillFunc) *Shot {
	if fill == nil {
		fill = fillFromGround
	}
	return l.shoot(box, k, fill, true)
}

// ShootGeometry is Shoot without the colours (RGB is clear): the same ID, Z, NZ, Dist, Over, Inside
// and Near, for the callers that read no colour (the cut of a map, the whole-map decision's IDs).
func (l *Level) ShootGeometry(box Box, k float64) *Shot {
	return l.shoot(box, k, fillGeometry, false)
}

// shoot is Shoot (colour) or ShootGeometry (!colour). fill paints the holes; without colour it only
// sets their heights, which does not depend on the colours.
func (l *Level) shoot(box Box, k float64, fill FillFunc, colour bool) *Shot {
	wk := l.Work
	if wk == nil {
		wk = &Work{}
	}
	s := l.In.Scale
	W := int(math.RoundToEven(box.W * k))
	H := int(math.RoundToEven(box.H * k))
	upp := s / k
	c0, r0 := blockPx(box, k)
	n := l.W.N
	f := &wk.frame
	view := orthodraw.View{X0: l.In.PosX, Y1: l.In.PosY, Upp: upp, W: W, H: H, Col0: c0, Row0: r0}
	cut := &orthodraw.Cut{H: l.H.Cut, GW: n, GH: n, GX: l.W.X0, GY: l.W.Y0, Cell: Cell}
	if colour {
		l.S.Render(view, cut, f)
	} else {
		l.S.RenderGeometry(view, cut, f)
	}
	// the colours, 3 bytes a pixel, packed in place into the frame's RGBA array: pixel i reads bytes
	// 4i..4i+2 and writes 3i..3i+2, which no earlier pixel has written, so no second array is needed
	rgba := f.RGBA
	for i := 0; colour && i < W*H; i++ {
		rgba[3*i], rgba[3*i+1], rgba[3*i+2] = rgba[4*i], rgba[4*i+1], rgba[4*i+2]
	}
	sh := &Shot{W: W, H: H, RGB: rgba[:3*W*H], Z: f.Z, NZ: f.NZ, ID: f.ID, work: wk}
	// the cell of every pixel, nearest neighbour, as cut.py samples the grid
	wk.base = fit(wk.base, W*H)
	base := wk.base
	wk.dist = fit(wk.dist, W*H)
	sh.Dist = wk.dist
	wk.cellX = fit(wk.cellX, W)
	cellX := wk.cellX
	for x := range cellX {
		cellX[x] = clampInt(int(math.Floor((pxPos(l.In.PosX, c0, x, upp)-l.W.X0)/Cell)), 0, n-1)
	}
	for y := 0; y < H; y++ {
		j := clampInt(int(math.Floor((pxPos(l.In.PosY, r0, y, -upp)-l.W.Y0)/Cell)), 0, n-1)
		for x := 0; x < W; x++ {
			c := j*n + cellX[x]
			base[y*W+x] = l.H.Base[c]
			sh.Dist[y*W+x] = l.H.Dist[c]
		}
	}
	wk.hole = fit(wk.hole, W*H)
	wk.ground = fit(wk.ground, W*H)
	hole, ground := wk.hole, wk.ground
	for i := range hole {
		onFloor := sh.Dist[i] == 0
		hole[i] = onFloor && sh.ID[i] < 0
		ground[i] = onFloor && sh.ID[i] >= 0 && math.Abs(float64(sh.Z[i]-base[i])) < Step
	}
	fill(sh, hole, ground, base)
	wk.over = fit(wk.over, W*H)
	sh.Over = wk.over
	for i := range sh.Over {
		sh.Over[i] = sh.Z[i] - base[i]
	}
	// walls: the cut's tall weight, sampled at the pixel centres (remap, replicate edge). The x of
	// the centres is the same on every row and the y is one per row, so the remap is done row by row.
	wk.mx = fit(wk.mx, W)
	mxRow := wk.mx
	for x := range mxRow {
		mxRow[x] = float32((pxPos(l.In.PosX, c0, x, upp)-l.W.X0)/Cell - .5)
	}
	tallGrid := raster.Grid[float32]{W: n, H: n, Pix: l.H.Tall}
	wk.inside = fit(wk.inside, W*H)
	sh.Inside = wk.inside
	for y := 0; y < H; y++ {
		cy := float32((pxPos(l.In.PosY, r0, y, -upp)-l.W.Y0)/Cell - .5)
		wk.tall = raster.RemapRow(tallGrid, mxRow, cy, wk.tall)
		tall := wk.tall
		for x := 0; x < W; x++ {
			i := y*W + x
			noSurface := sh.NZ[i] < 0 || sh.ID[i] < 0
			low := sh.Over[i] < Step
			wall := tall[x] > .5 && low
			room := low && sh.Dist[i] > Around
			sh.Inside[i] = wall || (sh.Dist[i] > 0 && (noSurface || room))
		}
	}
	wk.onFloor = fit(wk.onFloor, W*H)
	onFloor := wk.onFloor
	for i, d := range sh.Dist {
		onFloor[i] = d == 0
	}
	wk.near = fit(wk.near, W*H)
	sh.Near = raster.Dilate(raster.Grid[bool]{W: W, H: H, Pix: onFloor}, raster.Disc(int(Wall/upp)), raster.Grid[bool]{W: W, H: H, Pix: wk.near}).Pix
	return sh
}

// fillFromGround paints the holes from the ground around them: a blur at 1/8 of the picture, the
// nearest ground counting most (cut.py fill). Colours are quantised to bytes first, as cv2 does on
// uint8 input.
func fillFromGround(sh *Shot, hole, ground []bool, floor []float32) {
	if !anyTrue(hole) {
		return
	}
	got, sw := groundBlur(sh, ground, sh.work)
	const f = 8
	sh8 := sh.H / f
	for i, hl := range hole {
		if !hl {
			continue
		}
		y, x := i/sh.W, i%sh.W
		g := min(y/f, sh8-1)*sw + min(x/f, sw-1)
		for k := 0; k < 3; k++ {
			// numpy assignment into uint8 truncates, it does not round
			sh.RGB[3*i+k] = uint8(min(max(got[k][g], 0), 255))
		}
		sh.Z[i], sh.NZ[i] = floor[i], 1
	}
}

// fillGeometry is fillFromGround without the colours: the holes get their floor height and up
// component, which do not depend on their colour.
func fillGeometry(sh *Shot, hole, ground []bool, floor []float32) {
	for i, hl := range hole {
		if hl {
			sh.Z[i], sh.NZ[i] = floor[i], 1
		}
	}
}

// groundBlur is the colour of the ground at 1/8 of the picture (sw px wide, sh.H/8 high): the
// blurred colours of the ground pixels, nearest ground counting most. It reads sh and writes nothing
// but the buffers of wk.
func groundBlur(sh *Shot, ground []bool, wk *Work) (got [3][]float32, sw int) {
	if wk == nil {
		wk = &Work{}
	}
	const f = 8
	sw, sh8 := sh.W/f, sh.H/f
	small := sw * sh8
	wk.gray = fit(wk.gray, sh.W*sh.H)
	gf := wk.gray
	clear(gf)
	for i, g := range ground {
		if g {
			gf[i] = 1
		}
	}
	wk.gw = fit(wk.gw, small)
	w := raster.AreaResize(gf, sh.W, sh.H, 1, sw, sh8, wk.gw)
	// one full size buffer for the three channels: each is resized before the next is filled
	wk.gsrc = fit(wk.gsrc, sh.W*sh.H)
	src := wk.gsrc
	var c [3][]float32
	for k := range c {
		for i, g := range ground {
			src[i] = 0
			if g {
				src[i] = float32(sh.RGB[3*i+k])
			}
		}
		wk.gsmall[k] = fit(wk.gsmall[k], small)
		c[k] = raster.AreaResize(src, sh.W, sh.H, 1, sw, sh8, wk.gsmall[k])
		for i, v := range c[k] {
			c[k][i] = float32(clampByte(v))
		}
	}
	wk.gdone = fit(wk.gdone, small)
	done := wk.gdone
	clear(done)
	for k := range got {
		wk.got[k] = fit(wk.got[k], small)
		got[k] = wk.got[k]
		clear(got[k])
	}
	wk.ga = fit(wk.ga, small)
	a := wk.ga
	for _, r := range []float64{3, 9, 27, 81, 243} { // the nearest ground counts most
		wk.gww = raster.GaussianBlur(raster.Grid[float32]{W: sw, H: sh8, Pix: w}, r, raster.Grid[float32]{W: sw, H: sh8, Pix: wk.gww}).Pix
		ww := wk.gww
		for i := range a {
			a[i] = min(max(ww[i]*20, 0), 1) * (1 - done[i])
		}
		for k := range c {
			wk.gcc = raster.GaussianBlur(raster.Grid[float32]{W: sw, H: sh8, Pix: c[k]}, r, raster.Grid[float32]{W: sw, H: sh8, Pix: wk.gcc}).Pix
			cc := wk.gcc
			for i := range a {
				got[k][i] += cc[i] / max(ww[i], 1e-6) * a[i]
			}
		}
		for i := range a {
			done[i] += a[i]
		}
	}
	for i := range small {
		d := max(done[i], 1e-6)
		for k := range got {
			got[k][i] /= d
		}
	}
	// the two full size buffers are not used past this point: they live in wk, so let them go now
	wk.gray, wk.gsrc = nil, nil
	return got, sw
}

func anyTrue(a []bool) bool {
	for _, v := range a {
		if v {
			return true
		}
	}
	return false
}

// clampByte rounds half to even and clips into 0..255 (numpy round).
func clampByte(v float32) uint8 {
	return uint8(min(max(math.RoundToEven(float64(v)), 0), 255))
}

// Top is the height of what is seen with nothing cut (shoot(whole=True)): Z for the box at k px per
// radar px.
func (l *Level) Top(box Box, k float64) []float32 {
	s := l.In.Scale
	W := int(math.RoundToEven(box.W * k))
	H := int(math.RoundToEven(box.H * k))
	wk := l.Work
	if wk == nil {
		wk = &Work{}
	}
	c0, r0 := blockPx(box, k)
	l.S.RenderGeometry(orthodraw.View{X0: l.In.PosX, Y1: l.In.PosY, Upp: s / k, W: W, H: H, Col0: c0, Row0: r0}, openCut(), &wk.top)
	return wk.top.Z
}

// dropTop releases the frame that Top rendered into: the caller has read its heights.
func (w *Work) dropTop() {
	if w != nil {
		w.top = orthodraw.Frame{}
	}
}

// openCut lets everything through: one cell that is higher than any height.
func openCut() *orthodraw.Cut {
	return &orthodraw.Cut{H: []float32{1e6}, GW: 1, GH: 1, GX: -1e6, GY: -1e6, Cell: 2e6}
}
