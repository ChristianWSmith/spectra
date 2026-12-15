package report

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/analytics"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
	"github.com/ChristianWSmith/spectra/internal/store/storetest"
)

// seedKillCredit writes the match's kill_credit rows the way the analyze
// pass does (analytics.KillCredit over the stored events and round sides), so
// the kill, death and assist reads see the credit a real match stores. The
// event seq is the slice index SaveExtracted numbers them with.
func seedKillCredit(t *testing.T, st *store.Store, matchID int64, events []models.Event) {
	t.Helper()
	evs := make([]models.Event, len(events))
	for i, e := range events {
		e.Seq = i
		evs[i] = e
	}
	sides, err := st.GetRoundPlayerSides(matchID)
	if err != nil {
		t.Fatalf("GetRoundPlayerSides: %v", err)
	}
	credits := analytics.KillCredit(evs, sides)
	if err := st.WriteDerivation(matchID, "KillCredit", "seed", func(tx *sql.Tx) error { return store.ReplaceKillCreditTx(tx, matchID, credits) }); err != nil {
		t.Fatalf("ReplaceKillCredit: %v", err)
	}
	if err := st.WriteDerivation(matchID, "DamageCredit", "seed", func(tx *sql.Tx) error {
		return store.ReplaceDamageCreditTx(tx, matchID, analytics.DamageCredit(evs, sides, credits))
	}); err != nil {
		t.Fatalf("ReplaceDamageCredit: %v", err)
	}
	rounds, err := st.GetRoundInfos(matchID)
	if err != nil {
		t.Fatalf("GetRoundInfos: %v", err)
	}
	players, err := st.GetPlayerRefs(matchID)
	if err != nil {
		t.Fatalf("GetPlayerRefs: %v", err)
	}
	if err := st.WriteDerivation(matchID, "Clutches", "seed", func(tx *sql.Tx) error {
		return store.ReplaceClutchesTx(tx, matchID, analytics.Clutches(evs, credits, sides, rounds, players))
	}); err != nil {
		t.Fatalf("ReplaceClutches: %v", err)
	}
	if err := st.WriteDerivation(matchID, "AliveCounts", "seed", func(tx *sql.Tx) error {
		return store.ReplaceAliveCountsTx(tx, matchID, analytics.AliveCounts(evs, credits, sides, rounds))
	}); err != nil {
		t.Fatalf("ReplaceAliveCounts: %v", err)
	}
}

