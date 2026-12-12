package metrics

import (
	"database/sql"
	"math"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/store"
)

// DESIGN.md 4.1 per-round rates (KPR, DPR, APR) and 4.6 buy-class win rates fixture.
// The subject is rateSubject (S); rateMate (M) is on S's side in every round.
//
//	match 1 (de_a), rounds 1-25: S and M ct in rounds 1-12, t in 13-25. Round 26 is
//	  in the rounds table with no player rows (S was not on a team): not a round of S.
//	  Round 25 has no winner: its buy is not counted in the buy-class rates.
//	match 3 (de_c), rounds 1-2: S ct, O1 t. No round_side_classes rows: the buy-class
//	  rates skip these rounds.
//
// Buy classes of S's side (and M's), by round:
//
//	pistol 1, 13 | eco 2, 3, 14, 15, 16 | force 4, 5, 6, 17 | full 7-12, 18-25.
//	Winners: pistol 1 and 13 won. eco wins 3, 14, 16 (3 of 5). force wins 4 (1 of 4).
//	full wins 7, 8, 9, 18, 19, 20, 21, 22 (8 of 13 counted; 25 has no winner).
//
// Kills, deaths and assists of S (counted, from events):
//
//	match 1: kills 1, 2, 4, 13, 15, 16, 18, 21, 22 (9); deaths 3, 5, 14, 17, 19, 20 (6);
//	  assist 23 (1, on M's kill).
//	match 3: kill 1 (1); death 2 (1).
//	S career: 10 kills, 7 deaths, 1 assist over 27 rounds.
//
// M's kill is round 23 (1); M's assists are rounds 2, 15 and 22 (3). Round 18's assist
// is a flash assist, which the assists metric does not count. M has no deaths.
const (
	rateSubject = "76561198000000021"
	rateMate    = "76561198000000022"
	rateO1      = "76561198000000023"
	rateO2      = "76561198000000024"
)

var rateMatchIDs = []int64{1, 3}

// rateWinners1 is the round winner of match 1, rounds 1-25 (index 0 is round 1).
var rateWinners1 = []string{
	"ct", "t", "ct", "ct", "t", "t", "ct", "ct", "ct", "t", "t", "t", "t",
	"t", "ct", "t", "ct", "t", "t", "t", "t", "t", "ct", "ct", "",
}

// rateBuy1 is S's side buy class of match 1, rounds 1-25. M is on S's side every round.
var rateBuy1 = []string{
	"pistol", "eco", "eco", "force", "force", "force",
	"full", "full", "full", "full", "full", "full",
	"pistol", "eco", "eco", "eco", "force",
	"full", "full", "full", "full", "full", "full", "full", "full",
}

// rateSideOf is the side a player was on in a round of match 1 or 3 ("" = not on a team).
func rateSideOf(mid, r int, who string) string {
	if mid == 3 {
		switch who {
		case rateSubject:
			return "ct"
		case rateO1:
			return "t"
		}
		return ""
	}
	if r == 26 {
		return ""
	}
	mine := "ct"
	if r > 12 {
		mine = "t"
	}
	other := map[string]string{"ct": "t", "t": "ct"}[mine]
	switch who {
	case rateSubject, rateMate:
		return mine
	case rateO1, rateO2:
		return other
	}
	return ""
}

