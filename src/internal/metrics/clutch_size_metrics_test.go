package metrics

import (
	"database/sql"
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/store"
)

// DESIGN.md 4.5 fixture: clutch situations by size (1v1 to 1v5), the per-size
// win rates, and the team clutch win rate with the same players across halves.
//
// Two matches, two humans teams of five. Team A holds the subject S (steam ID
// clutchS) and X2..X5; team B holds Y1..Y5. A round is one of two templates:
//
//	win(N):  S kills Y1..Y(5-N); Y5 kills X2..X5, so S is alone against N;
//	         S kills Y(6-N)..Y4, leaving Y5 alone against S (Y5 is a 1v1 that
//	         S wins); S kills Y5. S won at size N. Y5 is a 1v1 lost.
//	lose(N): the same up to S alone against N; Y5 kills S. S lost at size N.
//	win(1) and lose(1): Y5 kills X2..X4 and S kills Y1..Y4, so Y5 is alone
//	         against S's two (a 1v2 for Y5, won or lost by the round); Y5 kills
//	         X5 so S is alone against Y5 (1v1 for S). Then S kills Y5 (win(1))
//	         or Y5 kills S (lose(1)).
//
// Match 1 (team A on ct throughout), S's clutches:
//
//	R1 win(1), R2 win(1), R3 lose(1)  -> size 1: 3 situations, 2 won
//	R4 lose(2), R5 lose(2)            -> size 2: 2 situations, 0 won
//	R6 win(3)                         -> size 3: 1 situation, 1 won
//	R7 win(4), R8-R10 lose(4)         -> size 4: 4 situations, 1 won
//	no size 5
//
// Match 2 (team A on ct in R1-R2, on t in R3-R4: the same players swap sides):
//
//	R1 win(1), R2 lose(2), R3 win(3), R4 lose(1)
//	S: size 1 2 situations 1 won, size 2 1 situation 0 won, size 3 1 of 1.
//	Team key: a team is the final side of its players (rules.TeamKeyAt), so
//	team A is 't' in both halves and team B is 'ct'. Team A: 4 situations,
//	2 won (R1, R3) = 0.5. Team B (Y5 survivors): 3 situations, 1 won (R4) =
//	1/3. A side-based key would give 'ct' 0.5 and 't' 1/3, which is wrong.
//
// Match 1 team rates: A ('ct') 10 situations, 4 won = 0.4; B ('t') 5
// survivor situations (R1, R2, R6, R7 lost, R3 won), 1 won = 0.2.
// Profile S over both matches: sizes 1..4 situations 5, 3, 2, 4; won 3, 0,
// 2, 1 (rates 0.6, 0, 1, 0.25).
const (
	clutchS  = "76561198200000001"
	clutchX2 = "76561198200000002"
	clutchX3 = "76561198200000003"
	clutchX4 = "76561198200000004"
	clutchX5 = "76561198200000005"
	clutchY1 = "76561198200000006"
	clutchY2 = "76561198200000007"
	clutchY3 = "76561198200000008"
	clutchY4 = "76561198200000009"
	clutchY5 = "76561198200000010"
)

var (
	clutchTeamX = []string{clutchS, clutchX2, clutchX3, clutchX4, clutchX5}
	clutchTeamY = []string{clutchY1, clutchY2, clutchY3, clutchY4, clutchY5}
)

// clutchRoundSpec is one round: whether team A (the S side) wins the clutch, the
// size N of S's clutch, and the side team A stands on.
type clutchRoundSpec struct {
	win   bool
	n     int
	aSide string
}

// clutchMatchSpec is one match's rounds and the final-side keys of teams A and B.
type clutchMatchSpec struct {
	id     int64
	keyA   string
	keyB   string
	rounds []clutchRoundSpec
}

