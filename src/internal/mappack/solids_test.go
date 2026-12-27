package mappack

import (
	"math"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/source2"
)

// boxTris returns the twelve triangles of an axis-aligned box of half size h
// centred on the origin, wound outwards, or all inwards when inside is set.
func boxTris(h float32, inside bool) [][3]source2.Vec3 {
	var out [][3]source2.Vec3
	for k := 0; k < 3; k++ {
		for _, s := range []float32{h, -h} {
			a, b := (k+1)%3, (k+2)%3
			corner := func(u, v float32) source2.Vec3 {
				var p source2.Vec3
				p[k] = s
				p[a] = u
				p[b] = v
				return p
			}
			quad := []source2.Vec3{corner(-h, -h), corner(h, -h), corner(h, h), corner(-h, h)}
			tris := [][3]source2.Vec3{{quad[0], quad[1], quad[2]}, {quad[0], quad[2], quad[3]}}
			for _, t := range tris {
				n := cross3(sub(t[1], t[0]), sub(t[2], t[0]))
				c := [3]float64{}
				c[k] = float64(s)
				if dot3(n, c) < 0 {
					t[1], t[2] = t[2], t[1]
				}
				if inside {
					t[0], t[2] = t[2], t[0]
				}
				out = append(out, t)
			}
		}
	}
	return out
}

func sub(a, b source2.Vec3) [3]float64 {
	return [3]float64{float64(a[0] - b[0]), float64(a[1] - b[1]), float64(a[2] - b[2])}
}

// signedVolume is the volume of a closed triangle set (positive when outwards).
func signedVolume(tris []source2.CollisionTri) float64 {
	v := 0.0
	for _, t := range tris {
		v += dot3(toF(t.Pos[0]), cross3(toF(t.Pos[1]), toF(t.Pos[2]))) / 6
	}
	return v
}

// A small closed mesh with inside-out faces is turned round to outwards.
func TestSolidsTurnsSmallInsideOutMesh(t *testing.T) {
	var tris []source2.CollisionTri
	for _, p := range boxTris(10, true) {
		tris = append(tris, source2.CollisionTri{Pos: p, Attr: 2})
	}
	if v := signedVolume(tris); v >= 0 {
		t.Fatalf("test box is not inside out: volume %v", v)
	}
	col := &source2.Collision{
		Attributes: []source2.CollisionAttribute{{}, {}, {}},
		Tris:       tris,
	}
	got := Solids(col, false)
	if len(got) != 12 {
		t.Fatalf("got %d solids, want 12", len(got))
	}
	if v := signedVolume(got); math.Abs(v-8000) > 1e-6 {
		t.Errorf("turned volume = %v, want 8000 (box of side 20)", v)
	}
}

// The attribute filter: player clips count only with clips, npc clips and
// grenade clips never, windows never, and anything excluded from the player
// never.
func TestSolidsAttributeFilter(t *testing.T) {
	attrs := []source2.CollisionAttribute{
		{InteractAs: []string{"playerclip"}},
		{InteractAs: []string{"npcclip"}},
		{},
		{InteractExclude: []string{"player"}},
		{InteractAs: []string{"Window"}},
		{InteractAs: []string{"ladder"}},
	}
	var tris []source2.CollisionTri
	for i := range attrs {
		tris = append(tris, source2.CollisionTri{Attr: int32(i)})
	}
	count := func(clips bool) map[int32]bool {
		got := map[int32]bool{}
		for _, t := range Solids(&source2.Collision{Attributes: attrs, Tris: tris}, clips) {
			got[t.Attr] = true
		}
		return got
	}
	if got := count(false); len(got) != 2 || !got[2] || !got[5] {
		t.Errorf("without clips: attrs %v, want {2, 5}", got)
	}
	if got := count(true); len(got) != 3 || !got[0] {
		t.Errorf("with clips: attrs %v, want {0, 2, 5}", got)
	}
}

// Ladder volumes: a vertical plate of ladder triangles is one ladder, with
// its foot, top and half width.
func TestLaddersFromPlate(t *testing.T) {
	plate := [][3]source2.Vec3{
		{{0, 0, 0}, {10, 0, 0}, {10, 0, 100}},
		{{0, 0, 0}, {10, 0, 100}, {0, 0, 100}},
	}
	var tris []source2.CollisionTri
	for _, p := range plate {
		tris = append(tris, source2.CollisionTri{Pos: p, Attr: 0})
	}
	col := &source2.Collision{Attributes: []source2.CollisionAttribute{{InteractAs: []string{"ladder"}}}, Tris: tris}
	lad := Ladders(col)
	if len(lad) != 1 {
		t.Fatalf("got %d ladders, want 1", len(lad))
	}
	l := lad[0]
	if math.Abs(l.HalfWidth-5) > 1e-6 || l.Foot != 0 || l.Top != 100 {
		t.Errorf("ladder = %+v, want half width 5, foot 0, top 100", l)
	}
	if math.Abs(math.Abs(l.Normal[1])-1) > 1e-6 {
		t.Errorf("normal = %v, want along y", l.Normal)
	}
}

func TestLevelZRangeAndSpawnOrigin(t *testing.T) {
	sections := []Section{{Name: "default", ZMin: -100, ZMax: 200}, {Name: "lower", ZMin: -500, ZMax: -101}}
	if lo, hi := LevelZRange(sections, "upper"); lo != -100 || hi != 200 {
		t.Errorf("upper = [%v, %v), want [-100, 200)", lo, hi)
	}
	if lo, hi := LevelZRange(sections, "lower"); lo != -500 || hi != -101 {
		t.Errorf("lower = [%v, %v)", lo, hi)
	}
	if lo, _ := LevelZRange(sections, "missing"); lo != -1e9 {
		t.Errorf("missing level lo = %v, want -1e9", lo)
	}
	if o, ok := spawnOrigin("382.1 2102.4 -109"); !ok || o != [3]float64{382.1, 2102.4, -109} {
		t.Errorf("text origin = %v %v", o, ok)
	}
	if _, ok := spawnOrigin("382.1 2102.4"); ok {
		t.Error("two-number text origin accepted")
	}
}
