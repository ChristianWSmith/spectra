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

// writeAll writes every stream (frames, tick samples, doors, smoke journals)
// into dir, so the determinism check covers the whole file.
func writeAll(t *testing.T, dir string, ticks []int32, frames [][]extract.PositionPlayer) Meta {
	t.Helper()
	w := NewWriter(dir)
	for i := range ticks {
		if err := w.AddFrame(ticks[i], frames[i]); err != nil {
			t.Fatalf("AddFrame: %v", err)
		}
		samples := []models.TickSample{}
		for _, p := range frames[i] {
			samples = append(samples, models.TickSample{
				SteamID: keyString(p.SteamID), Side: p.Side, Alive: true, Weapon: "ak47",
				HasPosition: true, X: float64(p.X), Y: float64(p.Y), Z: float64(p.Z), InAir: p.Air,
			})
		}
		if err := w.AddTicks(ticks[i], 1, 64, samples); err != nil {
			t.Fatalf("AddTicks: %v", err)
		}
	}
	if err := w.AddDoors([]encounter.DoorTrack{{Class: "prop_door_rotating", Origin: [3]float64{1.5, -2.25, 0.1},
		Runs: []encounter.DoorRun{{Start: 1, End: 9, State: -1, Yaw: 90.5}}}}); err != nil {
		t.Fatalf("AddDoors: %v", err)
	}
	if err := w.AddSmokeVoxels([]extract.SmokeVoxRecord{{Entity: 7, Round: 2, DetTick: 3, ExpTick: 99,
		DetX: 1.25, DetY: 2.5, DetZ: 3.75, Log: []byte{9, 8, 7}}}); err != nil {
		t.Fatalf("AddSmokeVoxels: %v", err)
	}
	meta, err := w.Close()
	if err != nil {
		t.Fatalf("Close: %v", err)
	}
	return meta
}

func keyString(k uint64) string {
	const digits = "0123456789"
	if k == 0 {
		return "0"
	}
	var b []byte
	for k > 0 {
		b = append([]byte{digits[k%10]}, b...)
		k /= 10
	}
	return string(b)
}

func TestWriterDeterministic(t *testing.T) {
	ticks, frames := synthFrames(3*BlockSize + 50)
	a, b := t.TempDir(), t.TempDir()
	ma := writeAll(t, a, ticks, frames)
	writeAll(t, b, ticks, frames)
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
	if ma.Bytes != int64(len(ba)) || ma.Frames != len(ticks) {
		t.Fatalf("meta %+v does not match the file (%d bytes)", ma, len(ba))
	}
}

func TestFrameRejectsBadSide(t *testing.T) {
	w := NewWriter(t.TempDir())
	if err := w.AddFrame(1, []extract.PositionPlayer{{SteamID: 1, Side: "spectator"}}); err == nil {
		t.Fatal("an unknown side must be rejected, not stored as a guess")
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
