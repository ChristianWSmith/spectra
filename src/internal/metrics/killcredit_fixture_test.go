package metrics

import (
	"database/sql"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/analytics"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/thresholds"
)

// seedKillCreditAll writes kill_credit and damage_credit for every match of db
// that has a kill or damage event, the way ingest does after the events: the rule is analytics.KillCredit,
// run over each match's live events (post_match = 0) and its round sides
// (round_player_sides). A fixture that inserts kill events by raw SQL calls it
// after the inserts, so the kill, team kill, death and assist metrics read the
// stored credit they would read in a real match.
//
// The whole seed runs in ONE transaction (the metrics.LoadSeed pattern): these
// rows are inserted through the fixture's own ad-hoc connection, which carries
// no synchronous pragma, so an autocommit INSERT per row costs one full WAL
// fsync apiece (~100-200 ms on this disk) — the same hang LoadSeed's comment
// documents, which measured 4m5s of a 4m9s seed here. One transaction, one
// sync, and the corpus stays all-or-nothing: a partial corpus is worse than
// none.
func seedKillCreditAll(t *testing.T, db *sql.DB) {
	t.Helper()
	rows, err := db.Query(`SELECT DISTINCT match_id FROM events WHERE kind IN ('kill', 'damage') ORDER BY match_id`)
	if err != nil {
		t.Fatalf("seedKillCredit matches: %v", err)
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			t.Fatalf("seedKillCredit scan match: %v", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Close(); err != nil {
		t.Fatalf("seedKillCredit close matches: %v", err)
	}
	tx, err := db.Begin()
	if err != nil {
		t.Fatalf("seedKillCredit begin: %v", err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, id := range ids {
		seedKillCredit(t, tx, id)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("seedKillCredit commit: %v", err)
	}
}

// seedKillCredit replaces one match's kill_credit rows (see seedKillCreditAll).
// It runs inside the seed transaction, so it reads and writes through it.
func seedKillCredit(t *testing.T, tx *sql.Tx, matchID int64) {
	t.Helper()
	erows, err := tx.Query(`SELECT seq, tick, round, kind, attacker, victim, assister, weapon, headshot, assisted_flash, dmg, victim_health
		FROM events WHERE match_id = ? AND post_match = 0 ORDER BY seq`, matchID)
	if err != nil {
		t.Fatalf("seedKillCredit events: %v", err)
	}
	var events []models.Event
	for erows.Next() {
		var e models.Event
		var headshot, flash int
		if err := erows.Scan(&e.Seq, &e.Tick, &e.Round, &e.Kind, &e.Attacker, &e.Victim, &e.Assister,
			&e.Weapon, &headshot, &flash, &e.Dmg, &e.VictimHealth); err != nil {
			t.Fatalf("seedKillCredit scan event: %v", err)
		}
		e.Headshot, e.AssistedFlash = headshot != 0, flash != 0
		events = append(events, e)
	}
	if err := erows.Close(); err != nil {
		t.Fatalf("seedKillCredit close events: %v", err)
	}
	srows, err := tx.Query(`SELECT round, steam_id, side FROM round_player_sides WHERE match_id = ?`, matchID)
	if err != nil {
		t.Fatalf("seedKillCredit sides: %v", err)
	}
	sides := map[int]map[string]string{}
	for srows.Next() {
		var round int
		var steam, side string
		if err := srows.Scan(&round, &steam, &side); err != nil {
			t.Fatalf("seedKillCredit scan side: %v", err)
		}
		if sides[round] == nil {
			sides[round] = map[string]string{}
		}
		sides[round][steam] = side
	}
	if err := srows.Close(); err != nil {
		t.Fatalf("seedKillCredit close sides: %v", err)
	}
	if _, err := tx.Exec(`DELETE FROM kill_credit WHERE match_id = ?`, matchID); err != nil {
		t.Fatalf("seedKillCredit clear: %v", err)
	}
	credits := analytics.KillCredit(events, sides)
	if _, err := tx.Exec(`DELETE FROM damage_credit WHERE match_id = ?`, matchID); err != nil {
		t.Fatalf("seedDamageCredit clear: %v", err)
	}
	for _, r := range analytics.DamageCredit(events, sides, credits) {
		if _, err := tx.Exec(`INSERT INTO damage_credit (match_id, seq, counts, team_damage, self_damage, converted, capped_dmg)
			VALUES (?, ?, ?, ?, ?, ?, ?)`, matchID, r.Seq, b2i(r.Counts), b2i(r.TeamDamage),
			b2i(r.SelfDamage), b2i(r.Converted), r.Capped); err != nil {
			t.Fatalf("seedDamageCredit insert seq %d: %v", r.Seq, err)
		}
	}
	for _, r := range credits {
		if _, err := tx.Exec(`INSERT INTO kill_credit (match_id, seq, counts_as_kill, team_kill, counts_as_death, is_leaver_self_kill, assist_kind)
			VALUES (?, ?, ?, ?, ?, ?, ?)`, matchID, r.Seq, b2i(r.CountsAsKill), b2i(r.TeamKill),
			b2i(r.CountsAsDeath), b2i(r.IsLeaverSelfKill), r.AssistKind); err != nil {
			t.Fatalf("seedKillCredit insert seq %d: %v", r.Seq, err)
		}
	}
	seedClutches(t, tx, matchID, events, sides)
}

// seedClutches replaces one match's clutches rows with analytics.Clutches over
// the same credit, events and sides the kill credit was written from, and the
// match's rounds and players; it also replaces the match's round_alive_counts
// rows with analytics.AliveCounts over the same inputs. The clutch metrics read the stored rows, so a
// fixture that seeds kill credit (seedKillCredit) gets its clutches too. It
// runs inside the seed transaction (see seedKillCreditAll).
func seedClutches(t *testing.T, tx *sql.Tx, matchID int64, events []models.Event, sides map[int]map[string]string) {
	t.Helper()
	rrows, err := tx.Query(`SELECT number, winner, start_tick, win_tick, round_end_tick, freeze_end_tick, equip_ct, equip_t
		FROM rounds WHERE match_id = ? ORDER BY number`, matchID)
	if err != nil {
		t.Fatalf("seedClutches rounds: %v", err)
	}
	var rounds []models.RoundInfo
	for rrows.Next() {
		var r models.RoundInfo
		if err := rrows.Scan(&r.Number, &r.Winner, &r.StartTick, &r.WinTick, &r.RoundEndTick, &r.FreezeEndTick, &r.EquipCT, &r.EquipT); err != nil {
			t.Fatalf("seedClutches scan round: %v", err)
		}
		rounds = append(rounds, r)
	}
	if err := rrows.Close(); err != nil {
		t.Fatalf("seedClutches close rounds: %v", err)
	}
	prows, err := tx.Query(`SELECT steam_id, name, side FROM players WHERE match_id = ?`, matchID)
	if err != nil {
		t.Fatalf("seedClutches players: %v", err)
	}
	var players []models.PlayerRef
	for prows.Next() {
		var p models.PlayerRef
		if err := prows.Scan(&p.SteamID, &p.Name, &p.Side); err != nil {
			t.Fatalf("seedClutches scan player: %v", err)
		}
		players = append(players, p)
	}
	if err := prows.Close(); err != nil {
		t.Fatalf("seedClutches close players: %v", err)
	}
	credits := analytics.KillCredit(events, sides)
	if _, err := tx.Exec(`DELETE FROM clutches WHERE match_id = ?`, matchID); err != nil {
		t.Fatalf("seedClutches clear: %v", err)
	}
	for _, c := range analytics.Clutches(events, credits, sides, rounds, players) {
		if _, err := tx.Exec(`INSERT INTO clutches (match_id, round, steam_id, side, size, start_tick, end_tick, how, won, equip, bomb_state, kill_ticks, name)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, matchID, c.Round, c.SteamID, c.Side, c.Size,
			c.StartTick, c.EndTick, c.How, b2i(c.Won), c.Equip, c.BombState, c.KillTicks, c.Name); err != nil {
			t.Fatalf("seedClutches insert round %d: %v", c.Round, err)
		}
	}
	// The alive counts the XvY metrics read (round_alive_counts), the same rule
	// over the same inputs.
	if _, err := tx.Exec(`DELETE FROM round_alive_counts WHERE match_id = ?`, matchID); err != nil {
		t.Fatalf("seedAliveCounts clear: %v", err)
	}
	for _, a := range analytics.AliveCounts(events, credits, sides, rounds) {
		if _, err := tx.Exec(`INSERT INTO round_alive_counts (match_id, round, tick, seq, side, alive)
			VALUES (?, ?, ?, ?, ?, ?)`, matchID, a.Round, a.Tick, a.Seq, a.Side, a.Alive); err != nil {
			t.Fatalf("seedAliveCounts insert round %d tick %d: %v", a.Round, a.Tick, err)
		}
	}
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// seedAimDerivations writes one match's aim_* tables the way analytics.ComputeContextDeferCareer
// does: AimFacts, then AimRules under the default settings. The aim seeds read
// those tables (aim_hits, aim_shots, ...), so a fixture with weapon_fire and
// damage rows must run this after seedKillCredit.
func seedAimDerivations(t *testing.T, db *sql.DB, matchID int64) {
	t.Helper()
	speeds := map[string]float64{}
	wrows, err := db.Query(`SELECT weapon_key, max_run_speed FROM weapons`)
	if err != nil {
		t.Fatalf("seedAimDerivations weapons: %v", err)
	}
	for wrows.Next() {
		var k string
		var v float64
		if err := wrows.Scan(&k, &v); err != nil {
			t.Fatalf("seedAimDerivations scan weapon: %v", err)
		}
		speeds[k] = v
	}
	if err := wrows.Close(); err != nil {
		t.Fatalf("seedAimDerivations close weapons: %v", err)
	}
	tx, err := db.Begin()
	if err != nil {
		t.Fatalf("seedAimDerivations begin: %v", err)
	}
	defer func() { _ = tx.Rollback() }()
	cfg := analytics.Config{
		WeaponSpeeds:      speeds,
		AimEngageWindowMS: thresholds.AimEngageWindowMS,
		AimShotConeDeg:    thresholds.AimShotConeDeg,
		AimTTKGraceMS:     thresholds.AimTTKKillGraceMS,
		BurstGapMS:        thresholds.BurstGapMS,
		BurstMinShots:     thresholds.BurstMinShots,
	}
	if err := analytics.AimFacts(tx, matchID, cfg); err != nil {
		t.Fatalf("seedAimDerivations AimFacts: %v", err)
	}
	if err := analytics.AimRules(tx, matchID, cfg); err != nil {
		t.Fatalf("seedAimDerivations AimRules: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("seedAimDerivations commit: %v", err)
	}
}
