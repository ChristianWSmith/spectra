package analytics

// Trade counts (DESIGN 4.4) on one synthetic counted round, written through
// the real ComputeContextDeferCareer path: an inside teammate (100u) and an outside one
// (1500u) for the same death, a dead teammate that must not count, an
// attempt and a trade kill inside the 5 s window, the 1000u boundary, the
// write path under ComputeForBatch, and the radius re-run.
//
// Ticks at the default 64 tick rate: the window is 320 ticks.
//
// Players: ct = alice(100), bob(101), carl(102), dan(103); t = xavier(200),
// yuri(201). Round 1 (counted):
//   tick 900   X kills dan (ct). Alive: alice at 0u, bob at 500u, carl at
//              1500u (outside). Dan's death position is the origin.
//   tick 950   alice damages X.
//   tick 1000  X kills alice. Alive ct: bob at 500u; dan is dead (no row),
//              carl at 1500u (outside).
//   tick 1100  bob damages X.
//   tick 1200  bob kills X. X's death position is the origin; yuri at 10u.

import (
	"context"
	"fmt"
	"math"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/metrics"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

func tradePtr(v float64) *float64 { return &v }

// tradeRuleDP is one death_positions row at a tick.
func tradeRuleDP(tick int, sid string, x, y float64, alive bool) models.DeathPosition {
	return models.DeathPosition{
		Round: 1, Tick: tick, SteamID: sid,
		X: tradePtr(x), Y: tradePtr(y), Z: tradePtr(0), Alive: alive,
	}
}

// tradeRuleFixture is the synthetic match described above.
func tradeRuleFixture() *models.ExtractedMatch {
	ev := func(tick int, kind, attacker, victim string) models.Event {
		return models.Event{Tick: tick, Round: 1, Kind: kind, Attacker: attacker, Victim: victim}
	}
	return &models.ExtractedMatch{
		Match: models.Match{
			Path: "/d/trade-rule.dem", SHA256: "sha-trade-rule", Size: 1,
			Map: "de_cache", TickRate: 64, RealRounds: 1,
			ScoreCT: 1, ScoreT: 0, ParserVersion: "v6", ExtractedAt: time.Now(),
		},
		Players: []models.Player{
			{SteamID: "100", Name: "alice", Side: "ct", FinalStatePresent: true},
			{SteamID: "101", Name: "bob", Side: "ct", FinalStatePresent: true},
			{SteamID: "102", Name: "carl", Side: "ct", FinalStatePresent: true},
			{SteamID: "103", Name: "dan", Side: "ct", FinalStatePresent: true},
			{SteamID: "200", Name: "xavier", Side: "t", FinalStatePresent: true},
			{SteamID: "201", Name: "yuri", Side: "t", FinalStatePresent: true},
		},
		PlayerStats: []models.PlayerStats{
			{SteamID: "100", Side: "ct", Name: "alice"},
			{SteamID: "101", Side: "ct", Name: "bob"},
			{SteamID: "102", Side: "ct", Name: "carl"},
			{SteamID: "103", Side: "ct", Name: "dan"},
			{SteamID: "200", Side: "t", Name: "xavier"},
			{SteamID: "201", Side: "t", Name: "yuri"},
		},
		Rounds: []models.Round{
			{Number: 1, Winner: "ct", StartTick: 64, EndTick: 7200, FreezeEndTick: 64},
		},
		RoundSides: []models.RoundPlayerSide{
			{Round: 1, SteamID: "100", Side: "ct"},
			{Round: 1, SteamID: "101", Side: "ct"},
			{Round: 1, SteamID: "102", Side: "ct"},
			{Round: 1, SteamID: "103", Side: "ct"},
			{Round: 1, SteamID: "200", Side: "t"},
			{Round: 1, SteamID: "201", Side: "t"},
		},
		Events: []models.Event{
			ev(900, models.EventKill, "200", "103"),
			ev(950, models.EventDamage, "100", "200"),
			ev(1000, models.EventKill, "200", "100"),
			ev(1100, models.EventDamage, "101", "200"),
			ev(1200, models.EventKill, "101", "200"),
		},
		DeathPositions: []models.DeathPosition{
			// Tick 900: dan dies at the origin; alice 0u, bob 500u, carl 1500u.
			tradeRuleDP(900, "103", 0, 0, false),
			tradeRuleDP(900, "100", 0, 0, true),
			tradeRuleDP(900, "101", 500, 0, true),
			tradeRuleDP(900, "102", 1500, 0, true),
			tradeRuleDP(900, "200", 10, 0, true),
			tradeRuleDP(900, "201", 10, 0, true),
			// Tick 1000: alice dies at the origin; dan is dead (no row).
			tradeRuleDP(1000, "100", 0, 0, false),
			tradeRuleDP(1000, "101", 500, 0, true),
			tradeRuleDP(1000, "102", 1500, 0, true),
			tradeRuleDP(1000, "200", 10, 0, true),
			tradeRuleDP(1000, "201", 10, 0, true),
			// Tick 1200: xavier dies at the origin; yuri 10u away.
			tradeRuleDP(1200, "200", 0, 0, false),
			tradeRuleDP(1200, "101", 500, 0, true),
			tradeRuleDP(1200, "102", 1500, 0, true),
			tradeRuleDP(1200, "201", 10, 0, true),
		},
	}
}

// seedTradeRule stores the fixture under a unique path and returns the store
// and match id.
func seedTradeRule(t *testing.T) (*store.Store, int64) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "trade-rule.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	id, err := st.CreateMatchRow("/d/trade-rule.dem", "sha-trade-rule", 1)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	if err := st.SaveExtracted(id, tradeRuleFixture()); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	// The pooled share reads this match's rows only while it is ready (only
	// ready matches count), the way an import leaves it.
	if err := st.SetMatchStatus(id, models.StatusReady, ""); err != nil {
		t.Fatalf("SetMatchStatus: %v", err)
	}
	// The freshness predicates compare a match's derivation stamps against the
	// PUBLISHED fingerprints (the service publishes them at startup), so a
	// fixture store needs that publish too: without it every stamped match
	// reads behind and the metric('…') input below serves nothing.
	if err := PublishLiveFingerprints(st); err != nil {
		t.Fatalf("PublishLiveFingerprints: %v", err)
	}
	return st, id
}

