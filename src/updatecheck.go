package main

import (
	"context"
	"log/slog"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/updater"
)

// updateStateEvent carries an UpdateState snapshot to the update dialog.
// The dialog also asks for the snapshot on mount (GetUpdateState): the
// launch check can finish before the webview is listening.
const updateStateEvent = "spectra:update-state"

// Phases of UpdateState. A launch check that finds nothing never leaves
// idle, so the dialog never opens for it.
const (
	updatePhaseIdle        = "idle"
	updatePhaseChecking    = "checking"
	updatePhaseUpToDate    = "upToDate"
	updatePhaseAvailable   = "available"
	updatePhaseDownloading = "downloading"
	updatePhaseVerifying   = "verifying"
	updatePhaseInstalling  = "installing"
	updatePhaseReady       = "ready"
	updatePhaseError       = "error"
	updatePhaseDev         = "dev"
)

// UpdateState is the update dialog's whole model. The frontend renders it
// and derives nothing from the framework's own events.
type UpdateState struct {
	Phase   string  `json:"phase"`
	Current string  `json:"current"`
	Version string  `json:"version,omitempty"`
	Notes   string  `json:"notes,omitempty"`
	Written int64   `json:"written,omitempty"`
	Total   int64   `json:"total,omitempty"`
	Rate    float64 `json:"rate,omitempty"`
	Error   string  `json:"error,omitempty"`
	// Parser is the demoinfocs lookup; only a manual check sets it.
	Parser *ParserNotice `json:"parser,omitempty"`
	// Seq counts the manual checks. A new check is a new state even when its
	// phase repeats, so the dialog reopens for it after it was dismissed.
	Seq uint64 `json:"seq"`
}

// updateBackend is the slice of the framework updater the flow drives.
// *updater.Updater satisfies it; tests substitute a fake.
type updateBackend interface {
	Check(ctx context.Context) (*updater.Release, error)
	DownloadAndInstall(ctx context.Context) error
	Restart(ctx context.Context) error
	SkipVersion(v string)
}

// updateFlow runs the in-app update dialog's state machine. The framework
// updater is headless (updater.WindowNone), so nothing here opens a window.
// busy admits one check or install at a time; cancel is non-nil while a
// download runs.
type updateFlow struct {
	backend updateBackend
	emit    func(name string, data any)
	current string

	mu      sync.Mutex
	state   UpdateState
	busy    bool
	pending *updater.Release
	cancel  context.CancelFunc
	seq     uint64

	// parserLister looks up demoinfocs versions (a fake in tests).
	parserLister moduleLister
}

// proxyBaseURL is the Go module proxy the parser lookup queries.
const proxyBaseURL = "https://proxy.golang.org"

// newUpdateFlow wires the flow to the app's updater and event bus. The
// framework's progress and phase events come back to Go through the bus.
func newUpdateFlow(app *application.App, current string) *updateFlow {
	f := &updateFlow{
		backend:      app.Updater,
		emit:         func(name string, data any) { app.Event.Emit(name, data) },
		current:      current,
		state:        UpdateState{Phase: updatePhaseIdle, Current: current},
		parserLister: newProxyLister(proxyBaseURL).list,
	}
	app.Event.On(updater.EventDownloadProgress, func(ev *application.CustomEvent) {
		if p, ok := ev.Data.(updater.Progress); ok {
			f.onProgress(p)
		}
	})
	app.Event.On(updater.EventVerifying, func(*application.CustomEvent) {
		f.onPhase(updatePhaseDownloading, updatePhaseVerifying)
	})
	app.Event.On(updater.EventInstalling, func(*application.CustomEvent) {
		f.onPhase(updatePhaseVerifying, updatePhaseInstalling)
	})
	return f
}

func (f *updateFlow) snapshot() UpdateState {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.state
}

// publish stores st and tells the dialog. Emit runs outside the lock.
func (f *updateFlow) publish(st UpdateState) {
	f.mu.Lock()
	st.Seq = f.seq
	f.state = st
	f.mu.Unlock()
	f.emit(updateStateEvent, st)
}

// acquire claims the flow for one check or install; false when one is
// already running.
func (f *updateFlow) acquire() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.busy {
		return false
	}
	f.busy = true
	return true
}

func (f *updateFlow) release() {
	f.mu.Lock()
	f.busy = false
	f.mu.Unlock()
}

// launchCheck is the silent startup check: only a found release reaches the
// dialog. Failures and "up to date" are logged and dropped.
func (f *updateFlow) launchCheck() {
	f.check(false)
}

