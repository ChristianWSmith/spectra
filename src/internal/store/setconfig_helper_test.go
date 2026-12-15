package store

import (
	"database/sql"
	"fmt"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// setConfigT saves the rules the way the analytics service does, with the
// live fingerprints the rules imply — one map per tick rate the library
// needs (the store tests cannot import analytics (a cycle), so
// testFingerprints mirrors the registry's inputs: a fingerprint moves
// exactly when a derivation's declared inputs move; it is the same map at
// every rate, which is all the store-side fixtures need).
func (s *Store) setConfigT(c models.AnalysisConfig, l models.BuyLoadouts) (models.AnalysisConfig, models.BuyLoadouts, error) {
	rates, err := s.FingerprintTickRates()
	if err != nil {
		return models.AnalysisConfig{}, models.BuyLoadouts{}, err
	}
	fp := testFingerprints(c, l)
	fps := make(map[float64]map[string]string, len(rates))
	for _, rate := range rates {
		fps[rate] = fp
	}
	return s.SetConfig(c, l, fps)
}

func testFingerprints(c models.AnalysisConfig, l models.BuyLoadouts) map[string]string {
	window := fmt.Sprintf("%g", c.TradeWindowS)
	distance := fmt.Sprint(c.TradeOppDistance)
	buy := fmt.Sprint(l)
	floor := fmt.Sprint(c.BlindFloorMS)
	aim := fmt.Sprint(c.AimEngageWindowMS, c.AimShotConeDeg, c.AimTTKGraceMS, c.BurstGapMS, c.BurstMinShots)
	fps := map[string]string{
		"KillCredit":   "kc-v1",
		"EntryStreaks": "es-v1",
		"TeamSides":    "ts-v1",
		"DamageCredit": "dc-v1",
		"Clutches":     "cl-v1",
		"DeathUtility": "du-v1",
		"DeathDrops":   "dd-v1",
		"LossBonus":    "lb-v1",
		"FreePistols":  "fp2-v1",
		"AliveCounts":  "ac-v1",
		"ThrowFacts":   "tf-v1",
		"PlayerRounds": "pr|" + window,
		"KillTags":     "kt|" + window,
		"TradeOpps":    "to|" + window + "|" + distance,
		"Classify":     "cf|" + buy,
		"FlashPairs":   "fp-v1",
		"Utility":      "ut-v1",
		"FlashBlinds":  "fb-v1|" + floor,
		"AimFacts":     "af-v1",
		"AimRules":     "ar-v1|" + aim,
		"GrenadeLinks": "gl-v1",
		"ZoneLinks":    "zl-v1",
		// The import-written EncounterBuild stamp (the encounter build
		// fingerprint; the store cannot compute it, so tests pin a value).
		EncounterBuildDerivation: testEncounterBuild,
	}
	// Every stamp-checked derivation gets a fingerprint: one the list above
	// names keeps its value, any other (a derivation added to the registry
	// later, such as TeamSides was) gets a fixed one. Without this a stamp
	// for it is published as nothing and every match reads behind.
	for _, d := range stampedDerivations {
		if _, ok := fps[d]; !ok {
			fps[d] = d + "-v1"
		}
	}
	return fps
}

// testEncounterBuild is the EncounterBuild fingerprint fixtures publish and
// stamp under (SaveEncounterWindows' buildHash in tests).
const testEncounterBuild = "eb-v1"

// stampMatchAt stamps every stamped derivation of one match with the given
// fingerprints, the way ComputeContextProgress writes them (WriteDerivation, no rows needed
// for the freshness check: the stamp alone is what the predicates read).
func stampMatchAt(t *testing.T, s *Store, matchID int64, fps map[string]string) {
	t.Helper()
	m, err := s.GetMatch(matchID)
	if err != nil {
		t.Fatalf("GetMatch: %v", err)
	}
	// EncounterBuild's stamp is "<fingerprint>:<map geometry hash>" (the import
	// writes it that way), so publish the map's hash and fold it in, as the
	// EncounterBuild step does.
	if err := s.PublishMapGeometryHash(m.Map, testGeometryHash); err != nil {
		t.Fatalf("PublishMapGeometryHash: %v", err)
	}
	for _, d := range stampedDerivations {
		stamp := fps[d]
		if d == EncounterBuildDerivation {
			stamp += ":" + testGeometryHash
		}
		if err := s.WriteDerivation(matchID, d, stamp, func(*sql.Tx) error { return nil }); err != nil {
			t.Fatalf("WriteDerivation(%s): %v", d, err)
		}
	}
}
