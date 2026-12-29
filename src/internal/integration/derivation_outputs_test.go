package integration_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/klauspost/compress/zstd"

	"github.com/ChristianWSmith/spectra/internal/analytics"
	"github.com/ChristianWSmith/spectra/internal/asidecar"
	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/encbuild"
	"github.com/ChristianWSmith/spectra/internal/encounter"
	"github.com/ChristianWSmith/spectra/internal/extract"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// derivationPinPath is the committed output pin of every per-match derivation
// (D1-B): for each derivation, its manual Version and a digest of the rows it
// wrote for the golden demo. Regenerate deliberately with
//
//	go test ./internal/integration -run TestDerivationOutputsPinned -update
//
// and treat the diff as the review artifact.
const derivationPinPath = "../analytics/testdata/derivation_outputs.json"

// derivationPin is one derivation's pinned version and output digest.
type derivationPin struct {
	Version int    `json:"version"`
	Output  string `json:"output"`
}

// TestDerivationOutputsPinned fails when a derivation's golden output moves
// without its Version changing: the rows are the contract, the Version is the
// manual signal that the contract moved, and the pin holds the two together.
func TestDerivationOutputsPinned(t *testing.T) {
	requireRenderGeometry(t)
	if testing.Short() {
		t.Skip("skipping golden-demo derivation pin in -short mode")
	}
	if skip, reason := shouldSkip(demoPath); skip {
		t.Skip(reason)
	}
	outputs := goldenDerivationOutputs(t)
	if *update {
		pins := make(map[string]derivationPin, len(outputs))
		for _, d := range analytics.Derivations {
			if out, ok := outputs[d.Name]; ok {
				pins[d.Name] = derivationPin{Version: d.Version, Output: out}
			}
		}
		raw, err := json.MarshalIndent(pins, "", "  ")
		if err != nil {
			t.Fatalf("encode the derivation pins: %v", err)
		}
		if err := os.MkdirAll(filepath.Dir(derivationPinPath), 0o755); err != nil {
			t.Fatalf("create the pin directory: %v", err)
		}
		if err := os.WriteFile(derivationPinPath, append(raw, '\n'), 0o644); err != nil {
			t.Fatalf("write %s: %v", derivationPinPath, err)
		}
		t.Logf("re-pinned %d derivations in %s", len(pins), derivationPinPath)
		return
	}
	raw, err := os.ReadFile(derivationPinPath) //nolint:gosec // fixed testdata path
	if err != nil {
		t.Fatalf("read the derivation pins (run with -update to create them): %v", err)
	}
	var pins map[string]derivationPin
	if err := json.Unmarshal(raw, &pins); err != nil {
		t.Fatalf("parse %s: %v", derivationPinPath, err)
	}
	for _, d := range analytics.Derivations {
		got, ok := outputs[d.Name]
		if !ok {
			continue // rollups and in-memory derivations: pinned through their consumers
		}
		pin, ok := pins[d.Name]
		switch {
		case !ok:
			t.Errorf("derivation %s has no pinned output: re-pin with -update", d.Name)
		case pin.Output != got && pin.Version == d.Version:
			t.Errorf("derivation %s output changed: bump its Version and re-pin", d.Name)
		case pin.Output != got:
			t.Errorf("derivation %s output changed under Version %d (now %d): re-pin with -update", d.Name, pin.Version, d.Version)
		case pin.Version != d.Version:
			t.Errorf("derivation %s version is %d but pinned at %d: re-pin with -update", d.Name, d.Version, pin.Version)
		}
	}
}

// loadGoldenStore stores the golden demo through the real pipeline (parse →
// SaveExtracted → encounter windows → analytics.ComputeContextDeferCareer) and returns the store,
// the match id, the parsed extraction and the config ComputeContextDeferCareer ran under.
func loadGoldenStore(t *testing.T) (*store.Store, int64, *models.ExtractedMatch, analytics.Config) {
	t.Helper()
	gst, gid, m, cfg, _ := loadDemoStore(t, demoPath, filepath.Join(t.TempDir(), "derivations.db"))
	return gst, gid, m, cfg
}

