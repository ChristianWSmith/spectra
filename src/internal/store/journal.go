package store

import (
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/ChristianWSmith/spectra/internal/writeback"
)

// The store's journal wiring (write-back plan 3.4's row, 3.5's replay):
// Open reads the markers, opens the journal with them, replays every
// record above durable_seq exactly once, trims the applied prefix and
// seeds the writer's sequence counter — all before the restart repair
// and the backfill (plan 3.5's order), so an acknowledged transition is
// never overwritten by a repair that predates it and the backfill sees
// the replayed state. An in-memory library has no file, hence no crash
// surface: it reads its markers (the batch updates still gate on them)
// and runs no journal at all.

// journalPath is the journal beside the library file — the plan's
// <data dir>/spectra.wbj (and its wbj/ spill directory beside it, the
// journal's own default).
func journalPath(dbPath string) string {
	return filepath.Join(filepath.Dir(dbPath), "spectra.wbj")
}

// replayItem is one decoded record queued for replay.
type replayItem struct {
	seq  uint64
	kind string
	op   writeback.Op
}

// preState is what prepareJournal learned BEFORE the schema op runs —
// the phase whose refusals must leave the database byte-for-byte
// unchanged (plan 3.5's list): with the marker table already present,
// the marker read, the journal's validations and every decode refusal
// all happen here, before the schema op can write anything. On a
// library where the table does not exist yet there is nothing to read
// and (by the guard) no records to refuse on, so the whole phase is
// skipped and everything happens after the schema creates the row.
type preState struct {
	haveMarkers bool
	durableSeq  uint64
	batchSeq    uint64
	journal     *writeback.Journal
	plan        []replayItem
}

// prepareJournal is plan 3.4's guard plus plan 3.5's steps 3–4 for a
// database that already has the marker table: read the markers (a
// missing or unreadable row refuses), open the journal with durable_seq
// (spill faults refuse), and decode every record above durable_seq
// (unknown kind/version, a non-Durable decode, the durable<seq<=batch
// inconsistency refuse) — all BEFORE the schema op, so every refusal on
// that list leaves the database and the journal byte-for-byte as they
// were. Nothing applies here; the plan is returned for startJournal.
func (s *Store) prepareJournal(path string) (*preState, error) {
	pre := &preState{}
	var one int
	err := s.db.QueryRow(`SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = 'writeback_applied'`).Scan(&one)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		// No table: only a fresh or pre-marker library. A journal can
		// only have been written by a version that had the table (plan
		// 3.4), so records here mean the two disagree — refuse with
		// both files untouched, before the schema op creates anything.
		if s.inMem {
			return pre, nil // no file, hence no journal to disagree with
		}
		has, perr := writeback.PeekJournal(journalPath(path))
		if perr != nil {
			return nil, unrecoverable(perr)
		}
		if has {
			return nil, unrecoverable(errors.New("the library has no write-back marker, but its journal holds records — refusing to open so neither is changed"))
		}
		return pre, nil // fresh: markers, journal and plan come after the schema
	case isCorruptDatabaseErr(err):
		return nil, unrecoverable(fmt.Errorf("couldn't open the library: %w", err))
	case err != nil:
		return nil, fmt.Errorf("couldn't open the library: %w", err)
	}

	// The table exists: the marker row is the sequence's only record,
	// so it is read now — a missing or unreadable one refuses before
	// the schema op (which must never re-seed it, plan 3.4).
	pre.haveMarkers = true
	pre.durableSeq, pre.batchSeq, err = s.readMarkers()
	if err != nil {
		return nil, err
	}
	if s.inMem {
		return pre, nil // markers gate the batches; there is no journal
	}
	j, err := writeback.OpenJournal(writeback.JournalOptions{
		Path:       journalPath(path),
		DurableSeq: pre.durableSeq,
	})
	if err != nil {
		// Spill faults name the record; nothing was written. A journal
		// file that fails its own header or record checks is damage.
		return nil, unrecoverable(err)
	}
	pre.journal = j
	// Decode and check first, apply second: a record this build cannot
	// replay must refuse BEFORE any earlier record has been applied, or
	// the database would already have moved (plan 4.5 item 4's
	// refusals leave both files unchanged).
	for _, rec := range j.Records() {
		if rec.Seq <= pre.durableSeq {
			continue // already applied: the marker covers it (fact 3)
		}
		if rec.Seq <= pre.batchSeq {
			_ = j.Close()
			return nil, unrecoverable(fmt.Errorf("the journal holds record seq=%d, at or below batch_seq %d but above durable_seq %d — the markers say a batch covered it yet it was never applied; refusing with the journal intact", rec.Seq, pre.batchSeq, pre.durableSeq))
		}
		op, derr := writeback.DecodeRecord(rec)
		if derr != nil {
			_ = j.Close()
			return nil, unrecoverable(derr)
		}
		pre.plan = append(pre.plan, replayItem{seq: rec.Seq, kind: rec.Kind, op: op})
	}
	return pre, nil
}