var clutchMatches = []clutchMatchSpec{
	{id: 1, keyA: "ct", keyB: "t", rounds: []clutchRoundSpec{
		{true, 1, "ct"}, {true, 1, "ct"}, {false, 1, "ct"},
		{false, 2, "ct"}, {false, 2, "ct"},
		{true, 3, "ct"},
		{true, 4, "ct"}, {false, 4, "ct"}, {false, 4, "ct"}, {false, 4, "ct"},
	}},
	{id: 2, keyA: "t", keyB: "ct", rounds: []clutchRoundSpec{
		{true, 1, "ct"}, {false, 2, "ct"},
		{true, 3, "t"}, {false, 1, "t"},
	}},
}

// clutchKill is one counted kill of the fixture (attacker, victim).
type clutchKill struct{ att, vic string }

// clutchKills returns the kill sequence of one round template (see the header).
func clutchKills(win bool, n int) []clutchKill {
	X, Y := clutchTeamX, clutchTeamY
	var k []clutchKill
	if n == 1 {
		for i := 1; i <= 3; i++ {
			k = append(k, clutchKill{Y[4], X[i]})
		}
		for i := 0; i < 4; i++ {
			k = append(k, clutchKill{X[0], Y[i]})
		}
		k = append(k, clutchKill{Y[4], X[4]})
		if win {
			return append(k, clutchKill{X[0], Y[4]})
		}
		return append(k, clutchKill{Y[4], X[0]})
	}
	for i := 0; i < 5-n; i++ {
		k = append(k, clutchKill{X[0], Y[i]})
	}
	for i := 1; i <= 4; i++ {
		k = append(k, clutchKill{Y[4], X[i]})
	}
	if win {
		for i := 5 - n; i <= 4; i++ {
			k = append(k, clutchKill{X[0], Y[i]})
		}
		return k
	}
	return append(k, clutchKill{Y[4], X[0]})
}

// seedClutchFixture writes the two matches above into the store at path.
func seedClutchFixture(t *testing.T, path string) {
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
	seq := 0
	for _, m := range clutchMatches {
		exec(`INSERT INTO matches (id, path, sha256, size, map, status, side_switches) VALUES (?, ?, ?, 1024, 'de_test', 'ready', 0)`,
			m.id, fmt.Sprintf("clutch%d.dem", m.id), fmt.Sprintf("clutch-sha-%d", m.id))
		for _, who := range append(append([]string{}, clutchTeamX...), clutchTeamY...) {
			exec(`INSERT INTO players (match_id, steam_id, name, is_bot, side) VALUES (?, ?, ?, 0, '')`, m.id, who, who)
		}
		for ri, r := range m.rounds {
			number := ri + 1
			bSide := "ct"
			if r.aSide == "ct" {
				bSide = "t"
			}
			winner := r.aSide
			if !r.win {
				winner = bSide
			}
			exec(`INSERT INTO rounds (match_id, number, winner) VALUES (?, ?, ?)`, m.id, number, winner)
			for _, who := range clutchTeamX {
				exec(`INSERT INTO round_player_sides (match_id, round, steam_id, side) VALUES (?, ?, ?, ?)`, m.id, number, who, r.aSide)
			}
			for _, who := range clutchTeamY {
				exec(`INSERT INTO round_player_sides (match_id, round, steam_id, side) VALUES (?, ?, ?, ?)`, m.id, number, who, bSide)
			}
			teamOf := func(side string) string {
				if side == r.aSide {
					return m.keyA
				}
				return m.keyB
			}
			for _, side := range []string{"ct", "t"} {
				exec(`INSERT INTO round_side_classes (match_id, round, side, team) VALUES (?, ?, ?, ?)`, m.id, number, side, teamOf(side))
			}
			for _, k := range clutchKills(r.win, r.n) {
				seq++
				exec(`INSERT INTO events (match_id, seq, tick, round, kind, attacker, victim) VALUES (?, ?, ?, ?, 'kill', ?, ?)`,
					m.id, seq, seq*10, number, k.att, k.vic)
			}
		}
	}
}

func clutchFixtureStore(t *testing.T) *store.Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), "clutch.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() {
		_ = st.CloseRO()
		_ = st.Close()
	})
	seedClutchFixture(t, path)
	return st
}

