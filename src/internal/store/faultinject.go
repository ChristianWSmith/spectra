package store

import (
	"database/sql"
	"errors"
	"log"
	"math/rand"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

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
// may themselves contain colons, so the split is on the FIRST one). Two
// non-selector entries turn on random injection for the differential
// test (step 6.8): "p=<fraction>" drops every Derived op with that
// probability and "seed=<n>" makes the choice reproducible (the test
// logs the seed it used). It is read at enqueue time and re-parsed only
// when the environment string changes, so a test may set it after the
// store is open. Durable ops are never selected: dropping one would
// halt the writer, which is not a fault this seam exists to simulate.
// nil/empty = no injection.

// testDropEnv is the environment switch the selector list is read from.
const testDropEnv = "SPECTRA_TEST_DROP_OPS"

// failInjectedApply is the replacement apply of a selected op: it fails
// before writing anything, which under the writer's savepoint rule is the
// same outcome as any other apply failure — the op drops and the table
// keeps the rows it had before the attempt.
func failInjectedApply(_ *sql.Tx, _ any) error {
	return errors.New("injected write failure")
}

// droppedOp is the writer's OnDrop hook (store.go wires it): it logs
// every dropped Derived op — the one line a lost write leaves in
// production, and what the derived-drop differential test reads back to
// name the ops its seed injected (plan 6.8) — then hands the op to the
// metric tenant's overlay, which only cares about its own.
func (s *Store) droppedOp(op writeback.Op, seq uint64, err error) {
	log.Printf("writeback: dropped op tenant=%q key=%q: %v", op.Tenant, op.Key, err)
	s.overlay.onDrop(op, seq, err)
}

// dropFaultsAllowed gates the switch the way main gates its dev-only
// sibling (SPECTRA_WRITEBACK_SLOW_APPLY): a release build turns it off at
// start (SetDropFaultsAllowed), so the variable does nothing there. It is
// on by default, which is what the store's own tests rely on.
var dropFaultsAllowed atomic.Bool

func init() { dropFaultsAllowed.Store(true) }

// SetDropFaultsAllowed turns the SPECTRA_TEST_DROP_OPS switch on or off for
// this process. main calls it with version == "dev" before any store exists.
func SetDropFaultsAllowed(on bool) { dropFaultsAllowed.Store(on) }

// dropFault is the process-wide selector state: tests set and clear the
// environment (t.Setenv), so the parse is keyed by the value last seen
// rather than taken once at Open.
var dropFault struct {
	mu   sync.Mutex
	env  string
	sels []dropSelector
	prob float64
	seed int64
	rnd  *rand.Rand
}

// dropFaultHit reports whether op is selected for injection, replacing
// its apply when it is. Only the transactional Apply is swapped — the
// one fault-injection path exists for is a failing batch apply.
func dropFaultHit(op *writeback.Op) bool {
	if op.Class != writeback.ClassDerived || op.OutsideTx || op.Apply == nil {
		return false
	}
	if !dropFaultsAllowed.Load() {
		return false
	}
	v := os.Getenv(testDropEnv)
	if v == "" {
		return false
	}
	dropFault.mu.Lock()
	if dropFault.env != v {
		dropFault.env = v
		dropFault.sels, dropFault.prob, dropFault.seed = parseDropFault(v)
		dropFault.rnd = rand.New(rand.NewSource(dropFault.seed))
	}
	sels, prob, rnd := dropFault.sels, dropFault.prob, dropFault.rnd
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
	if prob > 0 && rnd.Float64() < prob {
		op.Apply = failInjectedApply
		return true
	}
	return false
}

// dropSelector is one parsed selector: a tenant, optionally narrowed to
// one coalescing key.
type dropSelector struct {
	tenant string
	key    string
}

// parseDropFault splits the comma-separated value: entries "p=<f>" and
// "seed=<n>" set the random-injection probability and its seed (a
// missing seed starts from 0, so the same value always yields the same
// drop sequence), everything else is a selector — an entry without a
// colon names a tenant, one with a colon names tenant:key, and since
// keys may contain colons the split takes only the first.
func parseDropFault(v string) (sels []dropSelector, prob float64, seed int64) {
	for _, p := range strings.Split(v, ",") {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if strings.HasPrefix(p, "p=") {
			if f, err := strconv.ParseFloat(p[2:], 64); err == nil {
				prob = f
				continue
			}
		}
		if strings.HasPrefix(p, "seed=") {
			if n, err := strconv.ParseInt(p[5:], 10, 64); err == nil {
				seed = n
				continue
			}
		}
		tenant, key, _ := strings.Cut(p, ":")
		sels = append(sels, dropSelector{tenant: tenant, key: key})
	}
	return sels, prob, seed
}
