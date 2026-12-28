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
}

// FillFunc paints the floors that have no visible geometry. hole marks the pixels to paint, ground
// the pixels whose colour may be used, floor holds the height they get. It writes RGB, Z and NZ.
type FillFunc func(sh *Shot, hole, ground []bool, floor []float32)

// Level is what the shots of one level need: the frame, the walkable grid, the cut heights and the
// scene of the materials in use.
type Level struct {
	In *Input
	W  *Walk
	H  *Heights
	S  *orthodraw.Scene
}

// Shoot draws box at k px per radar px, cut at the heights of the map. fill (nil: fillFromGround)
// paints the floors without visible geometry. One Scene is used by one caller at a time.
func (l *Level) Shoot(box Box, k float64, fill FillFunc) *Shot {
	if fill == nil {
		fill = fillFromGround
	}
	s := l.In.Scale
	W := int(math.RoundToEven(box.W * k))
	H := int(math.RoundToEven(box.H * k))
	upp := s / k
	x0 := l.In.PosX + box.X*s
	y1 := l.In.PosY - box.Y*s
	n := l.W.N
	var f orthodraw.Frame
	l.S.Render(orthodraw.View{X0: x0, Y1: y1, Upp: upp, W: W, H: H},
		&orthodraw.Cut{H: l.H.Cut, GW: n, GH: n, GX: l.W.X0, GY: l.W.Y0, Cell: Cell}, &f)
	sh := &Shot{W: W, H: H, RGB: make([]uint8, 3*W*H), Z: f.Z, NZ: f.NZ, ID: f.ID}
	for i := 0; i < W*H; i++ {
		sh.RGB[3*i], sh.RGB[3*i+1], sh.RGB[3*i+2] = f.RGBA[4*i], f.RGBA[4*i+1], f.RGBA[4*i+2]
	}
	f.RGBA = nil // the copy is all that is needed of it
	// the cell of every pixel, nearest neighbour, as cut.py samples the grid
	base := make([]float32, W*H)
	sh.Dist = make([]float32, W*H)
	cellX := make([]int, W)
	for x := range cellX {
		cellX[x] = clampInt(int(math.Floor((x0+(float64(x)+.5)*upp-l.W.X0)/Cell)), 0, n-1)
	}
	for y := 0; y < H; y++ {
		j := clampInt(int(math.Floor((y1-(float64(y)+.5)*upp-l.W.Y0)/Cell)), 0, n-1)
		for x := 0; x < W; x++ {
			c := j*n + cellX[x]
			base[y*W+x] = l.H.Base[c]
			sh.Dist[y*W+x] = l.H.Dist[c]
		}
	}
	hole := make([]bool, W*H)
	ground := make([]bool, W*H)
	for i := range hole {
		onFloor := sh.Dist[i] == 0
		hole[i] = onFloor && sh.ID[i] < 0
		ground[i] = onFloor && sh.ID[i] >= 0 && math.Abs(float64(sh.Z[i]-base[i])) < Step
	}
	fill(sh, hole, ground, base)
	sh.Over = make([]float32, W*H)
	for i := range sh.Over {
		sh.Over[i] = sh.Z[i] - base[i]
	}
	// walls: the cut's tall weight, sampled at the pixel centres (remap, replicate edge). The x of
	// the centres is the same on every row and the y is one per row, so the remap is done row by row.
	mxRow := make([]float32, W)
	for x := range mxRow {
		mxRow[x] = float32((x0+(float64(x)+.5)*upp-l.W.X0)/Cell - .5)
	}
	tallGrid := raster.Grid[float32]{W: n, H: n, Pix: l.H.Tall}
	var tall []float32
	sh.Inside = make([]bool, W*H)
	for y := 0; y < H; y++ {
		cy := float32((y1-(float64(y)+.5)*upp-l.W.Y0)/Cell - .5)
		tall = raster.RemapRow(tallGrid, mxRow, cy, tall)
		for x := 0; x < W; x++ {
			i := y*W + x
			noSurface := sh.NZ[i] < 0 || sh.ID[i] < 0
			low := sh.Over[i] < Step
			wall := tall[x] > .5 && low
			room := low && sh.Dist[i] > Around
			sh.Inside[i] = wall || (sh.Dist[i] > 0 && (noSurface || room))
		}
	}
	onFloor := make([]bool, W*H)
	for i, d := range sh.Dist {
		onFloor[i] = d == 0
	}
	sh.Near = raster.Dilate(raster.Grid[bool]{W: W, H: H, Pix: onFloor}, raster.Disc(int(Wall/upp)), raster.Grid[bool]{}).Pix
	return sh
}

// fillFromGround paints the holes from the ground around them: a blur at 1/8 of the picture, the
// nearest ground counting most (cut.py fill). Colours are quantised to bytes first, as cv2 does on
// uint8 input.
func fillFromGround(sh *Shot, hole, ground []bool, floor []float32) {
	if !anyTrue(hole) {
		return
	}
	got, sw := groundBlur(sh, ground)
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

// groundBlur is the colour of the ground at 1/8 of the picture (sw px wide, sh.H/8 high): the
// blurred colours of the ground pixels, nearest ground counting most. It reads sh and writes nothing.
func groundBlur(sh *Shot, ground []bool) (got [3][]float32, sw int) {
	const f = 8
	sw, sh8 := sh.W/f, sh.H/f
	gf := make([]float32, sh.W*sh.H)
	for i, g := range ground {
		if g {
			gf[i] = 1
		}
	}
	w := raster.AreaResize(gf, sh.W, sh.H, 1, sw, sh8, nil)
	var c [3][]float32
	// one full size buffer for the three channels: each is resized before the next is filled
	src := gf
	for k := range c {
		for i, g := range ground {
			src[i] = 0
			if g {
				src[i] = float32(sh.RGB[3*i+k])
			}
		}
		c[k] = raster.AreaResize(src, sh.W, sh.H, 1, sw, sh8, nil)
		for i, v := range c[k] {
			c[k][i] = float32(clampByte(v))
		}
	}
	small := sw * sh8
	done := make([]float32, small)
	for k := range got {
		got[k] = make([]float32, small)
	}
	for _, r := range []float64{3, 9, 27, 81, 243} { // the nearest ground counts most
		ww := raster.GaussianBlur(raster.Grid[float32]{W: sw, H: sh8, Pix: w}, r, raster.Grid[float32]{}).Pix
		a := make([]float32, small)
		for i := range a {
			a[i] = min(max(ww[i]*20, 0), 1) * (1 - done[i])
		}
		for k := range c {
			cc := raster.GaussianBlur(raster.Grid[float32]{W: sw, H: sh8, Pix: c[k]}, r, raster.Grid[float32]{}).Pix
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
	var f orthodraw.Frame
	l.S.Render(orthodraw.View{X0: l.In.PosX + box.X*s, Y1: l.In.PosY - box.Y*s, Upp: s / k, W: W, H: H}, openCut(), &f)
	return f.Z
}

// openCut lets everything through: one cell that is higher than any height.
func openCut() *orthodraw.Cut {
	return &orthodraw.Cut{H: []float32{1e6}, GW: 1, GH: 1, GX: -1e6, GY: -1e6, Cell: 2e6}
}
