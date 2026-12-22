package analytics

// The owner's forced-opportunity scenario (2026-12-06), as a literal
// fixture: A and B are allies, C is an enemy; B and C are close together
// and A is far away from them. C kills A, then B kills C. B's kill answers
// A's death — a trade success — but B stood too far from A's death for the
// radius model to call it an opportunity. Under the forced-opportunity rule
// the pair is tallied as BOTH a forced opportunity and a trade success
// (opps = 1, trade_kills = 1), so B's trade rate is exactly 100% and the
// trade is never dropped. The forced tally fabricates no range data: the
// trade tag carries the kill's own distance (77u, B→C), never a distance
// to A's death position.

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// tradeABCFixture: one counted round — C kills A at tick 1000 (A at the
// origin, B alive 5000u away, far outside the 1000u radius), B kills C at
// tick 1200 (200 ticks later, inside the 320-tick window; the kill's own
// distance is 77u because B and C are close together).
func tradeABCFixture() *models.ExtractedMatch {
	ev := func(tick int, attacker, victim string, dist float64) models.Event {
		return models.Event{Tick: tick, Round: 1, Kind: models.EventKill, Attacker: attacker, Victim: victim, Distance: dist}
	}
	return &models.ExtractedMatch{
		Match: models.Match{
			Path: "/d/trade-abc.dem", SHA256: "sha-trade-abc", Size: 1,
			Map: "de_cache", TickRate: 64, RealRounds: 1,
			ScoreCT: 1, ScoreT: 0, ParserVersion: "v6", ExtractedAt: time.Now(),
		},
		Players: []models.Player{
			{SteamID: "A", Name: "alice", Side: "ct", FinalStatePresent: true},
			{SteamID: "B", Name: "bob", Side: "ct", FinalStatePresent: true},
			{SteamID: "C", Name: "carl", Side: "t", FinalStatePresent: true},
		},
		PlayerStats: []models.PlayerStats{
			{SteamID: "A", Side: "ct", Name: "alice"},
			{SteamID: "B", Side: "ct", Name: "bob"},
			{SteamID: "C", Side: "t", Name: "carl"},
		},
		Rounds: []models.Round{
			{Number: 1, Winner: "ct", StartTick: 64, EndTick: 7200, FreezeEndTick: 64},
		},
		RoundSides: []models.RoundPlayerSide{
			{Round: 1, SteamID: "A", Side: "ct"},
			{Round: 1, SteamID: "B", Side: "ct"},
			{Round: 1, SteamID: "C", Side: "t"},
		},
		Events: []models.Event{
			ev(1000, "C", "A", 900), // C kills A — A far from the B/C cluster
			ev(1200, "B", "C", 77),  // B kills C — the forced trade success
		},
		DeathPositions: []models.DeathPosition{
			// Tick 1000: A dies at the origin; B is alive 5000u away
			// (outside the 1000u radius), C is alive near B.
			{Round: 1, Tick: 1000, SteamID: "A", X: tradePtr(0), Y: tradePtr(0), Z: tradePtr(0), Alive: false},
			{Round: 1, Tick: 1000, SteamID: "B", X: tradePtr(5000), Y: tradePtr(0), Z: tradePtr(0), Alive: true},
			{Round: 1, Tick: 1000, SteamID: "C", X: tradePtr(100), Y: tradePtr(0), Z: tradePtr(0), Alive: true},
			// Tick 1200: C dies beside B; A is already dead (no row).
			{Round: 1, Tick: 1200, SteamID: "C", X: tradePtr(100), Y: tradePtr(0), Z: tradePtr(0), Alive: false},
			{Round: 1, Tick: 1200, SteamID: "B", X: tradePtr(5000), Y: tradePtr(0), Z: tradePtr(0), Alive: true},
		},
	}
}

// seedTradeABC stores the A/B/C fixture and returns the store and match id.
func seedTradeABC(t *testing.T) (*store.Store, int64) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "trade-abc.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	id, err := st.CreateMatchRow("/d/trade-abc.dem", "sha-trade-abc", 1)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	if err := st.SaveExtracted(id, tradeABCFixture()); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	return st, id
}

