package store

import (
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// The per-tenant Manual-mode reader tests (write-back plan 6): each
// Derived tenant's write no longer waits for its commit, so each test
// shows that tenant's reader SEEING the write through the read fence —
// in Manual mode nothing applies until a fence drives it, and the
// reader's fence is what drives it here.

// TestJobProgressReadsThroughFence: the job list (the job progress
// tenant's reader) sees a progress stamp the reporter never waited for.
func TestJobProgressReadsThroughFence(t *testing.T) {
	ManualWriteback(t)
	s := openMem(t)
	id, err := s.CreateJob("import", "/p/fence-progress.dem")
	if err != nil {
		t.Fatalf("CreateJob: %v", err)
	}
	if err := s.UpdateJob(id, models.JobRunning, models.StageQueued, 0, ""); err != nil {
		t.Fatalf("UpdateJob: %v", err)
	}
	if err := s.UpdateJobProgress(id, models.StageParse, 0.42); err != nil {
		t.Fatalf("UpdateJobProgress: %v", err)
	}
	jobs, err := s.ListJobs() // fences on jobs: the reader drives the stamp
	if err != nil {
		t.Fatalf("ListJobs: %v", err)
	}
	for _, j := range jobs {
		if j.ID == id {
			if j.Stage != models.StageParse || j.Progress != 0.42 {
				t.Fatalf("job after the progress write = %q/%v, want parse/0.42", j.Stage, j.Progress)
			}
			return
		}
	}
	t.Fatalf("job %d not in the list", id)
}
