package mappack

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
)

// TestMapEventsQueueThenStepsThenOneFinish runs the map job pool over three
// maps (a fake install whose per-map VPKs are missing, so every geometry job
// fails) and pins the event contract: every map is queued before any work
// starts, each job emits steps and exactly one finished event, and a failed
// job's finished event carries its error.
func TestMapEventsQueueThenStepsThenOneFinish(t *testing.T) {
	install := t.TempDir()
	csgo := filepath.Join(install, "game", "csgo")
	if err := os.MkdirAll(csgo, 0o755); err != nil {
		t.Fatal(err)
	}
	const w, h = 8, 8
	radar := buildVTex(t, w, h, vtexFormatBGRA8888, bgraPix(w, h), true)
	files := map[string][]byte{}
	maps := []string{"de_ancient", "de_anubis", "de_cache"}
	for _, m := range maps {
		files["panorama/images/overheadmaps/"+m+"_radar_psd.vtex_c"] = radar
	}
	buildVPK(t, csgo, files)

	var mu sync.Mutex
	var events []MapEvent
	_, _, _, _ = ExtractMapPacksAndGeometry(install, t.TempDir(), WithMapSet(maps),
		WithMapEvents(func(ev MapEvent) {
			mu.Lock()
			events = append(events, ev)
			mu.Unlock()
		}),
		WithRenderGeometry(t.TempDir()))

	queued := 0
	finished := map[string]int{}
	errs := map[string]string{}
	seenStep := false
	for _, ev := range events {
		switch ev.Kind {
		case MapEventQueued:
			if seenStep {
				t.Fatalf("map %s queued after work started: %+v", ev.Map, events)
			}
			queued++
			if len(ev.Parts) == 0 {
				t.Errorf("map %s queued with no parts", ev.Map)
			}
		case MapEventStep:
			seenStep = true
		case MapEventFinished:
			finished[ev.Map]++
			errs[ev.Map] = ev.Err
		default:
			t.Fatalf("unknown event kind %q", ev.Kind)
		}
	}
	if queued != len(maps) {
		t.Fatalf("queued %d maps, want %d", queued, len(maps))
	}
	for _, m := range maps {
		if finished[m] != 1 {
			t.Errorf("map %s finished %d times, want exactly once", m, finished[m])
		}
		if errs[m] == "" {
			t.Errorf("map %s has no geometry, its job must end with an error", m)
		}
	}
}

// TestMapEventsCarryEachJobsPartsOnce pins that a map's parts are queued
// once, from the job list, and that a geometry-only job lists its geometry
// and floors, not a pack or tiles.
func TestMapEventsCarryEachJobsPartsOnce(t *testing.T) {
	install := t.TempDir()
	csgo := filepath.Join(install, "game", "csgo")
	if err := os.MkdirAll(csgo, 0o755); err != nil {
		t.Fatal(err)
	}
	buildVPK(t, csgo, map[string][]byte{})
	// A map with a per-map VPK but no radar texture is a geometry-only job.
	if err := os.MkdirAll(filepath.Join(csgo, "maps"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(csgo, "maps", "de_nuke.vpk"), []byte{}, 0o644); err != nil {
		t.Fatal(err)
	}
	var got []MapEvent
	// The map's VPK lives in the CS2 folder's maps directory (mapVPKPresent).
	_, _, _, _ = ExtractMapPacksAndGeometry(csgo, t.TempDir(), WithMapSet([]string{"de_nuke"}),
		WithMapEvents(func(ev MapEvent) { got = append(got, ev) }),
		WithRenderGeometry(t.TempDir()))
	if len(got) == 0 || got[0].Kind != MapEventQueued {
		t.Fatalf("first event = %+v, want the queued row", got)
	}
	want := []string{MapPartGeometry, MapPartFloors}
	if len(got[0].Parts) != len(want) || got[0].Parts[0] != want[0] || got[0].Parts[1] != want[1] {
		t.Fatalf("geometry-only job parts = %v, want %v", got[0].Parts, want)
	}
}
