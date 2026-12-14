package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/services/kvstore"

	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/mappack"
	"github.com/ChristianWSmith/spectra/internal/models"
)

// A pack row written by an OLDER pack extractor reads stale through
// LibraryService.mapPackState, the current version reads fresh, and a map
// with no row is absent — the three states the map-content notice is raised
// from (the stale one asks for a re-read of the CS2 data).
func TestMapPackStateFollowsTheExtractorVersion(t *testing.T) {
	st := openZoneStore(t)
	ls := &LibraryService{st: st}
	const name = "de_mirage"
	if got := ls.mapPackState(name); got != models.MapAbsent {
		t.Fatalf("no row: state = %q, want absent", got)
	}
	pack := models.MapPack{
		Map:         name,
		Radar:       `{"file":"radar.png","width":1024,"height":1024}`,
		Sites:       "{}",
		Spawns:      "{}",
		Source:      "{}",
		ExtractedAt: time.Now(),
	}
	pack.ExtractorVersion = mappack.ExtractorVersion - 1 // an older extractor
	if err := st.UpsertMapPack(pack); err != nil {
		t.Fatal(err)
	}
	if got := ls.mapPackState(name); got != models.MapStale {
		t.Fatalf("older extractor: state = %q, want stale", got)
	}
	notice := mapNoticeFor(name, func(string) bool { return true }, ls.mapPackState, func(string) bool { return false })
	want := &models.ContentNotice{Kind: models.ContentMap, Name: name, Stale: true}
	if notice == nil || *notice != *want {
		t.Fatalf("stale pack notice = %+v, want %+v", notice, want)
	}

	pack.ExtractorVersion = mappack.ExtractorVersion
	if err := st.UpsertMapPack(pack); err != nil {
		t.Fatal(err)
	}
	if got := ls.mapPackState(name); got != models.MapFresh {
		t.Fatalf("current extractor: state = %q, want fresh", got)
	}
	if notice := mapNoticeFor(name, func(string) bool { return true }, ls.mapPackState, func(string) bool { return false }); notice != nil {
		t.Fatalf("current pack notice = %+v, want none", notice)
	}
}

// A stale pack whose data is on disk and that the next read re-extracts is
// what the required setup screen's staleness gate reports (stalePacks →
// MapPackStatus.StalePacks): it holds the un-dismissable screen open until a
// read stamps the pack with this build's extractor version, and a pack that
// read does NOT refresh — a turned-off map's row, or a row whose data is no
// longer on disk — never holds it open (the screen's own action has to be
// able to satisfy it).
func TestStalePacksGateTheSetupScreen(t *testing.T) {
	useTempXDG(t)
	st := openZoneStore(t)

	writePack := func(name string, version int) {
		t.Helper()
		pack := models.MapPack{
			Map:              name,
			Radar:            `{"file":"radar.png","width":1024,"height":1024}`,
			Sites:            "{}",
			Spawns:           "{}",
			Source:           "{}",
			ExtractedAt:      time.Now(),
			ExtractorVersion: version,
		}
		if err := st.UpsertMapPack(pack); err != nil {
			t.Fatal(err)
		}
	}
	writeRadar := func(name string) {
		t.Helper()
		dir := filepath.Join(data.MapsDir(), name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "radar.png"), []byte("png"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// de_mirage: stale, data on disk, selected — the gate's one entry.
	writePack("de_mirage", mappack.ExtractorVersion-1)
	writeRadar("de_mirage")
	// de_nuke: stale and on disk, but turned off: a read never rewrites its
	// row, so it must not hold the screen open.
	writePack("de_nuke", mappack.ExtractorVersion-1)
	writeRadar("de_nuke")
	// de_dust2: a stale row whose data is gone from disk — nothing on the
	// screen is out of date, and a read refreshes it only if the install
	// offers the map.
	writePack("de_dust2", mappack.ExtractorVersion-1)

	// de_nuke is turned off (the saved off delta the status reads), so the
	// gate lists only the map a read refreshes.
	if got := stalePacks(st, []string{"de_nuke"}); !slices.Equal(got, []string{"de_mirage"}) {
		t.Fatalf("stalePacks = %v, want [de_mirage]", got)
	}
	if got := stalePacks(st, []string{"de_mirage", "de_nuke"}); len(got) != 0 {
		t.Fatalf("a turned-off map's stale pack must not hold the setup screen open: %v", got)
	}

	// The status the launch prompt reads carries the same answer (its own
	// read of the saved off delta is what excludes de_nuke here).
	kvs := kvstore.New()
	if err := kvs.Set(prefsMapsOffKey, []string{"de_nuke"}); err != nil {
		t.Fatal(err)
	}
	svc := &MapPackService{kvs: kvs, st: st}
	status, err := svc.GetMapPackStatus()
	if err != nil {
		t.Fatal(err)
	}
	if !status.StalePacks {
		t.Fatal("MapPackStatus.StalePacks = false with a stale pack on disk")
	}

	// The read clears it: the extractor stamps its own version on every record
	// it writes back (mappack.ExtractorVersion — pinned where the record is
	// built), so re-extracting de_mirage brings the gate to rest while the
	// turned-off stale pack stays ignored.
	writePack("de_mirage", mappack.ExtractorVersion)
	if got := stalePacks(st, []string{"de_nuke"}); len(got) != 0 {
		t.Fatalf("stalePacks after the read = %v, want none", got)
	}
	status, err = svc.GetMapPackStatus()
	if err != nil {
		t.Fatal(err)
	}
	if status.StalePacks {
		t.Fatal("MapPackStatus.StalePacks = true after the read refreshed the pack")
	}
}
