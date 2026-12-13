package integration_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/library"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/sidecar"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// feedFilterFixture is the committed equivalence fixture the frontend's
// rowfilter.test.js replays: per golden match, the rows.json document (the
// stream the frontend reads) and the SQL oracle's answer for every filter in
// the matrix. The filter keys are the frontend's buildFeedQuery names.
const feedFilterFixture = "../../frontend/test/fixtures/replay-feed-filter.json"

// feedFilterDemo is the one golden demo the committed fixture carries: the
// smallest stream, so the fixture stays small (derived rows, not demo data).
const feedFilterDemo = "de_anubis.dem.zst"

// feedFilterCase is one matrix entry. Seqs is the store's answer (by seq, in
// store order) over rows.json plus the analysis rows (the drops).
type feedFilterCase struct {
	Name   string         `json:"name"`
	Filter map[string]any `json:"filter"`
	Offset int            `json:"offset"`
	Limit  int            `json:"limit"`
	Seqs   []int          `json:"seqs"`
}

// feedFacts is the subset of meta.json the side and team clauses read: the
// side-switch count, the per-round side samples and the roster's final sides.
// It is library.ReplayFacts' output, so the fixture is the product's own data.
type feedFacts struct {
	SideSwitches int                   `json:"sideSwitches"`
	RoundSides   []sidecar.RoundSide   `json:"roundSides"`
	Roster       []sidecar.RosterEntry `json:"roster"`
}

type feedFilterMatch struct {
	Name         string           `json:"name"`
	Rows         json.RawMessage  `json:"rows"`
	AnalysisRows json.RawMessage  `json:"analysisRows"`
	Facts        feedFacts        `json:"facts"`
	Cases        []feedFilterCase `json:"cases"`
}

type feedFilterDoc struct {
	Generator     string            `json:"generator"`
	RowKinds      []string          `json:"rowKinds"`
	AnalysisKinds []string          `json:"analysisKinds"`
	Matches       []feedFilterMatch `json:"matches"`
}

// feedAnalysisKinds are the event kinds the feed reads from the analysis side
// (death drops), outside rows.json until the analysis stream carries them.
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

// eventFilterOf maps a matrix filter onto models.EventFilter, the way the
// frontend's buildFeedQuery names map onto the Go wire fields. An empty kinds
// list is the feed's whole row stream (rows.json plus the analysis drops), not
// every store kind.
func eventFilterOf(matchID int64, f map[string]any, offset, limit int) models.EventFilter {
	// The row stream is rows.json plus the analysis rows (drops) the feed reads.
	kinds := append(append([]string{}, sidecar.ReplayRowKinds...), feedAnalysisKinds...)
	ef := models.EventFilter{MatchID: matchID, Offset: offset, Limit: limit, Kinds: kinds}
	str := func(k string) string { s, _ := f[k].(string); return s }
	num := func(k string) float64 { v, _ := f[k].(float64); return v }
	if v, ok := f["roundFrom"].(int); ok {
		ef.RoundFrom = v
	}
	if v, ok := f["roundTo"].(int); ok {
		ef.RoundTo = v
	}
	if ks, ok := f["kinds"].([]string); ok && len(ks) > 0 {
		ef.Kinds = ks
	}
	ef.SteamID = str("steamId")
	if ids, ok := f["steamIds"].([]string); ok {
		ef.SteamIDs = ids
		if ids == nil {
			ef.SteamIDs = []string{}
		}
	}
	ef.Side = str("side")
	ef.Team = str("team")
	ef.KillRole = str("killRole")
	ef.Weapon = str("weapon")
	ef.DistanceMin = num("distanceMin")
	ef.DistanceMax = num("distanceMax")
	if v, ok := f["headshotOnly"].(bool); ok {
		ef.HeadshotOnly = v
	}
	if bb, ok := f["bbox"].(map[string]any); ok {
		ef.BBox = &models.BBox{MinX: bbNum(bb, "minX"), MinY: bbNum(bb, "minY"), MaxX: bbNum(bb, "maxX"), MaxY: bbNum(bb, "maxY")}
	}
	return ef
}

func bbNum(m map[string]any, k string) float64 { v, _ := m[k].(float64); return v }

