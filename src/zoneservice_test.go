package main

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
	"github.com/ChristianWSmith/spectra/internal/store/storetest"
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

// TestZoneSetWritesAnnounceTheChange pins THE spectra:zone-sets-changed announcement every
// zone-set writer shares (the service wrappers here, the extraction run in mappackservice.go and
// the plugin ops in platformservice.go): the wire name services.js and activezones.svelte.js listen for,
// exactly one emission per successful write and none for a refused one, the write already
// COMMITTED when the callback runs (a listener re-reads, so it must never observe the pre-write
// state), and a service built without the emit seam — the handle-less package tests — never
// panics.
func TestZoneSetWritesAnnounceTheChange(t *testing.T) {
	if eventZoneSetsChanged != "spectra:zone-sets-changed" {
		t.Fatalf("event name = %q, want the name lib/services.js listens for", eventZoneSetsChanged)
	}
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer func() { _ = st.Close() }()

	// Each announcement records what it could already read back from the store: the
	// post-commit proof.
	var names []string
	var committedAt [][]string
	emit := func(name string, payload any) {
		names = append(names, name)
		if _, ok := payload.(ZoneSetsChangedEvent); !ok {
			t.Errorf("payload = %T, want ZoneSetsChangedEvent", payload)
		}
		sums, err := st.ListZoneSetSummaries("", nil)
		if err != nil {
			t.Errorf("read back inside the announcement: %v", err)
			return
		}
		got := make([]string, 0, len(sums))
		for _, s := range sums {
			got = append(got, s.Name)
		}
		committedAt = append(committedAt, got)
	}
	svc := &ZoneService{st: st, emit: emit}
	triangle := []models.Zone{{Name: "z", Polygon: [][2]float64{{0, 0}, {4, 0}, {4, 4}}}}

	mine, err := svc.SaveZoneSet(models.ZoneSet{Name: "mine", Map: "de_nuke", Zones: triangle})
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	if len(names) != 1 || names[0] != eventZoneSetsChanged {
		t.Fatalf("after save: announcements = %v, want one %q", names, eventZoneSetsChanged)
	}
	if !slices.Contains(committedAt[0], "mine") {
		t.Errorf("the first announcement reads %v, want the set it announced already committed", committedAt[0])
	}

	// A refused write commits nothing and announces nothing.
	if err := svc.DeleteZoneSet(999999); err == nil {
		t.Fatal("DeleteZoneSet(missing) = nil, want an error")
	}
	if len(names) != 1 {
		t.Fatalf("a refused write announced: %v", names)
	}

	// The remaining five wrappers, one announcement each, in order.
	copySet, err := svc.CopyZoneSet(mine.ID, "mine copy")
	if err != nil {
		t.Fatalf("copy: %v", err)
	}
	extID, err := storetest.UpsertExtractedZoneSet(t, st, "de_vertigo", triangle)
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if len(names) != 2 {
		t.Fatalf("a direct store write must not announce through the service: %v", names)
	}
	if _, err := svc.SaveZoneSet(models.ZoneSet{ID: extID, Name: "de_vertigo", Map: "de_vertigo", Zones: triangle}); err != nil {
		t.Fatalf("override: %v", err)
	}
	if err := svc.RestoreZoneSet(extID); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if err := svc.SetActiveZoneSet("de_nuke", mine.ID); err != nil {
		t.Fatalf("set active: %v", err)
	}
	if err := svc.ClearActiveZoneSet("de_nuke"); err != nil {
		t.Fatalf("clear active: %v", err)
	}
	if err := svc.DeleteZoneSet(copySet.ID); err != nil {
		t.Fatalf("delete copy: %v", err)
	}

	if len(names) != 7 {
		t.Fatalf("announcements = %d (%v), want one per successful write of the six wrappers", len(names), names)
	}
	for i, name := range names {
		if name != eventZoneSetsChanged {
			t.Errorf("announcement %d = %q, want %q", i, name, eventZoneSetsChanged)
		}
	}
	if !slices.Contains(committedAt[1], "mine copy") {
		t.Errorf("the copy's announcement reads %v, want the copy already committed", committedAt[1])
	}
	if slices.Contains(committedAt[6], "mine copy") {
		t.Errorf("the delete's announcement reads %v, want the copy already gone", committedAt[6])
	}

	// A handle-less service (no emit seam — how the package tests build it) writes
	// without ever emitting, and never panics.
	plain := &ZoneService{st: st}
	if _, err := plain.SaveZoneSet(models.ZoneSet{Name: "plain", Map: "de_dust2", Zones: triangle}); err != nil {
		t.Fatalf("handle-less save: %v", err)
	}
	if len(names) != 7 {
		t.Errorf("a handle-less service announced: %v", names)
	}
	if emit := appEmit(nil); emit != nil {
		t.Error("appEmit(nil) = non-nil, want nil (a handle-less service never emits)")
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
	id, err := storetest.UpsertExtractedZoneSet(t, st, "de_mirage", []models.Zone{{Name: "A", Polygon: [][2]float64{{0, 0}, {4, 0}, {4, 4}}}})
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	svc := &ZoneService{st: st}
	set, err := svc.SaveZoneSet(models.ZoneSet{ID: id, Name: "de_mirage", Map: "de_mirage",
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
