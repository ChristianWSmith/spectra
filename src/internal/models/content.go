package models

import "strings"

// Content kinds: the three kinds of game content whose extracted data or
// tables feed a calculation or a picture. Spectra never stores a list of
// what it supports; it computes "known" from what its consumers use:
//
//	map      the maps extract writes radar, zones and sight-lines for
//	         (mappack's supported set, the one place that list lives)
//	gun      a firearm in WeaponDataKeys (the display→weapon-data-key map) whose
//	         weapon data key the user's extracted weapon data holds
//	grenade  a utility grenade in utilityWeaponKinds (the utility set)
const (
	ContentMap     = "map"
	ContentGun     = "gun"
	ContentGrenade = "grenade"
	// ContentWeapon is a weapon the parser could not name and that cannot be
	// told gun from grenade: a raw name on a shot row only, or no name at all.
	ContentWeapon = "weapon"
)

// ContentFacts is the distinct content one match's counted play uses:
// the map header and the names on its weapon_fire (firearm shots) and
// grenade_throw rows in counted rounds. Every fact is read from the stored
// rows, so matches imported before a Spectra update get the same answer as
// new ones, and the answer changes with the data, never with a re-parse.
type ContentFacts struct {
	Map      string
	Guns     []string
	Grenades []string
	// Unnamed reports a shot or throw row whose weapon the parser gave no name
	// ("Unknown" or "UNKNOWN", extract's fallbacks). Measured zero on the golden
	// demos, so it is the signal for a weapon the parser does not know.
	Unnamed bool
}

// ContentNotice is one thing a match uses that Spectra cannot fully use.
// Missing is true when Spectra knows the name but the user's extracted CS2
// data lacks it (read the CS2 data again); false when Spectra does not know
// the name at all (a Spectra update is needed). Stale is true for a MAP whose
// pack exists but was written by an OLDER extractor version: the data is
// there and a re-read of the CS2 data brings it up to date — neither "not
// extracted" nor "unsupported". Missing and Stale never both hold.
type ContentNotice struct {
	Kind    string `json:"kind"`
	Name    string `json:"name"`
	Missing bool   `json:"missing"`
	Stale   bool   `json:"stale,omitempty"`
}

// MapState is what a map's extracted data holds, as the notice rule reads it:
// the pack is absent, present but written by an older extractor version
// (stale), or present and current. It is the answer to "has this map's data
// been read by THIS build's extractor".
type MapState string

const (
	// MapAbsent: no extracted pack for the map.
	MapAbsent MapState = "absent"
	// MapStale: a pack exists, written by an older extractor version — the
	// notice asks for a re-read of the CS2 data (mappack.ExtractorVersion).
	MapStale MapState = "stale"
	// MapFresh: a pack exists and was written by the current extractor.
	MapFresh MapState = "fresh"
)

// contentUnnamed is the parser's fallback for a weapon it could not resolve
// (extract's wepName/throw paths). ContentFacts.Unnamed reports it, so the
// name lists skip it.
const contentUnnamed = "Unknown"

// contentKnife is demoinfocs' name for every knife model (eqElementToName
// maps each knife's EquipmentType, EqKnife, to "Knife"). weapon_fire rows
// carry it for a knife swing, so it is a fired name that is not a firearm.
const contentKnife = "Knife"

// EvaluateContent returns the notices for facts, evaluated against the
// current data: gunDataPresent reports whether the user's weapons data holds a
// weapon data key, mapSupported reports whether a map name is in the
// supported set, and mapState says whether the map's extracted pack is absent,
// stale (written by an older extractor) or current. Nothing here is cached, so
// extracting data later clears a notice and upgrading Spectra changes one,
// with no re-parse.
//
// Non-content names are excluded by the catalogs that already classify them:
// equipmentExtras holds the Zeus (a non-firearm that can fire) and the gear,
// so a name there is never a gun; the knife is the one parser name for every
// knife model; a grenade is content only if it is a utility grenade, which
// the throw rows of every grenade carry (ContentFacts keeps them out of Guns).
func EvaluateContent(f ContentFacts, gunDataPresent func(weaponKey string) bool,
	mapSupported func(name string) bool, mapState func(name string) MapState) []ContentNotice {
	var out []ContentNotice
	if m := mapBaseName(f.Map); m != "" {
		supported := mapSupported(m)
		state := MapAbsent
		if supported {
			state = mapState(m)
		}
		switch {
		case !supported:
			out = append(out, ContentNotice{Kind: ContentMap, Name: m})
		case state == MapStale:
			out = append(out, ContentNotice{Kind: ContentMap, Name: m, Stale: true})
		case state != MapFresh:
			out = append(out, ContentNotice{Kind: ContentMap, Name: m, Missing: true})
		}
	}
	if f.Unnamed {
		out = append(out, ContentNotice{Kind: ContentWeapon})
	}
	for _, g := range f.Guns {
		if g == "" || g == contentUnnamed || g == contentKnife {
			continue
		}
		if _, equipment := equipmentExtras[g]; equipment {
			continue
		}
		if isRawWeaponName(g) {
			out = append(out, ContentNotice{Kind: ContentWeapon, Name: g})
			continue
		}
		key, ok := WeaponDataKeys[g]
		switch {
		case !ok:
			out = append(out, ContentNotice{Kind: ContentGun, Name: g})
		case !gunDataPresent(key):
			out = append(out, ContentNotice{Kind: ContentGun, Name: g, Missing: true})
		}
	}
	for _, g := range f.Grenades {
		if g == "" || g == contentUnnamed || IsUtilityWeapon(g) {
			continue
		}
		out = append(out, ContentNotice{Kind: ContentGrenade, Name: g})
	}
	return out
}

// isRawWeaponName reports whether a weapon name is the game's raw class name
// (lowercase letters, digits and underscores, e.g. "xyz_new") rather than a
// parser display name. Every demoinfocs EquipmentType spelling has a capital
// letter ("AK-47", "Knife", "Zeus x27"), and extract writes the raw name only
// for a weapon the parser could not name (eventWeaponName).
func isRawWeaponName(name string) bool {
	if name == "" || strings.ToLower(name) != name {
		return false
	}
	return strings.ContainsAny(name, "abcdefghijklmnopqrstuvwxyz")
}

// mapBaseName strips a workshop header's "workshop/<id>/" prefix, so a
// workshop copy of a stock map reads as that map (the radar and zone data
// key on the bare name).
func mapBaseName(header string) string {
	if i := strings.LastIndex(header, "/"); i >= 0 {
		return header[i+1:]
	}
	return header
}
