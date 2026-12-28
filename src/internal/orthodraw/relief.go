package orthodraw

import (
	"math"

	"github.com/ChristianWSmith/spectra/internal/raster"
)

// Relief is the picture before light: the height and up component of what is seen, the cut walls, and
// the colour as RGB bytes (3 per pixel). Upp is the world units per pixel of the picture.
type Relief struct {
	W, H   int
	Z      []float32
	NZ     []float32
	Cap    []bool
	RGB    []uint8
	Upp    float64
	Top    float32 // height given to the nothing-seen pixels when HasTop; else the highest seen height is used
	HasTop bool
}

// Scratch holds the working buffers of Light and Shrink. One Scratch serves one picture after another;
// its contents are not kept between calls. The results of Light and Shrink live in it until the next
// call on the same Scratch.
type Scratch struct {
	rgb, rgba            []uint8
	z, ao, wall, dg, wbg []float32
	none                 []bool
	blurTmp, blurRows    []float32
	cl, cov, cc, ca      []float32 // cl, cov: one source row of Shrink; cc, ca: one band of output rows
	mid, midCov          []float32 // the horizontal pass of the source rows of one band
}

// shrinkBand is the number of output rows Shrink makes at a time, so the float copies of the picture
// never exist whole.
const shrinkBand = 32

// fitF returns s with length n, reusing its memory when it has room.
func fitF(s []float32, n int) []float32 {
	if cap(s) < n {
		return make([]float32, n)
	}
	return s[:n]
}

// Lend gives the next Light three arrays of at least the picture's size to write in, instead of new
// ones: the caller has finished with them, and their contents are not read again by Light.
func (sc *Scratch) Lend(z, ao, wall []float32) {
	sc.z, sc.ao, sc.wall = z, ao, wall
}

// Light adds the relief and a soft contact shadow where the ground lies below its surroundings, and
// returns the RGB bytes (3 per pixel) in sc's memory. Pixels in Cap keep their colour.
func Light(in Relief, sc *Scratch) []uint8 {
	if sc == nil {
		sc = &Scratch{}
	}
	n := in.W * in.H
	sc.rgb = resize(sc.rgb, 3*n)
	out := sc.rgb
	z := fitF(sc.z, n)
	sc.z = z
	if cap(sc.none) < n {
		sc.none = make([]bool, n)
	}
	none := sc.none[:n]
	hi := float32(math.Inf(-1))
	for i, v := range in.Z {
		none[i] = in.Cap[i] || v < -1e8
		if !none[i] && v > hi {
			hi = v
		}
	}
	top := hi
	if in.HasTop {
		top = in.Top
	}
	for i, v := range in.Z {
		z[i] = v
		if none[i] {
			z[i] = top
		}
	}
	wall := fitF(sc.wall, n)
	sc.wall = wall
	for i, c := range in.Cap {
		wall[i] = 0
		if c {
			wall[i] = 1
		}
	}
	ao := fitF(sc.ao, n)
	sc.ao = ao
	for i := range ao {
		ao[i] = 1
	}
	zg := raster.Grid[float32]{W: in.W, H: in.H, Pix: z}
	wg := raster.Grid[float32]{W: in.W, H: in.H, Pix: wall}
	dg := raster.Grid[float32]{W: in.W, H: in.H, Pix: fitF(sc.dg, n)}
	wbg := raster.Grid[float32]{W: in.W, H: in.H, Pix: fitF(sc.wbg, n)}
	sc.blurTmp = fitF(sc.blurTmp, n)
	sc.blurRows = fitF(sc.blurRows, n)
	for _, p := range [...]struct {
		u float64
		a float32
	}{{6, .22}, {22, .20}} {
		r := math.Max(p.u/in.Upp, .8)
		dg = raster.GaussianBlurWith(zg, r, dg, sc.blurTmp, sc.blurRows)
		wbg = raster.GaussianBlurWith(wg, r, wbg, sc.blurTmp, sc.blurRows)
		for i := range ao {
			side := (dg.Pix[i] - z[i]) / float32(2.0*p.u)
			side = max(side, wbg.Pix[i]*1.4)
			ao[i] -= p.a * min(max(side, 0), 1)
		}
	}
	sc.dg, sc.wbg = dg.Pix, wbg.Pix
	for i := 0; i < n; i++ {
		nz := min(max(in.NZ[i], 0), 1)
		k := (.72 + .28*nz) * ao[i]
		for c := 0; c < 3; c++ {
			v := in.RGB[3*i+c]
			if in.Cap[i] {
				out[3*i+c] = v
				continue
			}
			val := min(max(float32(v)*k*1.08, 0), 255)
			out[3*i+c] = uint8(val)
		}
	}
	return out
}

