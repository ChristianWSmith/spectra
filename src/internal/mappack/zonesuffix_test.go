package mappack

import (
	"math"
	"reflect"
	"testing"
)

// zonePlace is one extractable place: a name, its label and a hull centroid,
// with a three-point outline around the centroid so ZonesFromPlaces would
// keep it (dedupPlaceNames only takes part in zones that ship).
func zonePlace(name, label string, c [3]float64) packPlace {
	return packPlace{
		Name:     name,
		Label:    label,
		Centroid: c,
		Footprint: [][2]float64{
			{c[0] - 1, c[1] - 1},
			{c[0] + 1, c[1] - 1},
			{c[0], c[1] + 1},
		},
	}
}

// TestPackCenterMapsRadarMiddleToWorld pins the center ruling: the radar
// image's middle pixel through the pack transform (translate + uniform scale
// + Y-flip), with the de_inferno numbers as the acceptance fixture, and the
// skip paths that leave centerOK false.
func TestPackCenterMapsRadarMiddleToWorld(t *testing.T) {
	meta := packMeta{
		Radar:     &packRadar{Width: 1024, Height: 1024},
		Transform: &packXform{PosX: -2087, PosY: 3870, Scale: 4.9},
	}
	c, ok := packCenter(meta)
	if !ok {
		t.Fatal("packCenter: not ok for the de_inferno manifest")
	}
	if math.Abs(c[0]-421.8) > 1e-9 || math.Abs(c[1]-1361.2) > 1e-9 {
		t.Errorf("packCenter = (%v, %v), want (421.8, 1361.2)", c[0], c[1])
	}
	// The frame is the constant mapFrame square whatever the texture's size:
	// a plain manifest at the origin, scale 1, centres on (512, -512).
	for _, w := range []int{100, 1024, 0} {
		plain, ok := packCenter(packMeta{
			Radar:     &packRadar{Width: w, Height: w},
			Transform: &packXform{PosX: 0, PosY: 0, Scale: 1},
		})
		if !ok || plain != [2]float64{512, -512} {
			t.Errorf("radar %d: plain center = (%v, %v, %v), want (512, -512, true)", w, plain[0], plain[1], ok)
		}
	}
	// No radar, no transform, or a degenerate transform: no center.
	for name, m := range map[string]packMeta{
		"no radar":     {Transform: &packXform{PosX: 1, PosY: 1, Scale: 1}},
		"no transform": {Radar: &packRadar{Width: 1024, Height: 1024}},
		"zero scale":   {Radar: &packRadar{Width: 10, Height: 10}, Transform: &packXform{PosX: 1, PosY: 1}},
	} {
		if _, ok := packCenter(m); ok {
			t.Errorf("%s: packCenter ok, want false", name)
		}
	}
}

// TestDedupPlaceNamesPrefixesFromTheCentralMember is the owner's example: the
// member to the north-west and more than 45° below the central member takes
// "NWL" before the name, and the central member keeps name and label
// byte-identical.
func TestDedupPlaceNamesPrefixesFromTheCentralMember(t *testing.T) {
	places := []packPlace{
		zonePlace("Zonename", "Zonename", [3]float64{0, 0, 100}),
		zonePlace("Zonename", "Zonename", [3]float64{-100, 100, -100}),
	}
	dedupPlaceNames(places, [2]float64{0, 0}, true)
	if places[0].Name != "Zonename" || places[0].Label != "Zonename" {
		t.Errorf("central member = %q/%q, want Zonename/Zonename", places[0].Name, places[0].Label)
	}
	if places[1].Name != "NWL Zonename" || places[1].Label != "NWL Zonename" {
		t.Errorf("member = %q/%q, want NWL Zonename/NWL Zonename", places[1].Name, places[1].Label)
	}
}

