package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/ChristianWSmith/spectra/internal/writeback"
)

// SetMetricEnabled turns one metric on or off. Disabling is a soft delete: the row, its stored
// values and its edges stay, and the read gate and the coverage read never compute a disabled metric.
// A metric can be disabled only where a delete would be allowed, with one difference: a disabled
// metric that reads it does not block, since it is not computed either. Components always block.
// It can be enabled only when every metric it reads is enabled. A refusal writes nothing.
//
// The rules run twice: inside the admission (metricToggleGate over
// fencedReads, plan 4.5 item 1), so a refusal returns before any op
// exists and an already-final switch returns without enqueueing
// anything, and again inside the apply on the transaction as the race
// backstop — the same gate either way. The admission is ackOnly (plan 7
// Phase 7(e)): it returns once the journal record is fsynced, so the
// gate inside it is the refusal the caller gets — the apply's copy can
// only fire if a write moved the gate's three read tables in between,
// and admitLocks' fence on metricEnableReads is what keeps that from
// happening.
// errMetricToggleNoop is the gate's "already in that state" answer: no
// write is due, so the admission builds no op and the caller reports
// success — a no-op is neither an error nor a refusal.
var errMetricToggleNoop = errors.New("the metric is already in that state")

func (s *Store) SetMetricEnabled(id int64, enabled bool) error {
	p := metricEnableOp{ID: id, Enabled: enabled, out: &metricEnableResult{}}
	err := s.admit(admitLocks([]string{"metrics"}, metricEnableReads...), func() (writeback.Op, error) {
		// The gate inside the admission (plan 4.5 item 1): its state
		// read and the enqueue are one critical section. The apply
		// re-runs the same gate as the race backstop.
		changed, err := metricToggleGate(fencedReads{s}, id, enabled)
		if err != nil {
			return writeback.Op{}, err
		}
		if !changed {
			return writeback.Op{}, errMetricToggleNoop
		}
		return writeback.Durable("metric.enable", "metric.enable", fmt.Sprintf("%d", id), []string{"metrics"}, p, applyMetricEnable), nil
	}, ackOnly)
	if errors.Is(err, errMetricToggleNoop) {
		return nil
	}
	return err
}

// metricEnableOp is SetMetricEnabled's payload: the switch's target
// state, owned by the op from enqueue on.
type metricEnableOp struct {
	ID      int64
	Enabled bool
	out     *metricEnableResult
}

// metricEnableResult carries the apply's own error back to the caller,
// returned unwrapped (the runOp rule).
type metricEnableResult struct {
	Err error
}

// metricToggleGate reads the switch's current state and enforces the
// enable/disable rules over an arbitrary read surface. It reports
// changed=false when the row is already in the requested state (a
// no-op, nothing to write) and returns ErrNotFound for an unknown id;
// every refusal names what keeps the switch from moving.
func metricToggleGate(q rowQuerier, id int64, enabled bool) (bool, error) {
	var name string
	var cur int
	if err := q.QueryRow(`SELECT name, enabled FROM metrics WHERE id = ?`, id).Scan(&name, &cur); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, ErrNotFound
		}
		return false, fmt.Errorf("couldn't change the metric: %w", err)
	}
	if (cur != 0) == enabled {
		return false, nil
	}
	if enabled {
		blockers, err := namesOf(q,
			`SELECT d.dep_name FROM metric_deps d
				WHERE d.metric_id = ? AND EXISTS (SELECT 1 FROM metrics x WHERE x.name = d.dep_name AND x.enabled = 0)
				ORDER BY d.dep_name`, id)
		if err != nil {
			return false, err
		}
		if len(blockers) > 0 {
			return false, fmt.Errorf("can't enable %q: it reads the disabled metric %s — enable that first", name, strings.Join(blockers, ", "))
		}
	} else {
		readers, err := namesOf(q,
			`SELECT m.name FROM metric_deps d JOIN metrics m ON m.id = d.metric_id
				WHERE d.dep_name = ? AND m.enabled = 1 ORDER BY m.name`, name)
		if err != nil {
			return false, err
		}
		if len(readers) > 0 {
			return false, fmt.Errorf("can't disable %q: %s read it — edit or disable those first", name, strings.Join(readers, ", "))
		}
		comps, err := referrersOf(q, "metric", name, "")
		if err != nil {
			return false, err
		}
		if len(comps) > 0 {
			return false, fmt.Errorf("can't disable %q: the components %s use it", name, strings.Join(comps, ", "))
		}
	}
	return true, nil
}

