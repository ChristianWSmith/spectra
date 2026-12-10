package main

import (
	"fmt"
	"sort"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/ChristianWSmith/spectra/internal/mappack"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// MapService is the frontend-facing maps-pillar surface: everything known
// about one map, aggregated across the library's ready matches. Workshop
// copies fold into the plain map through models.MapID.
type MapService struct {
	st  *store.Store
	app *application.App
}

// ListMaps returns one summary per map among the ready matches, sorted by
// map id. An empty library is an empty list.
func (s *MapService) ListMaps() ([]models.MapSummary, error) {
	rows, err := s.st.ReadyMatchMaps()
	if err != nil {
		return nil, err
	}
	return summarizeMaps(rows, ""), nil
}

// GetMap returns the summary of one map (a normalized id such as "de_mirage").
// An id that fails mappack.IsMapName is an error. A valid map with no ready
// matches is not an error: it returns the zero summary carrying only the id.
func (s *MapService) GetMap(mapID string) (models.MapSummary, error) {
	if !mappack.IsMapName(mapID) {
		return models.MapSummary{}, fmt.Errorf("%q is not a map id (expected a de_ map name)", mapID)
	}
	rows, err := s.st.ReadyMatchMaps()
	if err != nil {
		return models.MapSummary{}, err
	}
	if out := summarizeMaps(rows, mapID); len(out) == 1 {
		return out[0], nil
	}
	return models.MapSummary{Map: mapID}, nil
}

// summarizeMaps folds ready-match rows into one summary per normalized map,
// sorted by map id. A non-empty want keeps only that map.
func summarizeMaps(rows []store.ReadyMatchMap, want string) []models.MapSummary {
	byMap := map[string]*models.MapSummary{}
	latest := map[string]time.Time{}
	for _, r := range rows {
		id := models.MapID(r.Map)
		if want != "" && id != want {
			continue
		}
		sum := byMap[id]
		if sum == nil {
			sum = &models.MapSummary{Map: id}
			byMap[id] = sum
		}
		sum.MatchCount++
		sum.RoundCount += r.RealRounds
		for _, nt := range []struct {
			ok bool
			t  time.Time
		}{{r.ImportedAt.Valid, r.ImportedAt.Time}, {r.ExtractedAt.Valid, r.ExtractedAt.Time}} {
			if nt.ok && nt.t.After(latest[id]) {
				latest[id] = nt.t
			}
		}
	}
	out := make([]models.MapSummary, 0, len(byMap))
	for id, sum := range byMap {
		if t, ok := latest[id]; ok {
			tt := t
			sum.LastImportedAt = &tt
		}
		out = append(out, *sum)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Map < out[j].Map })
	return out
}

// GetMapHeatmap rasterizes one heatmap kind over EVERY ready match on one
// official map: store.ReadyMatchIDsForMap picks the matches whose map equals
// mapID exactly, so workshop and other maps are never folded in. There is no
// time window. mapID must pass mappack.IsMapName (an invalid id is an error);
// a valid map with no ready matches is the empty grid, not an error.
//
// side is 'all' (no side filter) or 't' / 'ct': the party's side in its own
// match (HeatmapFilter.Team, resolved per match from the exact round sides, as
// the career heatmap does). A 'all' side clears f.Team. kind is any kind the
// career heatmap supports (presence, kills, deaths, damage, kd, and the
// per-grenade kinds); the match set is pooled through matchSetHeatmap.
func (s *MapService) GetMapHeatmap(mapID, side, kind string, f HeatmapFilter) (HeatmapGrid, error) {
	if !mappack.IsMapName(mapID) {
		return HeatmapGrid{}, fmt.Errorf("%q is not a map id (expected a de_ map name)", mapID)
	}
	switch side {
	case "", "all":
		f.Team = ""
	case "t", "ct":
		f.Team = side
	default:
		return HeatmapGrid{}, fmt.Errorf("side must be all, t or ct, not %q", side)
	}
	if err := validHeatmapKind(kind); err != nil {
		return HeatmapGrid{}, err
	}
	ids, err := s.st.ReadyMatchIDsForMap(mapID)
	if err != nil {
		return HeatmapGrid{}, err
	}
	return matchSetHeatmap(s.st, ids, kind, f)
}