func tradeRuleCfg(distance int) Config {
	return Config{
		TradeWindowS: 5, Buy: testBuy(20000, 10000),
		TradeOppDistance: distance}
}

// TestTradeKillShareDistinctAtMostOne pins the profile Trade-kill share
// (career_trade_kill_share) over the bob fixture — the case where the
// OLD numerator (the sum of player_stats.trade_kills, credited per ANSWERED
// DEATH) read 2/1 = 200%: bob's ONE kill of X answered both dan's and
// alice's deaths (checkTrade pins trade_kills = 2 above), so the per-death
// sum doubled a single kill. The fixed seed counts DISTINCT trade-tagged
// kills (match/tick/attacker/victim identity in kill_tags), so the share is
// exactly the distinct ratio 1/1 and ≤ 100% by construction: the numerator
// is a subset of the denominator's kill set. The opportunity-denominated
// rate guard is TestTradeRateNoMinimum above; this is its kill-denominated
// twin. The share reads metric('match_kills'), so that input is stored
// through the production run first.
func TestTradeKillShareDistinctAtMostOne(t *testing.T) {
	st, id := seedTradeRule(t)
	// The analysis must run under the LIVE published fingerprints: a match
	// stamped under anything else reads its analysis as still pending, and
	// every analysis-dependent match row (the metric() input below included)
	// reads behind instead of fresh.
	runCfg := tradeRuleCfg(1000)
	if err := ComputeContextDeferCareer(context.Background(), st, id, runCfg, nil); err != nil {
		t.Fatalf("ComputeContextDeferCareer: %v", err)
	}
	ctx := context.Background()
	km, err := st.GetMetricByName("match_kills")
	if err != nil {
		t.Fatalf("GetMetricByName(match_kills): %v", err)
	}
	if err := metrics.RunRaw(ctx, st, km.ID, km.Version, km.RunExpr, store.RawScope{MatchID: id}); err != nil {
		t.Fatalf("store match_kills: %v", err)
	}
	// The deferred pass owns no career rollup; the career_* value read below needs it.
	if err := careerRebuildForTest(ctx, st, id); err != nil {
		t.Fatalf("career rebuild: %v", err)
	}
	share, err := st.GetMetricByName("career_trade_kill_share")
	if err != nil {
		t.Fatalf("GetMetricByName(career_trade_kill_share): %v", err)
	}
	if err := metrics.RunRaw(ctx, st, share.ID, share.Version, share.RunExpr, store.RawScope{SteamID: "101"}); err != nil {
		t.Fatalf("run career_trade_kill_share: %v", err)
	}
	vals, err := st.GetMetricValuesForPlayer("101", []int64{share.ID})
	if err != nil {
		t.Fatalf("read share value: %v", err)
	}
	if len(vals) != 1 || vals[0].Value == nil {
		t.Fatalf("share rows = %d, want exactly one non-NULL row for bob", len(vals))
	}
	got := *vals[0].Value
	// The distinct ratio: one distinct trade-tagged kill (two kill_tags rows
	// share bob's kill identity) over bob's one kill.
	if got != 1.0 {
		t.Errorf("career_trade_kill_share[bob] = %v, want 1.0 (1 distinct trade kill / 1 kill; the old per-death sum read 2/1 = 200%%)", got)
	}
	if got > 1.0 {
		t.Errorf("career_trade_kill_share[bob] = %v, want ≤ 1.0 — the share must never top 100%%", got)
	}
}

