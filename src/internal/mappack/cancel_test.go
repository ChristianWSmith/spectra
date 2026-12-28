package mappack

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/budget"
)

// waitResult runs fn in its own goroutine and returns its answer, failing the test when it does not
// answer within a few seconds (a cancelled wait that never gives up).
func waitResult(t *testing.T, fn func() bool) bool {
	t.Helper()
	got := make(chan bool, 1)
	go func() { got <- fn() }()
	select {
	case ok := <-got:
		return ok
	case <-time.After(5 * time.Second):
		t.Fatal("a cancelled token wait did not give up")
		return false
	}
}

// TestCancelledWaitForWorkTokenGivesUp: a map job still waiting for its ordinary work token is released by the
// cancel: it takes no token, and the token it waited for is free once its holder lets go.
func TestCancelledWaitForWorkTokenGivesUp(t *testing.T) {
	b := budget.New(1)
	b.Acquire() // another job holds the only token
	ctx, cancel := context.WithCancel(context.Background())
	c := extractConfig{budget: b, ctx: ctx}
	cancel()
	ok := waitResult(t, func() bool {
		release, ok := c.takeMapToken("de_waiting")
		release()
		return ok
	})
	if ok {
		t.Fatal("a cancelled job got a token")
	}
	b.Release()
	if !workTokenFree(b) {
		t.Error("the token is not free after a cancelled waiter gave up")
	}
}

// TestCancelledWaitForSharedTokenGivesUp: the icon, sound and weapon jobs give up their shared token wait the
// same way.
func TestCancelledWaitForSharedTokenGivesUp(t *testing.T) {
	b := budget.New(1)
	b.Acquire()
	ctx, cancel := context.WithCancel(context.Background())
	c := extractConfig{budget: b, ctx: ctx}
	cancel()
	ok := waitResult(t, func() bool {
		release, ok := c.acquireSharedToken("icons")
		release()
		return ok
	})
	if ok {
		t.Fatal("a cancelled shared job got a token")
	}
	b.Release()
	if !workTokenFree(b) {
		t.Error("the token is not free after a cancelled shared waiter gave up")
	}
}

// TestCancelledWaitForHeavyGateGivesUp: a render waiting behind the heavy growth slot is released by the cancel
// and takes no heavy token; the slot it waited for opens when its holder finishes.
func TestCancelledWaitForHeavyGateGivesUp(t *testing.T) {
	b := budget.New(2)
	holder, ok := b.AcquireHeavyNamedWait(nil, HeavyKindMapDrawing, "de_holder")
	if !ok || holder == nil {
		t.Fatal("the first heavy job did not start")
	}
	done := make(chan struct{})
	close(done)
	got := waitResult(t, func() bool {
		h, ok := b.AcquireHeavyNamedWait(done, HeavyKindMapDrawing, "de_waiting")
		h.Release()
		return ok
	})
	if got {
		t.Fatal("a cancelled render got a heavy token behind the growing one")
	}
	holder.Release()
	again := waitResult(t, func() bool {
		h, ok := b.AcquireHeavyNamedWait(nil, HeavyKindMapDrawing, "de_next")
		h.Release()
		return ok
	})
	if !again {
		t.Error("the heavy slot is not free after the cancelled waiter gave up")
	}
}

// TestCancelledRenderKeepsTheOldRender: a render run cancelled before any map starts reports every map as
// Cancelled, writes nothing (no staged folder is left) and keeps each map's existing render.
func TestCancelledRenderKeepsTheOldRender(t *testing.T) {
	root := t.TempDir()
	maps := []string{"de_alpha", "de_beta"}
	for _, m := range maps {
		dir := filepath.Join(root, m, "fhd")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "index.json"), []byte("old"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	failed := RenderTiles("", root, maps, TileDetailUpp("fhd"), WithContext(ctx))
	if len(failed) != len(maps) {
		t.Fatalf("failures = %d, want one per map (%d)", len(failed), len(maps))
	}
	for _, f := range failed {
		if !f.Cancelled {
			t.Errorf("%s: failure %q is not marked Cancelled", f.Map, f.Cause)
		}
	}
	for _, m := range maps {
		raw, err := os.ReadFile(filepath.Join(root, m, "fhd", "index.json"))
		if err != nil || string(raw) != "old" {
			t.Errorf("%s: the old render changed or vanished: %q (%v)", m, raw, err)
		}
		if _, err := os.Stat(filepath.Join(root, m+renderStagingSuffix)); err == nil {
			t.Errorf("%s: a partial render folder was left behind", m)
		}
	}
}
