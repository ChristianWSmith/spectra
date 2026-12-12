package metrics

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/store"
)

// Known-answer test for the P3 style rows (DESIGN.md 5.7): the trade involvement
// per round, the kill-after-death share, the utility-enabled kill share, the
// damage share and the assist share, and the three match-scope team totals
// they divide by. One match (id 1), two rounds, 64 ticks per second.
//
// Players, all human, with the player_stats team key set:
//
//	P 76561198000000301  ct  team Alpha
//	Q 76561198000000302  ct  team Alpha
//	R 76561198000000303  t   team Bravo
//	S 76561198000000304  t   team Bravo
//
// Each player is on the round roster for both rounds, so match_rounds is 2 each.
//
// Flash and blind (utility_events kind flash, thrower P, round 1, detonation
// tick 1000, throw tick 990; blind events from P, 2000 ms, at tick 1010):
//
//	P blinds R and S at 1010; the window is [1010, 1138].
//
// Kills (attacker, victim, assister), round 1 then round 2:
//
//	1050 P kills S       (inside S's blind window: blind kill for P)
//	1100 Q kills R       (inside R's blind window, Q is P's teammate: flash assist for P)
//	2500 R kills P, assisted by S (S is on the victim's opposite side: assist for S)
//	2600 Q kills S
//
// Damage (dmg equals capped_dmg; enemy damage only):
//
//	round 1: R to Q 50 (tick 900), R to P 20 (950), P to R 60 (1005), P to S 40 (1040), Q to R 30 (1090)
//	round 2: S to P 10 (2000)
//
// Columns from the store (the metric inputs, per player P, Q, R, S):
//
//	kills                  P 1  Q 2  R 1  S 0
//	total_damage           P 100 (60 + 40)  Q 30  R 70 (50 + 20)  S 10
//	assists (not flash)    P 0  Q 0  R 0  S 1
//	flash_assists          P 1  Q 0  R 0  S 0
//	blind_kills            P 1  Q 0  R 0  S 0
//	trade_kills            P 2  Q 1  R 0  S 0   (player_stats.trade_kills; P's
//	                       single kill answered two deaths — see the kill_tags
//	                       trade rows the fixture seeds below)
//	traded_deaths          P 0  Q 1  R 0  S 1   (match_trade_opps.traded)
//	trade_opps             P 2  Q 1  R 1  S 1   (match_trade_opps.opps; P's two
//	                       answered deaths each carry an opportunity — the
//	                       forced-opportunity pairing, kills ≤ opps always)
//	match_rounds           2 each
//
// Team totals (the sum over every player with the same team key, the player
// included; the same value for each teammate):
//
//	match_team_kills       Alpha 1 + 2 = 3 (P, Q); Bravo 1 + 0 = 1 (R, S)
//	match_team_damage      Alpha 100 + 30 = 130 (P, Q); Bravo 70 + 10 = 80 (R, S)
//	match_team_assists     Alpha 0 (P, Q); Bravo 0 + 1 = 1 (R, S)
//
// Expected career rows (one match, so each sum is the match value):
//
//	career_trade_involvement_per_round   (trade kills + traded deaths) / 2
//	    P (2 + 0) / 2 = 1.0    Q (1 + 1) / 2 = 1.0    R 0 / 2 = 0    S (0 + 1) / 2 = 0.5
//	career_trade_kill_share        DISTINCT trade-tagged kills / kills
//	    P 1 / 1 = 1.0 (two tags, one kill — the old sum read 2/1 = 200%)
//	    Q 1 / 2 = 0.5    R 0 / 1 = 0    S 0 / 0 = NULL
//	career_utility_enabled_kill_share    (flash assists + blind kills) / team kills
//	    P (1 + 1) / 3 = 2/3    Q 0 / 3 = 0    R 0 / 1 = 0    S 0 / 1 = 0
//	career_damage_share                  total damage / team damage
//	    P 100 / 130 = 10/13    Q 30 / 130 = 3/13    R 70 / 80 = 0.875    S 10 / 80 = 0.125
//	career_assist_share                  assists / team assists
//	    P 0 / 0 = NULL    Q 0 / 0 = NULL    R 0 / 1 = 0    S 1 / 1 = 1.0
//
// Expected match-scope rows: match_team_kills P 3, Q 3, R 1, S 1;
// match_team_damage P 130, Q 130, R 80, S 80; match_team_assists P 0, Q 0,
// R 1, S 1.
const (
	styleP = "76561198000000301"
	styleQ = "76561198000000302"
	styleR = "76561198000000303"
	styleS = "76561198000000304"
)

