package integration_test

// The feed-filter fixture generator. frontend/test/fixtures/replay-feed-filter.json
// is the frozen matrix the frontend's rowfilter.test.js replays: the rows.json
// stream of the golden de_anubis match (the store read, through
// library.ReplayRows), the meta facts, and this test's own answer for every
// filter in the matrix — THE Go mirror of rowfilter.js matcherFor
// (expectedSeqs, shared with the team-case oracle below). The team cases are
// additionally checked against the stored tables by
// TestGoldenReplayFeedFilterTeamCases, so the mirror itself is pinned there.
//
// The generator existed once (SPECTRA_WRITE_FEED_FIXTURE) and was retired with
// the SQL matcher it borrowed as its oracle; it returns here with the frontend
// port as its oracle, because item 1's pickup rows change the stream and every
// seq in it.
//
// Regenerate deliberately (the diff belongs in the commit message):
//
//	../scripts/heavy-test go test ./internal/integration -run '^TestGoldenReplayFeedFilterFixture$' -count=1 -update-feed-fixture
//
// The fixture is then replayed by node --test src/lib/replay/rowfilter.test.js
// (from frontend/): if this port and the frontend ever disagree, one of the two
// sides fails.

import (
	"context"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/analytics"
	"github.com/ChristianWSmith/spectra/internal/library"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/sidecar"
	"github.com/ChristianWSmith/spectra/internal/store"
)

var updateFeedFixture = flag.Bool("update-feed-fixture", false, "regenerate frontend/test/fixtures/replay-feed-filter.json")

// feedFilterDemo is the one golden demo the fixture carries (the smallest
// stream, so the fixture stays derived rows, not demo data).
const feedFilterDemo = "de_anubis.dem.zst"

// feedFilterDoc is the fixture's top-level shape.
type feedFilterDoc struct {
	Generator     string            `json:"generator"`
	RowKinds      []string          `json:"rowKinds"`
	AnalysisKinds []string          `json:"analysisKinds"`
	Matches       []feedFilterMatch `json:"matches"`
}

// feedAnalysisKinds are the event kinds the feed reads from the analysis side
// (death drops), outside rows.json. The fixture keeps that block empty: the
// team-case oracle computes over the rows.json stream, so the merged stream it
// pins must be that same stream.
var feedAnalysisKinds = []string{"weapon_drop"}

