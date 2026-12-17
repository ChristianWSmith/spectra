package metrics

// Plan 5.9 scenario 4: the upstream is PENDING in the overlay when the
// dependent is requested. x's store op has not applied (Manual mode),
// so y's read has to wait on it — through the metric read fence's
// upstream-closure exclusion (the freshness decision for a y unit waits
// on every pending op of y's upstream closure, plan §5.1 item 4) — and
// then compute y against x's PERSISTED rows. The rows both reads serve
// must equal what a synchronous store (the twin, every op applying as
// soon as it is enqueued) produces for the same sequence.
//
// Phase 9 (plan 9.1) re-ran this with the upstream-overlay binding on:
// ensureInputs no longer calls FenceMetricUnits — it collects the
// overlay rows instead — but this scenario's wait is the freshness
// fence's, which the binding does not touch (a value that is behind
// still computes; the binding only changes where a pending upstream's
// rows come from). By the time y's statement runs, x's op has resolved
// (the fence applied it, and y's StampUnit sits behind it in the
// writer's queue), so x reads from metric_values exactly as before and
// the assertions below stand unchanged. The shape where the binding
// actually carries rows — y's OWN read computing the upstream — is
// TestRefBindingMatchesPersisted's.

import (
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
	"github.com/ChristianWSmith/spectra/internal/store/storetest"
)

// lazyUpstreamPendingName is the dependent this scenario saves: it reads
// the builtin match_kills through metric('…'), so its compute owes the
// upstream unit.
const lazyUpstreamPendingName = "lazy_dep_upstream_pending"

// TestLazyDependentWaitsOnPendingUpstream runs the sequence twice —
// the Manual-mode store where x stays pending, and a twin opened
// before the switch (Deferred, production) where every op applies as
// soon as it is enqueued — and compares both reads' served rows.
func TestLazyDependentWaitsOnPendingUpstream(t *testing.T) {
	// The twin first: it must open before ManualWriteback arms the
	// switch (Open reads it once, at writer creation).
	twin := seededStore(t)
	twinUp, twinDep := lazyUpstreamPendingReads(t, twin, false)

	storetest.ManualWriteback(t)
	manual := seededStore(t)
	up, dep := lazyUpstreamPendingReads(t, manual, true)

	if a, b := strings.Join(lazyUnitKeys(up), "\n"), strings.Join(lazyUnitKeys(twinUp), "\n"); a != b {
		t.Errorf("the pending upstream's own read differs from the twin's\nmanual: %v\ntwin:   %v", a, b)
	}
	if a, b := strings.Join(lazyUnitKeys(dep), "\n"), strings.Join(lazyUnitKeys(twinDep), "\n"); a != b {
		t.Errorf("the dependent's rows differ from the synchronous twin's\nmanual: %v\ntwin:   %v", a, b)
	}
	if len(dep) == 0 {
		t.Fatal("the dependent read served no rows")
	}
}

// lazyUpstreamPendingReads reads x alone (its store op stays pending
// under the manual flag), then reads y while x is pending, and returns
// both reads' rows. Under the manual flag it pins the scenario's two
// claims: x really is pending when y is requested, and y's read really
// waited for x's op (its overlay entry is gone when y returns).
func lazyUpstreamPendingReads(t *testing.T, st *store.Store, manual bool) (up, dep []models.MetricValue) {
	t.Helper()
	InstallReadGate(st)
	m1 := lazyMatch(t, st)
	depID := lazyDependentMetric(t, st, lazyUpstreamPendingName, lazyDoubleExpr, []string{"match_kills"})
	kills := lazyMetricID(t, st, "match_kills")
	scope := store.RawScope{MatchID: m1}

	// x: computed and served from the overlay, its op pending.
	up, err := st.GetMetricValuesForMatch(m1, []int64{kills})
	if err != nil {
		t.Fatalf("upstream read: %v", err)
	}
	if len(up) == 0 {
		t.Fatalf("the upstream read served no rows for match %d", m1)
	}
	if manual {
		if _, ok := st.OverlayGet(kills, scope); !ok {
			t.Fatal("the upstream's store op already applied: x must be pending in the overlay when y is requested")
		}
	}

	// y while x is pending: the gate waits on x's op (the read fence's
	// upstream-closure exclusion never skips an op of y's own
	// upstream), then computes y from x's persisted rows.
	dep, err = st.GetMetricValuesForMatch(m1, []int64{depID})
	if err != nil {
		t.Fatalf("dependent read: %v", err)
	}
	if manual {
		if _, ok := st.OverlayGet(kills, scope); ok {
			t.Fatal("the dependent's read returned while the upstream's op was still pending: it must wait on it")
		}
	}
	return up, dep
}
