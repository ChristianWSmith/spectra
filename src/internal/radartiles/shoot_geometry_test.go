package radartiles

import (
	"testing"

	"github.com/ChristianWSmith/spectra/internal/orthodraw"
)

// TestShootGeometrySameAsShoot checks that ShootGeometry gives the same heights, triangles, cells and
// masks as Shoot: a floor with a roof over part of it, a hole the floor is filled into, and a wall.
func TestShootGeometrySameAsShoot(t *testing.T) {
	floor := quadTris(0, 0, 128, 128, 0)
	roof := quadTris(40, 40, 80, 80, 100)
	hole := quadTris(0, 0, 64, 128, 0)
	tris := append(append(append([]Tri(nil), floor...), roof...), hole...)
	mat := []int32{0, 0, 1, 1, 0, 0}
	mats := []orthodraw.Material{plainMat(1, 0, 0), plainMat(0, 0, 1)}
	lv := synthLevel(t, tris, mat, mats, 54)
	full := Box{0, 0, 1024, 1024}
	want := lv.Shoot(full, .25, nil)
	got := lv.ShootGeometry(full, .25)
	if got.W != want.W || got.H != want.H {
		t.Fatalf("size %dx%d, want %dx%d", got.W, got.H, want.W, want.H)
	}
	for i := range want.ID {
		if got.ID[i] != want.ID[i] || got.Z[i] != want.Z[i] || got.NZ[i] != want.NZ[i] ||
			got.Dist[i] != want.Dist[i] || got.Over[i] != want.Over[i] ||
			got.Inside[i] != want.Inside[i] || got.Near[i] != want.Near[i] {
			t.Fatalf("pixel %d differs: geometry id %d z %v nz %v dist %v over %v inside %v near %v; shoot id %d z %v nz %v dist %v over %v inside %v near %v",
				i, got.ID[i], got.Z[i], got.NZ[i], got.Dist[i], got.Over[i], got.Inside[i], got.Near[i],
				want.ID[i], want.Z[i], want.NZ[i], want.Dist[i], want.Over[i], want.Inside[i], want.Near[i])
		}
	}
	for i, c := range got.RGB {
		if c != 0 {
			t.Fatalf("RGB byte %d is %d, want the clear colour of ShootGeometry", i, c)
		}
	}
}
