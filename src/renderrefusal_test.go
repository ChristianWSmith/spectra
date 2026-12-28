package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/services/kvstore"

	"github.com/ChristianWSmith/spectra/internal/data"
)

// writeRadarSourceUpp makes a map's radar set in its pack folder with the radar's own detail on record
// (the index a read writes since the detail was stored); sourceUpp 0 writes an index without the field.
func writeRadarSourceUpp(t *testing.T, mapName string, sourceUpp float64) {
	t.Helper()
	sec := filepath.Join(data.MapsDir(), mapName, "tiles", "default")
	if err := os.MkdirAll(sec, 0o755); err != nil {
		t.Fatal(err)
	}
	idx := `{"tile":512,"upp":1,"width":1,"height":1,"levels":1,"have":[],"source":"radar"`
	if sourceUpp > 0 {
		idx += `,"sourceUpp":` + strconv.FormatFloat(sourceUpp, 'f', -1, 64)
	}
	if err := os.WriteFile(filepath.Join(sec, "index.json"), []byte(idx+"}"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestRenderRefusalIsOneRuleForTheAppAndTheCLI pins the refusal of a render no finer than its radar: the
// shared check names the maps it refuses, allows the ones finer than their radar, allows a map with no
// radar detail on record, and ExtractedMaps hands the radar detail to the page.
func TestRenderRefusalIsOneRuleForTheAppAndTheCLI(t *testing.T) {
	useTestDataHome(t)
	extractMap(t, "de_fine")
	extractMap(t, "de_coarse")
	extractMap(t, "de_legacy")
	writeRadarSourceUpp(t, "de_fine", 4.0)
	writeRadarSourceUpp(t, "de_coarse", 2.0)
	writeRadarSourceUpp(t, "de_legacy", 0)
	if msg := renderRefusal("sd", []string{"de_fine", "de_legacy"}); msg != "" {
		t.Errorf("sd refused on maps finer than their radar: %q", msg)
	}
	msg := renderRefusal("hd", []string{"de_fine", "de_coarse", "de_legacy"})
	if !strings.Contains(msg, "de_coarse") || strings.Contains(msg, "de_fine") || strings.Contains(msg, "de_legacy") {
		t.Errorf("hd refusal names the wrong maps: %q", msg)
	}
	if renderRefusal("fhd", []string{"de_coarse"}) != "" {
		t.Error("fhd refused on a radar of 2.0 game units per px")
	}
	s := &MapPackService{kvs: kvstore.New()}
	want := []ExtractedMap{{Name: "de_coarse", SourceUpp: 2.0}, {Name: "de_fine", SourceUpp: 4.0}, {Name: "de_legacy"}}
	if got := s.ExtractedMaps(); !reflect.DeepEqual(got, want) {
		t.Errorf("ExtractedMaps = %+v, want %+v", got, want)
	}
}
