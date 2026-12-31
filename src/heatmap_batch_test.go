package main

import (
	"fmt"
	"math/rand"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// legacyRasterEventRows is the pre-streaming single-shot raster, kept verbatim
// as the oracle the batch core must reproduce: one slice, one extent over the
// admitted samples, one deposit pass.
func legacyRasterEventRows(rows []store.MatchEventRow, kind string, f HeatmapFilter,
	sideAt func(matchID int64, steamID string, round int) string) HeatmapGrid {
	type sample struct{ x, y float64 }
	var samples []sample
	for _, mr := range rows {
		if x, y, ok := eventSample(mr, kind, f, sideAt); ok {
			samples = append(samples, sample{x: x, y: y})
		}
	}
	if len(samples) == 0 {
		return HeatmapGrid{Kind: kind, W: heatmapGridSide, H: heatmapGridSide,
			Pad: heatmapPad, Cells: make([]float64, heatmapGridSide*heatmapGridSide)}
	}
	minX, minY := samples[0].x, samples[0].y
	maxX, maxY := minX, minY
	for _, sm := range samples[1:] {
		minX, minY = min(minX, sm.x), min(minY, sm.y)
		maxX, maxY = max(maxX, sm.x), max(maxY, sm.y)
	}
	g := newHeatmapRaster(minX, minY, maxX, maxY)
	for _, sm := range samples {
		g.add(sm.x, sm.y, 1)
	}
	return g.grid(kind, len(samples))
}

// sliceStream walks rows in batches of size n (the test's stand-in for the
// store's per-chunk batches).
func sliceStream(rows []store.MatchEventRow, n int) eventRowStream {
	return func(visit func([]store.MatchEventRow) error) error {
		for start := 0; start < len(rows); start += n {
			if err := visit(rows[start:min(start+n, len(rows))]); err != nil {
				return err
			}
		}
		return nil
	}
}

// synthEventRows builds a deterministic mixed population over several matches:
// kills (with attacker positions), deaths, grenade throws/detonations, rows
// with a missing position, and z values inside and outside the band.
func synthEventRows(n int, seed int64) []store.MatchEventRow {
	rng := rand.New(rand.NewSource(seed))
	weapons := []string{"ak47", "awp", "hegrenade", "flashbang", "smokegrenade", "molotov", "incgrenade"}
	kinds := []string{models.EventKill, models.EventKill, models.EventGrenade, models.EventGrenadeThrow}
	out := make([]store.MatchEventRow, 0, n)
	for i := 0; i < n; i++ {
		row := models.EventRow{
			Kind:     kinds[rng.Intn(len(kinds))],
			Round:    1 + rng.Intn(12),
			Attacker: fmt.Sprint(100 + rng.Intn(4)),
			Victim:   fmt.Sprint(200 + rng.Intn(4)),
			Weapon:   weapons[rng.Intn(len(weapons))],
		}
		if row.Kind == models.EventKill {
			row.Weapon = "ak47"
		}
		x, y, z := rng.Float64()*2000-1000, rng.Float64()*2000-1000, rng.Float64()*400-100
		if rng.Intn(20) == 0 {
			row.PosX, row.PosY = nil, nil // a dropped row: no position
		} else {
			row.PosX, row.PosY, row.PosZ = pf(x), pf(y), pf(z)
		}
		if row.Kind == models.EventKill {
			ax, ay, az := rng.Float64()*2000-1000, rng.Float64()*2000-1000, rng.Float64()*400-100
			row.AttackerPosX, row.AttackerPosY, row.AttackerPosZ = pf(ax), pf(ay), pf(az)
		}
		out = append(out, store.MatchEventRow{MatchID: int64(1 + i%5), Row: row})
	}
	return out
}

// synthSideAt is a deterministic per-match side table: a party's side flips
// with its match and round, so a team filter keeps a real subset.
func synthSideAt(matchID int64, steamID string, round int) string {
	if (int(matchID)+round)%2 == 0 {
		return "ct"
	}
	return "t"
}

// TestRasterEventStreamMatchesSingleShot pins the batch accumulation to the
// old single-shot raster: for every kind and filter shape and every batch size
// (one row, odd sizes, one batch), the grid is identical, bounds included.
func TestRasterEventStreamMatchesSingleShot(t *testing.T) {
	rows := synthEventRows(3000, 7)
	filters := map[string]HeatmapFilter{
		"open":   {RoundFrom: -1, RoundTo: -1},
		"rounds": {RoundFrom: 3, RoundTo: 8},
		"team":   {RoundFrom: -1, RoundTo: -1, Team: "ct"},
		"player": {RoundFrom: -1, RoundTo: -1, SteamID: "100"},
		"band":   {RoundFrom: -1, RoundTo: -1, ZMin: pf(0), ZMax: pf(200)},
		"bandNA": {RoundFrom: -1, RoundTo: -1, ZMin: pf(0), ZMax: pf(200), IncludeUnknownZ: true},
	}
	kinds := []string{"kills", "deaths", "damage", "he_det", "molotov_thrown", "smoke_det"}
	for fname, f := range filters {
		for _, kind := range kinds {
			want := legacyRasterEventRows(rows, kind, f, synthSideAt)
			for _, batch := range []int{1, 7, 500, len(rows)} {
				grids, err := rasterEventStream(sliceStream(rows, batch), []string{kind}, f, synthSideAt)
				if err != nil {
					t.Fatalf("%s/%s batch %d: %v", fname, kind, batch, err)
				}
				if !reflect.DeepEqual(grids[0], want) {
					t.Fatalf("%s/%s batch %d: streamed grid differs from the single-shot raster (samples %d vs %d)",
						fname, kind, batch, grids[0].Samples, want.Samples)
				}
			}
		}
	}
}

// TestRasterEventStreamKDPair: the kd pair rasters both kinds in one call; each
// grid equals its own single-kind result.
func TestRasterEventStreamKDPair(t *testing.T) {
	rows := synthEventRows(2000, 11)
	f := HeatmapFilter{RoundFrom: -1, RoundTo: -1}
	pair, err := rasterEventStream(sliceStream(rows, 333), []string{"kills", "deaths"}, f, synthSideAt)
	if err != nil {
		t.Fatal(err)
	}
	for i, kind := range []string{"kills", "deaths"} {
		if want := legacyRasterEventRows(rows, kind, f, synthSideAt); !reflect.DeepEqual(pair[i], want) {
			t.Errorf("%s from the pair differs from its single-shot raster", kind)
		}
	}
}

// TestRasterEventStreamBeyondOldCap: the old read stopped at
// store.DefaultEventLimit. The batch core counts every admitted row, so a
// population past the cap is fully rastered.
func TestRasterEventStreamBeyondOldCap(t *testing.T) {
	n := 2 * store.DefaultEventLimit
	rows := synthEventRows(n, 3)
	f := HeatmapFilter{RoundFrom: -1, RoundTo: -1}
	grids, err := rasterEventStream(sliceStream(rows, 5000), []string{"damage"}, f, synthSideAt)
	if err != nil {
		t.Fatal(err)
	}
	wantSamples := 0
	for _, mr := range rows {
		if _, _, ok := eventSample(mr, "damage", f, synthSideAt); ok {
			wantSamples++
		}
	}
	if wantSamples <= store.DefaultEventLimit {
		t.Fatalf("fixture admits %d rows, want more than the old cap %d", wantSamples, store.DefaultEventLimit)
	}
	if grids[0].Samples != wantSamples {
		t.Errorf("samples = %d, want all %d admitted rows (past the old cap)", grids[0].Samples, wantSamples)
	}
}

// TestRasterEventStreamEmpty: a kind with no admitted point is the empty grid,
// the same value the single-shot raster returns.
func TestRasterEventStreamEmpty(t *testing.T) {
	rows := synthEventRows(50, 5)
	f := HeatmapFilter{RoundFrom: -1, RoundTo: -1, SteamID: "nobody"}
	grids, err := rasterEventStream(sliceStream(rows, 10), []string{"kills"}, f, synthSideAt)
	if err != nil {
		t.Fatal(err)
	}
	if want := legacyRasterEventRows(rows, "kills", f, synthSideAt); !reflect.DeepEqual(grids[0], want) {
		t.Errorf("empty stream grid differs from the single-shot empty grid")
	}
}

// seedMapHeatmapLibrary stores two de_test matches (the career fixture) and a
// workshop copy of the same map name, which must not be folded in.
func seedMapHeatmapLibrary(t *testing.T) (*store.Store, []int64) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "maps.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	killA := models.Event{Tick: 10, Round: 1, Kind: models.EventKill, Attacker: "100", Victim: "200",
		PosX: pf(0), PosY: pf(0), PosZ: pf(0), AttackerPosX: pf(100), AttackerPosY: pf(100), AttackerPosZ: pf(0)}
	killB := models.Event{Tick: 20, Round: 1, Kind: models.EventKill, Attacker: "100", Victim: "200",
		PosX: pf(0), PosY: pf(0), PosZ: pf(0), AttackerPosX: pf(400), AttackerPosY: pf(400), AttackerPosZ: pf(0)}
	otherKill := models.Event{Tick: 30, Round: 1, Kind: models.EventKill, Attacker: "200", Victim: "100",
		PosX: pf(-500), PosY: pf(-500), PosZ: pf(0), AttackerPosX: pf(-500), AttackerPosY: pf(-500), AttackerPosZ: pf(0)}
	a := seedCareerMatch(t, st, "map-1", []models.Event{killA})
	b := seedCareerMatch(t, st, "map-2", []models.Event{killB, otherKill})
	return st, []int64{a, b}
}