// seedRateFixture writes the DESIGN 4.1 and 4.6 fixture above.
func seedRateFixture(t *testing.T, path string) {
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
	// Match 1: de_a, 26 rounds in the rounds table.
	exec(`INSERT INTO matches (id, path, sha256, size, map, status, side_switches) VALUES (1, 'rate1.dem', 'rate-sha-1', 1024, 'de_a', 'ready', 0)`)
	for _, who := range []string{rateSubject, rateMate, rateO1, rateO2} {
		exec(`INSERT INTO players (match_id, steam_id, name, is_bot, side) VALUES (1, ?, ?, 0, '')`, who, who)
		exec(`INSERT INTO player_stats (match_id, steam_id, side, name, mvps, score, entry_kills, trade_kills, map) VALUES (1, ?, '', ?, 0, 0, 0, 0, 'de_a')`, who, who)
	}
	for r := 1; r <= 26; r++ {
		winner := "ct"
		if r <= len(rateWinners1) {
			winner = rateWinners1[r-1]
		}
		exec(`INSERT INTO rounds (match_id, number, winner) VALUES (1, ?, ?)`, r, winner)
		for _, side := range []string{"ct", "t"} {
			class := "full"
			if r <= len(rateBuy1) && rateSideOf(1, r, rateSubject) == side {
				class = rateBuy1[r-1]
			}
			if r <= 25 {
				exec(`INSERT INTO round_side_classes (match_id, round, side, class, why, team) VALUES (1, ?, ?, ?, '', '')`, r, side, class)
				// Equipment is 100 per round number on both sides, so a class average is hand-checkable.
				exec(`INSERT INTO round_economy (match_id, round, side, equip_value, money_sampled_sum, money_samples) VALUES (1, ?, ?, ?, 0, 0)`, r, side, 100*r)
			}
		}
		for _, who := range []string{rateSubject, rateMate, rateO1, rateO2} {
			side := rateSideOf(1, r, who)
			if side == "" {
				continue
			}
			exec(`INSERT INTO round_player_sides (match_id, round, steam_id, side) VALUES (1, ?, ?, ?)`, r, who, side)
			if r <= 25 && (who == rateSubject || who == rateMate) {
				exec(`INSERT INTO player_round_stats (match_id, round, steam_id, side) VALUES (1, ?, ?, ?)`, r, who, side)
			}
		}
	}
	// Match 3: de_c, two rounds. No buy classes.
	exec(`INSERT INTO matches (id, path, sha256, size, map, status, side_switches) VALUES (3, 'rate3.dem', 'rate-sha-3', 1024, 'de_c', 'ready', 0)`)
	for _, who := range []string{rateSubject, rateO1} {
		exec(`INSERT INTO players (match_id, steam_id, name, is_bot, side) VALUES (3, ?, ?, 0, '')`, who, who)
		exec(`INSERT INTO player_stats (match_id, steam_id, side, name, mvps, score, entry_kills, trade_kills, map) VALUES (3, ?, '', ?, 0, 0, 0, 0, 'de_c')`, who, who)
	}
	for r, winner := range []string{"ct", "t"} {
		exec(`INSERT INTO rounds (match_id, number, winner) VALUES (3, ?, ?)`, r+1, winner)
		for _, who := range []string{rateSubject, rateO1} {
			side := rateSideOf(3, r+1, who)
			exec(`INSERT INTO round_player_sides (match_id, round, steam_id, side) VALUES (3, ?, ?, ?)`, r+1, who, side)
			exec(`INSERT INTO player_round_stats (match_id, round, steam_id, side) VALUES (3, ?, ?, ?)`, r+1, who, side)
		}
	}
	type kill struct {
		mid, round, tick int
		attacker, victim string
		assister         string
		flash            int
	}
	kills := []kill{
		{1, 1, 10, rateSubject, rateO1, "", 0},
		{1, 2, 20, rateSubject, rateO1, rateMate, 0},
		{1, 3, 30, rateO1, rateSubject, "", 0},
		{1, 4, 40, rateSubject, rateO2, "", 0},
		{1, 5, 50, rateO2, rateSubject, rateO1, 0},
		{1, 13, 130, rateSubject, rateO1, "", 0},
		{1, 14, 140, rateO1, rateSubject, "", 0},
		{1, 15, 150, rateSubject, rateO2, rateMate, 0},
		{1, 16, 160, rateSubject, rateO2, "", 0},
		{1, 17, 170, rateO2, rateSubject, "", 0},
		{1, 18, 180, rateSubject, rateO1, rateMate, 1}, // flash assist: not in the assists metric
		{1, 19, 190, rateO1, rateSubject, "", 0},
		{1, 20, 200, rateO1, rateSubject, "", 0},
		{1, 21, 210, rateSubject, rateO2, "", 0},
		{1, 22, 220, rateSubject, rateO2, rateMate, 0},
		{1, 23, 230, rateMate, rateO1, rateSubject, 0},
		{3, 1, 10, rateSubject, rateO1, "", 0},
		{3, 2, 20, rateO1, rateSubject, "", 0},
	}
	for i, k := range kills {
		exec(`INSERT INTO events (match_id, seq, tick, round, kind, attacker, victim, assister, assisted_flash) VALUES (?, ?, ?, ?, 'kill', ?, ?, ?, ?)`,
			k.mid, i+1, k.tick, k.round, k.attacker, k.victim, k.assister, k.flash)
	}
	seedKillCreditAll(t, db)
}

