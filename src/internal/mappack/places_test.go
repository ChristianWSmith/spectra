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
