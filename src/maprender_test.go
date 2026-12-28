package main

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime/debug"
	"strconv"
	"strings"
	"testing"

	"github.com/adrg/xdg"
	"github.com/wailsapp/wails/v3/pkg/services/kvstore"

	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/mappack"
)

// useTestDataHome points the data dir at a fresh folder for the test.
func useTestDataHome(t *testing.T) {
	t.Helper()
	prev := xdg.DataHome
	xdg.DataHome = t.TempDir()
	t.Cleanup(func() { xdg.DataHome = prev })
}

// extractMap makes a map the user has read: a file in its pack folder.
func extractMap(t *testing.T, name string) {
	t.Helper()
	dir := filepath.Join(data.MapsDir(), name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "meta.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// writeRenderTiles makes a complete render of a map at upp: one section with its index.json and a tile
// whose content names the source.
func writeRenderTiles(t *testing.T, mapName string, upp float64, content string) {
	t.Helper()
	writeSection(t, filepath.Join(data.MapRendersDir(), mapName), upp, content)
}

// writeRadarTiles makes the radar tiles of a map in its pack folder: one section with its index.json and a
// tile whose content names the source.
func writeRadarTiles(t *testing.T, mapName, content string) {
	t.Helper()
	writeSection(t, filepath.Join(data.MapsDir(), mapName, "tiles"), 0, content)
}

// writeSection writes one section "default" under root: its index names upp (0 for the radar tiles).
func writeSection(t *testing.T, root string, upp float64, content string) {
	t.Helper()
	sec := filepath.Join(root, "default")
	if err := os.MkdirAll(filepath.Join(sec, "0"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sec, "0", "0_0.webp"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	idx := `{"tile":512,"upp":` + strconv.FormatFloat(upp, 'f', -1, 64) + `,"width":1,"height":1,"levels":1,"have":[]}`
	if err := os.WriteFile(filepath.Join(sec, "index.json"), []byte(idx), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestRenderMapsRefusedWhileRunGoes pins that a render is a run like a read: while a read is in progress
// the render returns the read's refusal and touches nothing.
func TestRenderMapsRefusedWhileRunGoes(t *testing.T) {
	useTestDataHome(t)
	extractMap(t, "de_a")
	s := &MapPackService{kvs: kvstore.New()}
	if r, _ := s.beginRun(nil); r == nil {
		t.Fatal("a read must start on an idle service")
	}
	out := s.RenderMaps("/fake/cs2", []string{"de_a"})
	if out.Error != errRunBusy {
		t.Errorf("Error = %q, want the read's refusal", out.Error)
	}
	if s.AssetRun() == nil {
		t.Error("the refused render cleared the read in progress")
	}
}

// TestRenderMapsRefusedWhileAnExportRuns pins the exclusion with a video export: a render started while an
// export window is open is refused with the export's reason and leaves no run behind.
func TestRenderMapsRefusedWhileAnExportRuns(t *testing.T) {
	useTestDataHome(t)
	extractMap(t, "de_a")
	s := &MapPackService{kvs: kvstore.New(), exportBusy: func() bool { return true }}
	out := s.RenderMaps("/fake/cs2", []string{"de_a"})
	if out.Error != errExportBusy {
		t.Errorf("Error = %q, want the export's refusal", out.Error)
	}
	if s.AssetRun() != nil {
		t.Error("the refused render left a run behind")
	}
}

// TestRenderMapsRefusesBeforeAnythingStarts pins the validation: a name that is not a map name, or a map
// the user has not read, refuses the whole call and starts no run.
func TestRenderMapsRefusesBeforeAnythingStarts(t *testing.T) {
	useTestDataHome(t)
	extractMap(t, "de_a")
	s := &MapPackService{kvs: kvstore.New()}
	for _, names := range [][]string{{"de_a", "de_nope"}, {"../escape"}, {}} {
		out := s.RenderMaps("/fake/cs2", names)
		if out.Error == "" {
			t.Errorf("RenderMaps(%v) was accepted", names)
		}
		if s.AssetRun() != nil {
			t.Errorf("RenderMaps(%v) started a run", names)
		}
	}
}

// TestExtractedMapsListsTheRenders pins the list the dialog shows: every extracted map, sorted, with the
// resolution key of its complete render or none.
func TestExtractedMapsListsTheRenders(t *testing.T) {
	useTestDataHome(t)
	extractMap(t, "de_b")
	extractMap(t, "de_a")
	writeRenderTiles(t, "de_a", mappack.TileDetailUpp("uhd4k"), "r")
	s := &MapPackService{kvs: kvstore.New()}
	want := []ExtractedMap{{Name: "de_a", Render: "uhd4k"}, {Name: "de_b", Render: ""}}
	if got := s.ExtractedMaps(); !reflect.DeepEqual(got, want) {
		t.Errorf("ExtractedMaps = %+v, want %+v", got, want)
	}
}

// TestHighResRadarDefaultsOnAndStores pins the setting "use high-res radar when available": unset is on,
// and a stored value is read back.
func TestHighResRadarDefaultsOnAndStores(t *testing.T) {
	s := &MapPackService{kvs: kvstore.New()}
	if !s.HighResRadar() {
		t.Fatal("unset reads as off")
	}
	if err := s.SetHighResRadar(false); err != nil {
		t.Fatal(err)
	}
	if s.HighResRadar() {
		t.Fatal("a stored off reads as on")
	}
}

// TestTileDetailIsTheRenderResolution pins the resolution of the next render: radar, unset and unknown
// read as fhd, and a key is kept.
func TestTileDetailIsTheRenderResolution(t *testing.T) {
	s := &MapPackService{kvs: kvstore.New()}
	if got := s.TileDetail(); got != "fhd" {
		t.Errorf("unset = %q, want fhd", got)
	}
	if err := s.SetTileDetail("radar"); err != nil {
		t.Fatal(err)
	}
	if got := s.TileDetail(); got != "fhd" {
		t.Errorf("stored radar = %q, want fhd", got)
	}
	if err := s.SetTileDetail("qhd"); err != nil {
		t.Fatal(err)
	}
	if got := s.TileDetail(); got != "qhd" {
		t.Errorf("stored qhd = %q", got)
	}
}

// TestTileDetailNoteFollowsTheRender pins the export note: a render finer than the export is named, and
// nothing is named for an equal or coarser export, a map with no render, or with the setting off.
func TestTileDetailNoteFollowsTheRender(t *testing.T) {
	useTestDataHome(t)
	s := &MapPackService{kvs: kvstore.New()}
	writeRenderTiles(t, "de_qhd", mappack.TileDetailUpp("qhd"), "r")
	if got := s.TileDetailNote("de_qhd", "uhd4k"); got != "qhd" {
		t.Errorf("finer export note = %q, want qhd", got)
	}
	if got := s.TileDetailNote("de_qhd", "qhd"); got != "" {
		t.Errorf("equal export note = %q, want none", got)
	}
	if got := s.TileDetailNote("de_qhd", "sd"); got != "" {
		t.Errorf("sd export note = %q, want none", got)
	}
	if got := s.TileDetailNote("de_none", "uhd4k"); got != "" {
		t.Errorf("a map with no render names %q", got)
	}
	if err := s.SetHighResRadar(false); err != nil {
		t.Fatal(err)
	}
	if got := s.TileDetailNote("de_qhd", "uhd4k"); got != "" {
		t.Errorf("setting off names %q", got)
	}
}

// TestMapTileServesOneSourcePerMap pins the serving choice: with the setting on and a render there, the
// tile URL reads the render; with it off, or with no render, it reads the radar tiles. A map is never served
// from both in one request, and the URLs do not change.
func TestMapTileServesOneSourcePerMap(t *testing.T) {
	useTestDataHome(t)
	extractMap(t, "de_a")
	writeRadarTiles(t, "de_a", "radar")
	writeRenderTiles(t, "de_a", mappack.TileDetailUpp("fhd"), "render")
	s := &MapPackService{kvs: kvstore.New()}
	prev := mapPackSvcRef.Load()
	mapPackSvcRef.Store(s)
	t.Cleanup(func() { mapPackSvcRef.Store(prev) })

	get := func(rel string) string {
		t.Helper()
		rec := httptest.NewRecorder()
		serveMapTile(rec, httptest.NewRequest(http.MethodGet, "/api/mappack/de_a/"+rel, nil), "de_a", rel)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: status %d", rel, rec.Code)
		}
		return rec.Body.String()
	}
	if got := get("tiles/default/0/0_0.webp"); got != "render" {
		t.Errorf("setting on, render there: tile = %q, want the render", got)
	}
	if err := s.SetHighResRadar(false); err != nil {
		t.Fatal(err)
	}
	if got := get("tiles/default/0/0_0.webp"); got != "radar" {
		t.Errorf("setting off: tile = %q, want the radar", got)
	}
	if err := s.SetHighResRadar(true); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(data.MapRendersDir(), "de_a")); err != nil {
		t.Fatal(err)
	}
	if got := get("tiles/default/0/0_0.webp"); got != "radar" {
		t.Errorf("setting on, no render: tile = %q, want the radar", got)
	}
}

// TestRenderFailureNamesTheMaps pins the outcome text: one map by its own wording; several named each with
// its cause, then that they keep their radars.
func TestRenderFailureNamesTheMaps(t *testing.T) {
	one := []mappack.RenderFailure{{Map: "de_dust2", Cause: "no space left on device"}}
	if got, want := renderFailureText(one), "The render could not be made: no space left on device. The map keeps the radar it had."; got != want {
		t.Errorf("one map = %q", got)
	}
	cancelled := []mappack.RenderFailure{{Map: "de_dust2", Cause: "context canceled", Cancelled: true}}
	if got, want := renderFailureText(cancelled), "The render was cancelled. The map keeps the radar it had."; got != want {
		t.Errorf("cancel = %q", got)
	}
	many := []mappack.RenderFailure{{Map: "de_dust2", Cause: "no space left on device"}, {Map: "de_nuke", Cause: "fake: no nav mesh"}}
	want := "The renders could not be made: de_dust2: no space left on device; de_nuke: fake: no nav mesh. They keep the radars they had."
	if got := renderFailureText(many); got != want {
		t.Errorf("several = %q", got)
	}
}

// TestRunMapRendersSetsAndRestoresGC: the shared render function runs its work at the extraction GC
// percent and puts the caller's value back after the work, whichever caller runs it.
func TestRunMapRendersSetsAndRestoresGC(t *testing.T) {
	useTestDataHome(t)
	prev := debug.SetGCPercent(100)
	t.Cleanup(func() { debug.SetGCPercent(prev) })
	var inside []int
	probe := mappack.WithMapEvents(func(mappack.MapEvent) {
		cur := debug.SetGCPercent(-1) // read the current value, then put it back
		debug.SetGCPercent(cur)
		inside = append(inside, cur)
	})
	runMapRenders(context.Background(), t.TempDir(), []string{"de_guardtest"}, mappack.TileDetailDefault, nil, probe)
	if len(inside) == 0 {
		t.Fatal("no map event reached the probe, so the GC during the render was not seen")
	}
	for _, got := range inside {
		if got != extractGCPercent {
			t.Fatalf("GC percent during the render = %d, want %d", got, extractGCPercent)
		}
	}
	if got := debug.SetGCPercent(100); got != 100 {
		t.Fatalf("GC percent after the render = %d, want the caller's 100 back", got)
	}
}

// TestCS2DirHeadlessSavedFolderAndFlagWins: without -cs2 the saved Settings folder is used headlessly;
// a -cs2 folder given on the command line wins over it.
func TestCS2DirHeadlessSavedFolderAndFlagWins(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "config"))
	xdg.Reload()
	t.Cleanup(xdg.Reload)

	saved := filepath.Join(tmp, "saved", "game", "csgo")
	flagged := filepath.Join(tmp, "flagged", "game", "csgo")
	for _, dir := range []string{saved, flagged} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "pak01_dir.vpk"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	kvs := kvstore.NewWithConfig(&kvstore.Config{Filename: prefsFilename(), AutoSave: true})
	if err := kvs.Set(prefsMapPackCS2PathKey, filepath.Join(tmp, "saved")); err != nil {
		t.Fatal(err)
	}
	if err := kvs.Save(); err != nil {
		t.Fatal(err)
	}

	if got := cs2DirHeadless(""); got != saved {
		t.Fatalf("no -cs2: got %q, want the saved folder %q", got, saved)
	}
	if got := cs2DirHeadless(flagged); got != flagged {
		t.Fatalf("-cs2 %q: got %q, the flag must win", flagged, got)
	}
}

// TestRenderTilesOneCallSite: the render of the maps (mappack.RenderTiles) is called from exactly one
// place in package main, the shared runMapRenders, so the app and the command line cannot take
// different paths to it. Test files are excluded.
func TestRenderTilesOneCallSite(t *testing.T) {
	root, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	var calls []string
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != root {
				return filepath.SkipDir
			}
			return nil
		}
		name := d.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			return nil
		}
		f, perr := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if perr != nil {
			return perr
		}
		var fn string
		ast.Inspect(f, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.FuncDecl:
				fn = x.Name.Name
			case *ast.CallExpr:
				if sel, ok := x.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "RenderTiles" {
					if id, ok := sel.X.(*ast.Ident); ok && id.Name == "mappack" {
						calls = append(calls, name+":"+fn)
					}
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(calls) != 1 || calls[0] != "maprender.go:runMapRenders" {
		t.Fatalf("mappack.RenderTiles call sites = %v, want exactly maprender.go:runMapRenders", calls)
	}
}
