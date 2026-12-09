package main

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/updater"
)

// fakeUpdateBackend scripts the framework updater for the flow tests.
type fakeUpdateBackend struct {
	mu        sync.Mutex
	rel       *updater.Release
	checkErr  error
	block     chan struct{} // when non-nil, Check waits for it to close
	checks    int
	skipped   []string
	installFn func(ctx context.Context) error
}

func (b *fakeUpdateBackend) Check(ctx context.Context) (*updater.Release, error) {
	b.mu.Lock()
	b.checks++
	block := b.block
	rel, err := b.rel, b.checkErr
	b.mu.Unlock()
	if block != nil {
		<-block
	}
	return rel, err
}

func (b *fakeUpdateBackend) DownloadAndInstall(ctx context.Context) error {
	if b.installFn != nil {
		return b.installFn(ctx)
	}
	return nil
}

func (b *fakeUpdateBackend) Restart(context.Context) error { return nil }

func (b *fakeUpdateBackend) SkipVersion(v string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.skipped = append(b.skipped, v)
}

func (b *fakeUpdateBackend) checkCount() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.checks
}

// updateRecorder keeps every published UpdateState in order.
type updateRecorder struct {
	mu     sync.Mutex
	states []UpdateState
}

func (r *updateRecorder) emit(name string, data any) {
	if name != updateStateEvent {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.states = append(r.states, data.(UpdateState))
}

func (r *updateRecorder) last() (UpdateState, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.states) == 0 {
		return UpdateState{}, false
	}
	return r.states[len(r.states)-1], true
}

func (r *updateRecorder) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.states)
}

func newTestUpdateFlow(current string, b *fakeUpdateBackend) (*updateFlow, *updateRecorder) {
	rec := &updateRecorder{}
	return &updateFlow{backend: b, emit: rec.emit, current: current}, rec
}

func waitUpdate(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(time.Millisecond)
	}
}

// A dev build must never reach the framework's Check: "dev" compares older
// than every release, so the manual check would offer and install the latest.
func TestUpdateCheckNowDevBuildSkipsNetwork(t *testing.T) {
	b := &fakeUpdateBackend{rel: &updater.Release{Version: "9.9.9"}}
	f, rec := newTestUpdateFlow("dev", b)
	f.checkNow()
	if b.checkCount() != 0 {
		t.Fatalf("dev build called Check %d time(s), want 0", b.checkCount())
	}
	if st, _ := rec.last(); st.Phase != updatePhaseDev {
		t.Fatalf("phase = %q, want %q", st.Phase, updatePhaseDev)
	}
}

// The launch check is silent when the build is current or the check fails.
func TestUpdateLaunchCheckSilentUnlessReleaseFound(t *testing.T) {
	b := &fakeUpdateBackend{}
	f, rec := newTestUpdateFlow("1.0.0", b)
	f.launchCheck()
	if b.checkCount() != 1 || rec.count() != 0 {
		t.Fatalf("up to date: checks=%d emits=%d, want 1 and 0", b.checkCount(), rec.count())
	}

	b.checkErr = errors.New("offline")
	f.launchCheck()
	if rec.count() != 0 {
		t.Fatalf("failed launch check emitted %d state(s), want 0", rec.count())
	}
}

func TestUpdateLaunchCheckReportsFoundRelease(t *testing.T) {
	b := &fakeUpdateBackend{rel: &updater.Release{Version: "1.1.0", Notes: "Fixes"}}
	f, rec := newTestUpdateFlow("1.0.0", b)
	f.launchCheck()
	st, ok := rec.last()
	if !ok || st.Phase != updatePhaseAvailable || st.Version != "1.1.0" || st.Notes != "Fixes" || st.Current != "1.0.0" {
		t.Fatalf("launch state = %+v, want available 1.1.0", st)
	}
}

// A manual check lifts the framework's skip, so a version the user skipped
// is offered again.
func TestUpdateManualCheckLiftsSkip(t *testing.T) {
	b := &fakeUpdateBackend{rel: &updater.Release{Version: "1.1.0"}}
	f, rec := newTestUpdateFlow("1.0.0", b)
	f.checkNow()
	if len(b.skipped) != 1 || b.skipped[0] != "" {
		t.Fatalf("SkipVersion calls = %q, want one clear", b.skipped)
	}
	if st, _ := rec.last(); st.Phase != updatePhaseAvailable {
		t.Fatalf("phase = %q, want available", st.Phase)
	}
}

// Two checks never overlap: the second returns while the first is in flight.
func TestUpdateCheckDoesNotOverlap(t *testing.T) {
	b := &fakeUpdateBackend{block: make(chan struct{})}
	f, _ := newTestUpdateFlow("1.0.0", b)
	done := make(chan struct{})
	go func() {
		f.checkNow()
		close(done)
	}()
	waitUpdate(t, "first check to start", func() bool { return b.checkCount() == 1 })
	f.checkNow()
	if b.checkCount() != 1 {
		t.Fatalf("overlapping check reached the backend (checks=%d)", b.checkCount())
	}
	close(b.block)
	<-done
}

// Cancelling a download returns to available, with no error.
func TestUpdateInstallCancelIsNotAnError(t *testing.T) {
	b := &fakeUpdateBackend{
		rel: &updater.Release{Version: "1.1.0"},
		installFn: func(ctx context.Context) error {
			<-ctx.Done()
			return ctx.Err()
		},
	}
	f, rec := newTestUpdateFlow("1.0.0", b)
	f.launchCheck()
	f.install()
	if st, _ := rec.last(); st.Phase != updatePhaseDownloading {
		t.Fatalf("after install phase = %q, want downloading", st.Phase)
	}
	f.cancelInstall()
	waitUpdate(t, "cancel to return to available", func() bool {
		st, _ := rec.last()
		return st.Phase == updatePhaseAvailable
	})
	if st, _ := rec.last(); st.Error != "" || st.Version != "1.1.0" {
		t.Fatalf("after cancel state = %+v, want available 1.1.0 with no error", st)
	}
}

// A failed install keeps the release, so Install can retry it.
func TestUpdateInstallFailureCanRetry(t *testing.T) {
	calls := 0
	b := &fakeUpdateBackend{rel: &updater.Release{Version: "1.1.0"}}
	b.installFn = func(context.Context) error {
		calls++
		if calls == 1 {
			return errors.New("checksum mismatch")
		}
		return nil
	}
	f, rec := newTestUpdateFlow("1.0.0", b)
	f.launchCheck()
	f.install()
	waitUpdate(t, "failed install", func() bool {
		st, _ := rec.last()
		return st.Phase == updatePhaseError
	})
	if st, _ := rec.last(); st.Error != "checksum mismatch" || st.Version != "1.1.0" {
		t.Fatalf("error state = %+v, want the message with version 1.1.0 kept", st)
	}
	f.install()
	waitUpdate(t, "retry to finish", func() bool {
		st, _ := rec.last()
		return st.Phase == updatePhaseReady
	})
}