// rateRun runs one seeded builtin's stored expr for subject through the raw path. A statement
// that reads metric() gets its per-match values stored first, as the production run does.
func rateRun(t *testing.T, st *store.Store, name, subject string) map[string]*float64 {
	t.Helper()
	res, err := st.RunReadOnly(`SELECT run_expr FROM metrics WHERE name = ?`, []any{name}, 5, 5000)
	if err != nil {
		t.Fatalf("read %s expr: %v", name, err)
	}
	if len(res.Rows) != 1 {
		t.Fatalf("%s: %d stored rows, want 1", name, len(res.Rows))
	}
	expr := res.Rows[0][0].(string)
	storeMatchChain(t, st, expr, rateMatchIDs)
	scope := store.RawScope{SteamID: subject}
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
			args = append(args, sql.Named("steam_id", subject))
		}
	}
	cfg, err := st.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	out, err := st.QueryMetric(t.Context(), rewriteRawRefs(expr, g, cfg.RuleVersion), args)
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

func rateStore(t *testing.T) *store.Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), "rate.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() {
		_ = st.CloseRO()
		_ = st.Close()
	})
	seedRateFixture(t, path)
	stampSeededMatches(t, st, path)
	return st
}

// Career: S 10 kills / 27 rounds; 7 deaths; 1 assist. M 1 kill; 0 deaths; 3 assists.
func TestRatePerRoundCareer(t *testing.T) {
	st := rateStore(t)
	for _, c := range []struct {
		name string
		want map[string]float64
	}{
		{"career_kpr", map[string]float64{rateSubject: 10.0 / 27.0, rateMate: 1.0 / 25.0}},
		{"career_dpr", map[string]float64{rateSubject: 7.0 / 27.0, rateMate: 0}},
		{"career_apr", map[string]float64{rateSubject: 1.0 / 27.0, rateMate: 3.0 / 25.0}},
	} {
		for subj, w := range c.want {
			got := rateRun(t, st, c.name, subj)
			wantTeamValues(t, c.name+"("+subj[len(subj)-2:]+")", got, map[string]*float64{"": fp(w)})
		}
	}
}

// Map: de_a carries all 25 rounds; de_c has 2 rounds (match 3: subject kills in
// round 1, dies in round 2, no assists), so its values are 1/2, 1/2 and 0.
func TestRatePerRoundMap(t *testing.T) {
	st := rateStore(t)
	wantTeamValues(t, "career_map_kpr", rateRun(t, st, "career_map_kpr", rateSubject), map[string]*float64{
		"de_a": fp(9.0 / 25.0), "de_c": fp(1.0 / 2.0)})
	wantTeamValues(t, "career_map_dpr", rateRun(t, st, "career_map_dpr", rateSubject), map[string]*float64{
		"de_a": fp(6.0 / 25.0), "de_c": fp(1.0 / 2.0)})
	wantTeamValues(t, "career_map_apr", rateRun(t, st, "career_map_apr", rateSubject), map[string]*float64{
		"de_a": fp(1.0 / 25.0), "de_c": fp(0)})
	wantTeamValues(t, "career_map_kpr", rateRun(t, st, "career_map_kpr", rateMate), map[string]*float64{
		"de_a": fp(1.0 / 25.0)})
	wantTeamValues(t, "career_map_apr", rateRun(t, st, "career_map_apr", rateMate), map[string]*float64{
		"de_a": fp(3.0 / 25.0)})
}

