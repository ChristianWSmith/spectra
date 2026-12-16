package store

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"sync"

	"github.com/ChristianWSmith/spectra/internal/writeback"
)

// Admission (plan 4.5 item 1, step 3.9): a Durable write's validation
// and its enqueue run as ONE critical section, so two callers checking
// the same fact can no longer both pass and then collide in the apply.
//
// admit takes, in this order:
//
//  1. one mutex per table in lockTables, in SORTED order (one total
//     order for every admission → no lock-order deadlock);
//  2. the store-wide admission gate, in READ mode, through
//     writeback.Writer.Admit — the write side is Seal/TrySeal (already
//     merged), so a seal waits for a validation that is in flight and an
//     op is either acknowledged before the seal or refused;
//  3. inside that gate: the fence on lockTables (every op admitted
//     earlier on those tables has APPLIED, so the validation sees its
//     effects), then build() — the validation, on the fenced read
//     surface — then the enqueue.
//
// The gate and the table locks are released after the enqueue; the wait
// for the op's apply happens outside them, so the next admission on the
// same tables waits for this op through its own fence instead of
// through a held lock. With ackOnly there is no wait and no apply error
// to bring back: the call ends at the acknowledgement (see the option).
//
// The writer never takes an admission lock: writeback.Writer's run loop
// only ever takes its own queue mutex, and the store installs no
// callback into it (New is called with Options{Mode} alone), so a fence
// waiting inside admit can never wait on a writer that wants a lock
// admit holds — which is what makes the fence-inside-admit safe.

// validationReadTables is the union of the tables the pre-enqueue
// validations read — plan 4.5 item 1's table, each entry confirmed
// against schema.sql:
//
//	metrics       metric name UNIQUE, the update gate, the delete gate
//	metric_deps   the metric('…') cycle (ListMetricEdges) and dependents
//	component_refs metric/component renames and deletes (refuseIfReferenced)
//	components       component name UNIQUE and the builtin guards
//	layout_placements a component rename (placementsReferencing)
//	saved_queries    saved query name UNIQUE and the row-exists refusals
//	query_history    DeleteQueryHistory's row-exists refusal
//	report_templates report template title UNIQUE and the row-exists refusal
//	zone_sets        zone set name free (checkNameFree)
//	map_zone_selection a zone-set select (set/clear active)
//	jobs             the job-exists refusal (CancelJob, UpdateJob, SetJobMatch)
//	matches          match sha256 UNIQUE (matchSHAFree), the match-exists
//	                 refusal (SetMatchStatus, DeleteMatchData) and the
//	                 row-exists refusals of the import facts (matchExistsGate)
//	equipment_prices ApplyExtraction's merge read (the price/side compare)
//	weapons          ApplyExtraction's merge read (the weapon-fact compare)
//
// NOT on this list: plugins. The plan's row for "plugin name UNIQUE"
// cites a `name TEXT UNIQUE` column schema.sql does not have (the
// plugins table is keyed by id alone) and no code-level name check
// exists, so there is no plugin-name validation to lock — inventing one
// would add a refusal the product does not make today.
//
// An op that WRITES one of these tables is admitted under its lock even
// when it validates nothing itself: a write landing between a
// validator's check and its enqueue would change the answer the
// validator gave (a plugin replace inserting a name a save just found
// free, for instance). ops writing only tables no validation reads take
// no admission lock — a Derived op never takes one either, and the
// columns Derived writes that a validator reads are the written
// justifications in TestValidatorsVsDerivedWrites.
var validationReadTables = []string{
	"components", "component_refs", "equipment_prices", "jobs",
	"layout_placements", "map_zone_selection", "matches", "metric_deps",
	"metrics", "query_history", "plugins", "report_templates",
	"saved_queries", "weapons", "zone_sets",
}

// admitLocks is an admission's lock set: the tables its validation reads
// (reads…), plus every table it writes that any validation reads (see
// validationReadTables). Sorted and deduplicated by takeTableLocks.
func admitLocks(writes []string, reads ...string) []string {
	set := make(map[string]bool, len(writes)+len(reads))
	for _, r := range reads {
		set[r] = true
	}
	for _, w := range writes {
		if isValidationReadTable(w) {
			set[w] = true
		}
	}
	out := make([]string, 0, len(set))
	for t := range set {
		out = append(out, t)
	}
	return out
}

