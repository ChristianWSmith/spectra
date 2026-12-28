package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"testing"

	"github.com/adrg/xdg"
	"github.com/wailsapp/wails/v3/pkg/services/kvstore"

	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/mappack"
)

// TestRedrawMapsRefusedWhileRunGoes pins that a redraw is a run like a read: while a read is in
// progress the redraw returns the read's refusal and touches nothing.
func TestRedrawMapsRefusedWhileRunGoes(t *testing.T) {
	s := &MapPackService{kvs: kvstore.New()}
	if r, _ := s.beginRun(nil); r == nil {
		t.Fatal("a read must start on an idle service")
	}
	out := s.RedrawMaps("/fake/cs2")
	if out.Error != errRunBusy {
		t.Errorf("Error = %q, want the read's refusal", out.Error)
	}
	if s.AssetRun() == nil {
		t.Error("the refused redraw cleared the read in progress")
	}
}

// TestMapsToRedrawListsOnlyTheOtherDetail pins the list the dialog's Redraw offer reads: a map drawn at
// the chosen detail is not listed, one drawn at another is, and the maps folder is read, not written.
func TestMapsToRedrawListsOnlyTheOtherDetail(t *testing.T) {
	prevDataHome := xdg.DataHome
	xdg.DataHome = t.TempDir()
	t.Cleanup(func() { xdg.DataHome = prevDataHome })
	s := &MapPackService{kvs: kvstore.New()}
	if err := s.SetTileDetail("qhd"); err != nil {
		t.Fatal(err)
	}
	writeTileIndex(t, filepath.Join(data.MapsDir(), "de_same"), mappack.TileDetailUpp("qhd"))
	writeTileIndex(t, filepath.Join(data.MapsDir(), "de_other"), mappack.TileDetailUpp("fhd"))
	if got := s.MapsToRedraw(); !reflect.DeepEqual(got, []string{"de_other"}) {
		t.Errorf("MapsToRedraw = %v, want [de_other]", got)
	}
}

// TestMapsToRedrawSwitchesKinds pins the kinds both ways: the game's radar tiles are listed for a drawn
// detail and a drawn map for the radar detail, and a radar map at the radar detail is not listed.
func TestMapsToRedrawSwitchesKinds(t *testing.T) {
	prevDataHome := xdg.DataHome
	xdg.DataHome = t.TempDir()
	t.Cleanup(func() { xdg.DataHome = prevDataHome })
	s := &MapPackService{kvs: kvstore.New()}
	writeTileIndex(t, filepath.Join(data.MapsDir(), "de_drawn"), mappack.TileDetailUpp("fhd"))
	writeRadarIndex(t, filepath.Join(data.MapsDir(), "de_radar"), 0.875)
	if err := s.SetTileDetail("radar"); err != nil {
		t.Fatal(err)
	}
	if got := s.MapsToRedraw(); !reflect.DeepEqual(got, []string{"de_drawn"}) {
		t.Errorf("radar detail: MapsToRedraw = %v, want [de_drawn]", got)
	}
	if err := s.SetTileDetail("fhd"); err != nil {
		t.Fatal(err)
	}
	if got := s.MapsToRedraw(); !reflect.DeepEqual(got, []string{"de_radar"}) {
		t.Errorf("fhd detail: MapsToRedraw = %v, want [de_radar]", got)
	}
	if note := s.TileDetailNote("de_radar", "uhd8k"); note != "" {
		t.Errorf("a radar map gets the note %q", note)
	}
}

