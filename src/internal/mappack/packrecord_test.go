package mappack

import (
	"testing"

	"github.com/ChristianWSmith/spectra/internal/data"
)

// captureWeaponStats registers a weapon stats sink for the test and returns its deliveries, in order.
func captureWeaponStats(t *testing.T) *[]map[string]data.WeaponStats {
	t.Helper()
	var got []map[string]data.WeaponStats
	prev := SetWeaponStatsSink(func(s map[string]data.WeaponStats) error {
		got = append(got, s)
		return nil
	})
	t.Cleanup(func() { SetWeaponStatsSink(prev) })
	return &got
}

// capturePackRecords registers a map pack sink for the test and returns the records it received.
func capturePackRecords(t *testing.T) *[]PackRecord {
	t.Helper()
	var got []PackRecord
	prev := SetMapPackSink(func(rec PackRecord) error {
		got = append(got, rec)
		return nil
	})
	t.Cleanup(func() { SetMapPackSink(prev) })
	return &got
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
