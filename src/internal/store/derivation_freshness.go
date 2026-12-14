package store

import (
	"database/sql"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/ChristianWSmith/spectra/internal/thresholds"
)

// The published live fingerprints: one row per (derivation, tick rate), the
// fingerprint analytics.Fingerprints gives that rate under the current rules
// (the store cannot import analytics, so the analytics service computes the
// maps and hands them in). A publish is the ONLY writer of this table, and
// it runs in the same transaction as the rule save or price write that moved
// the fingerprint. Every publish covers the rates FingerprintTickRates
// lists: the library's distinct effective tick rates plus the default —
// InTickRate is a declared input of several derivations, so one rate's
// fingerprint says nothing about another's.
//
// A derivation whose published fingerprint CHANGES bumps every metric whose
// touched set holds a table that derivation produces (tablesProducedBy). That
// is the invariant freshness rests on: every derivation change bumps every
// metric touching one of its tables.
//
// ZoneLinks is deliberately NOT published into the freshness path: zone
// freshness runs through the ZoneLinks derivation runner instead
// (analytics.EnsureZoneLinks compares the match's ZoneLinks stamp with the
// live zone-set fingerprint and re-links on a mismatch; a zone-set write marks
// the affected matches behind via zoneSetChanged). Its fingerprint is dropped
// here.
var stampExcludedDerivations = []string{
	"ZoneLinks",
	// Rollups have no per-match stamp (analytics.Derivation.Rollup).
	"CareerRebuild",
}

// stampFreshnessDerivation reports whether a derivation takes part in the
// stamp freshness check (a per-match derivation other than ZoneLinks).
func stampFreshnessDerivation(name string) bool {
	return name != "" && !slices.Contains(stampExcludedDerivations, name)
}

// StampChecked reports whether a derivation's fingerprint is published for the
// stamp freshness check (exported for the analytics registry's publish test).
func StampChecked(name string) bool {
	return stampFreshnessDerivation(name)
}

