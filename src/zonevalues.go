package main

// Zone values: the zone panels' data layer, mirroring the heatmap's
// mechanism exactly — one filter type (HeatmapFilter), one admit rule
// (admitEventPoint in heatmap.go, verbatim), one server-side read per
// surface (match, career, map), fired by the panel, no metrics and no
// schema. The population is the zone-event linkages the stored
// match_zone_<kind> seeds read (event_zones ⋈ events ⋈ matches), so the
// stored family stays the canonical behavior this layer reproduces; the
// heatmap's predicates (round range, player list, side-at-round, team,
// z band) are applied ON TOP of the zone population's own guards (the
// seed's role, weapon and humans-only predicates), never instead of
// them. Both grains ride every response: the per-subject rows
// (match_zone_<kind> / map_zone_<kind>) and the subject "" all-players
// fold of the SAME guarded population (match_zone_all_<kind> /
// map_zone_all_<kind>) — the stored ZONE_TOTAL rule: the player leaves
// the grouping, the humans-only guard stays. kd composes the kills and
// deaths populations through zoneKDFoldText's arithmetic; presence keeps
// the recorded-events footprint (zonePresenceCountText), never a dwell
// number the linkages do not hold.
// DATA-BOUNDARY-EXCEPTION-5 — Zone-value reads re-derive, server-side, the same guarded population the stored match_zone_* metrics read — a stored metric cannot answer HeatmapFilter predicates; declared in PRODUCT.md rule 1 (Where a number may be computed).

import (
	"fmt"
	"slices"
	"sort"
	"strconv"

	"github.com/ChristianWSmith/spectra/internal/mappack"
	"github.com/ChristianWSmith/spectra/internal/metrics"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// ZoneValue is ONE zone figure for one (subject, dim) pair — the value
// shape the stored zone reads serve (models.MetricValue's
// subjectKey/dim/value vocabulary, minus the metric id and value key the
// panels resolve themselves). subject "" is the all-players grain of the
// pair, the same spelling the stored all-players rows use. value is nil
// only where the stored fold would be NULL (ruling 23: a dash, never a
// fabricated zero); a count row is never nil.
type ZoneValue struct {
	Subject string   `json:"subject"`
	Dim     string   `json:"dim"`
	Value   *float64 `json:"value"`
}

// validZoneValuesKind rejects a kind no zone-value read aggregates —
// presence, the composed kd, and the stored zone kind table's
// event-shaped kinds (store.ZoneKindPopulationFor). The error mirrors
// validHeatmapKind's wording: these panels offer the same kind ids the
// heatmap does.
func validZoneValuesKind(kind string) error {
	switch kind {
	case "presence", "kd":
		return nil
	}
	if _, ok := store.ZoneKindPopulationFor(kind); !ok {
		return fmt.Errorf("unknown zone type %q", kind)
	}
	return nil
}

// zoneTally is the aggregation of one zone read: admitted rows counted
// per (subject, dim), keyed subject → dim → count. The subject "" key
// carries the all-players fold of the SAME population as rows are added
// (the ZONE_TOTAL rule — a real subject is never "" because the
// humans-only guard drops the empty key).
type zoneTally map[string]map[string]int64

// add counts one admitted row under its subject and under the
// all-players fold.
func (t zoneTally) add(subject, dim string) {
	if t[subject] == nil {
		t[subject] = make(map[string]int64)
	}
	t[subject][dim]++
}

// zoneValuesFromTally flattens a tally into the wire rows, sorted by
// (subject, dim) so the three bindings serve one deterministic order.
func zoneValuesFromTally(t zoneTally) []ZoneValue {
	out := make([]ZoneValue, 0, len(t))
	for subject, dims := range t {
		for dim, n := range dims {
			v := float64(n)
			out = append(out, ZoneValue{Subject: subject, Dim: dim, Value: &v})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Subject != out[j].Subject {
			return out[i].Subject < out[j].Subject
		}
		return out[i].Dim < out[j].Dim
	})
	return out
}

// foldZoneKDValues is zoneKDFoldText's arithmetic over the two
// tallies: per (subject, dim), kills ÷ deaths with the death floor of
// one, NULL only when neither population has the pair (the dims are the
// union of both — the same CASE the stored fold runs, so a value that
// differs from the stored match_zone_kd row would be a bug here, not an
// accepted change).
func foldZoneKDValues(kills, deaths zoneTally) []ZoneValue {
	type zoneKey struct{ subject, dim string }
	type pair struct {
		k, d int64
	}
	pairs := make(map[zoneKey]pair)
	for subject, dims := range kills {
		for dim, n := range dims {
			p := pairs[zoneKey{subject, dim}]
			p.k = n
			pairs[zoneKey{subject, dim}] = p
		}
	}
	for subject, dims := range deaths {
		for dim, n := range dims {
			p := pairs[zoneKey{subject, dim}]
			p.d = n
			pairs[zoneKey{subject, dim}] = p
		}
	}
	out := make([]ZoneValue, 0, len(pairs))
	for key, p := range pairs {
		var v *float64
		if p.k != 0 || p.d != 0 {
			x := float64(p.k) / max(float64(p.d), 1)
			v = &x
		}
		out = append(out, ZoneValue{Subject: key.subject, Dim: key.dim, Value: v})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Subject != out[j].Subject {
			return out[i].Subject < out[j].Subject
		}
		return out[i].Dim < out[j].Dim
	})
	return out
}

