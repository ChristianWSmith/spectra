package analytics

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// tradeScenario is one round shared by the gate tests: a teamkill followed
// by a revenge teamkill inside the window (which must NOT pair as a trade),
// plus a plain enemy death traded by a teammate (which must).
//
//	tick 100  V (t) teamkills X (t)
//	tick 200  K (t) teamkills V (t)   — revenge, inside every window
//	tick 300  Y (t) kills A (ct)
//	tick 400  B (ct) kills Y (t)      — answers A's death 100 ticks later
func tradeScenario() ([]models.Event, []RoundInfo, []PlayerRef) {
	players := []PlayerRef{
		{SteamID: "A", Name: "Alice", Side: "ct"},
		{SteamID: "B", Name: "Bob", Side: "ct"},
		{SteamID: "K", Name: "Ken", Side: "t"},
		{SteamID: "V", Name: "Val", Side: "t"},
		{SteamID: "X", Name: "Xim", Side: "t"},
		{SteamID: "Y", Name: "Yara", Side: "t"},
	}
	rounds := []RoundInfo{{Number: 1, Winner: "ct"}}
	events := []models.Event{
		ev(0, 100, 1, models.EventKill, "V", "X"), // teamkill
		ev(1, 200, 1, models.EventKill, "K", "V"), // revenge teamkill
		ev(2, 300, 1, models.EventKill, "Y", "A"),
		ev(3, 400, 1, models.EventKill, "B", "Y"), // trade: Y killed A (ct)
	}
	return events, rounds, players
}

// TestKillTagsTeamkillsNeverTrade pins the enemy-kill gate on the trade-kill
// rule: neither the teamkill death (anchor) nor the revenge teamkill (answer)
// may pair, while the enemy control still does.
func TestKillTagsTeamkillsNeverTrade(t *testing.T) {
	events, rounds, players := tradeScenario()
	got := allKillTags(events, rounds, testCfg, players, exactSides(rounds, players))

	var trades []KillTag
	for _, e := range got {
		if e.Kind == KindTrade {
			trades = append(trades, e)
		}
	}
	if len(trades) != 1 {
		t.Fatalf("trade rows = %+v, want exactly the enemy pair B→Y", trades)
	}
	if trades[0].ASteam != "B" || trades[0].BSteam != "Y" {
		t.Errorf("trade row = %+v, want aSteam=B bSteam=Y", trades[0])
	}
}

// allKillTags is the full kill-tag pass of one match, as ComputeContextDeferCareer runs it:
// the pure kill tags (opening, traded, untraded) plus the trade rows of the
// trade-kill rule, sorted. The death positions are synthetic: every death
// tick has the victim dead and every other human alive at one point, so the
// radius never excludes a teammate.
func allKillTags(events []models.Event, rounds []RoundInfo, cfg Config, players []PlayerRef, sides map[int]map[string]string) []KillTag {
	_, trades, answered := tradeOppCounts(events, rounds, sides, testDeathPositions(events, players), players, cfg)
	out := append(KillTags(events, rounds, players, sides, answered), trades...)
	sortKillTags(out)
	return out
}

// testDeathPositions places every human at the origin at each kill tick:
// the victim dead, every other human alive, unless killed at that tick.
func testDeathPositions(events []models.Event, players []PlayerRef) []models.DeathPosition {
	type tk struct{ round, tick int }
	seen := map[tk]map[string]bool{}
	var out []models.DeathPosition
	for _, e := range events {
		if e.Kind != models.EventKill || e.Victim == "" || e.Attacker == "" || e.Attacker == e.Victim {
			continue
		}
		k := tk{e.Round, e.Tick}
		if seen[k] == nil {
			seen[k] = map[string]bool{}
		}
		if seen[k][e.Victim] {
			continue
		}
		seen[k][e.Victim] = true
	}
	for k, dead := range seen {
		for _, p := range players {
			if p.IsBot || p.SteamID == "" {
				continue
			}
			x, y, z := tradeF(0), tradeF(0), tradeF(0)
			out = append(out, models.DeathPosition{Round: k.round, Tick: k.tick, SteamID: p.SteamID, X: x, Y: y, Z: z, Alive: !dead[p.SteamID]})
		}
	}
	return out
}

