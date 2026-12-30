package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/writeback"
)

// This file is the utility library's pins (utility_pins, schema.sql). A pin is one grenade throw
// the owner kept. The row is a SNAPSHOT taken at pin time from the grenade_throw event (kind,
// thrower, map, round, tick, throw zone, origin and facing), so it reads the same after the match
// is deleted. The detonation's damage, blind and affected players are joined live from
// utility_events while the match exists (ListUtilityPins).
//
// Validation triple: a pin is keyed by (match_id, throw_seq) and records (throw_tick, thrower,
// kind). PinUtility refuses a caller whose triple no longer matches the stored event (a stale list
// read after a reprocess), and ListUtilityPins reports a pin whose event now carries a different
// triple as stale, so the view never joins a detonation to the wrong throw.

// utilityPinPayload is the pin op's payload: the snapshot the admission read from the throw event.
// The apply only inserts it, so the journal record alone rebuilds the row.
type utilityPinPayload struct {
	MatchID     int64
	ThrowSeq    int64
	ThrowTick   int
	Thrower     string
	ThrowerName string
	Kind        string
	Map         string
	Round       int
	Zone        string
	PosJSON     string
	AngJSON     string
	EyeZ        *float64
	PinnedAt    time.Time
}

// utilityUnpinPayload is the unpin op's payload: the pin's key.
type utilityUnpinPayload struct {
	MatchID  int64
	ThrowSeq int64
}

// utilityKindOfWeapon maps a grenade_throw weapon name to the utility kind the throw log uses
// (utility_events.kind). It is models.UtilityWeaponKind, the one weapon-to-kind table: Molotov and
// Incendiary Grenade both map to "molotov" (the fire pair the heatmap and the throw log name), and
// any other weapon is not a utility throw and maps to "".
func utilityKindOfWeapon(weapon string) string {
	return models.UtilityWeaponKind(weapon)
}

// utilityThrowDetail is the throw contract's position, facing and eye height, read from
// grenade_throw detail_json. EyeZ is nil when the demo recorded no eye height for the throw.
type utilityThrowDetail struct {
	Pos  []float64 `json:"pos"`
	Ang  []float64 `json:"ang"`
	EyeZ *float64  `json:"eyeZ"`
}

// utilityThrow is the grenade_throw event a pin snapshots (ok false when the match has no such row).
type utilityThrow struct {
	Tick     int
	Attacker string
	Name     string
	Weapon   string
	Round    int
	Detail   string
}

// utilityThrowRow reads one grenade_throw event by its key through q.
func utilityThrowRow(q rowQuerier, matchID, seq int64) (utilityThrow, bool, error) {
	var t utilityThrow
	err := q.QueryRow(`SELECT e.tick, e.attacker, COALESCE((SELECT p.name FROM players p
		WHERE p.match_id = e.match_id AND p.steam_id = e.attacker), ''), e.weapon, e.round, COALESCE(e.detail_json, '')
		FROM events e WHERE e.match_id = ? AND e.seq = ? AND e.kind = ?`, matchID, seq, models.EventGrenadeThrow).
		Scan(&t.Tick, &t.Attacker, &t.Name, &t.Weapon, &t.Round, &t.Detail)
	switch {
	case err == nil:
		return t, true, nil
	case errors.Is(err, sql.ErrNoRows):
		return utilityThrow{}, false, nil
	default:
		return utilityThrow{}, false, fmt.Errorf("couldn't read the throw: %w", err)
	}
}

// utilityPinFree refuses a throw that is already pinned (the pre-enqueue run of UNIQUE(match_id, throw_seq)).
func utilityPinFree(q rowQuerier, matchID, seq int64) error {
	var hit int
	err := q.QueryRow(`SELECT 1 FROM utility_pins WHERE match_id = ? AND throw_seq = ?`, matchID, seq).Scan(&hit)
	switch {
	case err == nil:
		return errors.New("this throw is already pinned")
	case errors.Is(err, sql.ErrNoRows):
		return nil
	default:
		return fmt.Errorf("couldn't pin the throw: %w", err)
	}
}

