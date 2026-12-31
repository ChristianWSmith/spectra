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
)

// builtinKillsSQLRe reads the kills statement out of HEAT_BUILTIN_SQL (heatkinds.js), the
// one place the built-in kind's SQL is written.
var builtinKillsSQLRe = regexp.MustCompile("HEAT_BUILTIN_SQL = \\{\\s*kills: `([^`]*)`")

// TestBuiltinKillsSQLGoldenGrids reads the kills statement the built-in kills kind
// ships (HEAT_BUILTIN_SQL in frontend/src/lib/heatkinds.js) through the sideloaded read, and pins
// its grid to the built-in kills hashes of TestHeatmapGoldenGrids, filter by filter,
// on the same fixture. Kind is a label, so it is set to the built-in's before hashing.
//
// The career and map scopes have no golden hash of their own: their built-in reads
// (GetCareerHeatmap, GetMapHeatmap) are compared to the sideloaded read in the same
// scope, filter by filter, on the same fixture.
func TestBuiltinKillsSQLGoldenGrids(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("frontend", "src", "lib", "heatkinds.js"))
	if err != nil {
		t.Fatalf("read heatkinds.js: %v", err)
	}
	m := builtinKillsSQLRe.FindSubmatch(src)
	if m == nil {
		t.Fatal("heatkinds.js declares no HEAT_BUILTIN_SQL kills statement")
	}
	sql := m[1]
	useTempXDG(t)
	st, err := store.Open(filepath.Join(t.TempDir(), "golden.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	first := seedGoldenMatch(t, st, "sha-golden-a", 0)
	second := seedGoldenMatch(t, st, "sha-golden-b", 25)
	us := &UserKindService{st: st}
	def := UserKindDef{Kind: UserKindHeatmap, Positive: strings.TrimSpace(string(sql))}
	sc := metrics.UserScope{Kind: metrics.UserScopeMatch, MatchID: first}
	ms := &MapService{st: st}
	for _, fc := range goldenFilters {
		g, err := us.GetUserHeatmap(sc, def, fc.f)
		if err != nil {
			t.Fatalf("sideloaded kills %s: %v", fc.name, err)
		}
		g.Kind = "kills"
		key := "single/kills/" + fc.name
		if got, want := goldenHash(g), goldenWant[key]; got != want {
			t.Errorf("%s: grid hash %s, want %s (samples %d, max %g)", key, got, want, g.Samples, g.Max)
		}

		side := "all"
		if fc.f.Team != "" {
			side = fc.f.Team
		}
		mapUser, err := us.GetUserHeatmap(metrics.UserScope{Kind: metrics.UserScopeMap, Map: "de_test"}, def, fc.f)
		if err != nil {
			t.Fatalf("sideloaded kills map %s: %v", fc.name, err)
		}
		mapBuilt, err := ms.GetMapHeatmap("de_test", side, "kills", fc.f)
		if err != nil {
			t.Fatalf("built-in kills map %s: %v", fc.name, err)
		}
		if fc.name == "none" && mapBuilt.Samples == 0 {
			t.Fatal("the scope parity fixture plotted no kills on the map")
		}
		if goldenHash(relabel(mapUser, "kills")) != goldenHash(mapBuilt) {
			t.Errorf("map %s: sideloaded kills grid differs from the built-in map read", fc.name)
		}

		// The career read's match set comes from the profile metrics, which the golden
		// fixture does not compute (its set is empty), so the career check pools the
		// fixture's two matches and sets the career's player, as GetCareerHeatmap does.
		careerF := fc.f
		careerF.SteamID = "100"
		careerUser, err := userHeatGrids(context.Background(), st, metrics.UserScope{Kind: metrics.UserScopeCareer,
			SteamID: "100", Window: "all", Map: "de_test", Side: "all"}, []int64{first, second}, []string{def.Positive}, nil, careerF)
		if err != nil {
			t.Fatalf("sideloaded kills career %s: %v", fc.name, err)
		}
		careerBuilt, err := matchSetHeatmap(st, []int64{first, second}, "kills", careerF)
		if err != nil {
			t.Fatalf("built-in kills career %s: %v", fc.name, err)
		}
		if goldenHash(relabel(careerUser[0], "kills")) != goldenHash(careerBuilt) {
			t.Errorf("career %s: sideloaded kills grid differs from the built-in career read", fc.name)
		}
	}
}

// relabel sets a grid's Kind label (a sideloaded grid carries the source's kind, not the
// built-in's name) and returns it.
func relabel(g HeatmapGrid, kind string) HeatmapGrid {
	g.Kind = kind
	return g
}
