package integration_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/asidecar"
	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/encbuild"
	"github.com/ChristianWSmith/spectra/internal/encounter"
	"github.com/ChristianWSmith/spectra/internal/extract"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
	"github.com/klauspost/compress/zstd"
)

// goldenEncounterFixture is one golden demo's pinned encounter build: the
// counts and the sha256 of the window rows' JSON. The pins were captured from
// the import-time build (the parse-time windowCollector, removed) before the
// build moved to analysis, so an exact match proves the analysis build is
// identical to it.
type goldenEncounterFixture struct {
	Windows    int    `json:"windows"`
	Encounters int    `json:"encounters"`
	Samples    int    `json:"samples"`
	SHA256     string `json:"sha256"`
}

// encounterBuildFixturePath pins every golden demo's encounter build.
const encounterBuildFixturePath = "testdata/encounter_build_golden.json"

// updateEncounterBuild re-pins the fixture from this build. Run it deliberately
// when the rule changes, and put the measured justification in the commit:
//
//	go test ./internal/integration -run '^TestGoldenEncounterBuildMatchesImportBuild$' -update-encounter-build
var updateEncounterBuild = flag.Bool("update-encounter-build", false, "regenerate testdata/encounter_build_golden.json")

// TestGoldenEncounterBuildMatchesImportBuild parses every golden demo into an
// analysis sidecar, stores the match, and runs the EncounterBuild derivation
// over the stored facts. The windows must equal the pinned import-time build
// exactly, and the de_cache build must equal the one with the geometry loaded
// directly (no shared cache).
func TestGoldenEncounterBuildMatchesImportBuild(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping golden-demo parses in -short mode")
	}
	raw, err := os.ReadFile(encounterBuildFixturePath)
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	var want map[string]goldenEncounterFixture
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatalf("parse fixture: %v", err)
	}
	dir := data.RenderGeometryDir()
	if _, err := os.Stat(filepath.Join(dir, "de_cache.render")); err != nil {
		t.Skipf("render cache absent (%v): extract the CS2 assets to run this", err)
	}
	cache := encounter.NewGeometryCache(func() string { return dir })
	repin := map[string]goldenEncounterFixture{}
	for name, fx := range want {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join("..", "..", "..", "golden", name+".dem.zst")
			if skip, reason := shouldSkip(path); skip {
				t.Skip(reason)
			}
			got := buildGoldenEncounters(t, path, cache.WindowOccluder)
			if *updateEncounterBuild {
				repin[name] = goldenEncounterFixture(got)
				return
			}
			if got.Windows != fx.Windows || got.Encounters != fx.Encounters || got.Samples != fx.Samples {
				t.Fatalf("counts = windows %d encounters %d samples %d, want %d %d %d",
					got.Windows, got.Encounters, got.Samples, fx.Windows, fx.Encounters, fx.Samples)
			}
			if got.SHA256 != fx.SHA256 {
				t.Fatalf("window rows differ from the import-time build: sha256 %s, want %s", got.SHA256, fx.SHA256)
			}
			if name == "de_cache" {
				direct := buildGoldenEncounters(t, path, directGeometry(dir))
				if direct.SHA256 != got.SHA256 {
					t.Fatalf("cache-backed build differs from the direct-load build: %s vs %s", got.SHA256, direct.SHA256)
				}
			}
		})
	}
	if *updateEncounterBuild && len(repin) == len(want) {
		raw, err := json.MarshalIndent(repin, "", "  ")
		if err != nil {
			t.Fatalf("encode the fixture: %v", err)
		}
		if err := os.WriteFile(encounterBuildFixturePath, append(raw, '\n'), 0o644); err != nil { //nolint:gosec // fixed testdata path
			t.Fatalf("write %s: %v", encounterBuildFixturePath, err)
		}
		t.Logf("re-pinned %d golden demos in %s", len(repin), encounterBuildFixturePath)
	}
}

// goldenEncounterResult summarises one build's window rows.
type goldenEncounterResult struct {
	Windows, Encounters, Samples int
	SHA256                       string
}

// buildGoldenEncounters parses the demo into an analysis sidecar, stores the
// match, and runs the EncounterBuild rule over the stored facts.
func buildGoldenEncounters(t *testing.T, path string, geo encbuild.EncounterGeometry) goldenEncounterResult {
	t.Helper()
	root := t.TempDir()
	st, err := store.Open(filepath.Join(t.TempDir(), "encounters.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer func() { _ = st.Close() }()
	id, err := st.CreateMatchRow(filepath.Base(path), "sha-"+filepath.Base(path), 0)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	matchDir := filepath.Join(root, strconv.FormatInt(id, 10))
	aw := asidecar.NewWriter(matchDir)
	m := parseGoldenFile(t, path, aw)
	if _, err := aw.Close(); err != nil {
		t.Fatalf("analysis sidecar close: %v", err)
	}
	if err := st.SaveExtracted(id, m); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	res, err := encbuild.BuildEncounters(st, id, encbuild.EncounterSource{MatchesDir: root, Geometry: geo})
	if err != nil {
		t.Fatalf("BuildEncounters: %v", err)
	}
	b, err := json.Marshal(res.Windows)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(b)
	out := goldenEncounterResult{Windows: len(res.Windows), SHA256: hex.EncodeToString(sum[:])}
	for _, w := range res.Windows {
		out.Encounters += len(w.Encounters)
		out.Samples += len(w.Samples)
	}
	return out
}

// parseGoldenFile parses one golden demo with the analysis sink attached.
func parseGoldenFile(t *testing.T, path string, analysis extract.AnalysisSink) *models.ExtractedMatch {
	t.Helper()
	f, err := os.Open(path) //nolint:gosec // fixed repo-root golden demo
	if err != nil {
		t.Fatalf("open golden demo: %v", err)
	}
	defer func() { _ = f.Close() }()
	zr, err := zstd.NewReader(f)
	if err != nil {
		t.Fatalf("zstd.NewReader: %v", err)
	}
	defer zr.Close()
	m, err := extract.Parse(context.Background(), zr, extract.ParseOptions{
		UtilityPrices: models.UtilityPrices(seededPrices),
		Analysis:      analysis,
	})
	if err != nil {
		t.Fatalf("extract.Parse: %v", err)
	}
	return m
}

// directGeometry loads the render geometry and doors straight from the cache
// directory, bypassing the shared GeometryCache.
func directGeometry(dir string) encbuild.EncounterGeometry {
	return func(mapName string, tracks []encounter.DoorTrack) (encounter.Occluder, func(), error) {
		s, err := encounter.LoadRenderOccluder(filepath.Join(dir, mapName+".render"))
		if err != nil {
			return nil, nil, err
		}
		d, err := encounter.LoadDoorGeometry(filepath.Join(dir, mapName+".doors"))
		if err != nil {
			return nil, nil, err
		}
		return encounter.WithDoors(s, d.Occluder(tracks)), func() {}, nil
	}
}