func seedStyleFixture(t *testing.T, path string) {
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
	exec(`INSERT INTO matches (id, path, sha256, size, map, status, side_switches, tick_rate) VALUES (1, 'style.dem', 'style-sha-1', 1024, 'de_test', 'ready', 0, 64)`)

	type roster struct {
		steam, side, team string
		trade             int
		opps              int
	}
	players := []roster{
		// P's trade_kills is 2 from ONE kill (the two-deaths-one-kill case):
		// kill_tags below carries two trade tags sharing one kill identity
		// (match 1, tick 1050, P→S) — the per-answered-death column credits
		// 2, the distinct kill set holds 1. The old share numerator summed
		// trade_kills (2/1 = 200%); the fixed numerator counts distinct
		// trade-tagged kills (1/1 = 100%).
		// opps follows Compute's pairing rule (tradeopps.go: kills ≤ opps
		// always): each answered death carries an opportunity, so P's two
		// trade credits sit on opps 2 — the bob fixture (TestTradeRule) is
		// the same shape and Compute writes opps 2 / kills 2 there.
		{styleP, "ct", "Alpha", 2, 2},
		{styleQ, "ct", "Alpha", 1, 1},
		{styleR, "t", "Bravo", 0, 1},
		{styleS, "t", "Bravo", 0, 1},
	}
	for _, p := range players {
		exec(`INSERT INTO players (match_id, steam_id, name, is_bot, side) VALUES (1, ?, ?, 0, ?)`, p.steam, p.steam, p.side)
		exec(`INSERT INTO player_stats (match_id, steam_id, side, name, mvps, score, entry_kills, trade_kills, team) VALUES (1, ?, ?, ?, 0, 0, 0, ?, ?)`,
			p.steam, p.side, p.steam, p.trade, p.team)
	}
	// match_trade_opps: the traded column is the traded-death count; opps
	// comes from the roster (P 2 — one opportunity per answered death, the
	// forced-opportunity pairing — the rest the fixture's original 1).
	traded := map[string]int{styleP: 0, styleQ: 1, styleR: 0, styleS: 1}
	for _, p := range players {
		exec(`INSERT INTO match_trade_opps (match_id, steam_id, opps, attempts, traded, mate_deaths) VALUES (1, ?, ?, 0, ?, 0)`, p.steam, p.opps, traded[p.steam])
	}
	for r := 1; r <= 2; r++ {
		exec(`INSERT INTO rounds (match_id, number, winner) VALUES (1, ?, 'ct')`, r)
		exec(`INSERT INTO round_side_classes (match_id, round, side, class, team) VALUES (1, ?, 'ct', 'full', 'Alpha')`, r)
		exec(`INSERT INTO round_side_classes (match_id, round, side, class, team) VALUES (1, ?, 't', 'full', 'Bravo')`, r)
		for _, p := range players {
			exec(`INSERT INTO round_player_sides (match_id, round, steam_id, side) VALUES (1, ?, ?, ?)`, r, p.steam, p.side)
			exec(`INSERT INTO player_round_stats (match_id, round, steam_id) VALUES (1, ?, ?)`, r, p.steam)
		}
	}

	// The one flash: P's, detonating at 1000 (throw 990).
	exec(`INSERT INTO utility_events (match_id, seq, tick, throw_tick, round, thrower, thrower_name, kind, damage, flash_ms) VALUES (1, 1, 1000, 990, 1, ?, ?, 'flash', 0, 0)`, styleP, styleP)

	seq := 0
	nextSeq := func() int { seq++; return seq }
	blind := func(tick, round int, attacker, victim string, ms int) {
		exec(`INSERT INTO events (match_id, seq, tick, round, kind, attacker, victim, detail_json) VALUES (1, ?, ?, ?, 'blind', ?, ?, ?)`,
			nextSeq(), tick, round, attacker, victim, fmt.Sprintf(`{"flashDurationMs":%d}`, ms))
	}
	kill := func(tick, round int, attacker, victim, assister string) {
		exec(`INSERT INTO events (match_id, seq, tick, round, kind, attacker, victim, weapon, assister) VALUES (1, ?, ?, ?, 'kill', ?, ?, 'AK-47', ?)`,
			nextSeq(), tick, round, attacker, victim, assister)
	}
	damage := func(tick, round int, attacker, victim string, dmg int) {
		exec(`INSERT INTO events (match_id, seq, tick, round, kind, attacker, victim, weapon, dmg, capped_dmg) VALUES (1, ?, ?, ?, 'damage', ?, ?, 'AK-47', ?, ?)`,
			nextSeq(), tick, round, attacker, victim, dmg, dmg)
	}
	blind(1010, 1, styleP, styleR, 2000)
	blind(1010, 1, styleP, styleS, 2000)
	kill(1050, 1, styleP, styleS, "")
	kill(1100, 1, styleQ, styleR, "")
	kill(2500, 2, styleR, styleP, styleS)
	kill(2600, 2, styleQ, styleS, "")
	damage(900, 1, styleR, styleQ, 50)
	damage(950, 1, styleR, styleP, 20)
	damage(1005, 1, styleP, styleR, 60)
	damage(1040, 1, styleP, styleS, 40)
	damage(1090, 1, styleQ, styleR, 30)
	damage(2000, 2, styleS, styleP, 10)

	// kill_tags kind='trade', one row per credited (death, killer) pair —
	// the shape tradeOppCounts writes. P's single kill of S (tick 1050)
	// answered TWO deaths, so it carries TWO tags with the SAME kill
	// identity (match/tick/a/b): trade_kills counts 2, the distinct kill
	// set holds 1. Q's one trade credit is one tag on one kill. This is
	// the fixture the share seeds are pinned against: the fixed numerator
	// counts DISTINCT identities, so P reads 1/1, never 2/1.
	tradeTag := func(seq, tick int, a, b string) {
		exec(`INSERT INTO kill_tags (match_id, seq, tick, round, kind, a_steam, b_steam) VALUES (1, ?, ?, 1, 'trade', ?, ?)`,
			seq, tick, a, b)
	}
	tradeTag(0, 1050, styleP, styleS) // P's one kill, credited twice (two deaths answered)
	tradeTag(1, 1050, styleP, styleS) // same kill identity — collapses under DISTINCT
	tradeTag(2, 1100, styleQ, styleR) // Q's single trade kill
	seedKillCreditAll(t, db)
}

