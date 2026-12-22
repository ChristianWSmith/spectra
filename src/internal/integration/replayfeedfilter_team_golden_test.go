package integration_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/analytics"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/sidecar"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// feedFilterFixturePath is the frontend's frozen feed-filter matrix. Its
// header (the top-level "generator") names this test: the team cases are
// computed here from the stored tables, not hand-regenerated.
const feedFilterFixturePath = "../../frontend/test/fixtures/replay-feed-filter.json"

// feedFilterTeamCases are the fixture cases this oracle owns: every case whose
// filter reads the team key (team-ct, team-t-damage, side-and-team,
// side-team-player). The other cases of the matrix are not checked here.
var feedFilterTeamCases = []string{"team-ct", "team-t-damage", "side-and-team", "side-team-player"}

// feedFilterKeys are the filter keys the oracle understands. A fixture filter
// carrying any other key fails the test, so a clause is never silently ignored.
var feedFilterKeys = map[string]bool{
	"kinds": true, "roundFrom": true, "roundTo": true, "steamId": true,
	"steamIds": true, "killRole": true, "side": true, "team": true,
	"weapon": true, "distanceMin": true, "distanceMax": true,
	"headshotOnly": true, "bbox": true,
}

type feedFilterFixture struct {
	Matches []feedFilterMatch `json:"matches"`
}

type feedFilterMatch struct {
	Name string `json:"name"`
	Rows struct {
		S    []string `json:"s"`
		Rows [][]any  `json:"rows"`
	} `json:"rows"`
	AnalysisRows struct {
		S    []string `json:"s"`
		Rows [][]any  `json:"rows"`
	} `json:"analysisRows"`
	Facts feedFacts        `json:"facts"`
	Cases []feedFilterCase `json:"cases"`
}

type feedFilterCase struct {
	Name   string         `json:"name"`
	Filter map[string]any `json:"filter"`
	Offset int            `json:"offset"`
	Limit  int            `json:"limit"`
	Seqs   []int          `json:"seqs"`
}

// feedFacts are the meta facts the side clause reads and the teams rows the
// team clause reads (the fixture's copy; rowfilter.test.js feeds them to
// filterEventRows). The team rows are one per counted round, the stored
// team↔side map of round_economy.
type feedFacts struct {
	SideSwitches int                   `json:"sideSwitches"`
	RoundSides   []sidecar.RoundSide   `json:"roundSides"`
	Roster       []sidecar.RosterEntry `json:"roster"`
	Teams        []feedTeamFact        `json:"teams"`
}

// feedTeamFact is one round's team block as rowfilter's sideIndexOf reads it.
type feedTeamFact struct {
	Round    int    `json:"round"`
	TeamOnCT string `json:"teamOnCT"`
	TeamOnT  string `json:"teamOnT"`
}

// teamFacts are the stored per-round facts the team and side clauses read:
// the side and team of every player in every round (round_player_sides) and
// the team on each side of each round (round_economy, the stored team↔side map).
type teamFacts struct {
	sideAt map[string]string // round|steam -> side
	teamAt map[string]string // round|steam -> team (round_player_sides.team)
}

func factKey(round int, steam string) string { return fmt.Sprintf("%d|%s", round, steam) }

// loadTeamFacts reads the stored tables and checks them against each other:
// a player's stored team must be the team the stored map puts on the side they
// held that round, so the oracle never trusts one table over the other.
func loadTeamFacts(t *testing.T, st *store.Store, matchID int64) teamFacts {
	t.Helper()
	econ := map[string]string{} // round|side -> team
	res, err := st.RunReadOnly(`SELECT round, side, team FROM round_economy WHERE match_id = ?`, []any{matchID}, 100000, 5000)
	if err != nil {
		t.Fatalf("round_economy: %v", err)
	}
	for _, r := range res.Rows {
		econ[fmt.Sprintf("%d|%s", asInt(r[0]), asStr(r[1]))] = asStr(r[2])
	}
	out := teamFacts{sideAt: map[string]string{}, teamAt: map[string]string{}}
	res, err = st.RunReadOnly(`SELECT round, steam_id, side, team FROM round_player_sides WHERE match_id = ?`, []any{matchID}, 100000, 5000)
	if err != nil {
		t.Fatalf("round_player_sides: %v", err)
	}
	for _, r := range res.Rows {
		round, steam, side, team := asInt(r[0]), asStr(r[1]), asStr(r[2]), asStr(r[3])
		k := factKey(round, steam)
		out.sideAt[k] = side
		out.teamAt[k] = team
		if side == "" {
			if team != "" {
				t.Errorf("round %d %s: no side but team %q", round, steam, team)
			}
			continue
		}
		mapped, ok := econ[fmt.Sprintf("%d|%s", round, side)]
		if !ok {
			t.Errorf("round %d %s: side %s has no round_economy row", round, steam, side)
			continue
		}
		if team != mapped {
			t.Errorf("round %d %s: stored team %q, but round_economy maps side %s to %q", round, steam, team, side, mapped)
		}
	}
	return out
}

