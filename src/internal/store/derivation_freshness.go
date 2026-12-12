package store

import (
	"database/sql"
	"fmt"
	"slices"
)

// The published live fingerprints: one row per derivation, the fingerprint
// analytics.Fingerprints gives it under the current rules (the store cannot
// import analytics, so the analytics service computes the map and hands it
// in). A publish is the ONLY writer of this table, and it runs in the same
// transaction as the rule save or price write that moved the fingerprint.
//
// A derivation whose published fingerprint CHANGES bumps every metric whose
// touched set holds a table that derivation produces (tablesProducedBy). That
// is the invariant freshness rests on: every derivation change bumps every
// metric touching one of its tables.
//
// ZoneLinks is deliberately NOT published into the freshness path: zone
// freshness keeps its own mechanism (zone_scans, zoneSetChanged,
// EnsureZoneLinks) and is not a stamp check. Its fingerprint is dropped here.
var stampExcludedDerivations = []string{
	"ZoneLinks",
	// Rollups have no per-match stamp (analytics.Derivation.Rollup).
	"CareerRebuild",
	"RuleStamp",
}

// stampFreshnessDerivation reports whether a derivation takes part in the
// stamp freshness check (a per-match derivation other than ZoneLinks).
func stampFreshnessDerivation(name string) bool {
	return name != "" && !slices.Contains(stampExcludedDerivations, name)
}

// tablesProducedBy are the tables whose producers name the derivation, sorted.
func tablesProducedBy(derivation string) []string {
	var out []string
	for table, producers := range AnalysisProducers() {
		if slices.Contains(producers, derivation) {
			out = append(out, table)
		}
	}
	slices.Sort(out)
	return out
}

// PublishFingerprints stores the live fingerprints (derivation → fingerprint)
// and bumps the metrics a changed derivation reaches. Use it where no rule
// row is written in the same transaction (a price write, startup).
func (s *Store) PublishFingerprints(fps map[string]string) error {
	return s.inTx("couldn't publish the analysis fingerprints", func(tx *sql.Tx) error {
		return publishFingerprintsTx(tx, fps)
	})
}

// publishFingerprintsTx is the one publisher, in the caller's transaction.
// Derivations outside the stamp check are ignored (see stampExcludedDerivations).
func publishFingerprintsTx(tx *sql.Tx, fps map[string]string) error {
	names := make([]string, 0, len(fps))
	for name := range fps {
		if stampFreshnessDerivation(name) {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	old := map[string]string{}
	rows, err := tx.Query(`SELECT derivation, fingerprint FROM analysis_fingerprints`)
	if err != nil {
		return fmt.Errorf("couldn't read the analysis fingerprints: %w", err)
	}
	for rows.Next() {
		var name, fp string
		if err := rows.Scan(&name, &fp); err != nil {
			_ = rows.Close()
			return fmt.Errorf("couldn't read the analysis fingerprints: %w", err)
		}
		old[name] = fp
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("couldn't read the analysis fingerprints: %w", err)
	}
	_ = rows.Close()
	var changedTables []string
	for _, name := range names {
		if prev, ok := old[name]; !ok || prev != fps[name] {
			changedTables = append(changedTables, tablesProducedBy(name)...)
		}
	}
	if len(changedTables) > 0 {
		slices.Sort(changedTables)
		changedTables = slices.Compact(changedTables)
		if err := bumpRuleAffectedMetrics(tx, changedTables); err != nil {
			return err
		}
	}
	for _, name := range names {
		if _, err := tx.Exec(`INSERT INTO analysis_fingerprints (derivation, fingerprint) VALUES (?, ?)
			ON CONFLICT(derivation) DO UPDATE SET fingerprint = excluded.fingerprint`,
			name, fps[name]); err != nil {
			return fmt.Errorf("couldn't publish the analysis fingerprints: %w", err)
		}
	}
	return nil
}