// Side: S ct 12 + 2 rounds (14), t 13 rounds. Kills ct 4, t 6; deaths ct 3, t 4; assists t 1.
// M ct 12 rounds (assist 2), t 13 rounds (kill 23, assists 15 and 22).
func TestRatePerRoundSide(t *testing.T) {
	st := rateStore(t)
	wantTeamValues(t, "career_side_kpr", rateRun(t, st, "career_side_kpr", rateSubject), map[string]*float64{
		"ct": fp(4.0 / 14.0), "t": fp(6.0 / 13.0)})
	wantTeamValues(t, "career_side_dpr", rateRun(t, st, "career_side_dpr", rateSubject), map[string]*float64{
		"ct": fp(3.0 / 14.0), "t": fp(4.0 / 13.0)})
	wantTeamValues(t, "career_side_apr", rateRun(t, st, "career_side_apr", rateSubject), map[string]*float64{
		"ct": fp(0), "t": fp(1.0 / 13.0)})
	wantTeamValues(t, "career_side_apr", rateRun(t, st, "career_side_apr", rateMate), map[string]*float64{
		"ct": fp(1.0 / 12.0), "t": fp(2.0 / 13.0)})
	wantTeamValues(t, "career_side_kpr", rateRun(t, st, "career_side_kpr", rateMate), map[string]*float64{
		"ct": fp(0), "t": fp(1.0 / 13.0)})
}

// Buy class (DESIGN 4.6): full 8 of 13 counted rounds. Pistol 2 of 2 (rounds 1
// and 13 both won), eco 3 of 5 (rounds 3, 14, 16 won), force 1 of 4 (round 4 won).
// Round 25 (no winner) is not in the win rate but is a round played: the count of rounds
// includes it. The two match 3 rounds (no classes) are not counted at all.
//
// Rounds per class (buy_class_rounds, a round played whether or not it has a winner): full 14
// (7-12, 18-25), pistol 2 (1, 13), eco 5 (2, 3, 14, 15, 16), force 4 (4, 5, 6, 17).
// Average equipment (buy_class_avg_equip): equip is 100 times the round number on
// both sides, so pistol (100 + 1300) / 2 = 700, eco 5000 / 5 = 1000, force 3200 / 4 = 800,
// full (100 * (57 + 147)) / 13 = 20400 / 13 (round 25 is excluded, having no winner).
func TestBuyClassWinRate(t *testing.T) {
	st := rateStore(t)
	want := map[string]*float64{"full": fp(8.0 / 13.0), "pistol": fp(1), "eco": fp(3.0 / 5.0), "force": fp(1.0 / 4.0)}
	wantTeamValues(t, "career_buy_class_win_rate", rateRun(t, st, "career_buy_class_win_rate", rateSubject), want)
	wantTeamValues(t, "career_buy_class_win_rate", rateRun(t, st, "career_buy_class_win_rate", rateMate), want)

	rounds := map[string]*float64{"full": fp(14), "pistol": fp(2), "eco": fp(5), "force": fp(4)}
	wantTeamValues(t, "career_buy_class_rounds", rateRun(t, st, "career_buy_class_rounds", rateSubject), rounds)
	wantTeamValues(t, "career_buy_class_rounds", rateRun(t, st, "career_buy_class_rounds", rateMate), rounds)

	equip := map[string]*float64{"full": fp(20400.0 / 13.0), "pistol": fp(700), "eco": fp(1000), "force": fp(800)}
	wantTeamValues(t, "career_buy_class_avg_equip", rateRun(t, st, "career_buy_class_avg_equip", rateSubject), equip)
	wantTeamValues(t, "career_buy_class_avg_equip", rateRun(t, st, "career_buy_class_avg_equip", rateMate), equip)
}

// Eco and force (DESIGN 4.6): 4 wins of 9 rounds (eco 3 of 5, force 1 of 4). It is a value
// with no sample minimum, even though neither class alone reaches 10.
func TestEcoForceWinRate(t *testing.T) {
	st := rateStore(t)
	wantTeamValues(t, "career_eco_force_win_rate", rateRun(t, st, "career_eco_force_win_rate", rateSubject), map[string]*float64{"": fp(4.0 / 9.0)})
	wantTeamValues(t, "career_eco_force_win_rate", rateRun(t, st, "career_eco_force_win_rate", rateMate), map[string]*float64{"": fp(4.0 / 9.0)})
}

