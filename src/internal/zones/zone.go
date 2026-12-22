// Package zones resolves a world point to a zone: the point-in-zone rule the frontend's
// zonefootprint.js zoneAt implements, kept byte-identical in Go so the shared vectors
// (models/testdata/zone_vectors.json) are the contract both implementations are checked
// against. Production code resolves HERE, at analyze time — analytics.ComputeContextDeferCareer stores the
// result (store event_zones), so nothing resolves a zone at read time — and every consumer
// reads the stored linkage instead. Changing a constant or a rule here means changing
// zonefootprint.js to match.
package zones

import "math"

// ZoneProbeUp is how far above a known z the point is tested: a player's feet are on the
// floor and a zone's hull starts at its floor. Mirrors zonefootprint.js ZONE_PROBE_UP.
const ZoneProbeUp = 8.0

func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }
