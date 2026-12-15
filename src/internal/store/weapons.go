package store

import (
	"database/sql"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// WeaponFact is one row of the weapons table: a firearm's movement facts from the
// CS2 install's weapon data, keyed by its weapon key (weapon_ak47).
type WeaponFact struct {
	Key            string
	MaxRunSpeed    float64
	MoveInaccuracy float64
}

// WeaponSpeedsOf maps facts to the weapon_key -> max run speed the analysis rules carry
// (analytics.Config.WeaponSpeeds, the AimFacts counter-strafe threshold).
func WeaponSpeedsOf(facts []WeaponFact) map[string]float64 {
	out := make(map[string]float64, len(facts))
	for _, f := range facts {
		out[f.Key] = f.MaxRunSpeed
	}
	return out
}

// WeaponFacts returns every weapons row, sorted by key.
func (s *Store) WeaponFacts() ([]WeaponFact, error) {
	rows, err := s.rdb().Query(`SELECT weapon_key, max_run_speed, move_inaccuracy FROM weapons ORDER BY weapon_key`)
	if err != nil {
		return nil, fmt.Errorf("couldn't read the weapon facts: %w", err)
	}
	defer rows.Close()
	var out []WeaponFact
	for rows.Next() {
		var f WeaponFact
		if err := rows.Scan(&f.Key, &f.MaxRunSpeed, &f.MoveInaccuracy); err != nil {
			return nil, fmt.Errorf("couldn't read the weapon facts: %w", err)
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// replaceWeaponFactsTx replaces every weapons row with facts (delete then
// insert) inside the caller's transaction — ApplyExtraction's, which decides
// whether the set CHANGED (sameWeaponFacts) before opening it and marks the
// weapons-touching metrics behind when it did.
func replaceWeaponFactsTx(tx *sql.Tx, facts []WeaponFact) error {
	if _, err := tx.Exec(`DELETE FROM weapons`); err != nil {
		return fmt.Errorf("couldn't save the weapon facts: %w", err)
	}
	stmt, err := tx.Prepare(`INSERT INTO weapons (weapon_key, max_run_speed, move_inaccuracy) VALUES (?, ?, ?)`)
	if err != nil {
		return fmt.Errorf("couldn't save the weapon facts: %w", err)
	}
	defer stmt.Close()
	for _, f := range facts {
		if _, err := stmt.Exec(f.Key, f.MaxRunSpeed, f.MoveInaccuracy); err != nil {
			return fmt.Errorf("couldn't save the weapon facts: %w", err)
		}
	}
	return nil
}

// weaponKeyMacro is the display-name to weapons-key list the counter-strafing metric
// joins through.
var weaponKeyMacro = regexp.MustCompile(`\{\{WEAPON_KEY_VALUES\}\}`)

// weaponKeyValues renders models.WeaponDataKeys as a SQL VALUES list, sorted by display
// name. The quotes are doubled, as every seed macro's output is (it lives inside a '…'
// literal; ExpandMetricMacros undoes the doubling for user statements the same way).
func weaponKeyValues() string {
	names := make([]string, 0, len(models.WeaponDataKeys))
	for n := range models.WeaponDataKeys {
		names = append(names, n)
	}
	sort.Strings(names)
	parts := make([]string, 0, len(names))
	for _, n := range names {
		parts = append(parts, fmt.Sprintf("(''%s'', ''%s'')", n, models.WeaponDataKeys[n]))
	}
	return strings.Join(parts, ", ")
}

// expandWeaponKeyMacros applies the {{WEAPON_KEY_VALUES}} macro (see weaponKeyValues).
func expandWeaponKeyMacros(seed string) string {
	return expandMacro(seed, weaponKeyMacro, func([]string) string { return weaponKeyValues() })
}
