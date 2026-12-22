package integration_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/analytics"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// teamSidesFixture is the compact per-match capture of the side-switch rule's stored values
// (the team↔side mapping, the round and match winner teams, the per-player team and won) and
// of the team-role aggregates that read them. Every value is a stored row, so the fixture is
// the same whether the team stamps were written at import or by the TeamSides derivation.
type teamSidesFixture struct {
	Rounds        [][]any `json:"rounds"`         // number, winner, winner_team
	Match         [][]any `json:"match"`          // score_ct, score_t, winner_team
	PlayerStats   [][]any `json:"player_stats"`   // steam_id, side, team, won
	RoundEconomy  [][]any `json:"round_economy"`  // round, side, team
	RoundSides    [][]any `json:"round_sides"`    // round, steam_id, side, team
	RoundSideCls  [][]any `json:"round_side_cls"` // round, side, team, verdict
	TeamRoleWins  [][]any `json:"team_role_wins"` // team, verdict, rounds won (side-class rounds, winner_team = team)
	TeamRoleTotal [][]any `json:"team_role_total"`
}

// teamSidesQueries are the stored-value reads. The aggregate queries are the twins of the
// team-role metric SQL in schema.sql (round_side_classes joined to rounds on winner_team).
var teamSidesQueries = []struct {
	name string
	sql  string
	dst  func(*teamSidesFixture) *[][]any
}{
	{"rounds", `SELECT number, winner, winner_team FROM rounds WHERE match_id = ? ORDER BY number`,
		func(f *teamSidesFixture) *[][]any { return &f.Rounds }},
	{"match", `SELECT score_ct, score_t, winner_team FROM matches WHERE id = ?`,
		func(f *teamSidesFixture) *[][]any { return &f.Match }},
	{"player_stats", `SELECT steam_id, side, team, won FROM player_stats WHERE match_id = ? ORDER BY steam_id`,
		func(f *teamSidesFixture) *[][]any { return &f.PlayerStats }},
	{"round_economy", `SELECT round, side, team FROM round_economy WHERE match_id = ? ORDER BY round, side`,
		func(f *teamSidesFixture) *[][]any { return &f.RoundEconomy }},
	{"round_sides", `SELECT round, steam_id, side, team FROM round_player_sides WHERE match_id = ? ORDER BY round, steam_id`,
		func(f *teamSidesFixture) *[][]any { return &f.RoundSides }},
	{"round_side_cls", `SELECT round, side, team, verdict FROM round_side_classes WHERE match_id = ? ORDER BY round, side`,
		func(f *teamSidesFixture) *[][]any { return &f.RoundSideCls }},
	{"team_role_wins", `SELECT own.team, own.verdict, SUM(CASE WHEN rd.winner_team = own.team THEN 1 ELSE 0 END) FROM round_side_classes AS own JOIN rounds AS rd ON rd.match_id = own.match_id AND rd.number = own.round WHERE own.match_id = ? AND own.side <> '' AND own.team <> '' AND own.verdict IS NOT NULL AND rd.winner <> '' AND rd.winner_team <> '' GROUP BY own.team, own.verdict ORDER BY own.team, own.verdict`,
		func(f *teamSidesFixture) *[][]any { return &f.TeamRoleWins }},
	{"team_role_total", `SELECT own.team, own.verdict, COUNT(*) FROM round_side_classes AS own JOIN rounds AS rd ON rd.match_id = own.match_id AND rd.number = own.round WHERE own.match_id = ? AND own.side <> '' AND own.team <> '' AND own.verdict IS NOT NULL AND rd.winner <> '' AND rd.winner_team <> '' GROUP BY own.team, own.verdict ORDER BY own.team, own.verdict`,
		func(f *teamSidesFixture) *[][]any { return &f.TeamRoleTotal }},
}

// TestTeamSidesEquivalence pins the stored side-switch values over every golden demo. With
// TEAMSIDES_UPDATE=1 it rewrites testdata/teamsides_golden.json; otherwise it compares the
// current stored values to the fixture and fails on any difference.
func TestTeamSidesEquivalence(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping golden-demo parse in -short mode")
	}
	files, err := filepath.Glob("../../../golden/*.dem.zst")
	if err != nil {
		t.Fatalf("glob golden demos: %v", err)
	}
	if len(files) == 0 {
		t.Skip("no golden demos present")
	}
	got := map[string]*teamSidesFixture{}
	for _, path := range files {
		name := filepath.Base(path)
		if skip, reason := shouldSkip(path); skip {
			t.Logf("%s: %s", name, reason)
			continue
		}
		m := parseGoldenDemo(t, path)
		st, err := store.Open(filepath.Join(t.TempDir(), "teamsides.db"))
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
		cfg := analytics.ConfigFrom(models.AnalysisConfig{
			TradeWindowS:     5.0,
			TradeOppDistance: store.DefaultConfig.TradeOppDistance,
			VisGridN:         store.DefaultConfig.VisGridN, VisRequired: store.DefaultConfig.VisRequired, VisMinTicks: store.DefaultConfig.VisMinTicks, VisGapTicks: store.DefaultConfig.VisGapTicks, VisMaxDistance: store.DefaultConfig.VisMaxDistance,
		}, defaultBuy(), 0)
		if err := analytics.ComputeContextDeferCareer(context.Background(), st, id, cfg, nil); err != nil {
			t.Fatalf("%s: analytics.ComputeContextDeferCareer: %v", name, err)
		}
		f := &teamSidesFixture{}
		for _, q := range teamSidesQueries {
			res, err := st.RunReadOnly(q.sql, []any{id}, 100000, 5000)
			if err != nil {
				t.Fatalf("%s: %s: %v", name, q.name, err)
			}
			*q.dst(f) = normalizeRows(res.Rows)
		}
		got[name] = f
	}
	const fixturePath = "testdata/teamsides_golden.json"
	if os.Getenv("TEAMSIDES_UPDATE") != "" {
		b, err := json.MarshalIndent(got, "", " ")
		if err != nil {
			t.Fatalf("encode fixture: %v", err)
		}
		if err := os.WriteFile(fixturePath, append(b, '\n'), 0o600); err != nil {
			t.Fatalf("write fixture: %v", err)
		}
		return
	}
	raw, err := os.ReadFile(fixturePath)
	if err != nil {
		t.Fatalf("read fixture (capture it with TEAMSIDES_UPDATE=1): %v", err)
	}
	want := map[string]*teamSidesFixture{}
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatalf("decode fixture: %v", err)
	}
	for name, g := range got {
		w, ok := want[name]
		if !ok {
			t.Errorf("%s: not in the fixture", name)
			continue
		}
		gj, _ := json.Marshal(g)
		wj, _ := json.Marshal(w)
		if !reflect.DeepEqual(gj, wj) {
			t.Errorf("%s: stored team-side values differ from the fixture", name)
		}
	}
	for name := range want {
		if _, ok := got[name]; !ok && len(files) > 0 {
			t.Logf("%s: in the fixture but not parsed this run (skipped)", name)
		}
	}
}

// normalizeRows round-trips rows through JSON so the captured and the compared values share one
// shape (sqlite's int64 and the decoded float64 compare equal once encoded).
func normalizeRows(rows [][]any) [][]any {
	if rows == nil {
		return [][]any{}
	}
	b, _ := json.Marshal(rows)
	var out [][]any
	_ = json.Unmarshal(b, &out)
	return out
}