// seedMatch builds a hand-made match fixture: 10 players (5 per side),
// 5 rounds, kills, economy rows and per-round stats — enough surface for
// the report templates without a demo or the M5 seed (G1-owned).
func seedMatch(t *testing.T, st *store.Store) int64 {
	t.Helper()
	id, err := st.CreateMatchRow("/demos/fixture.dem", "sha-fixture-report", 42)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	em := &models.ExtractedMatch{
		Match: models.Match{
			Map: "De_Mirage", PatchVersion: 14000, TickRate: 64,
			DurationTicks: 2000, PlaybackTimeS: 31.25, Frames: 2000,
			ServerName: "fixture-server", ClientName: "GOTV", GameDir: "csgo",
			RealRounds: 5, ScoreCT: 3, ScoreT: 2, WinnerTeam: "ct",
			EntityClasses: 220, EndEntityCount: 80, ParserVersion: "vtest-1",
			ExtractedAt: time.Date(2026, 10, 31, 12, 0, 0, 0, time.UTC),
			ParseMS:     99, WarningsCount: 1,
		},
		Teams: []models.Team{
			{Side: "ct", Name: "Alpha", Score: 3},
			{Side: "t", Name: "Bravo", Score: 2},
		},
	}
	for i := 0; i < 10; i++ {
		side := "ct"
		if i >= 5 {
			side = "t"
		}
		em.Players = append(em.Players, models.Player{
			SteamID: string(rune('A'+i)) + "00", Name: "player" + string(rune('0'+i)),
			Side: side, FinalStatePresent: true,
		})
		em.PlayerStats = append(em.PlayerStats, models.PlayerStats{
			SteamID: string(rune('A'+i)) + "00", Side: side, Name: "player" + string(rune('0'+i)),
			MVPs: 1, Score: 20,
		})
	}
	for r := 1; r <= 5; r++ {
		winner := "ct"
		if r%2 == 0 {
			winner = "t"
		}
		em.Rounds = append(em.Rounds, models.Round{
			Number: r, Winner: winner, WinnerTeam: winner, Reason: winner + "Win",
			StartTick: (r - 1) * 400, EndTick: r*400 - 1, FreezeEndTick: (r-1)*400 + 30,
			MVP: "A00", MVPReason: "kill", EquipCT: 24000, EquipT: 21000,
		})
		em.RoundEconomy = append(em.RoundEconomy,
			models.RoundEconomy{Round: r, Side: "ct", EquipValue: 24000, MoneySampledSum: 19500, MoneySamples: 5},
			models.RoundEconomy{Round: r, Side: "t", EquipValue: 21000, MoneySampledSum: 17500, MoneySamples: 5},
		)
	}
	em.Events = []models.Event{
		{Tick: 100, Round: 1, Kind: "kill", Attacker: "A00", Victim: "A05", Weapon: "ak47", Headshot: true, Dmg: 100},
		{Tick: 120, Round: 1, Kind: "damage", Attacker: "A05", Victim: "A00", Weapon: "glock", Dmg: 30},
	}
	// The K/D/A counts come from these event rows (the fold seeds read events):
	// A00 ends with 10 kills (the event above + 9), 1 assist, 0 deaths; B00 with
	// 9 kills (8 + the assist kill), 1 assist (F00's kill of G00), 1 death.
	enemies := []string{"F00", "G00", "H00", "I00", "J00"}
	for i := 0; i < 9; i++ {
		em.Events = append(em.Events, models.Event{Tick: 600 + i, Round: 2, Kind: models.EventKill,
			Attacker: "A00", Victim: enemies[i%5], Weapon: "ak47"})
	}
	for i := 0; i < 8; i++ {
		em.Events = append(em.Events, models.Event{Tick: 700 + i, Round: 2, Kind: models.EventKill,
			Attacker: "B00", Victim: enemies[i%5], Weapon: "ak47"})
	}
	em.Events = append(em.Events,
		models.Event{Tick: 720, Round: 2, Kind: models.EventKill, Attacker: "B00", Victim: "G00", Assister: "A00", Weapon: "ak47"},
		models.Event{Tick: 730, Round: 2, Kind: models.EventKill, Attacker: "F00", Victim: "B00", Weapon: "ak47"},
		models.Event{Tick: 740, Round: 2, Kind: models.EventKill, Attacker: "F00", Victim: "G00", Assister: "B00", Weapon: "ak47"},
	)
	// Chat in round 2 (the round the report test renders): one all-chat,
	// one team-chat and one system row — pins the Channel column spellings
	// ([ALL] / TEAM / empty) end to end through SaveExtracted → the round-detail readback.
	em.Chat = []models.Chat{
		{Tick: 810, Round: 2, SteamID: "A00", Name: "player0", Text: "gl hf", Kind: "chat", Channel: "all"},
		{Tick: 820, Round: 2, SteamID: "A05", Name: "player5", Text: "b long", Kind: "chat", Channel: "team"},
		{Tick: 830, Round: 2, Text: "Match is live", Kind: "system"},
	}
	em.Warnings = []string{"fixture warning"}
	if err := st.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	seedKillCredit(t, st, id, em.Events)
	// The import pipeline analyzes a match (which stamps its derivations)
	// and only then marks it ready; the fixture stands in for that
	// stage, or every analysis-dependent freshness read sees no stamps
	// behind. storetest.StampAnalyzed below does that.
	// The import pipeline marks a match ready after its analyze stage; the sweep counts only ready matches.
	if err := st.SetMatchStatus(id, models.StatusReady, ""); err != nil {
		t.Fatalf("SetMatchStatus: %v", err)
	}
	// Per-round stats are an analytics writer, not SaveExtracted.
	var prs []models.PlayerRoundStat
	for r := 1; r <= 5; r++ {
		prs = append(prs, models.PlayerRoundStat{
			MatchID: id, Round: r, SteamID: "A00", Name: "player0",
			Traded: r%2 == 0,
			KAST:   true, MoneyStart: 800, Equip: 4500, Spent: 4500,
		})
	}
	if err := st.WriteDerivation(id, "PlayerRounds", "seed", func(tx *sql.Tx) error { return store.ReplacePlayerRoundsTx(tx, id, prs) }); err != nil {
		t.Fatalf("ReplacePlayerRounds: %v", err)
	}
	// The analyze stage stamps every derivation's fingerprint beside its rows
	// and publishes the live fingerprints they are compared against; a
	// fixture with the rows but neither reads every analysis-dependent value
	// as behind (NULL/empty) instead of the numbers the report must show.
	storetest.StampAnalyzed(t, st, id)
	return id
}

