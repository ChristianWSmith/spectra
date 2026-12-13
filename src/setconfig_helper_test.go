package main

import (
	"database/sql"

	"github.com/ChristianWSmith/spectra/internal/analytics"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// setConfigFP saves the rules with the live fingerprints they imply, one
// map per tick rate the library needs.
func setConfigFP(st *store.Store, c models.AnalysisConfig, l models.BuyLoadouts) (models.AnalysisConfig, models.BuyLoadouts, error) {
	fps, err := analytics.LiveFingerprintsByRate(st, store.AnalysisInput{Config: c, Loadouts: l, Buy: models.DeriveBuyThresholds(l, nil)})
	if err != nil {
		return models.AnalysisConfig{}, models.BuyLoadouts{}, err
	}
	return st.SetConfig(c, l, fps)
}

// stampMatchLive stamps every derivation of one match under the live
// fingerprints (what analytics.Compute leaves after analyzing it under the
// stored rules). The fingerprints are published first, as the service does.
func stampMatchLive(st *store.Store, matchID int64) error {
	in, err := st.GetAnalysisInput()
	if err != nil {
		return err
	}
	fps, err := analytics.LiveFingerprints(in)
	if err != nil {
		return err
	}
	if err := st.PublishFingerprints(fps); err != nil {
		return err
	}
	for d, fp := range fps {
		if err := st.WriteDerivation(matchID, d, fp, func(*sql.Tx) error { return nil }); err != nil {
			return err
		}
	}
	// The analyze stage also writes the rule version it analyzed under (the
	// provenance column; no freshness reads it).
	cfg, err := st.GetConfig()
	if err != nil {
		return err
	}
	return st.SetMatchRuleVersion(matchID, cfg.RuleVersion)
}

// stampMatchStale stamps every derivation of one match with a fingerprint no
// live map carries: the match is behind, as an analysis under older rules is.
func stampMatchStale(st *store.Store, matchID int64) error {
	in, err := st.GetAnalysisInput()
	if err != nil {
		return err
	}
	fps, err := analytics.LiveFingerprints(in)
	if err != nil {
		return err
	}
	for d := range fps {
		if err := st.WriteDerivation(matchID, d, "stale-"+d, func(*sql.Tx) error { return nil }); err != nil {
			return err
		}
	}
	return nil
}
