package main

import (
	"path/filepath"
	"strconv"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/asidecar"
	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/extract"
)

// TestHeatRoundBoundsParityAcrossListAndRaster: the round gates (RoundFrom >= 0
// and RoundTo > 0 bound; -1 and 0 are open) read the same on the event list and
// the raster. For each kind and each round window, the list's rows under an
// unbounded box equal the brute-force admitted set and the raster's sample count.
func TestHeatRoundBoundsParityAcrossListAndRaster(t *testing.T) {
	st, ids := heatEventsFixture(t)
	huge := HeatmapBBox{MinX: -1e9, MinY: -1e9, MaxX: 1e9, MaxY: 1e9}
	windows := map[string]HeatmapFilter{
		"open":          {RoundFrom: -1, RoundTo: -1},
		"absent":        {RoundFrom: 0, RoundTo: 0},
		"from2":         {RoundFrom: 2, RoundTo: -1},
		"to1":           {RoundFrom: -1, RoundTo: 1},
		"only round 2":  {RoundFrom: 2, RoundTo: 2},
		"from1 to1":     {RoundFrom: 1, RoundTo: 1},
		"from2 ct":      {RoundFrom: 2, RoundTo: -1, Team: "ct"},
		"to1 t":         {RoundFrom: -1, RoundTo: 1, Team: "t"},
		"from3 (empty)": {RoundFrom: 3, RoundTo: -1},
	}
	for name, f := range windows {
		for _, kind := range []string{"kills", "deaths", "damage", "smoke_thrown", "smoke_det", "kd"} {
			want := bruteEventIDs(t, st, ids, kind, f, huge)
			list, err := heatEventList(st, heatTestScope, ids, kind, f, huge, 100000, 0)
			if err != nil {
				t.Fatalf("%s/%s list: %v", name, kind, err)
			}
			if list.Total != len(want) {
				t.Errorf("%s/%s: list Total=%d, brute=%d", name, kind, list.Total, len(want))
			}
			if kind == "kd" {
				continue
			}
			grid, err := matchSetHeatmap(st, ids, kind, f)
			if err != nil {
				t.Fatalf("%s/%s raster: %v", name, kind, err)
			}
			if list.Total != grid.Samples {
				t.Errorf("%s/%s: list Total=%d, raster samples=%d", name, kind, list.Total, grid.Samples)
			}
		}
	}

	// The fixture's round-2 kill is the only kills row past round 1, so a
	// window starting at round 2 keeps exactly that one row.
	from2, err := heatEventList(st, heatTestScope, ids, "kills", HeatmapFilter{RoundFrom: 2, RoundTo: -1}, huge, 100000, 0)
	if err != nil {
		t.Fatalf("from2 kills: %v", err)
	}
	if from2.Total != 1 {
		t.Errorf("kills from round 2: total=%d, want 1", from2.Total)
	}
	empty, err := heatEventList(st, heatTestScope, ids, "kills", HeatmapFilter{RoundFrom: 3, RoundTo: -1}, huge, 100000, 0)
	if err != nil {
		t.Fatalf("from3 kills: %v", err)
	}
	if empty.Total != 0 || len(empty.Rows) != 0 {
		t.Errorf("kills from round 3: total=%d rows=%d, want an empty list", empty.Total, len(empty.Rows))
	}
}

// TestHeatmapPresenceRoundAndTeamGates: the presence raster applies the same
// round gates as the event rasters (absent keys are open, RoundFrom past every
// round drops them all) and a team filter keeps only the side's players.
// Player 100 is ct and stands at (0,0,0); player 200 is t and stands at
// (100,0,200), both for 100 frames inside round 1.
func TestHeatmapPresenceRoundAndTeamGates(t *testing.T) {
	useTempXDG(t)
	st, id := seedHeatmapMatch(t, nil)
	dir := filepath.Join(data.MatchesDir(), strconv.FormatInt(id, 10))
	w := asidecar.NewWriter(dir)
	for i := 0; i < 100; i++ {
		players := []extract.PositionPlayer{
			{SteamID: 100, X: 0, Y: 0, Z: 0},
			{SteamID: 200, X: 100, Y: 0, Z: 200},
		}
		if err := w.AddFrame(int32(i), players); err != nil {
			t.Fatalf("AddFrame: %v", err)
		}
	}
	if _, err := w.Close(); err != nil {
		t.Fatalf("Close sidecar: %v", err)
	}
	as := newTestAnalytics(t, st)
	presence := func(f HeatmapFilter) HeatmapGrid {
		t.Helper()
		g, err := as.GetHeatmap(id, "presence", f)
		if err != nil {
			t.Fatalf("GetHeatmap(presence, %+v): %v", f, err)
		}
		return g
	}

	cases := []struct {
		name    string
		f       HeatmapFilter
		samples int
	}{
		{"open", HeatmapFilter{RoundFrom: -1, RoundTo: -1}, 200},
		{"absent round keys", HeatmapFilter{RoundFrom: 0, RoundTo: 0}, 200},
		{"RoundTo 1 keeps round 1", HeatmapFilter{RoundFrom: -1, RoundTo: 1}, 200},
		{"RoundFrom 2 drops round 1", HeatmapFilter{RoundFrom: 2, RoundTo: -1}, 0},
		{"team ct keeps player 100", HeatmapFilter{RoundFrom: -1, RoundTo: -1, Team: "ct"}, 100},
		{"team t keeps player 200", HeatmapFilter{RoundFrom: -1, RoundTo: -1, Team: "t"}, 100},
		{"team ct, round gate closed", HeatmapFilter{RoundFrom: 2, RoundTo: -1, Team: "ct"}, 0},
	}
	for _, c := range cases {
		if got := presence(c.f).Samples; got != c.samples {
			t.Errorf("%s: presence samples = %d, want %d", c.name, got, c.samples)
		}
	}

	// A team filter moves the extents with the side: ct is player 100 alone.
	ct := presence(HeatmapFilter{RoundFrom: -1, RoundTo: -1, Team: "ct"})
	if ct.MaxX != 0+heatmapPad || ct.MinX != -heatmapPad {
		t.Errorf("team ct bounds x = [%v,%v], want player 100's (0) ± pad", ct.MinX, ct.MaxX)
	}
}