func TestBuiltinsAndFind(t *testing.T) {
	b := Builtins()
	if len(b) != 3 {
		t.Fatalf("Builtins() = %d templates, want 3", len(b))
	}
	want := map[string]bool{"match.md": true, "map.md": true, "profile.md": true}
	for _, tpl := range b {
		if !want[tpl.ID] {
			t.Fatalf("unexpected builtin %q", tpl.ID)
		}
		if tpl.Origin != "builtin" || tpl.Body == "" {
			t.Fatalf("builtin %q incomplete: %+v", tpl.ID, tpl)
		}
		want[tpl.ID] = false
	}
	if _, err := Find(b, "nope.md"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Find(missing) err = %v, want ErrNotFound", err)
	}
	if _, err := Find(b, "player.md"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Find(player.md) err = %v, want ErrNotFound (the player scope is retired)", err)
	}
}

// TestTeamNames pins the report's display-name resolution: the match
// header's own names (GetMatch resolves clan → `team_<captain>` → "") pass
// through, and the bare side is the last resort so the template always has
// a name. The captain pick itself is store.synthCaptains, pinned in
// internal/store/team_captains_test.go.
func TestTeamNames(t *testing.T) {
	if ct, tn := teamNames(&models.Match{CTName: "Alpha", TName: "Bravo"}); ct != "Alpha" || tn != "Bravo" {
		t.Errorf("teamNames(clan) = %q / %q, want Alpha / Bravo", ct, tn)
	}
	if ct, tn := teamNames(&models.Match{CTName: "team_kRaSnaL"}); ct != "team_kRaSnaL" || tn != "T" {
		t.Errorf("teamNames(captain) = %q / %q, want team_kRaSnaL / T", ct, tn)
	}
	if ct, tn := teamNames(&models.Match{}); ct != "CT" || tn != "T" {
		t.Errorf("teamNames(empty) = %q / %q, want CT / T", ct, tn)
	}
}

// roundsCell is one cell of the Rounds table: the row whose first cell is the
// round number, split into its columns (col is 0-based; 7 is the Kills column,
// "Round | Winner | Reason | Duration | Site | MVP | First blood | Kills | Score").
func roundsCell(t *testing.T, doc, round string, col int) string {
	t.Helper()
	in := false
	for _, ln := range strings.Split(doc, "\n") {
		if strings.HasPrefix(ln, "## ") {
			if in {
				break
			}
			in = strings.TrimSpace(ln) == "## Rounds"
			continue
		}
		if !in || !strings.HasPrefix(ln, "| ") {
			continue
		}
		cells := strings.Split(strings.TrimSuffix(strings.TrimPrefix(ln, "| "), " |"), " | ")
		if len(cells) >= col+1 && cells[0] == round {
			return cells[col]
		}
	}
	t.Fatalf("the Rounds table has no row %s", round)
	return ""
}

