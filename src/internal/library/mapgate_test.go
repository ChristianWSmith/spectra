package library

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/adrg/xdg"

	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/extract"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// testMap is the official map the fake parsers report. It is seeded as
// extracted by every importer the tests build (newTestImporterWith), since a
// pack can only exist for an official map name.
const testMap = "de_dust2"

// writeTileIndex writes the tile index of each section of a map's pack (the
// file mappack.TilesComplete checks, written last by the tile pass).
func writeTileIndex(t *testing.T, name string, sections ...string) {
	t.Helper()
	for _, sec := range sections {
		dir := filepath.Join(data.MapsDir(), name, "tiles", sec)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "index.json"), []byte("{}"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// seedExtractedMap makes one map's CS2 data extracted for the import gate: its
// pack row, its tile index and its render geometry, written into a temp data
// home (xdg.DataHome is restored when the test ends).
func seedExtractedMap(t *testing.T, st *store.Store, name string) {
	t.Helper()
	prev := xdg.DataHome
	xdg.DataHome = t.TempDir()
	t.Cleanup(func() { xdg.DataHome = prev })
	writeExtractedMap(t, st, name)
}

// writeExtractedMap writes one map's extracted data into the CURRENT
// xdg.DataHome (set by an earlier seedExtractedMap, or by the importer
// helper) without changing it, so several maps can share one data home.
func writeExtractedMap(t *testing.T, st *store.Store, name string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(data.MapsDir(), name), 0o755); err != nil {
		t.Fatal(err)
	}
	writeTileIndex(t, name, "default")
	if err := os.MkdirAll(data.RenderGeometryDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(data.RenderGeometryDir(), name+".render"), []byte("render"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := st.ApplyExtraction(store.ExtractionWrite{Packs: []store.MapPackWrite{{Pack: models.MapPack{
		Map:              name,
		Radar:            `{"width":1024,"height":1024}`,
		Sites:            `{}`,
		Spawns:           `{}`,
		Source:           `{}`,
		ExtractorVersion: 1,
	}}}}); err != nil {
		t.Fatalf("seed pack %s: %v", name, err)
	}
}

// mapParse returns a parser whose demo is on the named map.
func mapParse(name string) func(ctx context.Context, r io.Reader, opts extract.ParseOptions) (*models.ExtractedMatch, error) {
	return func(ctx context.Context, r io.Reader, opts extract.ParseOptions) (*models.ExtractedMatch, error) {
		em, err := fakeParse(ctx, r, opts)
		if err != nil {
			return nil, err
		}
		em.Match.Map = name
		return em, nil
	}
}

// TestImportRefusesUnextractedMap: a demo on a map with no pack row is not
// stored as ready; the job fails with the message naming the map.
func TestImportRefusesUnextractedMap(t *testing.T) {
	im, st := newTestImporterWith(t, Options{Parse: mapParse("de_mirage")})
	ids := im.Enqueue([]string{writeDemo(t, "mirage.dem", "not-really-a-demo")})
	job := waitStatus(t, st, ids[0], models.JobFailed)
	want := "de_mirage: its CS2 data hasn't been extracted. Read the CS2 data under Maps (Settings > Maps), then import again."
	if job.Error != want {
		t.Fatalf("job error = %q, want %q", job.Error, want)
	}
	if job.MatchID == 0 {
		t.Fatal("refused job has no match row to carry the failure")
	}
	m, err := st.GetMatch(job.MatchID)
	if err != nil {
		t.Fatalf("get match: %v", err)
	}
	if m.Status != models.StatusFailed {
		t.Fatalf("match status = %q, want failed (never ready)", m.Status)
	}
	if !strings.Contains(m.Error, "de_mirage") {
		t.Fatalf("match error = %q, want it to name the map", m.Error)
	}
}

// TestImportRefusesMapWithoutTiles: a pack row alone is not enough; the pack's
// tile index on disk is part of the completeness signal (MapFilesOnDisk).
func TestImportRefusesMapWithoutTiles(t *testing.T) {
	im, st := newTestImporterWith(t, Options{Parse: fakeParse})
	if err := os.RemoveAll(filepath.Join(data.MapsDir(), testMap, "tiles")); err != nil {
		t.Fatal(err)
	}
	job := waitStatus(t, st, im.Enqueue([]string{writeDemo(t, "notiles.dem", "x")})[0], models.JobFailed)
	if !strings.HasPrefix(job.Error, testMap+": its CS2 data hasn't been extracted") {
		t.Fatalf("job error = %q, want the not-extracted message for %s", job.Error, testMap)
	}
}

// TestImportAcceptsExtractedMap: with the map's pack, tiles and render
// geometry present, the import succeeds and the match is ready.
func TestImportAcceptsExtractedMap(t *testing.T) {
	im, st := newTestImporterWith(t, Options{Parse: fakeParse})
	job := waitStatus(t, st, im.Enqueue([]string{writeDemo(t, "seeded.dem", "x")})[0], models.JobDone)
	m, err := st.GetMatch(job.MatchID)
	if err != nil {
		t.Fatalf("get match: %v", err)
	}
	if m.Status != models.StatusReady {
		t.Fatalf("match status = %q, want ready", m.Status)
	}
}
