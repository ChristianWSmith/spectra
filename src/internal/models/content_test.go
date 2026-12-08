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

func TestEvaluateContentNormalMatchIsSilent(t *testing.T) {
	f := ContentFacts{
		Map:      "de_dust2",
		Guns:     []string{"AK-47", "USP-S", "Zeus x27"},
		Grenades: []string{"Molotov", "Smoke Grenade"},
	}
	got := EvaluateContent(f, contentKeys("weapon_ak47", "weapon_usp_silencer"), supportedDust2Only)
	if len(got) != 0 {
		t.Fatalf("normal match: got notices %+v, want none", got)
	}
}

func TestEvaluateContentUnknownMap(t *testing.T) {
	f := ContentFacts{Map: "de_new"}
	got := EvaluateContent(f, contentKeys(), supportedDust2Only)
	want := []ContentNotice{{Kind: ContentMap, Name: "de_new"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("unknown map: got %+v, want %+v", got, want)
	}
}

func TestEvaluateContentWorkshopMapReadsAsBaseName(t *testing.T) {
	f := ContentFacts{Map: "workshop/3089289/de_dust2"}
	if got := EvaluateContent(f, contentKeys(), supportedDust2Only); len(got) != 0 {
		t.Fatalf("workshop copy of a supported map: got %+v, want none", got)
	}
	f = ContentFacts{Map: "workshop/3089289/de_new"}
	got := EvaluateContent(f, contentKeys(), supportedDust2Only)
	want := []ContentNotice{{Kind: ContentMap, Name: "de_new"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("workshop unknown map: got %+v, want %+v", got, want)
	}
}

func TestEvaluateContentEmptyMapIsSilent(t *testing.T) {
	if got := EvaluateContent(ContentFacts{}, contentKeys(), supportedDust2Only); len(got) != 0 {
		t.Fatalf("no map header: got %+v, want none", got)
	}
}

func TestEvaluateContentUnknownGun(t *testing.T) {
	f := ContentFacts{Map: "de_dust2", Guns: []string{"Test Rifle"}}
	got := EvaluateContent(f, contentKeys(), supportedDust2Only)
	want := []ContentNotice{{Kind: ContentGun, Name: "Test Rifle"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("unknown gun: got %+v, want %+v", got, want)
	}
}

// A gun Spectra knows whose weapons.json key the user's data lacks is a
// Missing notice; the same match is silent once the data is extracted.
func TestEvaluateContentGunDataMissingThenExtracted(t *testing.T) {
	f := ContentFacts{Map: "de_dust2", Guns: []string{"AK-47"}}
	got := EvaluateContent(f, contentKeys(), supportedDust2Only)
	want := []ContentNotice{{Kind: ContentGun, Name: "AK-47", Missing: true}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("data missing: got %+v, want %+v", got, want)
	}
	if got := EvaluateContent(f, contentKeys("weapon_ak47"), supportedDust2Only); len(got) != 0 {
		t.Fatalf("data extracted: got %+v, want none", got)
	}
}

func TestEvaluateContentUnknownGrenade(t *testing.T) {
	f := ContentFacts{Map: "de_dust2", Grenades: []string{"Smoke Grenade", "Test Grenade"}}
	got := EvaluateContent(f, contentKeys(), supportedDust2Only)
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
	if got := EvaluateContent(f, contentKeys(), supportedDust2Only); len(got) != 0 {
		t.Fatalf("non-content names: got %+v, want none", got)
	}
}
