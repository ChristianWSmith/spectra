package models

import "strings"

// MapID is the normalized identity of a map: the name a demo header carries
// with any workshop prefix stripped. A workshop copy of a stock map is the
// same map ("workshop/123456/de_mirage" → "de_mirage"), so every map-keyed
// read (the maps pillar, the radar and zone data, the library's map list)
// groups on this value. A name without a "/" is returned unchanged. Case is
// not folded, matching the header spelling the stored rows already use.
func MapID(raw string) string {
	if i := strings.LastIndex(raw, "/"); i >= 0 {
		return raw[i+1:]
	}
	return raw
}
