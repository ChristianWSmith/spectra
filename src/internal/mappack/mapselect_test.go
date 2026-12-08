package mappack

import (
	"reflect"
	"testing"
)

func TestCompetitiveGroupsListsTemplateGroupsOnly(t *testing.T) {
	groups, err := parseCompetitiveGroups([]byte(gamemodesSnippet))
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]MapGroup{}
	for _, g := range groups {
		byName[g.Name] = g
	}
	if _, ok := byName["mg_active"]; ok {
		t.Error("mg_active is not in the competitive template but was returned")
	}
	if g := byName["mg_de_charlie"]; g.GroupType != "reserves" || !reflect.DeepEqual(g.Maps, []string{"de_charlie"}) {
		t.Errorf("mg_de_charlie = %+v, want reserves with de_charlie", g)
	}
	if g := byName["mg_de_alpha"]; g.GroupType != "active" {
		t.Errorf("mg_de_alpha grouptype = %q, want active", g.GroupType)
	}
	if got := activeDutyPool(groups); !reflect.DeepEqual(got, []string{"de_alpha", "de_bravo", "de_echo"}) {
		t.Errorf("active-duty pool = %v, want alpha, bravo, echo", got)
	}
}

func TestSelectMapsIsPoolPlusExtractedPlusOnMinusOff(t *testing.T) {
	got := SelectMaps([]string{"de_a", "de_b"}, []string{"de_c"}, []string{"de_d"}, []string{"de_a"})
	if want := []string{"de_b", "de_c", "de_d"}; !reflect.DeepEqual(got, want) {
		t.Errorf("selection = %v, want %v", got, want)
	}
}

func TestSelectMapsWithoutPoolIsExtractedPlusOn(t *testing.T) {
	got := SelectMaps(nil, []string{"de_c"}, []string{"cs_office"}, nil)
	if want := []string{"cs_office", "de_c"}; !reflect.DeepEqual(got, want) {
		t.Errorf("selection = %v, want %v", got, want)
	}
}

func TestNewPoolMapIsOnUnlessTurnedOff(t *testing.T) {
	// A map that enters the pool on a later read is on by default; a delta
	// the user made before still holds.
	if got := SelectMaps([]string{"de_new"}, nil, nil, nil); !contains(got, "de_new") {
		t.Errorf("new pool map not selected: %v", got)
	}
	if got := SelectMaps([]string{"de_new"}, nil, nil, []string{"de_new"}); contains(got, "de_new") {
		t.Errorf("turned-off pool map still selected: %v", got)
	}
}

func TestToggleMapDeltaKeepsOnlyDifferences(t *testing.T) {
	// Default on (in the pool): turning it off records an off delta.
	on, off := ToggleMapDelta(nil, nil, true, "de_a", false)
	if len(on) != 0 || !reflect.DeepEqual(off, []string{"de_a"}) {
		t.Fatalf("off on a default-on map: on=%v off=%v", on, off)
	}
	// Turning it back on clears the delta: back to default.
	on, off = ToggleMapDelta(on, off, true, "de_a", true)
	if len(on) != 0 || len(off) != 0 {
		t.Fatalf("back to default: on=%v off=%v, want none", on, off)
	}
	// Default off (not in the pool): turning it on records an on delta.
	on, off = ToggleMapDelta(nil, nil, false, "cs_office", true)
	if !reflect.DeepEqual(on, []string{"cs_office"}) || len(off) != 0 {
		t.Fatalf("on a default-off map: on=%v off=%v", on, off)
	}
	// Turning on then off again removes the delta.
	on, off = ToggleMapDelta(on, off, false, "cs_office", false)
	if len(on) != 0 || len(off) != 0 {
		t.Fatalf("back to default off: on=%v off=%v, want none", on, off)
	}
}

func TestToggleMapDeltaOnClearsOff(t *testing.T) {
	on, off := ToggleMapDelta(nil, []string{"de_a"}, true, "de_a", true)
	if len(on) != 0 || len(off) != 0 {
		t.Fatalf("on over an off delta: on=%v off=%v, want none", on, off)
	}
}

func TestProbeWithoutInstallOffersNothingUnchecked(t *testing.T) {
	probe := ProbeMaps(t.TempDir(), []string{"de_dust2", "not a map"})
	if probe.Err == "" || probe.Pool != nil {
		t.Fatalf("probe of an empty dir: err=%q pool=%v, want an error and no pool", probe.Err, probe.Pool)
	}
	if len(probe.Offered) != 1 || probe.Offered[0].Name != "de_dust2" || probe.Offered[0].Offered {
		t.Fatalf("offered = %+v, want de_dust2 not offered", probe.Offered)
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

// TestRealInstallProbe is install-gated: on a real CS2 install the probe reads
// the pool and offers every pool map that has its VPK and overview. It skips
// when no install is found.
func TestRealInstallProbe(t *testing.T) {
	cs2Dir := FindCS2("")
	if cs2Dir == "" {
		t.Skip("no local CS2 install found")
	}
	probe := ProbeMaps(cs2Dir, nil)
	if probe.Err != "" || len(probe.Pool) == 0 {
		t.Fatalf("probe: err=%q pool=%v", probe.Err, probe.Pool)
	}
	for _, o := range probe.Offered {
		t.Logf("offer %s active=%v group=%s/%s offered=%v", o.Name, o.ActiveDuty, o.Group, o.GroupType, o.Offered)
	}
	for _, m := range probe.Pool {
		if !contains(probe.Pool, m) || !IsMapName(m) {
			t.Errorf("pool map %q is not a map name", m)
		}
	}
}
