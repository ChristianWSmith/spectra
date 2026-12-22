package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/adrg/xdg"

	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/encounter"
	"github.com/ChristianWSmith/spectra/internal/extract"
	"github.com/ChristianWSmith/spectra/internal/library"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/sidecar"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// goldenDemo is the repo-root golden demo, relative to this package (src/).
const goldenDemo = "../golden/de_cache.dem.zst"

// seedGoldenMap writes one map's extracted data for the import gate: the pack
// row, the radar image and the render geometry, under the current data home.
func seedGoldenMap(t *testing.T, st *store.Store, name string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(data.MapsDir(), name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(data.MapsDir(), name, "radar.png"), []byte("png"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(data.RenderGeometryDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(data.RenderGeometryDir(), name+".render"), []byte("render"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := st.ApplyExtraction(store.ExtractionWrite{Packs: []store.MapPackWrite{{Pack: models.MapPack{
		Map: name, Radar: `{"file":"radar.png","width":2048,"height":2048}`,
		Sites: `{}`, Spawns: `{}`, Source: `{}`, ExtractorVersion: 1,
	}}}}); err != nil {
		t.Fatalf("seed pack %s: %v", name, err)
	}
}

// TestSidecarRouteServesWithEmptyStore imports the golden demo through the
// real importer, then serves every replay sidecar route through handleSidecar
// twice: once with the populated store, once after the store's file is
// replaced by a fresh empty database. The route never reads the store, so both
// passes must return the same status and the same bytes, and the routes the
// golden demo carries must answer 200. Skipped when the golden demo is absent.
func TestSidecarRouteServesWithEmptyStore(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping golden-demo import in -short mode")
	}
	if _, err := os.Stat(goldenDemo); err != nil {
		t.Skipf("golden demo missing (shallow clone or LFS not pulled): %v", err)
	}
	demo, err := filepath.Abs(goldenDemo)
	if err != nil {
		t.Fatalf("abs golden demo: %v", err)
	}

	// The sidecar directory is data.MatchesDir(), which reads XDG_DATA_HOME
	// once at process start: point it at a temp dir for this test only.
	// Cleanups run LIFO, so the env is restored before xdg re-reads it.
	t.Cleanup(xdg.Reload)
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	xdg.Reload()

	dbPath := filepath.Join(t.TempDir(), "populated.db")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	// The import gate refuses a map whose CS2 data is not extracted: seed the
	// golden demo's map (de_cache) as extracted in this test's data home.
	seedGoldenMap(t, st, "de_cache")

	im := library.New(library.Options{
		Store:         st,
		Parse:         extract.Parse,
		ParserVersion: "test",
		CopyDir:       t.TempDir(),
		EncounterGeometry: func(string, []encounter.DoorTrack) (encounter.Occluder, func(), error) {
			return func(int, [3]float64, [3]float64) bool { return false }, func() {}, nil
		},
		EncounterMapHash: func(string) (string, error) { return "no-walls", nil },
	})
	t.Cleanup(im.Shutdown)

	ids := im.Enqueue([]string{demo})
	job := waitGoldenImport(t, st, ids[0])
	if job.MatchID == 0 {
		t.Fatalf("import job %d linked no match", ids[0])
	}
	matchID := strconv.FormatInt(job.MatchID, 10)
	t.Cleanup(func() { _ = os.RemoveAll(filepath.Join(data.MatchesDir(), matchID)) })

	meta, err := sidecar.ReadMeta(filepath.Join(data.MatchesDir(), matchID))
	if err != nil {
		t.Fatalf("read imported meta: %v", err)
	}
	if len(meta.Players) == 0 {
		t.Fatal("imported sidecar carries no players: the voice routes have no steamId to ask for")
	}
	steam := strconv.FormatUint(meta.Players[0], 10)
	routes := []string{
		matchID + "/meta",
		matchID + "/positions?from=0&to=0",
		matchID + "/state?from=0&to=0",
		matchID + "/tracks",
		matchID + "/fires",
		matchID + "/doors",
		matchID + "/events",
		matchID + "/sounds",
		matchID + "/generic",
		matchID + "/rows",
		matchID + "/analysis",
		matchID + "/details",
		matchID + "/voice/pcm?steamId=" + steam + "&fromTick=0&toTick=640",
		matchID + "/voice/wav?steamId=" + steam,
	}

	populated := serveRoutes(t, routes)

	// Replace the populated database with a fresh empty one: no rows, no
	// history. The sidecar route must answer exactly as before.
	if err := st.Close(); err != nil {
		t.Fatalf("close populated store: %v", err)
	}
	for _, p := range []string{dbPath, dbPath + "-wal", dbPath + "-shm"} {
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			t.Fatalf("remove populated store file: %v", err)
		}
	}
	// The journal beside the library (and its spill directory) belongs to the
	// populated library too: the seeded pack wrote through it, and a fresh
	// library with journal records but no marker is refused as unrecoverable.
	journal := filepath.Join(filepath.Dir(dbPath), "spectra.wbj")
	if err := os.Remove(journal); err != nil && !os.IsNotExist(err) {
		t.Fatalf("remove populated journal: %v", err)
	}
	if err := os.RemoveAll(filepath.Join(filepath.Dir(dbPath), "wbj")); err != nil {
		t.Fatalf("remove populated journal spill: %v", err)
	}
	empty, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("open empty store: %v", err)
	}
	t.Cleanup(func() { _ = empty.Close() })
	if jobs, err := empty.ListJobs(); err != nil || len(jobs) != 0 {
		t.Fatalf("empty store is not empty: %d jobs, err %v", len(jobs), err)
	}

	// A fresh import always writes the replay event documents (events, sounds,
	// generic, rows), and its analysis pass publishes the analysis stream, so the
	// route serves them as 200.
	for _, doc := range []string{"events", "sounds", "generic", "rows", "analysis", "details"} {
		if got := populated[matchID+"/"+doc]; got.code != http.StatusOK {
			t.Errorf("%s: status %d after a fresh import, want 200", doc, got.code)
		}
	}

	emptyRes := serveRoutes(t, routes)
	for _, route := range routes {
		p, e := populated[route], emptyRes[route]
		if p.code != e.code {
			t.Errorf("%s: status %d with the populated store, %d with an empty one", route, p.code, e.code)
		}
		if !bytes.Equal(p.body, e.body) {
			t.Errorf("%s: body differs between the populated and the empty store (%d vs %d bytes)",
				route, len(p.body), len(e.body))
		}
		if p.code != http.StatusOK {
			t.Logf("%s: %d (the golden demo does not carry this stream)", route, p.code)
		}
	}
}

// routeResult is one served sidecar response.
type routeResult struct {
	code int
	body []byte
}

// serveRoutes runs each route through handleSidecar (the path after
// /api/sidecar/) and records the status and body.
func serveRoutes(t *testing.T, routes []string) map[string]routeResult {
	t.Helper()
	out := make(map[string]routeResult, len(routes))
	for _, route := range routes {
		// handleSidecar receives the path without the query; the query rides the request.
		p, _, _ := strings.Cut(route, "?")
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/sidecar/"+route, nil)
		handleSidecar(rec, req, p)
		res := rec.Result()
		body, err := io.ReadAll(res.Body)
		_ = res.Body.Close()
		if err != nil {
			t.Fatalf("read %s body: %v", route, err)
		}
		out[route] = routeResult{code: res.StatusCode, body: body}
	}
	return out
}

// waitGoldenImport polls the job until it is done or failed, and fails the
// test on a failed import.
func waitGoldenImport(t *testing.T, st *store.Store, jobID int64) models.Job {
	t.Helper()
	deadline := time.Now().Add(10 * time.Minute)
	for time.Now().Before(deadline) {
		jobs, err := st.ListJobs()
		if err != nil {
			t.Fatalf("list jobs: %v", err)
		}
		for _, j := range jobs {
			if j.ID != jobID {
				continue
			}
			switch j.Status {
			case models.JobDone:
				return j
			case models.JobFailed:
				t.Fatalf("golden import failed: %s", j.Error)
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("golden import job %d did not finish", jobID)
	return models.Job{}
}
