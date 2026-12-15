package store

import (
	"database/sql"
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
// pre-check: an unknown id simply matches no row.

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
// user). Unknown ids are a no-op.
func (s *Store) HoldMetric(id int64) error {
	p := metricHoldOp{ID: id, out: &metricHoldResult{}}
	tk, err := s.enqueue(writeback.Durable(
		"metric.hold.set", "metric.hold.set", fmt.Sprintf("%d", id), metricHoldWrites, p, applyMetricHold,
	))
	if err != nil {
		return err
	}
	if werr := tk.Wait(); werr != nil {
		if p.out.Err != nil {
			return p.out.Err
		}
		return werr
	}
	return nil
}

// ReleaseMetricHold clears one metric's hold and reports whether it was
// held. Unknown or unheld ids return false.
func (s *Store) ReleaseMetricHold(id int64) (bool, error) {
	p := metricReleaseOp{ID: id, out: &metricReleaseResult{}}
	tk, err := s.enqueue(writeback.Durable(
		"metric.hold.clear", "metric.hold.clear", fmt.Sprintf("%d", id), metricHoldWrites, p, applyMetricReleaseHold,
	))
	if err != nil {
		return false, err
	}
	if werr := tk.Wait(); werr != nil {
		if p.out.Err != nil {
			return false, p.out.Err
		}
		return false, werr
	}
	return p.out.WasHeld, nil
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
