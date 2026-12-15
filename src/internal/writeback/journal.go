package writeback

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
)

// The journal is the durable class's commit point (write-back plan 4.5
// item 3): before a Durable op's caller is acknowledged, its record is
// in the journal file and fsynced, so a crash after the acknowledgement
// replays the op at the next Open and loses nothing. Its layout:
//
//	offset 0: an 8-byte magic, then the u32 format version (little
//	          endian) — 12 header bytes, written and synced once when
//	          the file is created;
//	then:     records of u32 body length | u32 crc32c(body) | body,
//	          the body a JSON object (journalBody).
//
// Durable ops never supersede each other, so every record is replayed in
// file order; a record's seq therefore only ever grows, which the reader
// pins and Queue refuses to break. The package does not import
// internal/store: the store reads writeback_applied and drives this
// type, never the other way round.
const (
	// journalVersion is the format version the header carries. A file
	// with any other version is refused, never rewritten (plan: every
	// contract sits at its baseline until the first release).
	journalVersion uint32 = 1
	// journalHeaderLen is the 8-byte magic plus the u32 version.
	journalHeaderLen = 12
	// recordHeadLen is a record's u32 body length plus its u32 crc32c.
	recordHeadLen = 8
)

// journalMagic marks the file. Whose first bytes differ is refused,
// never rewritten: something else owns it.
var journalMagic = [8]byte{'S', 'P', 'E', 'C', 'T', 'R', 'A', 'W'}

// crc32cTable is the record and spill checksum: the Castagnoli
// polynomial, "crc32c" — the CRC the plan names for both.
var crc32cTable = crc32.MakeTable(crc32.Castagnoli)

// defaultCommitWindow is how long the appender collects appends before
// it writes (plan 4.5 item 3: "up to 2 ms"). It is the group-commit
// latency every durable acknowledgement pays, on top of the fsync it
// waits for; tests widen it to make the grouping deterministic.
const defaultCommitWindow = 2 * time.Millisecond

// ErrJournalClosed is returned by a Queue or Trim on a closed journal.
var ErrJournalClosed = errors.New("writeback: journal is closed")

// DurableSink is the journal surface a Durable op's acknowledgement path
// needs (plan 4.5 item 3): stage the record, then wait for its
// durability before the caller is released. *Journal implements it. The
// writer-side wiring — an Options field consulted in Enqueue, which
// assigns the seq — belongs to the record-kinds step and owns writer.go;
// this interface lives here so that step depends only on this file.
type DurableSink interface {
	Queue(seq uint64, tenant string, rec Record) (wait func() error, err error)
}

// JournalRecord is one validated journal record: the serializable form
// of a Durable op (op.go's Record) plus its sequence number and tenant.
// Payload is the record's data — inline as stored, or decompressed from
// its spill file for a record read at open (see Records).
type JournalRecord struct {
	Seq     uint64
	Tenant  string
	Kind    string
	Version int
	Key     string
	Payload []byte
	Spilled bool
}

// journalBody is the JSON body of one record (plan 4.5 item 3):
// {seq, tenant, kind, version, key, payload | spill}. Payload and the
// spill fields are mutually exclusive: a spilled record carries only
// spill_len and spill_crc, describing wbj/<seq>.bin.
type journalBody struct {
	Seq      uint64 `json:"seq"`
	Tenant   string `json:"tenant"`
	Kind     string `json:"kind"`
	Version  int    `json:"version"`
	Key      string `json:"key,omitempty"`
	Payload  []byte `json:"payload,omitempty"`
	Spill    bool   `json:"spill,omitempty"`
	SpillLen int64  `json:"spill_len,omitempty"`
	SpillCRC uint32 `json:"spill_crc,omitempty"`
}

// jrec is one record as the journal holds it: what replay reads, plus
// the file bookkeeping Trim needs. The payload of a record queued after
// open is never held — its bytes are already in the file.
type jrec struct {
	JournalRecord
	spillLen int64
	spillCRC uint32
	// end is the file offset after this record's frame, and written
	// says the frame is in the file (true for every record read at
	// open). Both are only read or written under the journal's mutex.
	end     int64
	written bool
}

// jtask is one unit of the appender's queue: a record frame to write
// (frame != nil), or a trim (frame == nil). The appender sets err and
// then closes done, so a wait may be called more than once.
type jtask struct {
	frame []byte
	rec   *jrec
	trim  bool
	upTo  uint64
	done  chan struct{}
	err   error
}

