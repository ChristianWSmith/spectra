package main

import (
	"context"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/metrics"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// BenchmarkHeatKdList is the kd event list read on the heat events fixture: the statements run
// through RunPositionCols per chunk, then every admitted row is rebuilt and enriched.
func BenchmarkHeatKdList(b *testing.B) {
	st, ids := heatEventsFixture(b)
	huge := HeatmapBBox{MinX: -1e9, MinY: -1e9, MaxX: 1e9, MaxY: 1e9}
	open := HeatmapFilter{RoundFrom: -1, RoundTo: -1}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := heatEventList(st, heatTestScope, ids, "kd", open, huge, 100000, 0); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkRunPositionColsKills is the kills statement's positions read with every column kept.
func BenchmarkRunPositionColsKills(b *testing.B) {
	st, ids := heatEventsFixture(b)
	stmt, err := builtinHeatSQL("kills")
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := metrics.RunPositionCols(context.Background(), st, stmt, heatTestScope, ids, nil); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkRunPositionColsLarge is the kills positions read over one match of 2000 kills: the per-row
// cost of the kept columns, which the fixture's handful of rows does not show.
func BenchmarkRunPositionColsLarge(b *testing.B) {
	st, err := store.Open(b.TempDir() + "/large.db")
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = st.Close() })
	events := make([]models.Event, 0, 2000)
	for i := range 2000 {
		events = append(events, models.Event{Tick: 10 + i, Round: 1, Kind: models.EventKill, Attacker: "100", Victim: "200",
			PosX: pf(0), PosY: pf(0), PosZ: pf(0), AttackerPosX: pf(float64(i)), AttackerPosY: pf(1), AttackerPosZ: pf(0)})
	}
	id := seedCareerMatch(b, st, "large", events)
	metrics.InstallReadGate(st)
	stmt, err := builtinHeatSQL("kills")
	if err != nil {
		b.Fatal(err)
	}
	ids := []int64{id}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rows, err := metrics.RunPositionCols(context.Background(), st, stmt, heatTestScope, ids, nil)
		if err != nil {
			b.Fatal(err)
		}
		if len(rows) != 2000 {
			b.Fatalf("rows %d, want 2000", len(rows))
		}
	}
}
