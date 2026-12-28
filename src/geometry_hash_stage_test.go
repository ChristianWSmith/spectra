package main

import (
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/encounter"
	"github.com/ChristianWSmith/spectra/internal/mappack"
)

// The staged hash is taken in the map's own job, from the staged files, and is the hash the live files
// will have after the promote: the same value GeometryContentHash gives the staged files.
func TestStagedGeometryHashIsTheMapsOwnJobHash(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "de_a.render"), "render a")
	writeFile(t, filepath.Join(dir, "de_a.doors"), "doors a")
	g := newGeometryHashes()
	events := withGeometryHashes(g, dir, nil)
	events(mappack.MapEvent{Map: "de_a", Kind: mappack.MapEventFinished})
	want, err := encounter.GeometryContentHash(dir, "de_a")
	if err != nil {
		t.Fatal(err)
	}
	got, ok := g.get("de_a")
	if !ok || got != want {
		t.Fatalf("staged hash = %q (ok %v), want %q", got, ok, want)
	}
	// A failed job has no hash taken, and a map with no staged files has none either.
	events(mappack.MapEvent{Map: "de_b", Kind: mappack.MapEventFinished, Err: "pack failed"})
	events(mappack.MapEvent{Map: "de_c", Kind: mappack.MapEventFinished})
	if _, ok := g.get("de_b"); ok {
		t.Error("a failed map got a staged hash")
	}
	if _, ok := g.get("de_c"); ok {
		t.Error("a map with no staged geometry got a staged hash")
	}
}

// The publish uses the staged hash it was given (the file the promote moves live), and hashes the live
// files only for a map it has no staged hash for. A map with neither fails, the others still publish.
func TestPublishUsesStagedHashesAndHashesTheRestLive(t *testing.T) {
	st := openMemStore(t)
	staged := t.TempDir()
	writeFile(t, filepath.Join(staged, "de_a.render"), "render a")
	writeFile(t, filepath.Join(staged, "de_a.doors"), "doors a")
	g := newGeometryHashes()
	withGeometryHashes(g, staged, nil)(mappack.MapEvent{Map: "de_a", Kind: mappack.MapEventFinished})

	live := t.TempDir() // nothing live yet: a staged hash must not need the live files
	if err := publishGeometryHashes(st, live, []string{"de_a"}, g); err != nil {
		t.Fatalf("publish of a staged hash: %v", err)
	}
	if err := publishGeometryHashes(st, live, []string{"de_absent"}, g); err == nil {
		t.Error("a map with no staged and no live files published")
	}
	if got, _ := g.get("de_a"); got == "" {
		t.Error("staged hash lost")
	}
}