// applyMetricEnable is the switch's write: the gate on the
// transaction's own view, then the UPDATE — and, when enabling, the
// version bump that marks the metric and its dependents behind (so the
// next read recomputes whatever changed while it was off; no compute
// happens here). It reads only through tx.
func applyMetricEnable(tx *sql.Tx, p metricEnableOp) error {
	var err error
	changed, gerr := metricToggleGate(tx, p.ID, p.Enabled)
	switch {
	case gerr != nil:
		err = gerr
	case !changed:
		// Someone else's write already settled the switch; nothing to do.
	default:
		on := 0
		if p.Enabled {
			on = 1
		}
		if _, e := tx.Exec(`UPDATE metrics SET enabled = ? WHERE id = ?`, on, p.ID); e != nil {
			err = fmt.Errorf("couldn't change the metric: %w", e)
		} else if p.Enabled {
			err = bumpMetricAndDependents(tx, p.ID)
		}
	}
	if p.out != nil {
		p.out.Err = err
	}
	return err
}

// namesOf runs a one-column text query and returns its values in row order.
func namesOf(q rowQuerier, query string, args ...any) ([]string, error) {
	rows, err := q.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("couldn't check the metric: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, fmt.Errorf("couldn't check the metric: %w", err)
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// MetricToggleBlock says why one metric's switch cannot move. DisableBlock names what keeps an
// enabled metric on (an enabled reader or a component); EnableBlock names the disabled metrics a
// disabled one reads. Both are the rules SetMetricEnabled enforces, read for the whole library.
type MetricToggleBlock struct {
	DisableBlock string
	EnableBlock  string
}

// MetricToggleBlocks returns the toggle block of every metric whose switch cannot move, keyed by
// metric id. A metric not in the map can be switched.
func (s *Store) MetricToggleBlocks() (map[int64]MetricToggleBlock, error) {
	type pair struct {
		id   int64
		name string
	}
	read := func(q string) ([]pair, error) {
		rows, err := s.query(q)
		if err != nil {
			return nil, fmt.Errorf("couldn't read the metric switches: %w", err)
		}
		defer func() { _ = rows.Close() }()
		var out []pair
		for rows.Next() {
			var p pair
			if err := rows.Scan(&p.id, &p.name); err != nil {
				return nil, fmt.Errorf("couldn't read the metric switches: %w", err)
			}
			out = append(out, p)
		}
		return out, rows.Err()
	}
	disable := map[int64][]string{}
	readers, err := read(`SELECT t.id, r.name FROM metric_deps d
		JOIN metrics r ON r.id = d.metric_id AND r.enabled = 1
		JOIN metrics t ON t.name = d.dep_name
		ORDER BY r.name`)
	if err != nil {
		return nil, err
	}
	for _, p := range readers {
		disable[p.id] = append(disable[p.id], p.name)
	}
	comps, err := read(`SELECT t.id, c.referrer FROM component_refs c
		JOIN metrics t ON t.name = c.target
		WHERE c.kind = 'metric' ORDER BY c.referrer`)
	if err != nil {
		return nil, err
	}
	for _, p := range comps {
		disable[p.id] = append(disable[p.id], "component "+p.name)
	}
	enable := map[int64][]string{}
	missing, err := read(`SELECT r.id, d.dep_name FROM metric_deps d
		JOIN metrics r ON r.id = d.metric_id AND r.enabled = 0
		JOIN metrics x ON x.name = d.dep_name AND x.enabled = 0
		ORDER BY d.dep_name`)
	if err != nil {
		return nil, err
	}
	for _, p := range missing {
		enable[p.id] = append(enable[p.id], p.name)
	}
	out := map[int64]MetricToggleBlock{}
	for id, by := range disable {
		b := out[id]
		b.DisableBlock = "read by " + strings.Join(by, ", ")
		out[id] = b
	}
	for id, names := range enable {
		b := out[id]
		b.EnableBlock = "reads disabled metric " + strings.Join(names, ", ")
		out[id] = b
	}
	return out, nil
}