// The read set of each validation (plan 4.5 item 1's table): what its
// gate reads on the fenced surface, named beside the gate it belongs to.
// Every one of these tables is in validationReadTables, so a write to it
// takes the same lock.
var (
	// metric name UNIQUE, the update gate (rename refusals, builtin
	// guard) and the metric('…') cycle (ListMetricEdges over metric_deps).
	metricSaveReads = []string{"metrics", "metric_deps", "component_refs"}
	// the delete gate: the row, its origin and what still references it.
	metricDeleteReads = []string{"metrics", "component_refs"}
	// the enable/disable gate: the row and its current state, plus the
	// edges and component references the gate's blockers/readers answers
	// come from — the gate re-runs in the apply, so its three read
	// tables must be locked here too or a write landing between the
	// check and the commit could make the apply refuse (with ackOnly the
	// caller would never see that refusal, and the Durable failure would
	// halt the writer).
	metricEnableReads = []string{"metrics", "metric_deps", "component_refs"}
	// component name UNIQUE, the builtin guards, the rename refusals
	// (placementsReferencing, refuseIfReferenced).
	componentSaveReads = []string{"components", "component_refs", "layout_placements"}
	// zone set name free (checkNameFree) and the origin/map gates.
	zoneSetSaveReads   = []string{"zone_sets"}
	zoneSetSelectReads = []string{"zone_sets", "map_zone_selection"}
	// report template title UNIQUE and the row-exists refusal.
	reportTemplateReads = []string{"report_templates"}
	// saved query name UNIQUE and the row-exists refusals (update/delete).
	savedQueryReads = []string{"saved_queries"}
	// DeleteQueryHistory's row-exists refusal.
	queryHistoryReads = []string{"query_history"}
	// The job-exists refusal of the three lifecycle transitions that
	// answer from inside the admission (CancelJob, UpdateJob,
	// SetJobMatch): the apply's notFound cannot reach an ackOnly caller,
	// so an unknown id is refused before the op exists.
	jobExistsReads = []string{"jobs"}
	// CreateMatchRow's match sha256 UNIQUE refusal (matchSHAFree).
	matchSHAFreeReads = []string{"matches"}
	// The match row-exists refusal, served by the one matchExistsGate:
	// SetMatchStatus and DeleteMatchData (lifecycle transitions) and
	// SaveExtracted and SetPositionMeta (import facts) all answer an
	// unknown id from inside the admission, because with ackOnly their
	// applies' not-found answers have no caller to reach.
	matchExistsReads = []string{"matches"}
	// ApplyExtraction's merge reads: the stored price/side and weapon facts
	// the run compares against — the read half of its read-modify-write,
	// answered on the fenced surface inside the admission so the "it
	// differs" decision and the enqueue are one critical section.
	extractionReads = []string{"equipment_prices", "weapons"}
)

// isValidationReadTable reports whether any validation reads table.
func isValidationReadTable(table string) bool {
	for _, t := range validationReadTables {
		if t == table {
			return true
		}
	}
	return false
}

// tableLocks is the process-wide registry: the mutexes are shared by
// every Store (admission is per process, and two stores never share a
// database), so the lock order is global.
var (
	tableLocksMu sync.Mutex
	tableLocks   = map[string]*sync.Mutex{}
)

// tableLock is the mutex guarding admission on one table.
func tableLock(name string) *sync.Mutex {
	tableLocksMu.Lock()
	defer tableLocksMu.Unlock()
	m := tableLocks[name]
	if m == nil {
		m = &sync.Mutex{}
		tableLocks[name] = m
	}
	return m
}

// takeTableLocks locks every named table in sorted order (duplicates
// collapsed, so one table is never locked twice — a non-reentrant mutex
// would deadlock on itself) and returns their release, reverse order.
func takeTableLocks(names []string) (unlock func()) {
	sorted := append([]string(nil), names...)
	sort.Strings(sorted)
	locks := make([]*sync.Mutex, 0, len(sorted))
	for i, name := range sorted {
		if i > 0 && name == sorted[i-1] {
			continue
		}
		locks = append(locks, tableLock(name))
	}
	for _, l := range locks {
		l.Lock()
	}
	return func() {
		for i := len(locks) - 1; i >= 0; i-- {
			locks[i].Unlock()
		}
	}
}

