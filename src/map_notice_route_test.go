package main

import (
	"reflect"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// TestMapNoticeRouteEqualsEvaluateContent pins the map-content notice the asset
// route serves (/api/mappack/<map>/notice.json) to models.EvaluateContent for
// the three map states: unsupported (no pack, the CS2 install offers nothing),
// missing (the install offers the map, no pack extracted) and extracted (the
// pack is on disk, so there is no notice).
func TestMapNoticeRouteEqualsEvaluateContent(t *testing.T) {
	const name = "de_dust2"
	states := []struct {
		label            string
		extracted, offer bool
		want             *models.ContentNotice
	}{
		{"unsupported", false, false, &models.ContentNotice{Kind: models.ContentMap, Name: name}},
		{"missing", false, true, &models.ContentNotice{Kind: models.ContentMap, Name: name, Missing: true}},
		{"extracted", true, false, nil},
	}
	for _, st := range states {
		extracted := func(string) bool { return st.extracted }
		offered := func(string) bool { return st.offer }
		got := mapNoticeFor(name, extracted, offered)
		var want *models.ContentNotice
		for _, n := range models.EvaluateContent(models.ContentFacts{Map: name}, func(string) bool { return false },
			func(n string) bool { return extracted(n) || offered(n) }, extracted) {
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