func TestRenderMatchSnapshot(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer func() { _ = st.Close() }()
	id := seedMatch(t, st)

	data, err := BuildMatchData(st, id)
	if err != nil {
		t.Fatalf("BuildMatchData: %v", err)
	}
	tpl, err := Find(Builtins(), "match.md")
	if err != nil {
		t.Fatalf("Find: %v", err)
	}
	out, err := Render(tpl.ID, tpl.Body, data)
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	// The dump is a Markdown copy of the Match view: the H1 first, then the
	// tabs as level-2 headings in the view's tab order.
	if !strings.HasPrefix(out, "# Match report — De_Mirage") {
		t.Errorf("match.md does not open with the H1 heading\n---\n%s", out)
	}
	at := 0
	for _, h := range []string{"## Overview", "## Scoreboard", "## Rounds", "## Economy", "## Combat", "## Utility", "## Aim"} {
		i := strings.Index(out[at:], "\n"+h+"\n")
		if i < 0 {
			t.Errorf("match.md missing heading %q after offset %d\n---\n%s", h, at, out)
			break
		}
		at += i + len(h)
	}
	for _, want := range []string{
		"Alpha 3 – 2 Bravo", // team names, never the sides (sides switch)
		"player0", "player9",
		"| Round | Winner | CT buy | T buy |",
		// The winner column is analysis-owned (rounds.winner_team, TeamSides): an
		// unanalysed match shows the dash here and the team name after analyze
		// (see the post-analyze rows below).
		// Unanalyzed fixture = the pre-change-DB statement: no stored
		// round label and no stored side classes render as the dash —
		// the retired read-time fill would have shown "full" here
		// (behavior change, 2026-11-12: report rows are stored reads).
		"| 1 | — | — | — | 24000 | 21000 |",
		"vtest-1",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("match.md missing %q\n---\n%s", want, out)
		}
	}
	// The Rounds table's Kills column is the round-grain metric
	// round_counted_kills (the CREDITED count): this fixture is not analyzed, so
	// the metric stores NULL for every round and the cell draws the dash — the
	// report computes no count of its own (ruling 23: never a fabricated 0).
	if got := roundsCell(t, out, "1", 7); got != "—" {
		t.Errorf("unanalyzed match.md rounds row 1 kills = %q, want the dash", got)
	}
	// After the analyze pass (what the import pipeline runs) the SAME
	// report carries the stored label next to the stored side classes:
	// round 1 is the index-0 pistol round, rounds 2-5 are full buys on
	// both sides (CT 24000 / T 21000 against CT 18750/10500, T 19500/11250).
	cfg, err := st.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	if err := analytics.ComputeContextProgress(context.Background(), st, id, analytics.ConfigFrom(cfg, defaultBuy(), 0), nil); err != nil {
		t.Fatalf("ComputeContextProgress: %v", err)
	}
	// The Scoreboard's kill count is a stored metric row, written by the
	// metric sweep rather than the analyze pass, so seed it as the metric
	// tests do. 10 is the fixture's kill events for A00 (seedMatch).
	killsDef, err := st.GetMetricByName("match_kills")
	if err != nil {
		t.Fatalf("GetMetricByName(match_kills): %v", err)
	}
	killsV := 10.0
	if err := st.ReplaceRawMetricValues(killsDef.ID, killsDef.Version,
		store.RawScope{MatchID: id}, []store.RawMetricRow{{SubjectKey: "A00", Value: &killsV}}); err != nil {
		t.Fatalf("ReplaceRawMetricValues(match_kills): %v", err)
	}
	// The Rounds table's Kills cell reads the STORED round_counted_kills row of
	// that round (round grain: one unit per round), seeded here the same way.
	countDef, err := st.GetMetricByName("round_counted_kills")
	if err != nil {
		t.Fatalf("GetMetricByName(round_counted_kills): %v", err)
	}
	count := 3.0
	if err := st.ReplaceRawMetricValues(countDef.ID, countDef.Version,
		store.RawScope{MatchID: id, Round: 1}, []store.RawMetricRow{{Value: &count}}); err != nil {
		t.Fatalf("ReplaceRawMetricValues(round_counted_kills): %v", err)
	}
	analyzedData, err := BuildMatchData(st, id)
	if err != nil {
		t.Fatalf("BuildMatchData (post-analyze): %v", err)
	}
	analyzed, err := Render(tpl.ID, tpl.Body, analyzedData)
	if err != nil {
		t.Fatalf("Render (post-analyze): %v", err)
	}
	for _, want := range []string{
		"| 1 | Alpha | ctWin |",           // rounds table row: winner is the team name (rounds.winner_team, analysis-owned), reason the stored reason
		"| 1 | Alpha | pistol | pistol |", // round 1: stored label + stored side classes
		"| 2 | Bravo | full | full |",     // round 2: a full buy on both sides
	} {
		if !strings.Contains(analyzed, want) {
			t.Errorf("analyzed match.md missing %q\n---\n%s", want, analyzed)
		}
	}
	if strings.Contains(analyzed, "| 1 | Alpha | — | — |") {
		t.Error("analyzed match.md still renders dash buy-class cells (stored rows not read)")
	}
	if got := scoreboardRow(analyzed, "player0"); !strings.HasPrefix(got, "| player0 | 10 | ") {
		t.Errorf("analyzed match.md scoreboard row for player0 = %q; want kills 10", got)
	}
	if got := roundsCell(t, analyzed, "1", 7); got != "3" {
		t.Errorf("analyzed match.md rounds row 1 kills = %q, want the stored round_counted_kills value 3", got)
	}
	if got := roundsCell(t, analyzed, "2", 7); got != "—" {
		t.Errorf("analyzed match.md rounds row 2 kills = %q, want the dash (no stored row for that round)", got)
	}
	// Stability: re-rendering the same data is byte-identical.
	again, err := Render(tpl.ID, tpl.Body, data)
	if err != nil {
		t.Fatalf("re-Render: %v", err)
	}
	if again != out {
		t.Error("match.md re-render differs from first render")
	}

}

