package mappack

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A record the extractor builds carries the current extractor version, so a
// pack it writes reads fresh; a legacy meta.json pack carries 0 — older than
// every extractor — so it reads stale and asks for a re-read of the CS2 data.
func TestRecordsCarryTheExtractorVersion(t *testing.T) {
	rec, err := recordFromMeta("de_dust2", packMeta{}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if rec.Pack.ExtractorVersion != ExtractorVersion {
		t.Errorf("extracted record version = %d, want %d", rec.Pack.ExtractorVersion, ExtractorVersion)
	}

	dir := filepath.Join(t.TempDir(), "de_dust2")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, legacyPackFile), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	legacy, err := ReadLegacyPack(dir)
	if err != nil {
		t.Fatal(err)
	}
	if legacy.Pack.ExtractorVersion != 0 {
		t.Errorf("legacy record version = %d, want 0 (older than every extractor)", legacy.Pack.ExtractorVersion)
	}
}

// manifestOf returns the served meta.json of one extracted map (the bytes /api/mappack/<map>/meta.json
// serves for it), built from the record the extraction returned. Fatal when the map has no record.
func manifestOf(t *testing.T, maps []ExtractResult, mapName string) []byte {
	t.Helper()
	for _, m := range maps {
		if m.Map == mapName {
			doc, err := ManifestJSON(m.Record.Pack, m.Record.Zones)
			if err != nil {
				t.Fatalf("%s manifest: %v", mapName, err)
			}
			return doc
		}
	}
	t.Fatalf("%s: no extracted pack record", mapName)
	return nil
}
