package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// TestConcurrentMetricSavesCannotCloseACycle pins the metric
// cycle check's critical section (plan 4.5 item 1). The check used to
// read the graph (ListMetricEdges) and then save in a SEPARATE
// transaction, so two saves released together could each read a graph
// without the other's new edge, both pass, and store a loop — the
// pre-existing race admission fixes. Now the check runs inside the
// save's admission over metrics + metric_deps, so the second caller
// fences on the first save's committed edges and is refused with the
// same cycle message the single-threaded flow has always produced.
//
// Each round releases two saves together (a barrier), each referencing
// the other: exactly one is admitted, the loser carries the cycle
// refusal, and the stored graph stays acyclic after every round.
func TestConcurrentMetricSavesCannotCloseACycle(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "cycle-race.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := &MetricsService{st: st}

	// enough rounds that a check-then-save window which still existed
	// would be hit rather than luckily stepped over.
	const rounds = 20
	for r := 0; r < rounds; r++ {
		names := [2]string{fmt.Sprintf("cycle_race_a_%d", r), fmt.Sprintf("cycle_race_b_%d", r)}
		for _, name := range names {
			if _, err := svc.SaveMetric(models.MetricRow{
				Name: name, Title: name, Origin: "user", Expr: refSource,
			}); err != nil {
				t.Fatalf("seed %s: %v", name, err)
			}
		}
		rows := [2]models.MetricRow{}
		for i, name := range names {
			m, err := st.GetMetricByName(name)
			if err != nil {
				t.Fatalf("load %s: %v", name, err)
			}
			rows[i] = m
		}

		start := make(chan struct{})
		errs := make([]error, 2)
		var wg sync.WaitGroup
		for i := range rows {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				<-start
				// Each save points at the OTHER metric: whichever is
				// admitted first makes the second one a loop.
				other := names[1-i]
				_, errs[i] = svc.SaveMetric(models.MetricRow{
					ID: rows[i].ID, Name: rows[i].Name, Title: rows[i].Title,
					Origin: rows[i].Origin, Format: rows[i].Format,
					Expr: fmt.Sprintf("SELECT subject_key, dim, value FROM metric('%s')", other),
				})
			}(i)
		}
		close(start)
		wg.Wait()

		if (errs[0] == nil) == (errs[1] == nil) {
			t.Fatalf("round %d outcomes = (%v, %v): exactly one save may be admitted", r, errs[0], errs[1])
		}
		loser := errs[0]
		if loser == nil {
			loser = errs[1]
		}
		if !strings.Contains(loser.Error(), "cycle") {
			t.Fatalf("round %d loser error = %v, want the cycle refusal", r, loser)
		}
	}

	// The stored graph is acyclic after every round: no pair of metrics
	// references each other (the walk is the save's own rule over the
	// edges the saves wrote).
	edges, err := st.ListMetricEdges()
	if err != nil {
		t.Fatalf("ListMetricEdges: %v", err)
	}
	onPath := map[string]bool{}
	done := map[string]bool{}
	var visit func(n string) bool
	visit = func(n string) bool {
		if onPath[n] {
			return false
		}
		if done[n] {
			return true
		}
		onPath[n] = true
		for _, dep := range edges[n] {
			if !visit(dep) {
				return false
			}
		}
		onPath[n] = false
		done[n] = true
		return true
	}
	for from := range edges {
		if !visit(from) {
			t.Fatalf("the stored metric graph holds a cycle through %q", from)
		}
	}
}
