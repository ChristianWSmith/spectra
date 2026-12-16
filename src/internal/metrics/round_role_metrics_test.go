package metrics

import (
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/store"
)

// Round role (favourite, underdog, even) fixture: one match, nine rounds. The subject P and
// its mate Q hold the same side in each round; the opponent O holds the other side (t in
// rounds 1-8, ct in round 9). Each round is ct-side unless stated:
//
//	round  P class  opp class  winner  role       P won
//	1      full     pistol     ct      favorite   yes
//	2      eco      full       t       underdog   no
//	3      force    force      ct      even       yes
//	4      full     eco        t       favorite   no
//	5      hero     force      ct      underdog   yes
//	6      full     full       ''      none       -
//	7      ''       full       t       none       -
//	8      eco      eco        t       even       no
//	9      full     pistol     t       favorite   yes (P on t)
//
// So P's favourite rounds are 1, 4, 9 (2 won), underdog 2, 5 (1 won), even 3, 8 (1 won).
// Round 6 has no winner and round 7 an unknown class, so neither is in any role. The
// player with no rows in the match has no role row.
const (
	roleSubject = "76561198000000031"
	roleMate    = "76561198000000032"
	roleOpp     = "76561198000000033"
	roleNone    = "76561198000000034"
)

func roleStore(t *testing.T) *store.Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), "role.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() {
		_ = st.CloseRO()
		_ = st.Close()
	})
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
	exec(`INSERT INTO matches (id, path, sha256, size, map, status, side_switches) VALUES (1, 'role1.dem', 'role-sha-1', 1024, 'de_a', 'ready', 0)`)
	type rf struct {
		pClass, oClass, winner string
		pSide, oSide           string
	}
	rounds := []rf{
		{"full", "pistol", "ct", "ct", "t"},
		{"eco", "full", "t", "ct", "t"},
		{"force", "force", "ct", "ct", "t"},
		{"full", "eco", "t", "ct", "t"},
		{"hero", "force", "ct", "ct", "t"},
		{"full", "full", "", "ct", "t"},
		{"", "full", "t", "ct", "t"},
		{"eco", "eco", "t", "ct", "t"},
		{"full", "pistol", "t", "t", "ct"},
	}
	for i, f := range rounds {
		r := i + 1
		exec(`INSERT INTO rounds (match_id, number, winner) VALUES (1, ?, ?)`, r, f.winner)
		exec(`INSERT INTO round_side_classes (match_id, round, side, class, why, team) VALUES (1, ?, ?, ?, '', '')`, r, f.pSide, f.pClass)
		exec(`INSERT INTO round_side_classes (match_id, round, side, class, why, team) VALUES (1, ?, ?, ?, '', '')`, r, f.oSide, f.oClass)
		for _, who := range []string{roleSubject, roleMate} {
			exec(`INSERT INTO round_player_sides (match_id, round, steam_id, side) VALUES (1, ?, ?, ?)`, r, who, f.pSide)
		}
		exec(`INSERT INTO round_player_sides (match_id, round, steam_id, side) VALUES (1, ?, ?, ?)`, r, roleOpp, f.oSide)
	}
	exec(fixtureVerdictSQL)
	if err := tx.Commit(); err != nil {
		t.Fatalf("seed commit: %v", err)
	}
	return st
}

// TestRoleWinRates pins the profile favourite, underdog and even win rates and round counts on
// roleStore: a ratio of round sums per role, with no row for a role the player never held.
func TestRoleWinRates(t *testing.T) {
	st := roleStore(t)
	for _, who := range []string{roleSubject, roleMate} {
		wantTeamValues(t, "career_role_win_rate", rateRun(t, st, "career_role_win_rate", who), map[string]*float64{
			"favorite": fp(2.0 / 3), "underdog": fp(1.0 / 2), "even": fp(1.0 / 2)})
		wantTeamValues(t, "career_role_rounds", rateRun(t, st, "career_role_rounds", who), map[string]*float64{
			"favorite": fp(3), "underdog": fp(2), "even": fp(2)})
	}
	wantTeamValues(t, "career_role_win_rate", rateRun(t, st, "career_role_win_rate", roleNone), map[string]*float64{})
	wantTeamValues(t, "career_role_rounds", rateRun(t, st, "career_role_rounds", roleNone), map[string]*float64{})
}
