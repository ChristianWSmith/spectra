package main

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/metrics"
	"github.com/ChristianWSmith/spectra/internal/store"
	"github.com/ChristianWSmith/spectra/internal/store/storetest"
)

// builtinHeatBlockRe is the HEAT_BUILTIN_SQL object in frontend/src/lib/heatkinds.js, the one place the
// built-in kinds' statements are written; builtinHeatStmtRe reads each `name: \`...\`` entry of it.
var (
	builtinHeatBlockRe = regexp.MustCompile("(?s)HEAT_BUILTIN_SQL = \\{(.*?)\\n\\};")
	builtinHeatStmtRe  = regexp.MustCompile("(?s)(\\w+): `([^`]*)`")
)

// builtinHeatStatements returns the built-in statements by kind name, read from heatkinds.js.
func builtinHeatStatements(t *testing.T) map[string]string {
	t.Helper()
	src, err := os.ReadFile(filepath.Join("frontend", "src", "lib", "heatkinds.js"))
	if err != nil {
		t.Fatalf("read heatkinds.js: %v", err)
	}
	m := builtinHeatBlockRe.FindSubmatch(src)
	if m == nil {
		t.Fatal("heatkinds.js declares no HEAT_BUILTIN_SQL object")
	}
	out := map[string]string{}
	for _, s := range builtinHeatStmtRe.FindAllSubmatch(m[1], -1) {
		out[string(s[1])] = strings.TrimSpace(string(s[2]))
	}
	return out
}