// TestDedupPlaceNamesLeavesDistinctNamesUntouched is the control: a set with
// no duplicated name comes out byte-identical, even with the center valid.
func TestDedupPlaceNamesLeavesDistinctNamesUntouched(t *testing.T) {
	places := []packPlace{
		zonePlace("Banana", "Banana", [3]float64{208, 1396, 192}),
		zonePlace("Pit", "Pit", [3]float64{-500, 400, 64}),
		zonePlace("Library", "Library", [3]float64{900, -200, 128}),
	}
	before := append([]packPlace(nil), places...)
	dedupPlaceNames(places, [2]float64{421.8, 1361.2}, true)
	if !reflect.DeepEqual(places, before) {
		t.Errorf("places changed:\n got %+v\nwant %+v", places, before)
	}
}

// TestDedupPlaceNamesNumbersSameDirectionClaims pins the owner-ruled
// numbering: three members in one octant become "NW Site", "NW Site 2",
// "NW Site 3" — the first claimant keeps the clean form — and a member
// coincident with the central one (no mark at all) numbers around the name
// the central member holds.
func TestDedupPlaceNamesNumbersSameDirectionClaims(t *testing.T) {
	t.Run("same octant", func(t *testing.T) {
		places := []packPlace{
			zonePlace("Site", "Site", [3]float64{0, 0, 0}),
			zonePlace("Site", "Site", [3]float64{-100, 100, 0}),
			zonePlace("Site", "Site", [3]float64{-200, 200, 0}),
			zonePlace("Site", "Site", [3]float64{-300, 300, 0}),
		}
		dedupPlaceNames(places, [2]float64{0, 0}, true)
		want := []string{"Site", "NW Site", "NW Site 2", "NW Site 3"}
		for i, w := range want {
			if places[i].Name != w {
				t.Errorf("place %d name = %q, want %q", i, places[i].Name, w)
			}
			if places[i].Label != w {
				t.Errorf("place %d label = %q, want %q", i, places[i].Label, w)
			}
		}
	})
	t.Run("coincident with the central member", func(t *testing.T) {
		places := []packPlace{
			zonePlace("Coin", "Coin", [3]float64{0, 0, 0}),
			zonePlace("Coin", "Coin", [3]float64{0, 0, 0}),
		}
		dedupPlaceNames(places, [2]float64{0, 0}, true)
		if places[0].Name != "Coin" {
			t.Errorf("central member = %q, want Coin", places[0].Name)
		}
		if places[1].Name != "Coin 2" {
			t.Errorf("coincident member = %q, want Coin 2", places[1].Name)
		}
	})
}

// TestDedupPlaceNamesEquidistantTieKeepsFirstPosition pins the tie-break:
// two members at the same distance from the center, the first position keeps
// the name.
func TestDedupPlaceNamesEquidistantTieKeepsFirstPosition(t *testing.T) {
	places := []packPlace{
		zonePlace("Tie", "Tie", [3]float64{100, 0, 0}),
		zonePlace("Tie", "Tie", [3]float64{-100, 0, 0}),
	}
	dedupPlaceNames(places, [2]float64{0, 0}, true)
	if places[0].Name != "Tie" {
		t.Errorf("first position = %q, want Tie (it keeps the name on a tie)", places[0].Name)
	}
	if places[1].Name != "W Tie" {
		t.Errorf("second position = %q, want W Tie", places[1].Name)
	}
}

// TestDedupPlaceNamesInfernoBananaFixture is the acceptance fixture against
// real extraction numbers: de_inferno's transform (pos_x −2087, pos_y 3870,
// scale 4.9) and its 1024×1024 radar put the center at (421.8, 1361.2); the
// Banana at (208, 1396) is ~217 away and keeps the name, the one at
// (624, 2036) is ~705 away at a 56.9° bearing (NE octant, level) and becomes
// "NE Banana".
func TestDedupPlaceNamesInfernoBananaFixture(t *testing.T) {
	meta := packMeta{
		Radar:     &packRadar{Width: 1024, Height: 1024},
		Transform: &packXform{PosX: -2087, PosY: 3870, Scale: 4.9},
	}
	center, ok := packCenter(meta)
	if !ok {
		t.Fatal("packCenter: not ok")
	}
	places := []packPlace{
		zonePlace("Banana", "Banana", [3]float64{208, 1396, 192.7344970703125}),
		zonePlace("Banana", "Banana", [3]float64{624, 2036, 192.7344970703125}),
	}
	dedupPlaceNames(places, center, true)
	if places[0].Name != "Banana" || places[0].Label != "Banana" {
		t.Errorf("central Banana = %q/%q, want Banana/Banana", places[0].Name, places[0].Label)
	}
	if places[1].Name != "NE Banana" || places[1].Label != "NE Banana" {
		t.Errorf("other Banana = %q/%q, want NE Banana/NE Banana", places[1].Name, places[1].Label)
	}
}