// zoneSideAt builds the side-at-round resolver a team filter consults:
// the exact per-round freeze-end samples of every match in the set,
// resolved per match (round numbers repeat across matches) and never
// guessed from final sides — a party with no stored sample resolves "",
// so the team filter drops it (matchSetHeatmap's pooled rule). It reads
// no sample when the filter sets no team, and the returned resolver is
// then never consulted (admitZoneRow guards the call on f.Team).
func zoneSideAt(st *store.Store, matchIDs []int64, f HeatmapFilter) (func(matchID int64, steamID string, round int) string, error) {
	if f.Team == "" {
		return nil, nil
	}
	sides := make(map[int64]map[int]map[string]string, len(matchIDs))
	for _, id := range matchIDs {
		exact, err := st.GetRoundPlayerSides(id)
		if err != nil {
			return nil, err
		}
		sides[id] = exact
	}
	return func(matchID int64, steamID string, round int) string {
		return sides[matchID][round][steamID]
	}, nil
}

// admitZoneRow is THE admit rule of a zone-value read. It runs the
// heatmap's event predicates VERBATIM — admitEventPoint (heatmap.go):
// the round bounds, the weapon→utility-kind check, the player list
// (SteamID / SteamIDs, bots-inclusive exactly as the heatmap's team
// roster is), the side-at-round sample and the layer z band, on the
// kind's own party and position — and then the zone population's own
// guards, which the heatmap has no counterpart for:
//
//   - role: the linkage must be the kind's role (zoneCountBody's
//     predicate). The same event carries both an attacker and a victim
//     linkage, so without it the row would double-count; and the
//     kind's party column and its role are paired in zoneCountKinds,
//     so the subject the row is tallied under IS admitEventPoint's
//     party.
//   - weapon: the seed's own weapon list (zoneCountKinds.Weapons, via
//     store.ZoneKindPopulationFor). admitEventPoint's utility-kind
//     check agrees with it — TestZoneCountKindsMatchCanonicalUtilitySet
//     pins the list to models.UtilityWeaponKind's canonical preimage —
//     so the two are the same filter; the seed's list is applied
//     because the seed's population is the contract this read pins to.
//   - humans: the seed's {{HUMAN:…}} guard (a subject that is empty or
//     a synthetic bot key never counts). The heatmap itself has no
//     humans guard — it plots what happened — but a zone figure is a
//     roster statistic, and the stored family is humans-only, so the
//     binding is too.
//
// presence has no single heatmap kind whose party rule fits both roles,
// so it borrows the heatmap spelling per ROLE — "kills" for an
// attacker-role row (the killer/thrower's point: attacker position when
// the event carries one, else the event's own — exactly the point the
// linkage was placed at, analytics.ZoneLinks) and "deaths" for a
// victim-role row (the victim's own point). Every predicate then stays
// the heatmap's own; only the party/position spelling follows the role,
// which is what presence's population (both roles, every event kind)
// needs.
func admitZoneRow(zr store.ZoneEventRow, kind string, pop store.ZoneKindPopulation, f HeatmapFilter,
	sideAt func(matchID int64, steamID string, round int) string) (subject string, ok bool) {
	if pop.Role != "" {
		if zr.Role != pop.Role {
			return "", false
		}
	} else if zr.Role != models.EventZoneRoleAttacker && zr.Role != models.EventZoneRoleVictim {
		return "", false
	}
	spelling := kind
	if kind == "presence" {
		if zr.Role == models.EventZoneRoleAttacker {
			spelling = "kills"
		} else {
			spelling = "deaths"
		}
	}
	mr := store.MatchEventRow{MatchID: zr.MatchID, Row: zr.Row}
	if _, _, _, ok := admitEventPoint(mr, spelling, f, sideAt); !ok {
		return "", false
	}
	if len(pop.Weapons) > 0 && !slices.Contains(pop.Weapons, zr.Row.Weapon) {
		return "", false
	}
	party := zr.Row.Victim
	if zr.Role == models.EventZoneRoleAttacker {
		party = zr.Row.Attacker
	}
	if !zoneHumanSubject(party) {
		return "", false
	}
	return party, true
}

