package writeback

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// The journal tests open real files in a temp dir: the durability
// behavior (torn tails, fsync ordering, spill files) only exists on
// disk. They never touch a database — the store's replay wiring lands
// with step 3.5.

// testJournalPath returns a fresh directory and the journal path inside
// it (the spill directory then defaults to <dir>/wbj, the plan's
// layout).
func testJournalPath(t *testing.T) (dir, path string) {
	t.Helper()
	dir = t.TempDir()
	return dir, filepath.Join(dir, "spectra.wbj")
}

// pattern fills n bytes with a deterministic, mildly compressible
// pattern — compressible enough that the zstd spill is smaller than the
// raw payload, distinct enough that a swapped payload fails comparison.
func pattern(n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(i/7 + i%251)
	}
	return b
}

// appendRecord stages rec and waits for its group commit — the
// append-and-wait the tests need. Production keeps only the two-phase
// Queue form (the writer stages under its lock and waits after), so the
// convenience wrapper lives here, in the tests.
func appendRecord(t *testing.T, j *Journal, seq uint64, tenant string, rec Record) error {
	t.Helper()
	wait, err := j.Queue(seq, tenant, rec)
	if err != nil {
		return err
	}
	return wait()
}

// nthIndex returns the offset of the nth (0-based) occurrence of sub in
// b, or -1.
func nthIndex(b []byte, sub string, n int) int {
	from := 0
	for i := 0; i <= n; i++ {
		idx := bytes.Index(b[from:], []byte(sub))
		if idx < 0 {
			return -1
		}
		if i == n {
			return from + idx
		}
		from += idx + len(sub)
	}
	return -1
}

func TestJournalRoundTrip(t *testing.T) {
	dir, path := testJournalPath(t)
	j, err := OpenJournal(JournalOptions{Path: path})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	// Open creates the journal file and the spill directory up front:
	// an acknowledgement later only appends to what already exists.
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("journal file: %v", err)
	}
	if fi, err := os.Stat(filepath.Join(dir, "wbj")); err != nil || !fi.IsDir() {
		t.Fatalf("spill dir: %v", err)
	}

	want := []Record{
		{Kind: "rename", Version: 1, Key: "component:1", Payload: []byte(`{"name":"old"}`)},
		{Kind: "rename", Version: 1, Key: "component:2", Payload: []byte(`{"name":"new"}`)},
		{Kind: "delete", Version: 1, Key: "query:7", Payload: []byte(`{"id":7}`)},
	}
	for i, rec := range want {
		if err := appendRecord(t, j, uint64(i+1), "tests", rec); err != nil {
			t.Fatalf("append %d: %v", i+1, err)
		}
	}
	// An out-of-order seq is refused: the file is written in call
	// order, and replay must read seq order.
	if err := appendRecord(t, j, 1, "tests", Record{Kind: "rename"}); err == nil {
		t.Error("re-using seq 1 was accepted")
	}
	// A record with no kind is refused before it reaches the file.
	if err := appendRecord(t, j, 4, "tests", Record{}); err == nil {
		t.Error("a record with no kind was accepted")
	}
	if err := j.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	j2, err := OpenJournal(JournalOptions{Path: path})
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	got := j2.Records()
	if len(got) != len(want) {
		t.Fatalf("replay read %d records, want %d", len(got), len(want))
	}
	for i, rec := range want {
		g := got[i]
		if g.Seq != uint64(i+1) || g.Tenant != "tests" || g.Kind != rec.Kind ||
			g.Version != rec.Version || g.Key != rec.Key || g.Spilled ||
			!bytes.Equal(g.Payload, rec.Payload) {
			t.Errorf("record %d = %+v, want seq=%d tenant=tests kind=%s version=%d key=%s payload=%s",
				i, g, i+1, rec.Kind, rec.Version, rec.Key, rec.Payload)
		}
	}
	// Close is idempotent, and an append after it is refused.
	if err := j2.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	if err := j2.Close(); err != nil {
		t.Fatalf("second close: %v", err)
	}
	if err := appendRecord(t, j2, 4, "tests", Record{Kind: "rename"}); !errors.Is(err, ErrJournalClosed) {
		t.Errorf("append after close = %v, want ErrJournalClosed", err)
	}
}

