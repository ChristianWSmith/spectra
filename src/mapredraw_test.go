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
	s.setRun(newAssetRun(nil))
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
