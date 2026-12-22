package store

import (
	"database/sql"
	"fmt"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// ThrowRaw is one grenade_throw row's raw import facts: its seq, tick and detail_json (the
// observations extract stores; analytics.ThrowFacts pairs and interprets them).
type ThrowRaw struct {
	Seq        int64
	Tick       int
	DetailJSON string
}

// ThrowFact is one throw's interpreted facts, the throw_facts row: Strength ("left" |
// "middle" | "right", "" when unknown), Dir (the 8-sector code, "" when still or unknown)
// and Speed (horizontal u/s, nil when the demo could not difference the origins).
type ThrowFact struct {
	Seq      int64
	Strength string
	Dir      string
	Speed    *float64
}

// ThrowRaws reads a match's grenade_throw rows (the raw facts ThrowFacts derives from).
func (s *Store) ThrowRaws(matchID int64) ([]ThrowRaw, error) {
	rows, err := s.query(`SELECT seq, tick, COALESCE(detail_json, '') FROM events WHERE match_id = ? AND kind = ? ORDER BY seq ASC`,
		matchID, models.EventGrenadeThrow)
	if err != nil {
		return nil, fmt.Errorf("couldn't read the grenade throws: %w", err)
	}
	defer rows.Close()
	var out []ThrowRaw
	for rows.Next() {
		var r ThrowRaw
		if err := rows.Scan(&r.Seq, &r.Tick, &r.DetailJSON); err != nil {
			return nil, fmt.Errorf("couldn't read the grenade throws: %w", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't read the grenade throws: %w", err)
	}
	return out, nil
}

// ReplaceThrowFactsTx swaps a match's throw_facts in the caller's transaction (WriteDerivation runs it beside the stamp).
func ReplaceThrowFactsTx(tx *sql.Tx, matchID int64, facts []ThrowFact) error {
	const op = "couldn't save the throw facts"
	return replaceMatchRowsTx(tx, op, "throw_facts", "match_id, seq, strength, dir, speed", matchID, len(facts),
		func(stmt *sql.Stmt, i int) error {
			f := facts[i]
			var strength, dir any
			if f.Strength != "" {
				strength = f.Strength
			}
			if f.Dir != "" {
				dir = f.Dir
			}
			var speed any
			if f.Speed != nil {
				speed = *f.Speed
			}
			if _, err := stmt.Exec(matchID, f.Seq, strength, dir, speed); err != nil {
				return fmt.Errorf("%s: %w", op, err)
			}
			return nil
		})
}

// throwDetailMergedOf is the grenade_throw detail_json of the events row aliased alias, with its
// ThrowFacts values merged in (strength, dir, speed; a NULL value removes the key, so an absent fact
// stays absent). A row with no throw_facts row, or invalid JSON, reads its stored detail unchanged.
// The throw_facts join (alias f) is the caller's: throwFactsJoin for alias e, or the same ON clause.
func throwDetailMergedOf(alias string) string {
	return fmt.Sprintf(`CASE WHEN f.seq IS NULL OR NOT json_valid(%[1]s.detail_json) THEN %[1]s.detail_json ELSE json_patch(%[1]s.detail_json, json_object('strength', f.strength, 'dir', f.dir, 'speed', f.speed)) END`, alias)
}

// throwFactsJoin joins a grenade_throw row to its throw_facts row (appended after an events FROM clause, alias f).
const throwFactsJoin = " LEFT JOIN throw_facts f ON f.match_id = e.match_id AND f.seq = e.seq"
