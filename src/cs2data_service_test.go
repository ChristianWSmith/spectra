package main

import (
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/data"
)

// TestCS2DataRunsRefuseEachOther: an export or an import is refused while a read runs, or while a video export
// runs, and the refusal changes neither the data nor the destination file.
func TestCS2DataRunsRefuseEachOther(t *testing.T) {
	relaxedGates(t)
	useTempXDG(t)
	if err := data.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	st := openMemStore(t)
	seedDataMap(t, "de_dust2", "a")
	seedDataRows(t, st, []string{"de_dust2"}, 2700)
	zip := filepath.Join(t.TempDir(), "a.zip")
	svc := &MapPackService{st: st}
	if out := svc.ExportCS2Data(zip); out.Error != "" || out.Run == nil {
		t.Fatalf("export: %+v", out)
	}
	before := dataFiles(t)

	// A read is running.
	svc.run = newAssetRunKind(nil, false)
	if out := svc.ImportCS2Data(zip); out.Error != errRunBusy || out.Run != nil {
		t.Fatalf("import during a read: %+v, want the busy refusal", out)
	}
	if out := svc.ExportCS2Data(filepath.Join(t.TempDir(), "b.zip")); out.Error != errRunBusy {
		t.Fatalf("export during a read: %+v", out)
	}
	svc.run = nil

	// A video export window is open.
	svc.exportBusy = func() bool { return true }
	if out := svc.ImportCS2Data(zip); out.Error != errExportBusy {
		t.Fatalf("import during a video export: %+v", out)
	}
	svc.exportBusy = nil

	if !equalDigests(dataFiles(t), before) {
		t.Error("a refused run changed the data")
	}
	// A refused export leaves an existing destination alone.
	dest := filepath.Join(t.TempDir(), "keep.zip")
	writeFile(t, dest, "keep")
	svc.run = newAssetRunKind(nil, false)
	_ = svc.ExportCS2Data(dest)
	svc.run = nil
	if got := readFileString(t, dest); got != "keep" {
		t.Errorf("a refused export overwrote the destination: %q", got)
	}
}
