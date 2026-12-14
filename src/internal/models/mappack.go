package models

import "time"

// MapPack is one extracted map pack's record (the map_packs table): the pack manifest without its
// zones, each field as the JSON document the pack's own shape encodes. An empty field is absent
// (transform and layers are optional in the pack contract). Zones are not part of the record: they
// are the map's extracted zone set.
type MapPack struct {
	Map         string
	Radar       string
	Transform   string
	Sites       string
	Spawns      string
	Layers      string
	Source      string
	ExtractedAt time.Time
	// ExtractorVersion is the pack extractor version this record was written
	// by (mappack.ExtractorVersion): a row carrying an older one is a STALE
	// pack — the data is there but was produced by different extraction
	// rules, so the map-content notice asks for a re-read instead of
	// pretending the pack is current. 0 is older than every extractor
	// (a legacy meta.json pack).
	ExtractorVersion int
}
