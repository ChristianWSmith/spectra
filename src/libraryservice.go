package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/services/kvstore"

	"github.com/ChristianWSmith/spectra/internal/budget"
	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/extract"
	"github.com/ChristianWSmith/spectra/internal/library"
	"github.com/ChristianWSmith/spectra/internal/mappack"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// LibraryService is the frontend-facing library surface: import (dialog +
// paths), the import-dir demo list, the match list, delete/reprocess,
// job control, and the raw-data inspectors. Thin delegate over
// internal/store and the import pipeline. It also owns the two
// machine-level background-work settings (GetParallelWork/
// SetParallelWork and GetMemoryHeadroom/SetMemoryHeadroom) — the live
// resize and re-gate paths for the ONE shared work-token budget main
// wires in.
type LibraryService struct {
	st  *store.Store
	imp *library.Importer
	sc  *library.Scanner
	kvs *kvstore.KVStoreService
	app *application.App
	// budget is the machine-wide work-token pool the "parallel work"
	// setting resizes (SetParallelWork → budget.SetSize). Main wires ONE
	// shared budget in — hand-wired like every other service dependency;
	// nil (package tests) = the setting still stores and reads, the
	// resize is a no-op.
	budget *budget.Budget
}

// ImportDialog opens the native file picker for CS2 demos (.dem, .dem.zst)
// and returns the selected paths; an empty slice means cancel. Filtering
// happens client-side too — Enqueue validates again for drops/typed paths.
func (s *LibraryService) ImportDialog() []string {
	paths, err := s.app.Dialog.OpenFile().
		AddFilter("CS2 demos", "*.dem;*.dem.zst").
		PromptForMultipleSelection()
	if err != nil || len(paths) == 0 {
		return []string{}
	}
	return paths
}

// ImportPaths queues one import job per path and returns the job IDs in
// argument order (invalid paths become immediately-failed jobs). A path
// that already has a non-terminal job is MERGED into it — the existing
// id comes back, no duplicate job (see library.Importer.Enqueue).
func (s *LibraryService) ImportPaths(paths []string) ([]int64, error) {
	if ok, missing := assetsReady(s.st); !ok {
		return nil, fmt.Errorf("read the CS2 data before importing (missing: %s)", strings.Join(missing, ", "))
	}
	return s.imp.Enqueue(paths), nil
}

// --- Import dirs (Settings → "Import dirs") ----------------------------------

// DemoDirsResult is Settings' import-dirs list: Dirs is the effective
// list — the stored pref, or the defaults when Custom is false.
type DemoDirsResult struct {
	Dirs   []string `json:"dirs"`
	Custom bool     `json:"custom"` // false = defaults, nothing persisted
}

// GetDemoDirs returns the import dirs the Library scans for demos. An
// unset (or corrupt) pref means "defaults in effect": the user's Downloads
// folder plus CS2's replay folder, recomputed on every read.
func (s *LibraryService) GetDemoDirs() DemoDirsResult {
	dirs, ok := prefStrings(s.kvs.Get(prefsDemoDirsKey))
	if !ok {
		return DemoDirsResult{Dirs: library.DefaultDemoDirs(), Custom: false}
	}
	return DemoDirsResult{Dirs: dirs, Custom: true}
}

// SetDemoDirs replaces the import-dir list — normalized (absolute,
// cleaned, deduped, empties dropped) — and persists it. From then on the
// stored list, not the defaults, is what the scanner uses; an empty list
// means "scan nothing" (ResetDemoDirs restores the defaults).
func (s *LibraryService) SetDemoDirs(dirs []string) error {
	return s.kvs.Set(prefsDemoDirsKey, library.NormalizeDirs(dirs))
}

// ResetDemoDirs drops the stored list so the defaults apply again (the
// pref is deleted, not overwritten: future default changes keep flowing).
func (s *LibraryService) ResetDemoDirs() error {
	return s.kvs.Delete(prefsDemoDirsKey)
}

// GetDemoCopyOnImport reports whether imports copy the demo into
// data.DemosDir (the copy Reprocess survives on). Unset or corrupt pref
// ⇒ true — copying is the default and a broken pref never silently turns
// backups off. The pipeline reads the same pref per job
// (library.Options.CopyEnabled), so this is the display half of it.
func (s *LibraryService) GetDemoCopyOnImport() bool {
	enabled, ok := prefBool(s.kvs.Get(prefsCopyOnImportKey))
	return !ok || enabled
}

