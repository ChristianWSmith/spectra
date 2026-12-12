package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// This file is the zone-event linkage surface (schema.sql event_zones and its
// fingerprint table zone_scans). The rows are written by analyze
// (analytics.Compute) and by the lazy ensure path that updates a stale linkage
// on read; the fingerprint says which effective zone set they were resolved
// against, so a zone-set write can mark them stale and the next read can tell.

// eventZoneCols are event_zones' own columns (match_id is the Replace* argument),
// pinned to the DDL by TestColumnListConstsMatchSchema.
const eventZoneCols = "src, seq, role, zone, zone_key"

// ReplaceEventZones swaps a match's zone-event linkages in one transaction and
// records zoneHash — the content hash of the effective zone set they were just
// resolved against — beside them, so the rows and their freshness record land
// together (a read that finds no matching record recomputes). An unknown zone is
// stored as NULL in BOTH columns (zone_key < 0 is the model's spelling of it).
// The write marks zone-touching metrics behind like every other analysis write
// (markTableWriteBehind → markMatchWritesBehind).
func (s *Store) ReplaceEventZones(matchID int64, rows []models.EventZone, zoneHash string) error {
	const op = "couldn't save the zone linkages"
	return s.inTx(op, func(tx *sql.Tx) error { return ReplaceEventZonesTx(tx, matchID, rows, zoneHash) })
}

