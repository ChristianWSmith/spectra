package store

import (
	"database/sql"
	"errors"
	"os"
	"strings"
	"sync"

	"github.com/ChristianWSmith/spectra/internal/writeback"
)

// The write-fault injection seam (write-back plan 7, step 6.8 and the
// §4.4 chain tests): SPECTRA_TEST_DROP_OPS names Derived ops whose apply
// fails as if the database had refused it, so the writer drops them
// exactly as it drops a real apply failure — retry once, savepoint
// rollback, StateDropped. A chain test then shows its producer stopping
// with ErrDropped instead of building on rows the write never replaced.
//
// The value is a comma-separated list of selectors, each either a tenant
// (every Derived op of that tenant) or "tenant:key" (that one op; keys
// may themselves contain colons, so the split is on the FIRST one). It is
// read at enqueue time and re-parsed only when the environment string
// changes, so a test may set it after the store is open. Durable ops are
// never selected: dropping one would halt the writer, which is not a
// fault this seam exists to simulate. nil/empty = no injection.

// testDropEnv is the environment switch the selector list is read from.
const testDropEnv = "SPECTRA_TEST_DROP_OPS"

// failInjectedApply is the replacement apply of a selected op: it fails
// before writing anything, which under the writer's savepoint rule is the
// same outcome as any other apply failure — the op drops and the table
// keeps the rows it had before the attempt.
func failInjectedApply(_ *sql.Tx, _ any) error {
	return errors.New("injected write failure")
}

// dropFault is the process-wide selector state: tests set and clear the
// environment (t.Setenv), so the parse is keyed by the value last seen
// rather than taken once at Open.
var dropFault struct {
	mu   sync.Mutex
	env  string
	sels []dropSelector
}

// dropFaultHit reports whether op is selected for injection, replacing
// its apply when it is. Only the transactional Apply is swapped — the
// one fault-injection path exists for is a failing batch apply.
func dropFaultHit(op *writeback.Op) bool {
	if op.Class != writeback.ClassDerived || op.OutsideTx || op.Apply == nil {
		return false
	}
	v := os.Getenv(testDropEnv)
	if v == "" {
		return false
	}
	dropFault.mu.Lock()
	if dropFault.env != v {
		dropFault.env = v
		dropFault.sels = parseDropSelectors(v)
	}
	sels := dropFault.sels
	dropFault.mu.Unlock()
	for _, sel := range sels {
		if sel.tenant != op.Tenant {
			continue
		}
		if sel.key == "" || sel.key == op.Key {
			op.Apply = failInjectedApply
			return true
		}
	}
	return false
}

// dropSelector is one parsed selector: a tenant, optionally narrowed to
// one coalescing key.
type dropSelector struct {
	tenant string
	key    string
}

// parseDropSelectors splits the comma-separated selector list. An entry
// without a colon names a tenant; one with a colon names tenant:key, and
// since keys may contain colons the split takes only the first.
func parseDropSelectors(v string) []dropSelector {
	parts := strings.Split(v, ",")
	out := make([]dropSelector, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		tenant, key, _ := strings.Cut(p, ":")
		out = append(out, dropSelector{tenant: tenant, key: key})
	}
	return out
}
