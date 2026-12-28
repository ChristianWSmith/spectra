package raster

import (
	"math"
	"math/rand"
	"testing"
)

// RemapRow must give the same bits as the bilinear sample of each px on its own.
func TestRemapRowEqualsRemap(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	src := Grid[float32]{W: 9, H: 7, Pix: make([]float32, 63)}
	for i := range src.Pix {
		src.Pix[i] = rng.Float32()*100 - 20
	}
	const dw, dh = 13, 11
	mapX := make([]float32, dw*dh)
	mapY := make([]float32, dw*dh)
	for y := 0; y < dh; y++ {
		cy := float32(rng.Float64()*12 - 3)
		for x := 0; x < dw; x++ {
			mapX[y*dw+x] = float32(rng.Float64()*14 - 3)
			mapY[y*dw+x] = cy
		}
	}
	var row []float32
	for y := 0; y < dh; y++ {
		row = RemapRow(src, mapX[y*dw:(y+1)*dw], mapY[y*dw], row)
		for x := 0; x < dw; x++ {
			one := remapAt(src, float64(mapX[y*dw+x]), float64(mapY[y*dw+x]))
			if math.Float32bits(row[x]) != math.Float32bits(one) {
				t.Fatalf("px %d,%d: row %v, px alone %v", x, y, row[x], one)
			}
		}
	}
}