// utilityThrowSeq resolves a listed throw's events.seq from its triple: the first grenade_throw
// of that tick, thrower and utility kind. A throw the match no longer has resolves to ok false.
func utilityThrowSeq(q rowQuerier, matchID int64, throwTick int, thrower, kind string) (int64, bool, error) {
	rows, err := q.Query(`SELECT seq, weapon FROM events WHERE match_id = ? AND kind = ? AND tick = ? AND attacker = ?
		ORDER BY seq`, matchID, models.EventGrenadeThrow, throwTick, thrower)
	if err != nil {
		return 0, false, fmt.Errorf("couldn't find the throw: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var seq int64
		var weapon string
		if err := rows.Scan(&seq, &weapon); err != nil {
			return 0, false, fmt.Errorf("couldn't find the throw: %w", err)
		}
		if utilityKindOfWeapon(weapon) == kind {
			return seq, true, nil
		}
	}
	if err := rows.Err(); err != nil {
		return 0, false, fmt.Errorf("couldn't find the throw: %w", err)
	}
	return 0, false, nil
}

// PinUtility pins one grenade throw, named by the triple the view listed it with (the match, the
// throw's tick, thrower and utility kind); the throw's events.seq is resolved here. A triple that
// no longer names a throw is refused as stale, and a throw already pinned is refused as a
// duplicate. The snapshot is read inside the admission, so the payload the journal records is the
// one the refusal checked.
func (s *Store) PinUtility(matchID int64, throwTick int, thrower, kind string) error {
	return s.admit(admitLocks([]string{"utility_pins"}, "events", "utility_events", "event_zones", "matches", "utility_pins"), func() (writeback.Op, error) {
		q := fencedReads{s}
		throwSeq, found, err := utilityThrowSeq(q, matchID, throwTick, thrower, kind)
		if err != nil {
			return writeback.Op{}, err
		}
		if !found {
			return writeback.Op{}, errors.New("that throw changed since the list was read: reload the utility library")
		}
		if err := utilityPinFree(q, matchID, throwSeq); err != nil {
			return writeback.Op{}, err
		}
		t, ok, err := utilityThrowRow(q, matchID, throwSeq)
		if err != nil {
			return writeback.Op{}, err
		}
		if !ok {
			return writeback.Op{}, errors.New("that throw is no longer in the match")
		}
		if t.Tick != throwTick || t.Attacker != thrower || utilityKindOfWeapon(t.Weapon) != kind {
			return writeback.Op{}, errors.New("that throw changed since the list was read: reload the utility library")
		}
		var mapName string
		if err := q.QueryRow(`SELECT map FROM matches WHERE id = ?`, matchID).Scan(&mapName); err != nil {
			return writeback.Op{}, fmt.Errorf("couldn't pin the throw: %w", err)
		}
		// The throw's zone is the utility-side linkage (zonelinks writes it on the utility_events
		// seq, src 'utility'); the events-side rows never carry a throw. An unpaired throw has no
		// utility row, so its zone is the honest unknown ("" in the snapshot).
		var zone sql.NullString
		err = q.QueryRow(`SELECT tz.zone FROM utility_events u
			JOIN event_zones tz ON tz.match_id = u.match_id AND tz.src = 'utility' AND tz.seq = u.seq AND tz.role = 'throw'
			WHERE u.match_id = ? AND u.seq = (
				SELECT MIN(u2.seq) FROM utility_events u2
				WHERE u2.match_id = ? AND u2.throw_tick = ? AND u2.thrower = ? AND u2.kind = ?)`,
			matchID, matchID, t.Tick, t.Attacker, kind).Scan(&zone)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return writeback.Op{}, fmt.Errorf("couldn't pin the throw: %w", err)
		}
		var d utilityThrowDetail
		if t.Detail != "" {
			if err := json.Unmarshal([]byte(t.Detail), &d); err != nil {
				d = utilityThrowDetail{}
			}
		}
		p := &utilityPinPayload{
			MatchID:     matchID,
			ThrowSeq:    throwSeq,
			ThrowTick:   t.Tick,
			Thrower:     scrub(t.Attacker),
			ThrowerName: scrub(t.Name),
			Kind:        kind,
			Map:         scrub(mapName),
			Round:       t.Round,
			Zone:        scrub(zone.String),
			PosJSON:     jsonOrEmpty(d.Pos),
			AngJSON:     jsonOrEmpty(d.Ang),
			EyeZ:        d.EyeZ,
			PinnedAt:    time.Now(),
		}
		return writeback.Durable("pin-utility", "couldn't pin the throw", "",
			[]string{"utility_pins"}, p, applyPinUtility), nil
	})
}

// jsonOrEmpty encodes a short numeric array, or "" when it is absent.
func jsonOrEmpty(v []float64) string {
	if len(v) == 0 {
		return ""
	}
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return string(b)
}

