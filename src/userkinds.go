package main

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"

	"github.com/ChristianWSmith/spectra/internal/mappack"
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
	// Params are the values of the named binds the statements read (:name). A component's own
	// selectors supply them; every statement's bind must be :match_id or one of these names.
	Params map[string]any `json:"params"`
	// Events is a zones kind's optional events statement: the rows a zone's list shows, read
	// with the zones' filter binds. Empty for a heatmap kind and for a zones kind without a list.
	Events string `json:"events"`
	// RequiresCurrent names a derivation the scope's matches must have current: "grenade" drops every
	// match whose grenade derivations (GrenadeLinks, Utility) are stale, as the built-in grenade reads do.
	// It removes matches only and grants no table access. Empty for no gate.
	RequiresCurrent string `json:"requiresCurrent"`
}

// validUserKind refuses a definition the runs cannot take, before any statement runs.
func validUserKind(def UserKindDef) error {
	if def.Positive == "" && (def.Kind != UserKindZones || def.Events == "") {
		return errors.New("a user kind needs a SQL statement")
	}
	if def.RequiresCurrent != "" && def.RequiresCurrent != requiresCurrentGrenade {
		return fmt.Errorf("unknown requiresCurrent %q", def.RequiresCurrent)
	}
	switch def.Kind {
	case UserKindZones:
		if def.Polar || def.Negative != "" || def.PositiveLabel != "" || def.NegativeLabel != "" {
			return errors.New("a zones kind is one statement; it can't be polar")
		}
	case UserKindHeatmap:
		if def.Events != "" {
			return errors.New("only a zones kind has an events statement")
		}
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

// GetUserHeatmap rasters a heatmap kind over a scope's match set, the way the built-in heatmap
// of that scope rasters its matches: a match is the view's match; a career pools the profile
// scope's matches (the career heatmap's own match set, and f.SteamID is the scope's player, as
// GetCareerHeatmap does); a map pools the map's ready matches. The view's filter applies as it
// does to a built-in heatmap. A polar kind is the positive grid minus the negative one, with the
// same bilinear combine as K/D.
func (s *UserKindService) GetUserHeatmap(sc metrics.UserScope, def UserKindDef, f HeatmapFilter) (HeatmapGrid, error) {
	if def.Kind != UserKindHeatmap {
		return HeatmapGrid{}, fmt.Errorf("user kind %q is not a heatmap", def.Kind)
	}
	if err := validUserKind(def); err != nil {
		return HeatmapGrid{}, err
	}
	ctx, release := s.startRun()
	defer release()
	sc, err := normalUserScope(sc)
	if err != nil {
		return HeatmapGrid{}, err
	}
	ids, err := s.scopeSet(sc, def, true)
	if err != nil {
		return HeatmapGrid{}, err
	}
	if err := s.gateAll(ctx, sc, ids, def); err != nil {
		return HeatmapGrid{}, err
	}
	if sc.Kind == metrics.UserScopeCareer {
		f.SteamID = sc.SteamID
	}
	grids, err := userHeatGrids(ctx, s.st, sc, ids, userKindStatements(def), def.Params, f)
	if err != nil {
		return HeatmapGrid{}, err
	}
	if !def.Polar {
		return grids[0], nil
	}
	g := combineSignedHeatmaps(grids[0], grids[1])
	g.Kind = "user"
	g.Signed = true
	return g, nil
}

// GetUserZoneValues returns a zones kind's per-zone rows for a scope, as the zones views read
// them: the statement runs once for the whole scope, with the scope's binds and the view's filter
// binds (f, as userFilter takes it), and its rows are returned as they are (a multi-match scope is
// never summed or averaged here).
func (s *UserKindService) GetUserZoneValues(sc metrics.UserScope, def UserKindDef, f HeatmapFilter) ([]ZoneValue, error) {
	if def.Kind != UserKindZones {
		return nil, fmt.Errorf("user kind %q is not a zones kind", def.Kind)
	}
	if err := validUserKind(def); err != nil {
		return nil, err
	}
	ctx, release := s.startRun()
	defer release()
	sc, err := normalUserScope(sc)
	if err != nil {
		return nil, err
	}
	ids, err := s.scopeSet(sc, def, false)
	if err != nil {
		return nil, err
	}
	if err := s.gateAll(ctx, sc, ids, def); err != nil {
		return nil, err
	}
	if sc.Kind == metrics.UserScopeCareer {
		f.SteamID = sc.SteamID
	}
	uf, err := s.userFilter(sc, ids, f)
	if err != nil {
		return nil, err
	}
	if def.Positive == "" {
		return s.countZoneEvents(ctx, sc, ids, def, uf)
	}
	rows, err := metrics.RunUserZones(ctx, s.st, def.Positive, sc, ids, def.Params, uf)
	if err != nil {
		return nil, err
	}
	out := make([]ZoneValue, 0, len(rows))
	for _, r := range rows {
		out = append(out, ZoneValue{Subject: r.SubjectKey, Dim: r.Dim, Value: r.Value})
	}
	return out, nil
}

// countZoneEvents values a zones kind that declares only its events statement: the statement's rows
// are counted per (subject, dim), and per dim over every row for the ” all-players fold. The rows are
// the ones GetUserZoneEvents lists, so a zone's list shows exactly what its value counts. A row with no
// subject counts only in the fold.
func (s *UserKindService) countZoneEvents(ctx context.Context, sc metrics.UserScope, ids []int64, def UserKindDef, uf metrics.UserFilter) ([]ZoneValue, error) {
	if perr, err := metrics.ZoneEventsGate(def.Events, sc, def.Params); err != nil {
		return nil, err
	} else if perr != nil {
		return nil, fmt.Errorf("invalid events statement: %s (at %d)", perr.Message, perr.Pos)
	}
	evs, err := metrics.RunUserZoneEvents(ctx, s.st, def.Events, sc, ids, def.Params, uf)
	if err != nil {
		return nil, err
	}
	type key struct{ subject, dim string }
	per := map[key]float64{}
	fold := map[string]float64{}
	for _, e := range evs {
		fold[e.Dim]++
		if e.Subject != "" {
			per[key{e.Subject, e.Dim}]++
		}
	}
	out := make([]ZoneValue, 0, len(per)+len(fold))
	for k, v := range per {
		out = append(out, ZoneValue{Subject: k.subject, Dim: k.dim, Value: &v})
	}
	for dim, v := range fold {
		out = append(out, ZoneValue{Dim: dim, Value: &v})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Dim != out[j].Dim {
			return out[i].Dim < out[j].Dim
		}
		return out[i].Subject < out[j].Subject
	})
	return out, nil
}

// normalUserScope checks the scope's kind and names: a career with no map is the 'all' map (as
// the career zone read takes it), and a map scope names an official map.
func normalUserScope(sc metrics.UserScope) (metrics.UserScope, error) {
	switch sc.Kind {
	case metrics.UserScopeMatch:
		return sc, nil
	case metrics.UserScopeCareer:
		if sc.Map == "" {
			sc.Map = "all"
		}
		return sc, nil
	case metrics.UserScopeMap:
		if !mappack.IsMapName(sc.Map) {
			return sc, fmt.Errorf("%q is not a map id (expected a de_ map name)", sc.Map)
		}
		return sc, nil
	}
	return sc, fmt.Errorf("unknown view scope %q (a match, career or map)", sc.Kind)
}

// requiresCurrentGrenade is the requiresCurrent value that gates a definition on its scope's
// grenade derivations being current.
const requiresCurrentGrenade = "grenade"

// scopeSet is a scope's match set as the definition reads it: scopeMatchIDs, then the
// definition's currency gate, which drops the matches whose derivations are stale.
func (s *UserKindService) scopeSet(sc metrics.UserScope, def UserKindDef, heat bool) ([]int64, error) {
	ids, err := s.scopeMatchIDs(sc, heat)
	if err != nil {
		return nil, err
	}
	if def.RequiresCurrent == requiresCurrentGrenade {
		return heatGrenadeCurrent(s.st, ids)
	}
	return ids, nil
}

// scopeMatchIDs resolves a scope's match set the way the built-in read of that scope does: a
// match is its own id; a career is the profile scope's window matches (ReadProfileScopeMatchIDs,
// the set GetCareerHeatmap and GetCareerZoneValues pool); a map is the map's ready matches
// (ReadyMatchIDsForMap, the set GetMapHeatmap and GetMapZoneValues pool). A heatmap in a career
// needs one map, as GetCareerHeatmap does. A zones statement never reads the set (it runs once
// for its scope), so it resolves the set only to check the scope (heat false).
func (s *UserKindService) scopeMatchIDs(sc metrics.UserScope, heat bool) ([]int64, error) {
	switch sc.Kind {
	case metrics.UserScopeMatch:
		return []int64{sc.MatchID}, nil
	case metrics.UserScopeCareer:
		if heat && sc.Map == "all" {
			return nil, fmt.Errorf("career heatmap needs one map; the scope's map is %q", sc.Map)
		}
		idSet, err := metrics.ReadProfileScopeMatchIDs(s.st, metrics.LiveScope{SteamID: sc.SteamID, Window: sc.Window,
			Map: sc.Map, Side: sc.Side, Baseline: metrics.BaselineNone})
		if err != nil {
			return nil, err
		}
		ids := make([]int64, 0, len(idSet))
		for id := range idSet {
			ids = append(ids, id)
		}
		sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
		return ids, nil
	case metrics.UserScopeMap:
		return s.st.ReadyMatchIDsForMap(sc.Map)
	}
	return nil, fmt.Errorf("unknown view scope %q", sc.Kind)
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
	if def.Positive == "" {
		return nil
	}
	if def.Polar {
		return []string{def.Positive, def.Negative}
	}
	return []string{def.Positive}
}

// gateAll refuses the run when any statement fails its gate.
func (s *UserKindService) gateAll(ctx context.Context, sc metrics.UserScope, ids []int64, def UserKindDef) error {
	for _, expr := range userKindStatements(def) {
		perr, err := s.gate(ctx, def.Kind, expr, sc, ids, def.Params)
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
func (s *UserKindService) gate(ctx context.Context, kind, expr string, sc metrics.UserScope, ids []int64, params map[string]any) (*metrics.GateError, error) {
	if err := store.ValidateComponentReadSQL(expr); err != nil {
		return &metrics.GateError{Message: err.Error()}, nil
	}
	if kind == UserKindHeatmap {
		return metrics.CheckPositionsSave(ctx, s.st, expr, sc, ids, params)
	}
	return metrics.CheckUserZones(expr, sc, params)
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
