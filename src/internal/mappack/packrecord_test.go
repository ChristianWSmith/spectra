package mappack

import (
	"testing"
	"time"
)

// A record the extractor builds carries the current extractor version, so a
// pack it writes reads fresh.
func TestRecordsCarryTheExtractorVersion(t *testing.T) {
	rec, err := recordFromMeta("de_dust2", packMeta{}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if rec.Pack.ExtractorVersion != ExtractorVersion {
		t.Errorf("extracted record version = %d, want %d", rec.Pack.ExtractorVersion, ExtractorVersion)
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
