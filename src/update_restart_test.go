package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/updater"
)

// Tests of the gate's RequestThen (the restart's path through the shutdown
// drain) and of the update restart and its plain failure lines.

// quitGateThen runs RequestThen with a continuation that logs "then" and
// signals on the returned channel.
func quitGateThen(g *quitGate, p *gateProbe) <-chan struct{} {
	ch := make(chan struct{}, 4)
	g.RequestThen(func() {
		p.record("then")
		ch <- struct{}{}
	})
	return ch
}

func TestQuitGateRequestThenRunsAtOnceWhenIdle(t *testing.T) {
	p := newGateProbe()
	g := newTestGate(p, stopFunc(p, 0))
	then := quitGateThen(g, p)
	waitGateToken(t, then, "the continuation")
	if p.quitN != 0 {
		t.Fatalf("idle RequestThen re-issued a quit: log %v", p.snapshot())
	}
	if !g.open.Load() {
		t.Fatal("gate not open after the idle fast path")
	}
}

func TestQuitGateRequestThenWaitsForDrainWhenDurableIsPending(t *testing.T) {
	p := newGateProbe()
	p.pending = 1
	g := newTestGate(p, stopFunc(p, 0))
	then := quitGateThen(g, p)
	waitGateToken(t, then, "the continuation after the drain")
	log := p.snapshot()
	if d, th := indexOf(log, "drain"), indexOf(log, "then"); d < 0 || th < d {
		t.Fatalf("log %v: want drain before the continuation", log)
	}
	if p.quitN != 0 {
		t.Fatalf("RequestThen quit by itself: log %v", log)
	}
}

func TestQuitGateRequestThenWaitsForBusyProducer(t *testing.T) {
	p := newGateProbe()
	calls := 0
	g := newTestGate(p, stopFunc(p, 0))
	// Busy on the first look only: the drain then stops the producer and runs
	// the continuation once the work is done.
	g.busy = func() bool { calls++; return calls == 1 }
	then := quitGateThen(g, p)
	waitGateToken(t, then, "the continuation after the busy producer")
	if n := countOf(p.snapshot(), "stop0"); n == 0 {
		t.Fatalf("producer stop never ran: %v", p.snapshot())
	}
}

func TestQuitGateRequestThenHaltedDoesNotRun(t *testing.T) {
	p := newGateProbe()
	p.pending = 1
	p.drainErr = errors.New("batch 7 halted")
	g := newTestGate(p, stopFunc(p, 0))
	then := quitGateThen(g, p)
	ev := waitGateEvent(t, p, eventSavingError)
	if msg, _ := ev.payload.(savingErrorEvent); msg.Message != savingFailedMessage {
		t.Fatalf("halted event message = %q, want the user-domain line", msg.Message)
	}
	select {
	case <-then:
		t.Fatal("continuation ran after a halted drain")
	case <-time.After(50 * time.Millisecond):
	}
	if g.open.Load() {
		t.Fatal("gate opened after a halted drain")
	}
	// Quit anyway quits without the continuation: the update is not applied.
	g.QuitAnyway()
	waitGateToken(t, p.quitCh, "quit anyway")
	if n := countOf(p.snapshot(), "then"); n != 0 {
		t.Fatalf("continuation ran %d times on the halted path", n)
	}
}

func TestQuitGateRequestThenSecondCallIgnoredWhileDraining(t *testing.T) {
	p := newGateProbe()
	p.pending = 1
	p.drainStarted = make(chan struct{})
	p.drainRelease = make(chan struct{})
	g := newTestGate(p, stopFunc(p, 0))
	first := quitGateThen(g, p)
	waitGateToken(t, p.drainStarted, "drain to start")
	second := quitGateThen(g, p)
	close(p.drainRelease)
	waitGateToken(t, first, "the first continuation")
	select {
	case <-second:
		t.Fatal("second continuation ran")
	case <-time.After(50 * time.Millisecond):
	}
	if n := countOf(p.snapshot(), "then"); n != 1 {
		t.Fatalf("continuation ran %d times, want 1: %v", n, p.snapshot())
	}
	if p.drainCalls != 1 {
		t.Fatalf("drain ran %d times, want 1", p.drainCalls)
	}
}

// The restart waits for the shutdown drain: the framework's Restart (which
// quits the app and starts the helper) is called only after the drain ended.
func TestUpdateRestartWaitsForDrain(t *testing.T) {
	p := newGateProbe()
	p.pending = 1
	p.drainStarted = make(chan struct{})
	p.drainRelease = make(chan struct{})
	drained := make(chan struct{})
	restarted := make(chan struct{}, 4)
	b := &fakeUpdateBackend{staged: writeStagedFile(t)}
	b.restartFn = func(context.Context) error {
		select {
		case <-drained:
		default:
			t.Error("Restart ran before the drain finished")
		}
		p.record("restart")
		restarted <- struct{}{}
		return nil
	}
	f, _ := newTestUpdateFlow("1.0.0", b)
	f.gate = newTestGate(p)
	f.publish(UpdateState{Phase: updatePhaseReady, Current: "1.0.0", Version: "1.1.0"})
	f.restart()
	waitGateToken(t, p.drainStarted, "drain to start")
	select {
	case <-restarted:
		t.Fatal("Restart ran while the drain was still running")
	case <-time.After(50 * time.Millisecond):
	}
	close(drained)
	close(p.drainRelease)
	waitGateToken(t, restarted, "restart after the drain")
	log := p.snapshot()
	if d, r := indexOf(log, "drain"), indexOf(log, "restart"); d < 0 || r < d {
		t.Fatalf("log %v: want drain before restart", log)
	}
}

