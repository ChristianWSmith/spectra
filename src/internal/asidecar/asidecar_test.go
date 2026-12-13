package asidecar

import (
	"bytes"
	"errors"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/encounter"
	"github.com/ChristianWSmith/spectra/internal/extract"
	"github.com/ChristianWSmith/spectra/internal/models"
)

// synthFrames builds a deterministic stream of frames: repeated ticks, empty
// frames, several players per frame, and float edge cases (NaN payloads,
// -0, Inf, subnormals) so a round trip must be bit-exact.
func synthFrames(n int) ([]int32, [][]extract.PositionPlayer) {
	seed := uint64(0x9e3779b97f4a7c15)
	next := func() uint64 {
		seed ^= seed << 13
		seed ^= seed >> 7
		seed ^= seed << 17
		return seed
	}
	edge := []float32{
		float32(math.NaN()), float32(math.Copysign(0, -1)), float32(math.Inf(1)),
		math.Float32frombits(0x7fc00001), math.Float32frombits(1), 0, 1.5, -179.99,
	}
	sides := []string{"", "t", "ct"}
	var ticks []int32
	var frames [][]extract.PositionPlayer
	tick := int32(1000)
	for i := 0; i < n; i++ {
		if i%17 != 0 {
			tick += 1 + int32(next()%4)
		}
		k := int(next() % 7) // 0..6 players; 0 gives an empty frame
		players := make([]extract.PositionPlayer, 0, k)
		for p := 0; p < k; p++ {
			val := func() float32 {
				r := next()
				if r%9 == 0 {
					return edge[r%uint64(len(edge))]
				}
				return float32(int64(r%400000)-200000) / 128
			}
			key := uint64(76561198000000000) + uint64(p)*3
			if p%3 == 2 {
				key = 0xFF00000000000000 | uint64(p)
			}
			players = append(players, extract.PositionPlayer{
				SteamID: key,
				X:       val(), Y: val(), Z: val(),
				Yaw:   float32(int64(next()%36000)-18000) / 100,
				Pitch: float32(int64(next()%18000)-9000) / 100,
				Air:   next()%5 == 0,
				Duck:  next()%4 == 0,
				Side:  sides[next()%3],
			})
		}
		ticks = append(ticks, tick)
		frames = append(frames, players)
	}
	return ticks, frames
}

func sameFloat(a, b float32) bool { return math.Float32bits(a) == math.Float32bits(b) }

func sameFrame(t *testing.T, got, want []extract.PositionPlayer) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("player count: got %d want %d", len(got), len(want))
	}
	for i := range want {
		g, w := got[i], want[i]
		if g.SteamID != w.SteamID || g.Side != w.Side || g.Air != w.Air || g.Duck != w.Duck ||
			!sameFloat(g.X, w.X) || !sameFloat(g.Y, w.Y) || !sameFloat(g.Z, w.Z) ||
			!sameFloat(g.Yaw, w.Yaw) || !sameFloat(g.Pitch, w.Pitch) {
			t.Fatalf("player %d: got %+v want %+v", i, g, w)
		}
	}
}

func writeFrames(t *testing.T, dir string, ticks []int32, frames [][]extract.PositionPlayer) Meta {
	t.Helper()
	w := NewWriter(dir)
	for i := range ticks {
		if err := w.AddFrame(ticks[i], frames[i]); err != nil {
			t.Fatalf("AddFrame: %v", err)
		}
	}
	meta, err := w.Close()
	if err != nil {
		t.Fatalf("Close: %v", err)
	}
	return meta
}

func TestRoundTripFramesExact(t *testing.T) {
	dir := t.TempDir()
	ticks, frames := synthFrames(3*BlockSize + 37)
	meta := writeFrames(t, dir, ticks, frames)
	if meta.Frames != len(ticks) {
		t.Fatalf("meta frames %d, want %d", meta.Frames, len(ticks))
	}
	r, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	got, err := r.Frames(math.MinInt32, math.MaxInt32)
	if err != nil {
		t.Fatalf("Frames: %v", err)
	}
	if len(got) != len(ticks) {
		t.Fatalf("frame count %d, want %d", len(got), len(ticks))
	}
	for i := range got {
		if got[i].Tick != ticks[i] {
			t.Fatalf("frame %d tick %d, want %d", i, got[i].Tick, ticks[i])
		}
		sameFrame(t, got[i].Players, frames[i])
	}
}

func TestFrameRangeAccessByTick(t *testing.T) {
	dir := t.TempDir()
	ticks, frames := synthFrames(2*BlockSize + 100)
	writeFrames(t, dir, ticks, frames)
	r, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	// A window that straddles the first block boundary.
	from, to := ticks[BlockSize-5], ticks[BlockSize+9]
	got, err := r.Frames(from, to)
	if err != nil {
		t.Fatalf("Frames: %v", err)
	}
	var want []int
	for i, tk := range ticks {
		if tk >= from && tk <= to {
			want = append(want, i)
		}
	}
	if len(got) != len(want) {
		t.Fatalf("range returned %d frames, want %d", len(got), len(want))
	}
	for j, i := range want {
		if got[j].Tick != ticks[i] {
			t.Fatalf("range frame %d tick %d, want %d", j, got[j].Tick, ticks[i])
		}
		sameFrame(t, got[j].Players, frames[i])
	}
	empty, err := r.Frames(ticks[len(ticks)-1]+10, ticks[len(ticks)-1]+20)
	if err != nil || len(empty) != 0 {
		t.Fatalf("out-of-range read: %d frames, err %v", len(empty), err)
	}
}

