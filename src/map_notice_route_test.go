package main

import (
	"reflect"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// TestMapNoticeRouteEqualsEvaluateContent pins the map-content notice the asset
// route serves (/api/mappack/<map>/notice.json) to models.EvaluateContent for
// the four map states: unsupported (no pack, the CS2 install offers nothing),
// missing (the install offers the map, no pack extracted), stale (a pack
// written by an OLDER extractor version) and extracted (the pack is current,
// so there is no notice).
func TestMapNoticeRouteEqualsEvaluateContent(t *testing.T) {
	const name = "de_dust2"
	states := []struct {
		label string
		state models.MapState
		offer bool
		want  *models.ContentNotice
	}{
		{"unsupported", models.MapAbsent, false, &models.ContentNotice{Kind: models.ContentMap, Name: name}},
		{"missing", models.MapAbsent, true, &models.ContentNotice{Kind: models.ContentMap, Name: name, Missing: true}},
		{"stale", models.MapStale, false, &models.ContentNotice{Kind: models.ContentMap, Name: name, Stale: true}},
		{"extracted", models.MapFresh, false, nil},
	}
	for _, st := range states {
		present := func(string) bool { return st.state != models.MapAbsent }
		state := func(string) models.MapState { return st.state }
		offered := func(string) bool { return st.offer }
		got := mapNoticeFor(name, present, state, offered)
		var want *models.ContentNotice
		for _, n := range models.EvaluateContent(models.ContentFacts{Map: name}, func(string) bool { return false },
			func(n string) bool { return present(n) || offered(n) }, state) {
			if n.Kind == models.ContentMap {
				notice := n
				want = &notice
			}
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: route notice %+v, EvaluateContent %+v", st.label, got, want)
		}
		if !reflect.DeepEqual(got, st.want) {
			t.Errorf("%s: notice %+v, want %+v", st.label, got, st.want)
		}
	}
}
