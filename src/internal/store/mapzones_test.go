package store

import "testing"

// TestReplaceMapZones: a map's zones round-trip, a re-import replaces them
// (no stale rows), another map's zones are untouched, and an empty list
// clears the map.
func TestReplaceMapZones(t *testing.T) {
	s, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })

	count := func(mapName string) int {
		var n int
		if err := s.db.QueryRow(`SELECT COUNT(*) FROM map_zones WHERE map = ?`, mapName).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	mirage := []MapZone{
		{Map: "de_mirage", Place: "BombsiteA", Label: "Bombsite A", X: 1, Y: 2, Z: 3},
		{Map: "de_mirage", Place: "Middle", Label: "Middle", X: 4, Y: 5, Z: 6},
	}
	if err := s.ReplaceMapZones("de_mirage", mirage); err != nil {
		t.Fatal(err)
	}
	if err := s.ReplaceMapZones("de_dust2", []MapZone{{Map: "de_dust2", Place: "LongA", Label: "Long A"}}); err != nil {
		t.Fatal(err)
	}
	if n := count("de_mirage"); n != 2 {
		t.Fatalf("de_mirage zones = %d, want 2", n)
	}

	// A re-import with one zone leaves exactly that zone for the map.
	if err := s.ReplaceMapZones("de_mirage", mirage[:1]); err != nil {
		t.Fatal(err)
	}
	if n := count("de_mirage"); n != 1 {
		t.Fatalf("after replace, de_mirage zones = %d, want 1", n)
	}
	if n := count("de_dust2"); n != 1 {
		t.Fatalf("de_dust2 zones changed: %d, want 1", n)
	}

	// An empty list clears the map's zones.
	if err := s.ReplaceMapZones("de_mirage", nil); err != nil {
		t.Fatal(err)
	}
	if n := count("de_mirage"); n != 0 {
		t.Fatalf("after clearing, de_mirage zones = %d, want 0", n)
	}
}

// TestReplaceMapZonePlanes: a zone's hull planes are stored per zone_id, a
// zone that shares a place name with another keeps its own planes, and a
// re-import drops the map's old planes with its zones.
func TestReplaceMapZonePlanes(t *testing.T) {
	s, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })

	box := [][4]float64{{1, 0, 0, 50}, {-1, 0, 0, 50}, {0, 1, 0, 50}, {0, -1, 0, 50}, {0, 0, 1, 50}, {0, 0, -1, 50}}
	zones := []MapZone{
		{Map: "de_mirage", Place: "BombsiteA", Label: "Bombsite A", X: 1, Y: 2, Z: 3, Planes: box},
		{Map: "de_mirage", Place: "BombsiteA", Label: "Bombsite A", X: 500, Y: 0, Z: 0},
	}
	if err := s.ReplaceMapZones("de_mirage", zones); err != nil {
		t.Fatal(err)
	}
	planeCount := func(zoneID int) int {
		var n int
		if err := s.db.QueryRow(`SELECT COUNT(*) FROM map_zone_planes WHERE map = ? AND zone_id = ?`, "de_mirage", zoneID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := planeCount(0); n != 6 {
		t.Fatalf("zone 0 planes = %d, want 6", n)
	}
	if n := planeCount(1); n != 0 {
		t.Fatalf("zone 1 (no hull) planes = %d, want 0", n)
	}
	if err := s.ReplaceMapZones("de_mirage", nil); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM map_zone_planes WHERE map = 'de_mirage'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("after clearing, planes = %d, want 0", n)
	}
}
