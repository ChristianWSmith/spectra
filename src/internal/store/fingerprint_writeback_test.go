package store

import (
	"testing"
)

// The per-tenant Manual-mode reader tests (write-back plan 6): each
// Derived tenant's write no longer waits for its commit, so each test
// shows that tenant's reader SEEING the write through the read fence —
// in Manual mode nothing applies until a fence drives it, and the
// reader's fence is what drives it here.

// TestPublishFingerprintsReadsThroughFence: the published-fingerprint
// reader (what every stamp freshness check joins) sees a publish that
// returned before its commit.
func TestPublishFingerprintsReadsThroughFence(t *testing.T) {
	ManualWriteback(t)
	s := mustOpenMemory(t)
	if err := s.PublishFingerprints(map[string]string{"KillCredit": "fp-fence"}); err != nil {
		t.Fatalf("PublishFingerprints: %v", err)
	}
	fps, err := s.PublishedFingerprints()
	if err != nil {
		t.Fatalf("PublishedFingerprints: %v", err)
	}
	if got := fps[defaultTickRate]["KillCredit"]; got != "fp-fence" {
		t.Fatalf("published KillCredit fingerprint = %q, want fp-fence", got)
	}
}
