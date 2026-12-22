package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"

	"github.com/ChristianWSmith/spectra/internal/writeback"
)

// The chaining producers' fences (write-back plan §4.4): a producer that
// writes and then reads back what it wrote must learn when that write was
// DROPPED. The plain read fence (fenced.go) waits for the op but never
// fails on it — its tables are exactly as they were before the attempt —
// so a producer that trusted only that fence would build on the rows the
// dropped op never replaced and stamp its result fresh.
//
// fenceChain below is that producer's fence: FenceOps waits for the
// pending ops under (tenant, keys) and reports ErrDropped for one of
// them, but only while it is still in the writer's queue — resolveLocked
// takes a resolved op out of the queue, so a drop that landed BEFORE the
// fence call is invisible to it. That is why the store also KEEPS the
// ticket of every op of a chaining tenant (remembered at enqueue in
// writer.go, taken by the fence): a ticket reports its own op's outcome
// for as long as the book holds it, applied or dropped, queued or not.
// The fence resolves the kept tickets after FenceOps, so ErrDropped
// covers both windows — plan §4.4's "keeps the tickets of its own
// earlier ops and calls FenceOps on them before the dependent read".

// The op labels (writeback tenants) of the chaining Derived tenants.
// They are the labels the store already enqueues these writes under;
// the chain fences name them here so one spelling serves the enqueue and
// the fence.
const (
	// DerivationOp is WriteDerivation's writeback tenant (its op label),
	// exported so a chain test can name it in SPECTRA_TEST_DROP_OPS.
	DerivationOp = "couldn't save the derivation"
	// FloorScanOp is SaveFloorScan's writeback tenant.
	FloorScanOp = "couldn't save the floor scan record"
	// MapGeometryHashOp is PublishMapGeometryHash's writeback tenant.
	MapGeometryHashOp = "map-geometry-hash"
	// careerRebuildOp is rebuildCareer's writeback tenant (analytics.go).
	careerRebuildOp = "rebuild career"
	// careerTable is the rollup table the career chain fences on: the one
	// table rebuildCareer writes and a metric statement may read.
	careerTable = "player_career"
)

// chainTenant reports whether op's tenant keeps its tickets in the book:
// the four tenants whose producers read back their own writes (the
// derivations, the floor scan, the map geometry hash and the career
// rollup — the metric statement fence in FenceCareerRollup consults the
// rebuild's ticket). Every other tenant's tickets are dropped at enqueue
// — no chain consults them.
func chainTenant(tenant string) bool {
	switch tenant {
	case DerivationOp, FloorScanOp, MapGeometryHashOp, careerRebuildOp:
		return true
	}
	return false
}

// chainTickets is the book of kept tickets, keyed by tenant + NUL + key.
// It remembers the MOST RECENT op under a key (an older one was
// superseded, and a superseded ticket resolves through its replacement
// anyway) and forgets an entry when a fence takes it, so a producer's
// own chain cleans its book as it goes. The cap only bounds a key no
// fence ever consults; eviction degrades such a key to FenceOps alone.
type chainTickets struct {
	mu    sync.Mutex
	tix   map[string]writeback.Ticket
	order []string
}

// chainTicketCap bounds the book for keys no chain fence ever takes
// (a run that failed before its fence, a fixture's write). Well above
// the number of keys one producer's chain can hold.
const chainTicketCap = 4096

func newChainTickets() *chainTickets {
	return &chainTickets{tix: make(map[string]writeback.Ticket)}
}

// chainTicketKey is the book's one key spelling.
func chainTicketKey(tenant, key string) string { return tenant + "\x00" + key }

// remember records op's ticket under its (tenant, key). Called from
// enqueue for the chaining tenants only; a newer op under the same key
// replaces the remembered ticket. An UNKEYED chain op is remembered too
// (the career rollup is unkeyed — each rebuild owns its own scope, so it
// must never coalesce): its book key is the bare tenant, and the newest
// rebuild's ticket is the right one to judge, because a whole-table
// rebuild that applied supersedes whatever an earlier one left behind.
func (b *chainTickets) remember(op writeback.Op, tk writeback.Ticket) {
	if b == nil || !chainTenant(op.Tenant) {
		return
	}
	k := chainTicketKey(op.Tenant, op.Key)
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, ok := b.tix[k]; !ok {
		b.order = append(b.order, k)
	}
	b.tix[k] = tk
	for len(b.order) > chainTicketCap {
		old := b.order[0]
		b.order = b.order[1:]
		delete(b.tix, old) // a taken key is already gone: a no-op
	}
}

// take returns and forgets the ticket kept for (tenant, key).
func (b *chainTickets) take(tenant, key string) (writeback.Ticket, bool) {
	if b == nil {
		return writeback.Ticket{}, false
	}
	k := chainTicketKey(tenant, key)
	b.mu.Lock()
	defer b.mu.Unlock()
	tk, ok := b.tix[k]
	if ok {
		delete(b.tix, k)
	}
	return tk, ok
}