// applyPinUtility inserts one pin through the op's own transaction. The duplicate is refused in
// the admission; the UNIQUE backstop commits nothing rather than failing a Durable op.
func applyPinUtility(tx *sql.Tx, p *utilityPinPayload) error {
	if _, err := tx.Exec(`INSERT INTO utility_pins (match_id, throw_seq, throw_tick, thrower, thrower_name,
		kind, map, round, zone, pos_json, ang_json, eye_z, pinned_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.MatchID, p.ThrowSeq, p.ThrowTick, p.Thrower, p.ThrowerName, p.Kind, p.Map, p.Round, p.Zone,
		p.PosJSON, p.AngJSON, p.EyeZ, p.PinnedAt); err != nil {
		if isUniqueErr(err) {
			return nil
		}
		return fmt.Errorf("couldn't pin the throw: %w", err)
	}
	return nil
}

// UnpinUtility removes the pin of the throw named by its triple (see PinUtility). A throw that is
// not pinned is refused (ErrNotFound) in the admission.
func (s *Store) UnpinUtility(matchID int64, throwTick int, thrower, kind string) error {
	return s.admit(admitLocks([]string{"utility_pins"}, "utility_pins"), func() (writeback.Op, error) {
		var throwSeq int64
		err := fencedReads{s}.QueryRow(`SELECT throw_seq FROM utility_pins
			WHERE match_id = ? AND throw_tick = ? AND thrower = ? AND kind = ?`,
			matchID, throwTick, thrower, kind).Scan(&throwSeq)
		if errors.Is(err, sql.ErrNoRows) {
			return writeback.Op{}, ErrNotFound
		}
		if err != nil {
			return writeback.Op{}, fmt.Errorf("couldn't unpin the throw: %w", err)
		}
		p := &utilityUnpinPayload{MatchID: matchID, ThrowSeq: throwSeq}
		return writeback.Durable("unpin-utility", "couldn't unpin the throw", "",
			[]string{"utility_pins"}, p, applyUnpinUtility), nil
	})
}

// applyUnpinUtility deletes one pin through the op's own transaction.
func applyUnpinUtility(tx *sql.Tx, p *utilityUnpinPayload) error {
	if _, err := tx.Exec(`DELETE FROM utility_pins WHERE match_id = ? AND throw_seq = ?`, p.MatchID, p.ThrowSeq); err != nil {
		return fmt.Errorf("couldn't unpin the throw: %w", err)
	}
	return nil
}

// ListUtilityPins returns the pins of one utility kind ("" = every kind), newest pin first. Each
// row carries its snapshot; the detonation's damage, blind and affected players are joined live
// from utility_events when the match exists and the pin's triple still matches the event. State
// is "current" (the throw still reads as pinned), "stale" (the throw's event changed after a
// reprocess) or "missing" (the match was deleted; the pin stays, its live values read as dashes).
func (s *Store) ListUtilityPins(kind string) ([]models.UtilityPinRow, error) {
	// A decoy's detonation (utility_events.tick) is the explosion; its "detonation" in the library
	// is the moment it came to rest, the decoy_activated row for the same thrower and round at or
	// after the throw (the nearest one). No such row keeps the explosion tick.
	q := `SELECT p.match_id, p.throw_seq, p.throw_tick, p.thrower, p.thrower_name, p.kind, p.map, p.round,
		COALESCE(tz.zone, p.zone), p.pos_json, p.ang_json, p.eye_z, p.pinned_at,
		m.id IS NOT NULL, ev.tick, ev.attacker, ev.weapon,
		u.damage, u.flash_ms, u.affected,
		COALESCE(CASE WHEN p.kind = 'decoy' THEN (
			SELECT MIN(d.tick) FROM events d
			WHERE d.match_id = p.match_id AND d.kind = ? AND d.round = p.round AND d.attacker = p.thrower AND d.tick >= p.throw_tick
		) END, u.tick),
		COALESCE(ct.name, ''), COALESCE(t.name, ''), m.score_ct, m.score_t,
		COALESCE(` + throwDetailMergedOf("ev") + `, ''), COALESCE(dz.zone, ''), u.tick
	FROM utility_pins p
	LEFT JOIN matches m ON m.id = p.match_id` + matchTeamsJoin + `
	LEFT JOIN events ev ON ev.match_id = p.match_id AND ev.seq = p.throw_seq AND ev.kind = ?
	LEFT JOIN throw_facts f ON f.match_id = ev.match_id AND f.seq = ev.seq
	LEFT JOIN utility_events u ON u.match_id = p.match_id AND u.seq = (
		SELECT MIN(u2.seq) FROM utility_events u2
		WHERE u2.match_id = p.match_id AND u2.throw_tick = p.throw_tick AND u2.thrower = p.thrower AND u2.kind = p.kind)
	LEFT JOIN event_zones tz ON tz.match_id = p.match_id AND tz.src = 'utility' AND tz.seq = u.seq AND tz.role = 'throw'
	LEFT JOIN event_zones dz ON dz.match_id = p.match_id AND dz.src = 'utility' AND dz.seq = u.seq AND dz.role = 'det'`
	kinds, err := utilityKindGroup(kind)
	if err != nil {
		return nil, err
	}
	args := []any{models.EventDecoyActivated, models.EventGrenadeThrow}
	if len(kinds) > 0 {
		marks := make([]string, len(kinds))
		for i, k := range kinds {
			marks[i] = "?"
			args = append(args, k)
		}
		q += ` WHERE p.kind IN (` + strings.Join(marks, ", ") + `)`
	}
	return s.scanUtilityPins(q+` ORDER BY p.pinned_at DESC, p.match_id DESC, p.throw_seq DESC`, args)
}

// utilityKindGroup expands a view's kind tab into the utility kinds it lists: "fire" is the
// molotov and incendiary pair, the other four are one kind each, and "" is every kind (nil). An
// unknown tab is refused.
func utilityKindGroup(group string) ([]string, error) {
	switch group {
	case "":
		return nil, nil
	case "fire":
		return []string{"molotov", "incendiary"}, nil
	case "flash", "smoke", "he", "decoy":
		return []string{group}, nil
	}
	return nil, fmt.Errorf("unknown utility kind %q", group)
}

func (s *Store) scanUtilityPins(stmt string, args []any) ([]models.UtilityPinRow, error) {
	rows, err := s.query(stmt, args...)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the utility library: %w", err)
	}
	defer rows.Close()
	out := []models.UtilityPinRow{}
	for rows.Next() {
		var (
			r                    models.UtilityPinRow
			posJSON, angJSON     string
			eyeZ                 sql.NullFloat64
			pinnedAt             time.Time
			matchOK              bool
			evTick               sql.NullInt64
			evAttacker, evWeapon sql.NullString
			damage, flashMs      sql.NullInt64
			affected             sql.NullString
			detTick              sql.NullInt64
			detZone              sql.NullString
			explodeTick          sql.NullInt64
			ctName, tName        sql.NullString
			scoreCT, scoreT      sql.NullInt64
		)
		if err := rows.Scan(&r.MatchID, &r.ThrowSeq, &r.ThrowTick, &r.Thrower, &r.ThrowerName, &r.Kind, &r.Map,
			&r.Round, &r.Zone, &posJSON, &angJSON, &eyeZ, &pinnedAt, &matchOK, &evTick, &evAttacker, &evWeapon,
			&damage, &flashMs, &affected, &detTick, &ctName, &tName, &scoreCT, &scoreT, &r.Detail, &detZone, &explodeTick); err != nil {
			return nil, fmt.Errorf("couldn't load the utility library: %w", err)
		}
		r.PinnedAt = pinnedAt
		r.CtName, r.TName = ctName.String, tName.String
		r.ScoreCt, r.ScoreT = int(scoreCT.Int64), int(scoreT.Int64)
		r.Pos = parseFloats(posJSON)
		r.Ang = parseFloats(angJSON)
		if eyeZ.Valid {
			e := eyeZ.Float64
			r.EyeZ = &e
		}
		switch {
		case !matchOK:
			r.State = models.UtilityPinMissing
		case !evTick.Valid || int(evTick.Int64) != r.ThrowTick || evAttacker.String != r.Thrower ||
			utilityKindOfWeapon(evWeapon.String) != r.Kind:
			r.State = models.UtilityPinStale
		default:
			r.State = models.UtilityPinCurrent
		}
		if matchOK && r.State == models.UtilityPinCurrent && damage.Valid {
			d, f, a := int(damage.Int64), int(flashMs.Int64), affected.String
			r.Damage, r.FlashMs, r.Affected = &d, &f, &a
			if detTick.Valid {
				dt := int(detTick.Int64)
				r.DetTick = &dt
			}
			// A decoy's DetTick is its rest; its explosion (the utility event's own tick) rides
			// separately so the popup's window ends on the blast, not the landing.
			if r.Kind == "decoy" && explodeTick.Valid {
				et := int(explodeTick.Int64)
				r.DecoyDetTick = &et
			}
			r.DetZone = detZone.String
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't load the utility library: %w", err)
	}
	return out, nil
}

// parseFloats reads a stored numeric JSON array; "" or invalid JSON reads as absent (nil).
func parseFloats(s string) []float64 {
	if s == "" {
		return nil
	}
	var v []float64
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		return nil
	}
	return v
}
