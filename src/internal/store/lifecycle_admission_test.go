package store

import (
	"errors"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// TestLifecycleTransitionsApplyInOrderWithoutCoalescing pins the two
// rules the job and match lifecycle transitions carry (write-back plan
// §5.3, plan 7 item 12): every transition is its OWN journaled op, and
// they apply in FIFO order with NO coalescing. Superseding — a newer op
// replacing a pending one — is Derived-only by design (writeback's
// enqueue only ever supersedes a pending DERIVED op), so a Durable
// transition can never swallow the one queued before it. The counters
// prove it: applied moves by exactly one per transition, and superseded
// / dropped never move. Manual mode makes the counts deterministic —
// each admission's fence on the table applies whatever is already
// queued, so only the last transition of a burst is still pending when
// it ends, and the final state must be that LAST transition.
func TestLifecycleTransitionsApplyInOrderWithoutCoalescing(t *testing.T) {
	ManualWriteback(t)

	t.Run("job transitions", func(t *testing.T) {
		s := openMem(t)
		id, err := s.CreateJob("import", "/p/order.dem")
		if err != nil {
			t.Fatalf("CreateJob: %v", err)
		}
		if _, err := s.ListJobs(); err != nil { // settles the seed
			t.Fatalf("seed settle: %v", err)
		}
		base := s.w.Stats()
		if base.Pending != 0 {
			t.Fatalf("pending = %d after the seed, want 0", base.Pending)
		}

		// Three transitions back to back, no read between them.
		if err := s.UpdateJob(id, models.JobRunning, models.StageQueued, 0, ""); err != nil {
			t.Fatalf("UpdateJob #1: %v", err)
		}
		if err := s.UpdateJob(id, models.JobRunning, models.StageParse, 0.5, ""); err != nil {
			t.Fatalf("UpdateJob #2: %v", err)
		}
		if err := s.CancelJob(id); err != nil {
			t.Fatalf("CancelJob: %v", err)
		}

		// Each admission fenced on jobs before enqueueing, so #1 and #2
		// have applied and only the cancel is queued: two applied for
		// three transitions, none coalesced away, none reordered.
		st := s.w.Stats()
		if st.Pending != 1 {
			t.Fatalf("pending = %d after three transitions, want 1 (only the last is queued)", st.Pending)
		}
		if st.Applied != base.Applied+2 {
			t.Fatalf("applied = %d after three transitions, want %d (one apply per transition, none coalesced)",
				st.Applied, base.Applied+2)
		}
		if st.Superseded != base.Superseded || st.Dropped != base.Dropped {
			t.Fatalf("superseded/dropped = %d/%d, want %d/%d (a Durable transition never coalesces)",
				st.Superseded, st.Dropped, base.Superseded, base.Dropped)
		}

		// The fenced reader settles the last op and must see the LAST
		// transition — and, because every earlier one applied too, the
		// stage/progress the second-to-last left behind.
		jobs, err := s.ListJobs()
		if err != nil || len(jobs) != 1 {
			t.Fatalf("ListJobs = %v (%v), want one job", jobs, err)
		}
		j := jobs[0]
		if j.Status != models.JobCancelled {
			t.Errorf("status = %q, want the last transition (cancelled)", j.Status)
		}
		if j.Stage != models.StageParse || j.Progress != 0.5 {
			t.Errorf("stage/progress = %q/%v, want parse/0.5 (the transition before the last applied)", j.Stage, j.Progress)
		}
		if j.StartedAt == nil || j.FinishedAt == nil {
			t.Errorf("started/finished = %v/%v, want both stamped", j.StartedAt, j.FinishedAt)
		}
		if st := s.w.Stats(); st.Pending != 0 || st.Applied != base.Applied+3 {
			t.Fatalf("after the reader: pending/applied = %d/%d, want 0/%d", st.Pending, st.Applied, base.Applied+3)
		}
	})

	t.Run("match status transitions", func(t *testing.T) {
		s := openMem(t)
		id, err := s.CreateMatchRow("/d/order.dem", "sha-order", 1)
		if err != nil {
			t.Fatalf("CreateMatchRow: %v", err)
		}
		if _, err := s.GetMatch(id); err != nil { // settles the seed
			t.Fatalf("seed settle: %v", err)
		}
		base := s.w.Stats()
		if base.Pending != 0 {
			t.Fatalf("pending = %d after the seed, want 0", base.Pending)
		}

		if err := s.SetMatchStatus(id, models.StatusParsing, ""); err != nil {
			t.Fatalf("SetMatchStatus #1: %v", err)
		}
		if err := s.SetMatchStatus(id, models.StatusFailed, "boom"); err != nil {
			t.Fatalf("SetMatchStatus #2: %v", err)
		}

		st := s.w.Stats()
		if st.Pending != 1 {
			t.Fatalf("pending = %d after two flips, want 1 (only the last is queued)", st.Pending)
		}
		if st.Applied != base.Applied+1 {
			t.Fatalf("applied = %d after two flips, want %d (one apply per flip, none coalesced)",
				st.Applied, base.Applied+1)
		}
		if st.Superseded != base.Superseded || st.Dropped != base.Dropped {
			t.Fatalf("superseded/dropped = %d/%d, want %d/%d (a Durable transition never coalesces)",
				st.Superseded, st.Dropped, base.Superseded, base.Dropped)
		}

		m, err := s.GetMatch(id)
		if err != nil {
			t.Fatalf("GetMatch: %v", err)
		}
		if m.Status != models.StatusFailed || m.Error != "boom" {
			t.Errorf("match = %q/%q, want the last transition (failed/boom)", m.Status, m.Error)
		}
		if st := s.w.Stats(); st.Pending != 0 || st.Applied != base.Applied+2 {
			t.Fatalf("after the reader: pending/applied = %d/%d, want 0/%d", st.Pending, st.Applied, base.Applied+2)
		}
	})
}

// TestConcurrentLifecycleEditsRefuseTheMissingRow pins the row-exists
// refusals of the four lifecycle transitions that gained one (plan 4.5
// item 1): with ackOnly the applies' not-found answers have no caller to
// reach, so UpdateJob, SetJobMatch, SetMatchStatus and DeleteMatchData
// answer from inside the admission. Two callers released together on an
// id no row holds are BOTH refused — there is no row for exactly one of
// them to win, which is the shape TestConcurrentMissingRowEditsRefuseBothCallers
// has for the user-edit tenants — they carry the ErrNotFound they have
// always seen, they enqueue nothing (pending stays empty), and the
// writer is still accepting afterwards. CancelJob's twin lives in
// TestCancelJobAdmissionIsIdempotent; a transition over an EXISTING row
// has no refusal to race (both callers are admitted, and the conditional
// status guard makes the second one a no-op).
func TestConcurrentLifecycleEditsRefuseTheMissingRow(t *testing.T) {
	ManualWriteback(t)

	cases := []struct {
		name string
		run  func(*testing.T, *Store)
	}{
		{
			name: "job update",
			run: func(t *testing.T, s *Store) {
				update := func() error {
					return s.UpdateJob(999999, models.JobRunning, models.StageParse, 0, "")
				}
				e1, e2 := admitRace(t, update, update)
				assertBothRefused(t, "UpdateJob(999999)", e1, e2)
				if _, err := s.ListJobs(); err != nil {
					t.Fatalf("ListJobs: %v", err)
				}
			},
		},
		{
			name: "job link",
			run: func(t *testing.T, s *Store) {
				link := func() error { return s.SetJobMatch(999999, 1) }
				e1, e2 := admitRace(t, link, link)
				assertBothRefused(t, "SetJobMatch(999999, 1)", e1, e2)
				if _, err := s.ListJobs(); err != nil {
					t.Fatalf("ListJobs: %v", err)
				}
			},
		},
		{
			name: "match status flip",
			run: func(t *testing.T, s *Store) {
				flip := func() error { return s.SetMatchStatus(999999, models.StatusReady, "") }
				e1, e2 := admitRace(t, flip, flip)
				assertBothRefused(t, "SetMatchStatus(999999)", e1, e2)
			},
		},
		{
			name: "match delete",
			run: func(t *testing.T, s *Store) {
				del := func() error { return s.DeleteMatchData(999999) }
				e1, e2 := admitRace(t, del, del)
				assertBothRefused(t, "DeleteMatchData(999999)", e1, e2)
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := openMem(t)
			if n := s.w.Stats().Pending; n != 0 {
				t.Fatalf("pending = %d before the race, want 0", n)
			}
			tc.run(t, s)
			// Neither caller was admitted: a refusal builds no op, so the
			// queue is still empty (Manual mode would hold the ops).
			if n := s.w.Stats().Pending; n != 0 {
				t.Fatalf("pending = %d after the refused race, want 0 (a refusal enqueues nothing)", n)
			}
			assertWriterAlive(t, s)
		})
	}
}

// assertBothRefused checks that both barrier-released callers carry the
// row-exists refusal, byte-identical either way.
func assertBothRefused(t *testing.T, call string, errs ...error) {
	t.Helper()
	for i, err := range errs {
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf("%s #%d error = %v, want ErrNotFound", call, i+1, err)
		}
	}
}
