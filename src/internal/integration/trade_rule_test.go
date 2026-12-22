package integration_test

// Trade-kill rule acceptance (tradeopps.go, the ONE definition of a trade
// kill): a death is traded when a living human teammate of the victim,
// within cfg.TradeOppDistance (default 1000u) of the death position,
// killed the killer within cfg.TradeWindowS (default 5 s) after the death.
// analytics.ComputeContextDeferCareer is the only writer of player_stats.trade_kills; the
// extractor writes none.

import (
	"bytes"
	"context"
	"io"
	"os"
	"testing"

	"github.com/klauspost/compress/zstd"

	"github.com/ChristianWSmith/spectra/internal/analytics"
	"github.com/ChristianWSmith/spectra/internal/extract"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// goldenTradeKills is the stored trade_kills of the golden demo under the
// default rule (5 s window, 1000u radius), per SteamID. Its total is 35:
// 30 radius-model credited successes plus 5 FORCED opportunities (owner,
// 2026-12-06 — a window kill with no opportunity counted, tallied as both
// a success and an opportunity; was 30 before the rule, when those 5 were
// dropped from both tallies).
var goldenTradeKills = map[string]int{
	"76561197968389863": 6,
	"76561198050922008": 3,
	"76561198061660686": 7,
	"76561198136696922": 1,
	"76561198210730700": 4,
	"76561198296382419": 4,
	"76561198296417934": 1,
	"76561198372023214": 4,
	"76561198386265483": 3,
	"76561199063899602": 2,
}

// TestTradeKillsOpportunityRuleOnDemo pins the stored trade kills of the
// golden demo under the opportunity rule: the extractor stores none, and
// analytics.ComputeContextDeferCareer at the default config writes the per-player counts
// below (total 35 = 30 radius-credited + 5 forced); a 1 s window changes
// them (configurability end-to-end).
// Skipped under -short / without the LFS demo, like TestGolden.
func TestTradeKillsOpportunityRuleOnDemo(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping golden-demo parse in -short mode")
	}
	if skip, reason := shouldSkip(demoPath); skip {
		t.Skip(reason)
	}

	f, err := os.Open(demoPath) //nolint:gosec // path is the fixed repo-root golden demo
	if err != nil {
		t.Fatalf("open golden demo: %v", err)
	}
	defer func() { _ = f.Close() }()
	head := make([]byte, len(zstdMagic))
	if _, err := io.ReadFull(f, head); err != nil {
		t.Fatalf("sniff demo magic: %v", err)
	}
	reader := io.MultiReader(bytes.NewReader(head), f)
	if bytes.Equal(head, zstdMagic[:]) {
		zr, zerr := zstd.NewReader(reader)
		if zerr != nil {
			t.Fatalf("zstd.NewReader: %v", zerr)
		}
		defer zr.Close()
		reader = zr
	}
	m, err := extract.Parse(context.Background(), reader, extract.ParseOptions{})
	if err != nil {
		t.Fatalf("extract.Parse: %v", err)
	}

	st, err := store.Open(t.TempDir() + "/trade.db")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = st.Close() }()
	id, err := st.CreateMatchRow("golden-trade", "sha-golden-trade", 0)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	if err := st.SaveExtracted(id, m); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}

	// The extractor writes no trade kill rows: trade_kill_tags is empty before ComputeContextDeferCareer.
	pre, err := st.RunReadOnly(`SELECT COUNT(*) FROM trade_kill_tags WHERE match_id = ?`, []any{id}, 1, 0)
	if err != nil {
		t.Fatalf("count trade_kill_tags before ComputeContextDeferCareer: %v", err)
	}
	if n, _ := pre.Rows[0][0].(int64); n != 0 {
		t.Errorf("extractor stored %d trade kill rows, want 0 (ComputeContextDeferCareer is the only writer)", n)
	}

	// Default config: the stored value is the opportunity rule's count.
	cfg := analytics.ConfigFrom(models.AnalysisConfig{
		TradeWindowS:     models.DefaultTradeWindowS,
		TradeOppDistance: models.DefaultTradeOppDistance}, defaultBuy(), 0)
	if err := analytics.ComputeContextDeferCareer(context.Background(), st, id, cfg, nil); err != nil {
		t.Fatalf("analytics.ComputeContextDeferCareer(default): %v", err)
	}
	got := tradeKillsByPlayer(t, st, id)
	var total int
	for _, n := range got {
		total += n
	}
	// Total 35 at the default 5 s window and 1000u radius: one per credited
	// opportunity (the rule counts opportunities, not distinct kills),
	// plus the 5 forced opportunities — window successes the radius model
	// did not credit, tallied as both a success and an opportunity
	// (owner, 2026-12-06; was 30 when they were dropped).
	if total != 35 {
		t.Errorf("trade_kills total = %d, want 35 (opportunity rule + forced, default config)", total)
	}

	// The per-kill chips come from the same pass: the stored trade kill tag
	// rows sum to the per-player trade_kills for every player.
	chips, _, err := st.GetKillTags(id, analytics.KindTrade)
	if err != nil {
		t.Fatalf("GetKillTags(trade): %v", err)
	}
	chipsBy := map[string]int{}
	for _, c := range chips {
		chipsBy[c.ASteam]++
	}
	if len(chips) != total {
		t.Errorf("trade kill tag rows = %d, want %d (one per credited opportunity)", len(chips), total)
	}
	for sid, n := range got {
		if chipsBy[sid] != n {
			t.Errorf("player %s: trade kill chips = %d, trade_kills = %d (must come from one pass)", sid, chipsBy[sid], n)
		}
	}
	for sid, want := range goldenTradeKills {
		if got[sid] != want {
			t.Errorf("player %s: trade_kills = %d, want %d (opportunity rule, default config)", sid, got[sid], want)
		}
	}
	if len(got) != len(goldenTradeKills) {
		t.Errorf("trade_kills players = %d, want %d", len(got), len(goldenTradeKills))
	}

	// Non-default window: the values must follow the config.
	cfg.TradeWindowS = 1.0
	if err := analytics.ComputeContextDeferCareer(context.Background(), st, id, cfg, nil); err != nil {
		t.Fatalf("analytics.ComputeContextDeferCareer(1s): %v", err)
	}
	narrow := tradeKillsByPlayer(t, st, id)
	var narrowTotal int
	changed := false
	for sid, n := range narrow {
		narrowTotal += n
		if n != goldenTradeKills[sid] {
			changed = true
		}
	}
	if !changed {
		t.Errorf("TradeWindowS 1s produced identical trade_kills (%d total) — window not applied", narrowTotal)
	}
	// 16 at the 1 s window (the default is 35): one forced success lands
	// inside the narrow window too.
	if narrowTotal != 16 {
		t.Errorf("trade_kills total at 1s = %d, want 16", narrowTotal)
	}
	t.Logf("trade_kills: default total=%d, 1s total=%d", total, narrowTotal)
}

// tradeKillsByPlayer counts the stored trade kill rows (trade_kill_tags, the
// rows a player made the trade kill with) per SteamID — the scoreboard DTO no
// longer carries the seed-backed passthroughs (2026-11-18), so the raw rows
// are read directly.
func tradeKillsByPlayer(t *testing.T, st *store.Store, id int64) map[string]int {
	t.Helper()
	res, err := st.RunReadOnly(
		`SELECT ps.steam_id, (SELECT COUNT(*) FROM trade_kill_tags tk WHERE tk.match_id = ps.match_id AND tk.a_steam = ps.steam_id) FROM player_stats ps WHERE ps.match_id = ?`,
		[]any{id}, 500, 5000)
	if err != nil {
		t.Fatalf("read the trade kill rows: %v", err)
	}
	out := map[string]int{}
	for _, row := range res.Rows {
		sid, ok := row[0].(string)
		if !ok {
			t.Fatalf("trade_kills row = %#v, want (steam_id, count)", row)
		}
		n, ok := row[1].(int64)
		if !ok {
			t.Fatalf("trade_kills value = %T (%v), want an integer", row[1], row[1])
		}
		out[sid] = int(n)
	}
	return out
}