func (t *jtask) wait() error {
	<-t.done
	return t.err
}

// JournalOptions configures OpenJournal.
type JournalOptions struct {
	// Path is the journal file — <data dir>/spectra.wbj. It is created
	// if absent, and its directory entry made durable, at open: an
	// acknowledgement only ever appends to an existing file and never
	// depends on a new directory entry (plan 4.5 item 3).
	Path string
	// SpillDir holds spilled payloads as <seq>.bin (plan 4.5 item 3).
	// Empty means the wbj directory beside Path — the plan's layout.
	SpillDir string
	// DurableSeq is writeback_applied.durable_seq as the store last
	// read it (step 3.5 reads it before opening the journal). Spill
	// files at or below it belong to ops already applied and are
	// removed as orphans at open; nothing else about the database
	// reaches this package.
	DurableSeq uint64
	// CommitWindow is how long the appender collects appends before it
	// writes and fsyncs one batch (0 = defaultCommitWindow, the plan's
	// 2 ms).
	CommitWindow time.Duration
}

// Journal is the append-only durable log plus its spill directory. One
// appender goroutine group-commits: it collects queued frames for up to
// the commit window, writes them, fsyncs once and releases every waiter
// of the batch (plan 4.5 item 3). See Queue/Append for the ordering
// contract and Close for shutdown.
type Journal struct {
	spills *spillStore
	window time.Duration
	f      *os.File

	// syncs counts fsyncs of the journal file — the group-commit tests
	// read it to prove several acknowledgements shared one.
	syncs atomic.Uint64

	mu sync.Mutex
	// recs holds every record known to this open, in seq order (open
	// records first, then queued ones). Records and Trim's cut point
	// both read it under mu.
	recs    []*jrec
	pending []*jtask
	lastSeq uint64 // highest seq ever queued; Trim never lowers it
	closed  bool
	failErr error // sticky: the first write/fsync failure

	// off is the file offset after the last written record, and the
	// appender's alone: open sets it before the goroutine starts, and
	// only the appender writes frames or trims.
	off int64

	wake chan struct{}
	wg   sync.WaitGroup
}

// OpenJournal opens the journal at opts.Path, creating it if needed, and
// returns it ready to append. It validates every record (framing, crc32c,
// JSON, a strictly increasing seq), removes a torn tail by truncating
// back to the end of the last valid record, validates the spill files of
// the records replay will read, and deletes every orphan spill file —
// one with no record, or one at or below opts.DurableSeq (plan 3.2). A
// refusal leaves the journal byte-for-byte as it was; the appender
// starts only once all of that is done, so no append can follow garbage.
func OpenJournal(opts JournalOptions) (*Journal, error) {
	if opts.Path == "" {
		return nil, errors.New("writeback: journal: no path")
	}
	if opts.SpillDir == "" {
		opts.SpillDir = filepath.Join(filepath.Dir(opts.Path), "wbj")
	}
	if opts.CommitWindow <= 0 {
		opts.CommitWindow = defaultCommitWindow
	}

	f, err := openJournalFile(opts.Path)
	if err != nil {
		return nil, err
	}
	fail := func(err error) (*Journal, error) {
		_ = f.Close()
		return nil, err
	}

	recs, end, torn, err := readJournalRecords(f)
	if err != nil {
		return fail(err)
	}
	spills, err := newSpillStore(opts.SpillDir)
	if err != nil {
		return fail(fmt.Errorf("writeback: journal: spill dir: %w", err))
	}
	// Validate the spill files of the records replay reads BEFORE
	// anything is modified: a refusal here leaves the journal untouched
	// (plan 4.5 item 3: "Open refuses with an error naming the record.
	// The journal stays intact.").
	keep := make(map[uint64]bool)
	for _, r := range recs {
		if !r.Spilled || r.Seq <= opts.DurableSeq {
			continue // applied: its spill file is removed as an orphan below
		}
		keep[r.Seq] = true
		data, rerr := spills.read(r.Seq, r.spillLen, r.spillCRC)
		if rerr != nil {
			_ = spills.close()
			return fail(fmt.Errorf("writeback: journal record seq=%d (kind %q): %w", r.Seq, r.Kind, rerr))
		}
		r.Payload = data
	}
	// A torn tail is a record whose append never completed: it was never
	// acknowledged, so its seq may be reused (plan 4.5 item 4) — cut it
	// away before any append can follow the garbage.
	if torn {
		if err := f.Truncate(end); err != nil {
			_ = spills.close()
			return fail(fmt.Errorf("writeback: journal: truncate torn tail: %w", err))
		}
		if err := f.Sync(); err != nil {
			_ = spills.close()
			return fail(fmt.Errorf("writeback: journal: fsync torn tail: %w", err))
		}
	}
	// Every spill file no record above durable_seq references is an
	// orphan: a crash between the file and the record that commits it,
	// a torn tail's file, or an applied op's leftover (plan 4.5 item 3).
	if err := spills.clean(keep); err != nil {
		_ = spills.close()
		return fail(fmt.Errorf("writeback: journal: orphan spills: %w", err))
	}

	j := &Journal{
		spills: spills,
		window: opts.CommitWindow,
		f:      f,
		recs:   recs,
		off:    end,
		wake:   make(chan struct{}, 1),
	}
	if n := len(recs); n > 0 {
		j.lastSeq = recs[n-1].Seq
	}
	j.wg.Add(1)
	go j.appender()
	return j, nil
}