// SetDemoCopyOnImport stores the copy-on-import toggle (Settings →
// Import dirs). It applies to jobs from the NEXT process() on — queued
// jobs pick the new value up too, because the importer reads the pref
// per job, never at enqueue time.
func (s *LibraryService) SetDemoCopyOnImport(copy bool) error {
	return s.kvs.Set(prefsCopyOnImportKey, copy)
}

// ParallelWork is Settings' "Parallel work" read: Value is the
// effective budget size (stored pref, clamped — or the default when
// unset), Max is this machine's ceiling (budget.MachineTokens — the
// detected hardware parallelism, the 1..Max range the numeric control
// renders and can never exceed). One round trip so the control always
// shows its bounds with its value; the backend owns BOTH numbers (the
// frontend never guesses the ladder).
type ParallelWork struct {
	Value int `json:"value"`
	Max   int `json:"max"`
}

// GetParallelWork reports the size of the ONE shared work-token budget
// — how many heavy background tasks (imports, rules re-runs, asset
// extraction) may run at once — and this machine's ceiling for the
// control. Unset/corrupt pref ⇒ the default (the machine's
// parallelism); a stored out-of-range value clamps. This is the
// display half; the live pool follows SetParallelWork.
func (s *LibraryService) GetParallelWork() ParallelWork {
	return ParallelWork{
		Value: parallelWorkPref(s.kvs),
		Max:   budget.MachineTokens(),
	}
}

// SetParallelWork stores the parallel-work count, clamped to [1, Max]
// (a number out of range lands at the nearest bound — never an error,
// never a size the machine can't honor), then RESIZES the live budget
// (budget.SetSize, same clamp) and wakes the import pool so the change
// applies to work already queued or waiting: a worker parked for a
// token wakes when the budget grows, and a queued job claims on the new
// bound (see library.Wake). Persist first, then resize — a failed write
// never leaves the live pool disagreeing with the stored pref.
func (s *LibraryService) SetParallelWork(n int) error {
	n = clampParallelWork(n)
	if err := s.kvs.Set(prefsParallelWorkKey, n); err != nil {
		return err
	}
	s.budget.SetSize(n) // nil budget (pref-only tests): no-op
	if s.imp != nil {   // nil importer (pref-only tests): nothing parked to wake
		s.imp.Wake()
	}
	return nil
}

// MemoryHeadroom is Settings' "Memory headroom" read: Value is the
// stored gate in MB (the control's unit), Max is the ceiling the
// control can offer (memoryHeadroomMaxMB — the backend owns both
// numbers, the frontend never guesses). One round trip so the control
// always shows its bounds with its value, exactly like ParallelWork.
// The pref/gate stay in bytes; MB⇄bytes (×1048576) happens HERE, at
// the service boundary, so the bindings carry MB and the prefs never
// change unit (owner, 2026-12-07: "at least through the UI").
type MemoryHeadroom struct {
	Value int `json:"value"`
	Max   int `json:"max"`
}

// GetMemoryHeadroom reports the free-memory gate — how much system
// memory must remain free before background work is allowed to start
// (0 = the gate is off) — and the control's ceiling, both in MB. The
// EFFECTIVE value is the live gate (what the budget is enforcing right
// now — the pref is how it is persisted, and startup applies it through
// wireHeadroom); a service built without a budget (the pref-only tests)
// reads the stored pref instead. Stored values are whole MiB (the
// setter writes mb<<20), so the byte shift is exact. This is the display half; the live gate
// follows SetMemoryHeadroom.
func (s *LibraryService) GetMemoryHeadroom() MemoryHeadroom {
	b := memoryHeadroomPref(s.kvs)
	if s.budget != nil {
		b = s.budget.Headroom()
	}
	return MemoryHeadroom{
		Value: int(b >> 20),
		Max:   memoryHeadroomMaxMB,
	}
}

// SetMemoryHeadroom stores the headroom in MB (converted to bytes —
// the gate's unit), clamped to [0, Max], then re-gates the LIVE budget
// immediately (budget.SetHeadroom): a lowering starts held work at
// once, a raising applies to the next start — no restart, and no
// importer Wake (unlike a resize, a headroom change needs no claim
// re-check: held jobs sit inside the budget's own wait queue, which
// SetHeadroom grants from). Persist first, then re-gate — a failed
// write never leaves the live gate disagreeing with the stored pref.
func (s *LibraryService) SetMemoryHeadroom(mb int) error {
	if mb < 0 {
		mb = 0
	}
	if mb > memoryHeadroomMaxMB {
		mb = memoryHeadroomMaxMB
	}
	if err := s.kvs.Set(prefsMemoryHeadroomKey, int64(mb)<<20); err != nil {
		return err
	}
	s.budget.SetHeadroom(int64(mb) << 20) // nil budget (pref-only tests): no-op
	return nil
}