// TestUtilityTickColumnIsEffective pins the match template's Utility
// table: its Tick column renders models.UtilityEvent.EffectiveTick — the
// paired throw's own tick, the detonation tick when unpaired — so the
// report's tick column is throw-based like the utility log itself. Every
// other report fixture carries NO utility rows (the range body never
// executes there), so this is the one place the template's method call
// runs: without it a rename would only fail at render time, in front of
// a user.
func TestUtilityTickColumnIsEffective(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer func() { _ = st.Close() }()
	id := seedMatch(t, st)
	if err := st.WriteDerivation(id, "Utility", "seed", func(tx *sql.Tx) error {
		return store.ReplaceUtilityTx(tx, id, []models.UtilityEvent{
			{Seq: 0, Tick: 150, ThrowTick: 100, Round: 1, Thrower: "A00", ThrowerName: "player0", Kind: "he"},
			{Seq: 1, Tick: 250, Round: 1, Thrower: "A00", ThrowerName: "player0", Kind: "smoke"},
		})
	}); err != nil {
		t.Fatalf("ReplaceUtility: %v", err)
	}
	data, err := BuildMatchData(st, id)
	if err != nil {
		t.Fatalf("BuildMatchData: %v", err)
	}
	tpl, err := Find(Builtins(), "match.md")
	if err != nil {
		t.Fatalf("Find: %v", err)
	}
	out, err := Render(tpl.ID, tpl.Body, data)
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	// Paired row → the throw's tick (100, not its detonation's 150);
	// unpaired row → the detonation tick it honestly knows (250).
	for _, want := range []string{
		"| 0 | 100 | player0 | he |",
		"| 1 | 250 | player0 | smoke |",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("match.md utility table missing %q\n---\n%s", want, out)
		}
	}
}

func TestReportMetricReadBack(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer func() { _ = st.Close() }()
	id := seedMatch(t, st)
	def := func(name string) models.MetricRow {
		t.Helper()
		d, err := st.GetMetricByName(name)
		if err != nil {
			t.Fatalf("GetMetricByName(%s): %v", name, err)
		}
		return d
	}
	adrDef, hsDef, kdDef, kdaDef := def("match_adr"), def("match_hs_pct"), def("match_kd"), def("match_kda")

	render := func(t *testing.T) string {
		t.Helper()
		data, err := BuildMatchData(st, id)
		if err != nil {
			t.Fatalf("BuildMatchData: %v", err)
		}
		tpl, err := Find(Builtins(), "match.md")
		if err != nil {
			t.Fatalf("Find: %v", err)
		}
		out, err := Render(tpl.ID, tpl.Body, data)
		if err != nil {
			t.Fatalf("Render: %v", err)
		}
		return out
	}
	insert := func(d models.MetricRow, version int, steamID string, v float64) {
		t.Helper()
		if err := st.ReplaceRawMetricValues(d.ID, version, store.RawScope{MatchID: id},
			[]store.RawMetricRow{{SubjectKey: steamID, Value: &v}}); err != nil {
			t.Fatalf("ReplaceRawMetricValues(%s): %v", d.Name, err)
		}
	}

	// 1) No stored rows at all → every metric cell is the honest dash
	// (the unanalyzed fixture — nothing has been swept yet).
	if out := render(t); !strings.Contains(out, "| — | — | — |") {
		t.Errorf("match.md without metric rows lost the dash cells:\n%s", out)
	}

	// 2) Fresh rows → the formatted numbers: adr float1 (42.5), hs_pct
	// percent (0.2 ×100 → 20), kd float2 (2.5 → 2.50), kda float2
	// (1.5 → 1.50 — w13d's conversion: the match document reads the stored
	// `match_kda` row where it used to printf Go's computed ratio). A
	// subject with no row keeps the dash beside them.
	insert(adrDef, adrDef.Version, "A00", 42.5)
	insert(hsDef, hsDef.Version, "A00", 0.2)
	insert(kdDef, kdDef.Version, "A00", 2.5)
	insert(kdaDef, kdaDef.Version, "A00", 1.5)
	// In the dump's Scoreboard row the columns are ADR, KAST %, HS %, K/D,
	// KDA: KAST is unseeded (dash), so the seeded run reads 42.5 | — | 20% | 2.50 | 1.50.
	out := render(t)
	const freshCells = "| 42.5 | — | 20% | 2.50 | 1.50 |"
	if row := scoreboardRow(out, "player0"); !strings.Contains(row, freshCells) {
		t.Errorf("match.md scoreboard row for player0 missing %q (row %q):\n%s", freshCells, row, out)
	}
	if !strings.Contains(out, "| — | — | — |") {
		t.Errorf("match.md subject without rows must keep the dash cells:\n%s", out)
	}

	// 3) A BEHIND row (stale metric_version — the read serves fresh rows
	// only) drops back to the dash: never the old number (§3.7.4).
	insert(kdDef, kdDef.Version-1, "A00", 99)
	out = render(t)
	if row := scoreboardRow(out, "player0"); !strings.Contains(row, "| 42.5 | — | 20% | — | 1.50 |") {
		t.Errorf("match.md behind kd did not render the K/D dash (row %q):\n%s", row, out)
	}
	if strings.Contains(out, "99.00") {
		t.Errorf("match.md leaked a behind value:\n%s", out)
	}
}

