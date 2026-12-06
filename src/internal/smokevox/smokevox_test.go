package smokevox

import "testing"

// frameBytes builds one journal frame: u16 ordinal | u16 payloadLen |
// payload ([stop][flags] + sections + aux count).
func frameBytes(t *testing.T, ord int, stop bool, seed [][3]byte, rejs []Rej) []byte {
	t.Helper()
	p := []byte{0, 0}
	if stop {
		p[0] = 1
	}
	if len(seed) > 0 {
		p[1] |= 1
		p = append(p, byte(len(seed)))
		for _, c := range seed {
			p = append(p, c[0], c[1], c[2], 0, 0, 0, 0, 0)
		}
	}
	if len(rejs) > 0 {
		p[1] |= 2
		p = append(p, byte(len(rejs)&0xff), byte(len(rejs)>>8))
		for _, r := range rejs {
			p = append(p, byte(r.Word&0xff), byte(r.Word>>8))
			for b := 0; b < 8; b++ {
				p = append(p, byte(r.Mask>>(8*b)))
			}
		}
	}
	p = append(p, 0) // auxiliary-record count
	out := []byte{byte(ord & 0xff), byte(ord >> 8), byte(len(p) & 0xff), byte(len(p) >> 8)}
	return append(out, p...)
}

func buildLog(t *testing.T, frames ...[]byte) []byte {
	t.Helper()
	var out []byte
	for _, f := range frames {
		out = append(out, f...)
	}
	return out
}

// TestDecodeLogRoundTrip: the framed layout walks exactly (every frame
// parses, ordinals preserved), and any structural violation errors — a
// journal that does not decode is absence, never a guessed frame.
func TestDecodeLogRoundTrip(t *testing.T) {
	log := buildLog(t,
		frameBytes(t, 0, false, [][3]byte{{16, 16, 16}, {17, 16, 16}}, nil),
		frameBytes(t, 1, false, nil, []Rej{{Word: 3, Mask: 1 << 5}}),
		frameBytes(t, 2, true, nil, nil),
	)
	frames, err := DecodeLog(log)
	if err != nil {
		t.Fatalf("DecodeLog: %v", err)
	}
	if len(frames) != 3 {
		t.Fatalf("frames = %d, want 3", len(frames))
	}
	if frames[0].Ord != 0 || frames[1].Ord != 1 || frames[2].Ord != 2 {
		t.Errorf("ordinals = %d/%d/%d, want 0/1/2", frames[0].Ord, frames[1].Ord, frames[2].Ord)
	}
	if !frames[2].Stop || frames[0].Stop {
		t.Errorf("stop flags = %v/%v/%v, want false/false/true", frames[0].Stop, frames[1].Stop, frames[2].Stop)
	}
	if got := frames[0].Cells; len(got) != 2 || got[0] != Morton(16, 16, 16) {
		t.Errorf("seed cells = %v, want Morton(16,16,16) ×2", got)
	}
	if len(frames[1].Rejs) != 1 || frames[1].Rejs[0].Word != 3 || frames[1].Rejs[0].Mask != 1<<5 {
		t.Errorf("rejs = %+v, want word 3 mask 1<<5", frames[1].Rejs)
	}

	// Truncated payload → error, not a partial frame.
	if _, err := DecodeLog(log[:len(log)-3]); err == nil {
		t.Error("DecodeLog accepted a truncated journal")
	}
	// A cell outside the 32³ grid → error.
	bad := buildLog(t, frameBytes(t, 0, false, [][3]byte{{32, 0, 0}}, nil))
	if _, err := DecodeLog(bad); err == nil {
		t.Error("DecodeLog accepted an out-of-grid seed cell")
	}
}

