package encbuild

import (
	"errors"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/encounter"
)

// TestAllMissingEyeIsRefused: a demo whose alive samples all lack a recorded eye height
// (a format change, not one bad sample) gives an error, never an empty result.
func TestAllMissingEyeIsRefused(t *testing.T) {
	frames := []encounter.Frame{
		{Tick: 1, Players: map[uint64]encounter.Pos{1: {Side: "ct"}, 2: {Side: "t"}}},
		{Tick: 2, Players: map[uint64]encounter.Pos{1: {Side: "ct"}, 2: {Side: "t"}}},
	}
	if err := checkEyeHeights(frames); !errors.Is(err, ErrNoEyeHeights) {
		t.Fatalf("all samples missing: err = %v, want ErrNoEyeHeights", err)
	}
}

// TestPartlyMissingEyeIsKept: a partial gap is not refused; the samples without an eye are
// counted (EyeMissing) and take no part in the sight test.
func TestPartlyMissingEyeIsKept(t *testing.T) {
	frames := []encounter.Frame{
		{Tick: 1, Players: map[uint64]encounter.Pos{1: {Side: "ct", Eye: 64}, 2: {Side: "t"}}},
		{Tick: 2, Players: map[uint64]encounter.Pos{1: {Side: "ct", Eye: 64}, 2: {Side: "t", Eye: 46}}},
	}
	if err := checkEyeHeights(frames); err != nil {
		t.Fatalf("partly missing: err = %v, want nil", err)
	}
	if got := encounter.CountMissingEye(frames); got != 1 {
		t.Fatalf("EyeMissing = %d, want 1", got)
	}
}

// TestNoAliveSamplesNoError: a frame list with no alive samples is not a missing-eye
// demo, so no error.
func TestNoAliveSamplesNoError(t *testing.T) {
	frames := []encounter.Frame{{Tick: 1, Players: map[uint64]encounter.Pos{}}}
	if err := checkEyeHeights(frames); err != nil {
		t.Fatalf("no alive samples: err = %v, want nil", err)
	}
	if err := checkEyeHeights(nil); err != nil {
		t.Fatalf("no frames: err = %v, want nil", err)
	}
}
