package main

import (
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/data"
)

// TestCS2DataServiceHappyPath: ExportCS2Data then ImportCS2Data through MapPackService. Each returns its
// outcome with the run snapshot (ended, one map row); each emits run events while it runs; the import
// announces the zone sets like a read and returns the change flags; onCS2Read runs once after the import.
func TestCS2DataServiceHappyPath(t *testing.T) {
	relaxedGates(t)
	useTempXDG(t)
	if err := data.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	st := openMemStore(t)
	seedDataMap(t, "de_dust2", "a")
	seedDataRows(t, st, []string{"de_dust2"}, 2700)
	zip := filepath.Join(t.TempDir(), "spectra-cs2-data.zip")

	var runEvents []assetRunSnapshot
	svc := &MapPackService{st: st, emitRun: func(s assetRunSnapshot) { runEvents = append(runEvents, s) }}
	exp := svc.ExportCS2Data(zip)
	if exp.Error != "" {
		t.Fatalf("export error: %s", exp.Error)
	}
	if exp.Run == nil || exp.Run.Active || len(exp.Maps) != 1 || exp.Files == 0 || exp.Bytes == 0 {
		t.Fatalf("export outcome = %+v", exp)
	}
	if len(runEvents) == 0 || runEvents[len(runEvents)-1].Active {
		t.Fatalf("export run events = %d, want a stream that ends inactive", len(runEvents))
	}

	useTempXDG(t)
	if err := data.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	st2 := openMemStore(t)
	var importEvents []assetRunSnapshot
	var zoneChanges, readHooks int
	svc2 := &MapPackService{
		st:        st2,
		emitRun:   func(s assetRunSnapshot) { importEvents = append(importEvents, s) },
		zoneEmit:  func(string, any) { zoneChanges++ },
		onCS2Read: func() { readHooks++ },
	}
	imp := svc2.ImportCS2Data(zip)
	if imp.Error != "" {
		t.Fatalf("import error: %s", imp.Error)
	}
	if imp.Run == nil || imp.Run.Active || len(imp.Maps) != 1 || imp.Files == 0 {
		t.Fatalf("import outcome = %+v", imp)
	}
	if !imp.RulesChanged || !imp.GeometryChanged {
		t.Errorf("import flags rules=%v geometry=%v, want both", imp.RulesChanged, imp.GeometryChanged)
	}
	if len(importEvents) == 0 || importEvents[len(importEvents)-1].Active {
		t.Errorf("import run events = %d, want a stream that ends inactive", len(importEvents))
	}
	if zoneChanges == 0 {
		t.Error("the import did not announce the zone sets")
	}
	if readHooks != 1 {
		t.Errorf("onCS2Read ran %d times after the import, want 1", readHooks)
	}
	if !completeMapsContain(st2, "de_dust2") {
		t.Error("de_dust2 is not complete after the import")
	}
}