// Two clicks on Restart start one restart.
func TestUpdateRestartTwoClicksStartOneRestart(t *testing.T) {
	p := newGateProbe()
	p.pending = 1
	p.drainRelease = make(chan struct{})
	restarts := make(chan struct{}, 4)
	b := &fakeUpdateBackend{staged: writeStagedFile(t)}
	b.restartFn = func(context.Context) error {
		restarts <- struct{}{}
		return nil
	}
	f, _ := newTestUpdateFlow("1.0.0", b)
	f.gate = newTestGate(p)
	f.publish(UpdateState{Phase: updatePhaseReady, Current: "1.0.0", Version: "1.1.0"})
	f.restart()
	f.restart()
	close(p.drainRelease)
	waitGateToken(t, restarts, "the restart")
	time.Sleep(50 * time.Millisecond)
	if n := len(restarts); n != 0 {
		t.Fatalf("%d extra restarts after two clicks", n)
	}
}

// A restart that fails after the drain quits the app: the library is sealed,
// so nothing is left to go on with.
func TestUpdateRestartFailureAfterDrainQuits(t *testing.T) {
	p := newGateProbe()
	b := &fakeUpdateBackend{staged: writeStagedFile(t)}
	b.restartFn = func(context.Context) error { return errors.New("helper did not start") }
	f, _ := newTestUpdateFlow("1.0.0", b)
	f.gate = newTestGate(p)
	f.publish(UpdateState{Phase: updatePhaseReady, Current: "1.0.0", Version: "1.1.0"})
	f.restart()
	waitGateToken(t, p.quitCh, "quit after the failed restart")
}

// Without a staged file the restart is refused before any drain: the library
// stays open and the dialog shows the error state.
func TestUpdateRestartWithoutStagedFileRefusedBeforeDrain(t *testing.T) {
	p := newGateProbe()
	restarts := make(chan struct{}, 1)
	b := &fakeUpdateBackend{staged: ""}
	b.restartFn = func(context.Context) error { restarts <- struct{}{}; return nil }
	f, rec := newTestUpdateFlow("1.0.0", b)
	f.gate = newTestGate(p)
	f.publish(UpdateState{Phase: updatePhaseReady, Current: "1.0.0", Version: "1.1.0"})
	f.restart()
	waitUpdate(t, "the refusal", func() bool {
		st, _ := rec.last()
		return st.Phase == updatePhaseError
	})
	if st, _ := rec.last(); st.Reason != updateReasonOther {
		t.Fatalf("refusal reason = %q, want other", st.Reason)
	}
	if n := len(p.snapshot()); n != 0 || len(restarts) != 0 {
		t.Fatalf("drain or restart ran: log %v", p.snapshot())
	}
	if f.restarting.Load() {
		t.Fatal("refused restart still marked as running")
	}
}

// installFailureReason sorts a failed install into the dialog's plain lines.
// The digest text is the framework's own message (verify.go), pinned here.
func TestUpdateInstallFailureReasons(t *testing.T) {
	denied := fmt.Errorf("updater: staging dir: %w", fs.ErrPermission)
	cases := []struct {
		name  string
		phase string
		err   error
		want  string
	}{
		{"download cut off", updatePhaseDownloading, io.ErrUnexpectedEOF, updateReasonDownload},
		{"provider download", updatePhaseDownloading, errors.New("github: download: HTTP 502"), updateReasonDownload},
		{"digest mismatch", updatePhaseVerifying, errors.New("updater: digest mismatch"), updateReasonChecksum},
		{"folder not writable", updatePhaseDownloading, denied, updateReasonFolder},
		{"folder not writable at install", updatePhaseInstalling, denied, updateReasonFolder},
		{"digest text outside verify", updatePhaseDownloading, errors.New("updater: digest mismatch"), updateReasonOther},
		{"anything else", updatePhaseInstalling, errors.New("disk I/O"), updateReasonOther},
	}
	for _, c := range cases {
		if got := installFailureReason(c.phase, c.err); got != c.want {
			t.Errorf("%s: reason = %q, want %q", c.name, got, c.want)
		}
	}
}

// A failed install publishes a reason, never the raw error text.
func TestUpdateInstallFailurePublishesReasonNotRawError(t *testing.T) {
	b := &fakeUpdateBackend{rel: &updater.Release{Version: "1.1.0"}}
	b.installFn = func(context.Context) error {
		return fmt.Errorf("updater: staging dir: mkdir /home/x/app/wails-update-1: %w", fs.ErrPermission)
	}
	f, rec := newTestUpdateFlow("1.0.0", b)
	f.launchCheck()
	f.install()
	waitUpdate(t, "the failed install", func() bool {
		st, _ := rec.last()
		return st.Phase == updatePhaseError
	})
	st, _ := rec.last()
	if st.Reason != updateReasonFolder || st.Version != "1.1.0" {
		t.Fatalf("state = %+v, want reason folder with version 1.1.0", st)
	}
}

// writeStagedFile makes a real file for DownloadedPath to point at.
func writeStagedFile(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "spectra-new")
	if err := os.WriteFile(path, []byte("new"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}