// Queue stages rec for seq and returns a wait function that blocks until
// the record is in the file and fsynced — the acknowledgement comes
// after that fsync, and concurrent acknowledgements share one (plan 4.5
// item 3's group commit).
//
// Queue order is file order, so the caller serializes its sequence
// assignment with this call: hold the same lock around "assign seq" and
// Queue, then call the returned wait after releasing it. Queue itself
// does no waiting beyond the spill file's own durability for a large
// payload, which is what lets several staged records collect into one
// group commit. An out-of-order seq (see Append) is refused, and so is a
// call after Close or after a write failure.
func (j *Journal) Queue(seq uint64, tenant string, rec Record) (wait func() error, err error) {
	if seq == 0 {
		return nil, errors.New("writeback: journal: record has no sequence number")
	}
	if rec.Kind == "" {
		return nil, errors.New("writeback: journal: record has no kind")
	}
	// Check before any I/O: a refused seq must not touch a spill file
	// a record of that same seq may already own.
	if err := j.queueCheck(seq); err != nil {
		return nil, err
	}

	// The version comes from the registry, never the caller (plan 3.3):
	// a record that does not carry one is stamped here; an intentional
	// version (a forged old-version record, the upgrade fixture) is
	// left as given.
	if rec.Version == 0 {
		if v, ok := KindVersion(rec.Kind); ok {
			rec.Version = v
		}
	}
	body := journalBody{Seq: seq, Tenant: tenant, Kind: rec.Kind, Version: rec.Version, Key: rec.Key}
	spilled := false
	if len(rec.Payload) > SpillThreshold {
		// The payload goes to wbj/<seq>.bin first: the spill file must
		// be durable before the record naming it is written (plan 4.5
		// item 3), and the record — not the file's name — is the
		// commit point, hence no tmp+rename (see spill.go).
		sp, serr := j.spills.write(seq, rec.Payload)
		if serr != nil {
			return nil, fmt.Errorf("writeback: journal: spill record seq=%d: %w", seq, serr)
		}
		body.Spill, body.SpillLen, body.SpillCRC = true, sp.length, sp.crc
		spilled = true
	} else {
		body.Payload = rec.Payload
	}
	frame, err := encodeFrame(&body)
	if err != nil {
		return nil, fmt.Errorf("writeback: journal: encode record seq=%d: %w", seq, err)
	}

	t := &jtask{
		frame: frame,
		rec: &jrec{
			JournalRecord: JournalRecord{
				Seq: seq, Tenant: tenant, Kind: rec.Kind,
				Version: rec.Version, Key: rec.Key, Spilled: spilled,
			},
			spillLen: body.SpillLen,
			spillCRC: body.SpillCRC,
		},
		done: make(chan struct{}),
	}
	j.mu.Lock()
	// Re-check under the lock: the state may have moved between the
	// first check and here (Close, a failure, a contract-breaking
	// concurrent Queue).
	switch {
	case j.closed:
		j.mu.Unlock()
		if spilled {
			_ = j.spills.remove(seq)
		}
		return nil, ErrJournalClosed
	case j.failErr != nil:
		e := j.failErr
		j.mu.Unlock()
		if spilled {
			_ = j.spills.remove(seq)
		}
		return nil, fmt.Errorf("writeback: journal: %w", e)
	case seq <= j.lastSeq:
		e := fmt.Errorf("writeback: journal: record seq=%d does not follow seq=%d", seq, j.lastSeq)
		j.mu.Unlock()
		if spilled {
			_ = j.spills.remove(seq)
		}
		return nil, e
	}
	j.lastSeq = seq
	j.recs = append(j.recs, t.rec)
	j.pending = append(j.pending, t)
	j.mu.Unlock()
	j.signal()
	return t.wait, nil
}

