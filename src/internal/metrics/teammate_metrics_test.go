package metrics

import (
	"database/sql"
	"fmt"
	"math"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/store"
)

// DESIGN.md 4.11 and 4.12 fixture. The subject is teamSubject (S). Partners
// and opponents are identified by steam ID; bots carry is_bot = 1.
//
//	match 1, rounds 1-40:  S ct every round.
//	  A (human partner): ct in rounds 1-30 (with), t in 31-40 (without).
//	  B (bot partner):   ct every round.   -> excluded as a partner.
//	  C, D (humans):     t every round.    -> opponents.
//	  Rounds won by ct: 1-20. Rounds won by t: 21-40.
//	match 2, rounds 1-30:  S t every round.
//	  A: t in rounds 1-10 (with), ct in 11-30 (without).
//	  B (bot): t every round.
//	  C, D: ct every round.                -> opponents.
//	  Rounds won by t: 1-15. Rounds won by ct: 16-30.
//	match 3, rounds 1-10:  S ct every round.
//	  A: ct every round (with); E (human): ct every round (with).
//	  B (bot): ct every round.
//	  C: t every round (opponent). Z (bot): t every round (opponent).
//	  D is absent (D has two matches with S, not three).
//	  Rounds won by ct: 1-5. Rounds won by t: 6-10.
//
// Round-level counts for A: with = 30 + 10 + 10 = 50 rounds, S won 20 + 10 + 5
// = 35, so 0.70. Without = 10 + 20 = 30 rounds, S won 0 + 5 = 5, so 1/6.
// Without is round-level: match 1 and match 2 both split between with and
// without, so a whole-match rule would give different numbers.
//
// Kill events (counted kills only; the team kill at match 1 round 8 is not
// counted): S kills C at m1 r1, m1 r2, m1 r3, m2 r1 (4). C kills S at m1 r5,
// m3 r2 (2). S kills D at m1 r4, m1 r6, m2 r2 (3). D kills S at m1 r7, m2 r3
// (2). S kills Z at m3 r1 and Z kills S at m3 r3 (bot opponent, excluded).
const (
	teamSubject = "76561198000000001"
	teamA       = "76561198000000002"
	teamBotB    = "76561198000000011"
	teamC       = "76561198000000003"
	teamD       = "76561198000000004"
	teamE       = "76561198000000005"
	teamBotZ    = "76561198000000012"
)

// teamSideOf is the side a player was on in a round of the fixture ("" =
// not in the match that round).
func teamSideOf(mid, r int, who string) string {
	switch mid {
	case 1:
		switch who {
		case teamSubject, teamBotB:
			return "ct"
		case teamA:
			if r <= 30 {
				return "ct"
			}
			return "t"
		case teamC, teamD:
			return "t"
		}
	case 2:
		switch who {
		case teamSubject, teamBotB:
			return "t"
		case teamA:
			if r <= 10 {
				return "t"
			}
			return "ct"
		case teamC, teamD:
			return "ct"
		}
	case 3:
		switch who {
		case teamSubject, teamA, teamBotB, teamE:
			return "ct"
		case teamC, teamBotZ:
			return "t"
		}
	}
	return ""
}

// teamWinnerOf is the winning side of a round of the fixture.
func teamWinnerOf(mid, r int) string {
	switch mid {
	case 1:
		if r <= 20 {
			return "ct"
		}
		return "t"
	case 2:
		if r <= 15 {
			return "t"
		}
		return "ct"
	default:
		if r <= 5 {
			return "ct"
		}
		return "t"
	}
}

