package store

import (
	"database/sql"
	"fmt"
	"slices"
	"strings"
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

// stampTables maps each stamped derivation to the tables it produces.
var stampTables = func() map[string][]string {
	out := map[string][]string{}
	for table, producers := range AnalysisProducers() {
		for _, d := range producers {
			if stampFreshnessDerivation(d) {
				out[d] = append(out[d], table)
			}
		}
	}
	for d := range out {
		slices.Sort(out[d])
	}
	return out
}()

// stampedDerivations are the per-match derivations the stamp check covers,
// sorted: every producer of an analysis table except ZoneLinks and the rollups.
var stampedDerivations = func() []string {
	out := make([]string, 0, len(stampTables))
	for d := range stampTables {
		out = append(out, d)
	}
	slices.Sort(out)
	return out
}()

// derivationsTouching are the stamped derivations that produce a table of a
// touched set (the encoded metrics.touched list), sorted. An empty result is a
// fact-only read: no stamp gates it.
func derivationsTouching(touched string) []string {
	var out []string
	for _, t := range parseTouched(touched) {
		for _, d := range stampedDerivations {
			if slices.Contains(stampTables[d], t) {
				out = append(out, d)
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// stampCurrentSQL is the SQL test "the match's stamp for derivation d equals
// the live fingerprint": EXISTS over the (match_id, derivation) stamp joined to
// the published fingerprint. A derivation with no published fingerprint, or no
// stamp, fails closed. matchExpr is a SQL expression over the match id.
func stampCurrentSQL(matchExpr, d string) string {
	return `EXISTS (SELECT 1 FROM match_derivation_stamps s
		JOIN analysis_fingerprints f ON f.derivation = s.derivation AND f.fingerprint = s.input_hash
		WHERE s.match_id = ` + matchExpr + ` AND s.derivation = '` + d + `')`
}

// stampsCurrentSQL is the conjunction of stampCurrentSQL over derivs ("1" when
// none): true when the match is current for every derivation in derivs.
func stampsCurrentSQL(matchExpr string, derivs []string) string {
	if len(derivs) == 0 {
		return "1"
	}
	parts := make([]string, 0, len(derivs))
	for _, d := range derivs {
		parts = append(parts, stampCurrentSQL(matchExpr, d))
	}
	return "(" + strings.Join(parts, " AND ") + ")"
}

// rowStampsCurrentSQL is the metric_values row clause for a match-bound row
// (v.match_id > 0): for every stamped derivation the metric touches (the
// metric alias m's touched set), the row's match is current for it. Rows with
// match_id 0 (career, map, library) carry no match and are judged by their run
// records and the pool probe instead, so the caller guards them.
var rowStampsCurrentSQL = func() string {
	parts := make([]string, 0, len(stampedDerivations))
	for _, d := range stampedDerivations {
		touches := make([]string, 0, len(stampTables[d]))
		for _, t := range stampTables[d] {
			touches = append(touches, "instr(',' || m.touched || ',', ',"+t+",') > 0")
		}
		parts = append(parts, "(NOT ("+strings.Join(touches, " OR ")+") OR "+stampCurrentSQL("v.match_id", d)+")")
	}
	return strings.Join(parts, " AND ")
}()
