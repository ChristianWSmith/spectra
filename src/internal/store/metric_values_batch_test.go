package store

import (
	"errors"
	"testing"
)

// TestGetMetricValuesForMatchBatchIsolatesPerId pins the batched match read:
// one result per requested id in request order, duplicates served once, the
// fresh rows of each id on its own entry, and one id's gate failure reported
// on that id alone while the rest of the batch still comes back.
func TestGetMetricValuesForMatchBatchIsolatesPerId(t *testing.T) {
	s, _ := openFileStore(t)
	t.Cleanup(func() { _ = s.CloseRO() })
	cfg, err := s.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	match := seedReadyMatch(t, s, "batch-a")
	ok := seedOrderMetric(t, s, "batch_ok", "builtin")
	bad := seedOrderMetric(t, s, "batch_bad", "builtin")
	if err := s.InsertMetricValues(ok.ID, ok.Version, cfg.RuleVersion, []MetricValueRow{
		{MatchID: match, SubjectKey: "76561198000000002", Value: 3},
	}); err != nil {
		t.Fatalf("InsertMetricValues: %v", err)
	}

	// The gate refuses only the bad metric, the way a failed compute does.
	s.SetValueReadGate(func(req ValueReadRequest) error {
		for _, id := range req.MetricIDs {
			if id == bad.ID {
				return errors.New("compute failed for batch_bad")
			}
		}
		return nil
	})

	got, err := s.GetMetricValuesForMatchBatch(match, []int64{bad.ID, ok.ID, ok.ID})
	if err != nil {
		t.Fatalf("GetMetricValuesForMatchBatch: %v (a per-id failure must not fail the batch)", err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d results, want 2 (duplicates served once): %+v", len(got), got)
	}
	if got[0].MetricID != bad.ID || got[0].Error == "" || got[0].Values == nil || len(got[0].Values) != 0 {
		t.Errorf("bad metric entry = %+v, want its own error and no values", got[0])
	}
	if got[1].MetricID != ok.ID || got[1].Error != "" || len(got[1].Values) != 1 {
		t.Errorf("ok metric entry = %+v, want one fresh row and no error", got[1])
	}

	if _, err := s.GetMetricValuesForMatchBatch(0, []int64{ok.ID}); err == nil {
		t.Error("match id 0 succeeded, want the match-id guard")
	}
	if _, err := s.GetMetricValuesForMatchBatch(match, nil); err == nil {
		t.Error("empty metric ids succeeded, want the guard (empty would mean every metric)")
	}
}
