package main

import (
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/data"
)

// TestCS2DataTransferRunRowsEndDoneAtTheArchiveBytes: an export's run shows its hash and write rows, an import's
// run shows its verify, unpack and install rows. Each row walks the archive's bytes, ends done at its total, and
// the run's overall fraction ends at 1. Every snapshot the run emits keeps the rows' order and never falls.
func TestCS2DataTransferRunRowsEndDoneAtTheArchiveBytes(t *testing.T) {
	relaxedGates(t)
	useTempXDG(t)
	if err := data.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	st := openMemStore(t)
	seedDataMap(t, "de_dust2", "a")
	seedDataRows(t, st, []string{"de_dust2"}, 2700)
	zip := filepath.Join(t.TempDir(), "spectra-cs2-data.zip")

	var exportSnaps []assetRunSnapshot
	svc := &MapPackService{st: st, emitRun: func(s assetRunSnapshot) { exportSnaps = append(exportSnaps, s) }}
	exp := svc.ExportCS2Data(zip)
	if exp.Error != "" || exp.Run == nil {
		t.Fatalf("export outcome = %+v", exp)
	}
	if exp.Run.Kind != assetKindExport {
		t.Fatalf("export run kind = %q", exp.Run.Kind)
	}
	checkTransferRows(t, exp.Run, runKindHash, runKindWrite)
	checkTransferSnapshots(t, exportSnaps)

	useTempXDG(t)
	if err := data.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	st2 := openMemStore(t)
	var importSnaps []assetRunSnapshot
	svc2 := &MapPackService{st: st2, emitRun: func(s assetRunSnapshot) { importSnaps = append(importSnaps, s) }}
	imp := svc2.ImportCS2Data(zip)
	if imp.Error != "" || imp.Run == nil {
		t.Fatalf("import outcome = %+v", imp)
	}
	if imp.Run.Kind != assetKindImport {
		t.Fatalf("import run kind = %q", imp.Run.Kind)
	}
	checkTransferRows(t, imp.Run, runKindVerify, runKindUnpack, runKindPromote)
	checkTransferSnapshots(t, importSnaps)
}

// checkTransferRows fails unless the run's rows are exactly ids, each done at a positive total, and the overall
// fraction is 1.
func checkTransferRows(t *testing.T, run *assetRunSnapshot, ids ...string) {
	t.Helper()
	if len(run.Items) != len(ids) {
		t.Fatalf("run rows = %+v, want %v", run.Items, ids)
	}
	for _, id := range ids {
		it := rowOf(t, *run, id)
		if it.State != runDone || it.Total <= 0 || it.Done != it.Total {
			t.Fatalf("row %s = %+v, want done at its total", id, it)
		}
	}
	if run.Fraction != 1 {
		t.Fatalf("overall fraction = %v, want 1", run.Fraction)
	}
}

// checkTransferSnapshots fails unless the emitted snapshots of one run never fall in fraction and end inactive.
func checkTransferSnapshots(t *testing.T, snaps []assetRunSnapshot) {
	t.Helper()
	if len(snaps) == 0 {
		t.Fatal("the run emitted no snapshot")
	}
	last := 0.0
	for i, s := range snaps {
		if s.Fraction+1e-9 < last {
			t.Fatalf("snapshot %d: overall fell from %v to %v", i, last, s.Fraction)
		}
		last = s.Fraction
	}
	if snaps[len(snaps)-1].Active {
		t.Fatal("the last snapshot is still active")
	}
}
