package store

// The zone-metric seeds' contracts: the kind table's grenade half matches
// models' canonical weapon→kind projection (the ONE definition every layer
// shares), and each seed's derived touched set names exactly the inputs it
// reads — the match rows read the zone-event linkages, the career and map
// pools read stored values only.

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// TestZoneCountKindsMatchCanonicalUtilitySet pins zoneCountKinds: every
// weapon a grenade kind accepts normalizes to that kind's util half, the
// union of the weapon sets is exactly the canonical six spellings, and each
// grenade id is "<util>_<flavor>" with the flavor's events.kind — the same
// shape main's grenadeHeatmapKinds carries (a new grenade type fails here
// until both agree).
func TestZoneCountKindsMatchCanonicalUtilitySet(t *testing.T) {
	canonical := []string{"HE Grenade", "Flashbang", "Smoke Grenade",
		"Molotov", "Incendiary Grenade", "Decoy Grenade"}
	wantUtil := map[string]bool{}
	for _, w := range canonical {
		k := models.UtilityWeaponKind(w)
		if k == "" {
			t.Fatalf("models.UtilityWeaponKind(%q) = \"\", want the stored utility kind", w)
		}
		wantUtil[k] = true
	}
	gotUtil := map[string]bool{}
	weapons := map[string]bool{}
	for id, spec := range zoneCountKinds {
		i := strings.LastIndex(id, "_")
		if i < 0 { // the core event kinds: no weapon filter at all
			if len(spec.weapons) != 0 {
				t.Errorf("kind %q: weapons %v, want none", id, spec.weapons)
			}
			continue
		}
		util, flavor := id[:i], id[i+1:]
		wantEvent := models.EventGrenadeThrow
		switch flavor {
		case "det":
			wantEvent = models.EventGrenade
		case "thrown":
		default:
			t.Errorf("kind %q: flavor %q, want thrown|det", id, flavor)
		}
		if spec.eventKind != wantEvent {
			t.Errorf("kind %q: events.kind %q, want %q", id, spec.eventKind, wantEvent)
		}
		gotUtil[util] = true
		if len(spec.weapons) == 0 {
			t.Errorf("kind %q: no weapons", id)
			continue
		}
		for _, w := range spec.weapons {
			if k := models.UtilityWeaponKind(w); k != util {
				t.Errorf("kind %q: weapon %q normalizes to %q, want %q", id, w, k, util)
			}
			weapons[w] = true
		}
	}
	if len(gotUtil) != len(wantUtil) {
		t.Errorf("grenade kinds cover %d util kinds, want %d", len(gotUtil), len(wantUtil))
	}
	for k := range wantUtil {
		if !gotUtil[k] {
			t.Errorf("no zone kind for the %q grenades", k)
		}
	}
	for _, w := range canonical {
		if !weapons[w] {
			t.Errorf("no zone kind accepts %q", w)
		}
	}
	if len(weapons) != len(canonical) {
		t.Errorf("zone kinds accept %d weapons, want the canonical %d", len(weapons), len(canonical))
	}
}

// TestZoneSeedsTouchOnlyWhatTheyRead pins the freshness inputs: a match
// seed reads the zone-event linkages (so a match write and a zone-set write
// both mark it behind), while a career or map pool reads stored values only
// — it must not name a table the match-bound linkage refresh owns.
func TestZoneSeedsTouchOnlyWhatTheyRead(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "zone-touched.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	for _, name := range []string{"match_zone_presence", "match_zone_kills", "match_zone_kd",
		"match_zone_all_presence", "match_zone_all_kills", "match_zone_all_kd"} {
		m, err := s.GetMetricByName(name)
		if err != nil {
			t.Fatalf("GetMetricByName(%s): %v", name, err)
		}
		if !contains(m.Touched, "event_zones") {
			t.Errorf("%s touched = %v, want event_zones among its inputs", name, m.Touched)
		}
	}
	for _, name := range []string{"career_zone_kills", "career_zone_kd", "map_zone_kills", "map_zone_kd",
		"map_zone_all_kills", "map_zone_all_kd"} {
		m, err := s.GetMetricByName(name)
		if err != nil {
			t.Fatalf("GetMetricByName(%s): %v", name, err)
		}
		if len(m.Touched) != 1 || m.Touched[0] != "metric_values" {
			t.Errorf("%s touched = %v, want the stored-values pool only", name, m.Touched)
		}
	}
}
