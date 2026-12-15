package store

import (
	"database/sql"
	"fmt"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// GrenadeEntities reads a match's grenade throws and detonations as the throw → detonation link
// reads them: the event seq, tick, round, thrower, utility kind and the projectile entity id.
func (s *Store) GrenadeEntities(matchID int64) ([]models.GrenadeEntity, error) {
	rows, err := s.query(`SELECT seq, kind, tick, round, COALESCE(attacker, ''), COALESCE(weapon, ''),
		CASE WHEN json_valid(detail_json) THEN COALESCE(CAST(json_extract(detail_json, '$.entity') AS INTEGER), -1) ELSE -1 END
		FROM events WHERE match_id = ? AND kind IN (?, ?) ORDER BY seq ASC`,
		matchID, models.EventGrenadeThrow, models.EventGrenade)
	if err != nil {
		return nil, fmt.Errorf("couldn't read the grenades: %w", err)
	}
	defer rows.Close()
	var out []models.GrenadeEntity
	for rows.Next() {
		var e models.GrenadeEntity
		var weapon string
		if err := rows.Scan(&e.Seq, &e.Kind, &e.Tick, &e.Round, &e.Attacker, &weapon, &e.Entity); err != nil {
			return nil, fmt.Errorf("couldn't read the grenades: %w", err)
		}
		e.Util = models.UtilityWeaponKind(weapon)
		if e.Util == "" {
			e.Util = lowerASCII(weapon)
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't read the grenades: %w", err)
	}
	return out, nil
}

// lowerASCII lowercases the ASCII letters (the pairing key of a non-utility weapon, as
// analytics.utilKind lowercases it).
func lowerASCII(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 32
		}
	}
	return string(b)
}

// ReplaceGrenadeLinks swaps a match's grenade_links in one transaction (analyze writes them).
func (s *Store) ReplaceGrenadeLinks(matchID int64, links []models.GrenadeLink) error {
	const op = "couldn't save the grenade links"
	return s.replaceRows(op, "grenade_links", matchID, links, applyReplaceGrenadeLinks)
}

// applyReplaceGrenadeLinks runs the table's replacement writer through its op (the Tx form
// the derivation pass runs beside its stamp).
func applyReplaceGrenadeLinks(tx *sql.Tx, p replaceRowsPayload[[]models.GrenadeLink]) error {
	return ReplaceGrenadeLinksTx(tx, p.matchID, p.rows)
}

// ReplaceGrenadeLinksTx is ReplaceGrenadeLinks inside the caller's transaction (WriteDerivation runs it beside the stamp).
func ReplaceGrenadeLinksTx(tx *sql.Tx, matchID int64, links []models.GrenadeLink) error {
	const op = "couldn't save the grenade links"
	return replaceMatchRowsTx(tx, op, "grenade_links", "match_id, throw_seq, det_seq", matchID, len(links),
		func(stmt *sql.Stmt, i int) error {
			l := links[i]
			if _, err := stmt.Exec(matchID, l.ThrowSeq, l.DetSeq); err != nil {
				return fmt.Errorf("%s: %w", op, err)
			}
			return nil
		})
}

// GrenadeLinksOf returns a match's stored throw → detonation links, by detonation seq.
func (s *Store) GrenadeLinksOf(matchID int64) ([]models.GrenadeLink, error) {
	rows, err := s.query(`SELECT throw_seq, det_seq FROM grenade_links WHERE match_id = ? ORDER BY det_seq ASC`, matchID)
	if err != nil {
		return nil, fmt.Errorf("couldn't read the grenade links: %w", err)
	}
	defer rows.Close()
	var out []models.GrenadeLink
	for rows.Next() {
		var l models.GrenadeLink
		if err := rows.Scan(&l.ThrowSeq, &l.DetSeq); err != nil {
			return nil, fmt.Errorf("couldn't read the grenade links: %w", err)
		}
		out = append(out, l)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't read the grenade links: %w", err)
	}
	return out, nil
}