// TestReportCompoundCellsComposePerHalf pins the inferred-conversion
// W3b read-back (design §3.1 / Q2, invariant 9) as the owner ruling of
// 2026-11-17 left it: every report cell composes from ITS OWN stored
// seed row. The metric halves — the match tables' A / Openings /
// Trades, the player report's K/D/A A-half, both opening pairs,
// Trades, Best streak and Enemies flashed — read the STORED fresh rows
// through the SAME canonical read as ADR/HS%/KD/KDA
// (store.GetMetricValuesForMatch); the count cells (K, D, Rounds,
// MVPs, Utility damage) read THEIR seeds the same way now — the raw
// scoreboard passthrough they used to print is gone from the templates;
// and a cell with no fresh row — absent OR behind — renders the honest
// dash: never the stored column, never a fabricated 0, never a chip
// inside the cell.
func TestReportCompoundCellsComposePerHalf(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer func() { _ = st.Close() }()
	id := seedMatch(t, st)
	def := func(name string) models.MetricRow {
		t.Helper()
		d, err := st.GetMetricByName(name)
		if err != nil {
			t.Fatalf("GetMetricByName(%s): %v", name, err)
		}
		return d
	}
	assistsDef := def("match_assists")
	ekDef, edDef := def("match_entry_kills"), def("match_entry_deaths")
	tradeDef := def("match_trade_kills")
	streakDef, flashDef := def("match_best_streak"), def("match_enemies_flashed")
	adrDef, hsDef, kdDef := def("match_adr"), def("match_hs_pct"), def("match_kd")
	killsDef, deathsDef := def("match_kills"), def("match_deaths")
	roundsDef, mvpsDef, utilDef := def("match_rounds_played"), def("match_mvps"), def("match_util_dmg")

	insert := func(d models.MetricRow, version int, steamID string, v float64) {
		t.Helper()
		if err := st.ReplaceRawMetricValues(d.ID, version, store.RawScope{MatchID: id},
			[]store.RawMetricRow{{SubjectKey: steamID, Value: &v}}); err != nil {
			t.Fatalf("ReplaceRawMetricValues(%s): %v", d.Name, err)
		}
	}
	matchDoc := func(t *testing.T) string {
		t.Helper()
		data, err := BuildMatchData(st, id)
		if err != nil {
			t.Fatalf("BuildMatchData: %v", err)
		}
		tpl, err := Find(Builtins(), "match.md")
		if err != nil {
			t.Fatalf("Find: %v", err)
		}
		out, err := Render(tpl.ID, tpl.Body, data)
		if err != nil {
			t.Fatalf("Render match.md: %v", err)
		}
		return out
	}
	// 1) No stored rows at all (the unanalyzed fixture): EVERY cell is
	// the honest dash — the count cells included (owner ruling
	// 2026-11-17): player0's stored K 10 / D 0 / 5 rounds / 1 MVP no
	// longer reach the document without their seed rows (the no-raw-
	// fallback pin: the stored field is right there and never prints).
	// dashRow is a whole Scoreboard row with every one of its 21 metric
	// cells the dash (the row is "| name |" then 21 cells).
	dashRow := func(name string) string {
		return "| " + name + " | " + strings.Repeat("— | ", 20) + "— |"
	}
	noRows := dashRow("player0")
	if out := matchDoc(t); scoreboardRow(out, "player0") != noRows {
		t.Errorf("match.md without rows lost the per-half dashes (row %q):\n%s", scoreboardRow(out, "player0"), out)
	}

	// 2) Fresh rows → every cell renders its formatted number (the int
	// seeds render the plain count) from the STORED rows — the count
	// cells included: player0 is K 10 / D 0 / 5 rounds / 1 MVP / 30
	// utility damage exactly as the seeds store them. A second subject
	// with no rows keeps every dash beside theirs (its raw fields —
	// K 9 / D 1 / 5 rounds / 1 MVP — never print).
	for _, in := range []struct {
		d models.MetricRow
		v float64
	}{
		{assistsDef, 7}, {ekDef, 3}, {edDef, 4}, {tradeDef, 9},
		{streakDef, 6}, {flashDef, 8}, {adrDef, 42.5}, {hsDef, 0.2}, {kdDef, 2.5},
		{killsDef, 10}, {deathsDef, 0}, {roundsDef, 5}, {mvpsDef, 1}, {utilDef, 30},
	} {
		insert(in.d, in.d.Version, "A00", in.v)
	}
	out := matchDoc(t)
	// Scoreboard columns: Kills, Deaths, Assists, Damage, Utility damage,
	// ADR, KAST %, HS %, K/D, KDA, +/-, 2K, 3K, 4K, 5K, Entry rate, Entry
	// kills, Entry deaths, Entry +/-, Trade kills, Best streak. Unseeded
	// metrics (Damage, KAST, KDA, Entry rate, Entry +/-) stay the dash.
	const freshRow = "| player0 | 10 | 0 | 7 | — | 30 | 42.5 | — | 20% | 2.50 | — | — | — | — | — | — | — | 3 | 4 | — | 9 | 6 |"
	if got := scoreboardRow(out, "player0"); got != freshRow {
		t.Errorf("match.md fresh converting row = %q, want %q:\n%s", got, freshRow, out)
	}
	if got := scoreboardRow(out, "player1"); got != dashRow("player1") {
		t.Errorf("match.md subject without rows row = %q, lost its dashes:\n%s", got, out)
	}

	// 3) Per-half independence inside the PAIR: entry_kills stays fresh
	// while entry_deaths goes behind → each half renders from ITS OWN
	// source (3/—), never the stored column, never a fabricated 0.
	insert(edDef, edDef.Version-1, "A00", 888)
	out = matchDoc(t)
	const pairBehind = "| player0 | 10 | 0 | 7 | — | 30 | 42.5 | — | 20% | 2.50 | — | — | — | — | — | — | — | 3 | — | — | 9 | 6 |"
	if got := scoreboardRow(out, "player0"); got != pairBehind {
		t.Errorf("match.md behind entry_deaths row = %q, want %q (did not dash ONLY its half):\n%s", got, pairBehind, out)
	}
	if strings.Contains(bodyOf(out), "888") {
		t.Errorf("match.md leaked the behind entry_deaths value:\n%s", out)
	}

	// 4) The triple's A half behind → 10/0/— : the seeded K/D halves
	// keep their stored rows, the metric half dashes, and the behind
	// number never reaches either document (Q8's 20/5/— semantics).
	insert(assistsDef, assistsDef.Version-1, "A00", 999)
	out = matchDoc(t)
	const assistsBehind = "| player0 | 10 | 0 | — | — | 30 | 42.5 | — | 20% | 2.50 | — | — | — | — | — | — | — | 3 | — | — | 9 | 6 |"
	if got := scoreboardRow(out, "player0"); got != assistsBehind {
		t.Errorf("match.md behind assists row = %q, want %q (did not dash ONLY the A half):\n%s", got, assistsBehind, out)
	}
	if strings.Contains(bodyOf(out), "999") {
		t.Errorf("match.md leaked the behind assists value:\n%s", out)
	}
}

