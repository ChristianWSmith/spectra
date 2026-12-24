package main

import (
	"errors"
	"strings"
	"sync"
	"testing"
)

// fakeCanceller counts CancelLive calls and reports each as a cancel.
type fakeCanceller struct {
	mu    sync.Mutex
	calls int
}

func (f *fakeCanceller) CancelLive() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	return true
}

func (f *fakeCanceller) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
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
	hooks    []func()
	closes   int
	failNext bool
}

func (f *fakeFactory) create(url string, onClosed func()) (func(), error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failNext {
		f.failNext = false
		return nil, f.err
	}
	f.urls = append(f.urls, url)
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
	h := &exportWindowHost{cancel: c, emit: ev.emit}
	if f != nil {
		h.create = f.create
	}
	return h
}

const testReplayHash = "#/replay/4?exportwin=1&req=%7B%7D"

func TestExportWindowOpenCreatesOneReplayWindow(t *testing.T) {
	f := &fakeFactory{}
	h := newTestWindowHost(f, &fakeCanceller{}, &fakeEvents{})
	if err := h.Open(testReplayHash); err != nil {
		t.Fatalf("Open: %v", err)
	}
	if f.created() != 1 {
		t.Fatalf("created = %d, want 1", f.created())
	}
	if want := "/" + testReplayHash; f.urls[0] != want {
		t.Fatalf("url = %q, want %q", f.urls[0], want)
	}
}

func TestExportWindowOpenRefusesSecondWhileOpen(t *testing.T) {
	f := &fakeFactory{}
	h := newTestWindowHost(f, &fakeCanceller{}, &fakeEvents{})
	if err := h.Open(testReplayHash); err != nil {
		t.Fatalf("first Open: %v", err)
	}
	if err := h.Open(testReplayHash); !errors.Is(err, errExportWindowOpen) {
		t.Fatalf("second Open err = %v, want errExportWindowOpen", err)
	}
	if f.created() != 1 {
		t.Fatalf("second Open created a window: created = %d", f.created())
	}
}

