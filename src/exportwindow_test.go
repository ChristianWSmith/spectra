package main

import (
	"errors"
	"strings"
	"sync"
	"testing"
)

// fakeCanceller counts CancelJob calls and records the job each one named.
type fakeCanceller struct {
	mu    sync.Mutex
	calls int
	jobs  []string
}

func (f *fakeCanceller) CancelJob(jobID string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	f.jobs = append(f.jobs, jobID)
	return 1
}

func (f *fakeCanceller) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

func (f *fakeCanceller) jobList() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.jobs...)
}

// fakeEvents records every emitted event name.
type fakeEvents struct {
	mu    sync.Mutex
	names []string
}

func (f *fakeEvents) emit(name string, _ any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.names = append(f.names, name)
}

func (f *fakeEvents) list() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.names...)
}

// fakeFactory stands in for the Wails window. Each create call records its
// url and the onClosed hook; closing the returned handle counts the close.
type fakeFactory struct {
	mu       sync.Mutex
	err      error
	urls     []string
	jobs     []string
	traps    []*closeTrap
	hooks    []func()
	closes   int
	failNext bool
}

func (f *fakeFactory) create(url, jobID string, trap *closeTrap, onClosed func()) (func(), error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failNext {
		f.failNext = false
		return nil, f.err
	}
	f.urls = append(f.urls, url)
	f.jobs = append(f.jobs, jobID)
	f.traps = append(f.traps, trap)
	f.hooks = append(f.hooks, onClosed)
	// Closing the window fires its close hook, as the Wails WindowClosing hook does.
	return func() {
		f.mu.Lock()
		f.closes++
		f.mu.Unlock()
		onClosed()
	}, nil
}

func (f *fakeFactory) created() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.urls)
}

func newTestWindowHost(f *fakeFactory, c exportCanceller, ev *fakeEvents) *exportWindowHost {
	h := &exportWindowHost{cancel: c, emit: ev.emit, windows: make(map[string]*exportWindowRec)}
	if f != nil {
		h.create = f.create
	}
	return h
}

const testReplayHash = "#/replay/4?exportwin=1&req=%7B%7D"

func TestExportWindowOpenCreatesOneReplayWindow(t *testing.T) {
	f := &fakeFactory{}
	h := newTestWindowHost(f, &fakeCanceller{}, &fakeEvents{})
	if err := h.Open(testReplayHash, "job-1"); err != nil {
		t.Fatalf("Open: %v", err)
	}
	if f.created() != 1 {
		t.Fatalf("created = %d, want 1", f.created())
	}
	if want := "/" + testReplayHash; f.urls[0] != want {
		t.Fatalf("url = %q, want %q", f.urls[0], want)
	}
}

// Each job has its own window: a second job opens while the first is open, and
// a second window for the same job is refused. Must-fail: a single-window host
// refuses the second job here.
func TestExportWindowOpensOneWindowPerJob(t *testing.T) {
	f := &fakeFactory{}
	h := newTestWindowHost(f, &fakeCanceller{}, &fakeEvents{})
	if err := h.Open(testReplayHash, "job-1"); err != nil {
		t.Fatalf("job-1 Open: %v", err)
	}
	if err := h.Open(testReplayHash, "job-2"); err != nil {
		t.Fatalf("job-2 Open while job-1 is open: %v", err)
	}
	if f.created() != 2 {
		t.Fatalf("created = %d, want 2", f.created())
	}
	if f.traps[0] == f.traps[1] {
		t.Fatal("two windows share one close trap; each window needs its own")
	}
	if err := h.Open(testReplayHash, "job-1"); !errors.Is(err, errExportWindowOpen) {
		t.Fatalf("second window for job-1 err = %v, want errExportWindowOpen", err)
	}
	if err := h.Open(testReplayHash, ""); !errors.Is(err, errExportWindowJob) {
		t.Fatalf("Open with no job err = %v, want errExportWindowJob", err)
	}
}

