package encounter

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fakeLoader counts loads and can fail or block them. Its occluder blocks
// every segment whose first point has a positive x, a fixed read-only rule.
type fakeLoader struct {
	renders atomic.Int32
	doors   atomic.Int32
	fail    atomic.Bool
	gate    chan struct{} // when non-nil, a render load waits for it to close
}

func (f *fakeLoader) render(string) (Occluder, error) {
	f.renders.Add(1)
	if f.gate != nil {
		<-f.gate
	}
	if f.fail.Load() {
		return nil, errors.New("render boom")
	}
	return func(_ int, a, _ [3]float64) bool { return a[0] > 0 }, nil
}

func (f *fakeLoader) doorsLoad(string) (*DoorGeometry, error) {
	f.doors.Add(1)
	return nil, nil
}

// fakeTimers records scheduled idle evictions so tests fire them by hand.
type fakeTimers struct {
	mu      sync.Mutex
	pending []*fakeTimer
}

type fakeTimer struct {
	d       time.Duration
	f       func()
	stopped bool
}

func (ft *fakeTimers) after(d time.Duration, f func()) func() {
	t := &fakeTimer{d: d, f: f}
	ft.mu.Lock()
	ft.pending = append(ft.pending, t)
	ft.mu.Unlock()
	return func() {
		ft.mu.Lock()
		t.stopped = true
		ft.mu.Unlock()
	}
}

// live reports how many scheduled timers have neither fired nor been stopped.
func (ft *fakeTimers) live() int {
	ft.mu.Lock()
	defer ft.mu.Unlock()
	n := 0
	for _, t := range ft.pending {
		if !t.stopped {
			n++
		}
	}
	return n
}

// fire runs every live timer. The callbacks take the cache lock, so the
// timer lock is released first.
func (ft *fakeTimers) fire() {
	ft.mu.Lock()
	var run []func()
	for _, t := range ft.pending {
		if !t.stopped {
			run = append(run, t.f)
		}
	}
	ft.pending = nil
	ft.mu.Unlock()
	for _, f := range run {
		f()
	}
}

func newTestCache(dir string) (*GeometryCache, *fakeLoader, *fakeTimers) {
	fl := &fakeLoader{}
	ft := &fakeTimers{}
	c := &GeometryCache{
		dir:        func() string { return dir },
		loadRender: fl.render,
		loadDoors:  fl.doorsLoad,
		idle:       10 * time.Second,
		after:      ft.after,
		entries:    map[string]*geometryEntry{},
	}
	return c, fl, ft
}

func mustAcquire(t *testing.T, c *GeometryCache, name string) *GeometryLease {
	t.Helper()
	l, err := c.Acquire(name)
	if err != nil {
		t.Fatalf("Acquire(%s): %v", name, err)
	}
	return l
}

func TestGeometryConcurrentAcquireLoadsOnce(t *testing.T) {
	c, fl, _ := newTestCache(t.TempDir())
	fl.gate = make(chan struct{})
	const n = 32
	leases := make([]*GeometryLease, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			l, err := c.Acquire("de_one")
			if err != nil {
				t.Errorf("Acquire: %v", err)
				return
			}
			leases[i] = l
		}()
	}
	time.Sleep(20 * time.Millisecond)
	close(fl.gate)
	wg.Wait()
	if got := fl.renders.Load(); got != 1 {
		t.Fatalf("renders loaded = %d, want 1", got)
	}
	for _, l := range leases {
		if l == nil {
			t.Fatal("nil lease")
		}
		l.Release()
	}
}

func TestGeometryTwoMapsLoadTwice(t *testing.T) {
	c, fl, _ := newTestCache(t.TempDir())
	a := mustAcquire(t, c, "de_one")
	b := mustAcquire(t, c, "de_two")
	if got := fl.renders.Load(); got != 2 {
		t.Fatalf("renders loaded = %d, want 2", got)
	}
	a.Release()
	b.Release()
}

// The occluder is read-only and shared: concurrent queries on one map under
// -race must not race.
func TestGeometryConcurrentOccluderQueries(t *testing.T) {
	c, _, _ := newTestCache(t.TempDir())
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			l, err := c.Acquire("de_shared")
			if err != nil {
				t.Errorf("Acquire: %v", err)
				return
			}
			defer l.Release()
			occ := l.Occluder(nil)
			for i := range 500 {
				x := float64(i%3) - 1
				if !occ(i, [3]float64{x, 0, 0}, [3]float64{0, 0, 0}) && x > 0 {
					t.Errorf("segment from x=%v not blocked", x)
					return
				}
			}
		}()
	}
	wg.Wait()
}

func TestGeometryHeldLeaseIsNeverEvicted(t *testing.T) {
	c, fl, ft := newTestCache(t.TempDir())
	held := mustAcquire(t, c, "de_held")
	second := mustAcquire(t, c, "de_held")
	second.Release()
	if live := ft.live(); live != 0 {
		t.Fatalf("eviction scheduled while a lease is held: %d timers", live)
	}
	ft.fire()
	again := mustAcquire(t, c, "de_held")
	if got := fl.renders.Load(); got != 1 {
		t.Fatalf("renders loaded = %d after held lease, want 1", got)
	}
	again.Release()
	held.Release()
}

