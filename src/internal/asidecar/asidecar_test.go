package asidecar

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/doorrule"
	"github.com/ChristianWSmith/spectra/internal/encounter"
	"github.com/ChristianWSmith/spectra/internal/extract"
	"github.com/ChristianWSmith/spectra/internal/smokerule"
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
	// Eye heights: the standing and crouched values, one in between (a stance
	// change), unknown (0) and a NaN payload.
	eyeVals := []float32{64, 46, 55.25, 0, 63.9999, math.Float32frombits(0x7fc00002)}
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
				EyeZ:  eyeVals[next()%uint64(len(eyeVals))],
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
			!sameFloat(g.Yaw, w.Yaw) || !sameFloat(g.Pitch, w.Pitch) || !sameFloat(g.EyeZ, w.EyeZ) {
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
	got, err := r.Frames(math.MinInt32, math.MaxInt32, nil)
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
	got, err := r.Frames(from, to, nil)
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
	empty, err := r.Frames(ticks[len(ticks)-1]+10, ticks[len(ticks)-1]+20, nil)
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

// TestDoorsAndSmokeCountedInMeta checks the door and smoke sections are written
// and counted: the analysis file carries them even with no window occluder
// (their readers come with the analysis consumers that need them).
func TestDoorsAndSmokeCountedInMeta(t *testing.T) {
	dir := t.TempDir()
	w := NewWriter(dir)
	facts := doorrule.Facts{Starts: []int{50}, Ends: []int{600}, EndTick: 700, Tracks: []doorrule.Track{{
		Class:  "prop_door_rotating",
		Origin: [3]float64{-1234.5678901234567, 2.0000000000000004, 99.99},
		Runs:   []encounter.DoorRun{{Start: 100, End: 200, State: -1, Yaw: 90.123456789}},
		Events: []doorrule.Event{{Tick: 300, Kind: doorrule.Absent}},
	}}}
	if err := w.AddDoorFacts(facts); err != nil {
		t.Fatal(err)
	}
	smokes := smokerule.Facts{
		Gens: []smokerule.Generation{{
			Entity: 42, Round: 3, FirstTick: 500, LastTick: 900, Size: 5,
			Buf: []byte{0, 1, 2, 255, 128},
		}},
		Dets: []smokerule.Lifecycle{{Entity: 42, Tick: 500, X: 1.0000000000000002, Y: -7.25, Z: 0.1, HasPos: true}},
		Exps: []smokerule.Lifecycle{{Entity: 42, Tick: 900}},
	}
	if err := w.AddSmokeFacts(smokes); err != nil {
		t.Fatal(err)
	}
	meta, err := w.Close()
	if err != nil {
		t.Fatal(err)
	}
	if meta.Doors != 1 || meta.Smokes != 1 {
		t.Fatalf("meta doors %d smokes %d, want 1 and 1", meta.Doors, meta.Smokes)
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

// TestEyeHeightColumnRoundTrip pins the optional eye column: a recorded eye height
// (standing, crouched, halfway) comes back bit for bit, and the index declares it.
func TestEyeHeightColumnRoundTrip(t *testing.T) {
	dir := t.TempDir()
	frames := [][]extract.PositionPlayer{{
		{SteamID: 1, Z: 10, EyeZ: 64},
		{SteamID: 2, Z: 20, EyeZ: 46},
		{SteamID: 3, Z: 30, EyeZ: 55},
	}}
	writeFrames(t, dir, []int32{100}, frames)
	r, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if !r.ix.EyeHeight {
		t.Fatalf("index does not declare the eye column")
	}
	got, err := r.Frames(0, 1000, nil)
	if err != nil {
		t.Fatalf("Frames: %v", err)
	}
	sameFrame(t, got[0].Players, frames[0])
}

// TestFileWithoutEyeColumnRefused pins the required column: an analysis file whose index
// does not declare the eye column (the layout before it) is refused with ErrNoEyeColumn,
// never read with the eye heights filled in, and the file is left on disk.
func TestFileWithoutEyeColumnRefused(t *testing.T) {
	dir := t.TempDir()
	writeFrames(t, dir, []int32{100, 101}, [][]extract.PositionPlayer{
		{{SteamID: 1, Z: 10, EyeZ: 64}},
		{{SteamID: 1, Z: 11, EyeZ: 46}},
	})
	path := Path(dir)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	idxOff := binary.LittleEndian.Uint64(data[8:16])
	idxLen := binary.LittleEndian.Uint64(data[16:24])
	var idx map[string]any
	if err := json.Unmarshal(data[idxOff:idxOff+idxLen], &idx); err != nil {
		t.Fatal(err)
	}
	delete(idx, "eye_height")
	newIdx, err := json.Marshal(idx)
	if err != nil {
		t.Fatal(err)
	}
	out := append(append([]byte(nil), data[:idxOff]...), newIdx...)
	binary.LittleEndian.PutUint64(out[16:24], uint64(len(newIdx)))
	if err := os.WriteFile(path, out, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir); !errors.Is(err, ErrNoEyeColumn) {
		t.Fatalf("Open of a file without the eye column: err = %v, want ErrNoEyeColumn", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("the refused file was removed: %v", err)
	}
}
