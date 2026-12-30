package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/writeback"
)

// The replay and sequence refusals (plan 3.5's list): the reviewer's
// case, a crash during replay, a fully applied untrimmed journal, the
// marker inconsistency, a non-Durable record and a torn tail. The forged
// states are built through the journal API and bare marker writes — the
// exact shapes a crash leaves behind.

func init() {
	// A kind that decodes to a Derived op: plan 4.5 item 4's fact 1
	// says only Durable ops are journaled, so DecodeRecord must refuse
	// a record like this however it reached the file.
	writeback.RegisterKind("forged-derived", 1, func(b []byte) (writeback.Op, error) {
		return writeback.Derived("forged", "", []string{"jobs"}, struct{}{}, applyForgedDerived), nil
	})
}

func applyForgedDerived(tx *sql.Tx, _ struct{}) error { return nil }

// jobPayload is a create-job record's JSON — its applies are observable
// as jobs rows, which is how the tests tell applied records from
// skipped ones.
func jobPayload(t *testing.T, path string, id int64) []byte {
	t.Helper()
	b, err := json.Marshal(&createJobPayload{Kind: "import", Path: path, ID: id})
	if err != nil {
		t.Fatalf("marshal job payload: %v", err)
	}
	return b
}

// countJobs counts the jobs rows with the given path.
func countJobs(t *testing.T, s *Store, path string) int {
	t.Helper()
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM jobs WHERE path = ?`, path).Scan(&n); err != nil {
		t.Fatalf("count jobs: %v", err)
	}
	return n
}

// journalSeqs reads every sequence number currently in the journal (the
// store must be closed: this opens the file on its own).
func journalSeqs(t *testing.T, journal string) []uint64 {
	t.Helper()
	j, err := writeback.OpenJournal(writeback.JournalOptions{Path: journal})
	if err != nil {
		t.Fatalf("open journal for reading: %v", err)
	}
	recs := j.Records()
	seqs := make([]uint64, len(recs))
	for i, r := range recs {
		seqs[i] = r.Seq
	}
	if err := j.Close(); err != nil {
		t.Fatalf("close journal: %v", err)
	}
	return seqs
}

// TestOpenReplaysUnappliedRecordsAndSeedsAboveEveryMarker is the
// reviewer's case (plan 3.5): markers durable=10 batch=12, journal
// records 13–20 all unapplied. Open replays them, both markers end at or
// above 20, the applied prefix leaves the journal, and every later
// enqueue sits strictly above every marker and record it saw — across a
// second restart, nothing is reused.
func TestOpenReplaysUnappliedRecordsAndSeedsAboveEveryMarker(t *testing.T) {
	dbPath, journal := markerTestStore(t)
	setMarkersRaw(t, dbPath, 10, 12)
	for seq := uint64(13); seq <= 20; seq++ {
		writeJournalRecords(t, journal, 10, []uint64{seq}, "repair-jobs", []byte("{}"))
	}

	s, err := Open(dbPath)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	// Both markers are at or above the highest replayed record (fact 2).
	var durable, batch uint64
	if err := s.db.QueryRow(`SELECT durable_seq, batch_seq FROM writeback_applied`).Scan(&durable, &batch); err != nil {
		t.Fatalf("markers: %v", err)
	}
	if durable < 20 || batch < 20 {
		t.Errorf("after replay durable=%d batch=%d, both must be >= 20", durable, batch)
	}
	// The next enqueue lands exactly one above the markers as they read
	// now — the seed plus the Open-time ops the plan lists after it.
	next := durable
	if batch > next {
		next = batch
	}
	if _, err := s.CreateJob("import", "/demos/next.dem"); err != nil {
		t.Fatalf("create job: %v", err)
	}
	// CreateJob returns at its acknowledgement: batch_seq is written
	// when the batch commits, so drive the pending op first (Manual
	// mode) — the allocation under test happened at enqueue either way.
	if err := s.Fence(context.Background(), writeback.AllTables); err != nil {
		t.Fatalf("fence: %v", err)
	}
	var after uint64
	if err := s.db.QueryRow(`SELECT batch_seq FROM writeback_applied`).Scan(&after); err != nil {
		t.Fatalf("batch_seq: %v", err)
	}
	if after != next+1 {
		t.Errorf("first enqueue after replay took seq %d, want max(durable,batch)+1 = %d", after, next+1)
	}
	firstSeq := after
	if err := s.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	// No record at or below the replayed prefix survives: everything
	// left in the file belongs to a later batch.
	for _, seq := range journalSeqs(t, journal) {
		if seq <= 20 {
			t.Errorf("journal still holds applied record seq=%d", seq)
		}
	}

	// A second restart and another enqueue: strictly above everything,
	// never a seq the journal or a committed batch already used.
	s2, err := Open(dbPath)
	if err != nil {
		t.Fatalf("second open: %v", err)
	}
	var d2, b2 uint64
	if err := s2.db.QueryRow(`SELECT durable_seq, batch_seq FROM writeback_applied`).Scan(&d2, &b2); err != nil {
		t.Fatalf("markers: %v", err)
	}
	next2 := d2
	if b2 > next2 {
		next2 = b2
	}
	if _, err := s2.CreateJob("import", "/demos/next2.dem"); err != nil {
		t.Fatalf("create job: %v", err)
	}
	if err := s2.Fence(context.Background(), writeback.AllTables); err != nil {
		t.Fatalf("fence: %v", err)
	}
	var second uint64
	if err := s2.db.QueryRow(`SELECT batch_seq FROM writeback_applied`).Scan(&second); err != nil {
		t.Fatalf("batch_seq: %v", err)
	}
	if second != next2+1 {
		t.Errorf("enqueue after the second restart took seq %d, want %d", second, next2+1)
	}
	if second <= firstSeq {
		t.Errorf("seq reused or went backwards: first=%d second=%d", firstSeq, second)
	}
	if err := s2.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
}

// TestOpenSkipsCommittedRecordsAfterACrashDuringReplay forges the state
// a kill between replay batches and the trim leaves: record 13's batch
// committed (markers at 13) but 13, 14 and 15 are all still in the
// journal. The next Open skips 13 — its apply already happened — and
// applies 14 and 15 exactly once each.
func TestOpenSkipsCommittedRecordsAfterACrashDuringReplay(t *testing.T) {
	dbPath, journal := markerTestStore(t)
	setMarkersRaw(t, dbPath, 13, 13)
	for _, seq := range []uint64{13, 14, 15} {
		writeJournalRecords(t, journal, 13, []uint64{seq}, "create-job", jobPayload(t, "replay", int64(seq)))
	}

	s, err := Open(dbPath)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	// Two jobs, not three: 13 was already committed, 14 and 15 apply
	// once each.
	if n := countJobs(t, s, "replay"); n != 2 {
		t.Errorf("replay created %d jobs, want 2 (record 13 must be skipped)", n)
	}
	var durable, batch uint64
	if err := s.db.QueryRow(`SELECT durable_seq, batch_seq FROM writeback_applied`).Scan(&durable, &batch); err != nil {
		t.Fatalf("markers: %v", err)
	}
	if durable < 15 || batch < 15 {
		t.Errorf("after replay durable=%d batch=%d, both must be >= 15", durable, batch)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	for _, seq := range journalSeqs(t, journal) {
		if seq <= 15 {
			t.Errorf("journal still holds applied record seq=%d", seq)
		}
	}
}

// TestOpenTrimsAFullyAppliedUntrimmedJournal: every record is at or
// below durable_seq, so nothing replays (no jobs appear), the journal
// is trimmed to its later records, and the seed still comes from the
// markers — the next enqueue sits above every record the file held.
func TestOpenTrimsAFullyAppliedUntrimmedJournal(t *testing.T) {
	dbPath, journal := markerTestStore(t)
	setMarkersRaw(t, dbPath, 15, 15)
	for _, seq := range []uint64{13, 14, 15} {
		writeJournalRecords(t, journal, 15, []uint64{seq}, "create-job", jobPayload(t, "replay", int64(seq)))
	}

	s, err := Open(dbPath)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if n := countJobs(t, s, "replay"); n != 0 {
		t.Errorf("replay re-applied %d already-applied records, want 0", n)
	}
	var durable, batch uint64
	if err := s.db.QueryRow(`SELECT durable_seq, batch_seq FROM writeback_applied`).Scan(&durable, &batch); err != nil {
		t.Fatalf("markers: %v", err)
	}
	next := durable
	if batch > next {
		next = batch
	}
	if _, err := s.CreateJob("import", "/demos/next.dem"); err != nil {
		t.Fatalf("create job: %v", err)
	}
	// CreateJob returns at its acknowledgement: batch_seq is written
	// when the batch commits, so drive the pending op first (Manual
	// mode) — the allocation under test happened at enqueue either way.
	if err := s.Fence(context.Background(), writeback.AllTables); err != nil {
		t.Fatalf("fence: %v", err)
	}
	var after uint64
	if err := s.db.QueryRow(`SELECT batch_seq FROM writeback_applied`).Scan(&after); err != nil {
		t.Fatalf("batch_seq: %v", err)
	}
	if after != next+1 {
		t.Errorf("enqueue took seq %d, want max(durable,batch)+1 = %d", after, next+1)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	for _, seq := range journalSeqs(t, journal) {
		if seq <= 15 {
			t.Errorf("journal still holds applied record seq=%d", seq)
		}
	}
}

// TestOpenRefusesRecordBetweenTheMarkers is fact 4: a valid record with
// durable_seq < seq <= batch_seq means a committed batch claims it yet
// it was never applied — an inconsistency that refuses with both files
// unchanged (the journal is never truncated into destroying the
// evidence).
func TestOpenRefusesRecordBetweenTheMarkers(t *testing.T) {
	dbPath, journal := markerTestStore(t)
	setMarkersRaw(t, dbPath, 10, 12)
	writeJournalRecords(t, journal, 10, []uint64{11}, "repair-jobs", []byte("{}"))
	refuseOpen(t, dbPath, journal, "batch_seq")
}

// TestOpenRefusesNonDurableRecord is fact 1: only Durable ops are
// journaled, so a record whose kind decodes to a Derived op is forged
// or corrupt and stops replay, journal kept.
func TestOpenRefusesNonDurableRecord(t *testing.T) {
	dbPath, journal := markerTestStore(t)
	// The baseline markers sit below seq 5, so the record reaches the
	// decoder (it is not skipped and not caught by fact 4 first).
	writeJournalRecords(t, journal, 0, []uint64{5}, "forged-derived", []byte("{}"))
	refuseOpen(t, dbPath, journal, "only Durable ops are journaled")
}

// TestOpenTruncatesATornTailAndDeletesItsSpill forges the plan's torn
// tail: records 5 and 6 complete, record 7 chopped mid-append with its
// spill file already written. Open cuts the garbage before anything can
// follow it, deletes the spill (no record references it), replays 5 and
// 6 once each — the torn 7 never applies — and the sequence moves past
// it: the Open-time repair op is assigned seq 7, over a file with no
// stale bytes left for it.
func TestOpenTruncatesATornTailAndDeletesItsSpill(t *testing.T) {
	dbPath, journal := markerTestStore(t)
	dir := filepath.Dir(dbPath)
	setMarkersRaw(t, dbPath, 4, 4)
	for _, seq := range []uint64{5, 6} {
		writeJournalRecords(t, journal, 4, []uint64{seq}, "create-job", jobPayload(t, "replay", int64(seq)))
	}

	// Record 7 fully appended, then the file chopped mid-record — the
	// crash shape (the record's frame never completed).
	j, err := writeback.OpenJournal(writeback.JournalOptions{Path: journal, DurableSeq: 4})
	if err != nil {
		t.Fatalf("open journal: %v", err)
	}
	wait, err := j.Queue(7, "forge", writeback.Record{Kind: "create-job", Payload: jobPayload(t, "replay", 7)})
	if err != nil {
		t.Fatalf("queue 7: %v", err)
	}
	if err := wait(); err != nil {
		t.Fatalf("durable 7: %v", err)
	}
	if err := j.Close(); err != nil {
		t.Fatalf("close journal: %v", err)
	}
	st, err := os.Stat(journal)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if err := os.Truncate(journal, st.Size()-4); err != nil {
		t.Fatalf("tear: %v", err)
	}
	// Its spill file, written before the record that would commit it
	// (plan 4.5 item 3) — an orphan once the record is gone.
	if err := os.MkdirAll(filepath.Join(dir, "wbj"), 0o755); err != nil {
		t.Fatalf("mkdir wbj: %v", err)
	}
	spill := filepath.Join(dir, "wbj", "7.bin")
	if err := os.WriteFile(spill, []byte("junk"), 0o644); err != nil {
		t.Fatalf("write spill: %v", err)
	}

	s, err := Open(dbPath)
	if err != nil {
		t.Fatalf("open torn journal: %v", err)
	}
	if n := countJobs(t, s, "replay"); n != 2 {
		t.Errorf("replay created %d jobs, want 2 (5 and 6; the torn 7 never applies)", n)
	}
	if _, err := os.Stat(spill); !os.IsNotExist(err) {
		t.Errorf("the torn record's spill file survived the open (err=%v)", err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	// No stale bytes: the file validates cleanly and its records are
	// exactly the Open-time repairs — seq 7 was reissued over the cut.
	seqs := journalSeqs(t, journal)
	if len(seqs) != 2 || seqs[0] != 7 || seqs[1] != 8 {
		t.Errorf("journal holds seqs %v, want the two repair records [7 8] with no torn bytes", seqs)
	}
}
