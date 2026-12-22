package analytics

import (
	"context"
	"errors"
	"testing"
)

// A pass cancelled before its first write stops at the step boundary: it returns the cancel,
// writes no derivation stamp, and leaves the match behind.
func TestCancelledAnalysisPassDoesNotStamp(t *testing.T) {
	st, id := seedStampedMatch(t)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := ComputeContextDeferCareer(ctx, st, id, stampCfg(), nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("ComputeContextDeferCareer(cancelled) err = %v, want context.Canceled", err)
	}
	if stampsCurrent(t, st, id) {
		t.Fatal("match current after a cancelled pass, want behind (the match stays retryable)")
	}
	// A live context completes the same pass and stamps it: the stopped pass is retryable.
	if err := ComputeContextDeferCareer(context.Background(), st, id, stampCfg(), nil); err != nil {
		t.Fatalf("retry: %v", err)
	}
	if !stampsCurrent(t, st, id) {
		t.Fatal("match behind after the retry, want current")
	}
}