func TestWriterDeterministic(t *testing.T) {
	ticks, frames := synthFrames(BlockSize + 50)
	a, b := t.TempDir(), t.TempDir()
	writeFrames(t, a, ticks, frames)
	writeFrames(t, b, ticks, frames)
	ba, err := os.ReadFile(Path(a))
	if err != nil {
		t.Fatal(err)
	}
	bb, err := os.ReadFile(Path(b))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(ba, bb) {
		t.Fatalf("two writes of the same input differ (%d vs %d bytes)", len(ba), len(bb))
	}
}

func TestTicksRoundTripAndSpeedRule(t *testing.T) {
	dir := t.TempDir()
	w := NewWriter(dir)
	const rate = 64.0
	steam := "76561198000000001"
	// Tick 10 and 11: the player moves 10 units along x in one tick, so the
	// speed is 10 * 64 = 640. Tick 12 has no sample for the player, so tick 13
	// carries no speed (the previous counted tick is not the immediate one).
	steps := []struct {
		tick  int32
		x     float64
		hasPo bool
	}{{10, 0, true}, {11, 10, true}, {12, 0, false}, {13, 5, true}}
	for _, s := range steps {
		samples := []models.TickSample{{SteamID: steam, Weapon: "ak47", HasPosition: s.hasPo, X: s.x, Y: 0, Z: 0, InAir: true}}
		if !s.hasPo {
			samples[0].Weapon = ""
		}
		if err := w.AddTicks(s.tick, 1, rate, samples); err != nil {
			t.Fatal(err)
		}
	}
	// A repeated tick is dropped.
	if err := w.AddTicks(13, 1, rate, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Close(); err != nil {
		t.Fatal(err)
	}
	r, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	got, err := r.Ticks(0, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 4 || got[0].Tick != 10 || got[1].Tick != 11 || got[2].Tick != 12 || got[3].Tick != 13 {
		t.Fatalf("ticks: %+v", got)
	}
	if len(got[2].Samples) != 0 {
		t.Fatalf("tick 12 has no positioned sample: %+v", got[2].Samples)
	}
	if len(got[0].Samples) != 1 || got[0].Samples[0].HasSpeed {
		t.Fatalf("first tick must carry no speed: %+v", got[0].Samples)
	}
	if s := got[1].Samples[0]; !s.HasSpeed || s.Speed != 640 || s.Weapon != "ak47" || s.SteamID != 76561198000000001 {
		t.Fatalf("tick 11 sample: %+v", s)
	}
	if got[3].Samples[0].HasSpeed {
		t.Fatalf("tick 13 follows a gap and must carry no speed")
	}
}

func TestDoorsAndSmokeRoundTrip(t *testing.T) {
	dir := t.TempDir()
	w := NewWriter(dir)
	tracks := []encounter.DoorTrack{{
		Class:  "prop_door_rotating",
		Origin: [3]float64{-1234.5678901234567, 2.0000000000000004, 99.99},
		Runs:   []encounter.DoorRun{{Start: 100, End: 200, State: -1, Yaw: 90.123456789}},
		Gone:   []encounter.DoorSpan{{Start: 300, End: 400}},
	}}
	if err := w.AddDoors(tracks); err != nil {
		t.Fatal(err)
	}
	smokes := []extract.SmokeVoxRecord{{
		Entity: 42, Round: 3, DetTick: 500, ExpTick: 900,
		DetX: 1.0000000000000002, DetY: -7.25, DetZ: 0.1,
		Log: []byte{0, 1, 2, 255, 128},
	}}
	if err := w.AddSmokeVoxels(smokes); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Close(); err != nil {
		t.Fatal(err)
	}
	r, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	gotTracks, err := r.Doors()
	if err != nil {
		t.Fatal(err)
	}
	if len(gotTracks) != 1 || gotTracks[0].Origin != tracks[0].Origin ||
		gotTracks[0].Runs[0] != tracks[0].Runs[0] || gotTracks[0].Gone[0] != tracks[0].Gone[0] {
		t.Fatalf("doors: %+v", gotTracks)
	}
	gotSmokes, err := r.SmokeVoxels()
	if err != nil {
		t.Fatal(err)
	}
	if len(gotSmokes) != 1 || gotSmokes[0].DetX != smokes[0].DetX || gotSmokes[0].ExpTick != 900 ||
		!bytes.Equal(gotSmokes[0].Log, smokes[0].Log) || gotSmokes[0].Cells != nil {
		t.Fatalf("smokes: %+v", gotSmokes)
	}
}

func TestOpenRejectsMissingAndCorrupt(t *testing.T) {
	if _, err := Open(t.TempDir()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing file: got %v, want ErrNotExist", err)
	}
	dir := t.TempDir()
	ticks, frames := synthFrames(10)
	writeFrames(t, dir, ticks, frames)
	path := Path(dir)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	data[0] = 'X'
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir); !errors.Is(err, ErrCorrupt) {
		t.Fatalf("bad magic: got %v, want ErrCorrupt", err)
	}
}

func TestCloseIsAtomicAndSingle(t *testing.T) {
	dir := t.TempDir()
	w := NewWriter(dir)
	if err := w.AddFrame(5, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(Path(dir) + ".tmp"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("tmp file left behind: %v", err)
	}
	if _, err := w.Close(); err == nil {
		t.Fatal("second Close must fail")
	}
	if err := w.AddFrame(6, nil); err == nil {
		t.Fatal("AddFrame after Close must fail")
	}
	if _, err := os.Stat(filepath.Join(dir, DirName, FileName)); err != nil {
		t.Fatal(err)
	}
}
