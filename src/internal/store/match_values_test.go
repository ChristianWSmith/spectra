package store

import (
	"testing"
	"time"
)

// TestMatchValuesRoundtrip: the server settings the demo carries (mp_maxrounds,
// mp_starting_losses) store and read back as written; an absent value stays
// nil (unknown), never a default.
func TestMatchValuesRoundtrip(t *testing.T) {
	s := openMem(t)

	idSet := saveTestMatch(t, s, "/d/set.dem", "sha-mv-set", time.Now())
	emSet := testExtracted("sha-mv-set", time.Now())
	maxRounds, losses := 30, 0
	emSet.Match.MpMaxRounds = &maxRounds
	emSet.Match.MpStartingLosses = &losses
	if err := s.SaveExtracted(idSet, emSet); err != nil {
		t.Fatalf("SaveExtracted(set): %v", err)
	}
	m, err := s.GetMatch(idSet)
	if err != nil {
		t.Fatalf("GetMatch(set): %v", err)
	}
	if m.MpMaxRounds == nil || *m.MpMaxRounds != 30 {
		t.Errorf("mp_maxrounds = %v, want 30", m.MpMaxRounds)
	}
	if m.MpStartingLosses == nil || *m.MpStartingLosses != 0 {
		t.Errorf("mp_starting_losses = %v, want 0 (a set zero is still a value)", m.MpStartingLosses)
	}

	idUnknown := saveTestMatch(t, s, "/d/unknown.dem", "sha-mv-unknown", time.Now())
	if err := s.SaveExtracted(idUnknown, testExtracted("sha-mv-unknown", time.Now())); err != nil {
		t.Fatalf("SaveExtracted(unknown): %v", err)
	}
	u, err := s.GetMatch(idUnknown)
	if err != nil {
		t.Fatalf("GetMatch(unknown): %v", err)
	}
	if u.MpMaxRounds != nil || u.MpStartingLosses != nil {
		t.Errorf("absent settings = %v / %v, want nil / nil", u.MpMaxRounds, u.MpStartingLosses)
	}
}
