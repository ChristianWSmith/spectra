package mappack

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sync"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// PackPlace is one zone as a map pack's meta.json records it (packPlace, exported for the
// composition root that turns packs into zone sets).
type PackPlace = packPlace

// ReadPackPlaces returns the zones a pack directory's meta.json records, in lump order. A pack
// without zones returns none; a missing or unreadable meta.json is an error.
func ReadPackPlaces(packDir string) ([]PackPlace, error) {
	raw, err := os.ReadFile(filepath.Join(packDir, packMetaJSON))
	if err != nil {
		return nil, err
	}
	var meta packMeta
	if err := json.Unmarshal(raw, &meta); err != nil {
		return nil, fmt.Errorf("meta.json: %w", err)
	}
	return meta.Places, nil
}

// ZonesFromPlaces converts a pack's zones to zone set zones (the extracted set of models.ZoneSet):
//   - polygon is the footprint (the convex XY outline, counter-clockwise);
//   - planes is the exact hull, and z_min/z_max are the lowest and highest hull vertices
//     (models.HullZRange); a zone with no planes has no height bounds;
//   - the centroid is the hull centre the nearest-centroid fallback measures from;
//   - label is the display label, the raw name when there is none.
//
// A place with no footprint (under three outline points) or no name is skipped; skipped counts them.
func ZonesFromPlaces(places []PackPlace) (zones []models.Zone, skipped int) {
	for _, p := range places {
		label := p.Label
		if label == "" {
			label = p.Name
		}
		poly := make([][2]float64, 0, len(p.Footprint))
		for _, pt := range p.Footprint {
			if finiteFloat(pt[0]) && finiteFloat(pt[1]) {
				poly = append(poly, pt)
			}
		}
		if label == "" || len(poly) < 3 {
			skipped++
			continue
		}
		z := models.Zone{Name: p.Name, Label: label, Polygon: poly}
		if len(p.Planes) > 0 {
			z.Planes = append([][4]float64(nil), p.Planes...)
			if lo, hi, ok := models.HullZRange(z.Planes); ok {
				zmin, zmax := lo, hi
				z.ZMin, z.ZMax = &zmin, &zmax
			}
		}
		if finiteFloat(p.Centroid[0]) && finiteFloat(p.Centroid[1]) && finiteFloat(p.Centroid[2]) {
			c := p.Centroid
			z.Centroid = &c
		}
		zones = append(zones, z)
	}
	return zones, skipped
}

func finiteFloat(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

// zoneSetSinkMu and zoneSetSink hold the registered zone set sink (the store writer). The
// composition root registers it (zoneSetSink in the main package, like the equipment price
// sink); extraction hands each map's zones to it through DeliverZoneSet.
var (
	zoneSetSinkMu sync.Mutex
	zoneSetSink   func(mapName string, zones []models.Zone) error
)

// SetZoneSetSink registers the zone set sink and returns the previous one (nil when none).
func SetZoneSetSink(fn func(mapName string, zones []models.Zone) error) func(mapName string, zones []models.Zone) error {
	zoneSetSinkMu.Lock()
	defer zoneSetSinkMu.Unlock()
	prev := zoneSetSink
	zoneSetSink = fn
	return prev
}

// DeliverZoneSet hands one map's extracted zones to the registered sink. With no sink registered
// nothing is written and no error is returned (zone sets are an optional store: tests and the
// headless tools run without one).
func DeliverZoneSet(mapName string, zones []models.Zone) error {
	zoneSetSinkMu.Lock()
	sink := zoneSetSink
	zoneSetSinkMu.Unlock()
	if sink == nil {
		return nil
	}
	return sink(mapName, zones)
}
