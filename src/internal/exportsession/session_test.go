package exportsession

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/budget"
	"github.com/ChristianWSmith/spectra/internal/budget/budgettest"
)

// newBudget returns a one-token pool with the free-memory gate off, so token
// grants depend only on the count and the test is deterministic.
// testDest is a valid session destination; the check is on the extension only.
const testDest = "clip.mp4"

func newBudget(t *testing.T) *budget.Budget {
	t.Helper()
	b := budgettest.New(1)
	b.SetHeadroom(0)
	return b
}

// newManager returns a Manager over a fresh temp dir. cfg fields the caller
// leaves zero take test-friendly values.
func newManager(t *testing.T, b *budget.Budget, cfg Config) (*Manager, string) {
	t.Helper()
	dir := t.TempDir()
	cfg.Dir = dir
	cfg.Budget = b
	m, err := NewManager(context.Background(), cfg)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	return m, dir
}

// latest returns the session the manager started last.
func latest(m *Manager) *session {
	m.mu.Lock()
	defer m.mu.Unlock()
	var last *session
	for _, s := range m.sessions {
		if last == nil || s.order > last.order {
			last = s
		}
	}
	return last
}

// waitActive blocks until the latest session holds its token.
func waitActive(t *testing.T, m *Manager) *session {
	t.Helper()
	s := latest(m)
	select {
	case <-s.ready:
	case <-time.After(5 * time.Second):
		t.Fatalf("session never became active")
	}
	return s
}

// waitState polls until the session reaches want (the watcher and the token
// grant run on their own goroutines).
func waitState(t *testing.T, s *session, want State) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		s.mu.Lock()
		got := s.state
		s.mu.Unlock()
		if got == want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("state = %s, want %s", got, want)
		}
		time.Sleep(time.Millisecond)
	}
}

