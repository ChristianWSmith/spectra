package mappack

import (
	"testing"
)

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