// TestMapHeatmapPoolsAllReadyMatches: the map heatmap pools every ready match
// on the map (no window), applies side per match, and rejects bad ids.
func TestMapHeatmapPoolsAllReadyMatches(t *testing.T) {
	useTempXDG(t) // the presence case reads sidecars under the data dir
	st, _ := seedMapHeatmapLibrary(t)
	ms := &MapService{st: st}
	open := HeatmapFilter{RoundFrom: -1, RoundTo: -1}

	grid, err := ms.GetMapHeatmap("de_test", "all", "kills", open)
	if err != nil {
		t.Fatalf("GetMapHeatmap(all): %v", err)
	}
	// Kills: subject 100's kill in each match plus 200's kill in match 2.
	if grid.Samples != 3 {
		t.Errorf("all-side kills samples = %d, want 3 (every ready match)", grid.Samples)
	}
	if grid.MinX != min(100.0, -500.0)-heatmapPad || grid.MaxX != 400+heatmapPad {
		t.Errorf("bounds x=[%v,%v], want one raster over all matches", grid.MinX, grid.MaxX)
	}
	ct, err := ms.GetMapHeatmap("de_test", "ct", "kills", open)
	if err != nil {
		t.Fatalf("GetMapHeatmap(ct): %v", err)
	}
	if ct.Samples != 2 {
		t.Errorf("ct kills samples = %d, want 2 (100 is ct in both matches)", ct.Samples)
	}
	tk, err := ms.GetMapHeatmap("de_test", "t", "kills", open)
	if err != nil {
		t.Fatalf("GetMapHeatmap(t): %v", err)
	}
	if tk.Samples != 1 {
		t.Errorf("t kills samples = %d, want 1 (200's kill in match 2)", tk.Samples)
	}

	kd, err := ms.GetMapHeatmap("de_test", "all", "kd", open)
	if err != nil || kd.Kind != "kd" || kd.Samples != 3+3 {
		t.Errorf("kd: err=%v kind=%q samples=%d, want kd over 3 kills + 3 deaths", err, kd.Kind, kd.Samples)
	}
	if _, err := ms.GetMapHeatmap("de_test", "all", "presence", open); err != nil {
		t.Errorf("presence over the map: %v", err)
	}

	empty, err := ms.GetMapHeatmap("de_nuke", "all", "kills", open)
	if err != nil || empty.Samples != 0 || len(empty.Cells) != heatmapGridSide*heatmapGridSide {
		t.Errorf("map with no matches: err=%v samples=%d, want the empty grid", err, empty.Samples)
	}
	if _, err := ms.GetMapHeatmap("workshop/123/de_test", "all", "kills", open); err == nil {
		t.Errorf("a workshop id must be an error, not a fold")
	}
	if _, err := ms.GetMapHeatmap("de_test", "both", "kills", open); err == nil {
		t.Errorf("an unknown side must be an error")
	}
	if _, err := ms.GetMapHeatmap("de_test", "all", "nonsense", open); err == nil {
		t.Errorf("an unknown kind must be an error")
	}
}

