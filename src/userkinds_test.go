package main

import (
	"math"
	"path/filepath"
	"strings"
	"testing"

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
)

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

// TestUserKindPolarMatchesKD: a saved polar heatmap built from the kills and deaths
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
	if _, err := us.SaveUserKind("kd-user", UserKindDef{Kind: UserKindHeatmap, Polar: true,
		Positive: userKillsPositive, Negative: userDeathsNegative,
		PositiveLabel: "Kills", NegativeLabel: "Deaths"}); err != nil {
		t.Fatalf("SaveUserKind: %v", err)
	}
	got, err := us.GetUserHeatmap(id, "kd-user", f)
	if err != nil {
		t.Fatalf("GetUserHeatmap: %v", err)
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
	if _, err := us.SaveUserKind("kills-by-zone", UserKindDef{Kind: UserKindZones,
		Positive: `SELECT attacker AS subject_key, 'de_test|A' AS dim, COUNT(*) AS value
			FROM events WHERE match_id = :match_id AND kind = 'kill' AND attacker <> '' GROUP BY attacker`}); err != nil {
		t.Fatalf("SaveUserKind: %v", err)
	}
	rows, err := us.GetUserZoneValues(id, "kills-by-zone")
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

// TestUserKindSaveRefusals: a save refuses what the shape and the gate forbid, and
// nothing is stored.
func TestUserKindSaveRefusals(t *testing.T) {
	us, _ := openUserKindService(t, "userrefuse")
	cases := map[string]struct {
		name string
		def  UserKindDef
		want string
	}{
		"missing y": {"no-y", UserKindDef{Kind: UserKindHeatmap,
			Positive: `SELECT match_id, round, pos_x AS x, victim AS subject_key FROM events WHERE match_id = :match_id`}, "y"},
		"steam bind": {"steam", UserKindDef{Kind: UserKindHeatmap,
			Positive: `SELECT match_id, round, pos_x AS x, pos_y AS y, victim AS subject_key FROM events WHERE victim = :steam_id`}, ":steam_id"},
		"write":        {"write", UserKindDef{Kind: UserKindHeatmap, Positive: `DELETE FROM events`}, ""},
		"unknown kind": {"kind", UserKindDef{Kind: "points", Positive: `SELECT 1`}, "unknown user kind"},
		"bad name":     {"Bad Name", UserKindDef{Kind: UserKindZones, Positive: `SELECT 1 AS subject_key, '' AS dim, 1 AS value`}, "name"},
		"polar zones":  {"pz", UserKindDef{Kind: UserKindZones, Polar: true, Positive: `SELECT 1`, Negative: `SELECT 1`}, "polar"},
	}
	for name, c := range cases {
		_, err := us.SaveUserKind(c.name, c.def)
		if err == nil {
			t.Errorf("%s: saved, want a refusal", name)
			continue
		}
		if c.want != "" && !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %q, want it to name %q", name, err, c.want)
		}
	}
	if list, err := us.ListUserKinds(); err != nil || len(list) != 0 {
		t.Fatalf("refused kinds were stored: %+v %v", list, err)
	}
	if _, err := us.SaveUserKind("ok-kills", UserKindDef{Kind: UserKindHeatmap, Positive: userKillsPositive}); err != nil {
		t.Errorf("valid positions source refused: %v", err)
	}
}

// TestUserKindRunRefusesBadWeight: a negative weight refuses the run rather than plotting.
func TestUserKindRunRefusesBadWeight(t *testing.T) {
	us, st := openUserKindService(t, "userweight")
	id := seedGoldenMatch(t, st, "sha-user-weight", 0)
	if _, err := us.SaveUserKind("neg-weight", UserKindDef{Kind: UserKindHeatmap,
		Positive: `SELECT match_id, round, pos_x AS x, pos_y AS y, victim AS subject_key, -1.0 AS weight
			FROM events WHERE match_id = :match_id AND kind = 'kill'`}); err != nil {
		t.Fatalf("SaveUserKind: %v", err)
	}
	_, err := us.GetUserHeatmap(id, "neg-weight", HeatmapFilter{RoundFrom: -1, RoundTo: -1})
	if err == nil || !strings.Contains(err.Error(), "weight") {
		t.Fatalf("err = %v, want a weight refusal", err)
	}
}

// TestUserKindListAndDelete: a saved kind is listed by name, saving under the same name
// replaces it, and delete removes it.
func TestUserKindListAndDelete(t *testing.T) {
	us, _ := openUserKindService(t, "userlist")
	if _, err := us.SaveUserKind("alpha", UserKindDef{Kind: UserKindHeatmap, Positive: userKillsPositive}); err != nil {
		t.Fatalf("save: %v", err)
	}
	if _, err := us.SaveUserKind("alpha", UserKindDef{Kind: UserKindHeatmap, Positive: userDeathsNegative}); err != nil {
		t.Fatalf("replace: %v", err)
	}
	list, err := us.ListUserKinds()
	if err != nil || len(list) != 1 || list[0].Name != "alpha" || list[0].Positive != userDeathsNegative {
		t.Fatalf("list = %+v, %v; want one replaced alpha", list, err)
	}
	if err := us.DeleteUserKind("alpha"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if list, _ := us.ListUserKinds(); len(list) != 0 {
		t.Fatalf("after delete: %+v", list)
	}
}