func TestExportWindowOpenRefusesNonReplayRoute(t *testing.T) {
	f := &fakeFactory{}
	h := newTestWindowHost(f, &fakeCanceller{}, &fakeEvents{})
	for _, hash := range []string{"", "#/library", "/#/replay/4", "https://example.com/#/replay/4"} {
		if err := h.Open(hash, "job-1"); !errors.Is(err, errExportWindowRoute) {
			t.Fatalf("Open(%q) err = %v, want errExportWindowRoute", hash, err)
		}
	}
	if f.created() != 0 {
		t.Fatalf("a refused route created a window")
	}
}

func TestExportWindowOpenRefusesControlBytes(t *testing.T) {
	f := &fakeFactory{}
	h := newTestWindowHost(f, &fakeCanceller{}, &fakeEvents{})
	if err := h.Open("#/replay/4?req=a\nb", "job-1"); !errors.Is(err, errExportWindowHash) {
		t.Fatalf("Open with newline err = %v, want errExportWindowHash", err)
	}
	if f.created() != 0 {
		t.Fatalf("a bad hash created a window")
	}
}

func TestExportWindowOpenUnavailableWithoutManager(t *testing.T) {
	h := newTestWindowHost(nil, nil, &fakeEvents{})
	if err := h.Open(testReplayHash, "job-1"); !errors.Is(err, errExportUnavailable) {
		t.Fatalf("Open with no manager err = %v, want errExportUnavailable", err)
	}
}

// A creation failure is the fallback case: the caller gets the error, no window
// is open, and a later Open is allowed again.
func TestExportWindowCreateFailureLeavesNoWindow(t *testing.T) {
	boom := errors.New("no display")
	f := &fakeFactory{err: boom, failNext: true}
	h := newTestWindowHost(f, &fakeCanceller{}, &fakeEvents{})
	err := h.Open(testReplayHash, "job-1")
	if !errors.Is(err, boom) || !errors.Is(err, errExportWindowMake) {
		t.Fatalf("Open err = %v, want the creation error wrapped as errExportWindowMake", err)
	}
	if err := h.Open(testReplayHash, "job-1"); err != nil {
		t.Fatalf("Open after a failed create: %v", err)
	}
	if f.created() != 1 {
		t.Fatalf("created = %d, want 1 after the retry", f.created())
	}
}

func TestExportWindowCloseClosesOnceAndIsIdempotent(t *testing.T) {
	f := &fakeFactory{}
	h := newTestWindowHost(f, &fakeCanceller{}, &fakeEvents{})
	if err := h.Open(testReplayHash, "job-1"); err != nil {
		t.Fatalf("Open: %v", err)
	}
	if err := h.Close("job-1"); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if err := h.Close("job-1"); err != nil {
		t.Fatalf("second Close: %v", err)
	}
	if f.closes != 1 {
		t.Fatalf("window closed %d times, want 1", f.closes)
	}
}

// A window closing on its own (the user, or the job's self-close) cancels the
// session, tells the frontend, and frees the slot for the next export.
func TestExportWindowClosedByItselfCancelsAndFreesSlot(t *testing.T) {
	f := &fakeFactory{}
	c := &fakeCanceller{}
	ev := &fakeEvents{}
	h := newTestWindowHost(f, c, ev)
	if err := h.Open(testReplayHash, "job-1"); err != nil {
		t.Fatalf("Open: %v", err)
	}
	f.hooks[0]() // the window's WindowClosing hook
	if c.count() != 1 || c.jobList()[0] != "job-1" {
		t.Fatalf("CancelJob calls = %v, want [job-1]", c.jobList())
	}
	if got := ev.list(); len(got) != 1 || got[0] != eventExportWindowClosed {
		t.Fatalf("events = %v, want [%s]", got, eventExportWindowClosed)
	}
	if err := h.Open(testReplayHash, "job-1"); err != nil {
		t.Fatalf("Open after the window closed: %v", err)
	}
}

