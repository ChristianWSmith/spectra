package main

import (
	"context"
	"fmt"

	"github.com/ChristianWSmith/spectra/internal/metrics"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
	"github.com/ChristianWSmith/spectra/internal/zones"
)

// heatListSource names where a built-in event list reads its rows from.
type heatListSource int

const (
	// heatListStatements: the rows are the built-in statement's rows (heatsql/<kind>.sql, the
	// same statement the raster runs), each admitted by the raster's rule in Go.
	heatListStatements heatListSource = iota
	// heatListWalk: the rows are walked from the events table in Go (the parity reference).
	heatListWalk
)

// heatStatementKind reports whether a built-in kind's list reads the statement rows: the
// kill-shaped kinds (kills, deaths, damage) and kd, which is the kills and deaths statements.
func heatStatementKind(kind string) bool {
	switch kind {
	case "kills", "deaths", "damage", "kd":
		return true
	}
	return false
}

// heatStatementWalk fills buf with the admitted in-box candidates of a kill-shaped kind. Each
// statement row carries the event's columns (Cols) and its plotted point (X, Y, Z); the row is
// admitted by heatPoint.admit and the box or zone test the raster's rule names. kd runs the kills
// statement then the deaths statement, so a kill row is listed as a kill and as a death.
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
		prs, err := metrics.RunPositionCols(context.Background(), st, stmt, sc, ids, nil)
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
	return nil
}

// statementEventRow rebuilds the event row a kill-shaped statement row describes: the same
// fields the events walk reads for the kind (the names, the flags, the victim point in Pos*, the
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
func colText(c map[string]any, name string) string {
	switch t := c[name].(type) {
	case string:
		return t
	case []byte:
		return string(t)
	}
	return ""
}

func colFlag(c map[string]any, name string) bool {
	n, _ := colIntOK(c[name])
	return n != 0
}

func colInt(c map[string]any, name string) (int64, error) {
	n, ok := colIntOK(c[name])
	if !ok && c[name] != nil {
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

func colPoint(c map[string]any, nx, ny, nz string) (x, y, z *float64) {
	x, y, z = colFloat(c[nx]), colFloat(c[ny]), colFloat(c[nz])
	if x == nil || y == nil {
		return nil, nil, nil
	}
	return x, y, z
}