func styleStore(t *testing.T) *store.Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), "style.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() {
		_ = st.CloseRO()
		_ = st.Close()
	})
	seedStyleFixture(t, path)
	storeFlashBlinds(t, st, path, 1, 64)
	stampSeededMatches(t, st, path)
	return st
}

func TestProfileStyleCareerKnownAnswer(t *testing.T) {
	st := styleStore(t)
	cases := []struct {
		name string
		want map[string]*float64
	}{
		{"career_trade_involvement_per_round", clutchDims(
			styleP+"|", 1.0, styleQ+"|", 1.0, styleR+"|", 0.0, styleS+"|", 0.5)},
		{"career_trade_kill_share", clutchDims(
			styleP+"|", 1.0, styleQ+"|", 0.5, styleR+"|", 0.0, styleS+"|", nil)},
		{"career_utility_enabled_kill_share", clutchDims(
			styleP+"|", 2.0/3.0, styleQ+"|", 0.0, styleR+"|", 0.0, styleS+"|", 0.0)},
		{"career_damage_share", clutchDims(
			styleP+"|", 100.0/130.0, styleQ+"|", 30.0/130.0, styleR+"|", 0.875, styleS+"|", 0.125)},
		{"career_assist_share", clutchDims(
			styleP+"|", nil, styleQ+"|", nil, styleR+"|", 0.0, styleS+"|", 1.0)},
	}
	for _, c := range cases {
		expr := clutchRunExpr(t, st, c.name, "", "")
		storeMatchChain(t, st, expr, []int64{1})
		var rows []store.RawMetricRow
		for _, who := range []string{styleP, styleQ, styleR, styleS} {
			rows = append(rows, rawPreviewSteamRows(t, st, expr, who)...)
		}
		wantClutch(t, c.name, clutchValues(rows, ""), c.want)
	}
}

func TestProfileStyleTeamTotalsKnownAnswer(t *testing.T) {
	st := styleStore(t)
	cases := []struct {
		name string
		want map[string]*float64
	}{
		{"match_team_kills", clutchDims(
			styleP+"|", 3, styleQ+"|", 3, styleR+"|", 1, styleS+"|", 1)},
		{"match_team_damage", clutchDims(
			styleP+"|", 130, styleQ+"|", 130, styleR+"|", 80, styleS+"|", 80)},
		{"match_team_assists", clutchDims(
			styleP+"|", 0, styleQ+"|", 0, styleR+"|", 1, styleS+"|", 1)},
	}
	for _, c := range cases {
		expr := clutchRunExpr(t, st, c.name, "", "")
		storeMatchChain(t, st, expr, []int64{1})
		rows := styleMatchRows(t, st, expr)
		wantClutch(t, c.name, clutchValues(rows, ""), c.want)
	}
}