// queueCheck is Queue's fast pre-check (state plus ordering), before any
// I/O spends work a refusal would throw away.
func (j *Journal) queueCheck(seq uint64) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	switch {
	case j.closed:
		return ErrJournalClosed
	case j.failErr != nil:
		return fmt.Errorf("writeback: journal: %w", j.failErr)
	case seq <= j.lastSeq:
		return fmt.Errorf("writeback: journal: record seq=%d does not follow seq=%d", seq, j.lastSeq)
	}
	return nil
}

// Records returns the journal's records in seq order: those read at
// open, plus anything queued since. A record read at open carries its
// payload — inline as stored, or decompressed from its spill file; a
// record at or below durable_seq whose spill was removed as applied
// carries none, because replay skips it anyway. That payload is what
// replay reads (plan 3.5 step 4). A record queued after open also
// carries none: its bytes are already in the file and its caller had
// them. Returned payload slices are shared with the journal — do not
// modify them.
func (j *Journal) Records() []JournalRecord {
	j.mu.Lock()
	defer j.mu.Unlock()
	out := make([]JournalRecord, len(j.recs))
	for i, r := range j.recs {
		out[i] = r.JournalRecord
	}
	return out
}

// Trim removes every record at or below upToSeq — the applied prefix —
// from the journal file and deletes their spill files (plan 4.5 item 4:
// "The journal is truncated, and leftover spill files removed, whenever
// durable_seq catches up"). The records above the prefix stay, shifted
// down over the removed ones; when none is left the file is just the
// header again. Trim runs behind every record queued before the call, so
// it never moves a record the file does not hold yet, and it never
// touches a record above the prefix. A trim failure is reported but does
// not poison the journal: the records it failed to remove are at or
// below durable_seq and replay skips them; the next open's orphan sweep
// finishes the job.
func (j *Journal) Trim(upToSeq uint64) error {
	t := &jtask{trim: true, upTo: upToSeq, done: make(chan struct{})}
	j.mu.Lock()
	switch {
	case j.closed:
		j.mu.Unlock()
		return ErrJournalClosed
	case j.failErr != nil:
		e := j.failErr
		j.mu.Unlock()
		return fmt.Errorf("writeback: journal: %w", e)
	}
	j.pending = append(j.pending, t)
	j.mu.Unlock()
	j.signal()
	return t.wait()
}

// Close flushes everything queued, stops the appender and closes the
// file. It is idempotent, and reports the journal's sticky failure (if
// any) so a caller learns that some acknowledgement was not durable.
func (j *Journal) Close() error {
	j.mu.Lock()
	if j.closed {
		j.mu.Unlock()
		return nil
	}
	j.closed = true
	j.mu.Unlock()
	j.signal()
	j.wg.Wait()
	_ = j.spills.close()
	cerr := j.f.Close()
	j.mu.Lock()
	fail := j.failErr
	j.mu.Unlock()
	if fail != nil {
		return fmt.Errorf("writeback: journal: %w", fail)
	}
	return cerr
}

// signal wakes the appender without blocking; a coalesced wake is never
// lost, because the appender re-checks pending and closed after every
// wake.
func (j *Journal) signal() {
	select {
	case j.wake <- struct{}{}:
	default:
	}
}

// ---- the appender (plan 4.5 item 3's group commit) ----

