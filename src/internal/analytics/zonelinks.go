package analytics

// Zone-event linkages (schema.sql event_zones): which zone each stored event and
// grenade row sits in, resolved against the map's ACTIVE zone set. The rows are
// written HERE, at analyze time, beside grenade_links — never at read time — and
// a read that finds them missing or resolved against a different zone set
// recomputes them (EnsureZoneLinks, the grenade_links lazy twin in heatevents.go).
// The resolution rule itself is zones.ZoneAt, byte-identical to the frontend's
// zonefootprint.js zoneAt and pinned by the shared vectors
// (models/testdata/zone_vectors.json).

import (
	"fmt"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
	"github.com/ChristianWSmith/spectra/internal/zones"
)

// zoneLinkEventKinds are the event kinds a linkage is written for: exactly the
// kinds the heatmap list plots (analyticservice.eventHeatmapKind and
// heatmap.grenadeHeatmapKinds) — kills, deaths and damage read events, the
// per-grenade kinds read grenade_throw (the throw origin) and grenade (the
// blast). A kind nobody plots gets no linkage, so the table can never describe
// a point no surface shows.
var zoneLinkEventKinds = map[string]bool{
	models.EventKill:         true,
	models.EventDamage:       true,
	models.EventGrenadeThrow: true,
	models.EventGrenade:      true,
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
func ZoneLinks(events []models.Event, utils []models.UtilityEvent, zoneList []models.Zone) []models.EventZone {
	out := make([]models.EventZone, 0, len(events)+2*len(utils))
	add := func(src string, seq int, role string, x, y, z *float64) {
		zone, key := resolveZoneLink(zoneList, x, y, z)
		out = append(out, models.EventZone{
			Src: src, Seq: seq, Role: role, Zone: zone, ZoneKey: key,
		})
	}
	for _, e := range events {
		if !zoneLinkEventKinds[e.Kind] {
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

// resolveZoneLink names the zone a point sits in: its label and its position in
// the effective set, or ("", -1) — the unknown spelling, stored as NULL in both
// columns — when there is no set to resolve against or the row carries no
// position for that party. The nearest-centroid fallback inside ZoneAt is part
// of the ratified rule: with a set present and a finite point, a zone is found.
func resolveZoneLink(zoneList []models.Zone, x, y, z *float64) (string, int) {
	if len(zoneList) == 0 || x == nil || y == nil {
		return "", -1
	}
	idx, ok := zones.ZoneAt(zoneList, *x, *y, z)
	if !ok || idx < 0 || idx >= len(zoneList) {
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

// EnsureZoneLinks reads a match's zone-event linkages, recomputing and storing
// them first when they are missing or were resolved against a zone set that is
// no longer the map's — the staleness contract (a zone-set write drops the
// match's zone_scans record, store's zoneSetChanged) and the lazy twin of the
// analyze-time write: a request for the zone of an event updates a stale
// linkage, stores it and serves it fresh. When the fingerprint matches, the
// stored rows are served as they are.
func EnsureZoneLinks(st *store.Store, matchID int64) ([]models.EventZone, error) {
	m, err := st.GetMatch(matchID)
	if err != nil {
		return nil, err
	}
	// The set is loaded FIRST and the fingerprint derived from the very zones
	// the rows are resolved against (ZoneSetZonesHash over set.Zones — the one
	// exported spelling; the map-based variant is store-internal). There is no separate
	// hash read to race: a zone-set write landing anywhere around this call
	// leaves the stored fingerprint describing the set these rows came from,
	// and the next read — which hashes the set it loads — sees the difference
	// and re-links.
	set, _, err := st.ActiveZoneSet(m.Map)
	if err != nil {
		return nil, fmt.Errorf("couldn't read the zone set: %w", err)
	}
	hash, err := store.ZoneSetZonesHash(set.Zones)
	if err != nil {
		return nil, fmt.Errorf("couldn't read the zone set: %w", err)
	}
	rec, has, err := st.ZoneScanHash(matchID)
	if err != nil {
		return nil, err
	}
	if has && rec == hash {
		return st.EventZoneRows(matchID)
	}
	events, err := st.GetEvents(models.EventFilter{MatchID: matchID, Limit: store.MaxEventLimit})
	if err != nil {
		return nil, fmt.Errorf("couldn't load the events: %w", err)
	}
	evs := make([]models.Event, len(events))
	for i, er := range events {
		evs[i] = models.EventFromRow(er)
	}
	utils, err := st.GetUtility(matchID)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the utility: %w", err)
	}
	rows := ZoneLinks(evs, utils, set.Zones)
	if err := st.ReplaceEventZones(matchID, rows, hash); err != nil {
		return nil, err
	}
	return rows, nil
}
