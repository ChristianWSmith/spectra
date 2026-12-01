package mappack

import (
	"testing"
)

func TestDisplayPlaceName(t *testing.T) {
	names := map[string]string{"LongDoors": "Long Doors", "TopofMid": "Top of Mid"}
	if got := DisplayPlaceName("LongDoors", names); got != "Long Doors" {
		t.Errorf("mapped name = %q, want %q", got, "Long Doors")
	}
	if got := DisplayPlaceName("BDoors", names); got != "BDoors" {
		t.Errorf("unmapped name = %q, want raw %q", got, "BDoors")
	}
	if got := DisplayPlaceName("LongDoors", nil); got != "LongDoors" {
		t.Errorf("nil map = %q, want raw", got)
	}
}

func TestParseLocalisationTokens(t *testing.T) {
	data := []byte("\xef\xbb\xbf// localisation sample\n" +
		`"lang"
{
	"Language" "english"
	"Tokens"
	{
		"LongDoors" "Long Doors"	// zone
		"BombsiteA" "Bombsite A"
		"TopofMid" "Top of Mid"
	}
}
`)
	names, err := parseLocalisationTokens(data)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"LongDoors": "Long Doors",
		"BombsiteA": "Bombsite A",
		"TopofMid":  "Top of Mid",
	}
	for k, v := range want {
		if names[k] != v {
			t.Errorf("names[%q] = %q, want %q", k, names[k], v)
		}
	}
	if _, err := parseLocalisationTokens([]byte(`"lang" { "Language" "english" }`)); err == nil {
		t.Error("missing Tokens block: want error")
	}
}

func TestPlaceNamesSynthetic(t *testing.T) {
	csgo := t.TempDir()
	buildVPK(t, csgo, map[string][]byte{
		"resource/csgo_english.txt": []byte(`"lang" { "Tokens" { "LongDoors" "Long Doors" } }`),
	})
	names, err := PlaceNames(csgo)
	if err != nil {
		t.Fatal(err)
	}
	if got := DisplayPlaceName("LongDoors", names); got != "Long Doors" {
		t.Errorf("LongDoors = %q, want %q", got, "Long Doors")
	}
}

// TestEntityPlacesRealInstall decodes env_cs_place zones from a real CS2
// install. Skipped when CS2 isn't installed; nothing from the install is
// written into the repo.
func TestEntityPlacesRealInstall(t *testing.T) {
	cs2Dir := FindCS2("")
	if cs2Dir == "" {
		t.Skip("no local CS2 install found")
	}
	places, err := EntityPlaces(cs2Dir, "de_mirage")
	if err != nil {
		t.Fatalf("EntityPlaces: %v", err)
	}
	if len(places) != 23 {
		t.Errorf("de_mirage places = %d, want 23", len(places))
	}
	names, err := PlaceNames(cs2Dir)
	if err != nil {
		t.Fatalf("PlaceNames: %v", err)
	}
	for _, p := range places {
		if DisplayPlaceName(p.PlaceName, names) == "" {
			t.Errorf("empty display name for %q", p.PlaceName)
		}
	}
}

// TestEntityPlacesReadsEveryLumpWithPlaces pins that places are collected from
// every entity lump that holds them, not only the first sorted lump: the first
// lump has no env_cs_place, the second has two, and both must come back. A
// place that an earlier lump already defines (same place_name and origin) is
// not repeated.
func TestEntityPlacesReadsEveryLumpWithPlaces(t *testing.T) {
	ent := func(class, name string, origin []any) map[string]any {
		vals := map[string]any{"classname": class}
		if name != "" {
			vals["place_name"] = name
		}
		if origin != nil {
			vals["origin"] = origin
		}
		return vals
	}
	first := []map[string]any{
		ent("info_player_terrorist", "", []any{0.0, 0.0, 0.0}),
		ent("func_brush", "", nil),
	}
	second := []map[string]any{
		ent("env_cs_place", "BombsiteA", []any{100.0, 200.0, 0.0}),
		ent("env_cs_place", "TopofMid", []any{-50.0, 10.0, 5.0}),
		ent("env_cs_place", "NoOrigin", nil),
	}
	got := placesFromLumps([][]map[string]any{first, second})
	if len(got) != 2 {
		t.Fatalf("places = %d, want 2: %+v", len(got), got)
	}
	if got[0].PlaceName != "BombsiteA" || got[0].Origin != [3]float64{100, 200, 0} {
		t.Errorf("place 0 = %+v, want BombsiteA at 100,200,0", got[0])
	}
	if got[1].PlaceName != "TopofMid" || got[1].Origin != [3]float64{-50, 10, 5} {
		t.Errorf("place 1 = %+v, want TopofMid at -50,10,5", got[1])
	}

	// The same place defined by two lumps is kept once; a same-name place at
	// another origin is a different zone and is kept.
	dup := []map[string]any{
		ent("env_cs_place", "BombsiteA", []any{100.0, 200.0, 0.0}),
		ent("env_cs_place", "BombsiteA", []any{7.0, 8.0, 9.0}),
	}
	got = placesFromLumps([][]map[string]any{second, dup})
	if len(got) != 3 {
		t.Fatalf("with cross-lump duplicate: places = %d, want 3: %+v", len(got), got)
	}
}

// TestEntityPlacesRealInstallVertigo pins de_vertigo's 50 zones, which live in
// default_ents.vents_c rather than the first sorted entity lump. Skipped
// without a CS2 install.
func TestEntityPlacesRealInstallVertigo(t *testing.T) {
	cs2Dir := FindCS2("")
	if cs2Dir == "" {
		t.Skip("no local CS2 install found")
	}
	places, err := EntityPlaces(cs2Dir, "de_vertigo")
	if err != nil {
		t.Fatalf("EntityPlaces: %v", err)
	}
	if len(places) != 50 {
		t.Errorf("de_vertigo places = %d, want 50", len(places))
	}
	names, err := PlaceNames(cs2Dir)
	if err != nil {
		t.Fatalf("PlaceNames: %v", err)
	}
	for _, p := range places {
		if DisplayPlaceName(p.PlaceName, names) == "" {
			t.Errorf("empty display name for %q", p.PlaceName)
		}
	}
}
