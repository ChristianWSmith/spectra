package models

import "testing"

// TestHullZRange: a hull's z range is the min and max over its vertices.
func TestHullZRange(t *testing.T) {
	planes := [][4]float64{{1, 0, 0, 20}, {-1, 0, 0, 0}, {0, 1, 0, 20}, {0, -1, 0, 0}, {0, 0, 1, 30}, {0, 0, -1, -5}}
	lo, hi, ok := HullZRange(planes)
	if !ok || lo != 5 || hi != 30 {
		t.Fatalf("HullZRange = %v, %v, %v; want 5, 30, true", lo, hi, ok)
	}
	if _, _, ok := HullZRange(nil); ok {
		t.Fatalf("no planes: ok = true")
	}
}
