package main

import (
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/ChristianWSmith/spectra/internal/exportsession"
)

// eventExportProgress carries the export session's progress reports. Its own
// name, not spectra:job-progress: an export is not a library job.
const eventExportProgress = "spectra:export-progress"

// ExportService is the frontend-facing "Export video" surface. The encoded
// Container bytes (MP4) do not cross the bindings: the page POSTs each chunk to
// /api/export/session/<id>/chunk?index=N (handleExportChunk). This service
// only starts, finishes and cancels the session.
type ExportService struct {
	app   *application.App
	mgr   *exportsession.Manager // nil when the export directory could not be created
	win   *exportWindowHost      // the second window that runs an export (exportwindow.go)
	relay *exportRelay           // the job state the two windows share (exportrelay.go)
	// readBusy reports whether a CS2 data read runs (main.go). A session start
	// refuses then: the export reads the map files the read replaces. nil = never.
	readBusy func() bool
	// The main window's close trap while an export runs (SetMainCloseGuard) and
	// the function that closes the main window once the user confirms (ConfirmMainClose).
	mainTrap  *closeTrap
	closeMain func()
}

// errExportUnavailable is returned by every binding when the export sink did
// not start (main logs the cause).
var errExportUnavailable = errors.New("export: unavailable")

// StartExport opens an export session for the destination dest (the path the
// save dialog returned) and returns its id. jobID is the job the session belongs
// to, so closing that job's window cancels it. It refuses a destination that does
// not end in .mp4 before it creates any temp file. Exports run in parallel: the
// session queues for a budget token and does not refuse while another runs.
func (s *ExportService) StartExport(dest, jobID string) (string, error) {
	if s.mgr == nil {
		return "", errExportUnavailable
	}
	// Announce first, then check: StartJob registers the session (Busy sees
	// it), and only then is the read checked. A read claims its run before it
	// checks Busy, so one of the two always sees the other. A refused session
	// is cancelled at once and frees its place.
	id, err := s.mgr.StartJob(dest, jobID)
	if err != nil {
		return "", err
	}
	if s.readBusy != nil && s.readBusy() {
		_ = s.mgr.Cancel(id)
		return "", errExportReadRunning
	}
	return id, nil
}

// FinishExport atomically moves the session's file to dest (the path the save
// dialog returned) and reports what was written.
func (s *ExportService) FinishExport(id, dest string) (exportsession.Result, error) {
	if s.mgr == nil {
		return exportsession.Result{}, errExportUnavailable
	}
	return s.mgr.Finish(id, dest)
}

// CancelExport ends the session, removes its temp file, and releases its token.
func (s *ExportService) CancelExport(id string) error {
	if s.mgr == nil {
		return errExportUnavailable
	}
	return s.mgr.Cancel(id)
}

// OpenExportWindow opens the window that runs the export of jobID. hash is the
// replay route with the export request (frontend exportwindow.js). Each job has
// its own window. A caller whose open fails runs the export in its own window
// instead.
func (s *ExportService) OpenExportWindow(hash, jobID string) error {
	if s.win == nil {
		return errExportUnavailable
	}
	return s.win.Open(hash, jobID)
}

// CloseExportWindow closes the export window of jobID if one is open. The
// session it ran ends with it (exportwindow.go).
func (s *ExportService) CloseExportWindow(jobID string) error {
	if s.win == nil {
		return errExportUnavailable
	}
	return s.win.Close(jobID)
}

// SetMainCloseGuard sets (on) or clears one job's claim on the main window's
// close trap. The main window is guarded while any job holds a claim, and is
// unguarded only when the last claim is cleared (main.go WindowClosing hook).
func (s *ExportService) SetMainCloseGuard(jobID string, on bool) error {
	if s.mainTrap == nil {
		return errExportUnavailable
	}
	s.mainTrap.hold(jobID, on)
	return nil
}

// ConfirmMainClose lets the main window's next close through and closes it. The
// frontend has asked the user first, and cancels the export before it calls this.
func (s *ExportService) ConfirmMainClose() error {
	if s.mainTrap == nil || s.closeMain == nil {
		return errExportUnavailable
	}
	s.mainTrap.confirm()
	s.closeMain()
	return nil
}

// PublishExportJob stores the export window's latest job snapshot (exportrelay.go).
func (s *ExportService) PublishExportJob(snap ExportJobSnapshot) error {
	if s.relay == nil {
		return errExportUnavailable
	}
	s.relay.publish(snap)
	return nil
}

// ExportJob returns the latest published snapshot of jobID, or the zero snapshot.
func (s *ExportService) ExportJob(jobID string) (ExportJobSnapshot, error) {
	if s.relay == nil {
		return ExportJobSnapshot{}, errExportUnavailable
	}
	return s.relay.snapshot(jobID), nil
}

// RequestExportJobCancel asks the export window to cancel jobID.
func (s *ExportService) RequestExportJobCancel(jobID string) error {
	if s.relay == nil {
		return errExportUnavailable
	}
	s.relay.requestCancel(jobID)
	return nil
}

// ExportJobCancelRequested reports whether a cancel was asked for jobID.
func (s *ExportService) ExportJobCancelRequested(jobID string) (bool, error) {
	if s.relay == nil {
		return false, errExportUnavailable
	}
	return s.relay.cancelRequested(jobID), nil
}

// handleExportChunk serves POST /api/export/session/<id>/chunk?index=N with the
// raw chunk bytes as the body. p is the path after /api/export/session/. The
// handler only parses the request and maps errors to statuses; the session
// type checks order, size and state.
//
//	204 accepted · 400 bad index · 404 unknown session · 405 wrong method
//	409 out of order · 410 session closed · 413 chunk too large
//	503 export unavailable · 507 the disk is full
func handleExportChunk(mgr *exportsession.Manager, w http.ResponseWriter, r *http.Request, p string) {
	if mgr == nil {
		http.Error(w, errExportUnavailable.Error(), http.StatusServiceUnavailable)
		return
	}
	id, rem, ok := strings.Cut(p, "/")
	if !ok || rem != "chunk" || id == "" {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "export: chunk takes POST", http.StatusMethodNotAllowed)
		return
	}
	index, err := strconv.Atoi(r.URL.Query().Get("index"))
	if err != nil || index < 0 {
		http.Error(w, "export: index must be a non-negative integer", http.StatusBadRequest)
		return
	}
	limit := mgr.MaxChunkBytes()
	if r.ContentLength > int64(limit) {
		http.Error(w, exportsession.ErrChunkTooLarge.Error(), http.StatusRequestEntityTooLarge)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, int64(limit)))
	if err != nil {
		http.Error(w, exportsession.ErrChunkTooLarge.Error(), http.StatusRequestEntityTooLarge)
		return
	}
	if err := mgr.Append(id, index, body); err != nil {
		http.Error(w, err.Error(), exportChunkStatus(err))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// exportChunkStatus maps a session error to the chunk route's HTTP status.
func exportChunkStatus(err error) int {
	switch {
	case errors.Is(err, exportsession.ErrNotFound):
		return http.StatusNotFound
	case errors.Is(err, exportsession.ErrClosed):
		return http.StatusGone
	case errors.Is(err, exportsession.ErrOutOfOrder):
		return http.StatusConflict
	case errors.Is(err, exportsession.ErrChunkTooLarge):
		return http.StatusRequestEntityTooLarge
	case errors.Is(err, exportsession.ErrDiskFull):
		return http.StatusInsufficientStorage
	default:
		return http.StatusInternalServerError
	}
}
