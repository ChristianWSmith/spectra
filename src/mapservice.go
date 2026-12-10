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
// about one official defuse map, aggregated across the library's ready
// matches. Only mappack.IsMapName maps exist here; a workshop or non-defuse
// match is not part of any map.
type MapService struct {
	st  *store.Store
	app *application.App
}

// ListMaps returns one summary per official map among the ready matches,
// sorted by map id. An empty library is an empty list.
func (s *MapService) ListMaps() ([]models.MapSummary, error) {
	rows, err := s.st.ReadyMatchMaps()
	if err != nil {
		return nil, err
	}
	return summarizeMaps(rows, ""), nil
}

// GetMap returns the summary of one map (an official id such as "de_mirage").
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

// summarizeMaps groups ready-match rows by their exact map name, keeping only
// names that pass mappack.IsMapName, sorted by map id. A non-empty want keeps
// only that map. The latest stamp follows the library's patch-then-import
// order (see models.MapSummary): LatestPatch is the greatest patch_version
// (0, unknown, sorts below every real patch), and LatestImportedAt is the
// greatest import stamp among the matches at that patch.
func summarizeMaps(rows []store.ReadyMatchMap, want string) []models.MapSummary {
	byMap := map[string]*models.MapSummary{}
	stamps := map[string]*time.Time{}
	for _, r := range rows {
		if !mappack.IsMapName(r.Map) || (want != "" && r.Map != want) {
			continue
		}
		sum := byMap[r.Map]
		if sum == nil {
			sum = &models.MapSummary{Map: r.Map}
			byMap[r.Map] = sum
		}
		sum.MatchCount++
		sum.RoundCount += r.RealRounds
		if r.PatchVersion > sum.LatestPatch {
			sum.LatestPatch = r.PatchVersion
			stamps[r.Map] = nil
		}
		if r.PatchVersion < sum.LatestPatch {
			continue
		}
		// Import time is COALESCE(extracted_at, imported_at): the same stamp
		// the library's extracted_at sort key uses.
		var t time.Time
		switch {
		case r.ExtractedAt.Valid:
			t = r.ExtractedAt.Time
		case r.ImportedAt.Valid:
			t = r.ImportedAt.Time
		default:
			continue
		}
		if cur := stamps[r.Map]; cur == nil || t.After(*cur) {
			tt := t
			stamps[r.Map] = &tt
		}
	}
	out := make([]models.MapSummary, 0, len(byMap))
	for id, sum := range byMap {
		sum.LatestImportedAt = stamps[id]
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
