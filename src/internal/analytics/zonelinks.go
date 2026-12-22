package analytics

// Zone-event linkages (schema.sql event_zones): which zone each stored event and
// grenade row sits in, resolved against the map's ACTIVE zone set. The rows are
// written HERE, at analyze time, beside grenade_links — never at read time. A
// zone-set write deletes the map's ZoneLinks stamps (store zoneSetChanged), so
// the next recompute batch re-links those matches; a read only reads the rows.
// The resolution rule is zones.Membership over the carved region of the point's
// floor (zones.Carve, a port of the frontend's zonefootprint.js finalizeZones):
// the same rule the zone click's heat-list box test applies, so the count and
// the click agree.

import (
	"slices"
	"strings"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/zones"
)

// zoneLinkKindsCanonical is the fingerprint form of the event kinds a linkage is
// written for (models.PlottedEventKinds: exactly the kinds the map surfaces plot,
// so the table never describes a point no surface shows). ZoneLinks declares it
// as its input (InZoneLinkKinds), so a change to the list moves its fingerprint.
func zoneLinkKindsCanonical() string {
	return strings.Join(models.PlottedEventKinds, ",")
}

// ZoneLinks derives one match's zone-event linkages. events are the match's
// events (models.EventFromRow's typed columns), utils the match's utility rows
// in the order store.ReplaceUtility numbers their seq from (the slice index —
// a utility row's seq is NOT an events.seq, which is why every row carries its
// src), and zoneList the map's effective zone set (nil when the map has none:
// every linkage then resolves to the honest unknown, never to a guess).
//
// One event can need BOTH of its parties' rows: a kill is a kill for the
// attacker and a death for the victim (the kd view shows it both ways), so
// src + seq + role is the key, never the event alone.
func ZoneLinks(events []models.Event, utils []models.UtilityEvent, zoneList []models.Zone, layers []zones.LayerBand) []models.EventZone {
	out := make([]models.EventZone, 0, len(events)+2*len(utils))
	rz := zones.NewResolver(zoneList, layers)
	add := func(src string, seq int, role string, x, y, z *float64) {
		zone, key := resolveZoneLink(rz, zoneList, x, y, z)
		out = append(out, models.EventZone{
			Src: src, Seq: seq, Role: role, Zone: zone, ZoneKey: key,
		})
	}
	for _, e := range events {
		if !slices.Contains(models.PlottedEventKinds, e.Kind) {
			continue
		}
		switch e.Kind {
		case models.EventKill, models.EventDamage:
			if e.Attacker != "" {
				x, y, z := AttackerLinkPoint(e)
				add(models.EventZoneSrcEvent, e.Seq, models.EventZoneRoleAttacker, x, y, z)
			}
			if e.Victim != "" {
				add(models.EventZoneSrcEvent, e.Seq, models.EventZoneRoleVictim, e.PosX, e.PosY, e.PosZ)
			}
		default:
			// Grenade kinds: BOTH flavors plot the event's own point (the throw
			// origin, the blast) and filter on the thrower, so the thrower's row
			// carries it. A grenade row names no victim.
			if e.Attacker != "" {
				add(models.EventZoneSrcEvent, e.Seq, models.EventZoneRoleAttacker, e.PosX, e.PosY, e.PosZ)
			}
		}
	}
	// Utility rows: one row for the throw and one for the detonation. A role is
	// written even when its position is unknown (an unpaired detonation has no
	// observed throw origin) — the unknown is the honest answer, and dropping the
	// row would say the role does not exist.
	for i, u := range utils {
		add(models.EventZoneSrcUtility, i, models.EventZoneRoleThrow, u.ThrowX, u.ThrowY, throwLinkZ(u, events))
		add(models.EventZoneSrcUtility, i, models.EventZoneRoleDet, u.DetX, u.DetY, detLinkZ(u, events))
	}
	return out
}

// resolveZoneLink names the zone a point sits in: its label and its zone-set
// index, or ("", -1) — the unknown spelling, stored as NULL in both columns.
// rz is the map's resolver (zones.NewResolver): the point's floor picks the
// carved shapes it is tested against.
func resolveZoneLink(rz *zones.Resolver, zoneList []models.Zone, x, y, z *float64) (string, int) {
	if x == nil || y == nil {
		return "", -1
	}
	idx := rz.Resolve(*x, *y, z)
	if idx < 0 || idx >= len(zoneList) {
		return "", -1
	}
	label := zoneList[idx].Label
	if label == "" {
		label = zoneList[idx].Name
	}
	return label, idx
}

// AttackerLinkPoint is the point an attacker's linkage resolves against: the
// attacker's own stored position. A kill with no attacker position falls back
// to the event's position — the heatmap's documented rule (heatmapEvents: a
// world kill has no killer entity and a vanished pawn reads {0,0,0}, so the
// kill point is where it happened), kept here so the linkage names exactly the
// point the kills heatmap plots. A damage row has no such rule: its attacker
// position is unknown when the row carries none, never the victim's point.
//
// It is exported because a read that shows a kill-shaped row's attacker side
// (the heat list's killer column) must name the SAME point the linkage was
// resolved against — never a second spelling of the fallback.
func AttackerLinkPoint(e models.Event) (x, y, z *float64) {
	if e.Kind == models.EventKill {
		if e.AttackerPosX == nil || e.AttackerPosY == nil {
			return e.PosX, e.PosY, e.PosZ
		}
		return e.AttackerPosX, e.AttackerPosY, e.AttackerPosZ
	}
	return e.AttackerPosX, e.AttackerPosY, e.AttackerPosZ
}

// throwLinkZ is the z of a utility row's throw origin: the paired throw event's
// own z, matched the way the throw log joins it (its tick, its thrower and its
// kind — Utility.svelte's SQL_THROWS). No match is no z (honest unknown), never
// a borrowed one.
func throwLinkZ(u models.UtilityEvent, events []models.Event) *float64 {
	if u.ThrowTick <= 0 {
		return nil
	}
	for i := range events {
		e := &events[i]
		if e.Kind != models.EventGrenadeThrow || e.Tick != u.ThrowTick || e.Attacker != u.Thrower {
			continue
		}
		if utilKind(e.Weapon) != u.Kind {
			continue
		}
		return e.PosZ
	}
	return nil
}

// detLinkZ is the z of a utility row's detonation: the detonation event the row
// was built from — same tick, same thrower — preferring the event whose x/y are
// the row's stored blast point, which is exactly the correlated subquery the
// throw log used to run at read time (Utility.svelte's det_z). No match is no z.
func detLinkZ(u models.UtilityEvent, events []models.Event) *float64 {
	var found *float64
	for i := range events {
		e := &events[i]
		if e.Kind != models.EventGrenade || e.Tick != u.Tick || e.Attacker != u.Thrower {
			continue
		}
		if sameLinkPoint(e.PosX, u.DetX) && sameLinkPoint(e.PosY, u.DetY) {
			return e.PosZ
		}
		if found == nil {
			found = e.PosZ
		}
	}
	return found
}

// sameLinkPoint compares a stored coordinate with a utility row's (NULL equals
// NULL — the SQL `IS` rule the throw log's subquery ordered by).
func sameLinkPoint(a, b *float64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}
