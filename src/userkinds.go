package main

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/ChristianWSmith/spectra/internal/metrics"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// User kinds are the extra heatmap and zones kinds a component passes into its heatmap
// or zones object as configuration: { id, label, sql } (plus, for a polar heatmap, a
// second sql and the labels for both ends). The SQL is raw, is never stored, and runs
// when viewed. A heatmap statement returns the positions shape (metrics.RunPositions) and
// is rastered with the same arithmetic as a built-in heatmap; a zones statement returns
// per-zone rows (subject_key, dim, value), the shape a normal metric returns. The built-in
// kinds and their loading code are not touched here.

// UserKindHeatmap and UserKindZones are the two kinds of user kind.
const (
	UserKindHeatmap = "heatmap"
	UserKindZones   = "zones"
)

// UserKindDef is one user kind as a component passes it. Polar (heatmap only) makes it a
// positive and a negative source, rastered separately and subtracted like K/D; the labels
// name the two ends. Negative and the labels are empty unless Polar.
type UserKindDef struct {
	Kind          string `json:"kind"`
	Polar         bool   `json:"polar"`
	Positive      string `json:"positive"`
	Negative      string `json:"negative"`
	PositiveLabel string `json:"positiveLabel"`
	NegativeLabel string `json:"negativeLabel"`
}

// validUserKind refuses a definition the runs cannot take, before any statement runs.
func validUserKind(def UserKindDef) error {
	if def.Positive == "" {
		return errors.New("a user kind needs a SQL statement")
	}
	switch def.Kind {
	case UserKindZones:
		if def.Polar || def.Negative != "" || def.PositiveLabel != "" || def.NegativeLabel != "" {
			return errors.New("a zones kind is one statement; it can't be polar")
		}
	case UserKindHeatmap:
		if !def.Polar {
			if def.Negative != "" || def.PositiveLabel != "" || def.NegativeLabel != "" {
				return errors.New("a single-source heatmap has one statement and no labels")
			}
			return nil
		}
		if def.Negative == "" {
			return errors.New("a polar heatmap needs a negative statement too")
		}
		if def.PositiveLabel == "" || def.NegativeLabel == "" {
			return errors.New("a polar heatmap needs a label for each end")
		}
	default:
		return fmt.Errorf("unknown user kind %q", def.Kind)
	}
	return nil
}

// UserKindService runs the user kinds. Its run registry lets the view cancel a run that
// is still reading facts (CancelUserKindRuns).
type UserKindService struct {
	st *store.Store

	mu     sync.Mutex
	runs   map[uint64]context.CancelFunc
	runSeq uint64
}

// CheckUserKind gates a definition's statements without running them: the positions shape
// for a heatmap, the metric gate for a zones statement, and the component read gate for
// both. An empty Message means every statement passes.
func (s *UserKindService) CheckUserKind(def UserKindDef) (ExprError, error) {
	if err := validUserKind(def); err != nil {
		return ExprError{Message: err.Error()}, nil
	}
	ctx, release := s.startRun()
	defer release()
	for _, expr := range userKindStatements(def) {
		perr, err := s.gate(ctx, def.Kind, expr)
		if err != nil {
			return ExprError{}, err
		}
		if perr != nil {
			return ExprError{Message: perr.Message, Pos: perr.Pos}, nil
		}
	}
	return ExprError{}, nil
}

// GetUserHeatmap rasters a heatmap kind over one match. The view's filter applies as it
// does to a built-in heatmap. A polar kind is the positive grid minus the negative one,
// with the same bilinear combine as K/D.
func (s *UserKindService) GetUserHeatmap(matchID int64, def UserKindDef, f HeatmapFilter) (HeatmapGrid, error) {
	if def.Kind != UserKindHeatmap {
		return HeatmapGrid{}, fmt.Errorf("user kind %q is not a heatmap", def.Kind)
	}
	if err := validUserKind(def); err != nil {
		return HeatmapGrid{}, err
	}
	ctx, release := s.startRun()
	defer release()
	if err := s.gateAll(ctx, def); err != nil {
		return HeatmapGrid{}, err
	}
	grids, err := userHeatGrids(ctx, s.st, []int64{matchID}, userKindStatements(def), f)
	if err != nil {
		return HeatmapGrid{}, err
	}
	if !def.Polar {
		return grids[0], nil
	}
	g := combineSignedHeatmaps(grids[0], grids[1])
	g.Kind = "user"
	return g, nil
}

// GetUserZoneValues returns a zones kind's per-zone rows for one match, as the zones views
// read them. The zone views' live filters do not apply to a user kind.
func (s *UserKindService) GetUserZoneValues(matchID int64, def UserKindDef) ([]ZoneValue, error) {
	if def.Kind != UserKindZones {
		return nil, fmt.Errorf("user kind %q is not a zones kind", def.Kind)
	}
	if err := validUserKind(def); err != nil {
		return nil, err
	}
	ctx, release := s.startRun()
	defer release()
	if err := s.gateAll(ctx, def); err != nil {
		return nil, err
	}
	rows, err := metrics.ComputeRaw(ctx, s.st, 0, 0, def.Positive, store.RawScope{MatchID: matchID})
	if err != nil {
		return nil, err
	}
	out := make([]ZoneValue, 0, len(rows))
	for _, r := range rows {
		out = append(out, ZoneValue{Subject: r.SubjectKey, Dim: r.Dim, Value: r.Value})
	}
	return out, nil
}

// CancelUserKindRuns interrupts every running user kind statement and reports how many
// were running. A cancelled run returns its error and draws nothing.
func (s *UserKindService) CancelUserKindRuns() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, cancel := range s.runs {
		cancel()
	}
	return len(s.runs)
}

// userKindStatements lists a definition's statements, positive first.
func userKindStatements(def UserKindDef) []string {
	if def.Polar {
		return []string{def.Positive, def.Negative}
	}
	return []string{def.Positive}
}

// gateAll refuses the run when any statement fails its gate.
func (s *UserKindService) gateAll(ctx context.Context, def UserKindDef) error {
	for _, expr := range userKindStatements(def) {
		perr, err := s.gate(ctx, def.Kind, expr)
		if err != nil {
			return err
		}
		if perr != nil {
			return fmt.Errorf("invalid statement: %s (at %d)", perr.Message, perr.Pos)
		}
	}
	return nil
}

// gate is one statement's gate: the component read gate (no stored-value table named), then
// the positions shape for a heatmap or the metric gate for a zones statement.
func (s *UserKindService) gate(ctx context.Context, kind, expr string) (*metrics.GateError, error) {
	if err := store.ValidateComponentReadSQL(expr); err != nil {
		return &metrics.GateError{Message: err.Error()}, nil
	}
	if kind == UserKindHeatmap {
		return metrics.CheckPositionsSave(ctx, s.st, expr)
	}
	_, perr, err := metrics.CheckRawSave(s.st, expr)
	return perr, err
}

// startRun registers one run and returns its context and release.
func (s *UserKindService) startRun() (context.Context, func()) {
	ctx, cancel := context.WithCancel(context.Background())
	s.mu.Lock()
	if s.runs == nil {
		s.runs = map[uint64]context.CancelFunc{}
	}
	s.runSeq++
	token := s.runSeq
	s.runs[token] = cancel
	s.mu.Unlock()
	return ctx, func() {
		s.mu.Lock()
		delete(s.runs, token)
		s.mu.Unlock()
		cancel()
	}
}
