package store

import (
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// Every stamp-checked derivation has a published fingerprint after the
// fixture publish: a derivation with no row fails closed, so every match
// stamped for it reads behind.
func TestFixturePublishCoversEveryStampedDerivation(t *testing.T) {
	s := mustOpenMemory(t)
	if err := s.PublishFingerprints(testFingerprints(models.AnalysisConfig{}, models.BuyLoadouts{})); err != nil {
		t.Fatalf("PublishFingerprints: %v", err)
	}
	pub, err := s.PublishedFingerprints()
	if err != nil {
		t.Fatalf("PublishedFingerprints: %v", err)
	}
	for _, d := range stampedDerivations {
		if pub[defaultTickRate][d] == "" {
			t.Errorf("stamp-checked derivation %s has no published fingerprint at the default rate", d)
		}
	}
}

// A fact table a derivation writes declares the columns it owns, and each
// declared column is a real column of the table: the golden digest covers only
// those, so a missing or misspelled one would silently pin nothing.
func TestProducedFactTablesDeclareOwnedColumns(t *testing.T) {
	s := mustOpenMemory(t)
	for name, c := range tableClasses {
		if len(c.Producers) == 0 || c.Kind != kindFact {
			continue
		}
		if len(c.Owned) == 0 {
			t.Errorf("fact table %s has producers %v but no Owned columns", name, c.Producers)
		}
		cols := map[string]bool{}
		res, err := s.db.Query(`SELECT name FROM pragma_table_info(?)`, name)
		if err != nil {
			t.Fatalf("table_info(%s): %v", name, err)
		}
		for res.Next() {
			var col string
			if err := res.Scan(&col); err != nil {
				t.Fatalf("scan table_info(%s): %v", name, err)
			}
			cols[col] = true
		}
		_ = res.Close()
		for _, col := range c.Owned {
			if !cols[col] {
				t.Errorf("table %s declares owned column %q, which the schema lacks", name, col)
			}
		}
	}
}
