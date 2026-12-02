package store

import (
	"fmt"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// SaveEncounterWindows replaces a match's encounter windows, their samples and
// their encounters in one transaction. Derived data: a re-run replaces it all.
func (s *Store) SaveEncounterWindows(matchID int64, wins []models.EncounterWindow) error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("saving encounters: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, t := range []string{"encounter_window_samples", "encounters", "encounter_windows"} {
		if _, err := tx.Exec(`DELETE FROM `+t+` WHERE match_id = ?`, matchID); err != nil {
			return fmt.Errorf("saving encounters: %w", err)
		}
	}
	winStmt, err := tx.Prepare(`INSERT INTO encounter_windows (match_id, round, p1, p2, start_tick, end_tick)
		VALUES (?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return fmt.Errorf("saving encounters: %w", err)
	}
	defer winStmt.Close()
	smpStmt, err := tx.Prepare(`INSERT INTO encounter_window_samples (window_id, match_id, tick,
		p1_eye_x, p1_eye_y, p1_eye_z, p1_world_x, p1_world_y, p1_world_z,
		p2_eye_x, p2_eye_y, p2_eye_z, p2_world_x, p2_world_y, p2_world_z,
		p1_in_air, p1_speed, p1_weapon, p2_in_air, p2_speed, p2_weapon,
		p1_pitch, p2_pitch, p1_yaw, p2_yaw)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return fmt.Errorf("saving encounters: %w", err)
	}
	defer smpStmt.Close()
	encStmt, err := tx.Prepare(`INSERT INTO encounters (match_id, window_id, round, shooter, enemy, start_tick, end_tick, seed_tick)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return fmt.Errorf("saving encounters: %w", err)
	}
	defer encStmt.Close()
	for _, w := range wins {
		res, err := winStmt.Exec(matchID, w.Round, w.P1, w.P2, w.StartTick, w.EndTick)
		if err != nil {
			return fmt.Errorf("saving encounters: %w", err)
		}
		wid, err := res.LastInsertId()
		if err != nil {
			return fmt.Errorf("saving encounters: %w", err)
		}
		for _, sm := range w.Samples {
			if _, err := smpStmt.Exec(wid, matchID, sm.Tick,
				sm.P1Eye[0], sm.P1Eye[1], sm.P1Eye[2], sm.P1World[0], sm.P1World[1], sm.P1World[2],
				sm.P2Eye[0], sm.P2Eye[1], sm.P2Eye[2], sm.P2World[0], sm.P2World[1], sm.P2World[2],
				b2i(sm.P1Air), nullSpeed(sm.P1Speed), nullWeapon(sm.P1Weapon),
				b2i(sm.P2Air), nullSpeed(sm.P2Speed), nullWeapon(sm.P2Weapon),
				sm.P1Pitch, sm.P2Pitch, sm.P1Yaw, sm.P2Yaw); err != nil {
				return fmt.Errorf("saving encounter samples: %w", err)
			}
		}
		for _, e := range w.Encounters {
			if _, err := encStmt.Exec(matchID, wid, w.Round, e.Shooter, e.Enemy, e.StartTick, e.EndTick, e.SeedTick); err != nil {
				return fmt.Errorf("saving encounters: %w", err)
			}
		}
	}
	return tx.Commit()
}

// nullSpeed and nullWeapon store the not-sampled cases as NULL: a speed that
// could not be derived, and a weapon that was not sampled ("").
func nullSpeed(v *float64) any {
	if v == nil {
		return nil
	}
	return *v
}

func nullWeapon(w string) any {
	if w == "" {
		return nil
	}
	return w
}
