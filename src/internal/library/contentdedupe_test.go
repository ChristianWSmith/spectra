package library

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/extract"
	"github.com/ChristianWSmith/spectra/internal/models"
)

// gatedParse is a parser the duplicate tests can hold: its first call signals entered and then
// either waits for release (block), or fails (fail). Later calls parse normally.
type gatedParse struct {
	block   bool
	fail    bool
	entered chan struct{}
	release chan struct{}
	calls   atomic.Int32
	once    sync.Once
}

func newGatedParse(block, fail bool) *gatedParse {
	return &gatedParse{block: block, fail: fail, entered: make(chan struct{}), release: make(chan struct{})}
}

func (g *gatedParse) parse(ctx context.Context, r io.Reader, opts extract.ParseOptions) (*models.ExtractedMatch, error) {
	if g.calls.Add(1) == 1 {
		if g.fail {
			return nil, errors.New("parser gave up")
		}
		if g.block {
			g.once.Do(func() { close(g.entered) })
			select {
			case <-g.release:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
	}
	return prefixParse(ctx, r, opts)
}

// dupFiles writes one demo as a .dem and as a .dem.zst (the same content, different bytes) and
// returns their paths and the content hash they share.
func dupFiles(t *testing.T) (dem, zst, hash string) {
	t.Helper()
	payload := demoPayload()
	dir := t.TempDir()
	dem = filepath.Join(dir, "same.dem")
	zst = filepath.Join(dir, "same.dem.zst")
	if err := os.WriteFile(dem, payload, 0o644); err != nil {
		t.Fatalf("write dem: %v", err)
	}
	if err := os.WriteFile(zst, zstdBytes(t, payload), 0o644); err != nil {
		t.Fatalf("write zst: %v", err)
	}
	return dem, zst, sha256Hex(payload)
}

// dirEntries counts what a directory holds (a copy or a sidecar per import).
func dirEntries(t *testing.T, dir string) int {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read %s: %v", dir, err)
	}
	return len(entries)
}

// TestImportRefusesDuplicateWhileFirstIsParsing pins the claim: the first import has its match row
// and its raw sha but no identity row yet (it is still parsing). A second file with the same
// content, in either compression, is refused with the first match's id before it is copied or
// parsed, and the first import still finishes.
func TestImportRefusesDuplicateWhileFirstIsParsing(t *testing.T) {
	dem, zst, _ := dupFiles(t)
	for _, order := range [][2]string{{dem, zst}, {zst, dem}} {
		first, second := order[0], order[1]
		g := newGatedParse(true, false)
		im, st := newTestImporterWith(t, Options{Parse: g.parse, Concurrency: func() int { return 2 }, CopyEnabled: func() bool { return true }})
		firstJob := im.Enqueue([]string{first})[0]
		<-g.entered
		firstMatch := jobByID(t, st, firstJob).MatchID
		copiesBefore := dirEntries(t, im.copyDir)
		sidecarsBefore := dirEntries(t, im.sidecarDir)

		secondJob := im.Enqueue([]string{second})[0]
		job := waitStatus(t, st, secondJob, models.JobFailed)
		if want := "already imported (match " + itoa(firstMatch) + ")"; job.Error != want {
			t.Errorf("second import (%s) error = %q, want %q", filepath.Base(second), job.Error, want)
		}
		if n := dirEntries(t, im.copyDir); n != copiesBefore {
			t.Errorf("refused import left a copy: %d entries, want %d", n, copiesBefore)
		}
		if n := dirEntries(t, im.sidecarDir); n != sidecarsBefore {
			t.Errorf("refused import left a sidecar: %d entries, want %d", n, sidecarsBefore)
		}
		if got := g.calls.Load(); got != 1 {
			t.Errorf("parser ran %d times, want 1 (the refused import must not parse)", got)
		}

		close(g.release)
		waitStatus(t, st, firstJob, models.JobDone)
	}
}

// TestImportRefusesDuplicateAfterFirstFinishes pins the identity row as the later check: once the
// first import has written its identity, a second copy of the content is refused by it.
func TestImportRefusesDuplicateAfterFirstFinishes(t *testing.T) {
	dem, zst, hash := dupFiles(t)
	im, st := newTestImporterWith(t, Options{Parse: prefixParse, CopyEnabled: func() bool { return false }})
	firstMatch := importAndWait(t, im, st, dem)
	if ids, err := st.MatchIDsOfHash(hash); err != nil || len(ids) != 1 || ids[0] != firstMatch {
		t.Fatalf("MatchIDsOfHash after the first import = %v, %v; want [%d]", ids, err, firstMatch)
	}
	job := waitStatus(t, st, im.Enqueue([]string{zst})[0], models.JobFailed)
	if want := "already imported (match " + itoa(firstMatch) + ")"; job.Error != want {
		t.Errorf("error = %q, want %q", job.Error, want)
	}
}

// TestImportRefusesSameContentEnqueuedTogether pins the gate: three files of one demo (a .dem, a
// .dem.zst and a copy of the .dem at another path) are queued together with two workers. Exactly
// one imports; the other two are refused as already imported.
func TestImportRefusesSameContentEnqueuedTogether(t *testing.T) {
	dem, zst, _ := dupFiles(t)
	copyPath := filepath.Join(t.TempDir(), "again.dem")
	if err := os.Link(dem, copyPath); err != nil {
		t.Fatalf("link dem: %v", err)
	}
	im, st := newTestImporterWith(t, Options{Parse: prefixParse, Concurrency: func() int { return 3 }, CopyEnabled: func() bool { return true }})
	ids := im.Enqueue([]string{dem, zst, copyPath})

	done, refused := 0, 0
	for _, id := range ids {
		deadline := time.Now().Add(20 * time.Second)
		var job models.Job
		for time.Now().Before(deadline) {
			job = jobByID(t, st, id)
			if job.Status == models.JobDone || job.Status == models.JobFailed {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		switch {
		case job.Status == models.JobDone:
			done++
		case job.Status == models.JobFailed && strings.HasPrefix(job.Error, "already imported (match "):
			refused++
		default:
			t.Errorf("job %d = status %q error %q, want done or already imported", id, job.Status, job.Error)
		}
	}
	if done != 1 || refused != 2 {
		t.Errorf("done %d refused %d, want done 1 refused 2", done, refused)
	}
	if n := dirEntries(t, im.copyDir); n != 1 {
		t.Errorf("copies in the managed dir = %d, want 1", n)
	}
}

// TestFailedImportLeavesNoClaim pins that a failed import gives up its claim: the parse fails, and
// the same content in the other compression is then imported normally.
func TestFailedImportLeavesNoClaim(t *testing.T) {
	dem, zst, _ := dupFiles(t)
	g := newGatedParse(false, true)
	im, st := newTestImporterWith(t, Options{Parse: g.parse, CopyEnabled: func() bool { return false }})
	waitStatus(t, st, im.Enqueue([]string{dem})[0], models.JobFailed)
	importAndWait(t, im, st, zst)
}

// TestCancelledImportLeavesNoClaim pins the same for a cancel while the parse runs.
func TestCancelledImportLeavesNoClaim(t *testing.T) {
	dem, zst, _ := dupFiles(t)
	g := newGatedParse(true, false)
	im, st := newTestImporterWith(t, Options{Parse: g.parse, CopyEnabled: func() bool { return false }})
	jobID := im.Enqueue([]string{dem})[0]
	<-g.entered
	if err := im.Cancel(jobID); err != nil {
		t.Fatalf("Cancel: %v", err)
	}
	waitStatus(t, st, jobID, models.JobCancelled)
	importAndWait(t, im, st, zst)
}

// TestReprocessIsNeverRefusedAgainstItself pins that a reprocess skips the duplicate checks: the
// stored match's own content is its identity, and a reprocess of the same file (either compression)
// runs.
func TestReprocessIsNeverRefusedAgainstItself(t *testing.T) {
	dem, zst, _ := dupFiles(t)
	im, st := newTestImporterWith(t, Options{Parse: prefixParse, CopyEnabled: func() bool { return false }})
	id := importAndWait(t, im, st, dem)
	reID, err := im.Reprocess(id)
	if err != nil {
		t.Fatalf("Reprocess: %v", err)
	}
	waitStatus(t, st, reID, models.JobDone)

	// The same content now in the stored file's place, compressed: still the match's own data.
	zstBytes, err := os.ReadFile(zst)
	if err != nil {
		t.Fatalf("read zst: %v", err)
	}
	if err := os.WriteFile(dem, zstBytes, 0o644); err != nil {
		t.Fatalf("rewrite dem as zst: %v", err)
	}
	reID, err = im.Reprocess(id)
	if err != nil {
		t.Fatalf("Reprocess re-compressed: %v", err)
	}
	waitStatus(t, st, reID, models.JobDone)
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

// TestSHAGateLockAllHasNoDeadlock pins the two-key admission: callers taking the same two hashes
// in opposite argument orders, and a key repeated in one call, all finish (the keys are taken in
// one global order).
func TestSHAGateLockAllHasNoDeadlock(t *testing.T) {
	g := newSHAGate()
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			release := g.lockAll("raw", "content")
			release()
		}()
		go func() {
			defer wg.Done()
			release := g.lockAll("content", "raw", "content")
			release()
		}()
	}
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("overlapping lockAll calls deadlocked")
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.entries) != 0 {
		t.Errorf("%d gate entries left after every release", len(g.entries))
	}
}