// A stale close (an older window's hook firing after a newer window for the
// same job opened) must not free the slot of the newer window.
func TestExportWindowStaleCloseDoesNotFreeNewerWindow(t *testing.T) {
	f := &fakeFactory{}
	h := newTestWindowHost(f, &fakeCanceller{}, &fakeEvents{})
	if err := h.Open(testReplayHash, "job-1"); err != nil {
		t.Fatalf("Open 1: %v", err)
	}
	stale := f.hooks[0]
	if err := h.Close("job-1"); err != nil { // fires the first window's hook: the slot is free
		t.Fatalf("Close: %v", err)
	}
	if err := h.Open(testReplayHash, "job-1"); err != nil {
		t.Fatalf("Open 2: %v", err)
	}
	stale() // a late duplicate of the first window's hook
	if err := h.Open(testReplayHash, "job-1"); !errors.Is(err, errExportWindowOpen) {
		t.Fatalf("Open while the newer window lives: err = %v, want errExportWindowOpen", err)
	}
}

// Closing one job's window cancels only that job, and CloseAll closes every
// open window.
func TestExportWindowCloseIsPerJob(t *testing.T) {
	f := &fakeFactory{}
	c := &fakeCanceller{}
	h := newTestWindowHost(f, c, &fakeEvents{})
	for _, id := range []string{"job-1", "job-2"} {
		if err := h.Open(testReplayHash, id); err != nil {
			t.Fatalf("Open %s: %v", id, err)
		}
	}
	if err := h.Close("job-1"); err != nil {
		t.Fatalf("Close job-1: %v", err)
	}
	if f.closes != 1 {
		t.Fatalf("closes after Close(job-1) = %d, want 1", f.closes)
	}
	// Closing the window fires its close hook, which cancels job-1 only.
	if got := c.jobList(); len(got) != 1 || got[0] != "job-1" {
		t.Fatalf("CancelJob calls = %v, want [job-1]", got)
	}
	if err := h.CloseAll(); err != nil {
		t.Fatalf("CloseAll: %v", err)
	}
	if f.closes != 2 {
		t.Fatalf("closes after CloseAll = %d, want 2", f.closes)
	}
}

// The main window's trap is armed while any job holds a claim, and is released
// only when the last claim is cleared (a refcount by job).
func TestCloseTrapHoldIsRefcountedByJob(t *testing.T) {
	tr := newCloseTrap(false)
	tr.hold("job-1", true)
	tr.hold("job-2", true)
	tr.hold("job-1", false)
	if tr.mayClose() {
		t.Fatal("the trap must stay armed while job-2 holds a claim")
	}
	tr.hold("job-2", false)
	if !tr.mayClose() {
		t.Fatal("the trap must release after the last claim is cleared")
	}
	var none *closeTrap
	none.hold("job-1", true)
}

// The service surface: a service with no host answers unavailable, and the
// host's Open/Close reach the window through the service.
func TestExportServiceWindowMethods(t *testing.T) {
	var none ExportService
	if err := none.OpenExportWindow(testReplayHash, "job-1"); !errors.Is(err, errExportUnavailable) {
		t.Fatalf("OpenExportWindow with no host err = %v", err)
	}
	if err := none.CloseExportWindow("job-1"); !errors.Is(err, errExportUnavailable) {
		t.Fatalf("CloseExportWindow with no host err = %v", err)
	}
	f := &fakeFactory{}
	svc := &ExportService{win: newTestWindowHost(f, &fakeCanceller{}, &fakeEvents{})}
	if err := svc.OpenExportWindow(testReplayHash, "job-1"); err != nil {
		t.Fatalf("OpenExportWindow: %v", err)
	}
	if !strings.HasPrefix(f.urls[0], "/#/replay/") {
		t.Fatalf("url = %q", f.urls[0])
	}
	if err := svc.CloseExportWindow("job-1"); err != nil {
		t.Fatalf("CloseExportWindow: %v", err)
	}
	if f.closes != 1 {
		t.Fatalf("closes = %d, want 1", f.closes)
	}
}