func TestJournalTornTailTruncatedAtOpen(t *testing.T) {
	_, path := testJournalPath(t)
	j, err := OpenJournal(JournalOptions{Path: path})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if err := appendRecord(t, j, 1, "tests", Record{Kind: "rename", Payload: []byte(`{"a":1}`)}); err != nil {
		t.Fatalf("append 1: %v", err)
	}
	if err := appendRecord(t, j, 2, "tests", Record{Kind: "rename", Payload: []byte(`{"a":2}`)}); err != nil {
		t.Fatalf("append 2: %v", err)
	}
	if err := j.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	st, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	completeSize := st.Size()

	// A third record, then a crash mid-append of it: chop its tail off.
	j, err = OpenJournal(JournalOptions{Path: path})
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	if err := appendRecord(t, j, 3, "tests", Record{Kind: "rename", Payload: []byte(`{"a":3}`)}); err != nil {
		t.Fatalf("append 3: %v", err)
	}
	if err := j.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	st, err = os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if err := os.Truncate(path, st.Size()-4); err != nil {
		t.Fatalf("tear: %v", err)
	}

	// Open ignores the partial record and cuts the file back to the end
	// of the last valid one, before any append can follow the garbage.
	j2, err := OpenJournal(JournalOptions{Path: path})
	if err != nil {
		t.Fatalf("open torn journal: %v", err)
	}
	recs := j2.Records()
	if len(recs) != 2 || recs[0].Seq != 1 || recs[1].Seq != 2 {
		t.Fatalf("replay read %d records, want the two complete ones", len(recs))
	}
	st, err = os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if st.Size() != completeSize {
		t.Errorf("file is %d bytes after the cut, want %d (end of record 2)", st.Size(), completeSize)
	}

	// The torn record's seq may be reused — nothing of it is left.
	if err := appendRecord(t, j2, 3, "tests", Record{Kind: "rename", Payload: []byte(`{"a":3,"retry":true}`)}); err != nil {
		t.Fatalf("append reused seq 3: %v", err)
	}
	if err := j2.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	j3, err := OpenJournal(JournalOptions{Path: path})
	if err != nil {
		t.Fatalf("reopen after reuse: %v", err)
	}
	recs = j3.Records()
	if len(recs) != 3 {
		t.Fatalf("replay read %d records, want 3", len(recs))
	}
	if !bytes.Equal(recs[2].Payload, []byte(`{"a":3,"retry":true}`)) {
		t.Errorf("record 3 payload = %s", recs[2].Payload)
	}
	if err := j3.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
}

func TestJournalCRCMismatchStopsReplay(t *testing.T) {
	_, path := testJournalPath(t)
	j, err := OpenJournal(JournalOptions{Path: path})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	for i := 1; i <= 3; i++ {
		if err := appendRecord(t, j, uint64(i), "tests", Record{Kind: "rename", Payload: []byte(`{"n":1}`)}); err != nil {
			t.Fatalf("append %d: %v", i, err)
		}
	}
	if err := j.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	// Flip a byte inside record 2's payload string: the body still
	// parses (so the error can name the record) but its crc32c no
	// longer matches.
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	pos := nthIndex(data, `"payload":"`, 1)
	if pos < 0 {
		t.Fatal("second payload not found in the journal")
	}
	pos += len(`"payload":"`)
	if data[pos] == 'A' {
		data[pos] = 'B'
	} else {
		data[pos] = 'A'
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatalf("corrupt: %v", err)
	}

	_, err = OpenJournal(JournalOptions{Path: path})
	if err == nil {
		t.Fatal("a crc mismatch did not stop replay")
	}
	if !strings.Contains(err.Error(), "seq=2") {
		t.Errorf("error does not name the record: %v", err)
	}
	// The journal stays intact: the failed open wrote nothing.
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if !bytes.Equal(data, after) {
		t.Error("the journal was modified by the failed open")
	}
}

func TestJournalGroupCommitReleasesEveryWaiter(t *testing.T) {
	_, path := testJournalPath(t)
	// A wide window makes the grouping deterministic: every record
	// staged within it joins one batch, and the batch is one fsync.
	// It is wide because the box is shared — a starved goroutine must
	// not miss the window and turn the grouping into a flake.
	j, err := OpenJournal(JournalOptions{Path: path, CommitWindow: 1500 * time.Millisecond})
	if err != nil {
		t.Fatalf("open: %v", err)
	}

	const n = 32
	var (
		mu    sync.Mutex // the caller's seq-assignment lock (the writer's enqueue lock in production)
		seq   uint64
		waits = make([]func() error, n)
		wg    sync.WaitGroup
	)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			mu.Lock()
			seq++
			s := seq
			wait, err := j.Queue(s, "tests", Record{Kind: "rename", Payload: []byte(`{"n":1}`)})
			mu.Unlock()
			if err != nil {
				t.Errorf("queue %d: %v", s, err)
				return
			}
			waits[i] = wait
		}(i)
	}
	wg.Wait()

	// Every waiter is released by the one group commit, and the file
	// holds all of them.
	var awg sync.WaitGroup
	for i, wait := range waits {
		if wait == nil {
			continue // queue failed; already reported
		}
		awg.Add(1)
		go func(i int, wait func() error) {
			defer awg.Done()
			if err := wait(); err != nil {
				t.Errorf("wait %d: %v", i, err)
			}
		}(i, wait)
	}
	awg.Wait()
	if got := j.syncs.Load(); got != 1 {
		t.Errorf("group commit: %d fsyncs for %d staged records, want 1", got, n)
	}
	if got := len(j.Records()); got != n {
		t.Errorf("journal holds %d records, want %d", got, n)
	}
	if err := j.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	// The batch survived: a reopen validates every record.
	j2, err := OpenJournal(JournalOptions{Path: path})
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	if got := len(j2.Records()); got != n {
		t.Errorf("replay read %d records, want %d", got, n)
	}
	if err := j2.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
}

