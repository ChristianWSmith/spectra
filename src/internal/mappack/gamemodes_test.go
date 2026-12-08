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
	got, err := parseActiveDutyPoolForTest([]byte(gamemodesSnippet))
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
	if _, err := parseActiveDutyPoolForTest([]byte(`"GameModes.txt" { "mapgroups" { "mg_x" { "maps" {`)); err == nil {
		t.Error("malformed file parsed without error")
	}
	if _, err := parseActiveDutyPoolForTest([]byte(`"Other" { }`)); err == nil {
		t.Error("file without a GameModes.txt block parsed without error")
	}
	if _, err := parseActiveDutyPoolForTest([]byte(`"GameModes.txt" { "mapgroups" { } }`)); err == nil {
		t.Error("file without a competitive template parsed without error")
	}
	if pool := poolFromVPK(nil); pool != nil {
		t.Errorf("nil install pool = %v, want nil", pool)
	}
	if pool := ActiveDutyPool(t.TempDir()); pool != nil {
		t.Errorf("empty dir pool = %v, want nil", pool)
	}
}

// parseActiveDutyPoolForTest is the pool of a gamemodes.txt body: the maps of
// the competitive template's active groups (see parseCompetitiveGroups).
func parseActiveDutyPoolForTest(data []byte) ([]string, error) {
	groups, err := parseCompetitiveGroups(data)
	if err != nil {
		return nil, err
	}
	return activeDutyPool(groups), nil
}

// TestCompetitiveGroupsDropsNonDefuseMaps: a non-defuse map in the competitive
// template (a cs_ group) is never returned, in either pool.
func TestCompetitiveGroupsDropsNonDefuseMaps(t *testing.T) {
	const body = `"GameModes.txt"
{
	"templates#include"
	{
		"competitive"
		{
			"mg_de_alpha"		"1"
			"mg_cs_office"		"2"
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
		"mg_cs_office"
		{
			"grouptype"		"reserves"
			"maps"
			{
				"cs_office"	""
				"de_office"	""
			}
		}
	}
}
`
	groups, err := parseCompetitiveGroups([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	var all []string
	for _, g := range groups {
		all = append(all, g.Maps...)
	}
	if want := []string{"de_alpha", "de_office"}; !reflect.DeepEqual(sortedStrings(all), want) {
		t.Errorf("maps = %v, want %v", all, want)
	}
	if got := activeDutyPool(groups); !reflect.DeepEqual(got, []string{"de_alpha"}) {
		t.Errorf("pool = %v, want de_alpha", got)
	}
}

// TestIsMapNameIsTheDefuseRule pins the predicate table.
func TestIsMapNameIsTheDefuseRule(t *testing.T) {
	cases := map[string]bool{
		"de_dust2": true, "de_ancient_2": true, "de_": false, "de_Dust2": false,
		"cs_office": false, "cs_italy": false, "ar_shoots": false, "de-dust2": false,
		"de_dust2.vpk": false, "workshop/123/de_foo": false, "": false,
	}
	for name, want := range cases {
		if got := IsMapName(name); got != want {
			t.Errorf("IsMapName(%q) = %v, want %v", name, got, want)
		}
	}
}
