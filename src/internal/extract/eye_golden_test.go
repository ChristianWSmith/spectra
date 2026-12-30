package extract

import (
	"context"
	"encoding/json"
	"io"
	"math"
	"os"
	"strconv"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/klauspost/compress/zstd"
)

// eyeCountSink counts the eye heights of the alive positions the parser delivers.
type eyeCountSink struct {
	rows, standing, crouched, between, unknown int
}

func (s *eyeCountSink) AddFrame(_ int32, players []PositionPlayer) error {
	for _, p := range players {
		s.rows++
		switch {
		case p.EyeZ == 0:
			s.unknown++
		case math.Abs(float64(p.EyeZ)-64) < 0.1:
			s.standing++
		case math.Abs(float64(p.EyeZ)-46) < 0.1:
			s.crouched++
		default:
			s.between++
		}
	}
	return nil
}

// TestGoldenPositionsRecordEyeHeight: the parser fills the pawn's recorded eye height
// on the golden de_cache demo. Standing (within 0.1 of 64) and crouched (within 0.1 of
// 46) both occur, and no alive pawn is missing the property. The demo stores the
// offset quantized (1/64 steps), so the rest values are 63.97 and 45.97, not exact.
// Skip-if-absent like the other full-demo golden tests (it parses the whole demo).
func TestGoldenPositionsRecordEyeHeight(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping full-demo parse in -short mode")
	}
	path := "../../../golden/de_cache.dem.zst"
	f, err := os.Open(path)
	if err != nil {
		t.Skipf("golden de_cache demo absent (git lfs pull): %v", err)
	}
	defer func() { _ = f.Close() }()
	magic := make([]byte, 4)
	if _, err := io.ReadFull(f, magic); err != nil {
		t.Fatal(err)
	}
	if magic[0] != 0x28 || magic[1] != 0xb5 {
		t.Skip("golden de_cache demo is an LFS pointer, not pulled")
	}
	dec, err := zstd.NewReader(io.MultiReader(magicReader(magic), f))
	if err != nil {
		t.Fatal(err)
	}
	defer dec.Close()

	sink := &eyeCountSink{}
	if _, err := Parse(context.Background(), dec, ParseOptions{Positions: sink}); err != nil {
		t.Fatalf("Parse: %v", err)
	}
	t.Logf("eye heights over %d alive rows: standing %d, crouched %d, between %d, unknown %d",
		sink.rows, sink.standing, sink.crouched, sink.between, sink.unknown)
	if sink.standing == 0 || sink.crouched == 0 {
		t.Fatalf("the demo records no standing (%d) or no crouched (%d) eye height", sink.standing, sink.crouched)
	}
	if sink.unknown != 0 {
		t.Fatalf("%d alive pawns carry no recorded eye height", sink.unknown)
	}
}

// eyeByTickSink keeps the eye height of every alive pawn at every sampled frame, keyed by tick
// and steam id, so a throw's snapshot can be checked against the parser's own sample.
type eyeByTickSink struct {
	eyes map[int32]map[uint64]float32
}

func (s *eyeByTickSink) AddFrame(tick int32, players []PositionPlayer) error {
	if s.eyes == nil {
		s.eyes = map[int32]map[uint64]float32{}
	}
	m := s.eyes[tick]
	if m == nil {
		m = map[uint64]float32{}
		s.eyes[tick] = m
	}
	for _, p := range players {
		m[p.SteamID] = p.EyeZ
	}
	return nil
}

// TestGoldenThrowEyeZMatchesPositions: on the golden de_cache demo, every grenade throw whose
// snapshot carries eyeZ holds the same eye height the parser sampled for its thrower at the
// snapshot tick, and the demo's throws carry one (the key is never a guessed value).
func TestGoldenThrowEyeZMatchesPositions(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping golden-demo parse in -short mode")
	}
	sink := &eyeByTickSink{}
	m, err := Parse(context.Background(), openGoldenDemo(t), ParseOptions{Positions: sink})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	checked, withEye := 0, 0
	for _, e := range m.Events {
		if e.Kind != models.EventGrenadeThrow {
			continue
		}
		var d struct {
			SnapTick *int32   `json:"snapTick"`
			EyeZ     *float64 `json:"eyeZ"`
		}
		if err := json.Unmarshal([]byte(e.DetailJSON), &d); err != nil || d.SnapTick == nil {
			continue
		}
		if d.EyeZ == nil {
			continue
		}
		withEye++
		id, err := strconv.ParseUint(e.Attacker, 10, 64)
		if err != nil {
			t.Fatalf("throw attacker %q is not a steam id: %v", e.Attacker, err)
		}
		got, ok := sink.eyes[*d.SnapTick][id]
		if !ok {
			t.Errorf("throw at snapTick %d by %d: no position sample at that tick", *d.SnapTick, id)
			continue
		}
		if float64(got) != *d.EyeZ {
			t.Errorf("throw at snapTick %d by %d: eyeZ %v, position sample %v", *d.SnapTick, id, *d.EyeZ, got)
		}
		checked++
	}
	t.Logf("throws with eyeZ: %d, checked against positions: %d", withEye, checked)
	if withEye == 0 {
		t.Fatal("the golden demo's throws carry no eyeZ")
	}
}
