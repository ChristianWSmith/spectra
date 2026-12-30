package store

import (
	"database/sql"
	"fmt"
	"sort"
)

// This file is the extracted game-settings surface (game_settings, schema.sql): the CS2
// convar values the extraction reads from gamemode_competitive.cfg. They are delivered with
// the equipment prices (ExtractionWrite.GameSettings) and written in the same transaction
// (applyExtraction), so a changed amount is a rule-input change exactly like a changed price.

// GameSettings returns the stored extracted settings, keyed by CS2 convar name. Empty map
// when nothing has been extracted yet (never an estimate).
func (s *Store) GameSettings() (map[string]int, error) {
	return gameSettingsOf(fencedQuerier{s})
}

// gameSettingsOf is GameSettings over the caller's connection (see equipmentPricesOf).
func gameSettingsOf(q queryer) (map[string]int, error) {
	rows, err := q.Query(`SELECT name, value FROM game_settings`)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the game settings: %w", err)
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var name string
		var value int
		if err := rows.Scan(&name, &value); err != nil {
			return nil, fmt.Errorf("couldn't load the game settings: %w", err)
		}
		out[name] = value
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't load the game settings: %w", err)
	}
	return out, nil
}

// writeGameSettingsTx replaces the game_settings rows with settings, in the caller's
// transaction: the set is the whole read, so a value absent from it is removed.
func writeGameSettingsTx(tx *sql.Tx, settings map[string]int) error {
	if _, err := tx.Exec(`DELETE FROM game_settings`); err != nil {
		return fmt.Errorf("couldn't save the game settings: %w", err)
	}
	names := make([]string, 0, len(settings))
	for name := range settings {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if _, err := tx.Exec(
			`INSERT INTO game_settings (name, value) VALUES (?, ?)`, scrub(name), settings[name],
		); err != nil {
			return fmt.Errorf("couldn't save the game settings: %w", err)
		}
	}
	return nil
}

// sameGameSettings reports whether two extracted setting sets hold the same names and values.
func sameGameSettings(a, b map[string]int) bool {
	if len(a) != len(b) {
		return false
	}
	for name, v := range a {
		if w, ok := b[name]; !ok || w != v {
			return false
		}
	}
	return true
}
