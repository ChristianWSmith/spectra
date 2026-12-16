package store

import (
	"fmt"
	"sync"
)

// The app-side id allocator (plan 4.5 item 2, step 3.6): every create
// that used to take its id from SQLite's AUTOINCREMENT takes it from
// here instead, before the op is enqueued, and the apply inserts that
// explicit id. The counter is seeded once per Open from
// `SELECT COALESCE(MAX(id),0)+1` per table — AFTER journal replay
// (plan 3.5 step 8, so a replayed row's id is already in MAX) and
// BEFORE the restart repair — and handed out under its own mutex.
//
// Why a partial conversion is not an option: an enqueue-time counter and
// AUTOINCREMENT on the same table hand out the same ids (AUTOINCREMENT
// counts from the table's high-water mark, the counter from MAX(id)), so
// the two collide on the next insert. Every create on a table below
// therefore carries its id in the op payload — which is also what makes
// replay deterministic: the record carries the id the first run chose,
// and replay inserts the same row instead of asking SQLite for a new one.
//
// An id allocated for an op that is never enqueued (a seal, a failed
// validation) is simply skipped; a gap is never reused, and nothing
// reads these tables' ids for ordering except query_history's cap
// (ORDER BY id DESC), which keeps the NEWEST rows — the highest ids,
// which is what monotonic allocation gives it.

// idTables are the tables whose creates take an id from the allocator.
// Report templates, plugins and builtin overrides are NOT here: their
// primary keys are TEXT identities chosen by the caller (slug, plugin id,
// override key), so nothing on them is generated. encounter_windows and
// the analysis tables are not here either: only Derived ops write them,
// so AUTOINCREMENT there never meets this counter.
var idTables = []string{
	"matches",
	"jobs",
	"metrics",
	"zone_sets",
	"saved_queries",
	"query_history",
	"components",
}

// idAlloc hands out the next id per table. One mutex covers the map, so
// two concurrent creates on the same table can never receive the same
// id, and a range allocation (a plugin replace's N rows) is contiguous.
type idAlloc struct {
	mu       sync.Mutex
	counters map[string]int64
}

// newIDAlloc returns an allocator that has not been seeded: seed must
// run before the first next (Open's order guarantees it — see seedIDs).
func newIDAlloc() *idAlloc {
	return &idAlloc{counters: make(map[string]int64, len(idTables))}
}

// seed reads each table's next id into the counter. It runs on the
// store's read surface (fenced — nothing is pending this early, and the
// read pool has not opened yet, so the write handle serves it).
func (a *idAlloc) seed(q rowQuerier, tables []string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, table := range tables {
		if !isIDTable(table) {
			// The table names are package constants; a name that is not
			// on the list is a programming error, not a query to run.
			return fmt.Errorf("no id counter for table %q", table)
		}
		var next int64
		if err := q.QueryRow(`SELECT COALESCE(MAX(id),0)+1 FROM ` + table).Scan(&next); err != nil {
			return fmt.Errorf("couldn't initialize the %s id counter: %w", table, err)
		}
		a.counters[table] = next
	}
	return nil
}

// next hands out one id on table. The table must have been seeded.
//
// The counter alone is not enough: a writer that inserts id-carrying
// rows OUT-OF-BAND — the synthetic seed fixture, a test's direct INSERT,
// anything that bypasses the store — advances the table past what the
// counter last saw, and the next create would then hand out an id that
// already exists (SQLite refuses it with a UNIQUE error the caller
// reports as a name clash). So every allocation re-reads MAX(id) and
// takes the larger of the two. The read runs inside the mutex, so two
// concurrent creates can never both take the same id, and the counter
// never moves DOWN when rows are deleted (MAX falls, the counter does
// not — gaps stay unused, which ids.go's header already promises).
//
// A failed read keeps the counter rather than failing the create: the
// same database is about to run the insert, which surfaces any real
// problem with its own error.
func (a *idAlloc) next(q rowQuerier, table string) int64 {
	return a.nextN(q, table, 1)[0]
}

// nextN hands out n consecutive ids on table (the range a multi-row
// replace needs: one per definition, aligned with the defs, so the apply
// can insert each row with the id the enqueue reserved for it).
func (a *idAlloc) nextN(q rowQuerier, table string, n int) []int64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	start, ok := a.counters[table]
	if !ok {
		panic(fmt.Sprintf("store: id counter for table %q was never seeded", table))
	}
	var max int64
	if err := q.QueryRow(`SELECT COALESCE(MAX(id),0) FROM ` + table).Scan(&max); err == nil && max >= start {
		start = max + 1
	}
	a.counters[table] = start + int64(n)
	ids := make([]int64, n)
	for i := range ids {
		ids[i] = start + int64(i)
	}
	return ids
}

// isIDTable reports whether table is one of idTables.
func isIDTable(table string) bool {
	for _, t := range idTables {
		if t == table {
			return true
		}
	}
	return false
}

// idArg is the id an id-carrying INSERT binds: the one the allocator
// handed out at enqueue, or NULL — SQLite's own row assignment — for a
// record written before ids moved into the app (such a record carries
// 0). Replay runs BEFORE the counter seeds (plan 3.5 step 8), so an id
// SQLite assigns here is already in MAX(id) when the counter seeds and
// the two can never hand out the same one.
func idArg(id int64) any {
	if id > 0 {
		return id
	}
	return nil
}

// idArgAt is idArg for a range allocation: the id reserved for row i, or
// NULL when the record carries no range for it (a shorter record written
// before ids moved into the app, or a def the range did not cover).
func idArgAt(ids []int64, i int) any {
	return idArg(idAt(ids, i))
}

// idAt is the id a range allocation reserved for row i, 0 when it
// reserved none — idArg turns that 0 into SQLite's own row assignment.
func idAt(ids []int64, i int) int64 {
	if i < 0 || i >= len(ids) {
		return 0
	}
	return ids[i]
}

// seedIDs seeds every id counter (plan 3.5 step 8): it runs in Open
// after startJournal — replay first, so a replayed create's id is in
// MAX(id) — and before the restart repair.
func (s *Store) seedIDs() error {
	return s.ids.seed(fencedReads{s}, idTables)
}
