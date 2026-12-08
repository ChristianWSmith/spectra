package main

import (
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/encounter"
)

// fileStamp identifies one geometry artifact's current contents. A CS2
// re-extraction in the same process rewrites the render and door files
// (new mtime, usually a new size), so a cached map whose stamp no longer
// matches is reloaded. A missing file stamps as the zero value.
type fileStamp struct {
	mod  time.Time
	size int64
}

func stampOf(path string) fileStamp {
	fi, err := os.Stat(path)
	if err != nil {
		return fileStamp{}
	}
	return fileStamp{mod: fi.ModTime(), size: fi.Size()}
}

// windowOccluderFor returns the sight-line geometry provider for the parse
// (library.Options.WindowOccluder). It keeps one map's STATIC geometry and
// one map's door geometry in memory — a large map's hierarchy is big, and
// imports are one match at a time. The demo's door timeline differs per
// match, so only the binding of timeline to door geometry is per call
// (DoorGeometry.Occluder), which is cheap. The cache is keyed by the map
// AND the files' stamps, so a re-extraction in this process is picked up
// by the next parse.
func windowOccluderFor() func(mapName string, doors []encounter.DoorTrack) (encounter.Occluder, error) {
	var mu sync.Mutex
	var lastMap string
	var static encounter.Occluder
	var doors *encounter.DoorGeometry
	var staticStamp, doorsStamp fileStamp
	return func(mapName string, tracks []encounter.DoorTrack) (encounter.Occluder, error) {
		mu.Lock()
		defer mu.Unlock()
		dir := data.RenderGeometryDir()
		renderPath := filepath.Join(dir, mapName+".render")
		doorsPath := filepath.Join(dir, mapName+".doors")
		rs, ds := stampOf(renderPath), stampOf(doorsPath)
		if lastMap != mapName || static == nil || rs != staticStamp || ds != doorsStamp {
			s, err := encounter.LoadRenderOccluder(renderPath)
			if err != nil {
				return nil, err
			}
			// A map with no doors writes no artifact: nil, not an error.
			d, err := encounter.LoadDoorGeometry(doorsPath)
			if err != nil {
				return nil, err
			}
			lastMap, static, doors = mapName, s, d
			staticStamp, doorsStamp = rs, ds
		}
		return encounter.WithDoors(static, doors.Occluder(tracks)), nil
	}
}