// Shrink scales an RGB picture of w x h down to dw x dh and returns RGBA in sc's memory. Pixels not
// shown are cleared first, and the colour is divided by the coverage (area average of shown), so the
// edge of the drawn part takes its own colour and gets no dark fringe. Alpha is the coverage, 0..255.
// Exact halving is the fast path; other sizes use the raster area resize.
func Shrink(rgb []uint8, shown []bool, w, h, dw, dh int, sc *Scratch) []uint8 {
	if sc == nil {
		sc = &Scratch{}
	}
	p := raster.NewAreaPlan(w, h, dw, dh)
	sc.cl = fitF(sc.cl, 3*w)
	sc.cov = fitF(sc.cov, w)
	sc.rgba = resize(sc.rgba, 4*dw*dh)
	out := sc.rgba
	for dy0 := 0; dy0 < dh; dy0 += shrinkBand {
		dy1 := min(dy0+shrinkBand, dh)
		s0, s1 := p.SourceRows(dy0, dy1)
		sc.mid = fitF(sc.mid, (s1-s0)*dw*3)
		sc.midCov = fitF(sc.midCov, (s1-s0)*dw)
		for y := s0; y < s1; y++ {
			shrinkRow(rgb, shown, w, y, sc.cl, sc.cov)
			p.HorizontalRow(sc.cl, 3, sc.mid[(y-s0)*dw*3:(y-s0+1)*dw*3])
			p.HorizontalRow(sc.cov, 1, sc.midCov[(y-s0)*dw:(y-s0+1)*dw])
		}
		sc.cc = fitF(sc.cc, (dy1-dy0)*dw*3)
		sc.ca = fitF(sc.ca, (dy1-dy0)*dw)
		p.VerticalBand(sc.mid, s0, dy0, dy1, 3, sc.cc)
		p.VerticalBand(sc.midCov, s0, dy0, dy1, 1, sc.ca)
		cc, ca := sc.cc, sc.ca
		for i := 0; i < (dy1-dy0)*dw; i++ {
			a := float32(math.RoundToEven(float64(ca[i])))
			den := math.Max(float64(a), 1)
			o := dy0*dw + i
			for c := 0; c < 3; c++ {
				v := float64(cc[3*i+c]) * (255 / den)
				out[4*o+c] = uint8(math.Max(0, math.Min(math.RoundToEven(v), 255)))
			}
			out[4*o+3] = uint8(a)
		}
	}
	return out
}

// shrinkRow fills the colour (3 per pixel) and the coverage (0 or 255) of source row y of Shrink.
func shrinkRow(rgb []uint8, shown []bool, w, y int, cl, cov []float32) {
	for x := 0; x < w; x++ {
		i := y*w + x
		cov[x] = 0
		cl[3*x], cl[3*x+1], cl[3*x+2] = 0, 0, 0
		if shown[i] {
			cov[x] = 255
			cl[3*x], cl[3*x+1], cl[3*x+2] = float32(rgb[3*i]), float32(rgb[3*i+1]), float32(rgb[3*i+2])
		}
	}
}

// Half halves an RGBA picture (w x h, even sides) and returns RGBA: colour weighted by alpha, averaged,
// then divided by the averaged alpha again, as the research renderer does.
func Half(rgba []uint8, w, h int) []uint8 {
	dw, dh := w/2, h/2
	out := make([]uint8, 4*dw*dh)
	for y := 0; y < dh; y++ {
		for x := 0; x < dw; x++ {
			var acc [4]float32
			for k := 0; k < 4; k++ {
				sx, sy := 2*x+k%2, 2*y+k/2
				o := 4 * (sy*w + sx)
				a := float32(rgba[o+3])
				for c := 0; c < 3; c++ {
					acc[c] += float32(rgba[o+c]) * (a / 255)
				}
				acc[3] += a
			}
			for c := 0; c < 4; c++ {
				acc[c] /= 4
			}
			den := max(acc[3], 1)
			o := 4 * (y*dw + x)
			for c := 0; c < 3; c++ {
				v := acc[c] * (255 / den)
				out[o+c] = uint8(min(max(float32(math.RoundToEven(float64(v))), 0), 255))
			}
			out[o+3] = uint8(min(max(float32(math.RoundToEven(float64(acc[3]))), 0), 255))
		}
	}
	return out
}
