package main

import (
	"testing"
)

// newTransferRun is a run of kind as an import or export starts it: the rows queued, the archive's bytes known.
func newTransferRun(t *testing.T, rec *recorder, kind string, ids []string, total int64) *assetRun {
	t.Helper()
	r := newAssetRunKind(rec.emit, true)
	r.kind = kind
	r.transferRows(ids...)
	r.transferStart(total)
	return r
}

// TestTransferRunOverallCountsTheBytesEachPhaseWalked: every row walks all the archive's bytes, so the overall
// fraction is the bytes walked over the bytes of all the rows, and it never falls.
func TestTransferRunOverallCountsTheBytesEachPhaseWalked(t *testing.T) {
	rec := &recorder{}
	r := newTransferRun(t, rec, assetKindImport, []string{runKindVerify, runKindUnpack, runKindPromote}, 100)
	steps := []struct {
		id          string
		done, total int64
		want        float64
	}{
		{runKindVerify, 50, 100, 1.0 / 6},
		{runKindVerify, 30, 100, 1.0 / 6}, // a smaller report never moves the bar back
		{runKindVerify, 100, 100, 1.0 / 3},
		{runKindUnpack, 100, 100, 2.0 / 3},
		{runKindPromote, 50, 100, 5.0 / 6},
	}
	last := 0.0
	for _, s := range steps {
		r.phase(s.id, s.done, s.total)
		snap := r.snapshot()
		if snap == nil {
			t.Fatal("the run is not active while its phases report")
		}
		if snap.Fraction+1e-9 < last {
			t.Fatalf("overall fell from %v to %v after %s %d", last, snap.Fraction, s.id, s.done)
		}
		last = snap.Fraction
		if d := snap.Fraction - s.want; d > 1e-9 || d < -1e-9 {
			t.Fatalf("after %s %d/%d overall = %v, want %v", s.id, s.done, s.total, snap.Fraction, s.want)
		}
	}
	r.closePhases("")
	r.finish()
	final := r.finalSnapshot()
	for _, id := range []string{runKindVerify, runKindUnpack, runKindPromote} {
		it := rowOf(t, *final, id)
		if it.State != runDone || it.Done != it.Total || it.Total != 100 {
			t.Fatalf("row %s = %+v, want done at 100 of 100", id, it)
		}
	}
	if final.Fraction != 1 {
		t.Fatalf("final overall = %v, want 1", final.Fraction)
	}
}

// TestTransferRunFailedPhaseFailsItsRowAndSkipsTheRest: the phase that was running carries the error, and the
// phases that never started are not started.
func TestTransferRunFailedPhaseFailsItsRowAndSkipsTheRest(t *testing.T) {
	rec := &recorder{}
	r := newTransferRun(t, rec, assetKindImport, []string{runKindVerify, runKindUnpack, runKindPromote}, 10)
	r.phase(runKindVerify, 4, 10)
	r.closePhases("the data does not match the manifest")
	r.finish()
	final := r.finalSnapshot()
	verify := rowOf(t, *final, runKindVerify)
	if verify.State != runFailed || verify.Error == "" {
		t.Fatalf("verify row = %+v, want failed with its error", verify)
	}
	if got := rowOf(t, *final, runKindUnpack).State; got != runSkipped {
		t.Fatalf("unpack row state = %q, want skipped", got)
	}
	if final.Active {
		t.Fatal("a finished run is still active")
	}
}

// TestTransferRunFailureBetweenPhasesFailsTheNextRow: a refusal before a phase starts (no row running) fails the
// phase the run stopped before, so the failure is shown in a row.
func TestTransferRunFailureBetweenPhasesFailsTheNextRow(t *testing.T) {
	rec := &recorder{}
	r := newTransferRun(t, rec, assetKindImport, []string{runKindVerify, runKindUnpack, runKindPromote}, 10)
	r.phase(runKindVerify, 10, 10)
	r.phase(runKindUnpack, 10, 10)
	r.closePhases("the archive has no pack row for de_dust2")
	r.finish()
	final := r.finalSnapshot()
	if it := rowOf(t, *final, runKindPromote); it.State != runFailed || it.Error == "" {
		t.Fatalf("promote row = %+v, want failed with the error", it)
	}
	if it := rowOf(t, *final, runKindUnpack); it.State != runDone {
		t.Fatalf("unpack row = %+v, want done", it)
	}
}

// TestTransferRunPhasesStartInTheirOwnRow: a row starts at its first report, and its step is its own name.
func TestTransferRunPhasesStartInTheirOwnRow(t *testing.T) {
	rec := &recorder{}
	r := newTransferRun(t, rec, assetKindExport, []string{runKindHash, runKindWrite}, 8)
	r.phase(runKindHash, 0, 8)
	it := rowOf(t, *r.snapshot(), runKindHash)
	if it.State != runRunning || it.Step != runKindHash {
		t.Fatalf("hash row = %+v, want running on its own step", it)
	}
	if it := rowOf(t, *r.snapshot(), runKindWrite); it.State != runQueued {
		t.Fatalf("write row = %+v, want queued", it)
	}
}
