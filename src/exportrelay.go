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

// exportRelay holds, per job, the latest snapshot and the cancel requests, and,
// per session, the latest Go progress report. Bytes and chunks come from the Go
// progress for the job's session, so a snapshot's totals are the ones the Go
// side wrote. Several jobs can be live at once, so every map is keyed by id.
type exportRelay struct {
	mu        sync.Mutex
	snaps     map[string]ExportJobSnapshot      // by job id
	cancelled map[string]bool                   // by job id
	progress  map[string]exportsession.Progress // by session id
}

func newExportRelay() *exportRelay {
	return &exportRelay{
		snaps:     make(map[string]ExportJobSnapshot),
		cancelled: make(map[string]bool),
		progress:  make(map[string]exportsession.Progress),
	}
}

// noteProgress records the latest Go progress report for its session.
func (r *exportRelay) noteProgress(p exportsession.Progress) {
	if p.ID == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.progress[p.ID] = p
}

// publish stores a snapshot from a job's export window. A snapshot older than the
// stored one for the same job is ignored, so a late event or call cannot roll the
// job back.
func (r *exportRelay) publish(s ExportJobSnapshot) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if old, ok := r.snaps[s.JobID]; ok && s.Seq <= old.Seq {
		return
	}
	if p, ok := r.progress[s.ID]; ok && s.ID != "" {
		s.Bytes = p.Bytes
		s.Chunks = p.Chunks
	}
	r.snaps[s.JobID] = s
}

// snapshot returns the latest snapshot for jobID, or the zero snapshot when the
// relay has none for that job.
func (r *exportRelay) snapshot(jobID string) ExportJobSnapshot {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.snaps[jobID]
}

// requestCancel asks the export window of jobID to cancel.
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