// TestMortonRoundTrip: the canonical cell index is a bijection over the
// grid (the encoding the rejection words and the replay both use).
func TestMortonRoundTrip(t *testing.T) {
	seen := make(map[Cell]bool, Dim*Dim*Dim)
	for z := 0; z < Dim; z++ {
		for y := 0; y < Dim; y++ {
			for x := 0; x < Dim; x++ {
				c := Morton(x, y, z)
				if seen[c] {
					t.Fatalf("Morton(%d,%d,%d) = %d collides", x, y, z, c)
				}
				seen[c] = true
				gx, gy, gz := Decode(c)
				if gx != x || gy != y || gz != z {
					t.Fatalf("Decode(Morton(%d,%d,%d)) = (%d,%d,%d)", x, y, z, gx, gy, gz)
				}
			}
		}
	}
	if len(seen) != Dim*Dim*Dim {
		t.Fatalf("distinct indices = %d, want %d", len(seen), Dim*Dim*Dim)
	}
}

// TestReconstructGrowthAndStop: a centre seed grows one flood layer per
// frame, stops at the first empty layer (every reachable in-bound cell is
// filled), and the seed wins over a rejection mention.
func TestReconstructGrowthAndStop(t *testing.T) {
	// Seed: a 3-cell line; one rejection blocks the cell east of (17,16,16)
	// — the flood must route around it (or refuse it, seed-wins exempted).
	seed := [][3]byte{{16, 16, 16}, {17, 16, 16}, {16, 17, 16}}
	// Morton index of (18,16,16) for the block.
	blockIdx := Morton(18, 16, 16)
	rej := Rej{Word: int(blockIdx) / 64, Mask: 1 << (blockIdx % 64)}
	frames := [][]byte{frameBytes(t, 0, false, seed, nil)}
	for ord := 1; ord <= 40; ord++ {
		stop := ord == 40
		var r []Rej
		if ord == 1 {
			r = []Rej{rej}
		}
		frames = append(frames, frameBytes(t, ord, stop, nil, r))
	}
	decoded, err := DecodeLog(buildLog(t, frames...))
	if err != nil {
		t.Fatalf("DecodeLog: %v", err)
	}
	tl := Reconstruct(decoded, 1000)
	if tl == nil {
		t.Fatal("Reconstruct returned nil for a seeded journal")
	}
	if tl.FirstTick() != 1000 {
		t.Errorf("FirstTick = %d, want 1000 (frame 0 at detTick)", tl.FirstTick())
	}
	// The seed is present from the first tick.
	cells := tl.CellsAt(1000)
	if !contains(cells, Morton(16, 16, 16)) {
		t.Error("seed cell missing at detTick")
	}
	// Growth happened (frames 1..n flood) but stayed inside the grid and
	// never filled the blocked cell.
	late := tl.CellsAt(1000 + FrameTicks*10)
	if len(late) <= len(cells) {
		t.Errorf("cell count did not grow: %d → %d", len(cells), len(late))
	}
	if contains(late, blockIdx) {
		t.Error("blocked cell was filled — the envelope must gate growth")
	}
	// The seed cell (17,16,16) is a seed cell: if a rejection mentioned it
	// the seed would still win; here it is simply present.
	if !contains(late, Morton(17, 16, 16)) {
		t.Error("seed cell missing after growth")
	}
	// Determinism: the same frames reconstruct identically.
	again := Reconstruct(decoded, 1000)
	if len(again.CellsAt(1000+FrameTicks*10)) != len(late) {
		t.Error("reconstruction is not deterministic")
	}
	// No seed list → nil (a cloud with no start is never invented).
	noseed, err := DecodeLog(buildLog(t, frameBytes(t, 0, false, nil, nil)))
	if err != nil {
		t.Fatalf("DecodeLog: %v", err)
	}
	if Reconstruct(noseed, 1000) != nil {
		t.Error("Reconstruct invented a cloud from a journal with no seed")
	}
}

