package main

import (
	"context"

	"github.com/ChristianWSmith/spectra/internal/metrics"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// userHeatGrids rasters one user heatmap source per grid over a match set, through the
// same rasterPoints every built-in heatmap uses. Source i deposits into layer i; the
// view's filter (round range, players, team side, z band) applies to every source.
// Rows come from metrics.RunPositions, already validated, and are held for both walks
// of rasterPoints (a user source is queried when viewed, so the rows live for one run).
func userHeatGrids(ctx context.Context, st *store.Store, sc metrics.UserScope, matchIDs []int64, srcs []string, params map[string]any, f HeatmapFilter) ([]HeatmapGrid, error) {
	rows := make([][]metrics.PositionRow, len(srcs))
	for i, expr := range srcs {
		r, err := metrics.RunPositions(ctx, st, expr, sc, matchIDs, params)
		if err != nil {
			return nil, err
		}
		rows[i] = r
	}
	sideAt, err := userSideLookup(st, matchIDs, f)
	if err != nil {
		return nil, err
	}
	stream := func(_ bool, visit func([]heatPoint) error) error {
		var buf []heatPoint
		for layer, rs := range rows {
			for _, r := range rs {
				p := heatPoint{X: r.X, Y: r.Y, Weight: r.Weight, Layer: layer,
					MatchID: r.MatchID, Round: r.Round, Subject: r.Subject}
				if r.Z != nil {
					p.Z, p.HasZ = *r.Z, true
				}
				buf = append(buf, p)
				if len(buf) == heatPointBatch {
					if err := visit(buf); err != nil {
						return err
					}
					buf = buf[:0]
				}
			}
		}
		if len(buf) > 0 {
			return visit(buf)
		}
		return nil
	}
	kinds := make([]string, len(srcs))
	for i := range kinds {
		kinds[i] = UserKindHeatmap
	}
	return rasterPoints(stream, kinds, f, sideAt)
}

// userSideLookup is the side each player had at a round, for the team filter: the stored round
// sides of the match set when the filter sets a side, and no lookup otherwise (every side is "").
func userSideLookup(st *store.Store, matchIDs []int64, f HeatmapFilter) (func(int64, string, int) string, error) {
	sides := map[int64]map[int]map[string]string{}
	if f.Team != "" {
		for _, id := range matchIDs {
			exact, err := st.GetRoundPlayerSides(id)
			if err != nil {
				return nil, err
			}
			sides[id] = exact
		}
	}
	return func(matchID int64, steamID string, round int) string { return sides[matchID][round][steamID] }, nil
}