// FirstReserve is Settings' "First-job reserve" read, in the same shape
// as MemoryHeadroom: Value in MB, Max the control's ceiling (the same
// ceiling as the headroom). The budget owns the live value; the default
// is budget.FirstJobReserve.
type FirstReserve struct {
	Value int `json:"value"`
	Max   int `json:"max"`
}

// GetFirstReserve reports the first-job reserve in MB and the control's
// ceiling. The live budget is read when there is one (startup applies the
// stored pref through wireHeadroom); a service built without a budget
// reads the stored pref.
func (s *LibraryService) GetFirstReserve() FirstReserve {
	b := firstReservePref(s.kvs)
	if s.budget != nil {
		b = s.budget.FirstReserve()
	}
	return FirstReserve{
		Value: int(b >> 20),
		Max:   memoryHeadroomMaxMB,
	}
}

// SetFirstReserve stores the first-job reserve in MB (converted to bytes),
// clamped to [0, Max], then applies it to the LIVE budget at once: a
// lowering re-looks at the waiting renders, a raising applies to the next
// start. Persist first, then re-gate, like SetMemoryHeadroom.
func (s *LibraryService) SetFirstReserve(mb int) error {
	if mb < 0 {
		mb = 0
	}
	if mb > memoryHeadroomMaxMB {
		mb = memoryHeadroomMaxMB
	}
	if err := s.kvs.Set(prefsFirstReserveKey, int64(mb)<<20); err != nil {
		return err
	}
	s.budget.SetFirstReserve(int64(mb) << 20) // nil budget (pref-only tests): no-op
	return nil
}

// ChooseDemoDir opens the native folder picker for the import-dir list;
// an empty string means cancel. The caller persists the choice (the
// picker itself is dialogs.go's chooseDirectory, shared with
// MapPackService).
func (s *LibraryService) ChooseDemoDir() string {
	dir, err := chooseDirectory(s.app, "Choose an import directory")
	if err != nil || dir == "" {
		return ""
	}
	return dir
}

// ListDemoFiles scans the configured import dirs for .dem / .dem.zst
// files that are NOT already in the library — recognised imports (by
// path, or by content hash when the demo was imported from elsewhere)
// are omitted, and deleting the match brings the file back on the next
// scan. The walk is bounded — see internal/library Scan for depth/skip/
// hash rules. Missing or unmounted folders simply yield no rows.
func (s *LibraryService) ListDemoFiles() ([]library.DemoFile, error) {
	return s.sc.Scan(s.GetDemoDirs().Dirs)
}

// DeleteDemoFile removes the demo file at path from disk — the "Delete
// from disk" action on an import-dir row in the Library. The scanner
// validates the path before anything is removed (a .dem/.dem.zst file
// under a configured import dir, outside the app's data dir, not a
// match's stored path), so an arbitrary path can never be deleted here;
// every refusal surfaces as an error. The frontend asks for confirmation
// first — this method never deletes silently.
func (s *LibraryService) DeleteDemoFile(path string) error {
	return s.sc.RemoveDemoFile(s.GetDemoDirs().Dirs, path)
}

// ListMatches returns the searchable, sortable library list, narrowed by
// the structured filter (map facet + "has player X" — see
// store.MatchListFilter): the facets AND with each other and with the
// free-text query. This is the one ListMatches binding that forwards a
// filter (other callers use the unconstrained store method).
func (s *LibraryService) ListMatches(query, sortKey string, desc bool, filter store.MatchListFilter) ([]models.MatchSummary, error) {
	return s.st.ListMatches(query, sortKey, desc, filter)
}

