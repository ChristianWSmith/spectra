package raster

import "math"

// areaWeights gives, for each destination index, the source indices it covers and the share of
// each source pixel (cv2 INTER_AREA on a downscale: every source pixel counts by the part of its
// width that falls inside the destination pixel).
type areaWeights struct {
	first []int
	w     [][]float64
}

func makeAreaWeights(src, dst int) areaWeights {
	scale := float64(src) / float64(dst)
	a := areaWeights{first: make([]int, dst), w: make([][]float64, dst)}
	for d := 0; d < dst; d++ {
		lo, hi := float64(d)*scale, float64(d+1)*scale
		i0 := int(math.Floor(lo))
		i1 := min(int(math.Ceil(hi)), src)
		ws := make([]float64, 0, i1-i0)
		for i := i0; i < i1; i++ {
			ov := math.Min(hi, float64(i+1)) - math.Max(lo, float64(i))
			ws = append(ws, ov/scale)
		}
		a.first[d] = i0
		a.w[d] = ws
	}
	return a
}

// AreaResize shrinks an interleaved float32 image of ch channels from w x h to dw x dh by area
// averaging (cv2.resize INTER_AREA for a downscale; the fractional-overlap weights are the same
// for integer and general factors). Upscaling is not supported: dw, dh must not exceed w, h.
// dst is reused when it has room and must not alias src.
func AreaResize(src []float32, w, h, ch, dw, dh int, dst []float32) []float32 {
	return AreaResizeWith(src, w, h, ch, dw, dh, dst, nil)
}

// AreaResizeWith is AreaResize with its horizontal scratch given: mid is reused when it has room
// (dw*h*ch). It is not read before it is written.
func AreaResizeWith(src []float32, w, h, ch, dw, dh int, dst, mid []float32) []float32 {
	p := NewAreaPlan(w, h, dw, dh)
	if cap(dst) < dw*dh*ch {
		dst = make([]float32, dw*dh*ch)
	}
	dst = dst[:dw*dh*ch]
	// Horizontal pass into a dh-row scratch of h rows, then vertical; both keep channels.
	mid = fitF32(mid, dw*h*ch)
	for y := 0; y < h; y++ {
		p.HorizontalRow(src[y*w*ch:(y+1)*w*ch], ch, mid[y*dw*ch:(y+1)*dw*ch])
	}
	p.VerticalBand(mid, 0, 0, dh, ch, dst)
	return dst
}

// AreaPlan is the area resize of a w x h picture to dw x dh, split so that it can run in bands of
// output rows: a band needs only the source rows it reads (SourceRows), whose horizontal pass
// (HorizontalRow) is the same whichever band asks for it. The sums are those of AreaResize, in the
// same order, so a banded resize gives the same bits.
type AreaPlan struct {
	w, h, dw, dh int
	wx, wy       areaWeights
}

// NewAreaPlan prepares the resize of w x h to dw x dh. It panics when the picture would grow.
func NewAreaPlan(w, h, dw, dh int) AreaPlan {
	if dw > w || dh > h {
		panic("raster: AreaResize only downscales")
	}
	return AreaPlan{w: w, h: h, dw: dw, dh: dh, wx: makeAreaWeights(w, dw), wy: makeAreaWeights(h, dh)}
}

// SourceRows returns the source rows [s0, s1) that the output rows [dy0, dy1) read.
func (p AreaPlan) SourceRows(dy0, dy1 int) (s0, s1 int) {
	last := dy1 - 1
	return p.wy.first[dy0], p.wy.first[last] + len(p.wy.w[last])
}

// HorizontalRow resizes one source row of w values per channel (row, interleaved ch channels) into
// dst, dw values per channel.
func (p AreaPlan) HorizontalRow(row []float32, ch int, dst []float32) {
	for d := 0; d < p.dw; d++ {
		for c := 0; c < ch; c++ {
			var s float64
			for k, wt := range p.wx.w[d] {
				s += wt * float64(row[(p.wx.first[d]+k)*ch+c])
			}
			dst[d*ch+c] = float32(s)
		}
	}
}