// checkNow is Settings → Check for Updates. A dev build reports itself
// without touching the network: "dev" compares older than every release,
// so the framework would offer (and could install) the latest one.
func (f *updateFlow) checkNow() {
	f.mu.Lock()
	f.seq++
	f.mu.Unlock()
	if !shouldCheckUpdate(f.current) {
		f.publish(UpdateState{Phase: updatePhaseDev, Current: f.current})
		return
	}
	f.check(true)
	f.checkParser()
}

func (f *updateFlow) check(manual bool) {
	if !f.acquire() {
		return
	}
	defer f.release()
	if manual {
		// A manual check must show a version the user skipped earlier, so the
		// framework's skip is lifted for this check.
		f.backend.SkipVersion("")
		f.publish(UpdateState{Phase: updatePhaseChecking, Current: f.current})
	}
	f.mu.Lock()
	f.pending = nil
	f.mu.Unlock()
	rel, err := f.backend.Check(context.Background())
	if err != nil {
		slog.Info("update check failed", "error", err)
		if manual {
			f.publish(UpdateState{Phase: updatePhaseError, Current: f.current, Error: err.Error()})
		}
		return
	}
	if rel == nil {
		if manual {
			f.publish(UpdateState{Phase: updatePhaseUpToDate, Current: f.current})
		}
		return
	}
	f.mu.Lock()
	f.pending = rel
	f.mu.Unlock()
	f.publish(UpdateState{Phase: updatePhaseAvailable, Current: f.current, Version: rel.Version, Notes: rel.Notes})
}

// install downloads, verifies and stages the pending release. It is allowed
// from available, and from error once a release is pending (a failed
// install can be retried without checking again).
func (f *updateFlow) install() {
	f.mu.Lock()
	ok := !f.busy && f.pending != nil && (f.state.Phase == updatePhaseAvailable || f.state.Phase == updatePhaseError)
	if !ok {
		f.mu.Unlock()
		return
	}
	f.busy = true
	ctx, cancel := context.WithCancel(context.Background())
	f.cancel = cancel
	st := f.state
	st.Phase = updatePhaseDownloading
	st.Error = ""
	st.Written, st.Total, st.Rate = 0, 0, 0
	f.mu.Unlock()
	f.publish(st)

	go f.runInstall(ctx, cancel)
}

func (f *updateFlow) runInstall(ctx context.Context, cancel context.CancelFunc) {
	err := f.backend.DownloadAndInstall(ctx)
	cancelled := ctx.Err() != nil
	cancel()

	f.mu.Lock()
	f.cancel = nil
	f.busy = false
	st := f.state
	st.Written, st.Total, st.Rate = 0, 0, 0
	switch {
	case err == nil:
		st.Phase = updatePhaseReady
	case cancelled:
		// The user cancelled: not a failure, the release stays available.
		st.Phase = updatePhaseAvailable
	default:
		slog.Info("update install failed", "error", err)
		st.Phase = updatePhaseError
		st.Error = err.Error()
	}
	f.mu.Unlock()
	f.publish(st)
}

func (f *updateFlow) onProgress(p updater.Progress) {
	f.mu.Lock()
	if f.state.Phase != updatePhaseDownloading {
		f.mu.Unlock()
		return
	}
	st := f.state
	st.Written, st.Total, st.Rate = p.Written, p.Total, p.Rate
	f.state = st
	f.mu.Unlock()
	f.emit(updateStateEvent, st)
}

// onPhase moves the dialog from one install step to the next when the
// framework reports it; a phase the flow is not in is ignored.
func (f *updateFlow) onPhase(from, to string) {
	f.mu.Lock()
	if f.state.Phase != from {
		f.mu.Unlock()
		return
	}
	st := f.state
	st.Phase = to
	f.state = st
	f.mu.Unlock()
	f.emit(updateStateEvent, st)
}

// cancelInstall aborts a running download. runInstall reports the result.
func (f *updateFlow) cancelInstall() {
	f.mu.Lock()
	cancel := f.cancel
	f.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// restart swaps the staged release in and relaunches. The framework quits
// the app on success, so the error path is the only one that publishes.
func (f *updateFlow) restart() {
	if f.snapshot().Phase != updatePhaseReady {
		return
	}
	go func() {
		if err := f.backend.Restart(context.Background()); err != nil {
			slog.Info("update restart failed", "error", err)
			st := f.snapshot()
			st.Phase = updatePhaseError
			st.Error = err.Error()
			f.publish(st)
		}
	}()
}

// skip records the pending version as skipped and closes the dialog. The
// framework keeps the skip in memory, so the next launch offers it again.
func (f *updateFlow) skip() {
	f.mu.Lock()
	rel := f.pending
	ok := !f.busy && rel != nil && f.state.Phase == updatePhaseAvailable
	f.mu.Unlock()
	if !ok {
		return
	}
	f.backend.SkipVersion(rel.Version)
	f.publish(UpdateState{Phase: updatePhaseIdle, Current: f.current})
}
