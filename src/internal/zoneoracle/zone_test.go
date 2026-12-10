package zoneoracle

import (
	"encoding/json"
	"fmt"
	"os"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// zoneVectorsFile is the fixture both this test and the frontend node test read.
type zoneVectorsFile struct {
	Sets []struct {
		Name    string        `json:"name"`
		Shared  bool          `json:"shared"`
		Zones   []models.Zone `json:"zones"`
		Vectors []struct {
			X     float64  `json:"x"`
			Y     float64  `json:"y"`
			Z     *float64 `json:"z"`
			Label *string  `json:"label"`
		} `json:"vectors"`
	} `json:"sets"`
}

// TestZoneAtVectors runs every shared vector: the label the resolver names (null: no zone) must
// match the fixture.
func TestZoneAtVectors(t *testing.T) {
	raw, err := os.ReadFile("../models/testdata/zone_vectors.json")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	var f zoneVectorsFile
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatalf("parse fixture: %v", err)
	}
	for _, set := range f.Sets {
		for _, v := range set.Vectors {
			idx, ok := ZoneAt(set.Zones, v.X, v.Y, v.Z)
			var got *string
			if ok {
				l := set.Zones[idx].Label
				got = &l
			}
			if (got == nil) != (v.Label == nil) || (got != nil && *got != *v.Label) {
				t.Errorf("%s: ZoneAt(%v, %v, %v) = %v, want %v", set.Name, v.X, v.Y, fmtZ(v.Z), fmtLabel(got), fmtLabel(v.Label))
			}
		}
	}
}

// TestZoneAtEmptyAndNonFinite: no zones, or a non-finite x/y, names nothing.
func TestZoneAtEmptyAndNonFinite(t *testing.T) {
	if _, ok := ZoneAt(nil, 1, 1, nil); ok {
		t.Fatalf("no zones: ok = true")
	}
	zones := []models.Zone{{Name: "a", Label: "a", Polygon: [][2]float64{{0, 0}, {1, 0}, {0, 1}}}}
	nan := func() float64 { var z float64; return z / z }()
	if _, ok := ZoneAt(zones, nan, 0.2, nil); ok {
		t.Fatalf("NaN x: ok = true")
	}
}

func fmtZ(z *float64) string {
	if z == nil {
		return "null"
	}
	return fmt.Sprint(*z)
}

func fmtLabel(l *string) string {
	if l == nil {
		return "null"
	}
	return *l
}
