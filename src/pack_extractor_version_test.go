package main

import (
	"testing"
	"time"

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