// seedTeamFixture writes the DESIGN 4.11 and 4.12 fixture above.
func seedTeamFixture(t *testing.T, path string) {
	t.Helper()
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatalf("open seed conn: %v", err)
	}
	defer func() { _ = db.Close() }()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatalf("seed %q: %v", q, err)
		}
	}
	rounds := map[int]int{1: 40, 2: 30, 3: 10}
	players := map[int][]string{
		1: {teamSubject, teamA, teamBotB, teamC, teamD},
		2: {teamSubject, teamA, teamBotB, teamC, teamD},
		3: {teamSubject, teamA, teamBotB, teamE, teamC, teamBotZ},
	}
	for mid := 1; mid <= 3; mid++ {
		exec(`INSERT INTO matches (id, path, sha256, size, map, status, side_switches) VALUES (?, ?, ?, 1024, 'de_test', 'ready', 0)`,
			mid, fmt.Sprintf("team%d.dem", mid), fmt.Sprintf("team-sha-%d", mid))
		for _, who := range players[mid] {
			bot := 0
			if who == teamBotB || who == teamBotZ {
				bot = 1
			}
			exec(`INSERT INTO players (match_id, steam_id, name, is_bot, side) VALUES (?, ?, ?, ?, '')`,
				mid, who, who, bot)
		}
		for r := 1; r <= rounds[mid]; r++ {
			exec(`INSERT INTO rounds (match_id, number, winner) VALUES (?, ?, ?)`, mid, r, teamWinnerOf(mid, r))
			for _, who := range players[mid] {
				side := teamSideOf(mid, r, who)
				if side == "" {
					continue
				}
				exec(`INSERT INTO round_player_sides (match_id, round, steam_id, side) VALUES (?, ?, ?, ?)`,
					mid, r, who, side)
			}
		}
	}
	type kill struct {
		mid, round int
		attacker   string
		victim     string
	}
	kills := []kill{
		{1, 1, teamSubject, teamC},
		{1, 2, teamSubject, teamC},
		{1, 3, teamSubject, teamC},
		{2, 1, teamSubject, teamC},
		{1, 5, teamC, teamSubject},
		{3, 2, teamC, teamSubject},
		{1, 4, teamSubject, teamD},
		{1, 6, teamSubject, teamD},
		{2, 2, teamSubject, teamD},
		{1, 7, teamD, teamSubject},
		{2, 3, teamD, teamSubject},
		{1, 8, teamA, teamSubject}, // team kill: not counted
		{3, 1, teamSubject, teamBotZ},
		{3, 3, teamBotZ, teamSubject},
	}
	for i, k := range kills {
		exec(`INSERT INTO events (match_id, seq, tick, round, kind, attacker, victim) VALUES (?, ?, ?, ?, 'kill', ?, ?)`,
			k.mid, i+1, (i+1)*100, k.round, k.attacker, k.victim)
	}
	seedKillCreditAll(t, db)
}

// runTeamSeed runs one seeded builtin's stored expr for teamSubject through the
// raw path, as runZoneSeed does. NULL values are kept as nil so a test can
// assert the dash rows (below threshold).
func runTeamSeed(t *testing.T, st *store.Store, name string) map[string]*float64 {
	t.Helper()
	res, err := st.RunReadOnly(`SELECT run_expr FROM metrics WHERE name = ?`, []any{name}, 5, 5000)
	if err != nil {
		t.Fatalf("read %s expr: %v", name, err)
	}
	if len(res.Rows) != 1 {
		t.Fatalf("%s: %d stored rows, want 1", name, len(res.Rows))
	}
	expr := res.Rows[0][0].(string)
	scope := store.RawScope{SteamID: teamSubject}
	g, gperr, err := GateSQL(expr, rawExists(st), rawSuppliedFor(scope))
	if err != nil {
		t.Fatalf("gate %s: %v", name, err)
	}
	if gperr != nil {
		t.Fatalf("gate %s: %s", name, gperr.Message)
	}
	var args []any
	for _, b := range g.Binds {
		if b == rawBindSteam {
			args = append(args, sql.Named("steam_id", teamSubject))
		}
	}
	out, err := st.QueryMetric(t.Context(), expr, args)
	if err != nil {
		t.Fatalf("run %s: %v", name, err)
	}
	rows, err := rawResultRows(out)
	if err != nil {
		t.Fatalf("result %s: %v", name, err)
	}
	got := map[string]*float64{}
	for _, r := range rows {
		if _, dup := got[r.Dim]; dup {
			t.Fatalf("%s: duplicate dim %q", name, r.Dim)
		}
		got[r.Dim] = r.Value
	}
	return got
}

