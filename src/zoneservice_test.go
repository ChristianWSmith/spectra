package main

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// TestZoneOriginFilter: "" is every origin, "none" is the empty set, and only canonical subsets
// (in extracted,user,plugin order, no repeats) are accepted.
func TestZoneOriginFilter(t *testing.T) {
	if got, err := zoneOriginFilter(""); err != nil || got != nil {
		t.Fatalf("all: %v, %v", got, err)
	}
	if got, err := zoneOriginFilter("none"); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("none: %v, %v", got, err)
	}
	if got, err := zoneOriginFilter("extracted,plugin"); err != nil || !reflect.DeepEqual(got, []string{"extracted", "plugin"}) {
		t.Fatalf("subset: %v, %v", got, err)
	}
	for _, bad := range []string{"plugin,extracted", "user,user", "builtin", "user,", ",user"} {
		if _, err := zoneOriginFilter(bad); err == nil {
			t.Errorf("%q accepted, want refused", bad)
		}
	}
}

// TestZoneServiceSaveRefusesMalformedHull: a user set saved through the service, as the frontend
// sends it (JSON), refuses a plane that is not four numbers (it would otherwise be zero-padded) and
// keeps a well-formed one.
func TestZoneServiceSaveRefusesMalformedHull(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	svc := &ZoneService{st: st}
	decode := func(planes string) models.ZoneSet {
		t.Helper()
		raw := `{"name":"svc","map":"de_mirage","zones":[{"name":"z","polygon":[[0,0],[10,0],[10,10],[0,10]],"planes":` + planes + `}]}`
		var set models.ZoneSet
		if err := json.Unmarshal([]byte(raw), &set); err != nil {
			t.Fatalf("decode: %v", err)
		}
		return set
	}
	_, err = svc.SaveZoneSet(decode(`[[1,0,0]]`))
	if err == nil || !strings.Contains(err.Error(), `zone "z"`) {
		t.Fatalf("short plane: err = %v, want a refusal naming zone \"z\"", err)
	}
	if _, err := svc.SaveZoneSet(decode(`[[1,0,0,10],[-1,0,0,0],[0,1,0,10],[0,-1,0,0]]`)); err != nil {
		t.Fatalf("well-formed planes refused: %v", err)
	}
}

// TestZoneServiceOverrideExtracted: an extracted set saved through the service is an override (same
// id, origin extracted, edited flag), and RestoreZoneSet returns its shipped zones.
func TestZoneServiceOverrideExtracted(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer func() { _ = st.Close() }()
	id, err := st.UpsertExtractedZoneSet("de_mirage", []models.Zone{{Name: "A", Polygon: [][2]float64{{0, 0}, {4, 0}, {4, 4}}}})
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	svc := &ZoneService{st: st}
	set, err := svc.SaveZoneSet(models.ZoneSet{ID: id, Name: "de_mirage (extracted)", Map: "de_mirage",
		Zones: []models.Zone{{Name: "B", Polygon: [][2]float64{{0, 0}, {4, 0}, {4, 4}}}}})
	if err != nil || set.ID != id || set.Origin != "extracted" || !set.Edited || set.Zones[0].Name != "B" {
		t.Fatalf("override via service = %+v, %v", set, err)
	}
	if err := svc.RestoreZoneSet(id); err != nil {
		t.Fatalf("restore: %v", err)
	}
	set, err = svc.GetZoneSet(id)
	if err != nil || set.Edited || set.Zones[0].Name != "A" {
		t.Fatalf("restored via service = %+v, %v", set, err)
	}
}