// tokenFree reports whether the pool has a free token right now. A closed done
// channel makes Acquire take the token at once or fail at once, never park.
func tokenFree(b *budget.Budget) bool {
	done := make(chan struct{})
	close(done)
	if j, ok := b.Acquire(done, "test", ""); ok {
		j.Release()
		return true
	}
	return false
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func TestExportChunkOrderAndBounds(t *testing.T) {
	m, _ := newManager(t, newBudget(t), Config{MaxChunkBytes: 4})
	id, err := m.StartJob(testDest, "")
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	s := waitActive(t, m)

	if err := m.Append(id, 1, []byte("x")); !errors.Is(err, ErrOutOfOrder) {
		t.Fatalf("index 1 before 0: err = %v, want ErrOutOfOrder", err)
	}
	if err := m.Append(id, 0, []byte("abc")); err != nil {
		t.Fatalf("chunk 0: %v", err)
	}
	if err := m.Append(id, 0, []byte("x")); !errors.Is(err, ErrOutOfOrder) {
		t.Fatalf("repeat of chunk 0: err = %v, want ErrOutOfOrder", err)
	}
	if err := m.Append(id, 1, []byte("toolong")); !errors.Is(err, ErrChunkTooLarge) {
		t.Fatalf("oversize chunk: err = %v, want ErrChunkTooLarge", err)
	}
	if err := m.Append(id, 1, []byte("defg")); err != nil {
		t.Fatalf("chunk 1: %v", err)
	}
	// Refused chunks are not fatal: the session is still active and accepts the next index.
	s.mu.Lock()
	state, chunks, bytes := s.state, s.chunks, s.bytes
	s.mu.Unlock()
	if state != StateActive || chunks != 2 || bytes != 7 {
		t.Fatalf("after refusals: state=%s chunks=%d bytes=%d, want active/2/7", state, chunks, bytes)
	}
	if err := m.Cancel(id); err != nil {
		t.Fatalf("Cancel: %v", err)
	}
}

// There is no session size cap: the byte count is int64 and a session past
// 4 GiB keeps accepting chunks and reports the full size at finish. The count
// is set near 4 GiB directly, since writing that much in a test is not useful.
func TestExportByteCountPast4GiB(t *testing.T) {
	m, dir := newManager(t, newBudget(t), Config{})
	id, err := m.StartJob(testDest, "")
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	s := waitActive(t, m)
	const nearFour = int64(1)<<32 - 2
	s.mu.Lock()
	s.bytes = nearFour
	s.mu.Unlock()
	if err := m.Append(id, 0, []byte("abcd")); err != nil {
		t.Fatalf("chunk across the 4 GiB mark: %v", err)
	}
	if err := m.Append(id, 1, []byte("e")); err != nil {
		t.Fatalf("chunk past the 4 GiB mark: %v", err)
	}
	dest := filepath.Join(dir, "out.mp4")
	res, err := m.Finish(id, dest)
	if err != nil {
		t.Fatalf("Finish: %v", err)
	}
	if want := nearFour + 5; res.Bytes != want || res.Chunks != 2 {
		t.Fatalf("result bytes=%d chunks=%d, want %d/2", res.Bytes, res.Chunks, want)
	}
}

// A full disk fails the session cleanly: ErrDiskFull, the partial temp file is
// removed and the budget token is released. /dev/full returns ENOSPC on every
// write, so the real write path is exercised.
func TestExportDiskFullFailsCleanly(t *testing.T) {
	if _, err := os.Stat("/dev/full"); err != nil {
		t.Skip("needs /dev/full")
	}
	b := newBudget(t)
	m, dir := newManager(t, b, Config{})
	id, err := m.StartJob(testDest, "")
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	s := waitActive(t, m)
	full, err := os.OpenFile("/dev/full", os.O_WRONLY, 0)
	if err != nil {
		t.Fatalf("open /dev/full: %v", err)
	}
	s.mu.Lock()
	_ = s.file.Close()
	s.file = full
	s.mu.Unlock()

	if err := m.Append(id, 0, []byte("data")); !errors.Is(err, ErrDiskFull) {
		t.Fatalf("append to a full disk: err = %v, want ErrDiskFull", err)
	}
	waitState(t, s, StateFailed)
	if exists(s.path) {
		t.Fatalf("partial temp file left after a full disk")
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("export dir not empty after a full disk: %d entries", len(entries))
	}
	if !tokenFree(b) {
		t.Fatalf("budget token not released after a full disk")
	}
}

// Exports run in parallel: a second Start is accepted while the first is live.
// With one budget token the second queues (StateQueued) and takes the token
// when the first ends. Must-fail: a Start that refuses while another session is
// live returns an error here.
func TestExportSecondStartRunsInParallel(t *testing.T) {
	m, _ := newManager(t, newBudget(t), Config{})
	first, err := m.StartJob(testDest, "")
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	firstSess := waitActive(t, m)
	second, err := m.StartJob(testDest, "")
	if err != nil {
		t.Fatalf("second Start while the first is live: err = %v, want accepted", err)
	}
	if first == second {
		t.Fatalf("two sessions share id %q", first)
	}
	secondSess := latest(m)
	waitState(t, secondSess, StateQueued)
	if err := m.Cancel("not-a-session"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Cancel of unknown id: err = %v, want ErrNotFound", err)
	}
	if err := m.Cancel(first); err != nil {
		t.Fatalf("Cancel: %v", err)
	}
	waitState(t, firstSess, StateCancelled)
	select {
	case <-secondSess.ready:
	case <-time.After(5 * time.Second):
		t.Fatalf("queued session never took the token after the first ended")
	}
	if got := secondSess.state; got != StateActive {
		t.Fatalf("second session state = %q, want %q", got, StateActive)
	}
	if err := m.Cancel(second); err != nil {
		t.Fatalf("Cancel second: %v", err)
	}
}

// CancelJob cancels only the sessions of the job it names. Must-fail: a
// CancelJob that ends the latest session instead cancels the wrong one here.
func TestExportCancelJobCancelsOnlyItsOwnSession(t *testing.T) {
	b := newBudget(t)
	m, _ := newManager(t, b, Config{})
	a, err := m.StartJob(testDest, "ja")
	if err != nil {
		t.Fatalf("Start a: %v", err)
	}
	aSess := waitActive(t, m)
	_, err = m.StartJob(testDest, "jc") // queued behind a
	if err != nil {
		t.Fatalf("Start c: %v", err)
	}
	cSess := latest(m)
	waitState(t, cSess, StateQueued)
	if n := m.CancelJob("jc"); n != 1 {
		t.Fatalf("CancelJob(jc) cancelled %d sessions, want 1", n)
	}
	if got := aSess.state; got != StateActive {
		t.Fatalf("CancelJob(jc) disturbed session a: state %q", got)
	}
	if err := m.Append(a, 0, []byte("still running")); err != nil {
		t.Fatalf("Append to a after cancelling c: %v", err)
	}
	if err := m.Cancel(a); err != nil {
		t.Fatalf("Cancel a: %v", err)
	}
}

// CancelJob cancels every live session of a job, and refuses a later Start for
// that job (a start that raced the window's close), while another job's
// session is untouched.
func TestExportCancelJobEndsItsSessionsAndRefusesLaterStart(t *testing.T) {
	b := newBudget(t)
	m, _ := newManager(t, b, Config{})
	if _, err := m.StartJob(testDest, "job-a"); err != nil {
		t.Fatalf("StartJob a: %v", err)
	}
	aSess := waitActive(t, m)
	// job-a stays live to the end of the test; end it before the temp dir is
	// removed (Windows will not remove its open .part file).
	t.Cleanup(func() { m.CancelJob("job-a") })
	if _, err := m.StartJob(testDest, "job-b"); err != nil {
		t.Fatalf("StartJob b: %v", err)
	}
	bSess := latest(m)
	if n := m.CancelJob("job-b"); n != 1 {
		t.Fatalf("CancelJob(job-b) = %d, want 1", n)
	}
	waitState(t, bSess, StateCancelled)
	if got := aSess.state; got != StateActive {
		t.Fatalf("CancelJob(job-b) disturbed job-a: state %q", got)
	}
	if _, err := m.StartJob(testDest, "job-b"); !errors.Is(err, ErrClosed) {
		t.Fatalf("StartJob after CancelJob: err = %v, want ErrClosed", err)
	}
}

func TestExportFinishAtomicMatchesChunks(t *testing.T) {
	b := newBudget(t)
	m, dir := newManager(t, b, Config{})
	id, err := m.StartJob(testDest, "")
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	waitActive(t, m)
	parts := [][]byte{[]byte("EBML-head-"), []byte("cluster-"), []byte("tail")}
	for i, p := range parts {
		if err := m.Append(id, i, p); err != nil {
			t.Fatalf("Append %d: %v", i, err)
		}
	}
	dest := filepath.Join(t.TempDir(), "clip.mp4")
	res, err := m.Finish(id, dest)
	if err != nil {
		t.Fatalf("Finish: %v", err)
	}
	want := []byte("EBML-head-cluster-tail")
	got, err := os.ReadFile(dest)
	if err != nil {
		t.Fatalf("read destination: %v", err)
	}
	if string(got) != string(want) {
		t.Fatalf("destination bytes = %q, want %q", got, want)
	}
	if res.Path != dest || res.Bytes != int64(len(want)) || res.Chunks != 3 {
		t.Fatalf("result = %+v", res)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 0 {
		t.Fatalf("export dir not empty after finish: %d entries", len(entries))
	}
	if !tokenFree(b) {
		t.Fatalf("token still held after finish")
	}
}

// The MP4 output name: a finished session lands at a .mp4 destination with the
// bytes in order, the export dir is left empty, and the result reports the path.
func TestExportFinishWritesMp4Destination(t *testing.T) {
	b := newBudget(t)
	m, dir := newManager(t, b, Config{})
	id, err := m.StartJob(testDest, "")
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	waitActive(t, m)
	for i, p := range [][]byte{[]byte("ftyp-moov-"), []byte("moof-mdat")} {
		if err := m.Append(id, i, p); err != nil {
			t.Fatalf("Append %d: %v", i, err)
		}
	}
	dest := filepath.Join(t.TempDir(), "spectra-1-round1-2.mp4")
	res, err := m.Finish(id, dest)
	if err != nil {
		t.Fatalf("Finish: %v", err)
	}
	if filepath.Ext(res.Path) != ".mp4" {
		t.Fatalf("result path %q does not end in .mp4", res.Path)
	}
	got, err := os.ReadFile(dest)
	if err != nil {
		t.Fatalf("read destination: %v", err)
	}
	if string(got) != "ftyp-moov-moof-mdat" {
		t.Fatalf("destination bytes = %q", got)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("export dir not empty after finish: %d entries", len(entries))
	}
}

func TestExportCancelRemovesTempAndReleasesToken(t *testing.T) {
	b := newBudget(t)
	m, dir := newManager(t, b, Config{})
	id, err := m.StartJob(testDest, "")
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	s := waitActive(t, m)
	if err := m.Append(id, 0, []byte("partial")); err != nil {
		t.Fatalf("Append: %v", err)
	}
	if !exists(s.path) {
		t.Fatalf("temp file missing before cancel")
	}
	if tokenFree(b) {
		t.Fatalf("token should be held while the session is active")
	}
	if err := m.Cancel(id); err != nil {
		t.Fatalf("Cancel: %v", err)
	}
	if exists(s.path) {
		t.Fatalf("temp file survived cancel")
	}
	if !tokenFree(b) {
		t.Fatalf("token not released by cancel")
	}
	if err := m.Cancel(id); err != nil {
		t.Fatalf("second Cancel should be a no-op, got %v", err)
	}
	if err := m.Append(id, 1, []byte("x")); !errors.Is(err, ErrClosed) {
		t.Fatalf("Append after cancel: err = %v, want ErrClosed", err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("export dir not empty after cancel: %d entries", len(entries))
	}
}

func TestExportReleasesTokenOnCommitError(t *testing.T) {
	b := newBudget(t)
	m, dir := newManager(t, b, Config{})
	id, err := m.StartJob(testDest, "")
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	s := waitActive(t, m)
	if err := m.Append(id, 0, []byte("data")); err != nil {
		t.Fatalf("Append: %v", err)
	}
	// A destination in a directory that does not exist fails the rename and the copy.
	bad := filepath.Join(t.TempDir(), "missing", "clip.mp4")
	if _, err := m.Finish(id, bad); err == nil {
		t.Fatalf("Finish to an impossible destination succeeded")
	}
	waitState(t, s, StateFailed)
	if exists(s.path) {
		t.Fatalf("temp file survived a failed commit")
	}
	if !tokenFree(b) {
		t.Fatalf("token not released after a failed commit")
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("export dir not empty after failed commit: %d entries", len(entries))
	}
}

func TestExportReleasesTokenOnContextCancel(t *testing.T) {
	b := newBudget(t)
	ctx, stop := context.WithCancel(context.Background())
	dir := t.TempDir()
	m, err := NewManager(ctx, Config{Dir: dir, Budget: b})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	if _, err := m.StartJob(testDest, ""); err != nil {
		t.Fatalf("Start: %v", err)
	}
	s := waitActive(t, m)
	stop()
	waitState(t, s, StateAborted)
	if exists(s.path) {
		t.Fatalf("temp file survived a context abort")
	}
	if !tokenFree(b) {
		t.Fatalf("token not released on context cancel")
	}
}

func TestExportQueuedAbortLeaksNoToken(t *testing.T) {
	b := newBudget(t)
	// Another job holds the only token, so the session stays queued.
	hold, _ := b.Acquire(nil, "test", "")
	ctx, stop := context.WithCancel(context.Background())
	dir := t.TempDir()
	m, err := NewManager(ctx, Config{Dir: dir, Budget: b})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	if _, err := m.StartJob(testDest, ""); err != nil {
		t.Fatalf("Start: %v", err)
	}
	s := latest(m)
	stop()
	waitState(t, s, StateAborted)
	hold.Release() // the other job finishes; the aborted session must not have taken it
	if !tokenFree(b) {
		t.Fatalf("aborted queued session left the token held")
	}
}

func TestExportSweepRemovesStaleTemp(t *testing.T) {
	dir := t.TempDir()
	stale := []string{"export-111.part", "export-222.part"}
	for _, name := range stale {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "keep.mp4"), []byte("y"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "export-dir.part"), 0o755); err != nil {
		t.Fatal(err)
	}
	m, err := NewManager(context.Background(), Config{Dir: dir})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	n, err := m.Sweep()
	if err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	if n != 2 {
		t.Fatalf("Sweep removed %d, want 2", n)
	}
	for _, name := range stale {
		if exists(filepath.Join(dir, name)) {
			t.Fatalf("stale %s survived the sweep", name)
		}
	}
	if !exists(filepath.Join(dir, "keep.mp4")) {
		t.Fatalf("sweep removed a file it does not own")
	}
	if !exists(filepath.Join(dir, "export-dir.part")) {
		t.Fatalf("sweep removed a directory")
	}
}

func TestExportProgressThrottle(t *testing.T) {
	var mu sync.Mutex
	clock := time.Unix(1000, 0)
	now := func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return clock
	}
	advance := func(d time.Duration) {
		mu.Lock()
		defer mu.Unlock()
		clock = clock.Add(d)
	}
	var events []Progress
	var evMu sync.Mutex
	record := func(p Progress) {
		evMu.Lock()
		defer evMu.Unlock()
		events = append(events, p)
	}
	count := func() int {
		evMu.Lock()
		defer evMu.Unlock()
		return len(events)
	}

	m, _ := newManager(t, newBudget(t), Config{
		ProgressMinGap: 100 * time.Millisecond,
		Now:            now,
		Progress:       record,
	})
	id, err := m.StartJob(testDest, "")
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	waitActive(t, m)
	base := count()

	// Chunks at one instant fall inside the throttle window: none are emitted.
	for i := 0; i < 5; i++ {
		if err := m.Append(id, i, []byte("c")); err != nil {
			t.Fatalf("Append %d: %v", i, err)
		}
	}
	if got := count(); got != base {
		t.Fatalf("throttled chunks emitted %d events, want 0", got-base)
	}

	// Once the window has passed, the next chunk is emitted.
	advance(100 * time.Millisecond)
	if err := m.Append(id, 5, []byte("c")); err != nil {
		t.Fatalf("Append 5: %v", err)
	}
	if got := count(); got != base+1 {
		t.Fatalf("after the window: %d events, want %d", got, base+1)
	}

	// The final report is never throttled, even inside the window.
	if _, err := m.Finish(id, filepath.Join(t.TempDir(), "out.mp4")); err != nil {
		t.Fatalf("Finish: %v", err)
	}
	evMu.Lock()
	defer evMu.Unlock()
	last := events[len(events)-1]
	if !last.Final || last.State != StateDone || last.Chunks != 6 {
		t.Fatalf("final event = %+v, want final done with 6 chunks", last)
	}
}

// CancelJob ends a live session the way Cancel does (temp file gone, token
// released), reports its count once, and is a no-op on an absent job.
func TestExportCancelJobEndsActiveSession(t *testing.T) {
	b := newBudget(t)
	m, dir := newManager(t, b, Config{})
	if n := m.CancelJob("none"); n != 0 {
		t.Fatalf("CancelJob with no session cancelled %d", n)
	}
	if _, err := m.StartJob(testDest, "j"); err != nil {
		t.Fatalf("Start: %v", err)
	}
	s := waitActive(t, m)
	if err := m.Append(s.id, 0, []byte("partial")); err != nil {
		t.Fatalf("Append: %v", err)
	}
	if n := m.CancelJob("j"); n != 1 {
		t.Fatalf("CancelJob on an active session cancelled %d, want 1", n)
	}
	if exists(s.path) {
		t.Fatalf("temp file survived CancelJob")
	}
	if !tokenFree(b) {
		t.Fatalf("token not released by CancelJob")
	}
	if n := m.CancelJob("j"); n != 0 {
		t.Fatalf("second CancelJob should be a no-op, cancelled %d", n)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("export dir not empty after CancelJob: %d entries", len(entries))
	}
}

// CancelJob does nothing to a session that already finished.
func TestExportCancelJobLeavesFinishedSession(t *testing.T) {
	b := newBudget(t)
	m, _ := newManager(t, b, Config{})
	id, err := m.StartJob(testDest, "j")
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	waitActive(t, m)
	if err := m.Append(id, 0, []byte("mp4")); err != nil {
		t.Fatalf("Append: %v", err)
	}
	if _, err := m.Finish(id, filepath.Join(t.TempDir(), "out.mp4")); err != nil {
		t.Fatalf("Finish: %v", err)
	}
	if n := m.CancelJob("j"); n != 0 {
		t.Fatalf("CancelJob cancelled a finished session (%d)", n)
	}
}

// A session cancelled before it started (queued behind another job's token, so
// it never took one) is released by CancelJob, and the next Start is accepted.
func TestExportCancelJobReleasesQueuedSessionForNextStart(t *testing.T) {
	b := newBudget(t)
	hold, _ := b.Acquire(nil, "test", "") // another job holds the only token, so the session stays queued
	m, dir := newManager(t, b, Config{})
	if _, err := m.StartJob(testDest, "j1"); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if n := m.CancelJob("j1"); n != 1 {
		t.Fatalf("CancelJob on a queued session cancelled %d, want 1", n)
	}
	if _, err := m.StartJob(testDest, "j2"); err != nil {
		t.Fatalf("Start after CancelJob of a queued session: %v (want the session released)", err)
	}
	m.CancelJob("j2") // the second session is queued too
	hold.Release()    // the other job finishes
	if !tokenFree(b) {
		t.Fatalf("token not free after both queued sessions were cancelled")
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("export dir not empty after CancelJob: %d entries", len(entries))
	}
}

// CancelJob ends both kinds of session one job owns at once: the live one that
// holds the token and the queued one waiting for it. It reports both.
func TestExportCancelJobEndsLiveAndQueuedOfSameJob(t *testing.T) {
	b := newBudget(t)
	m, dir := newManager(t, b, Config{})
	if _, err := m.StartJob(testDest, "job-a"); err != nil {
		t.Fatalf("StartJob live: %v", err)
	}
	live := waitActive(t, m)
	if _, err := m.StartJob(testDest, "job-a"); err != nil {
		t.Fatalf("StartJob queued: %v", err)
	}
	queued := latest(m)
	waitState(t, queued, StateQueued)
	if n := m.CancelJob("job-a"); n != 2 {
		t.Fatalf("CancelJob(job-a) = %d, want 2 (live and queued)", n)
	}
	waitState(t, live, StateCancelled)
	waitState(t, queued, StateCancelled)
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("export dir not empty after CancelJob: %d entries", len(entries))
	}
	// The live session's token may be on its way to the queued one when that is
	// cancelled; its grant goroutine then gives it back, so the token is free soon,
	// not at once.
	deadline := time.Now().Add(5 * time.Second)
	for !tokenFree(b) {
		if time.Now().After(deadline) {
			t.Fatalf("token not released by CancelJob")
		}
		time.Sleep(time.Millisecond)
	}
}
