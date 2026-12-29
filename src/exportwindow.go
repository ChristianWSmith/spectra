package main

// The export window: "Export video" runs in a second window of this app, so
// the serial export's main thread is not the one the visible replay plays on.
// The window loads the same replay view with the export request in its hash
// (frontend lib/replay/exportwindow.js), runs the unchanged export there, and
// closes itself when the job ends. This file is the Go half: it creates and
// closes the window, and it ends the export session when the window goes away
// under a running export (the session's temp file and budget token are
// released by exportsession.Manager.CancelJob).

import (
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/ChristianWSmith/spectra/internal/exportsession"
)

// exportWindowShown is the export window's visibility: true creates it shown,
// so the user sees the export running in a second window; false creates it
// hidden. Shown is the default. The hidden variant was measured once (n=1) in
// the spike and its export completed, but it has not been measured more.
const exportWindowShown = true

// eventExportWindowClosed is emitted (to every window) when the export window
// closes, for any reason. The main window's job ends with it if it has not
// already finished.
const eventExportWindowClosed = "spectra:export-window-closed"

// eventWindowCloseRequest is emitted (to every window; the payload's Target names
// the one that must act) when a window the close trap holds is asked to close.
// The frontend asks the user, then confirms the close (ExportService).
const eventWindowCloseRequest = "spectra:window-close-request"

// windowCloseRequest is the payload of eventWindowCloseRequest: "main", or
// "export" with the JobID of the export window that must confirm its close.
type windowCloseRequest struct {
	Target string `json:"target"`
	JobID  string `json:"jobId,omitempty"`
}

// eventExportWindowClosedPayload is the payload of eventExportWindowClosed: the
// job whose window closed, so only that job ends.
type eventExportWindowClosedPayload struct {
	JobID string `json:"jobId"`
}

// closeTrap holds a window's close while it is armed, and asks the frontend
// first. confirm lets the next close through. An armed trap refuses a close
// the user has not confirmed; a disarmed one lets every close through. A trap
// is also armed while any holder (hold) claims it, so the main window stays
// guarded until the last export that claimed it ends (a refcount by job).
type closeTrap struct {
	mu    sync.Mutex
	armed bool
	allow bool
	holds map[string]bool
}

func newCloseTrap(armed bool) *closeTrap { return &closeTrap{armed: armed} }

// hold sets (on) or clears one holder's claim on the trap. The trap is armed
// while at least one claim is held. A nil trap does nothing.
func (t *closeTrap) hold(key string, on bool) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if on {
		if t.holds == nil {
			t.holds = make(map[string]bool)
		}
		t.holds[key] = true
		return
	}
	delete(t.holds, key)
}

// confirm lets the next close through. A nil trap does nothing.
func (t *closeTrap) confirm() {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.allow = true
}

