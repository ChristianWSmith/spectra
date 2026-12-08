package mappack

import "sort"

// supportedMaps is the supported set: the maps that have been in the
// competitive pool. Other install maps are not extracted.
var supportedMaps = map[string]bool{
	"de_ancient": true, "de_anubis": true, "de_cache": true, "de_dust2": true,
	"de_inferno": true, "de_mirage": true, "de_nuke": true, "de_overpass": true,
	"de_train": true, "de_vertigo": true,
}

// IsSupportedMap reports whether name is in the supported set (the maps
// whose radar, zones and world collision are extracted).
func IsSupportedMap(name string) bool { return supportedMaps[name] }

// SupportedRenderMaps returns the maps whose render geometry is extracted, sorted.
func SupportedRenderMaps() []string { return supportedMapNames() }

// SupportedWorldCollisionMaps returns the maps whose world collision is
// extracted, sorted — the same supported set, named for its surface.
func SupportedWorldCollisionMaps() []string { return supportedMapNames() }

// supportedMapNames is THE sorted view of supportedMaps (one loop, both
// surfaces above).
func supportedMapNames() []string {
	out := make([]string, 0, len(supportedMaps))
	for m := range supportedMaps {
		out = append(out, m)
	}
	sort.Strings(out)
	return out
}

// BuiltinMaps returns the built-in ten, sorted. It is the one list of the ten:
// supportedMaps above is its source.
func BuiltinMaps() []string { return supportedMapNames() }