// bodyOf drops the Generated footer from a rendered document before a
// leak scan: the footer's nanosecond timestamp (text/template prints
// time.Time with Go's full layout, fraction digits included) is the
// only volatile text in a rendered doc, so a leak substring like "888"
// must never false-positive against the clock (observed 2026-11-17:
// intermittent full-suite failures whose fraction happened to contain
// the leak digits, e.g. "...37.017846888 +0000 UTC" — the behind state
// itself rendered correctly). The footer marker is the markdown
// templates' "Generated …" line.
func bodyOf(doc string) string {
	if i := strings.Index(doc, "\nGenerated "); i >= 0 {
		return doc[:i]
	}
	return doc
}

// scoreboardRow is the Scoreboard table row of one player in a rendered Match
// dump: the first "| name |" line after the "## Scoreboard" heading (the
// Alpha block lists the player, so the first match is the scoreboard's).
// Empty when the player has no row.
func scoreboardRow(doc, name string) string {
	i := strings.Index(doc, "\n## Scoreboard\n")
	if i < 0 {
		return ""
	}
	for _, line := range strings.Split(doc[i:], "\n") {
		if strings.HasPrefix(line, "| "+name+" |") {
			return line
		}
	}
	return ""
}

// TestReportLeakCheckIgnoresGeneratedFooter pins the footer strip: a
// clock whose fraction contains the leak digits must not trip the scan,
// while a REAL body leak must still trip it (both directions,
// constructed — no clock, deterministic).
func TestReportLeakCheckIgnoresGeneratedFooter(t *testing.T) {
	const footer = "\n\nGenerated 2026-11-18 03:36:34.367193888 +0000 UTC by Spectra\n"
	if strings.Contains(bodyOf("| player0 | ct |"+footer), "888") {
		t.Errorf("bodyOf kept the footer clock digits:\n%q", bodyOf("| player0 | ct |"+footer))
	}
	if !strings.Contains(bodyOf("| player0 | 888 |"+footer), "888") {
		t.Errorf("bodyOf dropped a REAL body leak:\n%q", bodyOf("| player0 | 888 |"+footer))
	}
}

