package store

import (
	"database/sql"
	"fmt"
	"sort"
	"strings"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// encounterTables are the three tables ReplaceEncounterWindowsTx rewrites: the
// ones its deletes and inserts touch, and the ones its mark covers.
var encounterTables = []string{"encounter_window_samples", "encounters", "encounter_windows"}

// EncounterBuildDerivation is the derivation name of the encounter build rule:
// the stamp WriteDerivation writes beside the three tables, and the tables'
// producer in tableClasses. analytics registers it with its fingerprint.
const EncounterBuildDerivation = "EncounterBuild"

// ReplaceEncounterWindowsTx replaces a match's encounter windows, their samples
// and their encounters inside the caller's transaction. It is the write half
// of the EncounterBuild derivation: analytics runs it through WriteDerivation,
// so the stamp commits with the rows. Derived data: a re-run replaces it all.
//
// The writer marks the tables it rewrites itself (one markTableWriteBehind per
// table), so the encounter-reading metrics (the match_aim_*/career_aim_*
// family) go behind with the write, whoever calls it.
func ReplaceEncounterWindowsTx(tx *sql.Tx, matchID int64, wins []models.EncounterWindow) error {
	for _, t := range encounterTables {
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
		p1_pitch, p2_pitch, p1_yaw, p2_yaw, smoked)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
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
				sm.P1Pitch, sm.P2Pitch, sm.P1Yaw, sm.P2Yaw, b2i(sm.Smoked)); err != nil {
				return fmt.Errorf("saving encounter samples: %w", err)
			}
		}
		for _, e := range w.Encounters {
			if _, err := encStmt.Exec(matchID, wid, w.Round, e.Shooter, e.Enemy, e.StartTick, e.EndTick, e.SeedTick); err != nil {
				return fmt.Errorf("saving encounters: %w", err)
			}
		}
	}
	for _, t := range encounterTables {
		if err := markTableWriteBehind(tx, matchID, t); err != nil {
			return fmt.Errorf("saving encounters: %w", err)
		}
	}
	return nil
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

// EnemyVisibilityRange is a span of ticks in one round during which SteamID is
// inside at least one encounter window with any enemy. Ranges are inclusive and
// merged: overlapping or touching spans (adjacent integer ticks) become one.
type EnemyVisibilityRange struct {
	SteamID   string `json:"steam_id"`
	Round     int    `json:"round"`
	StartTick int    `json:"start_tick"`
	EndTick   int    `json:"end_tick"`
}

// ListEnemyVisibility returns, per player of a match, the merged ranges during
// which that player is inside a window with any enemy. round <= 0 lists every
// round. Ordered by steam id, round, then start tick.
func (s *Store) ListEnemyVisibility(matchID int64, round int) ([]EnemyVisibilityRange, error) {
	q := `SELECT p1, p2, round, start_tick, end_tick FROM encounter_windows WHERE match_id = ?`
	args := []any{matchID}
	if round > 0 {
		q += ` AND round = ?`
		args = append(args, round)
	}
	rows, err := s.rdb().Query(q, args...)
	if err != nil {
		return nil, fmt.Errorf("listing enemy visibility: %w", err)
	}
	defer rows.Close()
	type key struct {
		steam string
		round int
	}
	raw := map[key][]EnemyVisibilityRange{}
	for rows.Next() {
		var p1, p2 string
		var rnd, start, end int
		if err := rows.Scan(&p1, &p2, &rnd, &start, &end); err != nil {
			return nil, fmt.Errorf("listing enemy visibility: %w", err)
		}
		raw[key{p1, rnd}] = append(raw[key{p1, rnd}], EnemyVisibilityRange{SteamID: p1, Round: rnd, StartTick: start, EndTick: end})
		raw[key{p2, rnd}] = append(raw[key{p2, rnd}], EnemyVisibilityRange{SteamID: p2, Round: rnd, StartTick: start, EndTick: end})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("listing enemy visibility: %w", err)
	}
	var out []EnemyVisibilityRange
	for _, rs := range raw {
		out = append(out, mergeVisibility(rs)...)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.SteamID != b.SteamID {
			return a.SteamID < b.SteamID
		}
		if a.Round != b.Round {
			return a.Round < b.Round
		}
		return a.StartTick < b.StartTick
	})
	return out, nil
}

// mergeVisibility merges the ranges of one player in one round. Input order is
// irrelevant; a range starting at most one tick after the running end joins it.
func mergeVisibility(rs []EnemyVisibilityRange) []EnemyVisibilityRange {
	if len(rs) == 0 {
		return nil
	}
	sort.Slice(rs, func(i, j int) bool { return rs[i].StartTick < rs[j].StartTick })
	out := []EnemyVisibilityRange{rs[0]}
	for _, r := range rs[1:] {
		last := &out[len(out)-1]
		if r.StartTick <= last.EndTick+1 {
			if r.EndTick > last.EndTick {
				last.EndTick = r.EndTick
			}
			continue
		}
		out = append(out, r)
	}
	return out
}

// SmokeGenericEvents returns a match's smoke lifecycle game events (the
// detonation and expiry rows the smoke volumes pair), in stored row order.
// The encounter build reads them; no other row of generic_events is needed.
func (s *Store) SmokeGenericEvents(matchID int64, names ...string) ([]models.GenericEvent, error) {
	if len(names) == 0 {
		return nil, nil
	}
	marks := make([]string, len(names))
	args := make([]any, 0, len(names)+1)
	args = append(args, matchID)
	for i, n := range names {
		marks[i] = "?"
		args = append(args, n)
	}
	rows, err := s.rdb().Query(`SELECT rowid, name, tick, round, payload_json FROM generic_events
		WHERE match_id = ? AND name IN (`+strings.Join(marks, ",")+`) ORDER BY rowid`, args...)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the smoke events: %w", err)
	}
	defer rows.Close()
	var out []models.GenericEvent
	for rows.Next() {
		g := models.GenericEvent{MatchID: matchID}
		if err := rows.Scan(&g.RowID, &g.Name, &g.Tick, &g.Round, &g.PayloadJSON); err != nil {
			return nil, fmt.Errorf("couldn't load the smoke events: %w", err)
		}
		out = append(out, g)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't load the smoke events: %w", err)
	}
	return out, nil
}
