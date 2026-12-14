package integration_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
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
	Cases []feedFilterCase `json:"cases"`
}

type feedFilterCase struct {
	Name   string         `json:"name"`
	Filter map[string]any `json:"filter"`
	Seqs   []int          `json:"seqs"`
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
	single, hasSingle := raw["steamId"].(string)
	if hasSingle && single != "" {
		f.restricted = true
		f.ids = []string{single}
	}
	if list, ok := raw["steamIds"]; ok {
		ids := asStrings(list)
		if !f.restricted {
			f.ids = ids
			f.restricted = true
		} else {
			keep := []string{}
			for _, id := range ids {
				if id == single {
					keep = append(keep, id)
				}
			}
			f.ids = keep
		}
	}
	f.killRole, _ = raw["killRole"].(string)
	f.side, _ = raw["side"].(string)
	f.team, _ = raw["team"].(string)
	return f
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

// expectedSeqs computes the rows a filter admits, from the stored facts only.
func expectedSeqs(rows []sidecar.RowFact, f oracleFilter, facts teamFacts) []int {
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
	out := []int{}
	for _, r := range rows {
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
		if f.roundFrom != 0 && !(r.Round >= f.roundFrom) {
			continue
		}
		if f.roundTo != 0 && !(r.Round <= f.roundTo) {
			continue
		}
		if len(f.kinds) > 0 && !f.kinds[r.Kind] {
			continue
		}
		if f.restricted {
			if len(f.ids) == 0 || !(inIDs(r.Attacker) || inIDs(r.Victim)) {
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
		out = append(out, r.Seq)
	}
	return out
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
	if err := analytics.Compute(st, id, cfg); err != nil {
		t.Fatalf("analytics.Compute: %v", err)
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
		want := expectedSeqs(rows, decodeFilter(t, c.Filter), facts)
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