// loadDemoStore is loadGoldenStore for any demo file, stored in the analytics
// database at dbPath; it also returns dbPath so a caller can read the stored rows.
func loadDemoStore(t *testing.T, demo, dbPath string) (*store.Store, int64, *models.ExtractedMatch, analytics.Config, string) {
	t.Helper()
	requireRenderGeometry(t)
	dir := data.RenderGeometryDir()
	f, err := os.Open(demo) //nolint:gosec // path is a fixed repo-root golden demo
	if err != nil {
		t.Fatalf("open golden demo: %v", err)
	}
	defer func() { _ = f.Close() }()
	head := make([]byte, len(zstdMagic))
	if _, err := io.ReadFull(f, head); err != nil {
		t.Fatalf("sniff demo magic: %v", err)
	}
	reader := io.MultiReader(bytes.NewReader(head), f)
	if bytes.Equal(head, zstdMagic[:]) {
		zr, zerr := zstd.NewReader(reader)
		if zerr != nil {
			t.Fatalf("zstd.NewReader: %v", zerr)
		}
		defer zr.Close()
		reader = zr
	}
	gst, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("open analytics store: %v", err)
	}
	t.Cleanup(func() { _ = gst.Close() })
	gid, err := gst.CreateMatchRow("golden-demo", "sha-golden-derivations", 0)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	// The import writes the analysis sidecar; the EncounterBuild step builds
	// the encounter rows from it (the pin covers them too).
	matchesDir := t.TempDir()
	aw := asidecar.NewWriter(filepath.Join(matchesDir, strconv.FormatInt(gid, 10)))
	m, err := extract.Parse(context.Background(), reader, extract.ParseOptions{
		Voice: &countingVoiceSink{}, Analysis: aw,
	})
	if err != nil {
		t.Fatalf("extract.Parse: %v", err)
	}
	if _, err := aw.Close(); err != nil {
		t.Fatalf("analysis sidecar close: %v", err)
	}
	if err := gst.SaveExtracted(gid, m); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	geoCache := encounter.NewGeometryCache(func() string { return dir })
	src := encbuild.EncounterSource{MatchesDir: matchesDir, Geometry: geoCache.WindowOccluder, MapHash: geoCache.ContentHash}
	if err := encbuild.EncounterBuildRun(gst, gid, src); err != nil {
		t.Fatalf("EncounterBuildRun: %v", err)
	}
	// The seeded defaults, every field: a hand-copied list left the aim and
	// blind-floor settings at zero (a zero burst gap makes every shot its own
	// burst, so the pins would hold for the wrong reason).
	cfg := analytics.ConfigFrom(store.DefaultConfig, defaultBuy(), 0)
	if err := analytics.PublishLiveFingerprints(gst); err != nil {
		t.Fatalf("PublishLiveFingerprints: %v", err)
	}
	if err := analytics.ComputeContextDeferCareer(context.Background(), gst, gid, cfg, nil); err != nil {
		t.Fatalf("analytics.ComputeContextDeferCareer: %v", err)
	}
	// The derivation writes are queued (writeback), and the pass returns before
	// the last ones land: read the rows only after every derivation's write has.
	names := make([]string, 0, len(analytics.Derivations))
	for _, d := range analytics.Derivations {
		names = append(names, d.Name)
	}
	if err := gst.FenceDerivations(context.Background(), gid, names...); err != nil {
		t.Fatalf("FenceDerivations: %v", err)
	}
	return gst, gid, m, cfg, dbPath
}

// goldenDerivationOutputs stores the golden demo (loadGoldenStore) and digests, per per-match
// derivation, the rows it wrote: the digest of each of its tables, combined in
// the declared table order.
func goldenDerivationOutputs(t *testing.T) map[string]string {
	t.Helper()
	gst, gid, _, cfg := loadGoldenStore(t)

	// Every per-match derivation stamped the fingerprint ComputeContextDeferCareer computed for
	// it: the stamp is what PR2's freshness will read, so it must match the
	// registry's fingerprint under the same config and zone set.
	mrow, err := gst.GetMatch(gid)
	if err != nil {
		t.Fatalf("GetMatch: %v", err)
	}
	cfg.TickRate = mrow.TickRate
	fps, err := analytics.Fingerprints(cfg)
	if err != nil {
		t.Fatalf("Fingerprints: %v", err)
	}
	out := map[string]string{}
	for _, d := range analytics.Derivations {
		if d.Rollup || len(d.Tables) == 0 {
			continue
		}
		stamp, ok, err := gst.DerivationStamp(gid, d.Name)
		if err != nil {
			t.Fatalf("stamp %s: %v", d.Name, err)
		}
		// EncounterBuild's stamp is "<fingerprint>:<map geometry hash>" (analytics.EncounterBuildStamp);
		// the rule fingerprint is the part this pin compares.
		if fp, _, _ := strings.Cut(stamp, ":"); !ok || fp != fps[d.Name] {
			t.Errorf("derivation %s stamp = %q (written %v), want its fingerprint %q", d.Name, stamp, ok, fps[d.Name])
		}
		h := sha256.New()
		for _, table := range d.Tables {
			digest, n, err := gst.MatchTableDigest(table, gid)
			if err != nil {
				t.Fatalf("digest %s: %v", table, err)
			}
			if _, err := fmt.Fprintf(h, "%s %s %d\n", table, digest, n); err != nil {
				t.Fatalf("hash %s: %v", table, err)
			}
		}
		out[d.Name] = fmt.Sprintf("%x", h.Sum(nil))
	}
	return out
}
