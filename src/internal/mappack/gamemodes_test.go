package mappack

import (
	"reflect"
	"testing"
)

// gamemodesSnippet is a synthetic gamemodes.txt body with the same shape as
// the real file: a competitive template that names mapgroups, and mapgroups
// with a grouptype. No Valve text is copied.
const gamemodesSnippet = `"GameModes.txt"
{
	// a comment line
	"templates#include"
	{
		"competitive"
		{
			"mg_de_alpha"		"1"
			"mg_de_bravo"		"2"  // trailing comment
			"mg_de_charlie"		"3"
			"mg_de_delta"		"4"
			"mg_de_echo"		"5"
		}
	}
	"mapgroups"
	{
		"mg_de_alpha"
		{
			"grouptype"		"active"
			"maps"
			{
				"de_alpha"	""
			}
		}
		"mg_de_bravo"
		{
			"grouptype"		"active"
			"maps"
			{
				"de_bravo"	""
			}
		}
		"mg_de_charlie"
		{
			"grouptype"		"reserves"
			"maps"
			{
				"de_charlie"	""
			}
		}
		"mg_active"
		{
			"grouptype"		"active"
			"maps"
			{
				"de_alpha"	""
				"de_charlie"	""
			}
		}
		"mg_de_echo"
		{
			"grouptype"		"active"
			"maps"
			{
				"de_echo"	""
				"Bad Name"	""
				"lobby_mapveto"	""
			}
		}
		"mg_de_foxtrot"
		{
			"grouptype"		"active"
			"maps"
			{
				"de_foxtrot"	""
			}
		}
		"mg_lobby_mapveto"
		{
			"grouptype"		"active"
			"maps"
			{
				"lobby_mapveto"	""
			}
		}
	}
}
`

func TestParseActiveDutyPoolRule(t *testing.T) {
	got, err := parseActiveDutyPool([]byte(gamemodesSnippet))
	if err != nil {
		t.Fatal(err)
	}
	// alpha, bravo and echo are active and in the competitive template.
	// charlie is reserves, mg_active is not in the template (stale), foxtrot
	// is not in the template, "Bad Name" and lobby_mapveto fail the name check.
	want := []string{"de_alpha", "de_bravo", "de_echo"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("pool = %v, want %v", got, want)
	}
}

func TestParseActiveDutyPoolMalformedAndMissing(t *testing.T) {
	if _, err := parseActiveDutyPool([]byte(`"GameModes.txt" { "mapgroups" { "mg_x" { "maps" {`)); err == nil {
		t.Error("malformed file parsed without error")
	}
	if _, err := parseActiveDutyPool([]byte(`"Other" { }`)); err == nil {
		t.Error("file without a GameModes.txt block parsed without error")
	}
	if _, err := parseActiveDutyPool([]byte(`"GameModes.txt" { "mapgroups" { } }`)); err == nil {
		t.Error("file without a competitive template parsed without error")
	}
	if pool := poolFromVPK(nil); pool != nil {
		t.Errorf("nil install pool = %v, want nil", pool)
	}
	if pool := ActiveDutyPool(t.TempDir()); pool != nil {
		t.Errorf("empty dir pool = %v, want nil", pool)
	}
}

func TestSupportedMapsIsTenWithNoInstall(t *testing.T) {
	got := SupportedMaps(t.TempDir(), nil)
	if !reflect.DeepEqual(got, BuiltinMaps()) || len(got) != 10 {
		t.Fatalf("SupportedMaps with no install = %v, want the built-in ten", got)
	}
}

func TestSupportedMapsUnion(t *testing.T) {
	got := unionSorted(supportedMapNames(), []string{"de_zeta", "de_dust2"}, []string{"de_zeta", "de_remembered"})
	if len(got) != 12 {
		t.Fatalf("union has %d maps, want 12 (ten, one pool-only, one remembered): %v", len(got), got)
	}
	for _, m := range []string{"de_zeta", "de_remembered", "de_train"} {
		if !contains(got, m) {
			t.Errorf("union misses %s", m)
		}
	}
}

func TestRunMapSetKeepsRememberedMapsOutOfTheTen(t *testing.T) {
	set := runMapSet(nil, []string{"de_gone"})
	if !set["de_gone"] || !set["de_ancient"] || len(set) != 11 {
		t.Fatalf("run set = %v, want the ten plus the remembered map", sortedSet(set))
	}
}

func TestIsMapNameSanityLimit(t *testing.T) {
	for _, ok := range []string{"de_dust2", "cs_office", "de_a_1"} {
		if !IsMapName(ok) {
			t.Errorf("IsMapName(%q) = false", ok)
		}
	}
	for _, bad := range []string{"", "dust2", "de_", "DE_dust2", "de_../x", "mg_active", "de_dust2 "} {
		if IsMapName(bad) {
			t.Errorf("IsMapName(%q) = true", bad)
		}
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// TestRealInstallPoolOverlapsTheTen is the install-gated check: on a real CS2
// install the rule yields at least five of the built-in ten. It skips when no
// install is found.
func TestRealInstallPoolOverlapsTheTen(t *testing.T) {
	cs2Dir := FindCS2("")
	if cs2Dir == "" {
		t.Skip("no local CS2 install found")
	}
	pool := ActiveDutyPool(cs2Dir)
	t.Logf("real install active-duty pool (%d): %v", len(pool), pool)
	if len(pool) == 0 {
		t.Fatal("real install yielded an empty pool")
	}
	overlap := 0
	for _, m := range BuiltinMaps() {
		if contains(pool, m) {
			overlap++
		}
	}
	if overlap < 5 {
		t.Errorf("pool %v overlaps the built-in ten in %d maps, want at least 5", pool, overlap)
	}
}
