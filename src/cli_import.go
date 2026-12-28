package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/ChristianWSmith/spectra/internal/analytics"
	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/library"
	"github.com/ChristianWSmith/spectra/internal/metrics"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// runImport drives one import headlessly (-import): the same importer the app
// builds (newImporter), with the same start-up steps the app runs, and the
// same after-import work (profile pictures, floor scan). It has no time limit:
// a long import runs until it ends. Ctrl-C (or SIGTERM) cancels the job, which
// ends as cancelled and removes its staging; a second Ctrl-C ends at once. It
// returns the exit code; the library is closed (write-back drained) before it
// returns, so main can exit with the code.
func runImport(path string) int {
	if err := data.EnsureDirs(); err != nil {
		fmt.Fprintln(os.Stderr, "import:", err)
		return 1
	}
	st, err := store.Open(data.DBPath())
	if err != nil {
		fmt.Fprintln(os.Stderr, "import:", err)
		return 1
	}
	code := importWith(st, path)
	if err := st.Close(); err != nil {
		log.Printf("import: close library: %v", err)
	}
	return code
}

// importWith runs the import on an open library and returns the exit code.
func importWith(st *store.Store, path string) int {
	if err := analytics.PublishLiveFingerprints(st); err != nil {
		fmt.Fprintln(os.Stderr, "import:", err)
		return 1
	}
	// The metric value read gate: a read computes what it asks for that is
	// missing or behind (metrics.InstallReadGate, LAZY-METRICS-PLAN.md phase 1).
	metrics.InstallReadGate(st)
	kvs, b := headlessPrefs()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	computeLock := &sync.Mutex{}
	if err := library.ReconcileAnalysisStreams(st, computeLock); err != nil {
		log.Printf("replay analysis: reconcile: %v", err)
	}
	imp := newImporter(st, kvs, b, computeLock, nil, func(matchID int64) {
		importFollowUp(ctx, st, matchID)
	})
	defer imp.Shutdown()

	ids := imp.Enqueue([]string{path})
	if len(ids) == 0 {
		fmt.Fprintln(os.Stderr, "import: no job created")
		return 1
	}
	jobID := ids[0]
	go func() {
		<-ctx.Done()
		stop() // the next Ctrl-C has the default action and ends the process at once
		if err := imp.Cancel(jobID); err != nil {
			log.Printf("import: cancel: %v", err)
		}
	}()

	for {
		job, err := importJob(st, jobID)
		if err != nil {
			fmt.Fprintln(os.Stderr, "import:", err)
			return 1
		}
		switch job.Status {
		case models.JobDone:
			floorFollowUp(ctx, st, b)
			fmt.Printf("import ok: match %d (%s)\n", job.MatchID, path)
			return 0
		case models.JobFailed:
			fmt.Fprintf(os.Stderr, "import failed: %s\n", job.Error)
			return 1
		case models.JobCancelled:
			fmt.Fprintf(os.Stderr, "import cancelled: %s\n", path)
			return 1
		}
		select {
		case <-ctx.Done():
			// The cancel goroutine marks the job; keep polling until it lands.
		case <-time.After(200 * time.Millisecond):
		}
	}
}

// importJob reads one job's row.
func importJob(st *store.Store, id int64) (models.Job, error) {
	jobs, err := st.ListJobs()
	if err != nil {
		return models.Job{}, err
	}
	for i := range jobs {
		if jobs[i].ID == id {
			return jobs[i], nil
		}
	}
	return models.Job{}, fmt.Errorf("import: job disappeared")
}