// ListMatchesPage returns ONE keyset window of the same list ListMatches
// returns: the rows after afterID (0 = the first window) for the same
// query/sortKey/desc/filter, at most limit rows (0 = the store's default
// window), plus HasNext (another window follows) and the roster rows the
// Library's Matchup column synthesizes `team_<player>` names from (see
// store.ListMatchesPage / models.MatchListPage) — the one binding the
// Library's "Load more" pagination and its single-call list load go
// through. ListMatches itself stays unbounded for its whole-library
// readers (import dedupe, MatchPicker, Settings' recompute list).
//
// Every row also gets its fs-derived CopyState stamped here (bounded:
// ~50 rows × ≤3 stats per row, sub-ms — the ONE list-side annotation; the
// unbounded ListMatches deliberately stays unstamped, see
// models.MatchSummary.CopyState).
func (s *LibraryService) ListMatchesPage(query, sortKey string, desc bool, afterID int64, limit int, filter store.MatchListFilter) (*models.MatchListPage, error) {
	page, err := s.st.ListMatchesPage(query, sortKey, desc, afterID, limit, filter)
	if err != nil {
		return nil, err
	}
	for i := range page.Rows {
		page.Rows[i].CopyState = s.imp.CopyState(page.Rows[i].SHA256, page.Rows[i].Path)
	}
	ids := make([]int64, 0, len(page.Rows))
	for i := range page.Rows {
		if page.Rows[i].Status == models.StatusReady {
			ids = append(ids, page.Rows[i].ID)
		}
	}
	pending, err := s.metricsPendingMatches(ids)
	if err != nil {
		return nil, err
	}
	for i := range page.Rows {
		page.Rows[i].MetricsPending = page.Rows[i].Status == models.StatusReady && pending[page.Rows[i].ID]
	}
	return page, nil
}

// metricsPendingMatches returns the subset of ids whose match some match-scope
// metric is still behind for: the rows whose metric values are being computed.
// It reads only the given matches' own units (no library-wide coverage scan),
// and it is the same per-unit answer the match metric states read, so the list
// and the Match view agree.
func (s *LibraryService) metricsPendingMatches(ids []int64) (map[int64]bool, error) {
	return s.st.MatchesPending(ids)
}

// ListMapNames returns the distinct, non-empty map names in the library
// (A→Z) — the suggestion source for the Library's map facet. The facet
// itself stays a substring LIKE (store.MatchListFilter): a suggestion is
// a shortcut to an exact name, never a constraint on what can be typed.
func (s *LibraryService) ListMapNames() ([]string, error) {
	return s.st.ListMapNames()
}

// CountMatches counts the rows ListMatches(query, filter) would return —
// the honest "N" behind a facet (e.g. {behind: true} counts the matches
// behind the current analysis rules — store.MatchListFilter's behind
// facet). Same store.MatchListFilter, same matchListWhere spelling as
// the list and the page window, so the count can never drift from them.
func (s *LibraryService) CountMatches(query string, filter store.MatchListFilter) (int, error) {
	return s.st.CountMatches(query, filter)
}

// DeleteMatch removes a match and its extracted data, including the
// per-match position sidecar directory (best-effort — the delete
// cascade removes the directory). Its notes go with it unless another
// copy of the demo still holds them (MatchNotesOnDelete says which). When deleteDemo is set, spectra's OWN
// copy of the demo (the managed copy under data.DemosDir) is removed
// from disk as well — a user's original file is never ours to delete,
// so rows without a managed copy remove nothing. A missing match
// surfaces store.ErrNotFound. The bool reports whether a demo file was
// actually deleted.
func (s *LibraryService) DeleteMatch(id int64, deleteDemo bool) (bool, error) {
	var sha string
	if deleteDemo {
		m, err := s.st.GetMatch(id)
		if err != nil {
			return false, err
		}
		sha = m.SHA256
	}
	if err := s.st.DeleteMatchDataAndNotes(id); err != nil {
		return false, err
	}
	// File side-effect audit (write-back plan §4.7, case 1, DeleteMatchData
	// then sidecar/demo removal): the removals run after the delete is
	// acknowledged and take no fence — the delete is Durable (§4.5), so a
	// crash after the files are gone replays the delete from the journal
	// and a crash before leaves rows and files together. In-process, a
	// store read that starts once the files are gone fences on `matches`
	// (fenced.go) and waits for the pending delete, so it never serves the
	// row with its sidecar already removed; the sidecar/voice routes never
	// consult the database at all.
	_ = os.RemoveAll(filepath.Join(data.MatchesDir(), strconv.FormatInt(id, 10)))
	if !deleteDemo {
		return false, nil
	}
	return s.imp.RemoveManagedDemo(sha)
}

// MatchNotesOnDelete reports what DeleteMatch would do to the match's notes: how many notes sit on it
// and whether another copy of the demo keeps them. The delete confirm reads it before asking.
func (s *LibraryService) MatchNotesOnDelete(id int64) (models.MatchNotesOnDelete, error) {
	return s.st.MatchNotesOnDelete(id)
}

