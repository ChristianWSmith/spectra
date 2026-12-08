package store

import (
	"fmt"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// ContentFacts reads one match's content facts from its stored rows: the
// map header (matches.map), the distinct grenade names on the grenade_throw
// rows, and the distinct firearm names on the weapon_fire rows. The parser
// fires weapon_fire for every grenade throw too, so a weapon_fire name that
// is also a thrown grenade is a grenade, not a gun (models.EvaluateContent
// excludes the knife and the rest). Only counted rounds count: warmup and
// knife rounds are never stored (extract discards them), and the round >= 1
// and post_match = 0 guards keep legacy negative rows and post-match play out.
func (s *Store) ContentFacts(matchID int64) (models.ContentFacts, error) {
	var f models.ContentFacts
	if err := s.db.QueryRow(`SELECT map FROM matches WHERE id = ?`, matchID).Scan(&f.Map); err != nil {
		return models.ContentFacts{}, fmt.Errorf("couldn't read the match's map: %w", err)
	}
	grenades, err := s.countedWeaponNames(matchID, models.EventGrenadeThrow, false)
	if err != nil {
		return models.ContentFacts{}, err
	}
	guns, err := s.countedWeaponNames(matchID, models.EventWeaponFire, true)
	if err != nil {
		return models.ContentFacts{}, err
	}
	f.Guns, f.Grenades = guns, grenades
	return f, nil
}

// countedWeaponNames returns the distinct weapon names of one event kind in
// the match's counted rounds, sorted. exceptThrown drops the names that also
// appear on a grenade_throw row (the parser's weapon_fire for a grenade).
func (s *Store) countedWeaponNames(matchID int64, kind string, exceptThrown bool) ([]string, error) {
	query := `SELECT DISTINCT weapon FROM events
		WHERE match_id = ? AND kind = ? AND post_match = 0 AND round >= 1 AND weapon <> ''`
	args := []any{matchID, kind}
	if exceptThrown {
		query += ` AND weapon NOT IN (SELECT weapon FROM events
			WHERE match_id = ? AND kind = ? AND post_match = 0 AND round >= 1)`
		args = append(args, matchID, models.EventGrenadeThrow)
	}
	rows, err := s.db.Query(query+` ORDER BY weapon`, args...)
	if err != nil {
		return nil, fmt.Errorf("couldn't read the match's weapons: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var w string
		if err := rows.Scan(&w); err != nil {
			return nil, fmt.Errorf("couldn't read the match's weapons: %w", err)
		}
		out = append(out, w)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't read the match's weapons: %w", err)
	}
	return out, nil
}

// WeaponFactKeys returns the set of weapons.json keys in the user's extracted
// weapon data (the weapons table). An empty set means no CS2 data is read yet.
func (s *Store) WeaponFactKeys() (map[string]bool, error) {
	rows, err := s.db.Query(`SELECT weapon_key FROM weapons`)
	if err != nil {
		return nil, fmt.Errorf("couldn't read the weapon data: %w", err)
	}
	defer func() { _ = rows.Close() }()
	keys := map[string]bool{}
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			return nil, fmt.Errorf("couldn't read the weapon data: %w", err)
		}
		keys[k] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't read the weapon data: %w", err)
	}
	return keys, nil
}