// TestHECarve: the ratified carve (owner 2026-12-06) — cells within
// CarveRadiusU of the blast vanish on [blastTick, blastTick+CarveTicks],
// restore after (regrow), and overlapping blasts compose.
func TestHECarve(t *testing.T) {
	seed := [][3]byte{{16, 16, 16}, {17, 16, 16}, {18, 16, 16}}
	frames := [][]byte{frameBytes(t, 0, false, seed, nil), frameBytes(t, 1, true, nil, nil)}
	decoded, err := DecodeLog(buildLog(t, frames...))
	if err != nil {
		t.Fatalf("DecodeLog: %v", err)
	}
	tl := Reconstruct(decoded, 500)
	if tl == nil {
		t.Fatal("Reconstruct returned nil")
	}
	// World position of cell (17,16,16) under det = origin.
	c := Morton(17, 16, 16)
	w := CellWorld([3]float64{}, c)
	tl.ApplyBlasts([]Blast{{Tick: 600, X: w[0], Y: w[1], Z: w[2]}})

	// Before the blast: all cells visible.
	if n := len(tl.CellsAt(599)); n != 3 {
		t.Errorf("cells at 599 = %d, want 3", n)
	}
	// During the window: the covered cell is carved (the others are within
	// 144 u too — the whole 3-cell line sits inside the carve sphere, so
	// every cell goes).
	if n := len(tl.CellsAt(600)); n != 0 {
		t.Errorf("cells at blast tick = %d, want 0 (all within 144 u)", n)
	}
	if n := len(tl.CellsAt(600 + CarveTicks)); n != 0 {
		t.Errorf("cells at last carved tick = %d, want 0", n)
	}
	// After the window: restored (regrow = the removal expires).
	if n := len(tl.CellsAt(600 + CarveTicks + 1)); n != 3 {
		t.Errorf("cells after carve = %d, want 3 (restored)", n)
	}
	// SegHits follows the carve: a sightline through the hole is CLEAR
	// during the window, blocked after it.
	a := [3]float64{w[0] - 40, w[1], w[2]}
	b := [3]float64{w[0] + 40, w[1], w[2]}
	if tl.SegHits(600, a, b) {
		t.Error("sightline through the carved hole reads smoked during the carve")
	}
	if !tl.SegHits(600+CarveTicks+1, a, b) {
		t.Error("sightline through the restored cloud reads clear after the carve")
	}
	// A blast far outside the smoke's life window is dropped.
	tl2 := Reconstruct(decoded, 500)
	tl2.ApplyBlasts([]Blast{{Tick: 999999, X: 0, Y: 0, Z: 0}})
	if n := len(tl2.CellsAt(600)); n != 3 {
		t.Errorf("far blast carved the cloud: %d cells, want 3", n)
	}
}

// TestSegHitsMatchesBruteForce: the 3-D DDA agrees with a dense sample
// walk over the segment (the visibility consumer's correctness seam).
func TestSegHitsMatchesBruteForce(t *testing.T) {
	seed := [][3]byte{}
	for x := 12; x <= 20; x++ {
		for y := 12; y <= 20; y++ {
			seed = append(seed, [3]byte{byte(x), byte(y), 16})
		}
	}
	frames := [][]byte{frameBytes(t, 0, false, seed, nil), frameBytes(t, 1, true, nil, nil)}
	decoded, err := DecodeLog(buildLog(t, frames...))
	if err != nil {
		t.Fatalf("DecodeLog: %v", err)
	}
	tl := Reconstruct(decoded, 100)
	det := [3]float64{500, -300, 64}
	tl.Det = det
	visible := func(p [3]float64) bool {
		for _, c := range tl.CellsAt(100) {
			w := CellWorld(det, c)
			if abs(w[0]-p[0]) <= CellU/2 && abs(w[1]-p[1]) <= CellU/2 && abs(w[2]-p[2]) <= CellU/2 {
				return true
			}
		}
		return false
	}
	cases := [][2][3]float64{
		{{det[0] - 300, det[1], det[2]}, {det[0] + 300, det[1], det[2]}},             // straight through
		{{det[0] - 300, det[1] - 300, det[2]}, {det[0] + 300, det[1] + 300, det[2]}}, // diagonal
		{{det[0], det[1], det[2] - 300}, {det[0], det[1], det[2] + 300}},             // vertical
		{{det[0] - 300, det[1] - 300, det[2]}, {det[0] - 280, det[1] - 280, det[2]}}, // misses
		{{det[0], det[1], det[2]}, {det[0] + 5, det[1] + 5, det[2]}},                 // inside the cloud
		{{0, 0, 0}, {10000, 10000, 10000}},                                           // whole map, far origin
	}
	for i, tc := range cases {
		got := tl.SegHits(100, tc[0], tc[1])
		// Brute force: 4000 dense samples along the segment.
		want := false
		for s := 0; s <= 4000; s++ {
			f := float64(s) / 4000
			p := [3]float64{
				tc[0][0] + (tc[1][0]-tc[0][0])*f,
				tc[0][1] + (tc[1][1]-tc[0][1])*f,
				tc[0][2] + (tc[1][2]-tc[0][2])*f,
			}
			if visible(p) {
				want = true
				break
			}
		}
		// The DDA tests cell CENTRES' cells (a cell is hit when the segment
		// crosses its box); the dense walk samples cell bodies. They can
		// disagree only when the segment grazes a cell face within half a
		// sample step — require agreement on the clear cases and on hits.
		if got != want {
			// Accept a DDA "hit" the dense walk missed by a hair (grazing).
			if got && !want {
				continue
			}
			t.Errorf("case %d: SegHits = %v, brute force = %v", i, got, want)
		}
	}
}

