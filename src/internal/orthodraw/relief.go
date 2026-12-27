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

// Light adds the relief and a soft contact shadow where the ground lies below its surroundings, and
// returns the RGB bytes in a new slice (out is reused when it fits). Pixels in Cap keep their colour.
func Light(in Relief, out []uint8) []uint8 {
	n := in.W * in.H
	out = resize(out, 3*n)
	z := make([]float32, n)
	none := make([]bool, n)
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
	wall := make([]float32, n)
	for i, c := range in.Cap {
		if c {
			wall[i] = 1
		}
	}
	ao := make([]float32, n)
	for i := range ao {
		ao[i] = 1
	}
	zg := raster.Grid[float32]{W: in.W, H: in.H, Pix: z}
	wg := raster.Grid[float32]{W: in.W, H: in.H, Pix: wall}
	var dg, wbg raster.Grid[float32]
	for _, p := range [...]struct {
		u float64
		a float32
	}{{6, .22}, {22, .20}} {
		r := math.Max(p.u/in.Upp, .8)
		dg = raster.GaussianBlur(zg, r, dg)
		wbg = raster.GaussianBlur(wg, r, wbg)
		for i := range ao {
			side := (dg.Pix[i] - z[i]) / float32(2.0*p.u)
			side = max(side, wbg.Pix[i]*1.4)
			ao[i] -= p.a * min(max(side, 0), 1)
		}
	}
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

// Shrink scales an RGB picture of w x h down to dw x dh and returns RGBA. Pixels not shown are cleared
// first, and the colour is divided by the coverage (area average of shown), so the edge of the drawn part
// takes its own colour and gets no dark fringe. Alpha is the coverage, 0..255. Exact halving is the fast
// path; other sizes use the raster area resize.
func Shrink(rgb []uint8, shown []bool, w, h, dw, dh int) []uint8 {
	cl := make([]float32, 3*w*h)
	cov := make([]float32, w*h)
	for i := range cov {
		if shown[i] {
			cov[i] = 255
		}
		for c := 0; c < 3; c++ {
			if shown[i] {
				cl[3*i+c] = float32(rgb[3*i+c])
			}
		}
	}
	cc := raster.AreaResize(cl, w, h, 3, dw, dh, nil)
	ca := raster.AreaResize(cov, w, h, 1, dw, dh, nil)
	out := make([]uint8, 4*dw*dh)
	for i := 0; i < dw*dh; i++ {
		a := float32(math.RoundToEven(float64(ca[i])))
		den := math.Max(float64(a), 1)
		for c := 0; c < 3; c++ {
			v := float64(cc[3*i+c]) * (255 / den)
			out[4*i+c] = uint8(math.Max(0, math.Min(math.RoundToEven(v), 255)))
		}
		out[4*i+3] = uint8(a)
	}
	return out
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
