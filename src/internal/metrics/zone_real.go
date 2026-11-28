package metrics

import (
	"database/sql"
	_ "embed"
	"fmt"
)

// zoneRealSQL is the real-demo zone fixture: the de_mirage golden demo
// (golden/de_mirage.dem.zst) imported as match 5, trimmed to the rows the
// zone checks read (see testdata/zone_real.sql header). It is loaded only by
// TestZoneRealFixtureContainment; LoadSeed and the synthetic seed are unchanged.
//
//go:embed testdata/zone_real.sql
var zoneRealSQL string

// LoadZoneRealFixture executes the real-demo zone fixture into db (one driver
// script run). The store schema must already be applied (store.Open).
func LoadZoneRealFixture(db *sql.DB) error {
	if _, err := db.Exec(zoneRealSQL); err != nil {
		return fmt.Errorf("couldn't load the real-demo zone fixture: %w", err)
	}
	return nil
}