// TestCompassOctantAndElevationBoundaries pins the band arithmetic:
// half-open 45° octants centred on their directions (exactly 22.5° is NE,
// exactly −22.5° is E — the band's lower edge belongs to it) and the strict
// ±45° elevation threshold (the bound itself is unmarked).
func TestCompassOctantAndElevationBoundaries(t *testing.T) {
	octants := []struct {
		bearing float64
		want    string
	}{
		{0, "E"},
		{math.Pi / 8, "NE"},      // exactly +22.5° → NE (lower edge inclusive)
		{math.Pi / 4, "NE"},      // exactly 45° → mid-NE
		{3 * math.Pi / 8, "N"},   // exactly 67.5° → N (lower edge inclusive)
		{math.Pi / 2, "N"},       // due north
		{5 * math.Pi / 8, "NW"},  // exactly 112.5° → NW
		{3 * math.Pi / 4, "NW"},  // the owner's example bearing
		{7 * math.Pi / 8, "W"},   // exactly 157.5° → W
		{math.Pi, "W"},           // due west
		{-math.Pi / 8, "E"},      // exactly −22.5° → E (lower edge inclusive)
		{-math.Pi / 4, "SE"},     // exactly −45° → mid-SE
		{-3 * math.Pi / 8, "SE"}, // exactly −67.5° → SE
		{-math.Pi / 2, "S"},      // due south
		{-3 * math.Pi / 4, "SW"}, // exactly −135° → SW
		{-7 * math.Pi / 8, "SW"}, // exactly −157.5° → SW
		{-math.Pi, "W"},          // due west (the branch cut)
	}
	for _, c := range octants {
		if got := compassLetters(c.bearing); got != c.want {
			t.Errorf("compassLetters(%v°) = %q, want %q", c.bearing*180/math.Pi, got, c.want)
		}
	}
	elevations := []struct {
		elev float64
		want string
	}{
		{0, ""},
		{math.Pi / 4, ""}, // exactly +45° → within
		{math.Nextafter(math.Pi/4, math.Inf(1)), "U"}, // a hair above → up
		{math.Pi / 2, "U"}, // straight up
		{-math.Pi / 4, ""}, // exactly −45° → within
		{math.Nextafter(-math.Pi/4, math.Inf(-1)), "L"},
		{-math.Pi / 2, "L"}, // straight down
	}
	for _, c := range elevations {
		if got := elevLetter(c.elev); got != c.want {
			t.Errorf("elevLetter(%v°) = %q, want %q", c.elev*180/math.Pi, got, c.want)
		}
	}
}

// TestDedupPlaceNamesVerticalOffsets pins rule 3's vertical shapes through
// the full rule: a member directly above or below the central one gets only
// the U/L mark (never a compass letter from atan2(0, 0)), and a member whose
// height is unknown (the vertex-mean fallback) takes the compass mark alone.
func TestDedupPlaceNamesVerticalOffsets(t *testing.T) {
	t.Run("directly above", func(t *testing.T) {
		places := []packPlace{
			zonePlace("High", "High", [3]float64{0, 0, 0}),
			zonePlace("High", "High", [3]float64{0, 0, 100}),
		}
		dedupPlaceNames(places, [2]float64{0, 0}, true)
		if places[1].Name != "U High" {
			t.Errorf("member above = %q, want U High", places[1].Name)
		}
	})
	t.Run("directly below", func(t *testing.T) {
		places := []packPlace{
			zonePlace("Deep", "Deep", [3]float64{0, 0, 0}),
			zonePlace("Deep", "Deep", [3]float64{0, 0, -100}),
		}
		dedupPlaceNames(places, [2]float64{0, 0}, true)
		if places[1].Name != "L Deep" {
			t.Errorf("member below = %q, want L Deep", places[1].Name)
		}
	})
	t.Run("vertex-mean fallback takes no U/L mark", func(t *testing.T) {
		fallback := zonePlace("Spot", "Spot", [3]float64{50, -53.333333333333336, 0})
		fallback.Centroid = [3]float64{math.NaN(), math.NaN(), math.NaN()}
		fallback.Footprint = [][2]float64{{40, -60}, {60, -60}, {50, -40}}
		places := []packPlace{
			zonePlace("Spot", "Spot", [3]float64{0, 0, 0}),
			fallback,
		}
		dedupPlaceNames(places, [2]float64{0, 0}, true)
		// Vertex mean (50, −53.3…) is south-east of the central member and
		// has no height: the compass mark only, no L.
		if places[1].Name != "SE Spot" {
			t.Errorf("fallback member = %q, want SE Spot (no U/L without a height)", places[1].Name)
		}
	})
}

