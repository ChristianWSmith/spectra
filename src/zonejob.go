package main

import (
	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/mappack"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// mapZonesFor returns the library's MapZones option: the named zones of a
// map, read from its extracted map pack (data.MapsDir). A map with no pack
// yields an error, which the import treats as "keep existing zone rows".
func mapZonesFor() func(mapName string) ([]store.MapZone, error) {
	return func(mapName string) ([]store.MapZone, error) {
		places, err := mappack.ReadPackPlaces(data.MapsDir(), mapName)
		if err != nil {
			return nil, err
		}
		out := make([]store.MapZone, 0, len(places))
		for _, p := range places {
			out = append(out, store.MapZone{
				Map:    mapName,
				Place:  p.Name,
				Label:  p.Label,
				X:      p.Origin[0],
				Y:      p.Origin[1],
				Z:      p.Origin[2],
				CX:     p.Centroid[0],
				CY:     p.Centroid[1],
				CZ:     p.Centroid[2],
				Planes: p.Planes,
			})
		}
		return out, nil
	}
}