// restore puts a taken ticket back: a fence that REPORTED a drop leaves
// the ticket in the book, so every later fence on that key keeps
// reporting it until a newer op under the key replaces it. The producer
// that reads this chain must refuse on every attempt, not just the
// first — a consumed ticket would let the second attempt build on the
// rows the dropped write never replaced. The original order entry is
// still there, so no second one is appended.
func (b *chainTickets) restore(tenant, key string, tk writeback.Ticket) {
	if b == nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.tix[chainTicketKey(tenant, key)] = tk
}

// fenceChain waits for the pending ops under (tenant, keys) and resolves
// the tickets the book kept for them: ErrDropped (or ErrHalted) stops the
// producer, exactly as the write's own failure did before write-back.
// It must never run inside an op's apply — the writer would wait on
// itself (fenced.go's rule).
func (s *Store) fenceChain(ctx context.Context, tenant string, keys []string) error {
	if s.w == nil {
		return nil
	}
	if err := s.w.FenceOps(ctx, tenant, keys); err != nil {
		return err
	}
	for _, key := range keys {
		tk, ok := s.chainTix.take(tenant, key)
		if !ok {
			continue
		}
		// The op is resolved by now (FenceOps waited for anything still
		// queued under this key), so the State read below does not block
		// on a write the fence has not reached; it reads the outcome the
		// ticket kept, including a drop that resolved before the
		// FenceOps scan — the outcome Ticket.Wait (test-only since plan
		// §7 step 8.1) used to return here. A non-terminal state means a
		// newer op under this key superseded the kept ticket after the
		// scan above; FenceOps waits for it, and the loop re-reads.
		for {
			st := tk.State()
			if st == writeback.StatePending || st == writeback.StateStarted {
				if err := s.w.FenceOps(ctx, tenant, []string{key}); err != nil && !errors.Is(err, writeback.ErrDropped) {
					s.chainTix.restore(tenant, key, tk)
					return err
				}
				continue
			}
			var err error
			switch st {
			case writeback.StateDropped:
				err = writeback.ErrDropped
			case writeback.StateHalted:
				err = writeback.ErrHalted
			}
			if err != nil {
				// Put the ticket back: a drop is reported on EVERY fence of
				// this key until a newer write replaces it, so a producer
				// that retries (the read gate computes a unit per read) keeps
				// refusing instead of building on the lost write on its
				// second attempt.
				s.chainTix.restore(tenant, key, tk)
				return err
			}
			break
		}
	}
	return nil
}

// FenceDerivations waits for the pending derivation writes of matchID
// under the named derivations (WriteDerivation's tenant and keys) and
// returns ErrDropped when one of them was dropped. Every read of a
// derivation's rows already fences on its tables; this is the chain
// fence a producer calls before it builds on what it wrote (plan §4.4):
// analytics.compute after RoundAttribution, before AimFacts and
// AimRules, and before the career rollup; the encounter build after
// RoundAttribution and around the map geometry hash.
func (s *Store) FenceDerivations(ctx context.Context, matchID int64, derivations ...string) error {
	keys := make([]string, len(derivations))
	for i, d := range derivations {
		keys[i] = fmt.Sprintf("%d:%s", matchID, d)
	}
	return s.fenceChain(ctx, DerivationOp, keys)
}

// FenceFloorScans waits for the pending floor-scan writes of the given
// matches (spots and scan hash, one op) and returns ErrDropped when one
// was dropped: the elevation document and the replay republish are built
// from the spots those ops write (plan §4.4's floor chain).
func (s *Store) FenceFloorScans(ctx context.Context, matchIDs []int64) error {
	keys := make([]string, len(matchIDs))
	for i, id := range matchIDs {
		keys[i] = fmt.Sprintf("match:%d", id)
	}
	return s.fenceChain(ctx, FloorScanOp, keys)
}

// FenceMapGeometryHash waits for the pending geometry-hash publish of one
// map and returns ErrDropped when it was dropped: the encounter stamp
// embeds that hash and stampCurrentSQL joins it against the published
// row, so a lost publish stops the build (plan §4.4).
func (s *Store) FenceMapGeometryHash(ctx context.Context, mapName string) error {
	return s.fenceChain(ctx, MapGeometryHashOp, []string{mapName})
}

// FenceCareerRollup waits for the career-rollup writes when stmt reads
// the rollup (its table set says so — the memoized extraction the read
// fence already uses, so the check is free after the first sighting) and
// returns ErrDropped when the last rebuild was lost. It is the chain
// fence of every producer that READS the rollup: the metric statement
// that folds player_career must not run over a rollup whose rebuild was
// dropped — or is still pending — or it would store values fresh over
// rows the rebuild never refreshed (plan §4.4; found by the derived-drop
// differential test). A reported drop stays reported (the ticket is
// restored) until a new rebuild is enqueued, so every later compute
// keeps refusing; the next analysis pass rebuilds and heals it.
func (s *Store) FenceCareerRollup(ctx context.Context, stmt string) error {
	if !slices.Contains(sqlTables(stmt), careerTable) {
		return nil
	}
	// The owed rebuild (analytics.go) is enqueued before the chain fence
	// waits on it, so a read after an import sees the flushed rollup.
	if err := s.flushCareer(); err != nil {
		return err
	}
	return s.fenceChain(ctx, careerRebuildOp, []string{careerRebuildKey})
}
