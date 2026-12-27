package raster

import "math"

// infSq stands for "no seed in this column". It is far above any real squared distance on a
// map-sized grid, and exact in float64 when the envelope intersects parabolas with it.
const infSq = int64(1) << 40

// EDT is the exact Euclidean distance transform with feature indices, the scipy call
// distance_transform_edt(~seed, return_indices=True): for every pixel it gives the distance to the
// nearest seed (seed true, distance 0) and the flat index y*W+x of that seed. Where the grid has no
// seed the distance is +Inf and the index is -1. Ties between equally near seeds may resolve to a
// different seed than scipy picks; the distance is the same. dist and idx are reused when they
// already have the size of seed.
func EDT(seed Grid[bool], dist Grid[float32], idx Grid[int32]) (Grid[float32], Grid[int32]) {
	dist = Same(dist, seed.W, seed.H)
	idx = Same(idx, seed.W, seed.H)
	w, h := seed.W, seed.H
	vd := make([]int64, w*h) // squared vertical distance to the nearest seed in the column
	vy := make([]int32, w*h) // row of that seed
	verticalPass(seed, vd, vy)

	v := make([]int, w)
	z := make([]float64, w+1)
	f := make([]int64, w)
	for y := 0; y < h; y++ {
		row := y * w
		copy(f, vd[row:row+w])
		envelopeRow(f, v, z)
		k := 0
		for q := 0; q < w; q++ {
			for z[k+1] < float64(q) {
				k++
			}
			p := v[k]
			i := row + q
			d := f[p] + int64(q-p)*int64(q-p)
			if d >= infSq {
				dist.Pix[i] = float32(math.Inf(1))
				idx.Pix[i] = -1
				continue
			}
			dist.Pix[i] = float32(math.Sqrt(float64(d)))
			idx.Pix[i] = vy[row+p]*int32(w) + int32(p)
		}
	}
	return dist, idx
}

// EDTDistance is EDT without the feature indices: the distance to the nearest seed only. It skips
// the index bookkeeping, so it is the cheaper call when only distances are needed (the replacement
// for cv2.distanceTransform, exact instead of approximate). dist is reused when it fits.
func EDTDistance(seed Grid[bool], dist Grid[float32]) Grid[float32] {
	dist = Same(dist, seed.W, seed.H)
	w, h := seed.W, seed.H
	vd := make([]int64, w*h)
	verticalPass(seed, vd, nil)

	v := make([]int, w)
	z := make([]float64, w+1)
	f := make([]int64, w)
	for y := 0; y < h; y++ {
		row := y * w
		copy(f, vd[row:row+w])
		envelopeRow(f, v, z)
		k := 0
		for q := 0; q < w; q++ {
			for z[k+1] < float64(q) {
				k++
			}
			p := v[k]
			d := f[p] + int64(q-p)*int64(q-p)
			if d >= infSq {
				dist.Pix[row+q] = float32(math.Inf(1))
			} else {
				dist.Pix[row+q] = float32(math.Sqrt(float64(d)))
			}
		}
	}
	return dist
}

// envelopeRow fills v and z with the lower envelope of the parabolas (q-p)^2 + f[p]: parabola v[k]
// is the lowest on the interval [z[k], z[k+1]]. This is the Felzenszwalb-Huttenlocher 1D transform
// (z needs len(f)+1 entries, v len(f)). z[0] is -Inf, so the stack never empties.
func envelopeRow(f []int64, v []int, z []float64) {
	k := 0
	v[0] = 0
	z[0] = math.Inf(-1)
	z[1] = math.Inf(1)
	for q := 1; q < len(f); q++ {
		for {
			p := v[k]
			s := float64(f[q]+int64(q)*int64(q)-(f[p]+int64(p)*int64(p))) / float64(2*(q-p))
			if s > z[k] {
				k++
				v[k] = q
				z[k] = s
				z[k+1] = math.Inf(1)
				break
			}
			k--
		}
	}
}

// verticalPass fills vd with the squared distance from each pixel to the nearest seed in its column,
// and vy with that seed's row when vy is not nil. A sweep down and a sweep up give the nearest seed
// above and below; the nearer one is kept.
func verticalPass(seed Grid[bool], vd []int64, vy []int32) {
	w, h := seed.W, seed.H
	for x := 0; x < w; x++ {
		last := -1
		for y := 0; y < h; y++ {
			i := y*w + x
			if seed.Pix[i] {
				last = y
			}
			if last < 0 {
				vd[i] = infSq
				continue
			}
			vd[i] = int64(y-last) * int64(y-last)
			if vy != nil {
				vy[i] = int32(last)
			}
		}
		last = -1
		for y := h - 1; y >= 0; y-- {
			i := y*w + x
			if seed.Pix[i] {
				last = y
			}
			if last < 0 {
				continue
			}
			if d := int64(last-y) * int64(last-y); d < vd[i] {
				vd[i] = d
				if vy != nil {
					vy[i] = int32(last)
				}
			}
		}
	}
}
