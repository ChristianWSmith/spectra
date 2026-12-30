package commseg

import (
	"testing"

	"github.com/ChristianWSmith/spectra/internal/asidecar"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/zones"
)

const anchorRate = 64

// squareAt is a zone with a 10x10 footprint at the origin, on the z band [zMin, zMax) when set.
func squareAt(label string, zMin, zMax *float64) models.Zone {
	return models.Zone{Label: label, Polygon: [][2]float64{{0, 0}, {10, 0}, {10, 10}, {0, 10}}, ZMin: zMin, ZMax: zMax}
}

func fptr(v float64) *float64 { return &v }

func strp(s string) *string { return &s }

// frame is one counted tick with the given samples.
func frame(tick int32, samples ...asidecar.TickSample) asidecar.TickFrame {
	return asidecar.TickFrame{Tick: tick, Round: 1, Samples: samples}
}

// speaker is the test segment's speaker (SteamID 7).
func speaker(alive, hasPos bool, x, y, z float64) asidecar.TickSample {
	return asidecar.TickSample{SteamID: 7, Alive: alive, HasPosition: hasPos, X: x, Y: y, Z: z}
}

// anchorOne anchors one segment starting at start in round 1 (which starts at tick 0).
func anchorOne(t *testing.T, start int, ticks []asidecar.TickFrame, zoneList []models.Zone, layers []zones.LayerBand) models.CommSegment {
	t.Helper()
	seg := models.CommSegment{Round: 1, SteamID: "7", StartTick: start, EndTick: start, ChunkCount: 1}
	rounds := []models.Round{{Number: 1, StartTick: 0}}
	out, err := Anchor([]models.CommSegment{seg}, rounds, ticks, anchorRate, zones.NewResolver(zoneList, layers), zoneList)
	if err != nil {
		t.Fatalf("Anchor: %v", err)
	}
	return out[0]
}

func TestAnchorSampled(t *testing.T) {
	got := anchorOne(t, 100, []asidecar.TickFrame{frame(64, speaker(true, true, 2, 3, 4))}, []models.Zone{squareAt("A", nil, nil)}, nil)
	if got.PosStatus != models.PosSampled || *got.AnchorX != 2 || *got.AnchorY != 3 || *got.AnchorZ != 4 {
		t.Fatalf("sampled anchor = %+v", got)
	}
	if got.AnchorZone == nil || *got.AnchorZone != "A" {
		t.Fatalf("sampled zone = %v, want A", got.AnchorZone)
	}
}

func TestAnchorDead(t *testing.T) {
	got := anchorOne(t, 100, []asidecar.TickFrame{frame(64, speaker(false, false, 0, 0, 0))}, []models.Zone{squareAt("A", nil, nil)}, nil)
	if got.PosStatus != models.PosDead || got.AnchorX != nil || got.AnchorY != nil || got.AnchorZ != nil || got.AnchorZone != nil {
		t.Fatalf("dead anchor = %+v, want no position and no zone", got)
	}
}

func TestAnchorNoSample(t *testing.T) {
	cases := map[string][]asidecar.TickFrame{
		"alive without a position": {frame(64, speaker(true, false, 0, 0, 0))},
		"speaker absent from tick": {frame(64, asidecar.TickSample{SteamID: 8, Alive: true, HasPosition: true, X: 1})},
		"no counted frame at grid": {frame(128, speaker(true, true, 1, 1, 0))},
	}
	for name, ticks := range cases {
		got := anchorOne(t, 100, ticks, []models.Zone{squareAt("A", nil, nil)}, nil)
		if got.PosStatus != models.PosNoSample || got.AnchorX != nil || got.AnchorZone != nil {
			t.Fatalf("%s: anchor = %+v, want no_sample with no position", name, got)
		}
	}
}

// The grid point is the last multiple of the tick rate at or before the start, so 127 reads
// tick 64 and 128 reads tick 128.
func TestAnchorGridPointAtOrBefore(t *testing.T) {
	ticks := []asidecar.TickFrame{frame(64, speaker(true, true, 1, 1, 0)), frame(128, speaker(false, false, 0, 0, 0))}
	if got := anchorOne(t, 127, ticks, nil, nil); got.PosStatus != models.PosSampled {
		t.Fatalf("start 127: status %q, want sampled from tick 64", got.PosStatus)
	}
	if got := anchorOne(t, 128, ticks, nil, nil); got.PosStatus != models.PosDead {
		t.Fatalf("start 128: status %q, want dead from tick 128", got.PosStatus)
	}
}

// A grid point before the segment's round start is no sample, even when it holds one.
func TestAnchorGridBeforeRoundStart(t *testing.T) {
	seg := models.CommSegment{Round: 2, SteamID: "7", StartTick: 100, EndTick: 100, ChunkCount: 1}
	rounds := []models.Round{{Number: 1, StartTick: 0}, {Number: 2, StartTick: 90}}
	ticks := []asidecar.TickFrame{frame(64, speaker(true, true, 1, 1, 0))}
	out, err := Anchor([]models.CommSegment{seg}, rounds, ticks, anchorRate, zones.NewResolver(nil, nil), nil)
	if err != nil {
		t.Fatalf("Anchor: %v", err)
	}
	if out[0].PosStatus != models.PosNoSample {
		t.Fatalf("status %q, want no_sample: the grid point 64 is in round 1", out[0].PosStatus)
	}
}

func TestAnchorNoZoneSet(t *testing.T) {
	got := anchorOne(t, 100, []asidecar.TickFrame{frame(64, speaker(true, true, 2, 3, 4))}, nil, nil)
	if got.PosStatus != models.PosSampled || got.AnchorX == nil {
		t.Fatalf("no zone set: anchor = %+v, want the sampled position", got)
	}
	if got.AnchorZone != nil {
		t.Fatalf("no zone set: zone = %q, want NULL", *got.AnchorZone)
	}
}

// Two floors: the same footprint on each, one zone per floor. A point on floor 2 takes floor 2's
// zone, never floor 1's, and a point above every band has no zone.
func TestAnchorTwoFloors(t *testing.T) {
	layers := []zones.LayerBand{{ZMin: fptr(0), ZMax: fptr(100)}, {ZMin: fptr(100), ZMax: fptr(200)}}
	zoneList := []models.Zone{squareAt("floor1", fptr(0), fptr(100)), squareAt("floor2", fptr(100), fptr(200))}
	cases := []struct {
		z    float64
		want *string
	}{
		{z: 50, want: strp("floor1")},
		{z: 150, want: strp("floor2")},
		{z: 250, want: nil},
	}
	for _, c := range cases {
		got := anchorOne(t, 100, []asidecar.TickFrame{frame(64, speaker(true, true, 5, 5, c.z))}, zoneList, layers)
		if got.PosStatus != models.PosSampled {
			t.Fatalf("z %v: status %q, want sampled", c.z, got.PosStatus)
		}
		switch {
		case c.want == nil && got.AnchorZone != nil:
			t.Fatalf("z %v: zone %q, want NULL", c.z, *got.AnchorZone)
		case c.want != nil && (got.AnchorZone == nil || *got.AnchorZone != *c.want):
			t.Fatalf("z %v: zone %v, want %q", c.z, got.AnchorZone, *c.want)
		}
	}
}
