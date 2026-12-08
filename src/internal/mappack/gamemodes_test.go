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