func TestGeometryIdleEvictionAfterTTL(t *testing.T) {
	c, fl, ft := newTestCache(t.TempDir())
	mustAcquire(t, c, "de_idle").Release()
	if ft.live() != 1 {
		t.Fatalf("want one idle timer after release, got %d", ft.live())
	}
	if d := ft.pending[0].d; d != c.idle {
		t.Fatalf("idle timer delay = %v, want %v", d, c.idle)
	}
	ft.fire()
	mustAcquire(t, c, "de_idle").Release()
	if got := fl.renders.Load(); got != 2 {
		t.Fatalf("renders loaded = %d after idle eviction, want 2", got)
	}
}

// A re-acquire before the idle period cancels the eviction, and a stale timer
// that fires anyway must not evict a version that is in use.
func TestGeometryReacquireCancelsIdle(t *testing.T) {
	c, fl, ft := newTestCache(t.TempDir())
	mustAcquire(t, c, "de_warm").Release()
	stale := ft.pending[0].f
	l := mustAcquire(t, c, "de_warm")
	if live := ft.live(); live != 0 {
		t.Fatalf("idle timer still live after re-acquire: %d", live)
	}
	stale()
	mustAcquire(t, c, "de_warm").Release()
	if got := fl.renders.Load(); got != 1 {
		t.Fatalf("renders loaded = %d, want 1 (stale timer evicted a held version)", got)
	}
	l.Release()
}

// Re-extraction rewrites the artifact: new acquirers get the new version while
// the old lease keeps working.
func TestGeometryVersionChangeReloadsForNewAcquirers(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "de_ver.render")
	if err := os.WriteFile(path, []byte("v1"), 0o644); err != nil {
		t.Fatal(err)
	}
	c, fl, ft := newTestCache(dir)
	old := mustAcquire(t, c, "de_ver")
	if err := os.WriteFile(path, []byte("version two is longer"), 0o644); err != nil {
		t.Fatal(err)
	}
	fresh := mustAcquire(t, c, "de_ver")
	if got := fl.renders.Load(); got != 2 {
		t.Fatalf("renders loaded = %d after rewrite, want 2", got)
	}
	if !old.Occluder(nil)(0, [3]float64{1, 0, 0}, [3]float64{}) {
		t.Fatal("old lease stopped answering after its version was superseded")
	}
	old.Release()
	if live := ft.live(); live != 0 {
		t.Fatalf("superseded version scheduled an eviction: %d timers", live)
	}
	fresh.Release()
	mustAcquire(t, c, "de_ver").Release()
	if got := fl.renders.Load(); got != 2 {
		t.Fatalf("renders loaded = %d, want 2 (new version should stay resident)", got)
	}
}

// A failed load is not cached: the next acquire loads again.
func TestGeometryLoadErrorIsNotCached(t *testing.T) {
	c, fl, _ := newTestCache(t.TempDir())
	fl.fail.Store(true)
	if _, err := c.Acquire("de_flaky"); err == nil {
		t.Fatal("Acquire: want load error")
	}
	fl.fail.Store(false)
	mustAcquire(t, c, "de_flaky").Release()
	if got := fl.renders.Load(); got != 2 {
		t.Fatalf("renders loaded = %d, want 2 (error must not be cached)", got)
	}
}

// Release is idempotent: a second call must not drop another holder's count.
func TestGeometryReleaseIsIdempotent(t *testing.T) {
	c, _, ft := newTestCache(t.TempDir())
	a := mustAcquire(t, c, "de_twice")
	b := mustAcquire(t, c, "de_twice")
	a.Release()
	a.Release()
	if live := ft.live(); live != 0 {
		t.Fatalf("double release dropped a holder: %d eviction timers", live)
	}
	b.Release()
	if live := ft.live(); live != 1 {
		t.Fatalf("after last release want 1 timer, got %d", live)
	}
}

// Without a render artifact the loader's error reaches the caller; without a
// door artifact the map loads with no doors.
func TestGeometryRealLoadersMissingFiles(t *testing.T) {
	c := NewGeometryCache(func() string { return t.TempDir() })
	_, err := c.Acquire("de_none")
	if err == nil || !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing render error = %v, want wrapped os.ErrNotExist", err)
	}
}

// The WindowOccluder hook leases like Acquire: releasing its release func
// returns the refcount to zero, so the version becomes evictable.
func TestGeometryWindowOccluderReleaseReturnsRefsToZero(t *testing.T) {
	c, _, ft := newTestCache(t.TempDir())
	occ, release, err := c.WindowOccluder("de_hook", nil)
	if err != nil {
		t.Fatalf("WindowOccluder: %v", err)
	}
	if !occ(0, [3]float64{1, 0, 0}, [3]float64{}) {
		t.Fatal("occluder does not answer")
	}
	if ft.live() != 0 {
		t.Fatal("eviction scheduled while the hook lease is held")
	}
	release()
	if ft.live() != 1 {
		t.Fatalf("after release want 1 idle timer, got %d", ft.live())
	}
}
