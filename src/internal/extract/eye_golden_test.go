package extract

import (
	"context"
	"io"
	"math"
	"os"
	"testing"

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