func TestExportWindowOpenRefusesNonReplayRoute(t *testing.T) {
	f := &fakeFactory{}
	h := newTestWindowHost(f, &fakeCanceller{}, &fakeEvents{})
	for _, hash := range []string{"", "#/library", "/#/replay/4", "https://example.com/#/replay/4"} {
		if err := h.Open(hash); !errors.Is(err, errExportWindowRoute) {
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
	if err := h.Open("#/replay/4?req=a\nb"); !errors.Is(err, errExportWindowHash) {
		t.Fatalf("Open with newline err = %v, want errExportWindowHash", err)
	}
	if f.created() != 0 {
		t.Fatalf("a bad hash created a window")
	}
}

func TestExportWindowOpenUnavailableWithoutManager(t *testing.T) {
	h := newTestWindowHost(nil, nil, &fakeEvents{})
	if err := h.Open(testReplayHash); !errors.Is(err, errExportUnavailable) {
		t.Fatalf("Open with no manager err = %v, want errExportUnavailable", err)
	}
}

// A creation failure is the fallback case: the caller gets the error, no window
// is open, and a later Open is allowed again.
func TestExportWindowCreateFailureLeavesNoWindow(t *testing.T) {
	boom := errors.New("no display")
	f := &fakeFactory{err: boom, failNext: true}
	h := newTestWindowHost(f, &fakeCanceller{}, &fakeEvents{})
	err := h.Open(testReplayHash)
	if !errors.Is(err, boom) || !errors.Is(err, errExportWindowMake) {
		t.Fatalf("Open err = %v, want the creation error wrapped as errExportWindowMake", err)
	}
	if err := h.Open(testReplayHash); err != nil {
		t.Fatalf("Open after a failed create: %v", err)
	}
	if f.created() != 1 {
		t.Fatalf("created = %d, want 1 after the retry", f.created())
	}
}

func TestExportWindowCloseClosesOnceAndIsIdempotent(t *testing.T) {
	f := &fakeFactory{}
	h := newTestWindowHost(f, &fakeCanceller{}, &fakeEvents{})
	if err := h.Open(testReplayHash); err != nil {
		t.Fatalf("Open: %v", err)
	}
	if err := h.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if err := h.Close(); err != nil {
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
	if err := h.Open(testReplayHash); err != nil {
		t.Fatalf("Open: %v", err)
	}
	f.hooks[0]() // the window's WindowClosing hook
	if c.count() != 1 {
		t.Fatalf("CancelLive calls = %d, want 1", c.count())
	}
	if got := ev.list(); len(got) != 1 || got[0] != eventExportWindowClosed {
		t.Fatalf("events = %v, want [%s]", got, eventExportWindowClosed)
	}
	if err := h.Open(testReplayHash); err != nil {
		t.Fatalf("Open after the window closed: %v", err)
	}
}

// A stale close (an older window's hook firing after a newer window opened)
// must not free the slot of the newer window.
func TestExportWindowStaleCloseDoesNotFreeNewerWindow(t *testing.T) {
	f := &fakeFactory{}
	h := newTestWindowHost(f, &fakeCanceller{}, &fakeEvents{})
	if err := h.Open(testReplayHash); err != nil {
		t.Fatalf("Open 1: %v", err)
	}
	stale := f.hooks[0]
	if err := h.Close(); err != nil { // fires the first window's hook: the slot is free
		t.Fatalf("Close: %v", err)
	}
	if err := h.Open(testReplayHash); err != nil {
		t.Fatalf("Open 2: %v", err)
	}
	stale() // a late duplicate of the first window's hook
	if err := h.Open(testReplayHash); !errors.Is(err, errExportWindowOpen) {
		t.Fatalf("Open while the newer window lives: err = %v, want errExportWindowOpen", err)
	}
}

// The service surface: a service with no host answers unavailable, and the
// host's Open/Close reach the window through the service.
func TestExportServiceWindowMethods(t *testing.T) {
	var none ExportService
	if err := none.OpenExportWindow(testReplayHash); !errors.Is(err, errExportUnavailable) {
		t.Fatalf("OpenExportWindow with no host err = %v", err)
	}
	if err := none.CloseExportWindow(); !errors.Is(err, errExportUnavailable) {
		t.Fatalf("CloseExportWindow with no host err = %v", err)
	}
	f := &fakeFactory{}
	svc := &ExportService{win: newTestWindowHost(f, &fakeCanceller{}, &fakeEvents{})}
	if err := svc.OpenExportWindow(testReplayHash); err != nil {
		t.Fatalf("OpenExportWindow: %v", err)
	}
	if !strings.HasPrefix(f.urls[0], "/#/replay/") {
		t.Fatalf("url = %q", f.urls[0])
	}
	if err := svc.CloseExportWindow(); err != nil {
		t.Fatalf("CloseExportWindow: %v", err)
	}
	if f.closes != 1 {
		t.Fatalf("closes = %d, want 1", f.closes)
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
	tr.arm(true)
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
	tr.arm(false)
	if !tr.mayClose() {
		t.Fatal("disarming must release the hold")
	}
	var none *closeTrap
	none.arm(true)
	none.confirm()
	if !none.mayClose() {
		t.Fatal("a nil trap must allow every close")
	}
}

// Close (the window's own close, and the main window's close path) is confirmed,
// so it reaches the window through an armed trap.
func TestExportWindowCloseReachesArmedTrap(t *testing.T) {
	f := &fakeFactory{}
	h := newTestWindowHost(f, &fakeCanceller{}, &fakeEvents{})
	h.trap = newCloseTrap(true)
	if err := h.Open(testReplayHash); err != nil {
		t.Fatalf("Open: %v", err)
	}
	if err := h.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if !h.trap.mayClose() {
		t.Fatal("Close must confirm the close, so an armed trap lets it through")
	}
}