// appender is the one goroutine that writes the journal. It collects
// queued frames for up to the commit window, draining arrivals as they
// come, then writes the batch and fsyncs once, releasing every waiter of
// it; with nothing queued it idles on wake. Any write or fsync failure
// is sticky: the journal stops accepting records, every later wait
// returns the failure, and the caller halts — the next open repairs the
// file by cutting the torn tail (plan 4.2's fail-stop).
func (j *Journal) appender() {
	defer j.wg.Done()
	for {
		j.mu.Lock()
		if len(j.pending) == 0 {
			if j.closed {
				j.mu.Unlock()
				return
			}
			j.mu.Unlock()
			<-j.wake
			continue
		}
		batch := j.pending
		j.pending = nil
		j.mu.Unlock()

		// Collect for up to the commit window: every record staged in
		// the window joins this batch's single write and fsync, which
		// is what makes concurrent acknowledgements share one.
		deadline := time.Now().Add(j.window)
		for {
			j.mu.Lock()
			closed := j.closed
			j.mu.Unlock()
			if closed {
				break // flush now: shutdown does not wait out the window
			}
			remain := time.Until(deadline)
			if remain <= 0 {
				break
			}
			select {
			case <-j.wake:
			case <-time.After(remain):
			}
			j.mu.Lock()
			if len(j.pending) > 0 {
				batch = append(batch, j.pending...)
				j.pending = nil
			}
			j.mu.Unlock()
		}
		j.commit(batch)
	}
}

// commit runs one collected batch in queue order: a run of record frames
// is one write group (one fsync), and a trim runs only after every frame
// queued before it is durable — which is what makes Trim's cut point
// exact. Each task's wait is released with its own outcome; only a
// write/fsync failure is sticky, poisoning every task behind it in the
// batch and the journal after it. A trim's own failure is its caller's
// alone: the journal stays usable.
func (j *Journal) commit(batch []*jtask) {
	var (
		frames []*jtask
		sticky error
	)
	flush := func() {
		if len(frames) == 0 {
			return
		}
		sticky = j.writeFrames(frames)
		for _, t := range frames {
			t.err = sticky
			close(t.done)
		}
		frames = nil
	}
	for _, t := range batch {
		if sticky != nil {
			t.err = sticky
			close(t.done)
			continue
		}
		if t.frame == nil {
			flush()
			if sticky != nil {
				t.err = sticky
			} else {
				t.err = j.runTrim(t.upTo)
			}
			close(t.done)
			continue
		}
		frames = append(frames, t)
	}
	flush()
}

// writeFrames writes a run of frames at the journal's end and fsyncs
// once, then releases the run's waiters. Every fully written frame's
// file position is recorded for Trim under the mutex (Records may read
// it concurrently); the first failure becomes the journal's sticky
// failure. A partial write leaves the file longer than off, so a later
// trim — or the next open's torn-tail cut — removes the garbage.
func (j *Journal) writeFrames(tasks []*jtask) error {
	var (
		err     error
		written int
		pos     = j.off
	)
	for i, t := range tasks {
		if _, werr := j.f.WriteAt(t.frame, pos); werr != nil {
			err = fmt.Errorf("writeback: journal: write record seq=%d: %w", t.rec.Seq, werr)
			break
		}
		pos += int64(len(t.frame))
		written = i + 1
	}
	if err == nil {
		if serr := j.f.Sync(); serr != nil {
			err = fmt.Errorf("writeback: journal: fsync: %w", serr)
		} else {
			j.syncs.Add(1)
		}
	}
	j.mu.Lock()
	for i := 0; i < written; i++ {
		t := tasks[i]
		j.off += int64(len(t.frame))
		t.rec.end = j.off
		t.rec.written = true
	}
	if err != nil && j.failErr == nil {
		j.failErr = err
	}
	j.mu.Unlock()
	return err
}

