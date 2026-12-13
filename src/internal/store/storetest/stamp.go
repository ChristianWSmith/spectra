package storetest

import (
	"database/sql"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/analytics"
	"github.com/ChristianWSmith/spectra/internal/store"
	"github.com/ChristianWSmith/spectra/internal/thresholds"
)

// StampAnalyzed stamps ONE fixture match the way the analyze stage does
// (analytics.Compute): the live analysis fingerprints are published, every
// per-match derivation is stamped with the fingerprint it would have been
// computed under, and the match carries the live analysis rule version. A
// fixture that inserts ANALYSED matches without this leaves every freshness
// predicate failing closed, so reads return NULL/empty where the test wants
// known numbers.
//
// Call it AFTER the match rows exist: the publish reads the library's
// distinct tick rates from matches, and each match is stamped under its OWN
// rate (matches.tick_rate when it records one, else the default).
func StampAnalyzed(t testing.TB, st *store.Store, matchID int64) {
	t.Helper()
	StampAnalyzedMatches(t, st, []int64{matchID})
}

// StampAnalyzedMatches is StampAnalyzed for a set of fixture matches: the
// live fingerprints are published once for the whole library, then each match
// is stamped. The publish comes first because it bumps the metrics a changed
// derivation reaches — a value stored before it would be orphaned by the bump.
func StampAnalyzedMatches(t testing.TB, st *store.Store, matchIDs []int64) {
	t.Helper()
	in, err := st.GetAnalysisInput()
	if err != nil {
		t.Fatalf("GetAnalysisInput: %v", err)
	}
	cfg, err := st.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	if err := analytics.PublishLiveFingerprints(st); err != nil {
		t.Fatalf("PublishLiveFingerprints: %v", err)
	}
	for _, matchID := range matchIDs {
		fps, err := analytics.Fingerprints(analytics.ConfigFrom(in.Config, in.Buy, matchTickRate(t, st, matchID)), "")
		if err != nil {
			t.Fatalf("Fingerprints(match %d): %v", matchID, err)
		}
		for d, fp := range fps {
			if err := st.WriteDerivation(matchID, d, fp, func(*sql.Tx) error { return nil }); err != nil {
				t.Fatalf("WriteDerivation(match %d, %s): %v", matchID, d, err)
			}
		}
		if err := st.SetMatchRuleVersion(matchID, cfg.RuleVersion); err != nil {
			t.Fatalf("SetMatchRuleVersion(%d): %v", matchID, err)
		}
	}
}

// matchTickRate is the rate a match's fingerprints are computed under: its
// recorded tick rate when it has one, else the default (the same fallback
// Config.tr applies, and the rate analytics.Compute fills in from the row —
// GetMatch is its own read of that row, so it works on an in-memory store
// too, where a read-only session has no file to reopen).
func matchTickRate(t testing.TB, st *store.Store, matchID int64) float64 {
	t.Helper()
	m, err := st.GetMatch(matchID)
	if err != nil {
		t.Fatalf("read match %d: %v", matchID, err)
	}
	if m.TickRate <= 0 {
		return thresholds.UtilDefaultTickRate
	}
	return m.TickRate
}
