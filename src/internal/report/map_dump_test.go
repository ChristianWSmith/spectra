package report

import (
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/store"
)

// seedMapValues writes one stored row set per metric the Map dump reads
// (the map grain: match 0, no steam id, the map's scope tag), so the dump
// renders real values instead of the honest dash.
func seedMapValues(t *testing.T, st *store.Store, mapName string) {
	t.Helper()
	cfg, err := st.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	put := func(name string, rows []store.RawMetricRow) {
		t.Helper()
		def, err := st.GetMetricByName(name)
		if err != nil {
			t.Fatalf("GetMetricByName(%s): %v", name, err)
		}
		if err := st.ReplaceRawMetricValues(def.ID, def.Version, cfg.RuleVersion,
			store.RawScope{Map: mapName}, rows); err != nil {
			t.Fatalf("ReplaceRawMetricValues(%s): %v", name, err)
		}
	}
	f := func(v float64) *float64 { return &v }
	put("map_matches", []store.RawMetricRow{{Value: f(3)}})
	put("map_rounds", []store.RawMetricRow{{Value: f(60)}})
	put("map_round_win_pct", []store.RawMetricRow{
		{Dim: "ct", Value: f(0.55)}, {Dim: "t", Value: f(0.45)},
	})
	put("map_round_end_reasons", []store.RawMetricRow{
		{Dim: "elimination", Value: f(0.7)}, {Dim: "bomb", Value: f(0.3)},
	})
	put("map_bomb_plant_sites", []store.RawMetricRow{{Dim: "a", Value: f(0.6)}})
	put("map_bomb_defuse_pct", []store.RawMetricRow{{Dim: "a", Value: f(0.4)}})
	put("map_buy_class_win_pct", []store.RawMetricRow{
		{Dim: "ct:full", Value: f(0.6)}, {Dim: "t:eco", Value: f(0.4)},
	})
	put("map_role_win_pct", []store.RawMetricRow{
		{Dim: "favorite", Value: f(0.55)}, {Dim: "underdog", Value: f(0.45)},
	})
	put("map_xvy_win_pct", []store.RawMetricRow{
		{SubjectKey: "ct", Dim: "5v4", Value: f(0.6)},
		{SubjectKey: "t", Dim: "5v4", Value: f(0.4)},
	})
}

// TestMapDumpStructure pins the Map dump's shape: it opens with the H1,
// carries the Map view's tabs as level-2 headings in view order (Overview,
// Economy, XvY), renders every panel as a table over the stored map values,
// and never dumps the Heatmaps or Reports tabs (the match dump's rule). A
// report with no map is refused, and a metric with no stored row shows the
// honest dash, never a fabricated zero.
func TestMapDumpStructure(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer func() { _ = st.Close() }()

	if _, err := BuildMapData(st, ""); err == nil {
		t.Error("BuildMapData with no map succeeded, want a refusal")
	}

	seedMapValues(t, st, "de_mirage")
	data, err := BuildMapData(st, "de_mirage")
	if err != nil {
		t.Fatalf("BuildMapData: %v", err)
	}
	if data.MapName != "de_mirage" {
		t.Errorf("MapName = %q, want de_mirage", data.MapName)
	}
	tpl, err := Find(Builtins(), "map.md")
	if err != nil {
		t.Fatalf("Find(map.md): %v", err)
	}
	out, err := Render(tpl.ID, tpl.Body, data)
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if !strings.HasPrefix(out, "# Map report — de_mirage") {
		t.Errorf("map.md does not open with the H1 heading\n---\n%s", out)
	}
	at := 0
	for _, h := range []string{"## Overview", "## Economy", "## XvY"} {
		i := strings.Index(out[at:], "\n"+h+"\n")
		if i < 0 {
			t.Errorf("map.md missing heading %q after offset %d\n---\n%s", h, at, out)
			break
		}
		at += i + len(h)
	}
	// Every panel is a table, in the view's panel order, carrying the
	// stored values (a percent renders on the 0..100 scale like the view).
	for _, want := range []string{
		"| Stat | Value |",
		"| Matches | 3 |",
		"| CT | 55% |",
		"| elimination | 70% |",
		"| A | 60% | 40% |",
		"| CT | Full buy | 60% |",
		"| Favorite | 55% |",
		"| CT | 5 v 4 | 60% |",
		"| T | 5 v 4 | 40% |",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("map.md missing %q\n---\n%s", want, out)
		}
	}
	// The tabs the dump omits: the heatmaps (raster) and the reports tab.
	for _, absent := range []string{"Heatmaps", "## Reports"} {
		if strings.Contains(out, absent) {
			t.Errorf("map.md carries the omitted %q\n---\n%s", absent, out)
		}
	}
	// A metric with no stored row stays the dash, never a fabricated zero.
	if !strings.Contains(out, "| Avg round time | — |") {
		t.Errorf("map.md does not dash an absent value\n---\n%s", out)
	}
}