// feedMatrix builds the filter matrix from the match's own rows so every
// case names players, weapons and positions that exist in the demo.
func feedMatrix(rows []sidecar.RowFact) []feedFilterCase {
	var kills []sidecar.RowFact
	steam := map[string]int{}
	weapons := map[string]int{}
	for _, r := range rows {
		if r.Kind == "kill" {
			kills = append(kills, r)
			weapons[r.Weapon]++
		}
		if r.Attacker != "" {
			steam[r.Attacker]++
		}
		if r.Victim != "" {
			steam[r.Victim]++
		}
	}
	ids := make([]string, 0, len(steam))
	for id := range steam {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool {
		if steam[ids[i]] != steam[ids[j]] {
			return steam[ids[i]] > steam[ids[j]]
		}
		return ids[i] < ids[j]
	})
	a, b := "", ""
	if len(ids) > 0 {
		a = ids[0]
	}
	if len(ids) > 1 {
		b = ids[1]
	}
	topWeapon := ""
	for w, n := range weapons {
		if topWeapon == "" || n > weapons[topWeapon] || (n == weapons[topWeapon] && w < topWeapon) {
			topWeapon = w
		}
	}
	box := map[string]any{"minX": -1e7, "minY": -1e7, "maxX": 1e7, "maxY": 1e7}
	if len(kills) > 0 && kills[0].PosX != nil && kills[0].PosY != nil {
		x, y := *kills[0].PosX, *kills[0].PosY
		box = map[string]any{"minX": x - 300, "minY": y - 300, "maxX": x + 300, "maxY": y + 300}
	}
	c := func(name string, f map[string]any, offset, limit int) feedFilterCase {
		return feedFilterCase{Name: name, Filter: f, Offset: offset, Limit: limit}
	}
	return []feedFilterCase{
		c("empty", map[string]any{}, 0, 0),
		c("kinds-kill", map[string]any{"kinds": []string{"kill"}}, 0, 0),
		c("kinds-mixed", map[string]any{"kinds": []string{"kill", "damage", "grenade_throw", "round_start", "round_end"}}, 0, 0),
		c("kinds-rare", map[string]any{"kinds": []string{"bot_takeover"}}, 0, 0),
		c("round-range", map[string]any{"roundFrom": 2, "roundTo": 5}, 0, 0),
		c("round-from-only", map[string]any{"roundFrom": 4}, 0, 0),
		c("round-to-only", map[string]any{"roundTo": 3}, 0, 0),
		c("round-exact", map[string]any{"roundFrom": 3, "roundTo": 3}, 0, 0),
		c("round-negative-bound", map[string]any{"roundFrom": -3}, 0, 0),
		c("round-past-end", map[string]any{"roundFrom": 999}, 0, 0),
		c("player-one", map[string]any{"steamId": a}, 0, 0),
		c("player-list", map[string]any{"steamIds": []string{a, b}}, 0, 0),
		c("player-and-list", map[string]any{"steamId": a, "steamIds": []string{a, b}}, 0, 0),
		c("player-not-in-list", map[string]any{"steamId": a, "steamIds": []string{b}}, 0, 0),
		c("player-empty-list", map[string]any{"steamIds": []string{}}, 0, 0),
		c("player-unknown", map[string]any{"steamId": "00000000000000000"}, 0, 0),
		c("player-nul-scrubbed", map[string]any{"steamId": a + "\x00"}, 0, 0),
		c("kill-role-attacker", map[string]any{"steamId": a, "killRole": "attacker", "kinds": []string{"kill"}}, 0, 0),
		c("kill-role-victim", map[string]any{"steamId": a, "killRole": "victim", "kinds": []string{"kill", "damage"}}, 0, 0),
		c("kill-role-no-player", map[string]any{"killRole": "victim", "kinds": []string{"kill"}}, 0, 0),
		c("weapon", map[string]any{"weapon": topWeapon, "kinds": []string{"kill"}}, 0, 0),
		c("weapon-unknown", map[string]any{"weapon": "no_such_weapon"}, 0, 0),
		c("distance-band", map[string]any{"distanceMin": 500.0, "distanceMax": 2000.0, "kinds": []string{"kill"}}, 0, 0),
		c("distance-min-only", map[string]any{"distanceMin": 1000.0}, 0, 0),
		c("headshot", map[string]any{"headshotOnly": true, "kinds": []string{"kill"}}, 0, 0),
		c("bbox-around-kill", map[string]any{"bbox": box}, 0, 0),
		c("bbox-whole-map", map[string]any{"bbox": map[string]any{"minX": -1e7, "minY": -1e7, "maxX": 1e7, "maxY": 1e7}}, 0, 0),
		c("bbox-inverted", map[string]any{"bbox": map[string]any{"minX": 5, "minY": 5, "maxX": -5, "maxY": -5}}, 0, 0),
		c("side-ct", map[string]any{"side": "ct"}, 0, 0),
		c("side-t-kills", map[string]any{"side": "t", "kinds": []string{"kill"}}, 0, 0),
		c("side-ct-attacker", map[string]any{"side": "ct", "steamId": a, "killRole": "attacker", "kinds": []string{"kill", "damage"}}, 0, 0),
		c("side-t-victim", map[string]any{"side": "t", "steamId": a, "killRole": "victim", "kinds": []string{"kill"}}, 0, 0),
		c("team-ct", map[string]any{"team": "ct"}, 0, 0),
		c("team-t-damage", map[string]any{"team": "t", "kinds": []string{"damage"}}, 0, 0),
		c("side-and-team", map[string]any{"side": "ct", "team": "t"}, 0, 0),
		c("side-team-player", map[string]any{"side": "t", "team": "ct", "steamId": b, "killRole": "any"}, 0, 0),
		c("side-unknown-value", map[string]any{"side": "left"}, 0, 0),
		c("drops", map[string]any{"kinds": []string{"weapon_drop"}}, 0, 0),
		c("drops-and-kills", map[string]any{"kinds": []string{"weapon_drop", "kill"}, "roundFrom": 2}, 0, 0),
		c("combined", map[string]any{"steamId": a, "killRole": "attacker", "kinds": []string{"kill", "damage"}, "roundFrom": 2, "roundTo": 8, "weapon": topWeapon, "bbox": box}, 0, 0),
		c("paged", map[string]any{"kinds": []string{"damage"}}, 10, 5),
		c("paged-past-end", map[string]any{"kinds": []string{"damage"}}, 1000000, 5),
	}
}

// feedTeamBlock is the teams rows of the facts block: the stored team↔side map
// of every counted round (round_economy), the same rows the team-case oracle
// validates round_player_sides against.
func feedTeamBlock(t *testing.T, st *store.Store, matchID int64) []feedTeamFact {
	t.Helper()
	res, err := st.RunReadOnly(`SELECT DISTINCT round, side, team FROM round_economy WHERE match_id = ? ORDER BY round, side, team`, []any{matchID}, 100000, 5000)
	if err != nil {
		t.Fatalf("round_economy: %v", err)
	}
	byRound := map[int]map[string]string{}
	var order []int
	for _, r := range res.Rows {
		round, side, team := asInt(r[0]), asStr(r[1]), asStr(r[2])
		if _, ok := byRound[round]; !ok {
			byRound[round] = map[string]string{}
			order = append(order, round)
		}
		byRound[round][side] = team
	}
	out := make([]feedTeamFact, 0, len(order))
	for _, round := range order {
		out = append(out, feedTeamFact{Round: round, TeamOnCT: byRound[round]["ct"], TeamOnT: byRound[round]["t"]})
	}
	return out
}