// TestTradeForcedOpportunityABCScenario pins the owner's scenario: B's
// out-of-range kill of C is tallied as BOTH a forced opportunity and a
// trade success (both tallies exactly 1, forced provenance recorded), the
// victim side already records A's death as traded, and every trade rate
// stays ≤ 100% (B's is exactly 1.0). Re-running ComputeContextDeferCareer rewrites the same
// rows — the tally is deterministic, never summed.
func TestTradeForcedOpportunityABCScenario(t *testing.T) {
	st, id := seedTradeABC(t)
	if err := ComputeContextDeferCareer(context.Background(), st, id, tradeRuleCfg(1000), nil); err != nil {
		t.Fatalf("ComputeContextDeferCareer: %v", err)
	}

	// B: the forced pair — one opportunity and one success, both counted.
	checkTrade(t, st, "B", wantTrade{opps: 1, attempts: 0, kills: 1, traded: 0, mate: 0})
	// A: no opportunity (he is the victim), his death answered by B.
	checkTrade(t, st, "A", wantTrade{opps: 0, attempts: 0, kills: 0, traded: 1, mate: 1})
	// C: his own death has no teammate to answer it.
	checkTrade(t, st, "C", wantTrade{})

	// Forced provenance: exactly B's one opportunity is recorded as forced.
	for _, row := range forcedRows(t, st, id) {
		if row.sid != "B" || row.n != 1 {
			t.Errorf("forced row = {%s %d}, want {B 1}", row.sid, row.n)
		}
	}
	if n := len(forcedRows(t, st, id)); n != 1 {
		t.Errorf("forced rows = %d, want 1 (only B's out-of-range success)", n)
	}

	// The trade tag carries the KILL's own distance (77u, B→C) — a forced
	// tally fabricates no range data, never a distance to A's death.
	tags, _, err := st.GetKillTags(id, KindTrade)
	if err != nil {
		t.Fatalf("GetKillTags(trade): %v", err)
	}
	if len(tags) != 1 {
		t.Fatalf("trade tags = %d, want 1", len(tags))
	}
	if tg := tags[0]; tg.ASteam != "B" || tg.BSteam != "C" || tg.Tick != 1200 || tg.Distance != 77 {
		t.Errorf("trade tag = %+v, want B→C at tick 1200 with the kill's own distance 77", tg)
	}

	// Rate ≤ 100% by construction: B's success carries its opportunity, so
	// kills ÷ opps is exactly 1.0 for him and 0/NULL for the others.
	assertTradeRatesAtMostOne(t, st, id)

	// Determinism: a second ComputeContextDeferCareer rewrites the same rows (replace, not sum).
	if err := ComputeContextDeferCareer(context.Background(), st, id, tradeRuleCfg(1000), nil); err != nil {
		t.Fatalf("ComputeContextDeferCareer (second run): %v", err)
	}
	checkTrade(t, st, "B", wantTrade{opps: 1, attempts: 0, kills: 1, traded: 0, mate: 0})
	if n := len(forcedRows(t, st, id)); n != 1 {
		t.Errorf("forced rows after re-run = %d, want 1", n)
	}
}

// forcedRow is one match_trade_forced_opps row.
type forcedRow struct {
	sid string
	n   int
}

// forcedRows reads the match's forced-opportunity provenance rows.
func forcedRows(t *testing.T, st *store.Store, id int64) []forcedRow {
	t.Helper()
	res, err := st.RunReadOnly(
		`SELECT steam_id, forced_opps FROM match_trade_forced_opps WHERE match_id = ?`, []any{id}, 100, 5000)
	if err != nil {
		t.Fatalf("read match_trade_forced_opps: %v", err)
	}
	out := make([]forcedRow, 0, len(res.Rows))
	for _, r := range res.Rows {
		sid, _ := r[0].(string)
		n, _ := r[1].(int64)
		out = append(out, forcedRow{sid: sid, n: int(n)})
	}
	return out
}

// assertTradeRatesAtMostOne runs the store's own match_trade_rate builtin
// over the match and fails on any value above 1.0 — the invariant the
// forced-opportunity rule guarantees for every opportunity-denominated
// trade rate.
func assertTradeRatesAtMostOne(t *testing.T, st *store.Store, id int64) {
	t.Helper()
	m, err := st.GetMetricByName("match_trade_rate")
	if err != nil {
		t.Fatalf("GetMetricByName(match_trade_rate): %v", err)
	}
	expr := m.RunExpr
	if expr == "" {
		expr = m.Expr
	}
	q := "SELECT subject_key, value FROM (" + strings.ReplaceAll(expr, ":match_id", "?") + ")"
	res, err := st.RunReadOnly(q, []any{id}, 500, 0)
	if err != nil {
		t.Fatalf("run match_trade_rate: %v", err)
	}
	for _, row := range res.Rows {
		v, ok := row[1].(float64)
		if !ok {
			continue // NULL (no opportunities) renders as no value
		}
		if v > 1.0 {
			t.Errorf("match_trade_rate[%v] = %v, want ≤ 1.0", row[0], v)
		}
	}
}