// zoneHumanSubject is the stored seeds' humans-only guard
// ({{HUMAN:col}} → `col <> ” AND NOT is_bot_key(col)`, the SQL twin in
// store) as a Go predicate over the subject key: empty keys never count,
// a synthetic bot key (models.IsBotKey — the store's is_bot_key parses
// the same way and reads a non-number as human) never counts, every real
// SteamID64 does. The frontend twin is players.js isBotId.
func zoneHumanSubject(key string) bool {
	if key == "" {
		return false
	}
	n, err := strconv.ParseUint(key, 10, 64)
	if err != nil {
		return true
	}
	return !models.IsBotKey(n)
}

// zoneDimOf is zoneDimExpr in Go: "<map>|<zone_key>", the dim every zone
// seed partitions by (the owner's ruling — a label is unique neither
// within a set nor across maps), from the row's own match map and its
// linkage key.
func zoneDimOf(zr store.ZoneEventRow) string {
	return zr.Map + "|" + strconv.Itoa(zr.ZoneKey)
}

// zoneTallyForMatches walks one match set's linkages for one zone kind
// and returns the admitted rows tallied per (subject, dim) with the
// all-players fold. kind must be presence or a stored event-shaped kind
// (kd composes two of these reads and never reaches here).
func zoneTallyForMatches(st *store.Store, matchIDs []int64, kind string, f HeatmapFilter,
	sideAt func(matchID int64, steamID string, round int) string) (zoneTally, error) {
	pop, ok := store.ZoneKindPopulationFor(kind)
	if !ok {
		return nil, fmt.Errorf("unknown zone type %q", kind)
	}
	t := make(zoneTally)
	err := st.ForEachZoneEventsForMatches(matchIDs, pop, func(batch []store.ZoneEventRow) error {
		for _, zr := range batch {
			subject, ok := admitZoneRow(zr, kind, pop, f, sideAt)
			if !ok {
				continue
			}
			dim := zoneDimOf(zr)
			t.add(subject, dim)
			t.add("", dim)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return t, nil
}

// zoneValuesForMatches is the shared read behind the three bindings: one
// match set's aggregated zone rows for one kind, under one filter. kd
// runs the kills and deaths populations separately and folds them
// (zoneKDFoldText); every other kind runs once. An empty match set is an
// empty result, never an error (what a scope that selects nothing — or a
// map with no ready matches — serves).
//
// Why this layer exists beside the stored zone metrics (the
// duplication question): the stored match_zone_<kind> / career_zone_<kind>
// / map_zone_<kind> family is THE statistic — same population, same
// credit gates, same folds — but a stored value is keyed only by
// (subject, dim), so it cannot answer a HeatmapFilter (round range,
// player list, side-at-round, z band) at read time, and those predicates
// ARE the zone panels' controls (MatchZones / ProfileZones / MapZones
// fire this read on Generate). This read serves that filtered surface and
// nothing else: with an empty filter it must equal the stored rows
// cell-for-cell, which TestZoneValuesMatchStoredZoneMetrics pins for
// every zone kind and both grains. An unfiltered surface reads the
// metric, never this.
func zoneValuesForMatches(st *store.Store, matchIDs []int64, kind string, f HeatmapFilter) ([]ZoneValue, error) {
	if err := validZoneValuesKind(kind); err != nil {
		return nil, err
	}
	if len(matchIDs) == 0 {
		return []ZoneValue{}, nil
	}
	sideAt, err := zoneSideAt(st, matchIDs, f)
	if err != nil {
		return nil, err
	}
	if kind == "kd" {
		kills, err := zoneTallyForMatches(st, matchIDs, "kills", f, sideAt)
		if err != nil {
			return nil, err
		}
		deaths, err := zoneTallyForMatches(st, matchIDs, "deaths", f, sideAt)
		if err != nil {
			return nil, err
		}
		return foldZoneKDValues(kills, deaths), nil
	}
	t, err := zoneTallyForMatches(st, matchIDs, kind, f, sideAt)
	if err != nil {
		return nil, err
	}
	return zoneValuesFromTally(t), nil
}

// GetZoneValues returns one match's zone figures — the match zone
// panel's read, mirroring GetHeatmap's mechanism: the same HeatmapFilter
// (round range, player, team = side-at-round, z band) admitted
// server-side, over the zone-event linkages the stored match_zone_<kind>
// seeds read, aggregated per (subject, dim) in the stored read's shape
// (ZoneValue). kind is any id the zone kind table defines (presence,
// kills, deaths, damage, kd and the per-grenade kinds — the same ids the
// heatmap offers). The rows carry both stored grains: per-subject
// (match_zone_<kind>) and the subject "" all-players fold
// (match_zone_all_<kind>). An empty filter (RoundFrom/RoundTo -1) serves
// exactly the stored population; a match with no linkages serves no
// rows, never an error.
func (s *AnalyticsService) GetZoneValues(matchID int64, kind string, f HeatmapFilter) ([]ZoneValue, error) {
	return zoneValuesForMatches(s.st, []int64{matchID}, kind, f)
}

// GetCareerZoneValues pools one player's zone figures over every match
// the profile scope selects — the SAME match set GetCareerHeatmap pools
// (metrics.ReadProfileScopeMatchIDs; this binding takes the all-window,
// all-side scope, and mapName "" or "all" pools every map — the career
// seeds' own scope, each row's dim naming its map). f.SteamID is
// overridden with steamID, the subject, exactly as the career heatmap
// does; every other filter field applies as in the match read. The rows
// are the per-subject grain (career_zone_<kind>) plus the subject ""
// fold of the same population — the career family seeds no all-players
// metric, so the fold is this player's own per-dim total.
func (s *ProfileService) GetCareerZoneValues(steamID, mapName, kind string, f HeatmapFilter) ([]ZoneValue, error) {
	if mapName == "" {
		mapName = "all"
	}
	scope := metrics.LiveScope{SteamID: steamID, Window: metrics.WindowAll, Map: mapName, Side: "all", Baseline: metrics.BaselineNone}
	idSet, err := metrics.ReadProfileScopeMatchIDs(s.st, scope)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(idSet))
	for id := range idSet {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	f.SteamID = steamID
	return zoneValuesForMatches(s.st, ids, kind, f)
}

// GetMapZoneValues pools every ready match's zone figures on one
// official map — the same match set GetMapHeatmap pools
// (store.ReadyMatchIDsForMap: the map's ready matches exactly, workshop
// and other maps never folded in; a valid map with no ready matches
// serves no rows, not an error). Side is not a parameter here: the
// side-at-round filter is f.Team itself, which is exactly what
// GetMapHeatmap's side argument sets. The rows carry both stored grains:
// per-subject (map_zone_<kind>) and the subject "" all-players fold
// (map_zone_all_<kind>).
func (s *MapService) GetMapZoneValues(mapName, kind string, f HeatmapFilter) ([]ZoneValue, error) {
	if !mappack.IsMapName(mapName) {
		return nil, fmt.Errorf("%q is not a map id (expected a de_ map name)", mapName)
	}
	ids, err := s.st.ReadyMatchIDsForMap(mapName)
	if err != nil {
		return nil, err
	}
	return zoneValuesForMatches(s.st, ids, kind, f)
}
