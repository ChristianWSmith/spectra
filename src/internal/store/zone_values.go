package store

import (
	"database/sql"
	"fmt"
	"strings"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// ZoneEventRow is one zone-event linkage with its event and its match's
// map — the row a zone-value read admits. Role and ZoneKey are the
// linkage's own (event_zones, src = 'event', zone_key NOT NULL: every row
// the read returns is zoned), Map is matches.map — the dim's prefix in
// "<map>|<zone_key>" (zoneDimExpr's ruling, never a :map_name bind). Row
// is the typed event through the SAME scanEventRow projection the event
// list reads, so the admit rule sees exactly the columns the heatmap's
// admit rule reads.
type ZoneEventRow struct {
	MatchID int64
	Map     string
	Role    string
	ZoneKey int
	Row     models.EventRow
}

// ForEachZoneEventsForMatches visits the zoned event linkages of several
// matches batch by batch — the population read behind the zone-value
// bindings (match, career and map): the linkage join the stored zone
// seeds express in SQL (zoneCountBody: event_zones ⋈ events ⋈ matches),
// streamed like ForEachEventsForMatches so a wide pool never builds one
// unbounded result. Only src = 'event' linkages with a stored zone key
// are visited (the utility-src throw/det linkages are a different
// population the zone counts never read); pop.EventKind "" visits every
// event kind (presence), otherwise e.kind must equal it, and pop.Gate
// joins the same credit table the zone count metric joins (kill_credit or
// damage_credit), so a zone value counts only the credited rows. The role filter is the
// caller's — the admit rule needs the role to name the party anyway. Ids
// are read in chunks of careerMatchChunk, visit gets one chunk's rows per
// call ordered by (match id, seq), and there is no row cap: the batch is
// the bounded unit of memory. A visit error stops the walk and is
// returned.
func (s *Store) ForEachZoneEventsForMatches(matchIDs []int64, pop ZoneKindPopulation, visit func([]ZoneEventRow) error) error {
	for start := 0; start < len(matchIDs); start += careerMatchChunk {
		end := min(start+careerMatchChunk, len(matchIDs))
		rows, err := s.queryZoneEventsForMatches(matchIDs[start:end], pop)
		if err != nil {
			return err
		}
		if err := visit(rows); err != nil {
			return err
		}
	}
	return nil
}

// queryZoneEventsForMatches is one chunk of ForEachZoneEventsForMatches:
// the event-row projection (eventRowCols/eventRowFrom — the one scan
// EventRow owns) with the linkage and map columns led in front of it.
func (s *Store) queryZoneEventsForMatches(matchIDs []int64, pop ZoneKindPopulation) ([]ZoneEventRow, error) {
	if len(matchIDs) == 0 {
		return nil, nil
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(matchIDs)), ",")
	kindCond := ""
	if pop.EventKind != "" {
		kindCond = " AND e.kind = ?"
	}
	// The population's credit gate (zoneGateJoin) is the join the zone count metrics carry, so a
	// zone value counts the same kills, deaths and damage as the scoreboard.
	q := `SELECT m.map, ez.role, ez.zone_key, e.match_id, ` + eventRowCols + eventRowFrom +
		` JOIN event_zones ez ON ez.match_id = e.match_id AND ez.seq = e.seq AND e.sub = 0` +
		` JOIN matches m ON m.id = e.match_id` + zoneGateJoin(pop.Gate) +
		` WHERE e.match_id IN (` + placeholders + `) AND ez.src = 'event' AND ez.zone_key IS NOT NULL` + kindCond +
		` ORDER BY e.match_id, e.seq`
	args := make([]any, 0, len(matchIDs)+1)
	for _, id := range matchIDs {
		args = append(args, id)
	}
	if pop.EventKind != "" {
		args = append(args, pop.EventKind)
	}
	rows, err := s.rdb().Query(q, args...)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the zone-event linkages: %w", err)
	}
	defer rows.Close()
	var out []ZoneEventRow
	for rows.Next() {
		var zr ZoneEventRow
		var key sql.NullInt64
		scan := zonePrefixScan{rows: rows, extra: []any{&zr.Map, &zr.Role, &key, &zr.MatchID}}
		er, err := scanEventRow(scan)
		if err != nil {
			return nil, fmt.Errorf("couldn't load the zone-event linkages: %w", err)
		}
		// The WHERE keeps only stored keys; the guard exists so a NULL
		// can never be scanned into the int (the honest unknown would be
		// a row this read does not return).
		if !key.Valid {
			continue
		}
		zr.ZoneKey = int(key.Int64)
		zr.Row = er
		out = append(out, zr)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't load the zone-event linkages: %w", err)
	}
	return out, nil
}

// zonePrefixScan prepends the zone read's own leading columns (map, role,
// zone key, match id) to scanEventRow's event projection — the same
// trick matchIDPrefixScan plays for the one leading match id, so the row
// projection stays the one scanEventRow owns.
type zonePrefixScan struct {
	rows  interface{ Scan(...any) error }
	extra []any
}

func (z zonePrefixScan) Scan(dest ...any) error {
	return z.rows.Scan(append(append([]any{}, z.extra...), dest...)...)
}