// mayClose reports whether a close may proceed now, and consumes a confirmation.
// A nil trap always allows.
func (t *closeTrap) mayClose() bool {
	if t == nil {
		return true
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if (!t.armed && len(t.holds) == 0) || t.allow {
		t.allow = false
		return true
	}
	return false
}

// exportWindowRoute is the only route the export window may open: a replay.
const exportWindowRoute = "#/replay/"

// The export window's fixed size in pixels: a small titled progress window.
// Kept at this size: the export's pixels were measured with the window this big.
const (
	exportWindowWidth  = 360
	exportWindowHeight = 120
)

var (
	errExportWindowOpen  = errors.New("export window: already open")
	errExportWindowJob   = errors.New("export window: no job")
	errExportWindowRoute = errors.New("export window: the route is not a replay route")
	errExportWindowHash  = errors.New("export window: the route has control bytes")
	errExportWindowMake  = errors.New("export window: could not be created")
)

// exportCanceller is the part of the export session manager the window host
// uses. *exportsession.Manager satisfies it.
type exportCanceller interface {
	CancelJob(jobID string) int
}

// exportWindowFactory creates the export window for jobID at url, with its own
// close trap, and reports its close through onClosed. It returns the function
// that closes the window. Production wraps the Wails window; tests pass a fake.
type exportWindowFactory func(url, jobID string, trap *closeTrap, onClosed func()) (closeWindow func(), err error)

// exportWindowRec is one export window of the host: its generation (so a stale
// close cannot clear a newer window), its own close trap, and the close function
// once the window exists.
type exportWindowRec struct {
	gen   uint64
	trap  *closeTrap
	close func()
}

// exportWindowHost owns the export windows: one per job, each with its own close
// trap, keyed by job id.
type exportWindowHost struct {
	create exportWindowFactory // nil: unavailable (no export manager)
	cancel exportCanceller     // nil: nothing to cancel
	emit   func(name string, data any)

	// readBusy reports whether a CS2 data read runs (main.go wires it). An
	// export reads the map pack, icons and sounds through the asset routes,
	// so it cannot start while the read swaps that data. nil = never.
	readBusy func() bool
	// sessions reports the live export sessions (the manager, nil in tests).
	// A live session is a running export even when its window is gone.
	sessions interface{ Busy() bool }

	mu      sync.Mutex
	gen     uint64                      // bumps on every Open
	windows map[string]*exportWindowRec // by job id; a window being created is present too
}

// exportReadRunningCode leads the message of a refusal because a CS2 data read
// runs. The frontend recognises the refusal by this code (exportjob.js), so it
// never falls back to a local export; the text after the code is what it shows.
const exportReadRunningCode = "export-read-running"

// errExportReadRunning is the refusal of an export start (Open or StartExport)
// while a CS2 data read runs.
var errExportReadRunning = errors.New(exportReadRunningCode + ": Counter-Strike 2 data is being read. Wait until it is done before you export a video")

// Busy reports whether a video export runs: an export window is open or being
// created, or an export session is live (ExportService.StartExport to Finish or
// Cancel). Either reads the map files through the asset routes.
func (h *exportWindowHost) Busy() bool {
	h.mu.Lock()
	open := len(h.windows) > 0
	h.mu.Unlock()
	return open || (h.sessions != nil && h.sessions.Busy())
}

// newExportWindowHost builds the host for app. A nil mgr (the export directory
// could not be created) makes every Open answer unavailable.
func newExportWindowHost(app *application.App, mgr *exportsession.Manager) *exportWindowHost {
	h := &exportWindowHost{windows: make(map[string]*exportWindowRec)}
	if mgr != nil {
		h.sessions = mgr
	}
	if app == nil {
		return h
	}
	h.emit = func(name string, data any) { app.Event.Emit(name, data) }
	if mgr != nil {
		h.cancel = mgr
		h.create = appExportWindowFactory(app)
	}
	return h
}

// Open creates the export window for jobID at the replay route hash (for
// example "#/replay/4?exportwin=1&req=..."). Each job has its own window, so
// Open refuses only a second window for the same job, and a route that is not a
// replay route. A creation failure is returned and leaves no window open, so the
// caller can fall back to the in-window export.
func (h *exportWindowHost) Open(hash, jobID string) error {
	if h.create == nil {
		return errExportUnavailable
	}
	if !strings.HasPrefix(hash, exportWindowRoute) {
		return errExportWindowRoute
	}
	url := initialURL(hash)
	if url == "/" {
		return errExportWindowHash
	}
	if jobID == "" {
		return errExportWindowJob
	}
	h.mu.Lock()
	if _, ok := h.windows[jobID]; ok {
		h.mu.Unlock()
		return errExportWindowOpen
	}
	h.gen++
	rec := &exportWindowRec{gen: h.gen, trap: newCloseTrap(true)}
	h.windows[jobID] = rec
	h.mu.Unlock()
	// Announce first, then check: the window is registered (Busy sees it), and
	// only then is the read checked. A read does the mirror image (it claims
	// the run, then checks Busy), so one of the two always sees the other.
	if h.readBusy != nil && h.readBusy() {
		h.mu.Lock()
		if h.windows[jobID] == rec {
			delete(h.windows, jobID)
		}
		h.mu.Unlock()
		return errExportReadRunning
	}

	closeWindow, err := h.create(url, jobID, rec.trap, func() { h.onClosed(jobID, rec.gen) })
	h.mu.Lock()
	defer h.mu.Unlock()
	if err != nil {
		if h.windows[jobID] == rec {
			delete(h.windows, jobID)
		}
		return fmt.Errorf("%w: %w", errExportWindowMake, err)
	}
	if h.windows[jobID] == rec {
		rec.close = closeWindow
	}
	return nil
}

// Close closes the export window of jobID if one is open. It is idempotent: the
// close hook (onClosed) does the bookkeeping. The close is confirmed, so the
// trap lets it through: the frontend has already asked the user (or the job is
// over).
func (h *exportWindowHost) Close(jobID string) error {
	h.mu.Lock()
	rec := h.windows[jobID]
	var fn func()
	if rec != nil {
		fn = rec.close
	}
	h.mu.Unlock()
	// The close function stays on the record: a close that did not close (its
	// queued work has not run yet) is asked again by the next Close, and the
	// close hook (onClosed) removes the record once the window has closed.
	if fn != nil {
		rec.trap.confirm()
		fn()
	}
	return nil
}

// CloseAll closes every open export window. The main window's quit uses it: the
// framework quits on the last window's close, so the export windows go too.
func (h *exportWindowHost) CloseAll() error {
	h.mu.Lock()
	ids := make([]string, 0, len(h.windows))
	for id := range h.windows {
		ids = append(ids, id)
	}
	h.mu.Unlock()
	for _, id := range ids {
		_ = h.Close(id)
	}
	return nil
}

// onClosed runs when the export window of jobID, generation gen, closes, however
// it closes: the user, the job's own close, or the main window quitting. The job's
// running export ends here (CancelJob: temp files removed, tokens released, and no
// later session for the job), and the frontend hears the close with the job id.
func (h *exportWindowHost) onClosed(jobID string, gen uint64) {
	h.mu.Lock()
	if rec := h.windows[jobID]; rec != nil && rec.gen == gen {
		delete(h.windows, jobID)
	}
	h.mu.Unlock()
	if h.cancel != nil {
		h.cancel.CancelJob(jobID)
	}
	if h.emit != nil {
		h.emit(eventExportWindowClosed, eventExportWindowClosedPayload{JobID: jobID})
	}
}

// appExportWindowFactory is the production factory: a Wails window, created on
// the UI thread, with no quit gate (the main window's close hook is the only
// one that asks the gate; closing this window must not run the quit path). A
// close the window's trap holds is refused and the frontend is asked, with the
// job id, so only that job's window asks the user; it then confirms the close.
func appExportWindowFactory(app *application.App) exportWindowFactory {
	return func(url, jobID string, trap *closeTrap, onClosed func()) (func(), error) {
		var (
			w      *application.WebviewWindow
			makErr error
		)
		application.InvokeSync(func() {
			defer func() {
				if r := recover(); r != nil {
					makErr = fmt.Errorf("%v", r)
				}
			}()
			// A small, fixed-size, titled window: the user sees only the export
			// progress and Cancel (App.svelte). The replay stays loaded behind it.
			w = app.Window.NewWithOptions(application.WebviewWindowOptions{
				Title:         windowTitle + " (export)",
				Width:         exportWindowWidth,
				Height:        exportWindowHeight,
				MinWidth:      exportWindowWidth,
				MinHeight:     exportWindowHeight,
				MaxWidth:      exportWindowWidth,
				MaxHeight:     exportWindowHeight,
				DisableResize: true,
				URL:           url,
				Hidden:        !exportWindowShown,
			})
			w.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
				if !trap.mayClose() {
					e.Cancel()
					app.Event.Emit(eventWindowCloseRequest, windowCloseRequest{Target: "export", JobID: jobID})
					return
				}
				onClosed()
			})
		})
		if makErr != nil {
			return nil, makErr
		}
		if w == nil {
			return nil, errors.New("no window returned")
		}
		return func() { application.InvokeAsync(w.Close) }, nil
	}
}
