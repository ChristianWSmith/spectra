package main

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// The CS2 data export and import, as the app's service methods. Both are runs like a read (extractAll):
// they claim the run first (refused while a read, render or video export runs), hold the import queue,
// and show one row for the archive. The work itself is exportCS2Data and importCS2Data, which the CLI
// (-export-data, -import-data) calls too.

// errCS2DataNoPath is the refusal when no file was given.
const errCS2DataNoPath = "No file was chosen, so nothing was written."

// CS2DataExportOutcome is the result of ExportCS2Data. Error is a full sentence the dialog shows; Run is
// the run's final snapshot. A refused start (Error set, Run nil) changed nothing.
type CS2DataExportOutcome struct {
	Path  string            `json:"path"`
	Maps  []string          `json:"maps"`
	Files int               `json:"files"`
	Bytes int64             `json:"bytes"`
	Error string            `json:"error,omitempty"`
	Run   *assetRunSnapshot `json:"run,omitempty"`
}

// CS2DataImportOutcome is the result of ImportCS2Data. RulesChanged and GeometryChanged are the same flags
// an extraction outcome carries: the frontend's one background recompute for analyzed matches follows from
// them. Zone sets changed is announced (spectra:zone-sets-changed) on every applied import.
type CS2DataImportOutcome struct {
	Path            string   `json:"path"`
	Maps            []string `json:"maps"`
	Files           int      `json:"files"`
	RulesChanged    bool     `json:"rulesChanged"`
	GeometryChanged bool     `json:"geometryChanged"`
	// Changed is set when the import got past its start (the files and rows were written, the run's commit
	// ran): the frontend resets what a read resets, even when Error is set.
	Changed bool              `json:"changed"`
	Error   string            `json:"error,omitempty"`
	Run     *assetRunSnapshot `json:"run,omitempty"`
}

// CS2DataDefaultName is the file name the export dialog starts with: spectra-cs2-data-<date>.zip.
func (s *MapPackService) CS2DataDefaultName() string {
	return "spectra-cs2-data-" + time.Now().Format("2006-01-02") + ".zip"
}

// ChooseCS2DataFile opens the native picker for an archive to import (a .zip file). "" with a nil error
// means cancel. The export's destination is picked with DialogService.SaveFile(name, ["zip"]).
func (s *MapPackService) ChooseCS2DataFile() string {
	path, err := chooseZipFile(s.app, "Choose a Spectra CS2 data file")
	if err != nil || path == "" {
		return ""
	}
	return path
}

// ExportCS2Data writes the extracted CS2 data to dest (a .zip path from the save dialog).
func (s *MapPackService) ExportCS2Data(dest string) CS2DataExportOutcome {
	out := CS2DataExportOutcome{Path: dest}
	if strings.TrimSpace(dest) == "" {
		out.Error = errCS2DataNoPath
		return out
	}
	run, refusal := s.beginRunKind(s.app, assetKindExport)
	if run == nil {
		out.Error = refusal
		return out
	}
	var sum exportSummary
	var err error
	func() {
		defer s.endRun(run)
		run.transferRows(runKindHash, runKindWrite)
		s.holdImports(run)
		run.endWait()
		sum, err = exportCS2Data(s.st, dest, run.exportProgress())
		run.closePhases(runErrText(err))
	}()
	out.Run = run.finalSnapshot()
	if err != nil {
		out.Error = cs2DataError("exported", err)
		return out
	}
	out.Maps, out.Files, out.Bytes = sum.Maps, sum.Files, sum.Bytes
	return out
}

// ImportCS2Data reads the archive at src into the data folder. A refused archive changes nothing and its
// Error says why; an applied one announces the zone sets like a read does.
func (s *MapPackService) ImportCS2Data(src string) CS2DataImportOutcome {
	out := CS2DataImportOutcome{Path: src}
	if strings.TrimSpace(src) == "" {
		out.Error = "No file was chosen, so nothing was imported."
		return out
	}
	run, refusal := s.beginRunKind(s.app, assetKindImport)
	if run == nil {
		out.Error = refusal
		return out
	}
	var sum importSummary
	var err error
	func() {
		defer s.endRun(run)
		run.transferRows(runKindVerify, runKindUnpack, runKindPromote)
		s.holdImports(run)
		run.endWait()
		sum, err = importCS2Data(s.st, src, s.swap, run.importProgress())
		run.closePhases(runErrText(err))
	}()
	out.Run = run.finalSnapshot()
	// An import that got past its start may have changed files and rows even when it failed (a failed
	// database step after the promote): what a read does then, as extractAll does.
	out.Changed = sum.Changed
	out.Maps, out.Files = sum.Maps, sum.Files
	out.RulesChanged, out.GeometryChanged = sum.RulesChanged, sum.GeometryChanged
	if sum.Changed {
		if s.onCS2Read != nil {
			s.onCS2Read()
		}
		announceZoneSetsChanged(s.zoneEmit)
	}
	if err != nil {
		out.Error = cs2DataError("imported", err)
	}
	return out
}

// exportProgress feeds the export's byte phases into the run's rows (see transferRows).
func (r *assetRun) exportProgress() transferProgress {
	return transferProgress{
		Start: r.transferStart,
		Hash:  func(done, total int64) { r.phase(runKindHash, done, total) },
		Write: func(done, total int64) { r.phase(runKindWrite, done, total) },
	}
}

// importProgress feeds the import's byte phases into the run's rows: verify, unpack, and the install (promote
// and the database), which is the promote row.
func (r *assetRun) importProgress() transferProgress {
	return transferProgress{
		Start:  r.transferStart,
		Verify: func(done, total int64) { r.phase(runKindVerify, done, total) },
		Unpack: func(done, total int64) { r.phase(runKindUnpack, done, total) },
		Apply:  func(done, total int64) { r.phase(runKindPromote, done, total) },
	}
}

// runErrText is the error a run's running row carries: "" for a run that worked.
func runErrText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// cs2DataError is the sentence a dialog shows for a failed export or import: op is "exported" or
// "imported". Its reason is the lower-case detail the archive layer and the commit report.
func cs2DataError(op string, err error) string {
	if errors.Is(err, errExportNoData) {
		return "There is no complete extracted data to export. Read the CS2 data first."
	}
	return fmt.Sprintf("The CS2 data could not be %s: %v", op, err)
}

// chooseZipFile opens the native picker for one .zip file (the import's source). "" with a nil error means
// cancel, the same contract as chooseFile.
func chooseZipFile(app *application.App, title string) (string, error) {
	path, err := app.Dialog.OpenFile().
		CanChooseFiles(true).
		CanChooseDirectories(false).
		SetTitle(title).
		AddFilter("Spectra CS2 data", "*.zip").
		PromptForSingleSelection()
	if err != nil {
		return "", fmt.Errorf("couldn't open the file picker: %w", err)
	}
	if path == "" {
		return "", nil
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return path, nil
	}
	return abs, nil
}