func TestRenderPluginTemplate(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer func() { _ = st.Close() }()
	id := seedMatch(t, st)
	data, err := BuildMatchData(st, id)
	if err != nil {
		t.Fatalf("BuildMatchData: %v", err)
	}
	pluginTpl := Template{
		ID: "plug-match", Title: "Plug", Scope: "match",
		Origin: "plugin", Body: "plug report: {{.Match.Map}} {{.Match.ScoreCT}}-{{.Match.ScoreT}} ({{len .Scoreboard}} players)",
	}
	out, err := Render(pluginTpl.ID, pluginTpl.Body, data)
	if err != nil {
		t.Fatalf("Render plugin template: %v", err)
	}
	if out != "plug report: De_Mirage 3-2 (10 players)" {
		t.Fatalf("plugin render = %q", out)
	}
}

// TestMatchReportEconomyBuyClasses pins the stored-read contract of the
// match report's economy rows (behavior change, 2026-11-12 — all-stored
// eco): BuildMatchData does NO read-time enrichment anymore, it reads the
// STORED per-side classes (round_side_classes, written by the analyze
// pass) exactly like store.GetEconomy, so report and Economy
// tab agree by construction. The fixture therefore runs the analyze pass
// itself (it used to stay unanalyzed and leaned on the retired read-time
// fill, which is what made round 1 read "full" — under the stored rules a
// counted round at index 0 is a PISTOL round, the same label the round
// chips render).
func TestMatchReportEconomyBuyClasses(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer func() { _ = st.Close() }()
	id := seedMatch(t, st)

	// Analyze the fixture under the seeded rules (what the import
	// pipeline's analyze stage does) so the side classes are stored.
	cfg, err := st.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	if err := analytics.ComputeContextProgress(context.Background(), st, id, analytics.ConfigFrom(cfg, defaultBuy(), 0), nil); err != nil {
		t.Fatalf("ComputeContextProgress: %v", err)
	}

	data, err := BuildMatchData(st, id)
	if err != nil {
		t.Fatalf("BuildMatchData: %v", err)
	}
	if len(data.Economy) != 5 {
		t.Fatalf("economy rows = %d, want 5", len(data.Economy))
	}
	// Fixture buys: CT 24000 / T 21000, judged against the DERIVED default
	// thresholds (CT full 18750 / force 10500, T full 19500 / force 11250 —
	// the default loadouts at the extracted prices): round 1 is the
	// index-0 PISTOL round, rounds 2-5 are full buys on both sides, with
	// the why string populated.
	if r := data.Economy[0]; !r.PistolRound || r.ClassCT != "pistol" || r.ClassT != "pistol" {
		t.Errorf("round 1 = pistol=%v %q/%q, want pistol/pistol (stored round label + side rows)",
			r.PistolRound, r.ClassCT, r.ClassT)
	}
	for _, r := range data.Economy[1:] {
		if r.ClassCT != "full" || r.ClassT != "full" {
			t.Errorf("round %d classes = %q/%q, want full/full", r.Round, r.ClassCT, r.ClassT)
		}
		if r.ClassWhyCT == "" || r.ClassWhyT == "" {
			t.Errorf("round %d why strings empty: %q/%q", r.Round, r.ClassWhyCT, r.ClassWhyT)
		}
	}
	if data.Economy[1].ClassWhyCT != "equip 24000 ≥ CT full-buy threshold 18750 → full buy" {
		t.Errorf("ClassWhyCT = %q", data.Economy[1].ClassWhyCT)
	}
	// The same rows the Economy tab serves — both are stored reads now, so
	// the comparison is direct (no enrichment step on either side).
	raw, _, err := st.GetEconomy(id)
	if err != nil {
		t.Fatalf("GetEconomy: %v", err)
	}
	if len(raw) != len(data.Economy) {
		t.Fatalf("Economy tab rows = %d, report rows = %d", len(raw), len(data.Economy))
	}
	for i := range raw {
		if !reflect.DeepEqual(raw[i], data.Economy[i]) { // loss bonuses are pointers: compare values
			t.Errorf("round %d report row %+v != Economy tab row %+v (one stored read)",
				raw[i].Round, data.Economy[i], raw[i])
		}
	}
}