// TestMatchSidePlusMinusKnownAnswers pins the side-partitioned plus-minus (CR-021) on the
// rate fixture's kills and deaths. Match 1: S has 3 kills and 2 deaths on ct (rounds 1-12)
// and 6 kills and 4 deaths on t (rounds 13-25); M has 1 kill on t (round 23) and none on
// ct. Match 3: S has 1 kill and 1 death on ct. Each row is dim = side, with the player's
// kills minus deaths on that side. The per-side rows sum to the player's plus_minus.
func TestMatchSidePlusMinusKnownAnswers(t *testing.T) {
	st := rateStore(t)
	expr := stage1Expr(t, "match_side_plus_minus")
	want := map[string]float64{
		openingKey(rateSubject, "ct"): 1,
		openingKey(rateSubject, "t"):  2,
		openingKey(rateMate, "ct"):    0,
		openingKey(rateMate, "t"):     1,
	}
	got := openingRowsByKey(rawPreviewRows(t, st, expr, "match:1"))
	if len(got) != len(want) {
		t.Errorf("match 1 rows = %v, want %d rows", got, len(want))
	}
	for k, wv := range want {
		if gv, ok := got[k]; !ok || gv != wv {
			t.Errorf("match 1 %s = %v (present %v), want %v", k, gv, ok, wv)
		}
	}
	if gv, ok := openingRowsByKey(rawPreviewRows(t, st, expr, "match:3"))[openingKey(rateSubject, "ct")]; !ok || gv != 0 {
		t.Errorf("match 3 S ct = %v (present %v), want 0", gv, ok)
	}
}

// teamBuyClassStore is a one-match library whose round_side_classes rows carry the team
// (the rate fixture leaves team empty, so the team rates would see no rows). Rounds 1-2
// are pistol, 3-5 eco, 6-10 full; both teams hold the same class each round, so the
// winners set each team's rate: ct wins pistol 1 and 2, eco 3 and 5, full 6, 7 and 8;
// t wins eco 4, full 9 and 10.
func teamBuyClassStore(t *testing.T) *store.Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), "teambuy.db")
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
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatalf("seed %q: %v", q, err)
		}
	}
	exec(`INSERT INTO matches (id, path, sha256, size, map, status, side_switches) VALUES (1, 'teambuy1.dem', 'teambuy-sha-1', 1024, 'de_a', 'ready', 0)`)
	classes := []string{"pistol", "pistol", "eco", "eco", "eco", "full", "full", "full", "full", "full"}
	winners := []string{"ct", "ct", "ct", "t", "ct", "ct", "ct", "ct", "t", "t"}
	for i, class := range classes {
		r := i + 1
		exec(`INSERT INTO rounds (match_id, number, winner) VALUES (1, ?, ?)`, r, winners[i])
		for _, side := range []string{"ct", "t"} {
			exec(`INSERT INTO round_side_classes (match_id, round, side, class, why, team) VALUES (1, ?, ?, ?, '', ?)`, r, side, class, side)
		}
	}
	return st
}

// TestTeamBuyClassWinRates pins the team buy-class win rates (CR-043) on teamBuyClassStore:
// pistol ct 2 of 2 and t 0 of 2; eco ct 2 of 3 and t 1 of 3; full ct 3 of 5 and t 2 of 5.
func TestTeamBuyClassWinRates(t *testing.T) {
	st := teamBuyClassStore(t)
	cases := []struct {
		name string
		ct   float64
		tt   float64
	}{
		{"team_pistol_win_rate", 1, 0},
		{"team_eco_win_rate", 2.0 / 3, 1.0 / 3},
		{"team_full_win_rate", 3.0 / 5, 2.0 / 5},
	}
	for _, c := range cases {
		rows := rawPreviewRows(t, st, stage1Expr(t, c.name), "match:1")
		got := map[string]float64{}
		for _, r := range rows {
			got[r.SubjectKey] = rawValue(r)
		}
		if len(got) != 2 {
			t.Errorf("%s rows = %v, want ct and t", c.name, got)
			continue
		}
		if math.Abs(got["ct"]-c.ct) > 1e-9 || math.Abs(got["t"]-c.tt) > 1e-9 {
			t.Errorf("%s = ct %v, t %v; want ct %v, t %v", c.name, got["ct"], got["t"], c.ct, c.tt)
		}
	}
}
