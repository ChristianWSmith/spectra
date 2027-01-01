package main

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/budget/budgettest"
	"github.com/ChristianWSmith/spectra/internal/exportsession"
)

// newGapPair returns an export service and a map pack service wired the way
// main.go wires them: a read refuses while a session or window is live, and a
// session start refuses while a read runs.
func newGapPair(t *testing.T) (*ExportService, *MapPackService, *exportWindowHost, *exportsession.Manager) {
	t.Helper()
	svc, m, _, _ := newExportTestService(t)
	host := newExportWindowHost(nil, m)
	host.create = (&fakeFactory{}).create
	host.cancel = m
	mps := &MapPackService{exportBusy: host.Busy}
	svc.win = host
	host.readBusy = func() bool { return mps.AssetRun() != nil }
	svc.readBusy = host.readBusy
	return svc, mps, host, m
}

func TestExportStartRefusedWhileReadRunsAndNotCountedAsSession(t *testing.T) {
	svc, mps, host, m := newGapPair(t)
	r, reason := mps.beginRun(nil)
	if r == nil || reason != "" {
		t.Fatalf("beginRun = %v, %q; want a run", r, reason)
	}
	_, err := svc.StartExport(t.TempDir()+"/out.mp4", "job1")
	if err == nil || !strings.HasPrefix(err.Error(), exportReadRunningCode+":") {
		t.Fatalf("StartExport during a read = %v; want the read-running refusal", err)
	}
	if m.Busy() || host.Busy() {
		t.Fatal("a refused session must not stay live")
	}
	mps.endRun(r)
	if _, err := svc.StartExport(t.TempDir()+"/out.mp4", "job1"); err != nil {
		t.Fatalf("StartExport after the read = %v", err)
	}
}

func TestLiveSessionBlocksReadUntilCancelled(t *testing.T) {
	svc, mps, host, _ := newGapPair(t)
	id, err := svc.StartExport(t.TempDir()+"/out.mp4", "job1")
	if err != nil {
		t.Fatalf("StartExport: %v", err)
	}
	if r, reason := mps.beginRun(nil); r != nil || reason != errExportBusy {
		t.Fatalf("read during a local session = %v, %q; want %q", r, reason, errExportBusy)
	}
	if err := svc.CancelExport(id); err != nil {
		t.Fatalf("CancelExport: %v", err)
	}
	if host.Busy() {
		t.Fatal("a cancelled session must free the read")
	}
	r, reason := mps.beginRun(nil)
	if r == nil {
		t.Fatalf("read after cancel refused: %q", reason)
	}
	mps.endRun(r)
}

func TestFailedExportFreesRead(t *testing.T) {
	svc, mps, host, _ := newGapPair(t)
	id, err := svc.StartExport(t.TempDir()+"/out.mp4", "job1")
	if err != nil {
		t.Fatalf("StartExport: %v", err)
	}
	if _, err := svc.mgr.Finish(id, "/nonexistent-dir-spectra/out.mp4"); err == nil {
		t.Fatal("Finish into a missing directory should fail")
	}
	if host.Busy() {
		t.Fatal("a failed export must free the read")
	}
	r, reason := mps.beginRun(nil)
	if r == nil {
		t.Fatalf("read after failure refused: %q", reason)
	}
	mps.endRun(r)
}

func TestLiveWindowBlocksReadAndReadBlocksWindow(t *testing.T) {
	_, mps, host, _ := newGapPair(t)
	if err := host.Open(testReplayHash, "job1"); err != nil {
		t.Fatalf("Open: %v", err)
	}
	if r, _ := mps.beginRun(nil); r != nil {
		t.Fatal("a read must not start while an export window is open")
	}
	if err := host.Close("job1"); err != nil {
		t.Fatalf("Close: %v", err)
	}
	r, _ := mps.beginRun(nil)
	if r == nil {
		t.Fatal("read after the window closed refused")
	}
	if err := host.Open(testReplayHash, "job2"); !errors.Is(err, errExportReadRunning) {
		t.Fatalf("Open during a read = %v; want the read-running refusal", err)
	}
	mps.endRun(r)
}

func TestManySimultaneousStartsNeverOverlap(t *testing.T) {
	for round := 0; round < 20; round++ {
		svc, mps, _, _ := newGapPair(t)
		var (
			wg       sync.WaitGroup
			mu       sync.Mutex
			sessions []string
			runs     []*assetRun
		)
		for i := 0; i < 16; i++ {
			wg.Add(2)
			go func() {
				defer wg.Done()
				if id, err := svc.StartExport(t.TempDir()+"/out.mp4", "job"); err == nil {
					mu.Lock()
					sessions = append(sessions, id)
					mu.Unlock()
				}
			}()
			go func() {
				defer wg.Done()
				if r, _ := mps.beginRun(nil); r != nil {
					mu.Lock()
					runs = append(runs, r)
					mu.Unlock()
				}
			}()
		}
		wg.Wait()
		if len(sessions) > 0 && len(runs) > 0 {
			t.Fatalf("round %d: %d sessions and %d reads both won", round, len(sessions), len(runs))
		}
		if len(runs) > 1 {
			t.Fatalf("round %d: %d reads won at once", round, len(runs))
		}
		for _, id := range sessions {
			_ = svc.CancelExport(id)
		}
		for _, r := range runs {
			mps.endRun(r)
		}
	}
}

func TestAbandonedActiveSessionDoesNotBlockReadForever(t *testing.T) {
	dir := t.TempDir()
	var mu sync.Mutex
	now := time.Unix(0, 0)
	clock := func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return now
	}
	b := budgettest.New(1)
	b.SetHeadroom(0)
	m, err := exportsession.NewManager(t.Context(), exportsession.Config{
		Dir: dir, Budget: b, IdleLease: time.Minute, Now: clock,
	})
	if err != nil {
		t.Fatal(err)
	}
	id, err := m.StartJob(dir+"/out.mp4", "job")
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Append(id, 0, []byte("x")); err != nil {
		t.Fatalf("Append: %v", err)
	}
	if !m.Busy() {
		t.Fatal("a recently active session must be busy")
	}
	mu.Lock()
	now = now.Add(2 * time.Minute)
	mu.Unlock()
	if m.Busy() {
		t.Fatal("an idle session past its lease must not block reads")
	}
	if err := m.Append(id, 1, []byte("y")); !errors.Is(err, exportsession.ErrClosed) {
		t.Fatalf("Append after the lease = %v; want ErrClosed", err)
	}
}
