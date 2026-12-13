package integration_test

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/klauspost/compress/zstd"

	"github.com/ChristianWSmith/spectra/internal/extract"
	"github.com/ChristianWSmith/spectra/internal/mappack"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// TestGoldenContentNotices pins the false-positive side of the content check:
// every golden demo, parsed and stored, must evaluate to zero content notices
// given complete CS2 data (every firearm key Spectra knows is present). A notice
// here is a Spectra gap, not a data gap, so it fails the test.
func TestGoldenContentNotices(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping golden-demo parse in -short mode")
	}
	files, err := filepath.Glob("../../../golden/*.dem.zst")
	if err != nil {
		t.Fatalf("glob golden demos: %v", err)
	}
	if len(files) == 0 {
		t.Skip("no golden demos present")
	}
	complete := map[string]bool{}
	for _, key := range models.WeaponDataKeys {
		complete[key] = true
	}
	for _, path := range files {
		if skip, reason := shouldSkip(path); skip {
			t.Logf("%s: %s", filepath.Base(path), reason)
			continue
		}
		m := parseGoldenDemo(t, path)
		st, err := store.Open(filepath.Join(t.TempDir(), "content.db"))
		if err != nil {
			t.Fatalf("open store: %v", err)
		}
		id, err := st.CreateMatchRow(path, "sha-"+filepath.Base(path), 0)
		if err != nil {
			t.Fatalf("CreateMatchRow: %v", err)
		}
		if err := st.SaveExtracted(id, m); err != nil {
			t.Fatalf("SaveExtracted: %v", err)
		}
		facts, err := st.ContentFacts(id)
		if err != nil {
			t.Fatalf("ContentFacts: %v", err)
		}
		notices := models.EvaluateContent(facts,
			func(k string) bool { return complete[k] },
			mappack.IsMapName,                 // a well-formed map name: the install probe is the runtime check
			func(string) bool { return true }) // complete data: every map's pack is read
		t.Logf("%s: map %q, guns %v, grenades %v", filepath.Base(path), facts.Map, facts.Guns, facts.Grenades)
		for _, n := range notices {
			t.Errorf("%s: unexpected content notice %+v", filepath.Base(path), n)
		}
		_ = st.Close()
	}
}

// parseGoldenDemo parses one golden demo (zstd-compressed) through extract.
func parseGoldenDemo(t *testing.T, path string) *models.ExtractedMatch {
	t.Helper()
	f, err := os.Open(path) //nolint:gosec // path is a golden demo under the repo root
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	defer func() { _ = f.Close() }()
	head := make([]byte, len(zstdMagic))
	if _, err := io.ReadFull(f, head); err != nil {
		t.Fatalf("sniff %s: %v", path, err)
	}
	r := io.MultiReader(bytes.NewReader(head), f)
	if bytes.Equal(head, zstdMagic[:]) {
		zr, err := zstd.NewReader(r)
		if err != nil {
			t.Fatalf("zstd.NewReader: %v", err)
		}
		defer zr.Close()
		r = zr
	}
	m, err := extract.Parse(context.Background(), r, extract.ParseOptions{UtilityPrices: models.UtilityPrices(seededPrices)})
	if err != nil {
		t.Fatalf("extract.Parse %s: %v", path, err)
	}
	return m
}