// clutchRunExpr is the stored run form of one metric, with an optional
// replacement applied (used to show the gate at another minimum).
func clutchRunExpr(t *testing.T, st *store.Store, name string, old, repl string) string {
	t.Helper()
	def, err := st.GetMetricByName(name)
	if err != nil {
		t.Fatalf("GetMetricByName(%s): %v", name, err)
	}
	expr := def.RunExpr
	if old != "" {
		if strings.Count(expr, old) != 1 {
			t.Fatalf("%s: gate text %q found %d times, want 1", name, old, strings.Count(expr, old))
		}
		expr = strings.Replace(expr, old, repl, 1)
	}
	return expr
}

// clutchValues is the subject|dim → value map of a rows result, for one subject
// (or all subjects when subject is "").
func clutchValues(rows []store.RawMetricRow, subject string) map[string]*float64 {
	out := map[string]*float64{}
	for _, r := range rows {
		if subject != "" && r.SubjectKey != subject {
			continue
		}
		key := r.SubjectKey + "|" + r.Dim
		v := r.Value
		out[key] = v
	}
	return out
}

// wantClutch asserts one subject's dims: a nil want is a NULL row, and a dim absent
// from want must not appear.
func wantClutch(t *testing.T, name string, got map[string]*float64, want map[string]*float64) {
	t.Helper()
	for dim, w := range want {
		g, ok := got[dim]
		if !ok {
			t.Errorf("%s: no row for %q", name, dim)
			continue
		}
		switch {
		case w == nil && g != nil && !math.IsNaN(*g):
			t.Errorf("%s[%s] = %v, want NULL", name, dim, *g)
		case w != nil && (g == nil || math.IsNaN(*g)):
			t.Errorf("%s[%s] = NULL, want %v", name, dim, *w)
		case w != nil && math.Abs(*g-*w) > 1e-9:
			t.Errorf("%s[%s] = %v, want %v", name, dim, *g, *w)
		}
	}
	for dim := range got {
		if _, ok := want[dim]; !ok {
			t.Errorf("%s: unexpected row %q", name, dim)
		}
	}
}

// clutchDims is a want map keyed by "subject|dim" for the helpers above.
func clutchDims(pairs ...any) map[string]*float64 {
	out := map[string]*float64{}
	for i := 0; i < len(pairs); i += 2 {
		key := pairs[i].(string)
		switch v := pairs[i+1].(type) {
		case nil:
			out[key] = nil
		case float64:
			out[key] = &v
		case int:
			f := float64(v)
			out[key] = &f
		}
	}
	return out
}

// TestClutchSituationsBySize checks S's per-size counts in each match as
// match-scope rows (match_clutch_situations_by_size and match_clutch_wins_by_size).
func TestClutchSituationsBySize(t *testing.T) {
	st := clutchFixtureStore(t)
	sit := clutchRunExpr(t, st, "match_clutch_situations_by_size", "", "")
	won := clutchRunExpr(t, st, "match_clutch_wins_by_size", "", "")

	got1 := clutchValues(rawPreviewRows(t, st, sit, "match:1"), clutchS)
	wantClutch(t, "match 1 situations", got1, clutchDims(
		clutchS+"|1", 3, clutchS+"|2", 2, clutchS+"|3", 1, clutchS+"|4", 4))
	got1w := clutchValues(rawPreviewRows(t, st, won, "match:1"), clutchS)
	wantClutch(t, "match 1 wins", got1w, clutchDims(
		clutchS+"|1", 2, clutchS+"|2", 0, clutchS+"|3", 1, clutchS+"|4", 1))

	got2 := clutchValues(rawPreviewRows(t, st, sit, "match:2"), clutchS)
	wantClutch(t, "match 2 situations", got2, clutchDims(
		clutchS+"|1", 2, clutchS+"|2", 1, clutchS+"|3", 1))
	got2w := clutchValues(rawPreviewRows(t, st, won, "match:2"), clutchS)
	wantClutch(t, "match 2 wins", got2w, clutchDims(
		clutchS+"|1", 1, clutchS+"|2", 0, clutchS+"|3", 1))
}

