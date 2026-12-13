package integration_test

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/klauspost/compress/zstd"

	"github.com/ChristianWSmith/spectra/internal/asidecar"
	"github.com/ChristianWSmith/spectra/internal/extract"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/sidecar"
)

// parseDemoForAnalysis parses the golden demo into a replay sidecar directory, with
// the analysis sink optionally attached (nil: no analysis capture).
func parseDemoForAnalysis(t *testing.T, replayDir string, analysis extract.AnalysisSink) {
	t.Helper()
	f, err := os.Open(demoPath) //nolint:gosec // fixed repo-root path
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
	w, err := sidecar.NewWriter(replayDir, 64)
	if err != nil {
		t.Fatalf("sidecar writer: %v", err)
	}
	em, err := extract.Parse(t.Context(), reader, extract.ParseOptions{
		UtilityPrices: models.UtilityPrices(seededPrices),
		Positions:     w,
		Analysis:      analysis,
	})
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if _, err := w.Close(em.Match.TickRate); err != nil {
		t.Fatalf("replay sidecar close: %v", err)
	}
}

// TestAnalysisSidecarGolden parses the golden demo twice: once with only the
// replay sidecar, once with the analysis capture attached. It checks that the
// replay sidecar output is byte-identical either way (Replay's files are
// untouched by the analysis capture), and logs the analysis file's size.
// Reading the analysis file back (frames equal to the parser's values) lands
// with its reader in W1b.
func TestAnalysisSidecarGolden(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping golden-demo parse in -short mode")
	}
	if skip, reason := shouldSkip(demoPath); skip {
		t.Skip(reason)
	}

	plain := t.TempDir()
	parseDemoForAnalysis(t, plain, nil)

	withAnalysis := t.TempDir()
	matchDir := t.TempDir()
	aw := asidecar.NewWriter(matchDir)
	parseDemoForAnalysis(t, withAnalysis, aw)
	meta, err := aw.Close()
	if err != nil {
		t.Fatalf("analysis close: %v", err)
	}
	sameReplayFiles(t, plain, withAnalysis)
	if meta.Frames == 0 {
		t.Fatal("analysis capture wrote no frames")
	}
	t.Logf("analysis sidecar: %d frames, %d counted ticks, %d keys, %d bytes (%.2f MB)",
		meta.Frames, meta.Ticks, meta.Keys, meta.Bytes, float64(meta.Bytes)/(1<<20))
}

// sameReplayFiles reports whether the replay sidecar directories hold the same
// files with the same bytes.
func sameReplayFiles(t *testing.T, a, b string) {
	t.Helper()
	names := func(dir string) []string {
		var out []string
		err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if !d.IsDir() {
				rel, _ := filepath.Rel(dir, p)
				out = append(out, rel)
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", dir, err)
		}
		sort.Strings(out)
		return out
	}
	na, nb := names(a), names(b)
	if len(na) != len(nb) {
		t.Fatalf("replay file sets differ: %v vs %v", na, nb)
	}
	for i := range na {
		if na[i] != nb[i] {
			t.Fatalf("replay file sets differ: %v vs %v", na, nb)
		}
		ba, err := os.ReadFile(filepath.Join(a, na[i]))
		if err != nil {
			t.Fatal(err)
		}
		bb, err := os.ReadFile(filepath.Join(b, nb[i]))
		if err != nil {
			t.Fatal(err)
		}
		if filepath.Base(na[i]) == sidecar.MetaName {
			// meta.json stamps the wall-clock createdAt of the writer; that is
			// the only field allowed to differ between two parses.
			ba, bb = withoutCreatedAt(t, ba), withoutCreatedAt(t, bb)
		}
		if !bytes.Equal(ba, bb) {
			t.Fatalf("replay file %s differs with the analysis capture attached", na[i])
		}
	}
}

// withoutCreatedAt re-encodes a replay meta.json with its createdAt removed.
func withoutCreatedAt(t *testing.T, raw []byte) []byte {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("decode replay meta: %v", err)
	}
	delete(m, "createdAt")
	out, err := json.Marshal(m)
	if err != nil {
		t.Fatalf("encode replay meta: %v", err)
	}
	return out
}
