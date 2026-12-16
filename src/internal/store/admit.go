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
// through a held lock. A no-wait tenant (noWaitKinds) has no such
// wait: admit returns at the acknowledgement, once the op's journal
// record has fsynced, and the commit follows behind the writer.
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
//	jobs             CancelJob's job-exists refusal
//	matches          match sha256 UNIQUE (matchSHAFree)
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
	"components", "component_refs", "jobs", "layout_placements",
	"map_zone_selection", "matches", "metric_deps", "metrics",
	"query_history", "report_templates", "saved_queries", "zone_sets",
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
	// the enable/disable gate: the row and its current state.
	metricEnableReads = []string{"metrics"}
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
	// CancelJob's job-exists refusal.
	jobExistsReads = []string{"jobs"}
	// CreateMatchRow's match sha256 UNIQUE refusal (matchSHAFree).
	matchSHAFreeReads = []string{"matches"}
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

// noWaitKinds are the journal record kinds whose caller returns at the
// op's ACKNOWLEDGEMENT instead of waiting for its commit (plan §7 Phase
// 7 (e)). The acknowledgement point is the ticket Enqueue hands out, and
// a Durable op's journal record has fsynced by then (writeback's Enqueue
// documents that group commit as the acknowledgement point), so what a
// caller gives up by not waiting is only the commit's timing — never the
// write's durability.
//
// The key is the record KIND, not the tenant label: a kind is unique by
// construction (it names the registered decoder) and names exactly one
// write site, while the label is user-facing error text. A kind may join
// this set only AFTER every user-facing refusal its apply could raise
// has moved into admit's validate step: with no wait the apply's error
// is never read (reading it would race the writer) and neither is a
// payload out-flag the apply fills, so an error left behind would simply
// vanish from the caller. What such an apply still reports is an I/O
// failure: that halts the writer and surfaces through the next fence on
// the table, never through this return.
//
// The set shrinks as the remaining tenants convert, and goes away with
// the wait when the last one does.
var noWaitKinds = map[string]bool{
	// Query history (the SQL console's persisted runs).
	"append-query-history": true,
	"delete-query-history": true,
	"clear-query-history":  true,
	// Saved queries.
	"save-query":   true,
	"update-query": true,
	"delete-query": true,
	// Layout placements.
	"set-placements":   true,
	"reset-placements": true,
	// User components and the edited-builtin overrides.
	"save-component":          true,
	"delete-component":        true,
	"save-builtin-override":   true,
	"delete-builtin-override": true,
	// Report templates.
	"create-report-template": true,
	"update-report-template": true,
	"delete-report-template": true,
}

// waitsForApply reports whether admit waits for this op to commit before
// returning (the default) — see noWaitKinds. A kind no record carries
// (a build that failed before construction) waits: the conservative
// answer, unreachable anyway because such a call returns its build error.
func waitsForApply(op writeback.Op) bool {
	if op.Record == nil {
		return true
	}
	return !noWaitKinds[op.Record.Kind]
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

// admit runs build under the admission locks and enqueues the op it
// returns (plan 4.5 item 1). lockTables names the tables the validation
// reads plus the ones the op writes that any validation reads — see
// admitLocks; pass nil for an op that validates nothing on no table any
// validation reads.
//
// build runs after the fence on lockTables, so it sees the effects of
// every op admitted before it on those tables, and no op on them can be
// admitted between build's check and the enqueue. build's error is
// returned unchanged — it is the user-facing refusal, so its text is
// exactly what it was before admission existed. The op's own apply error
// comes back unwrapped too (the runOp rule); only a writer outcome with
// no apply error (a seal, a halt) is labeled with the op's tenant.
//
// For a no-wait tenant (noWaitKinds) admit stops at the
// acknowledgement: the apply wrapper is never installed and the ticket
// is never waited on, so the caller's answer is entirely build's.
func (s *Store) admit(lockTables []string, build func() (writeback.Op, error)) error {
	unlock := takeTableLocks(lockTables)
	defer unlock()

	var (
		buildErr error
		applyErr error
		tenant   string
		// wait is admit's answer for THIS op: false for a noWaitKinds
		// kind, which skips both the apply wrapper and the ticket wait.
		// It is written inside the callback (the caller's goroutine) and
		// read after it, so there is no race; the default only matters
		// when the build failed, and then buildErr is returned first.
		wait = true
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
		wait = waitsForApply(op)
		if wait {
			// The apply's own error reaches the caller unwrapped, exactly
			// as runOp's wrapper made it (the caller matches on the
			// refusal's text). The writer resolves the ticket after this
			// returns, so reading applyErr after Wait is ordered after
			// the apply. A no-wait tenant installs no wrapper at all:
			// without the Wait the read would race the writer, and its
			// refusals all ran in build above.
			inner := op.Apply
			op.Apply = func(tx *sql.Tx, payload any) error {
				applyErr = inner(tx, payload)
				return applyErr
			}
		}
		return op, nil
	})
	switch {
	case buildErr != nil:
		return buildErr
	case err != nil:
		return fmt.Errorf("%s: %w", tenant, err)
	}
	if !wait {
		// The acknowledgement point: Enqueue handed this ticket out only
		// after the op's journal record was fsynced, so the caller's
		// write is durable and the commit now follows behind the writer.
		// Nothing here may read the apply's result — a fence on the
		// op's tables is what settles it (noWaitKinds).
		return nil
	}
	if werr := tk.Wait(); werr != nil && applyErr == nil {
		return fmt.Errorf("%s: %w", tenant, werr)
	}
	return applyErr
}

// admitOp admits one Durable op that needs no validation of its own: the
// build callback just constructs the op, and the lock set is the op's
// own writes' intersection with validationReadTables (admitLocks).
func admitOp[T any](s *Store, kind, label, key string, writes []string, p T, apply func(tx *sql.Tx, payload T) error) error {
	return s.admit(admitLocks(writes), func() (writeback.Op, error) {
		return writeback.Durable(kind, label, key, writes, p, apply), nil
	})
}