// storedTrade reads one player's stored count with the given SQL, which
// takes the steam id and returns one integer. Absent rows read as 0.
func storedTrade(t *testing.T, st *store.Store, query, sid string) int {
	t.Helper()
	res, err := st.RunReadOnly(query, []any{sid}, 1, 0)
	if err != nil {
		t.Fatalf("stored read (%s): %v", sid, err)
	}
	if len(res.Rows) != 1 {
		t.Fatalf("stored read (%s): %d rows, want 1", sid, len(res.Rows))
	}
	switch v := res.Rows[0][0].(type) {
	case int64:
		return int(v)
	case float64:
		return int(v)
	case nil:
		return 0
	default:
		t.Fatalf("stored read (%s): unexpected value %T (%v)", sid, v, v)
		return 0
	}
}

const (
	qOpps     = `SELECT COALESCE(SUM(opps), 0) FROM match_trade_opps WHERE steam_id = ?`
	qAttempts = `SELECT COALESCE(SUM(attempts), 0) FROM match_trade_opps WHERE steam_id = ?`
	qTraded   = `SELECT COALESCE(SUM(traded), 0) FROM match_trade_opps WHERE steam_id = ?`
	qMate     = `SELECT COALESCE(SUM(mate_deaths), 0) FROM match_trade_opps WHERE steam_id = ?`
	qKills    = `SELECT COUNT(*) FROM trade_kill_tags WHERE a_steam = ?`
)

// wantTrade is one player's expected stored counts.
type wantTrade struct{ opps, attempts, kills, traded, mate int }

func checkTrade(t *testing.T, st *store.Store, sid string, want wantTrade) {
	t.Helper()
	got := wantTrade{
		opps:     storedTrade(t, st, qOpps, sid),
		attempts: storedTrade(t, st, qAttempts, sid),
		kills:    storedTrade(t, st, qKills, sid),
		traded:   storedTrade(t, st, qTraded, sid),
		mate:     storedTrade(t, st, qMate, sid),
	}
	if got != want {
		t.Errorf("player %s: stored %+v, want %+v", sid, got, want)
	}
}

// TestTradeRule pins every stored count on the synthetic round at 1000u.
//   - alice: opportunity for dan's death (0u), attempt (damage at 950), her
//     own death answered by bob (traded), with bob alive (mate death).
//   - bob: opportunity for both deaths (500u each), attempt and trade kill in
//     both windows, no death of his own.
//   - carl: 1500u from both deaths, never an opportunity: no row.
//   - dan: death answered by bob inside the window (traded), with teammates
//     alive (mate death), never an opportunity.
//   - xavier: his death at 1200 has yuri alive 10u away (mate death); the
//     answer is none (traded 0).
//   - yuri: opportunity for xavier's death (10u), no attempt, no kill.
func TestTradeRule(t *testing.T) {
	st, id := seedTradeRule(t)
	if err := ComputeContextDeferCareer(context.Background(), st, id, tradeRuleCfg(1000), nil); err != nil {
		t.Fatalf("ComputeContextDeferCareer: %v", err)
	}
	checkTrade(t, st, "100", wantTrade{opps: 1, attempts: 1, kills: 0, traded: 1, mate: 1})
	checkTrade(t, st, "101", wantTrade{opps: 2, attempts: 2, kills: 2, traded: 0, mate: 0})
	checkTrade(t, st, "102", wantTrade{})
	checkTrade(t, st, "103", wantTrade{opps: 0, attempts: 0, kills: 0, traded: 1, mate: 1})
	checkTrade(t, st, "200", wantTrade{opps: 0, attempts: 0, kills: 0, traded: 0, mate: 1})
	checkTrade(t, st, "201", wantTrade{opps: 1, attempts: 0, kills: 0, traded: 0, mate: 0})
}

// TestTradeDeadTeammateNeverOpportunity: dan is dead at tick 1000, so he is
// not an opportunity for alice's death even though he stands at the origin.
// His count stays 0 with a row for his own traded death and mate death.
func TestTradeDeadTeammateNeverOpportunity(t *testing.T) {
	st, id := seedTradeRule(t)
	if err := ComputeContextDeferCareer(context.Background(), st, id, tradeRuleCfg(1000), nil); err != nil {
		t.Fatalf("ComputeContextDeferCareer: %v", err)
	}
	if n := storedTrade(t, st, qOpps, "103"); n != 0 {
		t.Errorf("dan (dead at alice's death) opps = %d, want 0", n)
	}
}