// TestBuiltinHeatSQLGoldenGrids reads the built-in kinds' statements (HEAT_BUILTIN_SQL in
// frontend/src/lib/heatkinds.js) through the sideloaded read and pins each grid to the built-in
// golden hash of TestHeatmapGoldenGrids, filter by filter, on the same fixture. Kind is a label,
// so the grid is relabelled to the built-in's before hashing. The map and career scopes have no
// golden hash of their own: their built-in reads (GetMapHeatmap, matchSetHeatmap over the career's
// match set) are compared to the sideloaded read in the same scope, filter by filter.
func TestBuiltinHeatSQLGoldenGrids(t *testing.T) {
	stmts := builtinHeatStatements(t)
	kills, deaths, damage := stmts["kills"], stmts["deaths"], stmts["damage"]
	if kills == "" || deaths == "" || damage == "" || len(stmts) != 13 {
		t.Fatalf("HEAT_BUILTIN_SQL has %d statements, want 13 (kills, deaths, damage and the ten grenade kinds; kd reuses kills and deaths)", len(stmts))
	}
	defs := map[string]UserKindDef{
		"kills":  {Kind: UserKindHeatmap, Positive: kills},
		"deaths": {Kind: UserKindHeatmap, Positive: deaths},
		"damage": {Kind: UserKindHeatmap, Positive: damage},
		"kd": {Kind: UserKindHeatmap, Polar: true, Positive: kills, Negative: deaths,
			PositiveLabel: "Kills", NegativeLabel: "Deaths"},
	}
	useTempXDG(t)
	st, err := store.Open(filepath.Join(t.TempDir(), "golden.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	first := seedGoldenMatch(t, st, "sha-golden-a", 0)
	second := seedGoldenMatch(t, st, "sha-golden-b", 25)
	us := &UserKindService{st: st}
	ms := &MapService{st: st}
	sc := metrics.UserScope{Kind: metrics.UserScopeMatch, MatchID: first}
	mapSc := metrics.UserScope{Kind: metrics.UserScopeMap, Map: "de_test"}
	careerSc := metrics.UserScope{Kind: metrics.UserScopeCareer, SteamID: "100", Window: "all", Map: "de_test", Side: "all"}
	kinds := []string{"kills", "deaths", "damage", "kd"}
	for _, util := range []string{"he", "flash", "smoke", "molotov", "decoy"} {
		for _, flavor := range []string{"thrown", "det"} {
			kind := util + "_" + flavor
			defs[kind] = UserKindDef{Kind: UserKindHeatmap, Positive: stmts[kind], RequiresCurrent: requiresCurrentGrenade}
			kinds = append(kinds, kind)
		}
	}
	for _, kind := range kinds {
		def := defs[kind]
		for _, fc := range goldenFilters {
			g, err := us.GetUserHeatmap(sc, def, fc.f)
			if err != nil {
				t.Fatalf("sideloaded %s %s: %v", kind, fc.name, err)
			}
			key := "single/" + kind + "/" + fc.name
			if got, want := goldenHash(relabel(g, kind)), goldenWant[key]; got != want {
				t.Errorf("%s: grid hash %s, want %s (samples %d, max %g)", key, got, want, g.Samples, g.Max)
			}

			side := "all"
			if fc.f.Team != "" {
				side = fc.f.Team
			}
			mapUser, err := us.GetUserHeatmap(mapSc, def, fc.f)
			if err != nil {
				t.Fatalf("sideloaded %s map %s: %v", kind, fc.name, err)
			}
			mapBuilt, err := ms.GetMapHeatmap("de_test", side, kind, fc.f)
			if err != nil {
				t.Fatalf("built-in %s map %s: %v", kind, fc.name, err)
			}
			if fc.name == "none" && mapBuilt.Samples == 0 && !strings.Contains(kind, "_") {
				t.Fatalf("the scope parity fixture plotted no %s on the map", kind)
			}
			if goldenHash(relabel(mapUser, kind)) != goldenHash(mapBuilt) {
				t.Errorf("map %s %s: sideloaded grid differs from the built-in map read", kind, fc.name)
			}

			// The career read's match set comes from the profile metrics, which the golden
			// fixture does not compute (its set is empty), so the career check pools the
			// fixture's two matches and sets the career's player, as GetCareerHeatmap does.
			careerF := fc.f
			careerF.SteamID = "100"
			careerUser, err := userHeatGrids(context.Background(), st, careerSc, []int64{first, second},
				userKindStatements(def), def.Params, careerF)
			if err != nil {
				t.Fatalf("sideloaded %s career %s: %v", kind, fc.name, err)
			}
			careerGrid := careerUser[0]
			if def.Polar {
				careerGrid = combineSignedHeatmaps(careerUser[0], careerUser[1])
			}
			careerBuilt, err := matchSetHeatmap(st, []int64{first, second}, kind, careerF)
			if err != nil {
				t.Fatalf("built-in %s career %s: %v", kind, fc.name, err)
			}
			if goldenHash(relabel(careerGrid, kind)) != goldenHash(careerBuilt) {
				t.Errorf("career %s %s: sideloaded grid differs from the built-in career read", kind, fc.name)
			}
		}
	}
}

// relabel sets a grid's Kind label (a sideloaded grid carries the source's kind, not the
// built-in's name) and returns it.
func relabel(g HeatmapGrid, kind string) HeatmapGrid {
	g.Kind = kind
	return g
}

// TestUserKindGrenadeCurrencyGate: a user grenade kind with requiresCurrent "grenade" drops a
// stale match (its grenade derivations are not current) in the match scope, as the built-in
// grenade reads do, and the same statement without the flag still reads the match. A current
// match is read either way.
func TestUserKindGrenadeCurrencyGate(t *testing.T) {
	stmts := builtinHeatStatements(t)
	filter := HeatmapFilter{RoundFrom: -1, RoundTo: -1}
	st, id := flashPairingFixture(t, "ug-current")
	us := &UserKindService{st: st}
	storetest.StampAnalyzed(t, st, id)
	sc := metrics.UserScope{Kind: metrics.UserScopeMatch, MatchID: id}
	gated := UserKindDef{Kind: UserKindHeatmap, Positive: stmts["flash_thrown"], RequiresCurrent: requiresCurrentGrenade}
	plain := UserKindDef{Kind: UserKindHeatmap, Positive: stmts["flash_thrown"]}
	cur, err := us.GetUserHeatmap(sc, gated, filter)
	if err != nil || cur.Samples == 0 {
		t.Fatalf("current match, gated: samples=%d err=%v", cur.Samples, err)
	}
	if err := st.WriteDerivation(id, "GrenadeLinks", "stale", struct{}{}, store.Stamped[struct{}](nil)); err != nil {
		t.Fatalf("stale stamp: %v", err)
	}
	stale, err := us.GetUserHeatmap(sc, gated, filter)
	if err != nil || stale.Samples != 0 {
		t.Fatalf("stale match, gated: samples=%d err=%v, want none", stale.Samples, err)
	}
	ungated, err := us.GetUserHeatmap(sc, plain, filter)
	if err != nil || ungated.Samples == 0 {
		t.Fatalf("stale match, ungated: samples=%d err=%v, want the rows", ungated.Samples, err)
	}
}
