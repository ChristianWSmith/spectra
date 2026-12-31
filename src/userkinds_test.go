package main

import (
	"math"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/metrics"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// userKillsPositive and userDeathsNegative are the positions shape of the built-in
// kills and deaths populations, written as user SQL: a kill plots the attacker's
// position (the victim's when that is NULL), a death the victim's.
const (
	userKillsPositive = `SELECT match_id, round, COALESCE(apos_x, pos_x) AS x, COALESCE(apos_y, pos_y) AS y,
		attacker AS subject_key FROM events WHERE match_id = :match_id AND kind = 'kill'`
	userDeathsNegative = `SELECT match_id, round, pos_x AS x, pos_y AS y,
		victim AS subject_key FROM events WHERE match_id = :match_id AND kind = 'kill'`
	userKillsByZone = `SELECT attacker AS subject_key, 'de_test|A' AS dim, COUNT(*) AS value
		FROM events WHERE match_id = :match_id AND kind = 'kill' AND attacker <> '' GROUP BY attacker`
)

// noFilter is the view filter of a read that sets no round, player, team or floor.
var noFilter = HeatmapFilter{RoundFrom: -1, RoundTo: -1}

func openUserKindService(t *testing.T, name string) (*UserKindService, *store.Store) {
	t.Helper()
	useTempXDG(t)
	st, err := store.Open(filepath.Join(t.TempDir(), name+".db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return &UserKindService{st: st}, st
}

// TestUserKindPolarMatchesKD: a polar user heatmap built from the kills and deaths
// positions is the built-in K/D grid: the same raster per source, the same signed combine.
func TestUserKindPolarMatchesKD(t *testing.T) {
	us, st := openUserKindService(t, "userkd")
	id := seedGoldenMatch(t, st, "sha-user-kd", 0)
	as := newTestAnalytics(t, st)
	f := HeatmapFilter{RoundFrom: -1, RoundTo: -1}

	want, err := as.GetHeatmapKD(id, f)
	if err != nil {
		t.Fatalf("GetHeatmapKD: %v", err)
	}
	if want.Max <= 0 {
		t.Fatal("K/D has no signal; the fixture no longer exercises the combine")
	}
	got, err := us.GetUserHeatmap(matchScope(id), UserKindDef{Kind: UserKindHeatmap, Polar: true,
		Positive: userKillsPositive, Negative: userDeathsNegative,
		PositiveLabel: "Kills", NegativeLabel: "Deaths"}, f)
	if err != nil {
		t.Fatalf("GetUserHeatmap: %v", err)
	}
	if !got.Signed {
		t.Fatal("a polar user kind's grid is not marked signed; the layer would draw it unsigned")
	}
	if got.Samples != want.Samples || got.Max != want.Max || len(got.Cells) != len(want.Cells) {
		t.Fatalf("user polar grid metadata differs from K/D: samples %d/%d max %v/%v",
			got.Samples, want.Samples, got.Max, want.Max)
	}
	for i := range want.Cells {
		if math.Abs(got.Cells[i]-want.Cells[i]) > 1e-9 {
			t.Fatalf("cell %d = %v, want %v", i, got.Cells[i], want.Cells[i])
		}
	}
}

// TestUserKindZonesRows: a zones kind returns the per-zone rows of its statement, as a
// metric's rows.
func TestUserKindZonesRows(t *testing.T) {
	us, st := openUserKindService(t, "userzones")
	id := seedGoldenMatch(t, st, "sha-user-zones", 0)
	rows, err := us.GetUserZoneValues(matchScope(id), UserKindDef{Kind: UserKindZones, Positive: userKillsByZone}, noFilter)
	if err != nil {
		t.Fatalf("GetUserZoneValues: %v", err)
	}
	if len(rows) == 0 {
		t.Fatal("no zone rows")
	}
	for _, r := range rows {
		if r.Dim != "de_test|A" || r.Value == nil || *r.Value <= 0 {
			t.Fatalf("row %+v: want dim de_test|A and a positive value", r)
		}
	}
}

// TestUserKindRefusals: the run and the check refuse what the shape and the gates forbid.
func TestUserKindRefusals(t *testing.T) {
	us, st := openUserKindService(t, "userrefuse")
	id := seedGoldenMatch(t, st, "sha-user-refuse", 0)
	f := HeatmapFilter{RoundFrom: -1, RoundTo: -1}
	cases := map[string]struct {
		def  UserKindDef
		want string
	}{
		"missing y": {UserKindDef{Kind: UserKindHeatmap,
			Positive: `SELECT match_id, round, pos_x AS x, victim AS subject_key FROM events WHERE match_id = :match_id`}, "y"},
		"steam bind": {UserKindDef{Kind: UserKindHeatmap,
			Positive: `SELECT match_id, round, pos_x AS x, pos_y AS y, victim AS subject_key FROM events WHERE victim = :steam_id`}, ":steam_id"},
		"write": {UserKindDef{Kind: UserKindHeatmap, Positive: `DELETE FROM events`}, ""},
		"no table": {UserKindDef{Kind: UserKindHeatmap,
			Positive: `SELECT match_id, round, 1 AS x, 1 AS y, '' AS subject_key FROM secret_table`}, ""},
		"polar, no labels": {UserKindDef{Kind: UserKindHeatmap, Polar: true,
			Positive: userKillsPositive, Negative: userDeathsNegative}, "label"},
		"polar zones": {UserKindDef{Kind: UserKindZones, Polar: true,
			Positive: userKillsByZone, Negative: userKillsByZone}, "polar"},
	}
	for name, c := range cases {
		var err error
		if c.def.Kind == UserKindZones {
			_, err = us.GetUserZoneValues(matchScope(id), c.def, noFilter)
		} else {
			_, err = us.GetUserHeatmap(matchScope(id), c.def, f)
		}
		if err == nil {
			t.Errorf("%s: ran, want a refusal", name)
			continue
		}
		if c.want != "" && !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %q, want it to name %q", name, err, c.want)
		}
	}
	if _, err := us.GetUserHeatmap(matchScope(id), UserKindDef{Kind: UserKindHeatmap, Positive: userKillsPositive}, f); err != nil {
		t.Errorf("valid positions source refused: %v", err)
	}
	if _, err := us.GetUserHeatmap(matchScope(id), UserKindDef{Kind: UserKindHeatmap, Positive: `SELECT 1 AS x`}, f); err == nil {
		t.Error("a statement without the positions columns ran")
	}
}

// TestUserKindRunRefusesBadWeight: a negative weight refuses the run rather than plotting.
func TestUserKindRunRefusesBadWeight(t *testing.T) {
	us, st := openUserKindService(t, "userweight")
	id := seedGoldenMatch(t, st, "sha-user-weight", 0)
	_, err := us.GetUserHeatmap(matchScope(id), UserKindDef{Kind: UserKindHeatmap,
		Positive: `SELECT match_id, round, pos_x AS x, pos_y AS y, victim AS subject_key, -1.0 AS weight
			FROM events WHERE match_id = :match_id AND kind = 'kill'`},
		HeatmapFilter{RoundFrom: -1, RoundTo: -1})
	if err == nil || !strings.Contains(err.Error(), "weight") {
		t.Fatalf("err = %v, want a weight refusal", err)
	}
}

// TestUserKindParams: a component's selector value reaches the statement as the named bind it
// is, and a statement that names a bind nobody supplied, or a metric(), is refused.
func TestUserKindParams(t *testing.T) {
	us, st := openUserKindService(t, "userparams")
	id := seedGoldenMatch(t, st, "sha-user-params", 0)
	f := HeatmapFilter{RoundFrom: -1, RoundTo: -1}
	byParam := UserKindDef{Kind: UserKindHeatmap, Params: map[string]any{"kind": "kill"},
		Positive: `SELECT match_id, round, pos_x AS x, pos_y AS y, victim AS subject_key
			FROM events WHERE match_id = :match_id AND kind = :kind`}
	got, err := us.GetUserHeatmap(matchScope(id), byParam, f)
	if err != nil {
		t.Fatalf("GetUserHeatmap with a param: %v", err)
	}
	want, err := us.GetUserHeatmap(matchScope(id), UserKindDef{Kind: UserKindHeatmap, Positive: userDeathsNegative}, f)
	if err != nil {
		t.Fatalf("GetUserHeatmap: %v", err)
	}
	if got.Samples != want.Samples || got.Samples == 0 {
		t.Fatalf("param kind=kill plotted %d points, the literal kill statement %d", got.Samples, want.Samples)
	}
	other := byParam
	other.Params = map[string]any{"kind": "no-such-kind"}
	if g, err := us.GetUserHeatmap(matchScope(id), other, f); err != nil || g.Samples != 0 {
		t.Fatalf("a param matching nothing: samples %d, err %v", g.Samples, err)
	}
	missing := byParam
	missing.Params = map[string]any{}
	if _, err := us.GetUserHeatmap(matchScope(id), missing, f); err == nil || !strings.Contains(err.Error(), ":kind") {
		t.Fatalf("missing param: err = %v", err)
	}
	undeclared := UserKindDef{Kind: UserKindHeatmap, Positive: `SELECT match_id, round, pos_x AS x, pos_y AS y, victim AS subject_key
		FROM events WHERE match_id = :match_id AND kind = :kind`}
	if _, err := us.GetUserHeatmap(matchScope(id), undeclared, f); err == nil || !strings.Contains(err.Error(), ":kind") {
		t.Fatalf("undeclared bind: err = %v", err)
	}
	zones := UserKindDef{Kind: UserKindZones, Params: map[string]any{"who": "alpha"},
		Positive: `SELECT :who AS subject_key, 'de_test|A' AS dim, 1 AS value`}
	if rows, err := us.GetUserZoneValues(matchScope(id), zones, noFilter); err != nil || len(rows) != 1 || rows[0].Subject != "alpha" {
		t.Fatalf("zones with a param: rows %+v, err %v", rows, err)
	}
	withMetric := UserKindDef{Kind: UserKindHeatmap, Positive: `SELECT match_id, round, metric('x') AS x, 1 AS y, '' AS subject_key FROM events WHERE match_id = :match_id`}
	if _, err := us.GetUserHeatmap(matchScope(id), withMetric, f); err == nil {
		t.Fatal("a metric() reference ran")
	}
}

// matchScope is the match scope of one match, the scope a match view reads a user kind in.
func matchScope(id int64) metrics.UserScope {
	return metrics.UserScope{Kind: metrics.UserScopeMatch, MatchID: id}
}
