package main

import (
	"testing"

	"github.com/ChristianWSmith/spectra/internal/exportsession"
)

func TestExportRelayKeepsTheNewestSnapshotPerJob(t *testing.T) {
	r := newExportRelay()
	r.publish(ExportJobSnapshot{Seq: 2, JobID: "j", Status: "rendering", Frame: 20})
	r.publish(ExportJobSnapshot{Seq: 1, JobID: "j", Status: "saving"}) // older: ignored
	if got := r.snapshot("j"); got.Seq != 2 || got.Status != "rendering" {
		t.Fatalf("stale snapshot replaced the newer one: %+v", got)
	}
}

// Two jobs' snapshots stay separate: a report for one job does not replace or
// roll back the other's. Must-fail: a single snapshot slot loses job "j" here.
func TestExportRelayKeepsTwoJobsSnapshotsSeparate(t *testing.T) {
	r := newExportRelay()
	r.publish(ExportJobSnapshot{Seq: 3, JobID: "j", Status: "rendering", Frame: 30})
	r.publish(ExportJobSnapshot{Seq: 1, JobID: "other", Status: "queued"})
	if got := r.snapshot("j"); got.Seq != 3 || got.Status != "rendering" || got.Frame != 30 {
		t.Fatalf("job j lost its snapshot to job other: %+v", got)
	}
	if got := r.snapshot("other"); got.Seq != 1 || got.Status != "queued" {
		t.Fatalf("job other's snapshot is wrong: %+v", got)
	}
	r.publish(ExportJobSnapshot{Seq: 2, JobID: "other", Status: "rendering"})
	if got := r.snapshot("other"); got.Seq != 2 {
		t.Fatalf("job other did not advance: %+v", got)
	}
	if got := r.snapshot("j"); got.Seq != 3 {
		t.Fatalf("job j rolled back: %+v", got)
	}
}

func TestExportRelayReadsOnlyTheRequestedJob(t *testing.T) {
	r := newExportRelay()
	r.publish(ExportJobSnapshot{Seq: 1, JobID: "j", Status: "rendering"})
	if got := r.snapshot("nope"); got.Seq != 0 || got.JobID != "" {
		t.Fatalf("a read for another job returned %+v", got)
	}
}

func TestExportRelayTakesBytesAndChunksFromTheGoProgress(t *testing.T) {
	r := newExportRelay()
	r.noteProgress(exportsession.Progress{ID: "sess", JobID: "j", Bytes: 46000000, Chunks: 31, Final: true})
	r.publish(ExportJobSnapshot{Seq: 5, JobID: "j", ID: "sess", Status: "done", Bytes: 15510632, Chunks: 11})
	got := r.snapshot("j")
	if got.Bytes != 46000000 || got.Chunks != 31 {
		t.Fatalf("the published totals must be the Go session's: %+v", got)
	}
}

func TestExportRelayCancelIsPerJob(t *testing.T) {
	r := newExportRelay()
	if r.cancelRequested("j") {
		t.Fatal("no cancel was requested yet")
	}
	r.requestCancel("other")
	if r.cancelRequested("j") {
		t.Fatal("a cancel for another job must not cancel this one")
	}
	r.requestCancel("j")
	if !r.cancelRequested("j") {
		t.Fatal("the requested cancel was not seen")
	}
	r.requestCancel("")
	if r.cancelRequested("") {
		t.Fatal("an empty job id is never cancelled")
	}
}