// BenchmarkRasterEventStream times the batch accumulation (two walks, batches
// of 500 rows like one store chunk's worth) against the single-shot oracle on
// the same synthetic population. Run: go test -run '^$' -bench RasterEvent -benchtime 3x.
func BenchmarkRasterEventStream(b *testing.B) {
	if testing.Short() {
		b.Skip("benchmark: run without -short")
	}
	rows := synthEventRows(200_000, 1)
	f := HeatmapFilter{RoundFrom: -1, RoundTo: -1}
	b.Run("batched-500", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			if _, err := rasterEventStream(sliceStream(rows, 500), []string{"kills", "deaths"}, f, synthSideAt); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("single-shot", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			legacyRasterEventRows(rows, "kills", f, synthSideAt)
			legacyRasterEventRows(rows, "deaths", f, synthSideAt)
		}
	})
}

// eventSample is the one admit rule for an event heatmap kind: the plotted
// point of one event row under the kind's round, grenade-type, player, team
// and z-band filters, or ok=false when the row is dropped. sideAt resolves a
// party's side in the row's own match (a team filter drops a party with no
// stored side, so sides are never guessed).
func eventSample(mr store.MatchEventRow, kind string, f HeatmapFilter,
	sideAt func(matchID int64, steamID string, round int) string) (x, y float64, ok bool) {
	p, ok := eventHeatPoint(mr, kind)
	if !ok || !p.admit(f, sideAt) {
		return 0, 0, false
	}
	return p.X, p.Y, true
}