// wantTeamValues asserts the dims and values of one metric run. A nil want
// entry expects a row whose value is NULL (below threshold).
func wantTeamValues(t *testing.T, name string, got map[string]*float64, want map[string]*float64) {
	t.Helper()
	if len(got) != len(want) {
		t.Errorf("%s: got dims %d, want %d (got %v)", name, len(got), len(want), got)
	}
	for dim, w := range want {
		g, ok := got[dim]
		if !ok {
			t.Errorf("%s: no row for %q", name, dim)
			continue
		}
		switch {
		case w == nil && g != nil:
			t.Errorf("%s[%s] = %v, want NULL", name, dim, *g)
		case w != nil && g == nil:
			t.Errorf("%s[%s] = NULL, want %v", name, dim, *w)
		case w != nil && math.Abs(*g-*w) > 1e-9:
			t.Errorf("%s[%s] = %v, want %v", name, dim, *g, *w)
		}
	}
	for dim := range got {
		if _, ok := want[dim]; !ok {
			t.Errorf("%s: unexpected row for %q", name, dim)
		}
	}
}

func teamFixtureStore(t *testing.T) *store.Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), "team.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() {
		_ = st.CloseRO()
		_ = st.Close()
	})
	seedTeamFixture(t, path)
	return st
}

func fp(v float64) *float64 { return &v }

// Partner A: 35/50 with. Partner E: subject and E share the ct side in match 3
// rounds 1-10 only, so E has 10 with-rounds; ct wins rounds 1-5, so 5/10 = 0.5.
// B (bot) has no row.
func TestTeammateWinRateWithTeammate(t *testing.T) {
	st := teamFixtureStore(t)
	wantTeamValues(t, "career_teammate_win_with", runTeamSeed(t, st, "career_teammate_win_with"), map[string]*float64{
		teamA: fp(35.0 / 50.0),
		teamE: fp(5.0 / 10.0),
	})
}

// Without A: 5/30 (round-level: match 1 rounds 31-40 and match 2 rounds 11-30).
// Without E: the subject's 80 rounds won 40 (match 1: 20, match 2: 15, match 3:
// 5); with E the subject won 5 of 10, so without E it won 35 of 70 = 0.5.
func TestTeammateWinRateWithoutTeammateIsRoundLevel(t *testing.T) {
	st := teamFixtureStore(t)
	wantTeamValues(t, "career_teammate_win_without", runTeamSeed(t, st, "career_teammate_win_without"), map[string]*float64{
		teamA: fp(5.0 / 30.0),
		teamE: fp(35.0 / 70.0),
	})
}

// Kills of opponent: C 4 (3 in match 1, 1 in match 2), D 3. The bot Z and the
// teammate A never appear; the team kill at match 1 round 8 is not a kill.
func TestMatchupKillsOfOpponent(t *testing.T) {
	st := teamFixtureStore(t)
	wantTeamValues(t, "career_matchup_kills", runTeamSeed(t, st, "career_matchup_kills"), map[string]*float64{
		teamC: fp(4),
		teamD: fp(3),
	})
}

// Deaths to opponent: C 2 (match 1 round 5, match 3 round 2), D 2. Z (bot)
// and the team kill of A do not count.
func TestMatchupDeathsToOpponent(t *testing.T) {
	st := teamFixtureStore(t)
	wantTeamValues(t, "career_matchup_deaths", runTeamSeed(t, st, "career_matchup_deaths"), map[string]*float64{
		teamC: fp(2),
		teamD: fp(2),
	})
}

// Matchup K/D = kills of the opponent / max(deaths to the opponent, 1):
// C 4/2 = 2. D 3 kills / 2 deaths = 1.5 (two matches of meeting rounds). A has
// no kills of the subject across the other side (the match 1 round 8 kill of
// the subject is a team kill), so 0 / max(0, 1) = 0. Z (bot) has no row.
func TestMatchupKD(t *testing.T) {
	st := teamFixtureStore(t)
	wantTeamValues(t, "career_matchup_kd", runTeamSeed(t, st, "career_matchup_kd"), map[string]*float64{
		teamC: fp(2),
		teamD: fp(3.0 / 2.0),
		teamA: fp(0),
	})
}

// Matches against opponent: the distinct matches in which the subject and the
// opponent were on opposing sides in some round. C meets the subject in matches
// 1-3; D in matches 1 and 2; A is an opponent in matches 1 (rounds 31-40) and 2
// (rounds 11-30), and a partner in match 3. The bot Z never appears.
func TestMatchupMatchesFacedPerOpponent(t *testing.T) {
	st := teamFixtureStore(t)
	wantTeamValues(t, "career_matchup_matches", runTeamSeed(t, st, "career_matchup_matches"), map[string]*float64{
		teamA: fp(2),
		teamC: fp(3),
		teamD: fp(2),
	})
}
