package main

import (
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/metrics"
	"github.com/ChristianWSmith/spectra/internal/models"
)

// seedBatchMatch stores one more ready match (an import's worth of rows).
func seedBatchMatch(t *testing.T, f *depsFixture, sha string) {
	t.Helper()
	id, err := f.st.CreateMatchRow("/seed/"+sha+".dem", sha, 1)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	em := &models.ExtractedMatch{
		Match: models.Match{
			Path: "/seed/" + sha + ".dem", SHA256: sha,
			Map: "de_dust2", TickRate: 64, ExtractedAt: time.Now(),
		},
		Players:     []models.Player{{SteamID: eqHumanSID, Name: "dana", Side: "ct"}},
		PlayerStats: []models.PlayerStats{{SteamID: eqHumanSID, Name: "dana", Side: "ct"}},
		Events: []models.Event{
			{Seq: 0, Tick: 100, Round: 1, Kind: "damage", Attacker: eqHumanSID, Victim: eqHumanSID, Weapon: "ak47", Dmg: 10},
		},
	}
	if err := f.st.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	// The analyze stage stamps the match's derivations before the import
	// flips it to ready (library.go's importer runs analytics.ComputeContextDeferCareer first
	// and calls SetMatchStatus ready afterwards), so a ready match always
	// carries current stamps. Without them the read gate refuses the match's
	// units as AnalysisPending — the events rows' round attribution is
	// analysis-owned — and the metric would stay behind forever. The stamp
	// stands in for that stage, as it does in the seeded corpus.
	if err := stampMatchLive(f.st, id); err != nil {
		t.Fatalf("stampMatchLive: %v", err)
	}
	if err := f.st.SetMatchStatus(id, models.StatusReady, ""); err != nil {
		t.Fatalf("ready: %v", err)
	}
}

// TestBatchOfThreeImportsReadsComputeCurrent (was TestBatchOfThreeImportsLeavesAllValuesCurrent,
// the sweep-era follow-up): three imports leave the metric behind for their
// matches and compute nothing; the first read of the metric computes every
// ready match's unit, and afterwards every unit is fresh.
func TestBatchOfThreeImportsReadsComputeCurrent(t *testing.T) {
	f := newSeededFixture(t)
	m := f.save(t, models.MetricRow{Name: "batch_count", Expr: "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM events WHERE match_id = :match_id"})
	metrics.InstallReadGate(f.st)

	for _, sha := range []string{"batch-1", "batch-2", "batch-3"} {
		seedBatchMatch(t, f, sha) // the import's rows: the match is behind
	}
	if n := storedRows(t, f.st, m.ID); n != 0 {
		t.Fatalf("stored rows after three imports = %d, want 0 (nothing computes on import)", n)
	}

	for _, id := range readyMatchIDs(t, f.st) {
		if _, err := f.st.GetMetricValuesForMatch(id, []int64{m.ID}); err != nil {
			t.Fatalf("read of match %d: %v", id, err)
		}
	}
	behind, _ := coverageOf(t, f.st, m.ID)
	if behind {
		t.Fatal("the metric is still behind after every match was read")
	}
	// Coverage reports fresh presence (FreshRows is 1 or 0), not a row count,
	// so each match's unit is checked on its own: a fresh read returns one row
	// per match whose value is that match's event count.
	for _, id := range readyMatchIDs(t, f.st) {
		vals, err := f.st.GetMetricValuesForMatch(id, []int64{m.ID})
		if err != nil {
			t.Fatalf("fresh read of match %d: %v", id, err)
		}
		res, err := f.st.RunReadOnly(`SELECT COUNT(*) FROM events WHERE match_id = ?`, []any{id}, 1, 0)
		if err != nil {
			t.Fatalf("event count of match %d: %v", id, err)
		}
		want := float64(res.Rows[0][0].(int64))
		if len(vals) != 1 || vals[0].Value == nil || *vals[0].Value != want {
			t.Fatalf("match %d: fresh values = %+v, want one row valued %v", id, vals, want)
		}
	}
	if s := stateOf(t, f.svc, m.ID); s.State != MetricStateFresh {
		t.Fatalf("state = %q, want %q", s.State, MetricStateFresh)
	}
}