// TestGoldenReplayFeedFilterFixture writes (with -update-feed-fixture) or
// checks the committed feed-filter fixture: the de_anubis rows.json stream, the
// meta facts, and expectedSeqs' answer for every matrix filter.
func TestGoldenReplayFeedFilterFixture(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping golden-demo parse in -short mode")
	}
	path := filepath.Join("../../../golden", feedFilterDemo)
	if skip, reason := shouldSkip(path); skip {
		t.Skipf("%s: %s", feedFilterDemo, reason)
	}
	m := parseGoldenDemo(t, path)
	st, err := store.Open(filepath.Join(t.TempDir(), "feedfilter.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = st.Close() }()
	id, err := st.CreateMatchRow(path, "sha-"+feedFilterDemo, 0)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	if err := st.SaveExtracted(id, m); err != nil {
		t.Fatalf("%s: SaveExtracted: %v", feedFilterDemo, err)
	}
	cfg := analytics.ConfigFrom(models.AnalysisConfig{
		TradeWindowS:     5.0,
		TradeOppDistance: store.DefaultConfig.TradeOppDistance,
		VisGridN:         store.DefaultConfig.VisGridN, VisRequired: store.DefaultConfig.VisRequired, VisMinTicks: store.DefaultConfig.VisMinTicks, VisGapTicks: store.DefaultConfig.VisGapTicks, VisMaxDistance: store.DefaultConfig.VisMaxDistance,
	}, defaultBuy(), 0)
	if err := analytics.ComputeContextDeferCareer(context.Background(), st, id, cfg, nil); err != nil {
		t.Fatalf("analytics.ComputeContextDeferCareer: %v", err)
	}

	rows, err := library.ReplayRows(st, id)
	if err != nil {
		t.Fatalf("ReplayRows: %v", err)
	}
	rawRows, err := sidecar.EncodeRows(rows)
	if err != nil {
		t.Fatalf("EncodeRows: %v", err)
	}
	var rowsDoc struct {
		S    []string `json:"s"`
		Rows [][]any  `json:"rows"`
	}
	if err := json.Unmarshal(rawRows, &rowsDoc); err != nil {
		t.Fatalf("decode rows doc: %v", err)
	}
	// The analysis rows stay EMPTY (as the committed fixture carries them): the
	// team-case oracle filters the rows.json stream, and the fixture's merged
	// stream must be that same universe.
	rawDrops, err := sidecar.EncodeRows(nil)
	if err != nil {
		t.Fatalf("EncodeRows(drops): %v", err)
	}
	var dropsDoc struct {
		S    []string `json:"s"`
		Rows [][]any  `json:"rows"`
	}
	if err := json.Unmarshal(rawDrops, &dropsDoc); err != nil {
		t.Fatalf("decode drops doc: %v", err)
	}

	facts := library.ReplayFacts(m)
	ff := feedFacts{
		SideSwitches: facts.SideSwitches,
		RoundSides:   facts.RoundSides,
		Roster:       facts.Roster,
		Teams:        feedTeamBlock(t, st, id),
	}

	teamFacts := loadTeamFacts(t, st, id)
	fm := feedFilterMatch{Name: feedFilterDemo, Facts: ff}
	fm.Rows.S, fm.Rows.Rows = rowsDoc.S, rowsDoc.Rows
	fm.AnalysisRows.S, fm.AnalysisRows.Rows = dropsDoc.S, dropsDoc.Rows
	for _, c := range feedMatrix(rows) {
		// Round-trip the filter through JSON so decodeFilter sees exactly the
		// shape the committed fixture decodes ([]any, float64) — the one path
		// the team-case oracle runs.
		rawFilter, err := json.Marshal(c.Filter)
		if err != nil {
			t.Fatalf("%s: marshal filter: %v", c.Name, err)
		}
		var native map[string]any
		if err := json.Unmarshal(rawFilter, &native); err != nil {
			t.Fatalf("%s: decode filter: %v", c.Name, err)
		}
		c.Seqs = expectedSeqs(rows, decodeFilter(t, native), teamFacts, c.Offset, c.Limit)
		fm.Cases = append(fm.Cases, c)
	}

	doc := feedFilterDoc{
		Generator: "internal/integration TestGoldenReplayFeedFilterFixture regenerates the matrix with the rowfilter port " +
			"(-update-feed-fixture); TestGoldenReplayFeedFilterTeamCases checks the team cases against the stored tables",
		RowKinds:      sidecar.ReplayRowKinds,
		AnalysisKinds: feedAnalysisKinds,
		Matches:       []feedFilterMatch{fm},
	}
	out, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("marshal fixture: %v", err)
	}
	if *updateFeedFixture {
		if err := os.WriteFile(feedFilterFixturePath, out, 0o644); err != nil { //nolint:gosec // test fixture
			t.Fatalf("write fixture: %v", err)
		}
		t.Logf("wrote %s: %d rows, %d cases", feedFilterFixturePath, len(rows), len(fm.Cases))
		return
	}
	committed, err := os.ReadFile(feedFilterFixturePath) //nolint:gosec // fixed testdata path
	if err != nil {
		t.Fatalf("read fixture (regenerate with -update-feed-fixture): %v", err)
	}
	if string(committed) != string(out) {
		t.Fatalf("%s is stale (rows or filter answers moved); regenerate with -update-feed-fixture and explain the diff in the commit", feedFilterFixturePath)
	}
}
