package store

import (
	"database/sql"
	"fmt"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// setConfigT saves the rules the way the analytics service does, with the
// live fingerprints the rules imply. The store tests cannot import analytics
// (a cycle), so testFingerprints mirrors the registry's inputs: a fingerprint
// moves exactly when a derivation's declared inputs move.
func (s *Store) setConfigT(c models.AnalysisConfig, l models.BuyLoadouts) (models.AnalysisConfig, models.BuyLoadouts, error) {
	return s.SetConfig(c, l, testFingerprints(c, l))
}

func testFingerprints(c models.AnalysisConfig, l models.BuyLoadouts) map[string]string {
	window := fmt.Sprintf("%g", c.TradeWindowS)
	distance := fmt.Sprint(c.TradeOppDistance)
	buy := fmt.Sprint(l)
	return map[string]string{
		"KillCredit":   "kc-v1",
		"Clutches":     "cl-v1",
		"PlayerRounds": "pr|" + window,
		"KillTags":     "kt|" + window,
		"TradeOpps":    "to|" + window + "|" + distance,
		"Classify":     "cf|" + buy,
		"FlashPairs":   "fp-v1",
		"Utility":      "ut-v1",
		"FlashBlinds":  "fb-v1",
		"GrenadeLinks": "gl-v1",
		"ZoneLinks":    "zl-v1",
	}
}

// stampMatchAt stamps every stamped derivation of one match with the given
// fingerprints, the way Compute writes them (WriteDerivation, no rows needed
// for the freshness check: the stamp alone is what the predicates read).
func stampMatchAt(t *testing.T, s *Store, matchID int64, fps map[string]string) {
	t.Helper()
	for _, d := range stampedDerivations {
		if err := s.WriteDerivation(matchID, d, fps[d], func(*sql.Tx) error { return nil }); err != nil {
			t.Fatalf("WriteDerivation(%s): %v", d, err)
		}
	}
}