// The main window's guard, set through the service, stays armed while any job
// holds a claim and releases only when the last job's claim is cleared.
func TestExportServiceMainGuardIsRefcountedByJob(t *testing.T) {
	var none ExportService
	if err := none.SetMainCloseGuard("job-1", true); !errors.Is(err, errExportUnavailable) {
		t.Fatalf("SetMainCloseGuard with no trap err = %v", err)
	}
	tr := newCloseTrap(false)
	svc := &ExportService{mainTrap: tr}
	if err := svc.SetMainCloseGuard("job-1", true); err != nil {
		t.Fatalf("guard job-1 on: %v", err)
	}
	if err := svc.SetMainCloseGuard("job-2", true); err != nil {
		t.Fatalf("guard job-2 on: %v", err)
	}
	if err := svc.SetMainCloseGuard("job-1", false); err != nil {
		t.Fatalf("guard job-1 off: %v", err)
	}
	if tr.mayClose() {
		t.Fatal("main guard released while job-2 still holds a claim")
	}
	if err := svc.SetMainCloseGuard("job-2", false); err != nil {
		t.Fatalf("guard job-2 off: %v", err)
	}
	if !tr.mayClose() {
		t.Fatal("main guard still armed after the last job's claim ended")
	}
}

// The export window is a small, fixed-size, titled window (360 by 120 px). The
// window options are built from these constants (appExportWindowFactory).
func TestExportWindowIsSmallFixedSize(t *testing.T) {
	if exportWindowWidth != 360 || exportWindowHeight != 120 {
		t.Fatalf("export window size = %dx%d, want 360x120", exportWindowWidth, exportWindowHeight)
	}
}

// The close trap holds an armed window's close until it is confirmed, lets a
// confirmed close through once, and lets every close through when disarmed.
func TestCloseTrapHoldsUntilConfirmed(t *testing.T) {
	tr := newCloseTrap(false)
	if !tr.mayClose() {
		t.Fatal("a disarmed trap must allow the close")
	}
	tr.hold("job", true)
	if tr.mayClose() {
		t.Fatal("an armed trap must hold an unconfirmed close")
	}
	tr.confirm()
	if !tr.mayClose() {
		t.Fatal("a confirmed close must pass")
	}
	if tr.mayClose() {
		t.Fatal("a confirmation is consumed by the close it lets through")
	}
	tr.hold("job", false)
	if !tr.mayClose() {
		t.Fatal("disarming must release the hold")
	}
	var none *closeTrap
	none.hold("job", true)
	none.confirm()
	if !none.mayClose() {
		t.Fatal("a nil trap must allow every close")
	}
}

// Close (the window's own close) is confirmed,
// so it reaches the window through an armed trap.
func TestExportWindowCloseReachesArmedTrap(t *testing.T) {
	f := &fakeFactory{}
	h := newTestWindowHost(f, &fakeCanceller{}, &fakeEvents{})
	if err := h.Open(testReplayHash, "job-1"); err != nil {
		t.Fatalf("Open: %v", err)
	}
	if err := h.Close("job-1"); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if !f.traps[0].mayClose() {
		t.Fatal("Close must confirm the close, so an armed trap lets it through")
	}
}

// A close the window did not take (its queued work has not run yet) is asked
// again by the next Close: the close function stays on the record until the
// window's close hook removes it. Before, the first Close took it away and the
// retry did nothing, so a window whose close was missed could never be closed.
func TestExportWindowCloseIsRetriedAfterAMissedClose(t *testing.T) {
	asked := 0
	h := &exportWindowHost{
		cancel:  &fakeCanceller{},
		emit:    (&fakeEvents{}).emit,
		windows: make(map[string]*exportWindowRec),
		create: func(url, jobID string, trap *closeTrap, onClosed func()) (func(), error) {
			return func() { asked++ }, nil // a close that does nothing yet
		},
	}
	if err := h.Open(testReplayHash, "job-1"); err != nil {
		t.Fatalf("Open: %v", err)
	}
	if err := h.Close("job-1"); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if err := h.Close("job-1"); err != nil {
		t.Fatalf("second Close: %v", err)
	}
	if asked != 2 {
		t.Fatalf("the window was asked to close %d times, want 2 (a missed close must be retried)", asked)
	}
}
