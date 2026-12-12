package metrics

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// progressCall is one Progress call the sink received.
type progressCall struct {
	id          int64
	stage       string
	done, total int
}

// progressRec records what a ReadGate's sink received.
type progressRec struct {
	progress []progressCall
	dones    [][]int64
}

func (r *progressRec) sink() ProgressSink {
	return ProgressSink{
		Progress: func(id int64, stage string, done, total int) {
			r.progress = append(r.progress, progressCall{id, stage, done, total})
		},
		Done: func(ids []int64) {
			r.dones = append(r.dones, append([]int64(nil), ids...))
		},
	}
}

// progressMatchMetric saves a match-shaped metric over the round_classifications
// analysis table, so a match read computes exactly one unit of it.
func progressMatchMetric(t *testing.T, st *store.Store, name string) models.MetricRow {
	t.Helper()
	m, err := st.SaveMetricWithDeps(models.MetricRow{
		Name: name, Title: name, Origin: "user",
		Expr:    "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM round_classifications WHERE match_id = :match_id",
		Format:  "int",
		Touched: []string{"round_classifications"},
	}, nil, false)
	if err != nil {
		t.Fatalf("SaveMetricWithDeps: %v", err)
	}
	return m
}

func matchReadRequest(matchID, metricID int64) store.ValueReadRequest {
	return store.ValueReadRequest{Grain: store.GrainMatch, MatchID: matchID, MetricIDs: []int64{metricID}}
}

// The sink's figure is units only: done never passes total, both are monotone
// per metric, the closing report lands on done == total, and Done names the
// metric once. A second read that finds the unit fresh reports nothing.
func TestReadGateProgressReportsSettledWithinPlanned(t *testing.T) {
	st := seededStore(t)
	g := InstallReadGate(st)
	rec := &progressRec{}
	g.SetProgressSink(rec.sink())
	m := progressMatchMetric(t, st, "progress_settled_within_planned")
	matchID := lazyMatch(t, st)

	if err := g.Read(matchReadRequest(matchID, m.ID)); err != nil {
		t.Fatalf("Read: %v", err)
	}
	if len(rec.progress) == 0 {
		t.Fatalf("a read that computed a unit reported no progress")
	}
	lastDone, lastTotal := -1, -1
	for _, c := range rec.progress {
		if c.id != m.ID || c.stage != StageCompute {
			t.Fatalf("progress %+v: want metric %d at stage %q", c, m.ID, StageCompute)
		}
		if c.done > c.total {
			t.Fatalf("progress %+v: done exceeds total", c)
		}
		if c.done < lastDone || c.total < lastTotal {
			t.Fatalf("progress %+v went backwards from done %d total %d", c, lastDone, lastTotal)
		}
		lastDone, lastTotal = c.done, c.total
	}
	if last := rec.progress[len(rec.progress)-1]; last.done != last.total || last.total != 1 {
		t.Fatalf("closing progress %+v, want 1/1", last)
	}
	if len(rec.dones) != 1 || len(rec.dones[0]) != 1 || rec.dones[0][0] != m.ID {
		t.Fatalf("Done calls %v, want one call naming metric %d", rec.dones, m.ID)
	}

	rec.progress, rec.dones = nil, nil
	if err := g.Read(matchReadRequest(matchID, m.ID)); err != nil {
		t.Fatalf("second Read: %v", err)
	}
	if len(rec.progress) != 0 || len(rec.dones) != 0 {
		t.Fatalf("a fresh read reported progress %v / done %v, want none", rec.progress, rec.dones)
	}
}

// A failed compute still closes the metric's progress: Done fires on the error
// exit, naming the metric that reported.
func TestReadGateProgressDoneFiresOnError(t *testing.T) {
	st := seededStore(t)
	g := InstallReadGate(st)
	rec := &progressRec{}
	g.SetProgressSink(rec.sink())
	m := progressMatchMetric(t, st, "progress_done_on_error")
	g.run = func(context.Context, *store.Store, int64, int, int, string, store.RawScope) error {
		return errors.New("boom")
	}

	err := g.Read(matchReadRequest(lazyMatch(t, st), m.ID))
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("Read error = %v, want the compute failure", err)
	}
	if len(rec.progress) == 0 {
		t.Fatalf("the failed unit reported no progress")
	}
	if len(rec.dones) != 1 || len(rec.dones[0]) != 1 || rec.dones[0][0] != m.ID {
		t.Fatalf("Done calls %v on the error exit, want one call naming metric %d", rec.dones, m.ID)
	}
}

// A cancelled run closes progress the same way: the statement's context is
// already done, the run fails, and Done still fires.
func TestReadGateProgressDoneFiresOnCancel(t *testing.T) {
	st := seededStore(t)
	g := InstallReadGate(st)
	rec := &progressRec{}
	g.SetProgressSink(rec.sink())
	m := progressMatchMetric(t, st, "progress_done_on_cancel")
	g.scope = func(parent context.Context, _ int64) (context.Context, context.CancelFunc) {
		ctx, cancel := context.WithCancel(parent)
		cancel()
		return ctx, cancel
	}
	g.run = func(ctx context.Context, _ *store.Store, _ int64, _, _ int, _ string, _ store.RawScope) error {
		return ctx.Err()
	}

	if err := g.Read(matchReadRequest(lazyMatch(t, st), m.ID)); err == nil {
		t.Fatalf("a cancelled read returned no error")
	}
	if len(rec.dones) != 1 || len(rec.dones[0]) != 1 || rec.dones[0][0] != m.ID {
		t.Fatalf("Done calls %v on the cancel exit, want one call naming metric %d", rec.dones, m.ID)
	}
}

// Without a sink (the production second gate, and any gate never given one)
// the reads compute and serve exactly as before: nothing is reported and
// nothing panics, whether the sink is unset or set to the zero value.
func TestReadGateProgressNilSinkIsNoOp(t *testing.T) {
	st := seededStore(t)
	g := InstallReadGate(st)
	m := progressMatchMetric(t, st, "progress_nil_sink")
	matchID := lazyMatch(t, st)
	if err := g.Read(matchReadRequest(matchID, m.ID)); err != nil {
		t.Fatalf("Read with no sink: %v", err)
	}

	g.SetProgressSink(ProgressSink{})
	m2 := progressMatchMetric(t, st, "progress_zero_sink")
	if err := g.Read(matchReadRequest(matchID, m2.ID)); err != nil {
		t.Fatalf("Read with a zero sink: %v", err)
	}
}