// TestDedupPlaceNamesWithoutACenterLeavesNames pins the skip path: with no
// radar center to measure from, every name stays exactly as it was.
func TestDedupPlaceNamesWithoutACenterLeavesNames(t *testing.T) {
	places := []packPlace{
		zonePlace("Banana", "Banana", [3]float64{208, 1396, 192}),
		zonePlace("Banana", "Banana", [3]float64{624, 2036, 192}),
	}
	before := append([]packPlace(nil), places...)
	dedupPlaceNames(places, [2]float64{}, false)
	if !reflect.DeepEqual(places, before) {
		t.Errorf("places changed with centerOK=false:\n got %+v\nwant %+v", places, before)
	}
}

// TestDedupPlaceNamesPreservesOrder is the load-bearing invariant: the
// rename is in place, every element stays at its position (zone_key is a
// zone's position in the set), untouched places keep their bytes, and only
// the duplicated group's other member changes.
func TestDedupPlaceNamesPreservesOrder(t *testing.T) {
	places := []packPlace{
		zonePlace("Alpha", "Alpha", [3]float64{-400, -400, 0}),
		zonePlace("Banana", "Banana", [3]float64{208, 1396, 192}),
		zonePlace("Banana", "Banana", [3]float64{624, 2036, 192}),
		zonePlace("Charlie", "Charlie", [3]float64{700, -700, 0}),
		zonePlace("Delta", "Delta", [3]float64{-900, 900, 0}),
	}
	before := append([]packPlace(nil), places...)
	dedupPlaceNames(places, [2]float64{0, 0}, true)
	wantNames := []string{"Alpha", "Banana", "NE Banana", "Charlie", "Delta"}
	for i, w := range wantNames {
		if places[i].Name != w {
			t.Errorf("place %d name = %q, want %q (order must not move)", i, places[i].Name, w)
		}
	}
	for i := range places {
		if places[i].Centroid != before[i].Centroid {
			t.Errorf("place %d centroid moved: %v → %v", i, before[i].Centroid, places[i].Centroid)
		}
	}
	// The untouched places — the singletons and the central member — are
	// byte-identical, not merely equal in name.
	for _, i := range []int{0, 1, 3, 4} {
		if !reflect.DeepEqual(places[i], before[i]) {
			t.Errorf("place %d changed:\n got %+v\nwant %+v", i, places[i], before[i])
		}
	}
}

// TestSuffixNamesNumbering pins the one numbering helper: the first claimant
// keeps the clean form, later ones take the number at the name end.
func TestSuffixNamesNumbering(t *testing.T) {
	cases := []struct {
		base string
		n    int
		want string
	}{
		{"NW Banana", 1, "NW Banana"},
		{"NW Banana", 2, "NW Banana 2"},
		{"NW Banana", 3, "NW Banana 3"},
		{"Banana", 2, "Banana 2"},
	}
	for _, c := range cases {
		if got := suffixNames(c.base, c.n); got != c.want {
			t.Errorf("suffixNames(%q, %d) = %q, want %q", c.base, c.n, got, c.want)
		}
	}
}
