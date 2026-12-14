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
