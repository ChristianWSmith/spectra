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
