package main

import (
	"database/sql"
	"fmt"
	"strings"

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
// fingerprints (what analytics.ComputeContextProgress leaves after analyzing it under the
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
	m, err := st.GetMatch(matchID)
	if err != nil {
		return err
	}
	// EncounterBuild's stamp folds in the map's geometry hash, as the build
	// writes it (encbuild.EncounterBuildRun), so publish it first.
	if err := st.PublishMapGeometryHash(m.Map, testMapGeometryHash); err != nil {
		return err
	}
	for d, fp := range fps {
		stamp := fp
		if d == store.EncounterBuildDerivation {
			stamp += ":" + testMapGeometryHash
		}
		if err := st.WriteDerivation(matchID, d, stamp, func(*sql.Tx) error { return nil }); err != nil {
			return err
		}
	}
	return nil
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

// fingerprintRows reads the published analysis fingerprints back as one
// ordered "derivation=fingerprint;" string — the cheap observable of "did
// this write move what the freshness predicates compare against".
func fingerprintRows(st *store.Store) (string, error) {
	res, err := st.RunReadOnly(
		`SELECT derivation || '=' || fingerprint || ';' FROM analysis_fingerprints
		 ORDER BY derivation, tick_rate`, nil, -1, 0)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for _, row := range res.Rows {
		fmt.Fprint(&b, row[0])
	}
	return b.String(), nil
}
