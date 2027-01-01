package mappack

// Pins for the shared work token the icon and sound jobs hold for their
// whole run (plan Part 5.3): each job takes ONE token from the machine
// budget before its work and hands it back on every exit path.

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/budget"
	"github.com/ChristianWSmith/spectra/internal/budget/budgettest"
)

// tokenFree reports whether one token can be taken from b within a short
// window (a held token makes the probe wait out the window and report
// false). A successful probe hands the token straight back.
func tokenFree(t *testing.T, b *budget.Budget) bool {
	t.Helper()
	done := make(chan struct{})
	timer := time.AfterFunc(100*time.Millisecond, func() { close(done) })
	defer timer.Stop()
	j, ok := b.Acquire(done, "test", "")
	if !ok {
		return false
	}
	j.Release()
	return true
}

// TestSharedTokenHeldWhileIconsAndSoundsRun: inside each job (the test
// seam fires after the token is taken), a one-token budget is fully
// held, so an outside acquire cannot get the token; after the job
// returns, the token is free again.
func TestSharedTokenHeldWhileIconsAndSoundsRun(t *testing.T) {
	jobs := map[string]func(b *budget.Budget) error{
		"icons": func(b *budget.Budget) error {
			_, _, err := ExtractIcons(filepath.Join(t.TempDir(), "no-cs2"), t.TempDir(), WithBudget(b))
			return err
		},
		"sounds": func(b *budget.Budget) error {
			_, _, err := ExtractSounds(filepath.Join(t.TempDir(), "no-cs2"), t.TempDir(), WithBudget(b))
			return err
		},
	}
	for job, run := range jobs {
		t.Run(job, func(t *testing.T) {
			b := budgettest.New(1)
			b.SetHeadroom(0) // hermetic: the real free-memory gate must not decide these tests
			var seen []string
			var heldInside bool
			orig := sharedJobHook
			sharedJobHook = func(name string) {
				seen = append(seen, name)
				if name == job {
					heldInside = !tokenFree(t, b)
				}
			}
			defer func() { sharedJobHook = orig }()

			_ = run(b) // no install: the job fails after its token is taken

			if len(seen) != 1 || seen[0] != job {
				t.Fatalf("job hooks seen = %v, want [%s]", seen, job)
			}
			if !heldInside {
				t.Errorf("%s job ran without holding the shared token", job)
			}
			if !tokenFree(t, b) {
				t.Errorf("%s job did not release the shared token on return", job)
			}
		})
	}
}

// TestSharedTokenReleasedOnError: a failing icons or sounds run (no
// install → error) gives the token back, so the next job is not starved.
func TestSharedTokenReleasedOnError(t *testing.T) {
	for _, job := range []string{"icons", "sounds"} {
		t.Run(job, func(t *testing.T) {
			b := budgettest.New(1)
			b.SetHeadroom(0) // hermetic: the real free-memory gate must not decide these tests
			var err error
			noCS2 := filepath.Join(t.TempDir(), "no-cs2")
			if job == "icons" {
				_, _, err = ExtractIcons(noCS2, t.TempDir(), WithBudget(b))
			} else {
				_, _, err = ExtractSounds(noCS2, t.TempDir(), WithBudget(b))
			}
			if err == nil {
				t.Fatalf("%s with no install: err = nil, want an error", job)
			}
			if !tokenFree(t, b) {
				t.Errorf("%s failed without releasing the shared token", job)
			}
		})
	}
}