// EvictDemoCopy frees spectra's OWN copy of a match's demo — the "Free
// copy" action — WITHOUT touching anything else: the match row, its
// sidecars (<matchDir>) and the stored SOURCE path are all left alone
// (RemoveManagedDemo only ever deletes inside data.DemosDir). freedBytes
// is the match's recorded size; no copy at all (already evicted, or
// imported with copy-on-import off) resolves to (0, nil) — evicting twice
// is not an error. Afterwards the match reprocesses from the stored path
// (CopyState "external"), or fails fast in Reprocess's missing-file
// pre-check when the source is gone too ("missing").
func (s *LibraryService) EvictDemoCopy(id int64) (int64, error) {
	m, err := s.st.GetMatch(id)
	if err != nil {
		return 0, err
	}
	removed, err := s.imp.RemoveManagedDemo(m.SHA256)
	if err != nil {
		return 0, err
	}
	if !removed {
		return 0, nil
	}
	return m.Size, nil
}

// Reprocess queues a re-parse of a match's demo file: the managed copy
// when one exists, else the stored path (see Importer.Reprocess). A
// pending job for the same match coalesces into that job's id, and the
// match row shows "queued" until the job claims it (a dequeue hands the
// row back to its previous state).
func (s *LibraryService) Reprocess(id int64) (int64, error) {
	return s.imp.Reprocess(id)
}

// CancelJob cancels a queued or running job — the Library's Cancel
// (running) / Remove (queued) control. A queued job is removed from the
// queue and announced as cancelled; a running one aborts its parse. The
// match/import row is never left stranded — see library.Importer.Cancel
// for the per-outcome state machine.
func (s *LibraryService) CancelJob(id int64) error {
	return s.imp.Cancel(id)
}

// ListJobs returns all jobs, newest first.
func (s *LibraryService) ListJobs() ([]models.Job, error) {
	return s.st.ListJobs()
}

// GetWarnings returns a match's warnings page: the fetch-capped window
// in emit order plus the full count (see models.WarningListPage — one
// bounded IPC payload, no row flood).
func (s *LibraryService) GetWarnings(id int64) (models.WarningListPage, error) {
	return s.st.GetWarnings(id)
}

// GetContentNotices evaluates a match's content (its map, firearms and
// grenades) against the current CS2 data and Spectra's support, on every
// read: nothing is stored, so a notice clears when the data is extracted
// and changes when Spectra is updated (models.EvaluateContent).
func (s *LibraryService) GetContentNotices(id int64) ([]models.ContentNotice, error) {
	facts, err := s.st.ContentFacts(id)
	if err != nil {
		return nil, err
	}
	// The firearm check reads the weapons table, which extraction writes
	// directly: a re-read of the CS2 data clears a notice at once. A read
	// failure is an error, not a list of unsupported firearms.
	known := map[string]bool{}
	if s.st != nil {
		weapons, err := s.st.WeaponFacts()
		if err != nil {
			return nil, fmt.Errorf("couldn't load the weapon data: %w", err)
		}
		for _, w := range weapons {
			known[w.Key] = true
		}
	}
	hasWeapon := func(k string) bool { return known[k] }
	return models.EvaluateContent(facts, hasWeapon, s.mapSupported, s.mapPackState), nil
}

// mapSupported reports whether Spectra knows a map at all: it has an extracted
// pack row (current OR stale — a stale pack still means Spectra read this
// map), or the CS2 install offers it.
func (s *LibraryService) mapSupported(name string) bool {
	return s.mapPackState(name) != models.MapAbsent || s.mapOffered(name)
}

// mapPackState is a map's extraction state (models.MapState): the content
// notices' read of THE shared rule, mapPackStateOf (packstate.go), which the
// setup screen's staleness gate reads too.
func (s *LibraryService) mapPackState(name string) models.MapState {
	return mapPackStateOf(s.st, name)
}

// mapContentNotice is one map's content notice (models.EvaluateContent for the
// map): the pack on disk says the map is offered its own data, its stored
// extractor version says whether that data is current, and the CS2 install may
// offer the map. Nil when the map needs no notice.
func (s *LibraryService) mapContentNotice(name string) *models.ContentNotice {
	return mapNoticeFor(name, func(n string) bool { return library.MapFilesOnDisk(s.st, n) }, s.mapPackState, s.mapOffered)
}

