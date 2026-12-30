package radartiles

import (
	"slices"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/orthodraw"
)

// TestOpenCutTopSharedEqualsFresh checks what NewMapAt relies on when it takes the open-cut heights of the
// whole map once for both calls of Uncut: the heights of a level do not change them, the shots made in between
// do not either, and the frame kept from the first call is the one a fresh Top gives.
func TestOpenCutTopSharedEqualsFresh(t *testing.T) {
	floor := quadTris(0, 0, 128, 128, 0)
	roof := quadTris(40, 40, 80, 80, 100)
	tris := append(append([]Tri(nil), floor...), roof...)
	mat := []int32{0, 0, 1, 1}
	mats := []orthodraw.Material{plainMat(1, 0, 0), plainMat(0, 0, 1)}
	full := Box{0, 0, 1024, 1024}

	first := synthLevel(t, tris, mat, mats, 54)
	first.Work = &Work{}
	first.ShootGeometry(full, 4)
	shared := slices.Clone(first.Top(full, 4))
	first.Work.dropTop()

	// the second call: other heights, and a shot made on the level before its Top
	second := &Level{In: first.In, W: first.W, H: synthHeights(-20), S: first.S, Work: first.Work}
	second.ShootGeometry(full, 4)
	again := second.Top(full, 4)
	if !slices.Equal(shared, again) {
		t.Fatalf("the open-cut heights of the second call differ from the first's")
	}

	fresh := synthLevel(t, tris, mat, mats, 54)
	fresh.Work = &Work{}
	if got := fresh.Top(full, 4); !slices.Equal(shared, got) {
		t.Fatalf("the shared open-cut heights differ from a fresh Top")
	}
}
