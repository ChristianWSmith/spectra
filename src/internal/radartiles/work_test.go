package radartiles

import (
	"math"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/orthodraw"
)

// poisonWork fills every buffer of wk with values that no shot may depend on: a shot that reads a
// buffer before writing it differs from one made with fresh memory.
func poisonWork(wk *Work) {
	for _, f := range []*orthodraw.Frame{&wk.frame, &wk.top} {
		for i := range f.RGBA {
			f.RGBA[i] = 0xAB
		}
		for i := range f.Z {
			f.Z[i] = 77
			f.NZ[i] = -3
			f.ID[i] = 9
		}
	}
	for _, b := range [][]uint8{wk.rgb} {
		for i := range b {
			b[i] = 0xCD
		}
	}
	for _, b := range [][]float32{wk.base, wk.dist, wk.over, wk.mx, wk.tall, wk.gray, wk.gsrc,
		wk.gsmall[0], wk.gsmall[1], wk.gsmall[2], wk.gw, wk.gcc, wk.gww, wk.ga, wk.gdone,
		wk.got[0], wk.got[1], wk.got[2], wk.soft, wk.edgeMx, wk.rowA} {
		for i := range b {
			b[i] = 1e3
		}
	}
	for _, b := range [][]bool{wk.hole, wk.ground, wk.onFloor, wk.inside, wk.near, wk.thing, wk.out,
		wk.notShown, wk.slit, wk.shown, wk.capW, wk.thingOut, wk.free} {
		for i := range b {
			b[i] = true
		}
	}
	for i := range wk.cellX {
		wk.cellX[i] = -5
	}
	for i := range wk.piece {
		wk.piece[i] = 12345
	}
	for i := range wk.lab {
		wk.lab[i] = 4242
	}
}

// shotOf copies what a caller of Shoot reads, so two shots can be compared after the second is made.
type shotCopy struct {
	W, H              int
	RGB               []uint8
	Z, NZ, Over, Dist []float32
	ID                []int32
	Inside, Near      []bool
}

func copyShot(sh *Shot) shotCopy {
	return shotCopy{W: sh.W, H: sh.H, RGB: append([]uint8(nil), sh.RGB...),
		Z: append([]float32(nil), sh.Z...), NZ: append([]float32(nil), sh.NZ...),
		Over: append([]float32(nil), sh.Over...), Dist: append([]float32(nil), sh.Dist...),
		ID: append([]int32(nil), sh.ID...), Inside: append([]bool(nil), sh.Inside...),
		Near: append([]bool(nil), sh.Near...)}
}

func sameShot(a, b shotCopy) bool {
	if a.W != b.W || a.H != b.H {
		return false
	}
	for i := range a.RGB {
		if a.RGB[i] != b.RGB[i] {
			return false
		}
	}
	for i := range a.Z {
		if math.Float32bits(a.Z[i]) != math.Float32bits(b.Z[i]) || math.Float32bits(a.NZ[i]) != math.Float32bits(b.NZ[i]) ||
			math.Float32bits(a.Over[i]) != math.Float32bits(b.Over[i]) || math.Float32bits(a.Dist[i]) != math.Float32bits(b.Dist[i]) ||
			a.ID[i] != b.ID[i] || a.Inside[i] != b.Inside[i] || a.Near[i] != b.Near[i] {
			return false
		}
	}
	return true
}

// TestShootWorkIsReusedWithoutChange draws two boxes in both orders with one poisoned Work and
// compares every array with shots made on fresh memory.
func TestShootWorkIsReusedWithoutChange(t *testing.T) {
	tris := append(slab(0, 0, 1024, 1024, 0), box(200, 200, 0, 400, 300, 120)...)
	mats := []orthodraw.Material{plainMat(.8, .3, .2)}
	mat := make([]int32, len(tris))
	lv := synthLevel(t, tris, mat, mats, 60)
	boxes := []Box{{0, 0, 256, 192}, {150, 120, 192, 256}}
	fresh := make([]shotCopy, len(boxes))
	for i, b := range boxes {
		lv.Work = nil
		fresh[i] = copyShot(lv.Shoot(b, 1, nil))
	}
	wk := &Work{}
	poisonWork(wk)
	for _, order := range [][]int{{0, 1}, {1, 0}} {
		for _, i := range order {
			lv.Work = wk
			got := copyShot(lv.Shoot(boxes[i], 1, nil))
			if !sameShot(got, fresh[i]) {
				t.Fatalf("box %d differs when drawn with a reused Work (order %v)", i, order)
			}
		}
	}
}