// runTrim removes the applied prefix from the file: the records at or
// below upTo come first in a seq-ordered file, and truncation only
// removes a suffix — so the kept suffix is first shifted down over them
// (copied from the end backwards, the memmove direction rule, so the
// regions may overlap), then the tail is cut. Nothing is moved when no
// record matches. The file is fsynced, then the records leave memory,
// their ends follow the move, and their spill files are deleted; a spill
// file a crash leaves behind is an orphan the next open deletes, so a
// failure here is reported, never papered over.
func (j *Journal) runTrim(upTo uint64) error {
	j.mu.Lock()
	var (
		trimmed  []uint64
		srcStart int64 // start of the first record that stays (end of the last trimmed one)
		srcEnd   = j.off
	)
	for _, r := range j.recs {
		if r.written && r.Seq <= upTo {
			trimmed = append(trimmed, r.Seq)
			srcStart = r.end // ends grow with seq, so the last match wins
		}
	}
	j.mu.Unlock()
	if len(trimmed) == 0 {
		return nil
	}
	dstLen := int64(journalHeaderLen) + (srcEnd - srcStart)
	if err := j.shiftDown(srcStart, srcEnd); err != nil {
		return fmt.Errorf("writeback: journal: trim to seq %d: %w", upTo, err)
	}
	if err := j.f.Truncate(dstLen); err != nil {
		return fmt.Errorf("writeback: journal: trim to seq %d: %w", upTo, err)
	}
	// The cut happened, so the in-memory view follows it immediately —
	// off must match the file before anything can append past it, and a
	// failed fsync below only means the cut may not survive a crash
	// (which replay tolerates: the records it would restore are at or
	// below durable_seq and get skipped, then swept as orphans).
	j.off = dstLen
	j.mu.Lock()
	kept := j.recs[:0]
	for _, r := range j.recs {
		if !r.written || r.Seq > upTo {
			if r.written {
				r.end = int64(journalHeaderLen) + (r.end - srcStart)
			}
			kept = append(kept, r)
		}
	}
	j.recs = kept
	j.mu.Unlock()
	serr := j.f.Sync()
	var removeErr error
	for _, seq := range trimmed {
		if err := j.spills.remove(seq); err != nil && removeErr == nil {
			removeErr = fmt.Errorf("writeback: journal: trim to seq %d: remove spill %d: %w", upTo, seq, err)
		}
	}
	if serr != nil {
		return fmt.Errorf("writeback: journal: trim to seq %d: fsync: %w", upTo, serr)
	}
	return removeErr
}

// shiftDown moves the file's [start, end) down to the header, in chunks,
// from the end backwards: with the destination below the source, copying
// high-to-low reads every byte before anything overwrites it (the
// memmove direction rule), so the regions may overlap however they
// like. start == end is a no-op — every record was trimmed and the
// caller's truncate alone clears the file.
func (j *Journal) shiftDown(start, end int64) error {
	const chunk = 64 << 10
	buf := make([]byte, chunk)
	src, dst := end, int64(journalHeaderLen)+(end-start)
	for src > start {
		n := int64(chunk)
		if src-n < start {
			n = src - start
		}
		src -= n
		dst -= n
		if _, err := j.f.ReadAt(buf[:n], src); err != nil {
			return err
		}
		if _, err := j.f.WriteAt(buf[:n], dst); err != nil {
			return err
		}
	}
	return nil
}

// ---- the file format ----

// openJournalFile opens (creating if needed) the journal file and
// validates its header, leaving the offset at the first byte after it. A
// fresh file gets its header written and fsynced here, with its
// directory entry synced too — the one moment a new name matters; every
// later write only extends an existing file (plan 4.5 item 3).
func openJournalFile(path string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return nil, fmt.Errorf("writeback: journal: open %s: %w", path, err)
	}
	bad := func(err error) (*os.File, error) {
		_ = f.Close()
		return nil, err
	}
	st, err := f.Stat()
	if err != nil {
		return bad(fmt.Errorf("writeback: journal: stat %s: %w", path, err))
	}
	size := st.Size()
	switch {
	case size == 0:
		// A fresh file: write the header, fsync it, and make the new
		// file's directory entry durable — once, at open.
		if err := writeJournalHeader(f); err != nil {
			return bad(err)
		}
		if err := syncDir(filepath.Dir(path)); err != nil {
			return bad(fmt.Errorf("writeback: journal: sync %s: %w", filepath.Dir(path), err))
		}
		return f, nil
	case size < journalHeaderLen:
		// A torn header: a crash during first creation, before any
		// record could exist (records only ever follow a synced
		// header). It is ours only when the bytes are a prefix of our
		// header; anything else is a foreign file, refused untouched.
		hdr := make([]byte, size)
		if _, err := io.ReadFull(f, hdr); err != nil {
			return bad(fmt.Errorf("writeback: journal: read %s: %w", path, err))
		}
		full := make([]byte, journalHeaderLen)
		copy(full, journalMagic[:])
		binary.LittleEndian.PutUint32(full[8:], journalVersion)
		if !bytes.Equal(hdr, full[:size]) {
			return bad(fmt.Errorf("writeback: journal: %s is not a write-back journal (partial header)", path))
		}
		if err := f.Truncate(0); err != nil {
			return bad(fmt.Errorf("writeback: journal: reset torn header: %w", err))
		}
		if err := writeJournalHeader(f); err != nil {
			return bad(err)
		}
		if err := syncDir(filepath.Dir(path)); err != nil {
			return bad(fmt.Errorf("writeback: journal: sync %s: %w", filepath.Dir(path), err))
		}
		return f, nil
	default:
		hdr := make([]byte, journalHeaderLen)
		if _, err := io.ReadFull(f, hdr); err != nil {
			return bad(fmt.Errorf("writeback: journal: read header of %s: %w", path, err))
		}
		if !bytes.Equal(hdr[:8], journalMagic[:]) {
			return bad(fmt.Errorf("writeback: journal: %s is not a write-back journal", path))
		}
		if v := binary.LittleEndian.Uint32(hdr[8:]); v != journalVersion {
			return bad(fmt.Errorf("writeback: journal: %s has format version %d, this build reads %d", path, v, journalVersion))
		}
		return f, nil
	}
}