// startJournal is plan 3.5's steps 3 (fresh path), 5–7: read the
// markers if prepareJournal could not (the schema op has just created
// the row), turn on the batch marker updates, attach the journal to the
// writer, apply the replay plan in order, assert both markers caught
// up, trim the applied prefix and seed the sequence counter at
// max(durable_seq, batch_seq)+1.
//
// The ordering choice (the plan lists the marker read and journal at
// steps 3–4, repair at 9 and backfill at 10, while the code used to run
// backfill before repair): the marker read and the replay sit before
// BOTH the repair and the backfill — that part is load-bearing (an
// acknowledged transition must be replayed before a repair could touch
// the same rows, and the backfill must see the replayed state). Between
// repair and backfill there is no such dependency — both are
// idempotent — so the plan's order is kept verbatim: repair (9), then
// backfill (10).
func (s *Store) startJournal(pre *preState, path string) error {
	if !pre.haveMarkers {
		// Fresh library: the schema op's transaction created the row
		// (plan 3.4), so it exists to read now.
		durable, batch, err := s.readMarkers()
		if err != nil {
			return err
		}
		pre.durableSeq, pre.batchSeq = durable, batch
	}
	// From here every batch updates the markers (plan 3.4): the row
	// exists, and the BUSY decision has its baseline (prevBatchSeq).
	s.w.InitMarkers(pre.batchSeq)
	if s.inMem {
		return nil
	}
	if pre.journal == nil {
		// Fresh path: the guard proved the journal holds no records,
		// so opening it cannot refuse — it is created here, once.
		j, err := writeback.OpenJournal(writeback.JournalOptions{
			Path:       journalPath(path),
			DurableSeq: pre.durableSeq,
		})
		if err != nil {
			return err
		}
		pre.journal = j
	}
	s.journal = pre.journal
	s.w.SetJournal(pre.journal)

	// Apply in order, waiting on each (plan 3.5 step 5). A failure
	// stops replay with an error naming the record; the journal stays
	// untrimmed, and the records already applied advanced durable_seq,
	// so the next Open resumes exactly where this one stopped.
	for _, item := range pre.plan {
		if rerr := s.w.Replay(item.seq, item.op); rerr != nil {
			return fmt.Errorf("replaying journal record seq=%d (kind %q): %w", item.seq, item.kind, rerr)
		}
	}
	// Both markers must now be at or above the highest replayed seq
	// (fact 2) — anything else means a batch did not write its marker,
	// and seeding from it would hand a seq back out.
	durableSeq, batchSeq, err := s.readMarkers()
	if err != nil {
		return err
	}
	if n := len(pre.plan); n > 0 {
		highest := pre.plan[n-1].seq
		if durableSeq < highest || batchSeq < highest {
			return fmt.Errorf("after replay the write-back markers read durable_seq=%d batch_seq=%d, below the highest replayed record seq=%d; refusing", durableSeq, batchSeq, highest)
		}
	}
	// Steps 6–7: the applied prefix (and its spill files) leave the
	// journal, and the counter starts above every marker.
	if err := pre.journal.Trim(durableSeq); err != nil {
		return err
	}
	seed := durableSeq
	if batchSeq > seed {
		seed = batchSeq
	}
	s.w.SeedSeq(seed + 1)
	return nil
}

// readMarkers reads writeback_applied's two sequence markers on the
// write handle (plan 3.5 step 3): Open runs before any other goroutine
// exists to race it and before the read pool opens, so the writer's own
// handle is the only one. A missing or unreadable row refuses — whatever
// the journal holds (empty, non-empty or absent) — and nothing is
// written, so both files stay as they were (plan 3.4: the row is created
// exactly once with the schema and never re-seeded).
func (s *Store) readMarkers() (durableSeq, batchSeq uint64, err error) {
	err = s.db.QueryRow(`SELECT durable_seq, batch_seq FROM writeback_applied WHERE id = 1`).Scan(&durableSeq, &batchSeq)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return 0, 0, unrecoverable(errors.New("the library's write-back marker row is missing; refusing to open"))
	case err != nil:
		return 0, 0, unrecoverable(fmt.Errorf("couldn't read the library's write-back markers: %w", err))
	}
	return durableSeq, batchSeq, nil
}