// admitOpts are admit's options (plan 7 Phase 7(e)).
type admitOpts struct {
	// ackOnly returns from admit as soon as the op is ACKNOWLEDGED —
	// for a Durable op that is writeback's own acknowledgement point,
	// the journal record's fsync — instead of waiting for its commit
	// (the ticket's Wait, which is what this option drops). The commit
	// then follows asynchronously; every read of the op's tables still
	// goes through the fence, so read-your-writes is the fence's job
	// and a caller that needs the row back reads it back there.
	ackOnly bool
}

// admitOpt configures one admission.
type admitOpt func(*admitOpts)

// ackOnly is the admission option that drops the wait for the op's
// commit: the caller returns after the acknowledgement (plan 7 Phase
// 7(e)). It is legal ONLY where every user-facing refusal the apply
// could raise already runs inside build — once the wait is gone an
// apply-level refusal has no caller to reach, and for a Durable op it
// would halt the writer with nobody told. A gate that still refuses in
// the apply therefore belongs in build first (the same gate, the same
// text), and an apply output a caller reads (a saved row's id, a
// "was held" flag) must be read on the fenced surface instead.
var ackOnly admitOpt = func(o *admitOpts) { o.ackOnly = true }

// admit runs build under the admission locks and enqueues the op it
// returns (plan 4.5 item 1). lockTables names the tables the validation
// reads plus the ones the op writes that any validation reads — see
// admitLocks; pass nil for an op that validates nothing on no table any
// validation reads. opts carries the admission options (ackOnly).
//
// build runs after the fence on lockTables, so it sees the effects of
// every op admitted before it on those tables, and no op on them can be
// admitted between build's check and the enqueue. build's error is
// returned unchanged — it is the user-facing refusal, so its text is
// exactly what it was before admission existed. The op's own apply error
// comes back unwrapped too (the runOp rule); only a writer outcome with
// no apply error (a seal, a halt) is labeled with the op's tenant.
//
// With ackOnly the caller's answer is entirely build's: the apply-error
// wrapper is not installed and the ticket is not waited on, because the
// apply runs after this returns.
func (s *Store) admit(lockTables []string, build func() (writeback.Op, error), opts ...admitOpt) error {
	var o admitOpts
	for _, opt := range opts {
		opt(&o)
	}
	unlock := takeTableLocks(lockTables)
	defer unlock()

	var (
		buildErr error
		applyErr error
		tenant   string
	)
	tk, err := s.w.Admit(func() (writeback.Op, error) {
		if len(lockTables) > 0 {
			if err := s.Fence(context.Background(), lockTables...); err != nil {
				buildErr = err
				return writeback.Op{}, err
			}
		}
		op, err := build()
		if err != nil {
			buildErr = err
			return writeback.Op{}, err
		}
		tenant = op.Tenant
		if o.ackOnly {
			// No apply-error capture: with the wait gone nobody reads
			// it, and the apply runs after this caller has returned.
			return op, nil
		}
		// The apply's own error reaches the caller unwrapped, exactly as
		// runOp's wrapper made it (the caller matches on the refusal's
		// text). The writer resolves the ticket after this returns, so
		// reading applyErr after Wait is ordered after the apply.
		inner := op.Apply
		op.Apply = func(tx *sql.Tx, payload any) error {
			applyErr = inner(tx, payload)
			return applyErr
		}
		return op, nil
	})
	switch {
	case buildErr != nil:
		return buildErr
	case err != nil:
		return fmt.Errorf("%s: %w", tenant, err)
	}
	if o.ackOnly {
		// The op is acknowledged (its journal record is fsynced — the
		// queue holds it, and every read of its tables fences on it);
		// the commit follows asynchronously.
		return nil
	}
	if werr := tk.Wait(); werr != nil && applyErr == nil {
		return fmt.Errorf("%s: %w", tenant, werr)
	}
	return applyErr
}

// admitOp admits one Durable op that needs no validation of its own: the
// build callback just constructs the op, and the lock set is the op's
// own writes' intersection with validationReadTables (admitLocks). opts
// carries the admission options (ackOnly).
func admitOp[T any](s *Store, kind, label, key string, writes []string, p T, apply func(tx *sql.Tx, payload T) error, opts ...admitOpt) error {
	return s.admit(admitLocks(writes), func() (writeback.Op, error) {
		return writeback.Durable(kind, label, key, writes, p, apply), nil
	}, opts...)
}