// writeJournalHeader writes the 12-byte header at offset 0 and fsyncs.
func writeJournalHeader(f *os.File) error {
	hdr := make([]byte, journalHeaderLen)
	copy(hdr, journalMagic[:])
	binary.LittleEndian.PutUint32(hdr[8:], journalVersion)
	if _, err := f.WriteAt(hdr, 0); err != nil {
		return fmt.Errorf("writeback: journal: write header: %w", err)
	}
	if err := f.Sync(); err != nil {
		return fmt.Errorf("writeback: journal: fsync header: %w", err)
	}
	return nil
}

// readJournalRecords reads and validates every record, returning them in
// seq order, the offset after the last valid one, and whether the file
// holds a partial record past that offset. A torn tail stops the read
// with everything before it kept (its append never completed, so it was
// never acknowledged and its seq may be reused — plan 4.5 item 4); a CRC
// mismatch or a malformed body stops it with an error instead, naming
// the record where it can and changing nothing (plan: "an unknown kind
// or version returns an error from Open and leaves the journal
// untouched", the same fail-stop for every validation failure).
func readJournalRecords(f *os.File) (recs []*jrec, end int64, torn bool, err error) {
	st, err := f.Stat()
	if err != nil {
		return nil, 0, false, fmt.Errorf("writeback: journal: stat: %w", err)
	}
	fileSize := st.Size()
	off := int64(journalHeaderLen) // openJournalFile validated the header
	// Normalize the offset: WriteAt (the fresh-header path) does not
	// move it, and the torn-header path may have left it mid-header.
	if _, err := f.Seek(off, io.SeekStart); err != nil {
		return nil, 0, false, fmt.Errorf("writeback: journal: seek: %w", err)
	}
	var prevSeq uint64
	for {
		start := off
		head := make([]byte, recordHeadLen)
		if _, rerr := io.ReadFull(f, head); rerr != nil {
			if errors.Is(rerr, io.ErrUnexpectedEOF) {
				return recs, start, true, nil // partial head: torn tail
			}
			if errors.Is(rerr, io.EOF) {
				return recs, off, false, nil // clean end at a record boundary
			}
			// A real read error is never treated as a torn tail: the
			// journal would truncate data it simply could not read.
			return nil, 0, false, fmt.Errorf("writeback: journal: read record at offset %d: %w", start, rerr)
		}
		off += recordHeadLen
		bodyLen := int64(binary.LittleEndian.Uint32(head[:4]))
		wantCRC := binary.LittleEndian.Uint32(head[4:])
		// A length running past the file is a torn tail, not a record —
		// and it keeps the reader from allocating on a garbage length.
		if off+bodyLen > fileSize {
			return recs, start, true, nil
		}
		body := make([]byte, bodyLen)
		if _, rerr := io.ReadFull(f, body); rerr != nil {
			if errors.Is(rerr, io.EOF) || errors.Is(rerr, io.ErrUnexpectedEOF) {
				return recs, start, true, nil
			}
			return nil, 0, false, fmt.Errorf("writeback: journal: read record at offset %d: %w", start, rerr)
		}
		off += bodyLen
		if got := crc32.Checksum(body, crc32cTable); got != wantCRC {
			return nil, 0, false, crcMismatchError(start, body, got, wantCRC)
		}
		var b journalBody
		if jerr := json.Unmarshal(body, &b); jerr != nil {
			return nil, 0, false, fmt.Errorf("writeback: journal: record at offset %d: %w", start, jerr)
		}
		if b.Seq == 0 {
			return nil, 0, false, fmt.Errorf("writeback: journal: record at offset %d has no sequence number", start)
		}
		if b.Seq <= prevSeq {
			return nil, 0, false, fmt.Errorf("writeback: journal: record seq=%d at offset %d does not follow seq=%d", b.Seq, start, prevSeq)
		}
		if b.Kind == "" {
			return nil, 0, false, fmt.Errorf("writeback: journal: record seq=%d at offset %d has no kind", b.Seq, start)
		}
		if b.Spill {
			if len(b.Payload) != 0 || b.SpillLen <= 0 {
				return nil, 0, false, fmt.Errorf("writeback: journal: record seq=%d at offset %d has a malformed spill descriptor", b.Seq, start)
			}
		} else if b.SpillLen != 0 || b.SpillCRC != 0 {
			return nil, 0, false, fmt.Errorf("writeback: journal: record seq=%d at offset %d has spill fields but no spill", b.Seq, start)
		}
		recs = append(recs, &jrec{
			JournalRecord: JournalRecord{
				Seq: b.Seq, Tenant: b.Tenant, Kind: b.Kind,
				Version: b.Version, Key: b.Key, Payload: b.Payload,
				Spilled: b.Spill,
			},
			spillLen: b.SpillLen,
			spillCRC: b.SpillCRC,
			end:      off,
			written:  true,
		})
		prevSeq = b.Seq
	}
}

