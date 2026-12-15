package store

import (
	"strings"
	"sync"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/writeback"
)

// sqlTables is the read fence's view of a query: every physical table
// the statement reads, extracted by the metric gate's own resolver (the
// one parser that also derives a metric's touched set — plan 6 item 10),
// memoized per distinct query text because store reads are almost all
// constants. A statement it cannot resolve returns writeback.AllTables:
// the fence waits on every pending op rather than on none, so an
// extraction gap fails closed instead of letting a read through.
//
// The result is shared through the memo and must not be mutated.
func sqlTables(q string) []string {
	if v, ok := sqlTablesMemo.Load(q); ok {
		return v.([]string)
	}
	out := resolveSQLTables(q)
	sqlTablesMemo.Store(q, out)
	return out
}

var sqlTablesMemo sync.Map // query text → []string

// unresolvedQueries records, in test builds, every query sqlTables had
// to fail closed on. TestEveryStoreQueryResolves asserts it is empty
// after the store's and metrics' own read queries have been through
// sqlTables.
var unresolvedQueries sync.Map // query text → struct{}

// resolveSQLTables lexes and resolves one statement. Only a SELECT or
// WITH statement resolves to a table set here: a write or anything the
// lexer refuses falls closed to every table (the fence's readers are
// reads, but the fallback must be safe for whatever reaches it). Two
// shapes resolve without tables: a PRAGMA reads schema and auxiliary
// state, never table rows (the store's own PRAGMA read is
// database_list), and EXPLAIN wraps a statement whose tables are the
// ones the fence needs.
func resolveSQLTables(q string) []string {
	toks, err := lexSQL(q)
	if err != nil || len(toks) == 0 {
		return recordUnresolved(q)
	}
	if toks[len(toks)-1].text == ";" {
		toks = toks[:len(toks)-1]
	}
	if len(toks) == 0 {
		return recordUnresolved(q)
	}
	// EXPLAIN [QUERY PLAN] <statement>: fence on the statement itself.
	for len(toks) > 0 && strings.EqualFold(toks[0].text, "explain") {
		toks = toks[1:]
	}
	if len(toks) >= 2 && strings.EqualFold(toks[0].text, "query") && strings.EqualFold(toks[1].text, "plan") {
		toks = toks[2:]
	}
	if len(toks) == 0 {
		return recordUnresolved(q)
	}
	lead := strings.ToLower(toks[0].text)
	if toks[0].kind != 'i' {
		return recordUnresolved(q)
	}
	if lead == "pragma" {
		return []string{} // schema/aux state only — no table to wait on
	}
	if lead != "select" && lead != "with" {
		return recordUnresolved(q)
	}
	touched, gerr := resolveTables(toks)
	if gerr != nil {
		return recordUnresolved(q)
	}
	return touched
}

// recordUnresolved is the fail-closed branch: AllTables, plus a record
// in test builds so the pin below can see it.
func recordUnresolved(q string) []string {
	if testing.Testing() {
		unresolvedQueries.Store(q, struct{}{})
	}
	return []string{writeback.AllTables}
}
