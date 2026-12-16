package metrics

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// Known-answer fixture for the team-by-round utility metrics (team_round_util_damage,
// team_round_util_blind_ms, team_round_smokes_thrown). One match (id 1), three rounds, 64 ticks
// per second, side switch after round 2 (side_switches 1 at the half).
//
// Teams: Alpha (A) and Bravo (B), each with one human player, and a bot (Z) on Bravo.
// Rounds 1-2: Alpha on ct, Bravo on t. Round 3 (after the half): Alpha on t, Bravo on ct.
// The team key is the team's FINAL side: Alpha ends on t, Bravo on ct, so the keys are
// Alpha = 't' and Bravo = 'ct' in every round.
//
// Throws (round, thrower, kind, damage, flash_ms):
//
//	1  A  he        30  0
//	1  A  flash      0  2000
//	1  A  smoke      0  0
//	1  B  smoke      0  0
//	1  B  flash      0  1000
//	1  B  flash      0  500
//	2  (no throws: a counted round with zero values on both teams)
//	3  A  flash      0  500      (A is on t now)
//	3  B  molotov   40  0        (B is on ct now)
//	3  B  smoke      0  0
//	3  Z  smoke      0  0        (bot: excluded)
//	3  Z  molotov   99  0        (bot: excluded)
//
// Hand-derived values per (team key, round):
//
//	team_round_util_damage:    t: r1 30, r2 0, r3 0    ct: r1 0, r2 0, r3 40
//	team_round_util_blind_ms:  t: r1 2000, r2 0, r3 500 ct: r1 1500, r2 0, r3 0
//	team_round_smokes_thrown:  t: r1 1, r2 0, r3 0     ct: r1 1, r2 0, r3 1
const (
	tRoundA   = "76561198000000301"
	tRoundB   = "76561198000000302"
	tRoundBot = "76561198000000303"
)

func tRoundBotKey() string {
	return fmt.Sprint(uint64(models.BotKeyPrefix)<<56 | 7)
}

func seedTeamRoundFixture(t *testing.T, path string) {
	t.Helper()
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatalf("open seed conn: %v", err)
	}
	defer func() { _ = db.Close() }()
	// One transaction for the whole seed: this ad-hoc connection carries no
	// synchronous pragma, so an autocommit INSERT per row costs one full WAL
	// fsync apiece — the trap seedKillCreditAll documents
	// (killcredit_fixture_test.go).
	tx, err := db.Begin()
	if err != nil {
		t.Fatalf("seed begin: %v", err)
	}
	defer func() { _ = tx.Rollback() }()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := tx.Exec(q, args...); err != nil {
			t.Fatalf("seed %q: %v", q, err)
		}
	}
	exec(`INSERT INTO matches (id, path, sha256, size, map, status, side_switches, tick_rate) VALUES (1, 'team_round.dem', 'team-round-sha-1', 1024, 'de_test', 'ready', 1, 64)`)
	bot := tRoundBotKey()
	// Final sides: Alpha ends on t, Bravo on ct; the bot plays with Bravo.
	finalSide := map[string]string{tRoundA: "t", tRoundB: "ct", bot: "ct"}
	for who, side := range finalSide {
		isBot := 0
		if who == bot {
			isBot = 1
		}
		exec(`INSERT INTO players (match_id, steam_id, name, is_bot, side) VALUES (1, ?, ?, ?, ?)`, who, who, isBot, side)
	}
	// Per round: the side each team played, and the team key of that side (the final side).
	type sideRow struct{ side, team string }
	for r := 1; r <= 3; r++ {
		exec(`INSERT INTO rounds (match_id, number, winner) VALUES (1, ?, 'ct')`, r)
		var at map[string]string // who -> side this round
		var rows []sideRow
		if r <= 2 {
			at = map[string]string{tRoundA: "ct", tRoundB: "t", bot: "t"}
			rows = []sideRow{{"ct", "t"}, {"t", "ct"}}
		} else {
			at = map[string]string{tRoundA: "t", tRoundB: "ct", bot: "ct"}
			rows = []sideRow{{"ct", "ct"}, {"t", "t"}}
		}
		for _, sr := range rows {
			exec(`INSERT INTO round_side_classes (match_id, round, side, class, team) VALUES (1, ?, ?, 'full', ?)`, r, sr.side, sr.team)
		}
		for who, side := range at {
			exec(`INSERT INTO round_player_sides (match_id, round, steam_id, side) VALUES (1, ?, ?, ?)`, r, who, side)
		}
	}

	seq := 0
	throw := func(round int, thrower, kind string, damage, flashMs int) {
		seq++
		exec(`INSERT INTO utility_events (match_id, seq, tick, throw_tick, round, thrower, thrower_name, kind, damage, flash_ms) VALUES (1, ?, ?, 0, ?, ?, ?, ?, ?, ?)`,
			seq, 1000+seq, round, thrower, thrower, kind, damage, flashMs)
	}
	throw(1, tRoundA, "he", 30, 0)
	throw(1, tRoundA, "flash", 0, 2000)
	throw(1, tRoundA, "smoke", 0, 0)
	throw(1, tRoundB, "smoke", 0, 0)
	throw(1, tRoundB, "flash", 0, 1000)
	throw(1, tRoundB, "flash", 0, 500)
	throw(3, tRoundA, "flash", 0, 500)
	throw(3, tRoundB, "molotov", 40, 0)
	throw(3, tRoundB, "smoke", 0, 0)
	throw(3, bot, "smoke", 0, 0)
	throw(3, bot, "molotov", 99, 0)
	if err := tx.Commit(); err != nil {
		t.Fatalf("seed commit: %v", err)
	}
}

func teamRoundStore(t *testing.T) *store.Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), "team_round.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() {
		_ = st.CloseRO()
		_ = st.Close()
	})
	seedTeamRoundFixture(t, path)
	return st
}

func TestTeamRoundUtilKnownAnswer(t *testing.T) {
	st := teamRoundStore(t)
	cases := []struct {
		name string
		want map[string]any
	}{
		{"team_round_util_damage", map[string]any{
			"t|1": int64(30), "t|2": int64(0), "t|3": int64(0),
			"ct|1": int64(0), "ct|2": int64(0), "ct|3": int64(40),
		}},
		{"team_round_util_blind_ms", map[string]any{
			"t|1": int64(2000), "t|2": int64(0), "t|3": int64(500),
			"ct|1": int64(1500), "ct|2": int64(0), "ct|3": int64(0),
		}},
		{"team_round_smokes_thrown", map[string]any{
			"t|1": int64(1), "t|2": int64(0), "t|3": int64(0),
			"ct|1": int64(1), "ct|2": int64(0), "ct|3": int64(1),
		}},
	}
	for _, c := range cases {
		got := runMatchRoundMetric(t, st, c.name)
		checkMatchRoundValues(t, c.name, got, c.want)
	}
}