// VerticalBand writes the output rows [dy0, dy1) into dst, row dy at offset (dy-dy0)*dw*ch. mid holds
// the horizontal pass of the source rows from s0 on: source row y at offset (y-s0)*dw*ch.
func (p AreaPlan) VerticalBand(mid []float32, s0, dy0, dy1, ch int, dst []float32) {
	for dy := dy0; dy < dy1; dy++ {
		out := dst[(dy-dy0)*p.dw*ch : (dy-dy0+1)*p.dw*ch]
		for i := range out {
			var s float64
			for k, wt := range p.wy.w[dy] {
				s += wt * float64(mid[(p.wy.first[dy]+k-s0)*p.dw*ch+i])
			}
			out[i] = float32(s)
		}
	}
}

// HalfTile is tiles.py half: a half-size RGBA picture whose colour counts by how much is drawn.
// Colour is premultiplied by alpha, averaged 2 x 2, then divided by the average alpha, so no dark
// fringe appears at the edge of the drawn part. src is interleaved RGBA of w x h (both even);
// the result is (w/2) x (h/2) RGBA.
func HalfTile(src []uint8, w, h int) []uint8 {
	pre := make([]float32, w*h*4)
	for i := 0; i < w*h; i++ {
		a := float32(src[i*4+3])
		for c := 0; c < 3; c++ {
			pre[i*4+c] = float32(src[i*4+c]) * (a / 255)
		}
		pre[i*4+3] = a
	}
	avg := AreaResize(pre, w, h, 4, w/2, h/2, nil)
	out := make([]uint8, (w/2)*(h/2)*4)
	for i := 0; i < (w/2)*(h/2); i++ {
		a := avg[i*4+3]
		k := 255 / max(a, 1)
		for c := 0; c < 3; c++ {
			out[i*4+c] = clampByte(avg[i*4+c] * k)
		}
		out[i*4+3] = clampByte(a)
	}
	return out
}

// clampByte rounds half to even like numpy's round and clips into 0..255.
func clampByte(v float32) uint8 {
	r := math.RoundToEven(float64(v))
	return uint8(min(max(r, 0), 255))
}

// Remap samples src at the fractional positions (mapX[i], mapY[i]) with bilinear interpolation and
// BORDER_REPLICATE, cv2.remap(src, mapX, mapY, INTER_LINEAR). The maps are dw*dh values each and
// dst is dw*dh. cv2 quantises the weights to 1/32 of a pixel; the difference is below 1e-3 of the
// value range.
func Remap(src Grid[float32], mapX, mapY []float32, dw, dh int, dst []float32) []float32 {
	if cap(dst) < dw*dh {
		dst = make([]float32, dw*dh)
	}
	dst = dst[:dw*dh]
	for i := range dst {
		dst[i] = remapAt(src, float64(mapX[i]), float64(mapY[i]))
	}
	return dst
}

// RemapRow is Remap for one row of a map whose y is the same for every px: mapX holds the x of
// every px of the row and mapY the one y. dst is len(mapX) values (allocated when cap is short).
// It gives the same bits as Remap on the full maps, without the maps being whole arrays.
func RemapRow(src Grid[float32], mapX []float32, mapY float32, dst []float32) []float32 {
	if cap(dst) < len(mapX) {
		dst = make([]float32, len(mapX))
	}
	dst = dst[:len(mapX)]
	for i := range dst {
		dst[i] = remapAt(src, float64(mapX[i]), float64(mapY))
	}
	return dst
}

// remapAt is the bilinear sample of Remap at (x, y).
func remapAt(src Grid[float32], x, y float64) float32 {
	w, h := src.W, src.H
	x0, y0 := math.Floor(x), math.Floor(y)
	fx, fy := float32(x-x0), float32(y-y0)
	xa, ya := clamp(int(x0), 0, w-1), clamp(int(y0), 0, h-1)
	xb, yb := clamp(int(x0)+1, 0, w-1), clamp(int(y0)+1, 0, h-1)
	top := src.Pix[ya*w+xa]*(1-fx) + src.Pix[ya*w+xb]*fx
	bot := src.Pix[yb*w+xa]*(1-fx) + src.Pix[yb*w+xb]*fx
	return top*(1-fy) + bot*fy
}
