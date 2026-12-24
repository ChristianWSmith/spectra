package main

// The job state the two export windows share, held in Go. The windows used to
// pass job snapshots and cancel requests as Wails events, and the first window
// could miss them (the run-to-run loss in the two-window spike). Events ride the
// frontend's event queue; these are calls, which do not. The export window
// publishes its snapshots here, the first window reads them and asks for a cancel
// here, and the export window reads the cancel. Events still go out too.

import (
	"sync"

	"github.com/ChristianWSmith/spectra/internal/exportsession"
)

// ExportJobSnapshot is one report of the export job: the fields the first window
// shows. Seq rises with every report from the export window, so a reader keeps
// only the newest one.
type ExportJobSnapshot struct {
	Seq        uint64 `json:"seq"`
	JobID      string `json:"jobId"`
	Status     string `json:"status"`
	ID         string `json:"id"`
	Frame      int    `json:"frame"`
	FrameCount int    `json:"frameCount"`
	Bytes      int64  `json:"bytes"`
	Chunks     int    `json:"chunks"`
	Dest       string `json:"dest"`
	Error      string `json:"error"`
}

// exportRelay holds the latest snapshot, the cancel requests and the latest Go
// progress report. Bytes and chunks come from the Go progress for the job's
// session, so a snapshot's totals are the ones the Go side wrote.
type exportRelay struct {
	mu          sync.Mutex
	snap        ExportJobSnapshot
	cancelled   map[string]bool
	progress    exportsession.Progress
	hasProgress bool
}

func newExportRelay() *exportRelay {
	return &exportRelay{cancelled: make(map[string]bool)}
}

// noteProgress records the latest Go progress report for the session.
func (r *exportRelay) noteProgress(p exportsession.Progress) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.progress = p
	r.hasProgress = true
}

// publish stores a snapshot from the export window. A snapshot older than the
// stored one for the same job is ignored, so a late event or call cannot roll the
// job back.
func (r *exportRelay) publish(s ExportJobSnapshot) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if s.JobID == r.snap.JobID && s.Seq <= r.snap.Seq {
		return
	}
	if r.hasProgress && s.ID != "" && s.ID == r.progress.ID {
		s.Bytes = r.progress.Bytes
		s.Chunks = r.progress.Chunks
	}
	r.snap = s
}

// snapshot returns the latest snapshot for jobID, or the zero snapshot when the
// relay has none for that job.
func (r *exportRelay) snapshot(jobID string) ExportJobSnapshot {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.snap.JobID != jobID {
		return ExportJobSnapshot{}
	}
	return r.snap
}

// requestCancel asks the export window to cancel jobID.
func (r *exportRelay) requestCancel(jobID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if jobID != "" {
		r.cancelled[jobID] = true
	}
}

// cancelRequested reports whether a cancel was asked for jobID.
func (r *exportRelay) cancelRequested(jobID string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return jobID != "" && r.cancelled[jobID]
}
