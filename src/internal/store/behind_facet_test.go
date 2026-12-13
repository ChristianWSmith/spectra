package store

// Tests for the Behind list facet: the behind predicate (derivation stamps
// vs the published fingerprints) + the ready gate + the count that
// {Behind: true} list and count reads are built on.

import (
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// listIDs projects a ListMatches result to its ids (the assertions below
// compare id sequences).
func listIDs(t *testing.T, s *Store, query string, filters ...MatchListFilter) []int64 {
	t.Helper()
	rows, err := s.ListMatches(query, "", false, filters...)
	if err != nil {
		t.Fatalf("ListMatches(%q, %+v): %v", query, filters, err)
	}
	out := make([]int64, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.ID)
	}
	return out
}

// TestBehindFacet pins THE behind predicate (matchListWhere's spelling):
// any stamp-checked derivation of the match that is not current — a stale
// stamp, or none at all — with no published fingerprint failing closed,
// restricted to status 'ready' (a non-ready row
// cannot be re-run), ANDed with the free-text query and the other facets,
// and counted by CountMatches exactly as ListMatches lists it.
func TestBehindFacet(t *testing.T) {
	s := openMem(t)
	base := time.Now().Truncate(time.Second)
	never := saveTestMatch(t, s, "/d/never.dem", "sha-behind-never", base)
	current := saveTestMatch(t, s, "/d/current.dem", "sha-behind-current", base.Add(time.Hour))
	older := saveTestMatch(t, s, "/d/older.dem", "sha-behind-older", base.Add(2*time.Hour))
	nonReady := saveTestMatch(t, s, "/d/nonready.dem", "sha-behind-nonready", base.Add(3*time.Hour))

	// Live rules: current carries every live fingerprint, older carries the
	// fingerprints of a different trade window (a stale stamp), never has no
	// stamp at all: the facet reads each as its stamps say.
	cfg := models.AnalysisConfig{TradeWindowS: 5, TradeOppDistance: 1000}
	loadouts := models.DefaultBuyLoadouts()
	if _, _, err := s.setConfigT(cfg, loadouts); err != nil {
		t.Fatalf("SetConfig: %v", err)
	}
	stampMatchAt(t, s, current, testFingerprints(cfg, loadouts))
	stale := cfg
	stale.TradeWindowS = 4
	stampMatchAt(t, s, older, testFingerprints(stale, loadouts))
	stampMatchAt(t, s, nonReady, testFingerprints(stale, loadouts))
	// The fourth row is behind by stamp but NOT re-runnable → excluded.
	if _, err := s.db.Exec(`UPDATE matches SET status = 'queued' WHERE id = ?`, nonReady); err != nil {
		t.Fatalf("flip non-ready: %v", err)
	}

	behind := MatchListFilter{Behind: true}
	if got := listIDs(t, s, "", behind); len(got) != 2 || got[0] != never || got[1] != older {
		t.Errorf("behind ids = %v, want [%d %d] (never + older; current and non-ready excluded)", got, never, older)
	}
	if n, err := s.CountMatches("", behind); err != nil || n != 2 {
		t.Errorf("CountMatches(behind) = %d, %v; want 2 (must agree with the list)", n, err)
	}
	// The unconstrained list still sees every row.
	if got := listIDs(t, s, ""); len(got) != 4 {
		t.Errorf("unfiltered list = %v, want 4 rows", got)
	}
	// ANDed with free-text: a behind row outside the text is dropped, and
	// a matching row that is NOT behind is dropped too.
	if got := listIDs(t, s, "/d/older", behind); len(got) != 1 || got[0] != older {
		t.Errorf("text+behind = %v, want [%d]", got, older)
	}
	if got := listIDs(t, s, "/d/current", behind); len(got) != 0 {
		t.Errorf("current row survived text+behind: %v", got)
	}
	if got := listIDs(t, s, "/d/nonready", behind); len(got) != 0 {
		t.Errorf("non-ready row survived text+behind: %v", got)
	}
	if n, err := s.CountMatches("/d/current", behind); err != nil || n != 0 {
		t.Errorf("CountMatches(current+behind) = %d, %v; want 0", n, err)
	}
}

// TestBehindFacetUnpublishedFingerprintsFailClosed pins the fail-closed
// arm: a store whose analysis_fingerprints row has never been published
// yields no live fingerprint, so even a stamp that looks current cannot be
// current — never a comparison against nothing that silently matches
// nothing. Both a stamped and an unstamped match read behind.
func TestBehindFacetUnpublishedFingerprintsFailClosed(t *testing.T) {
	s := openMem(t)
	base := time.Now().Truncate(time.Second)
	never := saveTestMatch(t, s, "/d/fresh.dem", "sha-behind-fresh", base)
	stamped := saveTestMatch(t, s, "/d/stamped.dem", "sha-behind-stamped", base.Add(time.Hour))
	// Nothing published yet: no live fingerprint exists, so even a stamp
	// that looks current cannot be current (fail closed).
	cfg := models.AnalysisConfig{TradeWindowS: 5, TradeOppDistance: 1000}
	stampMatchAt(t, s, stamped, testFingerprints(cfg, models.DefaultBuyLoadouts()))

	got := listIDs(t, s, "", MatchListFilter{Behind: true})
	if len(got) != 2 || got[0] != never || got[1] != stamped {
		t.Errorf("behind ids with no published fingerprints = %v, want [%d %d]", got, never, stamped)
	}
}
