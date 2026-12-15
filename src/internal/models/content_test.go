package models

import (
	"reflect"
	"testing"
)

// contentKeys is a weapons-data presence stub: every key in have is present.
func contentKeys(have ...string) func(string) bool {
	set := map[string]bool{}
	for _, k := range have {
		set[k] = true
	}
	return func(k string) bool { return set[k] }
}

func supportedDust2Only(name string) bool { return name == "de_dust2" }

// allMapsExtracted is a map-data presence stub: every supported map is on disk
// and was written by the current extractor.
func allMapsExtracted(string) MapState { return MapFresh }

func TestEvaluateContentNormalMatchIsSilent(t *testing.T) {
	f := ContentFacts{
		Map:      "de_dust2",
		Guns:     []string{"AK-47", "USP-S", "Zeus x27"},
		Grenades: []string{"Molotov", "Smoke Grenade"},
	}
	got := EvaluateContent(f, contentKeys("weapon_ak47", "weapon_usp_silencer"), supportedDust2Only, allMapsExtracted)
	if len(got) != 0 {
		t.Fatalf("normal match: got notices %+v, want none", got)
	}
}

func TestEvaluateContentUnknownMap(t *testing.T) {
	f := ContentFacts{Map: "de_new"}
	got := EvaluateContent(f, contentKeys(), supportedDust2Only, allMapsExtracted)
	want := []ContentNotice{{Kind: ContentMap, Name: "de_new"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("unknown map: got %+v, want %+v", got, want)
	}
}

func TestEvaluateContentWorkshopMapReadsAsBaseName(t *testing.T) {
	f := ContentFacts{Map: "workshop/3089289/de_dust2"}
	if got := EvaluateContent(f, contentKeys(), supportedDust2Only, allMapsExtracted); len(got) != 0 {
		t.Fatalf("workshop copy of a supported map: got %+v, want none", got)
	}
	f = ContentFacts{Map: "workshop/3089289/de_new"}
	got := EvaluateContent(f, contentKeys(), supportedDust2Only, allMapsExtracted)
	want := []ContentNotice{{Kind: ContentMap, Name: "de_new"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("workshop unknown map: got %+v, want %+v", got, want)
	}
}

func TestEvaluateContentEmptyMapIsSilent(t *testing.T) {
	if got := EvaluateContent(ContentFacts{}, contentKeys(), supportedDust2Only, allMapsExtracted); len(got) != 0 {
		t.Fatalf("no map header: got %+v, want none", got)
	}
}

func TestEvaluateContentUnknownGun(t *testing.T) {
	f := ContentFacts{Map: "de_dust2", Guns: []string{"Test Rifle"}}
	got := EvaluateContent(f, contentKeys(), supportedDust2Only, allMapsExtracted)
	want := []ContentNotice{{Kind: ContentGun, Name: "Test Rifle"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("unknown gun: got %+v, want %+v", got, want)
	}
}

// A gun Spectra knows whose weapon data key the user's extracted data lacks is a
// Missing notice; the same match is silent once the data is extracted.
func TestEvaluateContentGunDataMissingThenExtracted(t *testing.T) {
	f := ContentFacts{Map: "de_dust2", Guns: []string{"AK-47"}}
	got := EvaluateContent(f, contentKeys(), supportedDust2Only, allMapsExtracted)
	want := []ContentNotice{{Kind: ContentGun, Name: "AK-47", Missing: true}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("data missing: got %+v, want %+v", got, want)
	}
	if got := EvaluateContent(f, contentKeys("weapon_ak47"), supportedDust2Only, allMapsExtracted); len(got) != 0 {
		t.Fatalf("data extracted: got %+v, want none", got)
	}
}

func TestEvaluateContentUnknownGrenade(t *testing.T) {
	f := ContentFacts{Map: "de_dust2", Grenades: []string{"Smoke Grenade", "Test Grenade"}}
	got := EvaluateContent(f, contentKeys(), supportedDust2Only, allMapsExtracted)
	want := []ContentNotice{{Kind: ContentGrenade, Name: "Test Grenade"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("unknown grenade: got %+v, want %+v", got, want)
	}
}

// Equipment that can appear on a weapon row is not a gun, and the parser's
// unnamed fallback is never content.
func TestEvaluateContentNonContentNamesSilent(t *testing.T) {
	f := ContentFacts{
		Map:  "de_dust2",
		Guns: []string{"Zeus x27", "Unknown", ""},
	}
	if got := EvaluateContent(f, contentKeys(), supportedDust2Only, allMapsExtracted); len(got) != 0 {
		t.Fatalf("non-content names: got %+v, want none", got)
	}
}

// A weapon the parser could not name keeps its raw class name (extract's
// eventWeaponName). A raw name on a shot row is a weapon, not a grenade; on a
// throw row it is a grenade; a row with no name at all is a weapon with no name.
func TestEvaluateContentParserUnnamedWeapons(t *testing.T) {
	f := ContentFacts{Map: "de_dust2", Guns: []string{"xyz_new"}}
	got := EvaluateContent(f, contentKeys(), supportedDust2Only, allMapsExtracted)
	want := []ContentNotice{{Kind: ContentWeapon, Name: "xyz_new"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("raw shot name: got %+v, want %+v", got, want)
	}
	f = ContentFacts{Map: "de_dust2", Grenades: []string{"nade_new"}}
	got = EvaluateContent(f, contentKeys(), supportedDust2Only, allMapsExtracted)
	want = []ContentNotice{{Kind: ContentGrenade, Name: "nade_new"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("raw throw name: got %+v, want %+v", got, want)
	}
	f = ContentFacts{Map: "de_dust2", Unnamed: true}
	got = EvaluateContent(f, contentKeys(), supportedDust2Only, allMapsExtracted)
	want = []ContentNotice{{Kind: ContentWeapon}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("unnamed rows: got %+v, want %+v", got, want)
	}
}

func TestIsRawWeaponName(t *testing.T) {
	for name, want := range map[string]bool{
		"xyz_new": true, "weapon_xyz": true, "ak47": true,
		"AK-47": false, "Knife": false, "Zeus x27": false, "Unknown": false, "UNKNOWN": false, "": false,
	} {
		if got := isRawWeaponName(name); got != want {
			t.Errorf("isRawWeaponName(%q) = %v, want %v", name, got, want)
		}
	}
}

// A supported map whose pack is not on disk is a data gap (Missing), not an
// unsupported map; the notice clears when the pack is read.
func TestEvaluateContentSupportedMapPackMissing(t *testing.T) {
	f := ContentFacts{Map: "de_dust2"}
	noPack := func(string) MapState { return MapAbsent }
	got := EvaluateContent(f, contentKeys(), supportedDust2Only, noPack)
	want := []ContentNotice{{Kind: ContentMap, Name: "de_dust2", Missing: true}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("pack missing: got %+v, want %+v", got, want)
	}
	if got := EvaluateContent(f, contentKeys(), supportedDust2Only, allMapsExtracted); len(got) != 0 {
		t.Fatalf("pack read: got %+v, want none", got)
	}
}

// A pack written by an OLDER extractor is stale: the notice asks for a re-read
// of the CS2 data (Stale), never for an install (unsupported) and never for a
// first extraction (Missing). The two map states never both hold.
func TestEvaluateContentStalePackAsksForAReRead(t *testing.T) {
	f := ContentFacts{Map: "de_dust2"}
	stale := func(string) MapState { return MapStale }
	got := EvaluateContent(f, contentKeys(), supportedDust2Only, stale)
	want := []ContentNotice{{Kind: ContentMap, Name: "de_dust2", Stale: true}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("stale pack: got %+v, want %+v", got, want)
	}
	if got[0].Missing {
		t.Fatal("stale pack is also Missing: the two states are exclusive")
	}
	// An unsupported map stays unsupported even so: no pack row at all means
	// the state is never consulted (EvaluateContent only asks when supported).
	unsupported := func(string) MapState { return MapStale }
	got = EvaluateContent(ContentFacts{Map: "de_new"}, contentKeys(), supportedDust2Only, unsupported)
	want = []ContentNotice{{Kind: ContentMap, Name: "de_new"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("unknown map: got %+v, want %+v", got, want)
	}
}