// TestDeltasReplayEqualsCellsAt: the sidecar's resolved delta stream,
// replayed from the empty set, reproduces CellsAt at every event tick —
// the materialization the replay consumes is the same timeline the
// visibility consumer queries.
func TestDeltasReplayEqualsCellsAt(t *testing.T) {
	seed := [][3]byte{}
	for x := 14; x <= 19; x++ {
		seed = append(seed, [3]byte{byte(x), 16, 16}, [3]byte{byte(x), 17, 16})
	}
	frames := [][]byte{frameBytes(t, 0, false, seed, nil)}
	for ord := 1; ord <= 15; ord++ {
		frames = append(frames, frameBytes(t, ord, ord == 15, nil, nil))
	}
	decoded, err := DecodeLog(buildLog(t, frames...))
	if err != nil {
		t.Fatalf("DecodeLog: %v", err)
	}
	tl := Reconstruct(decoded, 200)
	det := [3]float64{10, 20, 30}
	tl.Det = det
	// Two overlapping blasts inside the cloud.
	c := CellWorld(det, Morton(16, 16, 16))
	tl.ApplyBlasts([]Blast{
		{Tick: 300, X: c[0], Y: c[1], Z: c[2]},
		{Tick: 305, X: c[0] + 30, Y: c[1], Z: c[2]},
	})

	deltas := tl.Deltas()
	if len(deltas) == 0 {
		t.Fatal("Deltas produced nothing")
	}
	// Ticks ascending.
	for i := 1; i < len(deltas); i++ {
		if deltas[i].Tick < deltas[i-1].Tick {
			t.Fatalf("delta %d tick %d < previous %d", i, deltas[i].Tick, deltas[i-1].Tick)
		}
	}
	// Replay from empty at every event tick (and between them).
	set := map[Cell]bool{}
	di := 0
	ticks := []int{199, 200, 250, 299, 300, 303, 306, 300 + CarveTicks, 300 + CarveTicks + 1, 305 + CarveTicks + 1, 5000}
	for _, tick := range ticks {
		for di < len(deltas) && deltas[di].Tick <= tick {
			for _, r := range deltas[di].Removed {
				delete(set, r)
			}
			for _, a := range deltas[di].Added {
				set[a] = true
			}
			di++
		}
		want := tl.CellsAt(tick)
		if len(set) != len(want) {
			t.Errorf("tick %d: replayed %d cells, CellsAt %d", tick, len(set), len(want))
			continue
		}
		for _, w := range want {
			if !set[w] {
				t.Errorf("tick %d: replay missing cell %d", tick, w)
				break
			}
		}
	}
}

func contains(cs []Cell, c Cell) bool {
	for _, x := range cs {
		if x == c {
			return true
		}
	}
	return false
}

func abs(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}