// styleMatchRows runs a match-scope statement that reads metric() for match 1
// through the same rewrite the career preview uses, once the upstream values are stored.
func styleMatchRows(t *testing.T, st *store.Store, expr string) []store.RawMetricRow {
	t.Helper()
	rs := store.RawScope{MatchID: 1}
	g, gperr, err := GateSQL(expr, rawExists(st), rawSuppliedFor(rs))
	if err != nil {
		t.Fatalf("gate %q: %v", expr, err)
	}
	if gperr != nil {
		t.Fatalf("gate %q: %s", expr, gperr.Message)
	}
	var args []any
	for _, b := range g.Binds {
		if b == rawBindMatch {
			args = append(args, sql.Named("match_id", int64(1)))
		}
	}
	cfg, err := st.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	res, err := st.QueryMetric(t.Context(), rewriteRawRefs(expr, g, cfg.RuleVersion), args)
	if err != nil {
		t.Fatalf("run %q: %v", expr, err)
	}
	rows, err := rawResultRows(res)
	if err != nil {
		t.Fatalf("result %q: %v", expr, err)
	}
	return rows
}

// Known-answer test for the career trade rows (the match Trades table's columns,
// career scope). It reuses the style corpus above: one match, opportunities P 2
// (one per answered death — his trade_kills 2 pairs with two opportunities, the
// forced-opportunity rule; tradeopps.go guarantees kills ≤ opps) and 1 for
// Q/R/S, trade kills P 2 Q 1 R 0 S 0, traded deaths P 0 Q 1 R 0 S 1. The style
// fixture leaves attempts and mate deaths at 0, so this test sets them:
//
//	attempts      P 1  Q 1  R 0  S 0
//	mate_deaths   P 1  Q 2  R 0  S 1
//
// One match, so each career sum is the match value. Expected:
//
//	career_trade_opps             P 2  Q 1  R 1  S 1 (P's row carries his two
//	                                opportunities — trade_kills 2 ≤ opps 2)
//	career_trade_kills            P 2  Q 1  R 0  S 0 (P's two trade credits are
//	                                two tags on ONE distinct kill)
//	career_trade_attempt_rate     attempts / opps: P 1 / 2 = 0.5  Q 1.0  R 0.0  S 0.0
//	career_traded_deaths          P 0  Q 1  R 0  S 1
//	career_trade_rate_deaths      traded / mate deaths: P 0 / 1 = 0  Q 1 / 2 = 0.5
//	                              R NULL (no mate deaths)  S 1 / 1 = 1.0
func TestProfileTradeCareerKnownAnswer(t *testing.T) {
	path := filepath.Join(t.TempDir(), "trade.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() {
		_ = st.CloseRO()
		_ = st.Close()
	})
	seedStyleFixture(t, path)
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatalf("open seed conn: %v", err)
	}
	set := map[string]struct{ attempts, mate int }{
		styleP: {1, 1}, styleQ: {1, 2}, styleR: {0, 0}, styleS: {0, 1},
	}
	for steam, v := range set {
		if _, err := db.Exec(`UPDATE match_trade_opps SET attempts = ?, mate_deaths = ? WHERE match_id = 1 AND steam_id = ?`, v.attempts, v.mate, steam); err != nil {
			t.Fatalf("seed attempts: %v", err)
		}
	}
	// The seeded match is a completed one (the analyze stage's stamp), so the
	// analysis-dependent trade metrics below read fresh instead of behind.
	stampReadyAnalyzed(t, st, db)
	_ = db.Close()
	cases := []struct {
		name string
		want map[string]*float64
	}{
		{"career_trade_opps", clutchDims(styleP+"|", 2, styleQ+"|", 1, styleR+"|", 1, styleS+"|", 1)},
		{"career_trade_kills", clutchDims(styleP+"|", 2, styleQ+"|", 1, styleR+"|", 0, styleS+"|", 0)},
		{"career_trade_attempt_rate", clutchDims(styleP+"|", 0.5, styleQ+"|", 1.0, styleR+"|", 0.0, styleS+"|", 0.0)},
		{"career_traded_deaths", clutchDims(styleP+"|", 0, styleQ+"|", 1, styleR+"|", 0, styleS+"|", 1)},
		{"career_trade_rate_deaths", clutchDims(styleP+"|", 0.0, styleQ+"|", 0.5, styleR+"|", nil, styleS+"|", 1.0)},
	}
	for _, c := range cases {
		expr := clutchRunExpr(t, st, c.name, "", "")
		storeMatchChain(t, st, expr, []int64{1})
		var rows []store.RawMetricRow
		for _, who := range []string{styleP, styleQ, styleR, styleS} {
			rows = append(rows, rawPreviewSteamRows(t, st, expr, who)...)
		}
		wantClutch(t, c.name, clutchValues(rows, ""), c.want)
	}
}
