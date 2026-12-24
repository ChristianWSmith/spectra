package main

// The export window: "Export video" runs in a second window of this app, so
// the serial export's main thread is not the one the visible replay plays on.
// The window loads the same replay view with the export request in its hash
// (frontend lib/replay/exportwindow.js), runs the unchanged export there, and
// closes itself when the job ends. This file is the Go half: it creates and
// closes the window, and it ends the export session when the window goes away
// under a running export (the session's temp file and budget token are
// released by exportsession.Manager.CancelLive).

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

// windowCloseRequest is the payload of eventWindowCloseRequest: "main" or "export".
type windowCloseRequest struct {
	Target string `json:"target"`
}

// closeTrap holds a window's close while it is armed, and asks the frontend
// first. confirm lets the next close through. An armed trap refuses a close
// the user has not confirmed; a disarmed one lets every close through.
type closeTrap struct {
	mu    sync.Mutex
	armed bool
	allow bool
}

func newCloseTrap(armed bool) *closeTrap { return &closeTrap{armed: armed} }

// arm turns the trap on or off. A nil trap does nothing.
func (t *closeTrap) arm(on bool) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.armed = on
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
	if !t.armed || t.allow {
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
	errExportWindowRoute = errors.New("export window: the route is not a replay route")
	errExportWindowHash  = errors.New("export window: the route has control bytes")
	errExportWindowMake  = errors.New("export window: could not be created")
)

// exportCanceller is the part of the export session manager the window host
// uses. *exportsession.Manager satisfies it.
type exportCanceller interface {
	CancelLive() bool
}

// exportWindowFactory creates the export window at url and reports its close
// through onClosed. It returns the function that closes the window. Production
// wraps the Wails window; tests pass a fake.
type exportWindowFactory func(url string, onClosed func()) (closeWindow func(), err error)

// exportWindowHost owns the one export window of the process.
type exportWindowHost struct {
	create exportWindowFactory // nil: unavailable (no export manager)
	cancel exportCanceller     // nil: nothing to cancel
	emit   func(name string, data any)

	trap  *closeTrap // holds the export window's close until the frontend confirms
	mu    sync.Mutex
	gen   uint64 // bumps on every Open, so a stale close cannot clear a newer window
	open  bool   // a window is open or being created
	close func() // closes the open window; nil until created
}

// newExportWindowHost builds the host for app. A nil mgr (the export directory
// could not be created) makes every Open answer unavailable.
func newExportWindowHost(app *application.App, mgr *exportsession.Manager) *exportWindowHost {
	h := &exportWindowHost{}
	if app == nil {
		return h
	}
	h.emit = func(name string, data any) { app.Event.Emit(name, data) }
	if mgr != nil {
		h.cancel = mgr
		h.trap = newCloseTrap(true)
		h.create = appExportWindowFactory(app, h.trap, func() {
			h.emit(eventWindowCloseRequest, windowCloseRequest{Target: "export"})
		})
	}
	return h
}

// Open creates the export window at the replay route hash (for example
// "#/replay/4?exportwin=1&req=..."). It refuses while another export window is
// open, and a route that is not a replay route. A creation failure is returned
// and leaves no window open, so the caller can fall back to the in-window export.
func (h *exportWindowHost) Open(hash string) error {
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
	h.mu.Lock()
	if h.open {
		h.mu.Unlock()
		return errExportWindowOpen
	}
	h.open = true
	h.gen++
	gen := h.gen
	h.mu.Unlock()

	closeWindow, err := h.create(url, func() { h.onClosed(gen) })
	h.mu.Lock()
	defer h.mu.Unlock()
	if err != nil {
		if h.gen == gen {
			h.open = false
		}
		return fmt.Errorf("%w: %w", errExportWindowMake, err)
	}
	if h.gen == gen && h.open {
		h.close = closeWindow
	}
	return nil
}

// Close closes the export window if one is open. It is idempotent: the close
// hook (onClosed) does the bookkeeping, so Close only asks the window to go. The
// close is confirmed, so the trap lets it through: the frontend has already
// asked the user (or the job is over), and the main window's close relies on it.
func (h *exportWindowHost) Close() error {
	h.mu.Lock()
	fn := h.close
	h.close = nil
	h.mu.Unlock()
	if fn != nil {
		h.trap.confirm()
		fn()
	}
	return nil
}

// onClosed runs when the export window of generation gen closes, however it
// closes: the user, the job's own close, or the main window quitting. A running
// export ends here (CancelLive: temp file removed, token released), and the
// frontend hears the close.
func (h *exportWindowHost) onClosed(gen uint64) {
	h.mu.Lock()
	if h.gen == gen {
		h.open = false
		h.close = nil
	}
	h.mu.Unlock()
	if h.cancel != nil {
		h.cancel.CancelLive()
	}
	if h.emit != nil {
		h.emit(eventExportWindowClosed, nil)
	}
}

// appExportWindowFactory is the production factory: a Wails window, created on
// the UI thread, with no quit gate (the main window's close hook is the only
// one that asks the gate; closing this window must not run the quit path). A
// close the trap holds is refused and askClose is called instead; the frontend
// then asks the user and confirms the close.
func appExportWindowFactory(app *application.App, trap *closeTrap, askClose func()) exportWindowFactory {
	return func(url string, onClosed func()) (func(), error) {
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
					askClose()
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
