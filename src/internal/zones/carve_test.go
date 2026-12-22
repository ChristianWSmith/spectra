package zones

import (
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

func sqZone(label string, x0, y0, x1, y1 float64) models.Zone {
	return models.Zone{Name: label, Label: label, Polygon: [][2]float64{{x0, y0}, {x1, y0}, {x1, y1}, {x0, y1}}}
}

// carveCase is one parity row: the zone set, the point, and the zone-set index it must resolve to.
type carveCase struct {
	name  string
	zones []models.Zone
	x, y  float64
	z     *float64
	want  int
}

func TestCarveMembershipParity(t *testing.T) {
	// A zone that is non-convex: an L with arms 10 wide, area 1900, smaller than the square below.
	lshape := models.Zone{Name: "L", Label: "L", Polygon: [][2]float64{
		{50, 50}, {150, 50}, {150, 60}, {60, 60}, {60, 150}, {50, 150},
	}}
	cases := []carveCase{
		{
			name:  "contained hole: the inner zone keeps its own area, the outer one has it cut out",
			zones: []models.Zone{sqZone("outer", 0, 0, 100, 100), sqZone("inner", 20, 20, 40, 40)},
			x:     30, y: 30, want: 1,
		},
		{
			name:  "contained hole: the outer zone still holds the ring around the hole",
			zones: []models.Zone{sqZone("outer", 0, 0, 100, 100), sqZone("inner", 20, 20, 40, 40)},
			x:     60, y: 60, want: 0,
		},
		{
			name:  "partial cut: equal-area overlap goes to the first zone, the second keeps its rest",
			zones: []models.Zone{sqZone("a", 0, 0, 100, 100), sqZone("b", 50, 50, 150, 150)},
			x:     75, y: 75, want: 0,
		},
		{
			name:  "partial cut: the second zone's own part",
			zones: []models.Zone{sqZone("a", 0, 0, 100, 100), sqZone("b", 50, 50, 150, 150)},
			x:     120, y: 120, want: 1,
		},
		{
			name:  "non-convex zone is never carved: the convex zone keeps the overlap",
			zones: []models.Zone{sqZone("big", 0, 0, 100, 100), lshape},
			x:     55, y: 55, want: 0,
		},
		{
			name:  "sliver: a strip of area under one unit is dropped, the point falls back to the nearest centroid",
			zones: []models.Zone{sqZone("a", 0, 0, 100, 100), sqZone("b", 0, 0.005, 100, 100.005)},
			x:     50, y: 100.002, want: 1,
		},
		{
			name:  "outside every outline: nearest centroid",
			zones: []models.Zone{sqZone("a", 0, 0, 100, 100), sqZone("b", 500, 500, 600, 600)},
			x:     450, y: 450, want: 1,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			shapes := Carve(c.zones, Band{})
			if got := Membership(c.zones, shapes, c.x, c.y, c.z); got != c.want {
				t.Errorf("Membership(%v, %v) = %d, want %d", c.x, c.y, got, c.want)
			}
		})
	}
}

// TestCarveSliverHasNoRegion: the sliver's zone keeps no region loops (its strip is dropped).
func TestCarveSliverHasNoRegion(t *testing.T) {
	zs := []models.Zone{sqZone("a", 0, 0, 100, 100), sqZone("b", 0, 0.005, 100, 100.005)}
	for _, s := range Carve(zs, Band{}) {
		if s.Index == 1 && len(s.Loops) != 0 {
			t.Errorf("sliver zone keeps %d loops, want none", len(s.Loops))
		}
	}
}

// TestCarveNonConvexIsNotCut: the convex zone's loops are its full outline (a non-convex zone never
// subtracts from it).
func TestCarveNonConvexIsNotCut(t *testing.T) {
	lshape := models.Zone{Name: "L", Label: "L", Polygon: [][2]float64{
		{50, 50}, {150, 50}, {150, 60}, {60, 60}, {60, 150}, {50, 150},
	}}
	zs := []models.Zone{sqZone("big", 0, 0, 100, 100), lshape}
	for _, s := range Carve(zs, Band{}) {
		if s.Index == 0 && (len(s.Loops) != 1 || len(s.Loops[0]) != 4) {
			t.Errorf("convex zone loops = %v, want its own square", s.Loops)
		}
	}
}

// TestFloorBandHalfOpen: a z belongs to the layer [zMin, zMax) holding it; a z outside every band
// has no floor; a missing z is the default layer; no layers is one open floor.
func TestFloorBandHalfOpen(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	layers := []LayerBand{{ZMin: f(-100), ZMax: f(100)}, {ZMin: f(100), ZMax: f(300)}}
	if b, ok := FloorBand(layers, f(100)); !ok || *b.Lo != 100 {
		t.Errorf("z=100 band = %+v ok=%v, want the upper layer [100,300)", b, ok)
	}
	if _, ok := FloorBand(layers, f(300)); ok {
		t.Errorf("z=300 is outside [100,300): want no floor")
	}
	if b, ok := FloorBand(layers, nil); !ok || *b.Lo != -100 {
		t.Errorf("unknown z band = %+v ok=%v, want the default layer", b, ok)
	}
	if b, ok := FloorBand(nil, f(5)); !ok || b.Lo != nil || b.Hi != nil {
		t.Errorf("no layers band = %+v ok=%v, want open", b, ok)
	}
}