// mapNoticeFor is the rule behind mapContentNotice: present says the pack is
// on disk, state says whether it is current, offered says the install offers
// the map. A map is supported when its pack is present or the install offers
// it; a pack written by an OLDER extractor is STALE — the same notice path,
// asking for a re-read of the CS2 data instead of an install.
func mapNoticeFor(name string, present func(string) bool, state func(string) models.MapState, offered func(string) bool) *models.ContentNotice {
	supported := func(n string) bool { return present(n) || offered(n) }
	for _, n := range models.EvaluateContent(models.ContentFacts{Map: name}, func(string) bool { return false }, supported, state) {
		if n.Kind == models.ContentMap {
			notice := n
			return &notice
		}
	}
	return nil
}

// mapOffered reports whether the CS2 install offers the named map (the probe:
// its map VPK and overview are present). The install is the manual path pref
// when set, else auto-detection. A missing or unreadable install offers none.
func (s *LibraryService) mapOffered(name string) bool {
	manual := ""
	if s.kvs != nil {
		manual, _ = s.kvs.Get(prefsMapPackCS2PathKey).(string)
	}
	cs2 := mappack.FindCS2(manual)
	if cs2 == "" {
		return false
	}
	for _, o := range mappack.ProbeMaps(cs2, []string{name}).Offered {
		if o.Name == name {
			return o.Offered
		}
	}
	return false
}

// DataInfo describes where Spectra keeps its state — Settings shows it.
// DemosDir/DemoCount/DemoBytes describe the managed copy dir from ONE
// readdir: everything under data.DemosDir is spectra' own property
// (content-hash demo copies + their .info companions), so the count and
// bytes are exactly what "Free all demo copies" reclaims.
type DataInfo struct {
	DBPath        string `json:"dbPath"`
	MatchesDir    string `json:"matchesDir"`
	ParserVersion string `json:"parserVersion"`
	DemosDir      string `json:"demosDir"`
	DemoCount     int    `json:"demoCount"`
	DemoBytes     int64  `json:"demoBytes"`
}

// GetDataInfo returns the on-disk data locations and the parser version
// recorded per match (PRD: users must know where their data lives).
func (s *LibraryService) GetDataInfo() DataInfo {
	demosDir := data.DemosDir()
	count, bytes := countManagedDemoFiles(demosDir)
	return DataInfo{
		DBPath:        data.DBPath(),
		MatchesDir:    data.MatchesDir(),
		ParserVersion: extract.ParserVersion,
		DemosDir:      demosDir,
		DemoCount:     count,
		DemoBytes:     bytes,
	}
}

// countManagedDemoFiles counts the regular files under dir and their
// total size in ONE readdir (the copy dir is flat — no recursion). A
// missing/unreadable dir yields (0, 0): no copies to report, no error to
// surface on a Settings tab.
func countManagedDemoFiles(dir string) (int, int64) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0, 0
	}
	var count int
	var bytes int64
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		count++
		if info, err := e.Info(); err == nil {
			bytes += info.Size()
		}
	}
	return count, bytes
}

// FreeAllDemoCopies removes every file spectra keeps under
// data.DemosDir — Settings → Data's "Free all demo copies" — and reports
// the bytes reclaimed. Everything under that directory is spectra'
// property (see data.DemosDir), so a whole-dir sweep cannot catch a
// match row, a sidecar (<matchDir>) or a user file; matches keep playing
// from their stored data and simply reprocess from their stored source
// afterwards (or hit Reprocess's missing-file pre-check when the source
// is gone too). Callers gate on pending jobs — an import mid-copy would
// land its file after the sweep — and a second call reports (0, nil).
//
// File side-effect audit (write-back plan §4.7): this sweep pairs with
// no store write in the same call — it deletes only files under
// data.DemosDir and every match row keeps its stored source path — so
// there is no DB/file ordering to fence; the caller's pending-job gate
// is the ordering that matters.
func (s *LibraryService) FreeAllDemoCopies() (int64, error) {
	demosDir := data.DemosDir()
	entries, err := os.ReadDir(demosDir)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, nil
		}
		return 0, err
	}
	var freed int64
	for _, e := range entries {
		p := filepath.Join(demosDir, e.Name())
		if e.IsDir() {
			continue // spectra never nests the copy dir; leave anything else alone
		}
		info, ierr := e.Info()
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			return freed, fmt.Errorf("free demo copy: %w", err)
		}
		if ierr == nil {
			freed += info.Size()
		}
	}
	return freed, nil
}
