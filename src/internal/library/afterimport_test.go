package library

// The after-import hook contract (Options.AfterImport): it runs once per
// imported match, with the match id, after the analyze pass.

import (
	"sync"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// TestAfterImportRunsOnceWithMatchID: the hook is called once with the job's
// match id, and the job still ends done.
func TestAfterImportRunsOnceWithMatchID(t *testing.T) {
	var mu sync.Mutex
	var got []int64
	im, st := newTestImporterWith(t, Options{
		Parse: fakeParse,
		AfterImport: func(matchID int64) {
			mu.Lock()
			got = append(got, matchID)
			mu.Unlock()
		},
	})
	ids := im.Enqueue([]string{writeDemo(t, "after-import.dem", "1")})
	job := waitStatus(t, st, ids[0], models.JobDone)
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 1 || got[0] != job.MatchID || job.MatchID == 0 {
		t.Fatalf("AfterImport calls = %v, want one call with match %d", got, job.MatchID)
	}
}
