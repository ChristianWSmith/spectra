package models

import "testing"

// TestStageRangesLayOutOverTheCeiling pins the job-wide stage layout: the
// stages that run are contiguous in pipeline order, the last one ends at
// JobCeiling (never 1: done is the only 1), and a job without a copy
// re-normalizes the widths over the stages that remain.
func TestStageRangesLayOutOverTheCeiling(t *testing.T) {
	for _, copies := range []bool{true, false} {
		r := StageRanges(copies)
		// The save is three phases (sidecar, store, details), each its own bar;
		// the list must match jobStageCost's pipeline order.
		order := []string{StageHash, StageCopy, StageDecompress, StageParse, StageBuild, StageSidecar, StageStore, StageDetails, StageAnalyzeWait, StageAnalyze}
		prevHi := 0.0
		last := ""
		for _, st := range order {
			rng, ok := r[st]
			if !copies && st == StageCopy {
				if ok {
					t.Errorf("copies=false: %s present in the layout", st)
				}
				continue
			}
			if !ok {
				t.Errorf("copies=%v: stage %s missing from the layout", copies, st)
				continue
			}
			if rng.Lo < prevHi-1e-12 || rng.Hi < rng.Lo {
				t.Errorf("copies=%v: %s = [%v, %v] overlaps the previous stage (ends %v)", copies, st, rng.Lo, rng.Hi, prevHi)
			}
			prevHi = rng.Hi
			last = st
		}
		if last != StageAnalyze {
			t.Errorf("copies=%v: last stage %s, want %s", copies, last, StageAnalyze)
		}
		if prevHi > JobCeiling+1e-12 || prevHi < JobCeiling-1e-12 {
			t.Errorf("copies=%v: layout ends at %v, want JobCeiling %v", copies, prevHi, JobCeiling)
		}
	}
	with, without := StageRanges(true), StageRanges(false)
	if without[StageParse].Hi-without[StageParse].Lo <= with[StageParse].Hi-with[StageParse].Lo {
		t.Errorf("parse without a copy should take a larger share of the bar (re-normalized)")
	}
}

// TestSaveSplitSumsToMeasuredStore: the sidecar, store and details weights are
// a split of the measured 3.7 s save, so the save's total stays as measured.
func TestSaveSplitSumsToMeasuredStore(t *testing.T) {
	var sum float64
	for _, st := range jobStageCost {
		switch st.stage {
		case StageSidecar, StageStore, StageDetails:
			sum += st.cost
		}
	}
	if d := sum - 3.7; d > 1e-9 || d < -1e-9 {
		t.Fatalf("sidecar+store+details = %v, want the measured 3.7", sum)
	}
}

// TestZeroCostStagesSitAtTheirStart: a stage with no cost (decompress,
// analyze_wait) gets a zero-width range at the point where it starts, the end
// of the stage before it in pipeline order.
func TestZeroCostStagesSitAtTheirStart(t *testing.T) {
	for _, copies := range []bool{true, false} {
		r := StageRanges(copies)
		prev := StageHash
		if copies {
			prev = StageCopy
		}
		if rng := r[StageDecompress]; rng.Lo != rng.Hi || rng.Lo != r[prev].Hi {
			t.Errorf("copies=%v: decompress = %+v, want zero width at %v (end of %s)", copies, rng, r[prev].Hi, prev)
		}
		if rng := r[StageAnalyzeWait]; rng.Lo != rng.Hi || rng.Lo != r[StageDetails].Hi {
			t.Errorf("copies=%v: analyze_wait = %+v, want zero width at the end of details (%v)", copies, rng, r[StageDetails].Hi)
		}
	}
}
