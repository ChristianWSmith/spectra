package main

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"

	"github.com/ChristianWSmith/spectra/internal/metrics"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// User kinds are the sideloaded heatmap and zones kinds: a saved SQL statement (or,
// for a polar heatmap, a positive and a negative one) over fact tables. A heatmap
// source returns the positions shape (metrics.RunPositions) and is rastered with the
// same arithmetic as a built-in heatmap; a zones source returns per-zone rows
// (subject_key, dim, value), the shape a normal metric returns. Both run when viewed
// and are never stored as values. The built-in kinds and their loading code are not
// touched here.

// UserKindHeatmap and UserKindZones are the two kinds of user kind.
const (
	UserKindHeatmap = "heatmap"
	UserKindZones   = "zones"
)

// UserKindDef is one user kind as the editor holds it. Polar (heatmap only) makes it
// a positive and a negative source, rastered separately and subtracted like K/D; the
// labels name the two ends. Negative and the labels are empty unless Polar.
type UserKindDef struct {
	Kind          string `json:"kind"`
	Polar         bool   `json:"polar"`
	Positive      string `json:"positive"`
	Negative      string `json:"negative"`
	PositiveLabel string `json:"positiveLabel"`
	NegativeLabel string `json:"negativeLabel"`
}

// userKindNameRe is the name a user kind is saved and referenced by: lower-case words,
// digits, dashes and underscores, the same shape a view's kind id carries.
var userKindNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,39}$`)

// UserKindRecord is one saved user kind as the views list it.
type UserKindRecord struct {
	Name          string `json:"name"`
	Kind          string `json:"kind"`
	Polar         bool   `json:"polar"`
	Positive      string `json:"positive"`
	Negative      string `json:"negative"`
	PositiveLabel string `json:"positiveLabel"`
	NegativeLabel string `json:"negativeLabel"`
}

func userKindRecord(r store.UserKindRow) UserKindRecord {
	return UserKindRecord{Name: r.Name, Kind: r.Kind, Polar: r.Polar, Positive: r.Positive,
		Negative: r.Negative, PositiveLabel: r.PositiveLabel, NegativeLabel: r.NegativeLabel}
}

// validUserKind refuses a definition the runs cannot take, before any statement runs.
func validUserKind(def UserKindDef) error {
	if strings.TrimSpace(def.Positive) == "" {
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
		if strings.TrimSpace(def.Negative) == "" {
			return errors.New("a polar heatmap needs a negative statement too")
		}
		if strings.TrimSpace(def.PositiveLabel) == "" || strings.TrimSpace(def.NegativeLabel) == "" {
			return errors.New("a polar heatmap needs a label for each end")
		}
	default:
		return fmt.Errorf("unknown user kind %q", def.Kind)
	}
	return nil
}

// UserKindService runs the user kinds. Its run registry lets the view cancel a run
// that is still reading facts (CancelUserKindRuns).
type UserKindService struct {
	st *store.Store

	mu     sync.Mutex
	runs   map[uint64]context.CancelFunc
	runSeq uint64
}

// ListUserKinds returns every saved user kind, name ASC.
func (s *UserKindService) ListUserKinds() ([]UserKindRecord, error) {
	rows, err := s.st.ListUserKinds()
	if err != nil {
		return nil, err
	}
	out := make([]UserKindRecord, 0, len(rows))
	for _, r := range rows {
		out = append(out, userKindRecord(r))
	}
	return out, nil
}

// SaveUserKind creates or replaces the user kind of one name. Every statement passes its
// gate first: a heatmap source must return the positions shape, a zones source is a metric
// statement. A refusal is an error carrying the gate's message and position.
func (s *UserKindService) SaveUserKind(name string, def UserKindDef) (UserKindRecord, error) {
	name = strings.TrimSpace(name)
	if !userKindNameRe.MatchString(name) {
		return UserKindRecord{}, errors.New("a user kind's name is lower-case letters, digits, - or _, up to 40 characters")
	}
	if err := validUserKind(def); err != nil {
		return UserKindRecord{}, err
	}
	ctx, release := s.startRun()
	defer release()
	stmts := []string{def.Positive}
	if def.Polar {
		stmts = append(stmts, def.Negative)
	}
	for _, expr := range stmts {
		var perr *metrics.GateError
		var err error
		if def.Kind == UserKindHeatmap {
			perr, err = metrics.CheckPositionsSave(ctx, s.st, expr)
		} else {
			_, perr, err = metrics.CheckRawSave(s.st, expr)
		}
		if err != nil {
			return UserKindRecord{}, err
		}
		if perr != nil {
			return UserKindRecord{}, fmt.Errorf("invalid statement: %s (at %d)", perr.Message, perr.Pos)
		}
	}
	r, err := s.st.SaveUserKind(store.UserKindRow{Name: name, Kind: def.Kind, Polar: def.Polar,
		Positive: def.Positive, Negative: def.Negative,
		PositiveLabel: def.PositiveLabel, NegativeLabel: def.NegativeLabel})
	if err != nil {
		return UserKindRecord{}, err
	}
	return userKindRecord(r), nil
}

// DeleteUserKind removes one saved user kind.
func (s *UserKindService) DeleteUserKind(name string) error {
	return s.st.DeleteUserKind(name)
}

// loadUserKind reads one saved user kind as a definition for a run.
func (s *UserKindService) loadUserKind(name string) (UserKindDef, error) {
	r, err := s.st.GetUserKind(name)
	if err != nil {
		return UserKindDef{}, fmt.Errorf("no user kind named %q", name)
	}
	return UserKindDef{Kind: r.Kind, Polar: r.Polar, Positive: r.Positive, Negative: r.Negative,
		PositiveLabel: r.PositiveLabel, NegativeLabel: r.NegativeLabel}, nil
}

// GetUserHeatmap rasters a saved heatmap kind over one match. The view's filter applies
// as it does to a built-in heatmap. A polar kind is the positive grid minus the negative
// one, with the same bilinear combine as K/D.
func (s *UserKindService) GetUserHeatmap(matchID int64, name string, f HeatmapFilter) (HeatmapGrid, error) {
	def, err := s.loadUserKind(name)
	if err != nil {
		return HeatmapGrid{}, err
	}
	if def.Kind != UserKindHeatmap {
		return HeatmapGrid{}, fmt.Errorf("user kind %q is not a heatmap", name)
	}
	ctx, release := s.startRun()
	defer release()
	srcs := []string{def.Positive}
	if def.Polar {
		srcs = append(srcs, def.Negative)
	}
	grids, err := userHeatGrids(ctx, s.st, []int64{matchID}, srcs, f)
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

// GetUserZoneValues returns a saved zones kind's per-zone rows for one match, as the
// zones views read them. The zone views' live filters do not apply to a user kind.
func (s *UserKindService) GetUserZoneValues(matchID int64, name string) ([]ZoneValue, error) {
	def, err := s.loadUserKind(name)
	if err != nil {
		return nil, err
	}
	if def.Kind != UserKindZones {
		return nil, fmt.Errorf("user kind %q is not a zones kind", name)
	}
	ctx, release := s.startRun()
	defer release()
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
