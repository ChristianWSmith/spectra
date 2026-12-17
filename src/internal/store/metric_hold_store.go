package store

import (
	"database/sql"
	"errors"
	"fmt"

	"github.com/ChristianWSmith/spectra/internal/writeback"
)

// The user-cancel hold (metrics.held, schema.sql): a metric whose stored
// run the user cancelled is held. Background sweeps leave it, and every
// metric downstream of it, alone until the metric is saved again. The
// service owns the triggers (MetricsService.runSweep sets the hold,
// SaveMetric clears it); this file is only the column's reader and
// writers. The hold is deliberately not part of models.MetricRow: it is
// compute state, not definition, and no definition read or write touches
// it. Each writer is one Durable op (plan 4.2) with no refusal to
// pre-check: an unknown id simply matches no row — and both calls
// end at the journal record's fsync (plan 7 Phase 7(e)), so the
// release's own answer is read inside its
// admission, see ReleaseMetricHold.

// metricHoldOp is HoldMetric's payload.
type metricHoldOp struct {
	ID  int64
	out *metricHoldResult
}

// metricReleaseOp is ReleaseMetricHold's payload: WasHeld is what the
// apply's own UPDATE reported (whether the row existed and was held).
type metricReleaseOp struct {
	ID      int64
	WasHeld bool
	out     *metricReleaseResult
}

// metricHoldResult / metricReleaseResult carry the apply's own error
// back to the caller, returned unwrapped (the runOp rule).
type metricHoldResult struct {
	Err error
}

type metricReleaseResult struct {
	Err     error
	WasHeld bool
}

// metricHoldWrites is every table either hold op writes: the column on
// the metrics row.
var metricHoldWrites = []string{"metrics"}

// metricHoldReads is the release gate's read set (admit.go's naming): the
// row and its held column, read inside the admission for the answer the
// caller takes back (ReleaseMetricHold).
var metricHoldReads = []string{"metrics"}

// applyMetricHold sets the hold. It reads only through tx.
func applyMetricHold(tx *sql.Tx, p metricHoldOp) error {
	_, err := tx.Exec(`UPDATE metrics SET held = 1 WHERE id = ?`, p.ID)
	if p.out != nil {
		p.out.Err = err
	}
	return err
}

// applyMetricReleaseHold clears the hold and reports whether the row
// was held (unknown or unheld ids report false). It reads only through
// tx.
func applyMetricReleaseHold(tx *sql.Tx, p metricReleaseOp) error {
	var err error
	held := false
	res, e := tx.Exec(`UPDATE metrics SET held = 0 WHERE id = ? AND held = 1`, p.ID)
	if e != nil {
		err = e
	} else if n, e := res.RowsAffected(); e != nil {
		err = e
	} else {
		held = n > 0
	}
	if p.out != nil {
		p.out.Err = err
		p.out.WasHeld = held
	}
	return err
}

// HoldMetric marks one metric held (its stored run was cancelled by the
// user). Unknown ids are a no-op. The call ends at the journal record's
// fsync (plan 7 Phase 7(e)): the
// apply can fail only on I/O — there is no refusal to lose — so the call
// returns once the journal record is fsynced, and every reader of the
// column fences on it (HeldMetricIDs goes through the fence).
func (s *Store) HoldMetric(id int64) error {
	p := metricHoldOp{ID: id, out: &metricHoldResult{}}
	if err := admitOp(s, "metric.hold.set", "metric.hold.set", fmt.Sprintf("%d", id), metricHoldWrites, p, applyMetricHold); err != nil {
		return err
	}
	return nil
}

// ReleaseMetricHold clears one metric's hold and reports whether it was
// held. Unknown or unheld ids return false.
//
// WasHeld is read INSIDE the admission (plan 7 Phase 7(e)) rather than
// from the apply: the caller returns before the apply runs,
// so the apply's own answer would not be there to read. The two can
// never disagree — the column is written only by these two hold ops,
// both admitted under the metrics lock, so nothing can change it between
// this read and this op's commit (a Derived write touches metrics.version
// / metrics.touched only).
func (s *Store) ReleaseMetricHold(id int64) (bool, error) {
	p := metricReleaseOp{ID: id, out: &metricReleaseResult{}}
	var wasHeld bool
	err := s.admit(admitLocks(metricHoldWrites, metricHoldReads...), func() (writeback.Op, error) {
		q := fencedReads{s}
		var held int
		switch e := q.QueryRow(`SELECT held FROM metrics WHERE id = ?`, id).Scan(&held); {
		case errors.Is(e, sql.ErrNoRows):
			// Unknown id: false, exactly what the apply reports.
		case e != nil:
			return writeback.Op{}, fmt.Errorf("couldn't clear the metric hold: %w", e)
		default:
			wasHeld = held != 0
		}
		return writeback.Durable("metric.hold.clear", "metric.hold.clear", fmt.Sprintf("%d", id), metricHoldWrites, p, applyMetricReleaseHold), nil
	})
	return wasHeld, err
}

// HeldMetricIDs returns every held metric's id.
func (s *Store) HeldMetricIDs() (map[int64]bool, error) {
	rows, err := s.query(`SELECT id FROM metrics WHERE held = 1`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]bool{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}