// ReplaceEventZonesTx is ReplaceEventZones inside the caller's transaction
// (WriteDerivation runs it beside the derivation stamp).
func ReplaceEventZonesTx(tx *sql.Tx, matchID int64, rows []models.EventZone, zoneHash string) error {
	const op = "couldn't save the zone linkages"
	if _, err := tx.Exec(`DELETE FROM event_zones WHERE match_id = ?`, matchID); err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	stmt, err := tx.Prepare(`INSERT INTO event_zones (match_id, ` + eventZoneCols + `)
		VALUES (?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	defer stmt.Close()
	for _, r := range rows {
		var zone any
		var key any
		if r.ZoneKey >= 0 {
			zone, key = r.Zone, r.ZoneKey
		}
		if _, err := stmt.Exec(matchID, r.Src, r.Seq, r.Role, zone, key); err != nil {
			return fmt.Errorf("%s: %w", op, err)
		}
	}
	if _, err := tx.Exec(`INSERT INTO zone_scans (match_id, zone_hash) VALUES (?, ?)
		ON CONFLICT(match_id) DO UPDATE SET zone_hash = excluded.zone_hash`, matchID, zoneHash); err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	if err := markTableWriteBehind(tx, matchID, "event_zones"); err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	return nil
}

// EventZoneRows returns a match's stored zone-event linkages, ordered by source,
// seq and role (the deterministic read a caller caches by name).
func (s *Store) EventZoneRows(matchID int64) ([]models.EventZone, error) {
	rows, err := s.db.Query(
		`SELECT src, seq, role, zone, zone_key FROM event_zones
		 WHERE match_id = ? ORDER BY src, seq, role`, matchID)
	if err != nil {
		return nil, fmt.Errorf("couldn't read the zone linkages: %w", err)
	}
	defer rows.Close()
	var out []models.EventZone
	for rows.Next() {
		var r models.EventZone
		var zone sql.NullString
		var key sql.NullInt64
		if err := rows.Scan(&r.Src, &r.Seq, &r.Role, &zone, &key); err != nil {
			return nil, fmt.Errorf("couldn't read the zone linkages: %w", err)
		}
		r.MatchID = matchID
		// The unknown spelling is NULL in both columns; zone_key is the
		// flag (a position is never negative).
		r.ZoneKey = -1
		if key.Valid {
			r.ZoneKey = int(key.Int64)
			r.Zone = zone.String
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't read the zone linkages: %w", err)
	}
	return out, nil
}

// ZoneScanHash returns the effective-zone-set hash a match's linkages were last
// computed against. ok is false when the match has no record (never linked, or
// invalidated by a zone-set write) — the caller recomputes.
func (s *Store) ZoneScanHash(matchID int64) (string, bool, error) {
	var h string
	err := s.db.QueryRow(`SELECT zone_hash FROM zone_scans WHERE match_id = ?`, matchID).Scan(&h)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("couldn't read the zone scan record: %w", err)
	}
	return h, true, nil
}

// SetZoneLinkRefresh installs the linkage updater a read runs: main wires
// analytics.EnsureZoneLinks here, so internal/metrics can ask for a fresh
// linkage without importing the analytics package (the seam the metric read
// path shares with every other reader). nil (nothing installed) = a read takes
// the linkages as stored.
func (s *Store) SetZoneLinkRefresh(f func(matchID int64) error) {
	s.zoneLinkRefresh = f
}

// RefreshZoneLinks updates one match's zone-event linkages when the installed
// updater says they are missing or stale, and reports an update failure. A
// store with no updater, or a match that is gone, is not an error: the read
// goes on and sees the linkages as stored (an absent match yields no rows
// anyway).
func (s *Store) RefreshZoneLinks(matchID int64) error {
	if s.zoneLinkRefresh == nil || matchID <= 0 {
		return nil
	}
	if err := s.zoneLinkRefresh(matchID); err != nil && !errors.Is(err, ErrNotFound) {
		return err
	}
	return nil
}

// RefreshZoneLinksForRead is the staleness contract for the two statement
// reads that have no scope of their own: the SQL console's Run and a
// component's query(sql) (internal/query session). When the statement reads
// the zone-event linkages (event_zones) AND names the matches it reads
// through its own match filter, each named match is updated FIRST
// (RefreshZoneLinks — main installs analytics.EnsureZoneLinks), so the read
// never serves rows a zone-set write invalidated. It mirrors the metric read
// path (internal/metrics RunRaw) with one adaptation: a metric run carries
// its match as a reserved bind, while these two paths refuse parameters
// entirely (session.Run/ComponentRead take no values), so the match comes
// from the statement's own `match_id = <number>` / `match_id IN (…)` filter
// — the component read API substitutes its reserved binds as literals before
// the text reaches Go (frontend readapi.js bindQuery).
//
// A statement that reads event_zones and names NO match (a library-wide read)
// takes the linkages as stored: refreshing every match there would be the
// eager behaviour the lazy design avoids, and those rows are re-linked by
// their next match-bound read — the same rule RunRaw applies to a unit with
// no match. Detection is token-level (lexSQL, the console's own tokenizer),
// so text the lexer cannot read reports no match here; that statement is
// refused by the read's own validation a moment later.
func (s *Store) RefreshZoneLinksForRead(q string) error {
	for _, id := range statementZoneMatchIDs(q) {
		if err := s.RefreshZoneLinks(id); err != nil {
			return err
		}
	}
	return nil
}

// statementZoneMatchIDs is the match filter of a statement that reads the
// zone-event linkages: every positive integer named by `match_id = <n>` or
// `match_id IN (<n>, …)`, by the matches table's own primary key
// (`<alias>.id = <n>` / `id = <n>` when that alias — or the bare name — is
// bound to `matches` in the statement's FROM/JOIN list, the idiomatic join
// shape), in textual order and deduplicated. It answers nil when the statement
// never names event_zones (the identifier scan mirrors validateStoredValueRead's
// token-level spelling: a table name is an identifier, bare or quoted, never
// data) or names no match literal — both mean "refresh nothing".
//
// Detection is deliberately token-level, not SQL parsing: shapes the tokens
// cannot see (BETWEEN, `<>`, an equality to a subquery, a parenthesized
// column) name no match here — the known misses pinned in
// zone_read_refresh_test.go. A false positive costs only a needless re-link
// check, never wrong rows, so the alias rule errs toward recognizing.
func statementZoneMatchIDs(q string) []int64 {
	toks, err := lexSQL(q)
	if err != nil {
		return nil
	}
	touchesZones := false
	for _, t := range toks {
		if t.kind != 'i' {
			continue
		}
		if strings.ToLower(strings.Trim(t.text, `"`)) == "event_zones" {
			touchesZones = true
			break
		}
	}
	if !touchesZones {
		return nil
	}
	identAt := func(i int) (string, bool) {
		if i < 0 || i >= len(toks) || toks[i].kind != 'i' {
			return "", false
		}
		return strings.ToLower(strings.Trim(toks[i].text, `"`)), true
	}
	// An identifier right after `matches` that is one of these is a clause, not
	// an alias: the table is un-aliased (`FROM matches WHERE …`).
	afterTable := map[string]bool{
		"where": true, "on": true, "join": true, "left": true, "right": true,
		"inner": true, "outer": true, "cross": true, "full": true, "natural": true,
		"using": true, "order": true, "group": true, "having": true, "limit": true,
		"offset": true, "union": true, "intersect": true, "except": true,
		"set": true, "values": true, "select": true, "as": true, "with": true,
		"window": true, "returning": true, "when": true, "then": true,
		"else": true, "end": true, "from": true,
	}
	// The FROM/JOIN pass: which aliases are bound to `matches`, and whether the
	// statement joins it at all (which is what makes a bare `id = <n>` name a
	// match).
	matchesAliases := map[string]bool{}
	matchesPresent := false
	for i := range toks {
		kw, ok := identAt(i)
		if !ok || (kw != "from" && kw != "join") {
			continue
		}
		j := i + 1
		if tbl, ok := identAt(j); !ok || tbl != "matches" {
			continue
		}
		matchesPresent = true
		j++
		if as, ok := identAt(j); ok && as == "as" {
			j++
		}
		if alias, ok := identAt(j); ok && !afterTable[alias] {
			matchesAliases[alias] = true
		}
	}
	// idNamesMatches reports whether the identifier at i is the matches
	// table's `id` column: qualified by a matches alias (or the table name
	// itself), or bare with matches in the FROM/JOIN list.
	idNamesMatches := func(i int) bool {
		if i < 0 || i >= len(toks) || toks[i].kind != 'i' ||
			strings.ToLower(strings.Trim(toks[i].text, `"`)) != "id" {
			return false
		}
		if i >= 2 && toks[i-1].text == "." {
			qn, ok := identAt(i - 2)
			return ok && (qn == "matches" || matchesAliases[qn])
		}
		return matchesPresent
	}
	var (
		out  []int64
		seen = map[int64]bool{}
	)
	add := func(n int64) {
		if n > 0 && !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	matchIDAt := func(i int) bool {
		return i >= 0 && i < len(toks) && toks[i].kind == 'i' &&
			strings.ToLower(strings.Trim(toks[i].text, `"`)) == "match_id"
	}
	numAt := func(i int) (int64, bool) {
		if i < 0 || i >= len(toks) || toks[i].kind != 'n' {
			return 0, false
		}
		n, err := strconv.ParseInt(toks[i].text, 10, 64)
		if err != nil {
			return 0, false
		}
		return n, true
	}
	for i := range toks {
		if n, ok := numAt(i); ok && i+2 < len(toks) && toks[i+1].text == "=" {
			// The mirror form `<n> = match_id` / `<n> = alias.match_id` /
			// `<n> = alias.id` (a matches-bound primary key).
			j := i + 2
			switch {
			case matchIDAt(j):
				add(n)
			case j+2 < len(toks) && toks[j].kind == 'i' && toks[j+1].text == "." &&
				(matchIDAt(j+2) || idNamesMatches(j+2)):
				add(n)
			case idNamesMatches(j):
				add(n)
			}
		}
		if !matchIDAt(i) || i+2 >= len(toks) {
			// `<alias>.id = <n>` / `id = <n>` — the matches primary key the
			// idiomatic join filters on (`JOIN matches m ON m.id = z.match_id
			// WHERE m.id = 42`).
			if idNamesMatches(i) && i+2 < len(toks) && toks[i+1].text == "=" {
				if n, ok := numAt(i + 2); ok {
					add(n)
				}
			}
			continue
		}
		// `match_id = <n>` (an optional `alias .` before it is irrelevant)
		// and `match_id IN (<n>, …)`. A column-to-column comparison
		// (`tz.match_id = u.match_id`) names no match.
		switch {
		case toks[i+1].text == "=":
			if n, ok := numAt(i + 2); ok {
				add(n)
			}
		case strings.EqualFold(toks[i+1].text, "in") && toks[i+2].text == "(":
			for j := i + 3; j < len(toks) && toks[j].text != ")"; j++ {
				if n, ok := numAt(j); ok {
					add(n)
				}
			}
		}
	}
	return out
}
