package main

import (
	"context"
	"fmt"

	"github.com/ChristianWSmith/spectra/internal/metrics"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
	"github.com/ChristianWSmith/spectra/internal/zones"
)

// heatListChunk is the number of matches one statement read covers.
const heatListChunk = 64

// heatStatementWalk fills buf with the admitted in-box candidates of a built-in kind: the rows of
// its statement (kd runs the kills statement then the deaths statement, so a kill row is listed as
// a kill and as a death). Each statement row carries the event's columns (Cols) and its plotted
// point (X, Y, Z); the row is admitted by heatPoint.admit and the box or zone test the raster's
// rule names. The caller gates the grenade kinds' matches first (heatGrenadeCurrent).
func heatStatementWalk(st *store.Store, sc metrics.UserScope, ids []int64, kind string, f HeatmapFilter, box HeatmapBBox,
	zoneOf *zones.Resolver, rank map[int64]int, sideAt func(int64, string, int) string,
	buf *[]heatEventCand, total *int, keep int, trim func()) error {
	kinds := []string{kind}
	if kind == "kd" {
		kinds = []string{"kills", "deaths"}
	}
	for ki, k := range kinds {
		stmt, err := builtinHeatSQL(k)
		if err != nil {
			return err
		}
		// The statement runs over the matches in chunks, so the rows held at once are one chunk's,
		// and the buffer is trimmed after each chunk.
		for start := 0; start < len(ids); start += heatListChunk {
			end := min(start+heatListChunk, len(ids))
			prs, err := metrics.RunPositionCols(context.Background(), st, stmt, sc, ids[start:end], nil)
			if err != nil {
				return err
			}
			for _, pr := range prs {
				p := heatPoint{X: pr.X, Y: pr.Y, Weight: pr.Weight, MatchID: pr.MatchID, Round: pr.Round, Subject: pr.Subject}
				if pr.Z != nil {
					p.Z, p.HasZ = *pr.Z, true
				}
				if !p.admit(f, sideAt) {
					continue
				}
				if box.Zone != nil {
					if zoneOf.Resolve(pr.X, pr.Y, pr.Z) != *box.Zone {
						continue
					}
				} else if !box.contains(pr.X, pr.Y) {
					continue
				}
				row, err := statementEventRow(pr)
				if err != nil {
					return err
				}
				*total++
				*buf = append(*buf, heatEventCand{rank: rank[pr.MatchID], kindIdx: ki,
					mr: store.MatchEventRow{MatchID: pr.MatchID, Row: row},
					pt: HeatmapPoint{X: pr.X, Y: pr.Y, Z: pr.Z}, kind: k})
			}
			if len(*buf) > 2*keep {
				trim()
			}
		}
	}
	return nil
}

// statementEventRow rebuilds the event row a kill-shaped statement row describes: the same
// fields the event rows of the kind carry (the names, the flags, the victim point in Pos*, the
// attacker point in AttackerPos*, which the list's kill-shaped linkage reads through
// analytics.AttackerLinkPoint).
func statementEventRow(pr metrics.PositionRow) (models.EventRow, error) {
	c := pr.Cols
	id, err := colInt(c, "event_id")
	if err != nil {
		return models.EventRow{}, err
	}
	seq, err := colInt(c, "seq")
	if err != nil {
		return models.EventRow{}, err
	}
	tick, err := colInt(c, "tick")
	if err != nil {
		return models.EventRow{}, err
	}
	dmg, err := colInt(c, "dmg")
	if err != nil {
		return models.EventRow{}, err
	}
	row := models.EventRow{
		ID: id, Seq: int(seq), Tick: int(tick), Round: pr.Round,
		Kind:         colText(c, "event_kind"),
		Attacker:     colText(c, "attacker"),
		AttackerName: colText(c, "attacker_name"),
		Victim:       colText(c, "victim"),
		VictimName:   colText(c, "victim_name"),
		Weapon:       colText(c, "weapon"),
		Dmg:          int(dmg),
	}
	row.Headshot = colFlag(c, "headshot")
	row.Wallbang = colFlag(c, "wallbang")
	row.ThroughSmoke = colFlag(c, "through_smoke")
	row.AttackerBlind = colFlag(c, "attacker_blind")
	row.PosX, row.PosY, row.PosZ = colPoint(c, "victim_x", "victim_y", "victim_z")
	row.AttackerPosX, row.AttackerPosY, row.AttackerPosZ = colPoint(c, "attacker_x", "attacker_y", "attacker_z")
	return row, nil
}

// colText, colFlag, colInt and colPoint read one statement column of a row; a NULL is the zero
// value (the honest empty), never a guess.
func colText(c metrics.PositionCols, name string) string {
	switch t := c.Value(name).(type) {
	case string:
		return t
	case []byte:
		return string(t)
	}
	return ""
}

func colFlag(c metrics.PositionCols, name string) bool {
	n, _ := colIntOK(c.Value(name))
	return n != 0
}

func colInt(c metrics.PositionCols, name string) (int64, error) {
	n, ok := colIntOK(c.Value(name))
	if !ok && c.Value(name) != nil {
		return 0, fmt.Errorf("statement column %s must be a whole number", name)
	}
	return n, nil
}

// colIntOK reads a whole number from a column value: an integer, or a float with no fraction.
func colIntOK(v any) (int64, bool) {
	switch t := v.(type) {
	case int64:
		return t, true
	case float64:
		if t == float64(int64(t)) {
			return int64(t), true
		}
	case bool:
		if t {
			return 1, true
		}
		return 0, true
	}
	return 0, false
}

// colFloat reads a number from a column value; nil for a NULL or a non-number.
func colFloat(v any) *float64 {
	var f float64
	switch t := v.(type) {
	case float64:
		f = t
	case int64:
		f = float64(t)
	default:
		return nil
	}
	return &f
}

func colPoint(c metrics.PositionCols, nx, ny, nz string) (x, y, z *float64) {
	x, y, z = colFloat(c.Value(nx)), colFloat(c.Value(ny)), colFloat(c.Value(nz))
	if x == nil || y == nil {
		return nil, nil, nil
	}
	return x, y, z
}
