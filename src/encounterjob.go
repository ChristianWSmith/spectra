package main

import (
	"path/filepath"
	"sync"

	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/encounter"
)

// windowOccluderFor returns the sight-line geometry provider for the parse
// (library.Options.WindowOccluder). It keeps one map's STATIC geometry and
// one map's door geometry in memory — a large map's hierarchy is big, and
// imports are one match at a time. The demo's door timeline differs per
// match, so only the binding of timeline to door geometry is per call
// (DoorGeometry.Occluder), which is cheap.
func windowOccluderFor() func(mapName string, doors []encounter.DoorTrack) (encounter.Occluder, error) {
	var mu sync.Mutex
	var lastMap string
	var static encounter.Occluder
	var doors *encounter.DoorGeometry
	return func(mapName string, tracks []encounter.DoorTrack) (encounter.Occluder, error) {
		mu.Lock()
		defer mu.Unlock()
		dir := data.RenderGeometryDir()
		if lastMap != mapName || static == nil {
			s, err := encounter.LoadRenderOccluder(filepath.Join(dir, mapName+".render"))
			if err != nil {
				return nil, err
			}
			// A map with no doors writes no artifact: nil, not an error.
			d, err := encounter.LoadDoorGeometry(filepath.Join(dir, mapName+".doors"))
			if err != nil {
				return nil, err
			}
			lastMap, static, doors = mapName, s, d
		}
		return encounter.WithDoors(static, doors.Occluder(tracks)), nil
	}
}