func TestJournalTrimRemovesAppliedPrefix(t *testing.T) {
	dir, path := testJournalPath(t)
	spillDir := filepath.Join(dir, "wbj")
	j, err := OpenJournal(JournalOptions{Path: path})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	// 1 inline, 2 spilled (applied), 3 inline, 4 spilled (still
	// pending): the trim must keep 3 and 4 with their spill files.
	if err := appendRecord(t, j, 1, "tests", Record{Kind: "rename", Payload: []byte(`{"n":1}`)}); err != nil {
		t.Fatalf("append 1: %v", err)
	}
	if err := appendRecord(t, j, 2, "tests", Record{Kind: "import", Payload: pattern(SpillThreshold + 1)}); err != nil {
		t.Fatalf("append 2: %v", err)
	}
	if err := appendRecord(t, j, 3, "tests", Record{Kind: "rename", Payload: []byte(`{"n":3}`)}); err != nil {
		t.Fatalf("append 3: %v", err)
	}
	if err := appendRecord(t, j, 4, "tests", Record{Kind: "import", Payload: pattern(SpillThreshold + 1)}); err != nil {
		t.Fatalf("append 4: %v", err)
	}
	for _, seq := range []uint64{2, 4} {
		if _, err := os.Stat(spillPath(spillDir, seq)); err != nil {
			t.Fatalf("spill file for seq %d: %v", seq, err)
		}
	}

	// A trim below every record is a no-op.
	if err := j.Trim(0); err != nil {
		t.Fatalf("trim 0: %v", err)
	}
	if got := len(j.Records()); got != 4 {
		t.Fatalf("trim(0) left %d records, want 4", got)
	}
	// Trim the applied prefix 1..2.
	if err := j.Trim(2); err != nil {
		t.Fatalf("trim 2: %v", err)
	}
	got := j.Records()
	if len(got) != 2 || got[0].Seq != 3 || got[1].Seq != 4 {
		t.Fatalf("after trim the journal holds %+v, want seqs 3 and 4", got)
	}
	if _, err := os.Stat(spillPath(spillDir, 2)); !os.IsNotExist(err) {
		t.Errorf("spill file for applied seq 2 still exists (err=%v)", err)
	}
	if _, err := os.Stat(spillPath(spillDir, 4)); err != nil {
		t.Errorf("spill file for pending seq 4: %v", err)
	}
	if err := j.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	// Reopen: the cut is clean (no record 1 or 2 bytes remain), record
	// 4's payload still round-trips, and a new append follows the cut
	// without hitting garbage.
	j2, err := OpenJournal(JournalOptions{Path: path})
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	recs := j2.Records()
	if len(recs) != 2 || recs[0].Seq != 3 || recs[1].Seq != 4 {
		t.Fatalf("replay read %+v, want seqs 3 and 4", recs)
	}
	if !bytes.Equal(recs[1].Payload, pattern(SpillThreshold+1)) {
		t.Error("record 4's spilled payload did not round-trip through the trim")
	}
	if err := appendRecord(t, j2, 5, "tests", Record{Kind: "rename", Payload: []byte(`{"n":5}`)}); err != nil {
		t.Fatalf("append after trim: %v", err)
	}
	if err := j2.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	j3, err := OpenJournal(JournalOptions{Path: path})
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	recs = j3.Records()
	if len(recs) != 3 || recs[2].Seq != 5 {
		t.Fatalf("after append, replay read %+v, want seqs 3, 4 and 5", recs)
	}
	if err := j3.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
}

func TestSyncDirAcceptsADirectory(t *testing.T) {
	// The Unix twin fsyncs the directory (the POSIX durability point
	// for a new name); the Windows twin is a documented no-op (plan 4.5
	// item 3). Both answer nil for a directory that exists.
	if err := syncDir(t.TempDir()); err != nil {
		t.Errorf("syncDir: %v", err)
	}
}