// TestPlayerRoundsTeamkillDeathNotTraded pins the mirror direction: a
// teamkill death is never "traded" (even when a teammate kills the
// teamkiller inside the window), so KAST "T" never counts a death that no
// credited trade answers; the enemy control death still trades.
func TestPlayerRoundsTeamkillDeathNotTraded(t *testing.T) {
	events, rounds, players := tradeScenario()
	got := testPlayerRounds(events, rounds, players, testCfg, exactSides(rounds, players), nil)
	byID := map[string]PlayerRound{}
	for _, r := range got {
		byID[r.SteamID] = r
	}
	if x := byID["X"]; x.Traded {
		t.Errorf("X (teamkill death) traded = true, want false (KAST T = %v)", x.KAST)
	}
	if a := byID["A"]; !a.Traded {
		t.Errorf("A (enemy death) traded = false, want true (B answered within the window)")
	}
}

// TestComputeTradeKillsDefaultAndConfigurable pins the stored trade kills
// under the one trade-kill rule (tradeopps.go): analytics.ComputeContextDeferCareer writes
// player_stats.trade_kills from the opportunity count. On the fixture B
// kills X 4 s after X killed A, with B a living teammate of A within the
// radius, so B has one trade kill at the default 5 s window and none at 1 s.
// The stored column is read directly after each ComputeContextDeferCareer.
func TestComputeTradeKillsDefaultAndConfigurable(t *testing.T) {
	// File-backed (not :memory:) so the assertions can read the stored
	// column through the store's read-only session.
	st, err := store.Open(filepath.Join(t.TempDir(), "trade.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	id, err := st.CreateMatchRow("/d/trade.dem", "sha-trade-recompute", 1)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	if err := st.SaveExtracted(id, tradeFixture()); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}

	base := func(window float64) Config {
		return Config{TradeWindowS: window, Buy: testBuy(20000, 10000), TradeOppDistance: 1000}
	}
	if err := ComputeContextDeferCareer(context.Background(), st, id, base(5.0), nil); err != nil {
		t.Fatalf("ComputeContextDeferCareer(5s): %v", err)
	}
	at5 := boardTrade(t, st, id)
	if at5["B"] != 1 || at5["A"] != 0 || at5["X"] != 0 {
		t.Errorf("trade_kills@5s = %v, want {A:0 B:1 X:0}", at5)
	}
	// The per-kill chip comes from the same pass: one stored trade row, B's
	// kill of Y (the answer to A's death).
	rows5, _, err := st.GetKillTags(id, KindTrade)
	if err != nil {
		t.Fatalf("GetKillTags(trade): %v", err)
	}
	if len(rows5) != 1 || rows5[0].ASteam != "B" || rows5[0].BSteam != "X" {
		t.Errorf("trade kill tags@5s = %+v, want one row B→X", rows5)
	}

	// Narrow window: the 4 s gap falls outside 1 s → the value changes.
	if err := ComputeContextDeferCareer(context.Background(), st, id, base(1.0), nil); err != nil {
		t.Fatalf("ComputeContextDeferCareer(1s): %v", err)
	}
	at1 := boardTrade(t, st, id)
	if at1["B"] != 0 {
		t.Errorf("trade_kills@1s = %v, want B=0 (4 s gap outside the 1 s window)", at1)
	}
	rows1, _, err := st.GetKillTags(id, KindTrade)
	if err != nil {
		t.Fatalf("GetKillTags(trade)@1s: %v", err)
	}
	if len(rows1) != 0 {
		t.Errorf("trade kill tags@1s = %+v, want none", rows1)
	}
}

// boardTrade projects the stored trade_kills column per player (the raw
// column, read directly).
func boardTrade(t *testing.T, st *store.Store, id int64) map[string]int {
	t.Helper()
	res, err := st.RunReadOnly(
		`SELECT ps.steam_id, (SELECT COUNT(*) FROM trade_kill_tags tk WHERE tk.match_id = ps.match_id AND tk.a_steam = ps.steam_id) FROM player_stats ps WHERE ps.match_id = ?`,
		[]any{id}, 500, 5000)
	if err != nil {
		t.Fatalf("read player_stats.trade_kills: %v", err)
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

// tradeFixture is a synthetic extract: one counted round where X kills A
// (ct) at tick 100 and B (ct) kills X at tick 356 (4 s later — inside the
// default 320-tick/5 s window, outside a 64-tick/1 s window). The extractor
// writes no trade kills, so every PlayerStats row starts at 0.
func tradeFixture() *models.ExtractedMatch {
	return &models.ExtractedMatch{
		Match: models.Match{
			Path: "/d/trade.dem", SHA256: "sha-trade-recompute", Size: 1,
			Map: "de_cache", TickRate: 64, RealRounds: 1,
			ScoreCT: 1, ScoreT: 0, ParserVersion: "v6", ExtractedAt: time.Now(),
		},
		Players: []models.Player{
			{SteamID: "A", Name: "Alice", Side: "ct", FinalStatePresent: true},
			{SteamID: "B", Name: "Bob", Side: "ct", FinalStatePresent: true},
			{SteamID: "X", Name: "Xim", Side: "t", FinalStatePresent: true},
		},
		PlayerStats: []models.PlayerStats{
			{SteamID: "A", Side: "ct", Name: "Alice"},
			{SteamID: "B", Side: "ct", Name: "Bob"},
			{SteamID: "X", Side: "t", Name: "Xim"},
		},
		Rounds: []models.Round{
			{Number: 1, Winner: "ct", StartTick: 0, EndTick: 7200, FreezeEndTick: 64},
		},
		RoundSides: []models.RoundPlayerSide{
			{Round: 1, SteamID: "A", Side: "ct"},
			{Round: 1, SteamID: "B", Side: "ct"},
			{Round: 1, SteamID: "X", Side: "t"},
		},
		Events: []models.Event{
			{Tick: 100, Round: 1, Kind: models.EventKill, Attacker: "X", Victim: "A", Weapon: "ak47"},
			{Tick: 356, Round: 1, Kind: models.EventKill, Attacker: "B", Victim: "X", Weapon: "ak47"},
		},
		// The opportunity input (death_positions): at tick 100 Bob (ct) stands
		// 100u from Alice's death, inside the radius, so he may trade; at tick
		// 356 Xavier's death has no living teammate.
		DeathPositions: []models.DeathPosition{
			{Round: 1, Tick: 100, SteamID: "A", X: tradeF(0), Y: tradeF(0), Z: tradeF(0), Alive: false},
			{Round: 1, Tick: 100, SteamID: "B", X: tradeF(100), Y: tradeF(0), Z: tradeF(0), Alive: true},
			{Round: 1, Tick: 100, SteamID: "X", X: tradeF(500), Y: tradeF(0), Z: tradeF(0), Alive: true},
			{Round: 1, Tick: 356, SteamID: "X", X: tradeF(500), Y: tradeF(0), Z: tradeF(0), Alive: false},
			{Round: 1, Tick: 356, SteamID: "B", X: tradeF(100), Y: tradeF(0), Z: tradeF(0), Alive: true},
		},
	}
}

func tradeF(v float64) *float64 { return &v }

// testKillTags is KillTags under the synthetic death positions of
// testDeathPositions: the answered set comes from tradeOppCounts, as ComputeContextDeferCareer runs it.
func testKillTags(events []models.Event, rounds []RoundInfo, cfg Config, players []PlayerRef, sides map[int]map[string]string) []KillTag {
	_, _, answered := tradeOppCounts(events, rounds, sides, testDeathPositions(events, players), players, cfg)
	return KillTags(events, rounds, players, sides, answered)
}

// testPlayerRounds is PlayerRounds under the synthetic death positions of
// testDeathPositions: the answered set comes from tradeOppCounts, as ComputeContextDeferCareer runs it.
func testPlayerRounds(events []models.Event, rounds []RoundInfo, players []PlayerRef, cfg Config, sides map[int]map[string]string, money map[int]map[string]models.RoundPlayerMoney) []PlayerRound {
	_, _, answered := tradeOppCounts(events, rounds, sides, testDeathPositions(events, players), players, cfg)
	return PlayerRounds(events, rounds, players, sides, money, answered)
}