// PublishedFingerprints reads the published fingerprint rows: tick rate →
// derivation → fingerprint.
func (s *Store) PublishedFingerprints() (map[float64]map[string]string, error) {
	res, err := s.db.Query(`SELECT derivation, tick_rate, fingerprint FROM analysis_fingerprints`)
	if err != nil {
		return nil, fmt.Errorf("couldn't read the analysis fingerprints: %w", err)
	}
	defer func() { _ = res.Close() }()
	out := map[float64]map[string]string{}
	for res.Next() {
		var name, fp string
		var rate float64
		if err := res.Scan(&name, &rate, &fp); err != nil {
			return nil, fmt.Errorf("couldn't read the analysis fingerprints: %w", err)
		}
		if out[rate] == nil {
			out[rate] = map[string]string{}
		}
		out[rate][name] = fp
	}
	if err := res.Err(); err != nil {
		return nil, fmt.Errorf("couldn't read the analysis fingerprints: %w", err)
	}
	return out, nil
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

// defaultTickRate is the published default-rate key and the rate the
// freshness predicates fall back to for a match with none recorded:
// thresholds.UtilDefaultTickRate — the same number analytics.DefaultTickRate
// and analytics.Config.tr() fall back to (the store cannot import analytics,
// so the registry is the one shared spelling).
const defaultTickRate = float64(thresholds.UtilDefaultTickRate)

// defaultTickRateSQL is that value as SQL text. The stamp predicates are
// built as string SQL embedded in queries that carry their own binds, so the
// interpolated literal — never a placeholder — is their one spelling.
var defaultTickRateSQL = strconv.FormatFloat(defaultTickRate, 'f', -1, 64)

// matchTickRateSQL is the EFFECTIVE tick rate of the matches table under the
// given alias: the recorded rate, or the default when it records none (NULL
// or 0) — the SQL twin of analytics.Config.tr()'s fallback, and the
// expression FingerprintTickRates enumerates and every freshness predicate
// equates a published row's tick_rate to. Rates round-trip as IEEE754
// doubles through SQLite REAL (the publish writes, and the predicate
// compares, the same float64 the match row holds), so `=` is exact.
func matchTickRateSQL(alias string) string {
	return "COALESCE(NULLIF(" + alias + ".tick_rate, 0), " + defaultTickRateSQL + ")"
}

// FingerprintTickRates are the tick rates every fingerprint publish must
// cover: every distinct EFFECTIVE rate present in the library (the
// matchTickRateSQL expression over matches) plus the default itself, so a
// library of only non-default-rate matches still carries the default row.
// Sorted ascending.
func (s *Store) FingerprintTickRates() ([]float64, error) {
	rows, err := s.db.Query(`SELECT DISTINCT ` + matchTickRateSQL("m") + ` FROM matches AS m`)
	if err != nil {
		return nil, fmt.Errorf("couldn't read the library's tick rates: %w", err)
	}
	defer rows.Close()
	seen := map[float64]bool{defaultTickRate: true}
	for rows.Next() {
		var rate float64
		if err := rows.Scan(&rate); err != nil {
			return nil, fmt.Errorf("couldn't read the library's tick rates: %w", err)
		}
		seen[rate] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't read the library's tick rates: %w", err)
	}
	out := make([]float64, 0, len(seen))
	for rate := range seen {
		out = append(out, rate)
	}
	slices.Sort(out)
	return out, nil
}

// MatchRatePublished reports whether the match's EFFECTIVE tick rate has a
// published fingerprint row (any derivation). A library's first match at a
// new rate is analysed without a publish point in between (imports are not
// one), so the import path asks this before analysing and publishes when the
// rate is missing. One indexed probe per import; the store's own rate
// expression is the one a publish writes and a freshness predicate reads.
func (s *Store) MatchRatePublished(matchID int64) (bool, error) {
	var published bool
	err := s.db.QueryRow(`SELECT EXISTS (SELECT 1 FROM analysis_fingerprints AS f
		WHERE f.tick_rate = `+matchTickRateSQL("m")+`)
		FROM matches AS m WHERE m.id = ?`, matchID).Scan(&published)
	if err != nil {
		return false, fmt.Errorf("couldn't read the match's published tick rate: %w", err)
	}
	return published, nil
}

// PublishMapGeometryHash stores a map's current geometry content hash
// (map_geometry_hashes), the value every EncounterBuild stamp of that map's
// matches must carry. A changed hash makes those stamps read stale (stampCurrentSQL).
func (s *Store) PublishMapGeometryHash(mapName, hash string) error {
	_, err := s.db.Exec(`INSERT INTO map_geometry_hashes (map, hash) VALUES (?, ?)
		ON CONFLICT(map) DO UPDATE SET hash = excluded.hash`, mapName, hash)
	if err != nil {
		return fmt.Errorf("couldn't publish the map geometry hash: %w", err)
	}
	return nil
}

// PublishFingerprints stores the live fingerprints (derivation → fingerprint)
// under the DEFAULT tick rate and bumps the metrics a changed derivation
// reaches. Use it where no rule row is written in the same transaction and
// the library sits at the default rate (a fixture publish); the production
// publishes are rate-aware and go through PublishFingerprintsByRate, which
// routes a default-only map here.
func (s *Store) PublishFingerprints(fps map[string]string) error {
	return s.inTx("couldn't publish the analysis fingerprints", func(tx *sql.Tx) error {
		return publishFingerprintsTx(tx, map[float64]map[string]string{defaultTickRate: fps})
	})
}

// PublishFingerprintsByRate stores one fingerprint map per effective tick
// rate — the rates FingerprintTickRates covers — and bumps the metrics each
// changed derivation reaches (the union across rates: a table reached at any
// rate bumps once).
func (s *Store) PublishFingerprintsByRate(fps map[float64]map[string]string) error {
	if len(fps) == 1 && fps[defaultTickRate] != nil {
		// The common publish — one default-rate map, a library with no
		// other rate — carries through the default-rate entry point.
		return s.PublishFingerprints(fps[defaultTickRate])
	}
	return s.inTx("couldn't publish the analysis fingerprints", func(tx *sql.Tx) error {
		return publishFingerprintsTx(tx, fps)
	})
}

// publishFingerprintsTx is the one publisher, in the caller's transaction:
// one row per (derivation, tick rate) of every rate's map. Derivations
// outside the stamp check are ignored (see stampExcludedDerivations).
func publishFingerprintsTx(tx *sql.Tx, byRate map[float64]map[string]string) error {
	old := map[float64]map[string]string{}
	rows, err := tx.Query(`SELECT derivation, tick_rate, fingerprint FROM analysis_fingerprints`)
	if err != nil {
		return fmt.Errorf("couldn't read the analysis fingerprints: %w", err)
	}
	for rows.Next() {
		var name, fp string
		var rate float64
		if err := rows.Scan(&name, &rate, &fp); err != nil {
			_ = rows.Close()
			return fmt.Errorf("couldn't read the analysis fingerprints: %w", err)
		}
		if old[rate] == nil {
			old[rate] = map[string]string{}
		}
		old[rate][name] = fp
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("couldn't read the analysis fingerprints: %w", err)
	}
	_ = rows.Close()
	rates := make([]float64, 0, len(byRate))
	for rate := range byRate {
		rates = append(rates, rate)
	}
	slices.Sort(rates)
	type publishRate struct {
		rate  float64
		names []string // the stamp-checked derivations of this rate's map, sorted
	}
	publish := make([]publishRate, 0, len(rates))
	for _, rate := range rates {
		names := make([]string, 0, len(byRate[rate]))
		for name := range byRate[rate] {
			if stampFreshnessDerivation(name) {
				names = append(names, name)
			}
		}
		slices.Sort(names)
		publish = append(publish, publishRate{rate: rate, names: names})
	}
	// A rate whose rows are new (the library's first publish, or its first
	// non-default-rate match) counts every derivation as changed — the same
	// behavior the table had on its first publish: the conservative bump.
	var changedTables []string
	for _, p := range publish {
		for _, name := range p.names {
			if prev, ok := old[p.rate][name]; !ok || prev != byRate[p.rate][name] {
				changedTables = append(changedTables, tablesProducedBy(name)...)
			}
		}
	}
	if len(changedTables) > 0 {
		slices.Sort(changedTables)
		changedTables = slices.Compact(changedTables)
		if err := bumpRuleAffectedMetrics(tx, changedTables); err != nil {
			return err
		}
	}
	for _, p := range publish {
		for _, name := range p.names {
			if _, err := tx.Exec(`INSERT INTO analysis_fingerprints (derivation, tick_rate, fingerprint) VALUES (?, ?, ?)
				ON CONFLICT(derivation, tick_rate) DO UPDATE SET fingerprint = excluded.fingerprint`,
				name, p.rate, byRate[p.rate][name]); err != nil {
				return fmt.Errorf("couldn't publish the analysis fingerprints: %w", err)
			}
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
// the live fingerprint published for the match's OWN tick rate": EXISTS over
// the (match_id, derivation) stamp joined to the published fingerprint whose
// tick_rate is the joined match's effective rate (matchTickRateSQL — the
// rate analytics stamped the match at). A derivation with no published
// fingerprint for that rate, or no stamp, fails closed. matchExpr is a SQL
// expression over the match id; its alias must not be fpm (the inner matches
// join), which is why every call site spells m/mt/v/rd/r.
func stampCurrentSQL(matchExpr, d string) string {
	// EncounterBuild's stamp is "<fingerprint>:<map geometry hash>" (analytics.EncounterBuildStamp).
	// The map's current hash is the published map_geometry_hashes row of the
	// match's own map, so a re-exported map's matches read stale here too; a map
	// with no published hash fails closed (the EncounterBuild step publishes it).
	return `EXISTS (SELECT 1 FROM match_derivation_stamps s
		JOIN matches fpm ON fpm.id = s.match_id
		JOIN analysis_fingerprints f ON f.derivation = s.derivation
			AND f.tick_rate = ` + matchTickRateSQL("fpm") + `
		` + stampGeometryJoin(d) + `
		WHERE s.match_id = ` + matchExpr + ` AND s.derivation = '` + d + `'
			AND s.input_hash = ` + stampValueSQL(d) + `)`
}

// stampValueSQL is the stamp value a current stamp of derivation d equals: the
// published fingerprint, joined with the match's map's geometry hash for
// EncounterBuild.
func stampValueSQL(d string) string {
	if d == EncounterBuildDerivation {
		return `f.fingerprint || ':' || g.hash`
	}
	return `f.fingerprint`
}

// stampGeometryJoin is the join that supplies the map geometry hash (EncounterBuild
// only). A derivation without it joins nothing.
func stampGeometryJoin(d string) string {
	if d == EncounterBuildDerivation {
		return `JOIN map_geometry_hashes g ON g.map = fpm.map`
	}
	return ""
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