// crcMismatchError names the record when its body still parses — the
// usual case, a flipped byte inside intact JSON — and falls back to the
// offset when it does not.
func crcMismatchError(offset int64, body []byte, got, want uint32) error {
	var b journalBody
	if err := json.Unmarshal(body, &b); err == nil && b.Seq != 0 {
		return fmt.Errorf("writeback: journal: record seq=%d (kind %q) at offset %d fails its crc32c (got %08x, want %08x)", b.Seq, b.Kind, offset, got, want)
	}
	return fmt.Errorf("writeback: journal: record at offset %d fails its crc32c (got %08x, want %08x)", offset, got, want)
}

// PeekJournal reports whether the journal file at path holds at least
// one valid record, without creating, truncating or sweeping anything.
// store.Open calls it BEFORE the schema op when writeback_applied is
// absent (plan 3.4's guard: a journal can only have been written by a
// version that had the table, so records with no table are refused with
// both files exactly as they were — the later OpenJournal's validations
// must not be the first to see this state, or the schema would already
// have run). A journal that does not exist holds no records; one that
// fails validation is an error, so the caller refuses before touching
// the database.
func PeekJournal(path string) (bool, error) {
	f, err := os.OpenFile(path, os.O_RDONLY, 0)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return false, nil
		}
		return false, fmt.Errorf("writeback: journal: open %s: %w", path, err)
	}
	defer func() { _ = f.Close() }()
	st, err := f.Stat()
	if err != nil {
		return false, fmt.Errorf("writeback: journal: stat %s: %w", path, err)
	}
	if st.Size() < journalHeaderLen {
		// No complete header, hence no record ever followed it: the
		// file holds nothing to replay (OpenJournal repairs the
		// partial header later, once the database says it may).
		return false, nil
	}
	hdr := make([]byte, journalHeaderLen)
	if _, err := io.ReadFull(f, hdr); err != nil {
		return false, fmt.Errorf("writeback: journal: read header of %s: %w", path, err)
	}
	if !bytes.Equal(hdr[:8], journalMagic[:]) {
		return false, fmt.Errorf("writeback: journal: %s is not a write-back journal", path)
	}
	if v := binary.LittleEndian.Uint32(hdr[8:]); v != journalVersion {
		return false, fmt.Errorf("writeback: journal: %s has format version %d, this build reads %d", path, v, journalVersion)
	}
	recs, _, _, err := readJournalRecords(f)
	if err != nil {
		return false, err
	}
	return len(recs) > 0, nil
}

// encodeFrame frames one record body: u32 length | u32 crc32c | body,
// little-endian like the header — the file is little-endian throughout.
func encodeFrame(b *journalBody) ([]byte, error) {
	body, err := json.Marshal(b)
	if err != nil {
		return nil, err
	}
	frame := make([]byte, recordHeadLen+len(body))
	binary.LittleEndian.PutUint32(frame[:4], uint32(len(body)))
	binary.LittleEndian.PutUint32(frame[4:], crc32.Checksum(body, crc32cTable))
	copy(frame[recordHeadLen:], body)
	return frame, nil
}