// TestTradeOutsideRadiusNotCounted: carl at 1500u never gains an opportunity
// from position alone, and at a 400u radius bob's 500u teammate position
// drops out of the radius model too — but bob's window kill of X still
// counts: a success without an opportunity is a FORCED opportunity (owner,
// 2026-12-06), tallied as both an opportunity and a trade success. Bob's
// one kill answers both dan's and alice's deaths (both inside the window),
// so both pairs are forced: opps = 2, kills = 2, attempts = 0 (attempts
// come from radius-model opportunities only).
func TestTradeRadiusGate(t *testing.T) {
	st, id := seedTradeRule(t)
	if err := ComputeContextDeferCareer(context.Background(), st, id, tradeRuleCfg(1000), nil); err != nil {
		t.Fatalf("ComputeContextDeferCareer: %v", err)
	}
	if n := storedTrade(t, st, qOpps, "102"); n != 0 {
		t.Errorf("carl (1500u) opps = %d, want 0", n)
	}

	// Re-run under a 400u radius: bob (500u) leaves the radius-model
	// opportunities, alice (0u) stays. The rows are rewritten, not summed.
	// Bob's kill of X is out of range for both deaths it answers — forced
	// opportunities now, never dropped.
	if err := ComputeContextDeferCareer(context.Background(), st, id, tradeRuleCfg(400), nil); err != nil {
		t.Fatalf("ComputeContextDeferCareer at 400u: %v", err)
	}
	checkTrade(t, st, "101", wantTrade{opps: 2, attempts: 0, kills: 2, traded: 0, mate: 0})
	checkTrade(t, st, "100", wantTrade{opps: 1, attempts: 1, kills: 0, traded: 1, mate: 1})
}

// TestTradeBatchTwinWritesSameRows: ComputeForBatch writes the same rows.
func TestTradeBatchTwinWritesSameRows(t *testing.T) {
	st, id := seedTradeRule(t)
	if err := ComputeForBatch(st, id, tradeRuleCfg(1000)); err != nil {
		t.Fatalf("ComputeForBatch: %v", err)
	}
	checkTrade(t, st, "101", wantTrade{opps: 2, attempts: 2, kills: 2, traded: 0, mate: 0})
}

// TestTradeRateNoMinimum: the stored Trade success % builtin has no sample
// minimum (owner ruling 2026-11-28). Every player in the synthetic round has at most
// two trade opportunities, so each one with opportunities shows trade kills ÷ opps
// (from the stored sums, not the metric's SQL) and each one with none is NULL. The
// metric runs from the store's own builtin SQL, not a copy of it.
func TestTradeRateNoMinimum(t *testing.T) {
	st, id := seedTradeRule(t)
	if err := ComputeContextDeferCareer(context.Background(), st, id, tradeRuleCfg(1000), nil); err != nil {
		t.Fatalf("ComputeContextDeferCareer: %v", err)
	}
	m, err := st.GetMetricByName("match_trade_rate")
	if err != nil {
		t.Fatalf("GetMetricByName(trade_rate): %v", err)
	}
	expr := m.RunExpr
	if expr == "" {
		expr = m.Expr
	}
	// typeof() reports the SQL storage class: the read surfaces render NULL as
	// an empty string, so the class is the only unambiguous signal.
	q := "SELECT subject_key, typeof(value), value FROM (" + strings.ReplaceAll(expr, ":match_id", "?") + ")"
	res, err := st.RunReadOnly(q, []any{id}, 500, 0)
	if err != nil {
		t.Fatalf("run trade_rate: %v", err)
	}
	if len(res.Rows) == 0 {
		t.Fatal("trade_rate returned no rows")
	}
	shown := 0
	for _, row := range res.Rows {
		sid := fmt.Sprint(row[0])
		opps := storedTrade(t, st, qOpps, sid)
		if opps == 0 {
			if row[1] != "null" {
				t.Errorf("trade_rate[%s] storage class = %v, want null with no opportunities", sid, row[1])
			}
			continue
		}
		shown++
		if row[1] != "real" {
			t.Errorf("trade_rate[%s] storage class = %v, want real (%d opportunities)", sid, row[1], opps)
			continue
		}
		want := float64(storedTrade(t, st, qKills, sid)) / float64(opps)
		got, err := strconv.ParseFloat(fmt.Sprint(row[2]), 64)
		if err != nil || math.Abs(got-want) > 1e-9 {
			t.Errorf("trade_rate[%s] = %v, want %v (kills ÷ %d opportunities)", sid, row[2], want, opps)
		}
	}
	if shown == 0 {
		t.Error("no player had a trade opportunity, so no value was checked")
	}
}
