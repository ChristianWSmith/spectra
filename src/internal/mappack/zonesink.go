package mappack

import (
	"math"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// PackPlace is one zone as a map pack's manifest records it (packPlace, exported for the tests).
type PackPlace = packPlace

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
		label := placeLabel(p)
		poly := zoneOutline(p)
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

// placeLabel is the label a place's zone takes: the display label, the raw
// name when there is none. THE spelling of that default (ZonesFromPlaces and
// the duplicate-name rule both read it).
func placeLabel(p packPlace) string {
	if p.Label != "" {
		return p.Label
	}
	return p.Name
}

// zoneOutline is the outline ZonesFromPlaces keeps: the place's footprint
// points whose two coordinates are finite. A zone needs at least three of
// them (THE skip predicate, shared with the duplicate-name rule).
func zoneOutline(p packPlace) [][2]float64 {
	poly := make([][2]float64, 0, len(p.Footprint))
	for _, pt := range p.Footprint {
		if finiteFloat(pt[0]) && finiteFloat(pt[1]) {
			poly = append(poly, pt)
		}
	}
	return poly
}