// TestGoldenReplayFeedFilterFixture pins the frontend filter language to the
// store's matcher. For every golden demo it writes the rows.json stream and the
// store's GetEvents answer (seqs, in order) for a fixed matrix of filters; the
// committed fixture must match byte for byte (regenerate with
// SPECTRA_WRITE_FEED_FIXTURE=1). rowfilter.test.js replays the same filters over
// the rows and deep-compares by seq.
func TestGoldenReplayFeedFilterFixture(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping golden-demo parse in -short mode")
	}
	files, err := filepath.Glob("../../../golden/*.dem.zst")
	if err != nil {
		t.Fatalf("glob golden demos: %v", err)
	}
	doc := feedFilterDoc{
		Generator:     "internal/integration TestGoldenReplayFeedFilterFixture",
		RowKinds:      sidecar.ReplayRowKinds,
		AnalysisKinds: feedAnalysisKinds,
	}
	for _, path := range files {
		name := filepath.Base(path)
		if name != feedFilterDemo {
			continue
		}
		if skip, reason := shouldSkip(path); skip {
			t.Logf("%s: %s", name, reason)
			continue
		}
		m := parseGoldenDemo(t, path)
		dbDir := t.TempDir()
		st, err := store.Open(filepath.Join(dbDir, "feedfilter.db"))
		if err != nil {
			t.Fatalf("open store: %v", err)
		}
		id, err := st.CreateMatchRow(path, "sha-"+name, 0)
		if err != nil {
			t.Fatalf("CreateMatchRow: %v", err)
		}
		if err := st.SaveExtracted(id, m); err != nil {
			t.Fatalf("%s: SaveExtracted: %v", name, err)
		}
		rows, err := library.ReplayRows(st, id)
		if err != nil {
			t.Fatalf("%s: ReplayRows: %v", name, err)
		}
		raw, err := sidecar.EncodeRows(rows)
		if err != nil {
			t.Fatalf("%s: EncodeRows: %v", name, err)
		}
		drops, err := st.GetEvents(models.EventFilter{MatchID: id, Kinds: feedAnalysisKinds, Limit: store.MaxEventLimit})
		if err != nil {
			t.Fatalf("%s: GetEvents(drops): %v", name, err)
		}
		dropFacts := make([]sidecar.RowFact, 0, len(drops))
		for _, e := range drops {
			dropFacts = append(dropFacts, sidecar.RowFact{
				Seq: e.Seq, Tick: e.Tick, Round: e.Round, Kind: e.Kind,
				Attacker: e.Attacker, AttackerName: e.AttackerName, Victim: e.Victim, VictimName: e.VictimName,
				Assister: e.Assister, AssisterName: e.AssisterName, Weapon: e.Weapon,
				Headshot: e.Headshot, Wallbang: e.Wallbang, Noscope: e.Noscope,
				AttackerInAir: e.AttackerInAir, PostMatch: e.PostMatch,
				Distance: e.Distance, Hitgroup: e.Hitgroup, Dmg: e.Dmg, Site: e.Site,
				PosX: e.PosX, PosY: e.PosY, PosZ: e.PosZ,
				AttackerPosX: e.AttackerPosX, AttackerPosY: e.AttackerPosY, AttackerPosZ: e.AttackerPosZ,
			})
		}
		analysisRaw, err := sidecar.EncodeRows(dropFacts)
		if err != nil {
			t.Fatalf("%s: EncodeRows(drops): %v", name, err)
		}
		facts := library.ReplayFacts(m)
		fm := feedFilterMatch{
			Name: name, Rows: raw, AnalysisRows: analysisRaw,
			Facts: feedFacts{SideSwitches: facts.SideSwitches, RoundSides: facts.RoundSides, Roster: facts.Roster},
		}
		for _, c := range feedMatrix(rows) {
			got, err := st.GetEvents(eventFilterOf(id, c.Filter, c.Offset, c.Limit))
			if err != nil {
				t.Fatalf("%s/%s: GetEvents: %v", name, c.Name, err)
			}
			seqs := []int{}
			for _, e := range got {
				seqs = append(seqs, e.Seq)
			}
			c.Seqs = seqs
			fm.Cases = append(fm.Cases, c)
		}
		doc.Matches = append(doc.Matches, fm)
		_ = st.Close()
	}
	if len(doc.Matches) == 0 {
		t.Skip("no golden demos present")
	}
	out, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("marshal fixture: %v", err)
	}
	if os.Getenv("SPECTRA_WRITE_FEED_FIXTURE") != "" {
		if err := os.WriteFile(feedFilterFixture, out, 0o644); err != nil { //nolint:gosec // test fixture
			t.Fatalf("write fixture: %v", err)
		}
		return
	}
	committed, err := os.ReadFile(feedFilterFixture)
	if err != nil {
		t.Fatalf("read fixture (regenerate with SPECTRA_WRITE_FEED_FIXTURE=1): %v", err)
	}
	if !bytes.Equal(committed, out) {
		t.Fatalf("%s is stale: the store's filter answers changed (regenerate with SPECTRA_WRITE_FEED_FIXTURE=1)", feedFilterFixture)
	}
}
