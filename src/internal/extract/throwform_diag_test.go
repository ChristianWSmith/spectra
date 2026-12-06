package extract

import (
	"context"
	"math"
	"sort"
	"testing"
)

// TestThrowFormDistribution is a CALIBRATION diagnostic: for every
// projectile the golden demo's track stream captures, the release
// velocity v0 from its first two samples (Δp/Δt) — printed sorted so the
// throw-form thresholds (full/lob/medium) can be picked at the clusters'
// valleys instead of guessed. Run with -v.
func TestThrowFormDistribution(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping golden-demo parse in -short mode")
	}
	sink := &recordingPathSink{}
	if _, err := Parse(context.Background(), openGoldenDemo(t), ParseOptions{GrenadePaths: sink}); err != nil {
		t.Fatalf("Parse: %v", err)
	}
	perEntity := map[int][]GrenadeSample{}
	for _, s := range sink.samples {
		perEntity[s.Entity] = append(perEntity[s.Entity], s)
	}
	type v0row struct {
		entity, ticks int
		mag, z        float64
	}
	var rows []v0row
	for id, ss := range perEntity {
		if len(ss) < 2 {
			continue
		}
		dt := float64(ss[1].Tick - ss[0].Tick)
		if dt <= 0 || dt > 4 {
			continue // the first two samples must be adjacent frames
		}
		vx := float64(ss[1].X-ss[0].X) * 64 / dt
		vy := float64(ss[1].Y-ss[0].Y) * 64 / dt
		vz := float64(ss[1].Z-ss[0].Z) * 64 / dt
		rows = append(rows, v0row{entity: id, ticks: int(dt), mag: math.Hypot(math.Hypot(vx, vy), vz), z: vz})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].mag < rows[j].mag })
	t.Logf("n=%d", len(rows))
	for i, r := range rows {
		if i%10 == 0 || i == len(rows)-1 {
			t.Logf("#%3d entity=%d dt=%d |v0|=%.1f v0z=%.1f", i, r.entity, r.ticks, r.mag, r.z)
		}
	}
	// The lowest/highest few in full, for threshold eyeballing.
	for i := 0; i < len(rows) && i < 8; i++ {
		t.Logf("low  #%d entity=%d |v0|=%.1f v0z=%.1f", i, rows[i].entity, rows[i].mag, rows[i].z)
	}
	for i := len(rows) - 8; i < len(rows); i++ {
		t.Logf("high #%d entity=%d |v0|=%.1f v0z=%.1f", i, rows[i].entity, rows[i].mag, rows[i].z)
	}
}
