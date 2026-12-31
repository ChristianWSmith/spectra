package main

// Zone values: the zone panels' figures. The built-in zone kinds' figures are their statements
// (HEAT_BUILTIN_ZONE_SQL in frontend/src/lib/heatkinds.js), run through the sideloaded zones read
// (UserKindService.GetUserZoneValues) in the match, map and career scopes, so the statement the user
// reads is the one that runs. The rows carry both stored grains: the per-subject rows and the subject
// "" all-players fold of the same population.
// DATA-BOUNDARY-EXCEPTION-5 — Zone-value reads re-derive, server-side, the same guarded population the stored match_zone_* metrics read — a stored metric cannot answer HeatmapFilter predicates; declared in PRODUCT.md rule 1 (Where a number may be computed).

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
