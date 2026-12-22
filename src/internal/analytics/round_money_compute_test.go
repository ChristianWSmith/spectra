package analytics

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// playerRoundMoney reads one match's player_round_stats rows back, keyed by
// player. storetest.PlayerRounds is the shared readback for this table, but
// package analytics cannot import storetest — storetest imports analytics, and
// an import cycle inside a test is refused — so this file carries its own
// narrow copy of the read (the store tests' testFingerprints mirror is the
// same cycle-forced local copy).
func playerRoundMoney(t *testing.T, st *store.Store, matchID int64) map[string]models.PlayerRoundStat {
	t.Helper()
	res, err := st.RunReadOnly(`SELECT steam_id, money_start, equip, spent
		FROM player_round_stats WHERE match_id = ? ORDER BY round, steam_id`,
		[]any{matchID}, 100, 5000)
	if err != nil {
		t.Fatalf("player_round_stats read: %v", err)
	}
	out := map[string]models.PlayerRoundStat{}
	for _, row := range res.Rows {
		sid, _ := row[0].(string)
		start, _ := row[1].(int64)
		equip, _ := row[2].(int64)
		spent, _ := row[3].(int64)
		out[sid] = models.PlayerRoundStat{
			MatchID: matchID, SteamID: sid,
			MoneyStart: int(start), Equip: int(equip), Spent: int(spent),
		}
	}
	return out
}

// TestPlayerRoundMoneyColumnsFromSamples pins the money-column writer
// path END-TO-END (owner ruling 2026-11-18 "implement the per-round
// money data"): extractor-shaped round-end samples (models.RoundPlayerMoney,
// synthetic stand-ins for m_iStartAccount / m_unRoundStartEquipmentValue /
// m_iCashSpentThisRound) flow through SaveExtracted → round_player_money →
// ComputeContextDeferCareer → PlayerRounds into player_round_stats and come back through the
// player_round_stats readback UNCHANGED and non-zero — the values the player report's
// per-round Money start / Equip / Spent columns render. A player-round
// WITHOUT a sample keeps the absence-as-zero default (Xim below).
func TestPlayerRoundMoneyColumnsFromSamples(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "round-money.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	em := tradeFixture()
	em.Match.Path = "/d/round-money.dem"
	em.Match.SHA256 = "sha-round-money"
	// Hand-computed sample values, distinct per column and per player so
	// a swapped column or a stale zero default cannot pass.
	em.RoundMoney = []models.RoundPlayerMoney{
		{Round: 1, SteamID: "A", MoneyStart: 800, Equip: 200, Spent: 650},
		{Round: 1, SteamID: "B", MoneyStart: 16000, Equip: 6500, Spent: 0},
		// X deliberately has NO sample → absence-as-zero.
	}

	id, err := st.CreateMatchRow(em.Match.Path, em.Match.SHA256, 1)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	if err := st.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	cfg := Config{TradeWindowS: 5, Buy: testBuy(20000, 10000), TradeOppDistance: 1000}
	if err := ComputeContextDeferCareer(context.Background(), st, id, cfg, nil); err != nil {
		t.Fatalf("ComputeContextDeferCareer: %v", err)
	}

	byID := playerRoundMoney(t, st, id)
	got, ok := byID["A"]
	if !ok {
		t.Fatalf("no player_round_stats row for A (rows: %d)", len(byID))
	}
	if got.MoneyStart != 800 || got.Equip != 200 || got.Spent != 650 {
		t.Errorf("A money columns = start/equip/spent %d/%d/%d, want 800/200/650 (round-tripped from the sample)",
			got.MoneyStart, got.Equip, got.Spent)
	}
	if b, ok := byID["B"]; !ok {
		t.Error("no player_round_stats row for B")
	} else if b.MoneyStart != 16000 || b.Equip != 6500 || b.Spent != 0 {
		t.Errorf("B money columns = %d/%d/%d, want 16000/6500/0", b.MoneyStart, b.Equip, b.Spent)
	}
	// A spent value of 0 must be the SAMPLE's 0 (B bought nothing), never
	// a lost sample: B's non-zero siblings prove the fold read the row.
	if x, ok := byID["X"]; !ok {
		t.Error("no player_round_stats row for X")
	} else if x.MoneyStart != 0 || x.Equip != 0 || x.Spent != 0 {
		t.Errorf("X money columns = %d/%d/%d, want absence-as-zero (no sample stored)",
			x.MoneyStart, x.Equip, x.Spent)
	}
}