// TestClutchWinRateBySize runs the career statement over both matches: the
// per-size rate is wins ÷ situations, shown only from CLUTCH_MIN_SITUATIONS = 10
// situations at that size (owner ruling 2026-11-28). The fixture's career counts are
// sizes 1..4 = 5, 3, 2, 4 situations, so every size is NULL at the real minimum.
// Edited copies of the stored statement show the boundary: a gate of 5 shows size 1
// (exactly 5 situations) and keeps size 4 (4 situations, one below) NULL.
func TestClutchWinRateBySize(t *testing.T) {
	st := clutchFixtureStore(t)
	storeMatchChain(t, st, clutchRunExpr(t, st, "clutch_win_rate_by_size", "", ""), []int64{1, 2})

	rate := clutchRunExpr(t, st, "clutch_win_rate_by_size", "", "")
	got := clutchValues(rawPreviewSteamRows(t, st, rate, clutchS), "")
	wantClutch(t, "clutch_win_rate_by_size (min 10)", got, clutchDims(
		clutchS+"|1", nil, clutchS+"|2", nil, clutchS+"|3", nil, clutchS+"|4", nil))

	sit := clutchRunExpr(t, st, "clutch_situations_by_size", "", "")
	wantClutch(t, "clutch_situations_by_size", clutchValues(rawPreviewSteamRows(t, st, sit, clutchS), ""), clutchDims(
		clutchS+"|1", 5, clutchS+"|2", 3, clutchS+"|3", 2, clutchS+"|4", 4))

	gated := clutchRunExpr(t, st, "clutch_win_rate_by_size", "s.n >= 10 THEN", "s.n >= 5 THEN")
	gotG := clutchValues(rawPreviewSteamRows(t, st, gated, clutchS), "")
	wantClutch(t, "clutch_win_rate_by_size (min 5)", gotG, clutchDims(
		clutchS+"|1", 3.0/5.0, clutchS+"|2", nil, clutchS+"|3", nil, clutchS+"|4", nil))
}

// TestTeamClutchWinRateAcrossHalves: a team is the same players across halves.
// Match 2 swaps the sides of teams A and B at round 3. The team key must follow
// the players, so team 't' (A) pools its four situations from both halves.
func TestTeamClutchWinRateAcrossHalves(t *testing.T) {
	st := clutchFixtureStore(t)
	team := clutchRunExpr(t, st, "team_clutch_win_rate", "", "")

	// Situations at the 10 minimum: match 2 has t 4 and ct 3 (both NULL); match 1 has
	// ct 10 (shown, at the minimum) and t 5 (NULL).
	got2 := clutchValues(rawPreviewRows(t, st, team, "match:2"), "")
	wantClutch(t, "team_clutch_win_rate match 2", got2, clutchDims(
		"t|", nil, "ct|", nil))

	got1 := clutchValues(rawPreviewRows(t, st, team, "match:1"), "")
	wantClutch(t, "team_clutch_win_rate match 1", got1, clutchDims(
		"ct|", 0.4, "t|", nil))
}

// TestTeamClutchWinRateMinimumGate: an edited copy of the statement at a gate of
// 11 situations (one above the team's 10 in match 1) returns NULL for both teams
// of match 1 (ct 10, t 5), so the 10-situation team is hidden only by the gate.
func TestTeamClutchWinRateMinimumGate(t *testing.T) {
	st := clutchFixtureStore(t)
	gated := clutchRunExpr(t, st, "team_clutch_win_rate", "COUNT(*) >= 10 THEN", "COUNT(*) >= 11 THEN")
	got := clutchValues(rawPreviewRows(t, st, gated, "match:1"), "")
	wantClutch(t, "team_clutch_win_rate (min 11) match 1", got, clutchDims(
		"ct|", nil, "t|", nil))
}
