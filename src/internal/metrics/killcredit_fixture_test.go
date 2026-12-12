package metrics

import (
	"database/sql"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/analytics"
	"github.com/ChristianWSmith/spectra/internal/models"
)

// seedKillCreditAll writes kill_credit for every match of db that has a kill
// event, the way ingest does after the events: the rule is analytics.KillCredit,
// run over each match's live events (post_match = 0) and its round sides
// (round_player_sides). A fixture that inserts kill events by raw SQL calls it
// after the inserts, so the kill, team kill, death and assist metrics read the
// stored credit they would read in a real match.
func seedKillCreditAll(t *testing.T, db *sql.DB) {
	t.Helper()
	rows, err := db.Query(`SELECT DISTINCT match_id FROM events WHERE kind = 'kill' ORDER BY match_id`)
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
	for _, id := range ids {
		seedKillCredit(t, db, id)
	}
}

// seedKillCredit replaces one match's kill_credit rows (see seedKillCreditAll).
func seedKillCredit(t *testing.T, db *sql.DB, matchID int64) {
	t.Helper()
	erows, err := db.Query(`SELECT seq, tick, round, kind, attacker, victim, assister, weapon, headshot, assisted_flash
		FROM events WHERE match_id = ? AND post_match = 0 ORDER BY seq`, matchID)
	if err != nil {
		t.Fatalf("seedKillCredit events: %v", err)
	}
	var events []models.Event
	for erows.Next() {
		var e models.Event
		var headshot, flash int
		if err := erows.Scan(&e.Seq, &e.Tick, &e.Round, &e.Kind, &e.Attacker, &e.Victim, &e.Assister,
			&e.Weapon, &headshot, &flash); err != nil {
			t.Fatalf("seedKillCredit scan event: %v", err)
		}
		e.Headshot, e.AssistedFlash = headshot != 0, flash != 0
		events = append(events, e)
	}
	if err := erows.Close(); err != nil {
		t.Fatalf("seedKillCredit close events: %v", err)
	}
	srows, err := db.Query(`SELECT round, steam_id, side FROM round_player_sides WHERE match_id = ?`, matchID)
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
	if _, err := db.Exec(`DELETE FROM kill_credit WHERE match_id = ?`, matchID); err != nil {
		t.Fatalf("seedKillCredit clear: %v", err)
	}
	for _, r := range analytics.KillCredit(events, sides) {
		if _, err := db.Exec(`INSERT INTO kill_credit (match_id, seq, counts_as_kill, team_kill, counts_as_death, is_leaver_self_kill, assist_kind)
			VALUES (?, ?, ?, ?, ?, ?, ?)`, matchID, r.Seq, b2i(r.CountsAsKill), b2i(r.TeamKill),
			b2i(r.CountsAsDeath), b2i(r.IsLeaverSelfKill), string(r.AssistKind)); err != nil {
			t.Fatalf("seedKillCredit insert seq %d: %v", r.Seq, err)
		}
	}
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}