// asInt and asStr read a sqlite value the way RunReadOnly returns it.
func asInt(v any) int {
	switch x := v.(type) {
	case int64:
		return int(x)
	case float64:
		return int(x)
	case int:
		return x
	}
	return 0
}

func asStr(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

// oracleFilter is the decoded fixture filter, restricted to feedFilterKeys.
type oracleFilter struct {
	kinds      map[string]bool
	roundFrom  int
	roundTo    int
	ids        []string // the player scope; nil when unrestricted
	restricted bool
	killRole   string
	side, team string
	weapon     string
	distMin    float64
	distMax    float64
	headshot   bool
	bbox       *[4]float64 // minX, minY, maxX, maxY
}

func decodeFilter(t *testing.T, raw map[string]any) oracleFilter {
	t.Helper()
	for k := range raw {
		if !feedFilterKeys[k] {
			t.Fatalf("filter key %q has no oracle clause", k)
		}
	}
	f := oracleFilter{kinds: map[string]bool{}}
	for _, k := range asStrings(raw["kinds"]) {
		f.kinds[k] = true
	}
	if v, ok := raw["roundFrom"].(float64); ok {
		f.roundFrom = int(v)
	}
	if v, ok := raw["roundTo"].(float64); ok {
		f.roundTo = int(v)
	}
	// playerScope: the single SteamID and the list both restrict; together
	// they intersect (store.playerScope).
	// playerScope mirrors rowfilter.js playerScope: the single id and the
	// list both restrict; together they intersect; every id is NUL-scrubbed
	// and a blank id never admits anyone.
	single := scrubNUL(strOf(raw, "steamId"))
	restricted := false
	ids := []string{}
	if list, ok := raw["steamIds"]; ok {
		restricted = true
		for _, id := range asStrings(list) {
			if s := scrubNUL(id); s != "" {
				ids = append(ids, s)
			}
		}
	}
	if single == "" {
		f.ids, f.restricted = ids, restricted
	} else if !restricted {
		f.ids, f.restricted = []string{single}, true
	} else {
		keep := []string{}
		for _, id := range ids {
			if id == single {
				keep = append(keep, id)
			}
		}
		f.ids, f.restricted = keep, true
	}
	f.killRole, _ = raw["killRole"].(string)
	f.side, _ = raw["side"].(string)
	f.team, _ = raw["team"].(string)
	f.weapon, _ = raw["weapon"].(string)
	// scrub mirrors rowfilter.js scrub: NUL bytes are stripped from every
	// string bound (the store's own scrub), so a NUL-suffixed id is the id.
	f.killRole, f.side, f.team, f.weapon = scrubNUL(f.killRole), scrubNUL(f.side), scrubNUL(f.team), scrubNUL(f.weapon)
	// num() coercion mirrors rowfilter.js num: anything non-numeric is 0 (unset).
	num := func(k string) float64 {
		if v, ok := raw[k].(float64); ok {
			return v
		}
		return 0
	}
	f.distMin, f.distMax = num("distanceMin"), num("distanceMax")
	f.headshot, _ = raw["headshotOnly"].(bool)
	if bb, ok := raw["bbox"].(map[string]any); ok {
		f.bbox = &[4]float64{numOf(bb, "minX"), numOf(bb, "minY"), numOf(bb, "maxX"), numOf(bb, "maxY")}
	}
	return f
}

// numOf reads one bbox coordinate the way rowfilter.js num does (non-numeric → 0).
func numOf(m map[string]any, k string) float64 {
	if v, ok := m[k].(float64); ok {
		return v
	}
	return 0
}

func asStrings(v any) []string {
	list, _ := v.([]any)
	out := make([]string, 0, len(list))
	for _, x := range list {
		if s, ok := x.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// strOf reads a string bound, "" for anything else.
func strOf(m map[string]any, k string) string {
	s, _ := m[k].(string)
	return s
}

// scrubNUL mirrors rowfilter.js scrub: NUL bytes are stripped (store.scrub).
func scrubNUL(s string) string { return strings.ReplaceAll(s, "\x00", "") }

// scopedGrenades and scopedKinds mirror rowfilter.js: the kinds a side or team
// key constrains. Every other kind passes the endpoint test.
var scopedGrenades = map[string]bool{"grenade": true, "grenade_throw": true, "grenade_bounce": true, "decoy_activated": true}

// endpointPass is the per-kind endpoint scoping (store.endpointScopeClause):
// a kill follows the kill role, damage the victim, the grenade kinds the
// thrower, and any other kind is unconstrained.
func endpointPass(r sidecar.RowFact, killRole string, pred func(steam string) bool) bool {
	switch {
	case r.Kind == "kill":
		switch killRole {
		case "victim":
			return pred(r.Victim)
		case "attacker":
			return pred(r.Attacker)
		}
		return pred(r.Attacker) || pred(r.Victim)
	case r.Kind == "damage":
		return pred(r.Victim)
	case scopedGrenades[r.Kind]:
		return pred(r.Attacker)
	}
	return true
}

// pickupInLayer mirrors drops.js pickupInLayer: a weapon_pickup row's filter
// membership follows its stored cat — gun/util/kit belong to the drop layer,
// "other" (knife, C4, armour) matches no filter; every other kind passes.
func pickupInLayer(r sidecar.RowFact) bool {
	if r.Kind != "weapon_pickup" {
		return true
	}
	return r.Cat == "gun" || r.Cat == "util" || r.Cat == "kit"
}

// inRect mirrors rowfilter.js inRect: a missing coordinate is SQL NULL-ish and
// never satisfies the box.
func inRect(x, y *float64, b *[4]float64) bool {
	if x == nil || y == nil {
		return false
	}
	return *x >= b[0] && *x <= b[2] && *y >= b[1] && *y <= b[3]
}

// expectedSeqs computes the rows a filter admits, from the stored facts only.
// It is THE Go mirror of rowfilter.js matcherFor (every clause the fixture's
// matrix exercises), so both the team-case oracle and the fixture generator
// run the frontend's own language.
func expectedSeqs(rows []sidecar.RowFact, f oracleFilter, facts teamFacts, offset, limit int) []int {
	sideOn := f.side == "ct" || f.side == "t"
	teamOn := f.team == "ct" || f.team == "t"
	inIDs := func(s string) bool {
		for _, id := range f.ids {
			if id == s {
				return true
			}
		}
		return false
	}
	matched := []int{}
	for _, r := range rows {
		if !pickupInLayer(r) {
			continue
		}
		if sideOn && !endpointPass(r, f.killRole, func(s string) bool {
			return facts.sideAt[factKey(r.Round, s)] == f.side
		}) {
			continue
		}
		if teamOn && !endpointPass(r, f.killRole, func(s string) bool {
			return facts.teamAt[factKey(r.Round, s)] == f.team
		}) {
			continue
		}
		if f.roundFrom != 0 && r.Round < f.roundFrom {
			continue
		}
		if f.roundTo != 0 && r.Round > f.roundTo {
			continue
		}
		if len(f.kinds) > 0 && !f.kinds[r.Kind] {
			continue
		}
		if f.restricted {
			if len(f.ids) == 0 || (!inIDs(r.Attacker) && !inIDs(r.Victim)) {
				continue
			}
		}
		if len(f.ids) > 0 {
			if f.killRole == "attacker" && r.Kind == "kill" && !inIDs(r.Attacker) {
				continue
			}
			if f.killRole == "victim" && r.Kind == "kill" && !inIDs(r.Victim) {
				continue
			}
		}
		if f.weapon != "" && r.Weapon != f.weapon {
			continue
		}
		if f.distMin > 0 && !(r.Distance >= f.distMin) {
			continue
		}
		if f.distMax > 0 && !(r.Distance <= f.distMax) {
			continue
		}
		if f.headshot && !r.Headshot {
			continue
		}
		if f.bbox != nil {
			// Either endpoint inside the box: the victim/hit position or the attacker's.
			if !inRect(r.PosX, r.PosY, f.bbox) && !inRect(r.AttackerPosX, r.AttackerPosY, f.bbox) {
				continue
			}
		}
		matched = append(matched, r.Seq)
	}
	// Paging mirrors filterEventRows: offset <= 0 is 0, limit <= 0 is the
	// default page cap (rowfilter DEFAULT_EVENT_LIMIT).
	from := offset
	if from < 0 {
		from = 0
	}
	n := limit
	if n <= 0 {
		n = 50000
	}
	if from >= len(matched) {
		return []int{}
	}
	end := from + n
	if end > len(matched) {
		end = len(matched)
	}
	return matched[from:end]
}

// TestGoldenReplayFeedFilterTeamCases checks the frozen feed-filter fixture's
// team cases (replay-feed-filter.json) against an oracle built from the stored
// tables of the golden de_anubis match: the rows are the store's replay event
// rows (oracleRows), the player's team in a round is round_player_sides.team
// (checked against the stored round_economy team↔side map), and the filter is
// the fixture's own. The fixture's row stream must be the same rows, in order.
// It fails on any drift; the fixture is never rewritten by this test.
func TestGoldenReplayFeedFilterTeamCases(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping golden-demo parse in -short mode")
	}
	const demo = "de_anubis.dem.zst"
	path := filepath.Join("../../../golden", demo)
	if skip, reason := shouldSkip(path); skip {
		t.Skipf("%s: %s", demo, reason)
	}
	raw, err := os.ReadFile(feedFilterFixturePath)
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	var fx feedFilterFixture
	if err := json.Unmarshal(raw, &fx); err != nil {
		t.Fatalf("decode fixture: %v", err)
	}
	var fm *feedFilterMatch
	for i := range fx.Matches {
		if fx.Matches[i].Name == demo {
			fm = &fx.Matches[i]
		}
	}
	if fm == nil {
		t.Fatalf("fixture has no %s match", demo)
	}

	m := parseGoldenDemo(t, path)
	st, err := store.Open(filepath.Join(t.TempDir(), "feedfilter.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = st.Close() }()
	id, err := st.CreateMatchRow(path, "sha-"+demo, 0)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	if err := st.SaveExtracted(id, m); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	cfg := analytics.ConfigFrom(models.AnalysisConfig{
		TradeWindowS:     5.0,
		TradeOppDistance: store.DefaultConfig.TradeOppDistance,
		VisGridN:         store.DefaultConfig.VisGridN, VisRequired: store.DefaultConfig.VisRequired, VisMinTicks: store.DefaultConfig.VisMinTicks, VisGapTicks: store.DefaultConfig.VisGapTicks, VisMaxDistance: store.DefaultConfig.VisMaxDistance,
	}, defaultBuy(), 0)
	if err := analytics.ComputeContextDeferCareer(context.Background(), st, id, cfg, nil); err != nil {
		t.Fatalf("analytics.ComputeContextDeferCareer: %v", err)
	}

	rows := oracleRows(t, st, id)
	facts := loadTeamFacts(t, st, id)

	// The fixture's row stream is the same universe the oracle filters.
	if len(fm.Rows.Rows) != len(rows) {
		t.Fatalf("fixture rows: %d, store rows: %d", len(fm.Rows.Rows), len(rows))
	}
	for i, r := range fm.Rows.Rows {
		if seq := asInt(r[0]); seq != rows[i].Seq {
			t.Fatalf("fixture row %d: seq %d, store seq %d", i, seq, rows[i].Seq)
		}
	}

	checked := 0
	for _, name := range feedFilterTeamCases {
		var c *feedFilterCase
		for i := range fm.Cases {
			if fm.Cases[i].Name == name {
				c = &fm.Cases[i]
			}
		}
		if c == nil {
			t.Errorf("fixture has no case %q", name)
			continue
		}
		want := expectedSeqs(rows, decodeFilter(t, c.Filter), facts, c.Offset, c.Limit)
		if !reflect.DeepEqual(c.Seqs, want) {
			t.Errorf("%s: fixture has %d seqs, the stored-table oracle has %d (first differing seq: %s)",
				name, len(c.Seqs), len(want), firstDiff(c.Seqs, want))
		} else {
			t.Logf("%s: %d seqs, matches the stored-table oracle", name, len(want))
		}
		checked++
	}
	if checked != len(feedFilterTeamCases) {
		t.Fatalf("checked %d team cases, want %d", checked, len(feedFilterTeamCases))
	}
}

// firstDiff names the first seq where the two lists part ways, for the failure.
func firstDiff(got, want []int) string {
	for i := 0; i < len(got) || i < len(want); i++ {
		g, w := -1, -1
		if i < len(got) {
			g = got[i]
		}
		if i < len(want) {
			w = want[i]
		}
		if g != w {
			return fmt.Sprintf("index %d fixture %d oracle %d", i, g, w)
		}
	}
	return "none"
}