// writeRadarIndex makes a map folder with one section of the game's radar tiles at upp.
func writeRadarIndex(t *testing.T, mapDir string, upp float64) {
	t.Helper()
	sec := filepath.Join(mapDir, "tiles", "default")
	if err := os.MkdirAll(sec, 0o755); err != nil {
		t.Fatal(err)
	}
	raw := []byte(`{"tile":512,"upp":` + strconv.FormatFloat(upp, 'f', -1, 64) + `,"width":8192,"height":8192,"levels":1,"have":[[]],"source":"radar"}`)
	if err := os.WriteFile(filepath.Join(sec, "index.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
}

// writeTileIndex makes a map folder with one section whose index names upp.
func writeTileIndex(t *testing.T, mapDir string, upp float64) {
	t.Helper()
	sec := filepath.Join(mapDir, "tiles", "default")
	if err := os.MkdirAll(sec, 0o755); err != nil {
		t.Fatal(err)
	}
	raw := []byte(`{"tile":256,"upp":` + strconv.FormatFloat(upp, 'f', -1, 64) + `,"width":1,"height":1,"levels":1,"have":[]}`)
	if err := os.WriteFile(filepath.Join(sec, "index.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestRepairTileSwapsAtStart pins the start-up repair: a map whose swap a crash cut (tiles.old with no
// tiles) gets its old tiles back before the completeness check. The lock's part is pinned in mappack.
func TestRepairTileSwapsAtStart(t *testing.T) {
	maps := t.TempDir()
	crashed := filepath.Join(maps, "de_dust2")
	writeTileIndex(t, crashed, 1.40)
	if err := os.Rename(filepath.Join(crashed, "tiles"), filepath.Join(crashed, "tiles.old")); err != nil {
		t.Fatal(err)
	}
	repairTileSwaps(maps, t.TempDir())
	if !mappack.TileDetailDiffers(crashed, 0.35) {
		t.Error("the crashed map's old tiles did not come back at start")
	}
	if _, err := os.Stat(filepath.Join(crashed, "tiles.old")); err == nil {
		t.Error("tiles.old left behind after the repair")
	}
}

// TestTileDetailNoteFollowsTheLoadedTiles pins the export note's input: a map whose tiles are at qhd
// names qhd for a finer export (uhd8k) and nothing for an equal, coarser or SD one, and a map with no
// tiles names nothing.
func TestTileDetailNoteFollowsTheLoadedTiles(t *testing.T) {
	prevDataHome := xdg.DataHome
	xdg.DataHome = t.TempDir()
	t.Cleanup(func() { xdg.DataHome = prevDataHome })
	s := &MapPackService{kvs: kvstore.New()}
	writeTileIndex(t, filepath.Join(data.MapsDir(), "de_qhd"), mappack.TileDetailUpp("qhd"))
	if got := s.TileDetailNote("de_qhd", "uhd8k"); got != "qhd" {
		t.Errorf("finer export note = %q, want qhd", got)
	}
	if got := s.TileDetailNote("de_qhd", "qhd"); got != "" {
		t.Errorf("equal export note = %q, want none", got)
	}
	if got := s.TileDetailNote("de_qhd", "sd"); got != "" {
		t.Errorf("sd export note = %q, want none", got)
	}
	if got := s.TileDetailNote("de_none", "uhd8k"); got != "" {
		t.Errorf("a map with no tiles names %q", got)
	}
}

// TestRedrawMapsRefusedWhileAnExportRuns pins the exclusion with a video export: a redraw started while
// an export window is open is refused with the export's reason and touches no run.
func TestRedrawMapsRefusedWhileAnExportRuns(t *testing.T) {
	s := &MapPackService{kvs: kvstore.New(), exportBusy: func() bool { return true }}
	out := s.RedrawMaps("/fake/cs2")
	if out.Error != errExportBusy {
		t.Errorf("Error = %q, want the export's refusal", out.Error)
	}
	if s.AssetRun() != nil {
		t.Error("the refused redraw left a run behind")
	}
}

// TestRedrawFailureNamesTheMaps pins the outcome text: the maps by name, then that the old tiles stay.
func TestRedrawFailureNamesTheMaps(t *testing.T) {
	got := redrawFailureText([]string{"de_dust2", "de_nuke"})
	want := "The tiles of de_dust2, de_nuke could not be redrawn. Their old tiles stay."
	if got != want {
		t.Errorf("text = %q", got)
	}
}
