package main

import (
	"context"
	"embed"
	"encoding/binary"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/opus"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/services/kvstore"
	"github.com/wailsapp/wails/v3/pkg/updater"
	"github.com/wailsapp/wails/v3/pkg/updater/providers/github"

	"github.com/ChristianWSmith/spectra/internal/analytics"
	"github.com/ChristianWSmith/spectra/internal/avatars"
	"github.com/ChristianWSmith/spectra/internal/budget"
	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/datalock"
	"github.com/ChristianWSmith/spectra/internal/encbuild"
	"github.com/ChristianWSmith/spectra/internal/encounter"
	"github.com/ChristianWSmith/spectra/internal/exportsession"
	"github.com/ChristianWSmith/spectra/internal/extract"
	"github.com/ChristianWSmith/spectra/internal/floorlearn"
	"github.com/ChristianWSmith/spectra/internal/fpview"
	"github.com/ChristianWSmith/spectra/internal/library"
	"github.com/ChristianWSmith/spectra/internal/mappack"
	"github.com/ChristianWSmith/spectra/internal/metrics"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/report"
	"github.com/ChristianWSmith/spectra/internal/sidecar"
	"github.com/ChristianWSmith/spectra/internal/store"
	"github.com/ChristianWSmith/spectra/internal/writeback"
)

// The frontend is built by Vite into frontend/dist and embedded into the
// binary at compile time. See https://pkg.go.dev/embed for more information.
//
//go:embed all:frontend/dist
var assets embed.FS

// renderGeometry is the process-wide render geometry cache: every import in
// this process shares one resident copy per map (see encounter.GeometryCache).
var renderGeometry = encounter.NewGeometryCache(data.RenderGeometryDir)

const (
	// appName is the lowercase identifier, NOT the display name: it feeds
	// application.Options.Name (→ the GTK/Wayland app id org.wails.spectra)
	// and the prefs path (prefs.go: xdg.ConfigFile(appName+"/prefs.json")),
	// so changing it would orphan ~/.config/spectra/prefs.json. Keep it in
	// sync with Taskfile.yml's APP_NAME (bin/spectra) and the launcher
	// Exec/Icon/StartupWMClass names; the user-facing display name is
	// windowTitle below and build/config.yml's productName.
	appName = "spectra"
	// windowTitle is the user-facing display name (title case), used only
	// where a human reads it — the window title. The document <title> in
	// frontend/index.html is its twin; appName stays lowercase above.
	windowTitle = "Spectra"
	// updateRepo is the GitHub repo whose releases are checked for updates.
	// Keep in sync with the repository's owner/name.
	updateRepo = "ChristianWSmith/spectra"

	// defaultWindowWidth / defaultWindowHeight are used until the user
	// resizes the window, and whenever a saved size is missing or corrupt.
	// Data-dense tables need room; the window never opens smaller than the
	// minimums below.
	defaultWindowWidth  = 1320
	defaultWindowHeight = 980

	// minWindowWidth / minWindowHeight keep tables/panes usable; the user
	// can grow the window freely beyond these.
	minWindowWidth  = 900
	minWindowHeight = 600
)

// cliOptions is the parsed command line (see parseCLIArgs).
type cliOptions struct {
	importPath string
	doExtract  bool
	cs2Dir     string
	// maps is the -maps list for -extract: the maps this run extracts instead
	// of the saved selection (comma-separated map names). Empty = saved.
	maps string
	// render is the -render list: the maps whose high-res render is drawn this run (comma-separated).
	render string
	// detail is the -detail resolution key of -render (empty: the stored setting).
	detail string
	// exportData and importData are the -export-data and -import-data archive paths (the CS2 data zip).
	exportData string
	importData string
	// skipFirstRunPrompt is the developer-only -skip-first-run-prompt flag.
	skipFirstRunPrompt bool
}

// parseCLIArgs parses the command line (args excludes the program name). It
// uses its own FlagSet so the flag definitions are testable; ContinueOnError
// returns the error (flag.ErrHelp for -h) instead of exiting.
func parseCLIArgs(args []string) (cliOptions, error) {
	var o cliOptions
	fs := flag.NewFlagSet("spectra", flag.ContinueOnError)
	fs.StringVar(&o.importPath, "import", "", "import a demo, print the result, exit (reads the CS2 data first if it is missing)")
	fs.BoolVar(&o.doExtract, "extract", false, "read the CS2 data (map data, icons, sounds), print the result, exit")
	fs.StringVar(&o.cs2Dir, "cs2", "", "CS2 install folder for -extract, -import and -render (default: the folder saved in Settings, else auto-detect)")
	fs.StringVar(&o.render, "render", "", "draw the high-res renders of these maps, comma-separated (e.g. de_dust2,de_nuke), print the result, exit; the maps must be read first")
	fs.StringVar(&o.detail, "detail", "", "with -render: the resolution fhd, qhd or uhd4k; default the stored setting (Settings > CS2 data)")
	fs.StringVar(&o.maps, "maps", "", "with -extract: the maps to extract this run, comma-separated (e.g. de_dust2,de_nuke); default the saved selection (Settings > Maps)")
	fs.BoolVar(&o.skipFirstRunPrompt, "skip-first-run-prompt", false,
		"DEVELOPMENT ONLY: hide the first-run CS2 data prompt for this launch. Extracts nothing and changes no stored data; the app otherwise behaves as normal")
	fs.StringVar(&o.exportData, "export-data", "", "write the extracted CS2 data (maps, renders, icons, sounds, database rows) to this .zip, print the result, exit")
	fs.StringVar(&o.importData, "import-data", "", "read extracted CS2 data from this .zip into the data folder (no CS2 install needed), print the result, exit")
	if err := fs.Parse(args); err != nil {
		return cliOptions{}, err
	}
	if o.detail != "" && o.render == "" {
		return cliOptions{}, errors.New("-detail goes with -render: the read draws no resolution")
	}
	if o.exportData != "" || o.importData != "" {
		if o.exportData != "" && o.importData != "" {
			return cliOptions{}, errors.New("-export-data and -import-data cannot be given together")
		}
		if o.doExtract || o.render != "" || o.importPath != "" {
			return cliOptions{}, errors.New("-export-data and -import-data run alone: they cannot be given with -extract, -render or -import")
		}
	}
	return o, nil
}

// slowApplyEnv is the dev-only switch that delays every Durable apply
// (write-back plan §7 step 4.6): while testing the shutdown drain, each
// Durable op holds the writer's batch for this long, which makes the
// "Saving" wait observable. It is read only here — main gates it on the
// build and passes the duration down; internal/writeback and
// internal/store never see the environment or the version.
const slowApplyEnv = "SPECTRA_WRITEBACK_SLOW_APPLY"

// devSlowApply resolves slowApplyEnv for this build. A release binary
// ignores the switch entirely (version.go is stamped by CI on release
// builds, so only a dev build carries "dev"); the value is a Go
// duration ("500ms", "2s") or a bare integer of seconds ("1", what
// someone naturally types); zero or unset means no delay; anything else
// is ignored with a log line and never crashes. main passes the result
// to writeback.SetSlowApply before store.Open, so the delay exists only
// for writers created from then on.
func devSlowApply() time.Duration {
	if version != "dev" {
		return 0
	}
	v := os.Getenv(slowApplyEnv)
	if v == "" {
		return 0
	}
	if d, err := time.ParseDuration(v); err == nil {
		if d < 0 {
			log.Printf("spectra: ignoring %s=%q (negative)", slowApplyEnv, v)
			return 0
		}
		return d
	}
	if n, err := strconv.ParseInt(v, 10, 64); err == nil {
		if n < 0 {
			log.Printf("spectra: ignoring %s=%q (negative)", slowApplyEnv, v)
			return 0
		}
		return time.Duration(n) * time.Second
	}
	log.Printf("spectra: ignoring %s=%q (want a duration like 500ms or 2s)", slowApplyEnv, v)
	return 0
}

func main() {
	opts, err := parseCLIArgs(os.Args[1:])
	if errors.Is(err, flag.ErrHelp) {
		os.Exit(0)
	}
	if err != nil {
		os.Exit(2)
	}
	// Checkout-only guard: a raw dev run from a git checkout must not write
	// to the personal data root. Runs before any data path is touched.
	if err := data.GuardDevRun(); err != nil {
		fmt.Fprintln(os.Stderr, "spectra:", err)
		os.Exit(2)
	}
	// One process per data folder (datalock): taken before the library is
	// opened or anything in the folder is written, and kept until the process
	// ends. A second start is refused: a command says so on stderr, the app
	// shows it in a dialog. A file system that cannot lock starts anyway.
	if _, err := datalock.Acquire(data.RootDir()); err != nil {
		if errors.Is(err, datalock.ErrHeld) {
			if commandMode(opts) {
				refuseSecondCommand()
			}
			if err := runHeldWindow(); err != nil {
				log.Print(err)
			}
			os.Exit(1)
		}
		log.Printf("spectra: data folder not locked, starting anyway: %v", err)
	}
	// Dev-only slow apply (plan 4.6): resolved here — the env and the
	// version gate live in main — and handed to the writer package
	// before any store (and therefore any writer) exists. A release
	// build resolves it to zero and delays nothing.
	writeback.SetSlowApply(devSlowApply())
	// CLI smoke import: `spectra -import path.dem[.zst]`
	// runs the full pipeline headlessly, prints the result, and exits —
	// used by dev smoke tests and useful for batch import scripting.
	if opts.exportData != "" {
		runExportData(opts.exportData)
		return
	}
	if opts.importData != "" {
		runImportData(opts.importData)
		return
	}
	if opts.doExtract {
		runExtract(opts.cs2Dir, parseMapList(opts.maps))
		return
	}
	if opts.render != "" {
		runRender(opts.cs2Dir, parseMapList(opts.render), opts.detail)
		return
	}
	if opts.importPath != "" {
		if ok, _ := assetsReadyAtStart(); !ok {
			fmt.Println("import: CS2 data missing, reading it first")
			runExtract(opts.cs2Dir, nil)
		}
		runImport(opts.importPath)
		return
	}

	// Prefs live in a per-app JSON file under the OS config directory.
	// AutoSave persists every write immediately (the "Never must stick"
	// rule applied to update prompts; here it keeps a crash from losing
	// the latest window size).
	kvs := kvstore.NewWithConfig(&kvstore.Config{
		Filename: prefsFilename(),
		AutoSave: true,
	})
	// Load eagerly: the saved window size must be readable before the
	// window is created. The service reloads/saves again around Run.
	if err := kvs.Load(); err != nil {
		log.Printf("prefs: load: %v", err)
	}
	width, height := savedWindowSize(
		kvs.Get(prefsWindowWidthKey), kvs.Get(prefsWindowHeightKey),
		defaultWindowWidth, defaultWindowHeight)

	// Durable state first: data dirs, then the SQLite store (baseline
	// schema apply + stale-job recovery run inside Open). st.Close is deferred first, so
	// LIFO makes it run last — after imp.Shutdown below, whose worker must
	// be gone before the DB closes.
	if err := data.EnsureDirs(); err != nil {
		log.Fatal(err)
	}
	// The heavy-job marker of an earlier session (heavymarker.go): taken and
	// deleted before anything else starts, so its notice comes once.
	crash := &crashNoticeState{}
	if err := checkHeavyCrash(data.RootDir(), crash); err != nil {
		log.Printf("heavy marker: %v", err)
	}
	st, err := store.Open(data.DBPath())
	if errors.Is(err, store.ErrLibraryUnrecoverable) || errors.Is(err, store.ErrLibraryVersion) {
		// Damaged library, or one of another version: start without one
		// (degraded.go). Nothing above has touched the library, and nothing
		// below runs in this mode. A version refusal is never reset.
		log.Printf("spectra: library not opened, starting degraded: %v", err)
		if err := runDegraded(kvs, width, height, err, data.DBPath()); err != nil {
			log.Fatal(err)
		}
		return
	}
	if err != nil {
		log.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	// Extraction writes its database payload (map packs, zones, weapon stats,
	// equipment prices) itself, after each run is promoted (extractdb.go).
	// The live analysis fingerprints under the stored rules: an upgrade that
	// moved a derivation's Version bumps the metrics it reaches (store.PublishFingerprints).
	if err := analytics.PublishLiveFingerprints(st); err != nil {
		log.Fatal(err)
	}
	// The metric value read gate: a read computes what it asks for that is
	// missing or behind (metrics.InstallReadGate, LAZY-METRICS-PLAN.md phase 1).
	readGate := metrics.InstallReadGate(st)

	svc := &AppService{kvs: kvs, crash: crash}
	// The map asset routes answer the map facts they serve (the content notice)
	// from the pack files and the CS2 install, through the library service.
	packs := &LibraryService{st: st, kvs: kvs}

	// The asset server doubles as the position-sidecar endpoint (bulk
	// bytes ride HTTP fetch/Range, decompressed server-side — the
	// frontend never owns a zstd decoder). Everything else falls through
	// to the bundled frontend.
	bundled := application.AssetFileServerFS(assets)
	// The "Export video" sink (exportservice.go): assigned below, once the
	// machine-wide budget exists. Requests arrive only after app.Run, so the
	// handler always sees the final value; nil answers 503.
	var exports *exportsession.Manager
	// The frame probe's file sink (probesink.go): armed by the frontend's
	// ?probe=1 handshake; quit wired below once the app exists.
	probes := newProbeSink(filepath.Join(data.RootDir(), "probe"), probeExitAfterFromEnv())
	probes.navHash = probeNavFromEnv()
	probes.closeAt, probes.reopenAt = probeCloseReopenFromEnv()
	probes.switchID = probeSwitchFromEnv()
	probes.export = probeExportFromEnv()
	// The utility still renderer: the CS2 install (the manual pref, else
	// auto-detected) is its texture source; the render cache is its fallback.
	stills := fpview.NewService(data.RenderGeometryDir(), func() string {
		manual, _ := kvs.Get(prefsMapPackCS2PathKey).(string)
		return mappack.FindCS2(manual)
	})
	assetsHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p := strings.TrimPrefix(r.URL.Path, "/api/probe/"); p != r.URL.Path {
			probes.serve(w, r, p)
			return
		}
		if p := strings.TrimPrefix(r.URL.Path, "/api/sidecar/"); p != r.URL.Path {
			handleSidecar(w, r, p)
			return
		}
		if p := strings.TrimPrefix(r.URL.Path, "/api/export/session/"); p != r.URL.Path {
			handleExportChunk(exports, w, r, p)
			return
		}
		if p := strings.TrimPrefix(r.URL.Path, "/api/export/"); p != r.URL.Path {
			handleExport(st, w, r, p)
			return
		}
		if p := strings.TrimPrefix(r.URL.Path, "/api/mappack/"); p != r.URL.Path {
			handleMapPack(packs, w, r, p)
			return
		}
		if p := strings.TrimPrefix(r.URL.Path, "/api/doorgeom/"); p != r.URL.Path {
			handleDoorGeom(w, r, p)
			return
		}
		if p := strings.TrimPrefix(r.URL.Path, "/api/utility-still/"); p != r.URL.Path {
			handleUtilityStill(stills, w, r, p)
			return
		}
		if p := strings.TrimPrefix(r.URL.Path, "/api/elevation/"); p != r.URL.Path {
			handleElevation(w, r, p)
			return
		}
		if p := strings.TrimPrefix(r.URL.Path, "/api/icons/"); p != r.URL.Path {
			handleIcons(w, r, p)
			return
		}
		if p := strings.TrimPrefix(r.URL.Path, "/api/sounds/"); p != r.URL.Path {
			handleSounds(w, r, p)
			return
		}
		if p := strings.TrimPrefix(r.URL.Path, "/api/avatars/"); p != r.URL.Path {
			handleAvatars(w, r, p)
			return
		}
		bundled.ServeHTTP(w, r)
	})

	// The quit gate every quit passes through (ShouldQuit below and the
	// WindowClosing hook, after the window exists): declared here with
	// the store, filled with the app, the producer stops and their busy
	// predicates once the services exist — all before app.Run, which is
	// the first place the framework can call Request.
	gate := &quitGate{st: st}
	app := application.New(application.Options{
		Name:        appName,
		Description: "A powerful, feature-rich CS2 demo viewer and match analysis toolkit.",
		Services: []application.Service{
			application.NewService(kvs),
			application.NewService(svc),
		},
		Assets: application.AssetOptions{
			Handler: assetsHandler,
		},
		ShouldQuit: gate.Request,
		Windows: application.WindowsOptions{
			WebviewUserDataPath: webviewUserDataPath(),
		},
	})
	svc.app = app
	// app.Quit consults ShouldQuit before destroying on every platform
	// (v3's linuxApp/windowsApp/darwinApp destroy), so this programmatic
	// quit — the probe's timed exit — passes through the gate like any
	// other.
	probes.quit = app.Quit

	// Import pipeline: a worker pool sized to the machine's work-token
	// count (budget.MachineTokens), events out through the app's event
	// manager. Deferred after st.Close
	// above, so it runs first (LIFO). CopyEnabled reads the
	// copy_on_import pref per job (copyOnImportPref); Concurrency is the
	// budget's LIVE size (b.Size), so the claim admission follows the
	// parallel-work setting — a resize applies to queued jobs (see
	// library.concurrencyLimit). computeLock is the ONE
	// analytics-pass lock shared with AnalyticsService below — an import's
	// analyze and a background recompute never overlap (RebuildCareer is
	// a full-library read-modify-write). Analysis is LIGHT work: a
	// background recompute takes this slot only — EXCEPT visibility
	// analysis (owner, 2026-12-14): a run whose encounter windows are
	// stale leases render geometry, so it takes one budget token first.
	//
	// ONE machine-wide work-token budget (internal/budget): every
	// sustained HEAVY unit — an import job, an asset map job, a
	// visibility (encounter-build) analysis run — takes ONE token for its
	// duration, so overlapping heavy subsystems share the machine's
	// GOMAXPROCS tokens deterministically instead of stacking (alone,
	// each still gets ALL tokens). Every other analysis run draws nothing
	// from it. Its size is the "parallel work" setting (parallel_work pref, clamped
	// [1, budget.MachineTokens()]); hand-wired
	// into every consumer below (services take dependencies by hand);
	// every token is acquired BEFORE the compute lock, never after.
	computeLock := &sync.Mutex{}
	b := budget.New(parallelWorkPref(kvs))
	// The heavy-job marker: written and removed as the running set changes,
	// and removed at a normal quit (heavymarker.go).
	marker := &heavyMarkerKeeper{path: heavyMarkerPath(data.RootDir()), self: os.Getpid()}
	b.SetHeavyNotify(marker.update)
	defer marker.clear()
	// Startup half of the "memory headroom" setting (the stored gate on
	// budgeted starts) plus the hold publication behind the background
	// work indicator's "system memory low" line (budget.EventWorkHold) —
	// the SetParallelWork wiring precedent, applied here so no restart is
	// needed for either half.
	wireHeadroom(b, kvs, func(held int) { app.Event.Emit(budget.EventWorkHold, held) })
	// The utility still renders take one token from the same pool.
	stills.Budget = b
	// "Export video" sink: one session per process, holding one token from b
	// for its whole life (heavy work, exportsession). Progress goes out on its
	// own event. A failure to create the directory leaves exports nil and the
	// export surface answers "unavailable"; the rest of the app is unaffected.
	exportRelay := newExportRelay()
	exportMgr, err := exportsession.NewManager(context.Background(), exportsession.Config{
		Dir:    filepath.Join(data.RootDir(), "export"),
		Budget: b,
		Progress: func(p exportsession.Progress) {
			exportRelay.noteProgress(p)
			app.Event.Emit(eventExportProgress, p)
		},
	})
	if err != nil {
		log.Printf("export: %v", err)
	} else {
		if _, err := exportMgr.Sweep(); err != nil {
			log.Printf("export: start-up sweep: %v", err)
		}
		exports = exportMgr
	}

	// Metric service: values are computed by the read gate when a read asks
	// for them (LAZY-METRICS-PLAN.md), so nothing here starts a background
	// pass. The import and the rules-save paths only mark values behind.
	metricsSvc := &MetricsService{st: st, app: app}
	// The read gate registers every statement it runs with the run registry,
	// so CancelMetric can interrupt it.
	readGate.SetRunScope(metricsSvc.startRun)
	// The reads report their units' progress as spectra:metric-progress and
	// close it with spectra:metric-done (metricprogress.go). The headless
	// second gate (runImport) keeps the zero sink: nothing to show there.
	readGate.SetProgressSink(metricProgressSink(app))

	// Profile pictures (internal/avatars): fetched in the background after
	// an import's analyze pass, one request at a time. Closed after the
	// importer (defers run last-in first-out).
	avatarSvc := avatars.Start(avatars.NewFetcher(st, data.AvatarsDir()))
	defer avatarSvc.Close()

	// The import's map-content notice reads the same map state the library
	// service does (pack on disk, CS2 install), so it is built before the importer.
	imp := library.New(library.Options{
		Store: st,
		Parse: extract.Parse,
		Emit: func(name string, payload any) {
			app.Event.Emit(name, payload)
		},
		ParserVersion:     extract.ParserVersion,
		CopyEnabled:       copyOnImportPref(kvs),
		Concurrency:       b.Size,
		ComputeLock:       computeLock,
		Budget:            b,
		AfterImport:       func(matchID int64) { avatarSvc.Enqueue(matchID); kickFloorScan() },
		EncounterGeometry: renderGeometry.WindowOccluder,
		EncounterMapHash:  renderGeometry.ContentHash,
	})
	defer imp.Shutdown()

	// Floor scan (internal/floorlearn): confirms the floors players stood on,
	// in the background. Kicked at start, after each import and reprocess
	// (AfterImport), and after CS2 data is read (MapPackService.onCS2Read).
	// Replay analysis streams (SIDECAR-PLAN S5): a match whose stream is stale
	// under the stored rules is marked pending before Replay can open it.
	if err := library.ReconcileAnalysisStreams(st, computeLock); err != nil {
		log.Printf("replay analysis: reconcile: %v", err)
	}
	floorSvc := floorlearn.Start(floorlearn.Options{
		Store: st, MatchesDir: data.MatchesDir(), FloorsDir: data.RenderGeometryDir(),
		Budget: b, Busy: func() bool { return imp.Busy() || cs2ReadRunning() },
		Republish: func(mapName string) error { return library.RepublishMapFloors(st, mapName) },
	})
	defer floorSvc.Close()
	floorSvcRef.Store(floorSvc)
	elevationStore.Store(st)

	// Watched-folder scanner (Library's not-yet-imported demos): shares
	// the store's match index and keeps its own hash cache for the life
	// of the process. Its progress rides spectra:scan-progress — NOT a job
	// event, and it never writes a jobs row (see library.EventScanProgress).
	sc := library.NewScanner(library.ScannerOptions{
		Store: st,
		Emit: func(name string, payload any) {
			app.Event.Emit(name, payload)
		},
	})

	app.RegisterService(application.NewService(&LibraryStatusService{dbPath: data.DBPath()}))
	app.RegisterService(application.NewService(&LibraryService{st: st, imp: imp, sc: sc, kvs: kvs, app: app, budget: b}))
	app.RegisterService(application.NewService(&MatchService{st: st, imp: imp}))
	analyticsSvc := &AnalyticsService{st: st, app: app, computeLock: computeLock, budget: b,
		encounters: encbuild.EncounterSource{MatchesDir: data.MatchesDir(), Geometry: renderGeometry.WindowOccluder, MapHash: renderGeometry.ContentHash}}
	app.RegisterService(application.NewService(analyticsSvc))
	app.RegisterService(application.NewService(&ProfileService{st: st, app: app}))
	app.RegisterService(application.NewService(&MapService{st: st, app: app}))
	app.RegisterService(application.NewService(&ZoneService{st: st, emit: appEmit(app)}))
	app.RegisterService(application.NewService(&VoiceService{app: app}))
	app.RegisterService(application.NewService(metricsSvc))
	app.RegisterService(application.NewService(&QueryService{st: st, app: app}))
	app.RegisterService(application.NewService(&ComponentService{st: st}))
	app.RegisterService(application.NewService(&UtilityService{st: st}))
	app.RegisterService(application.NewService(&PlatformService{st: st, app: app, zoneEmit: appEmit(app)}))
	// A CS2 read can rewrite a map's floor file (the extraction writes the floor
	// map). The streams built from the old file are marked pending here, so
	// Replay shows them honestly until a publish; the floor scan's kick follows.
	onCS2Read := func() {
		if err := library.ReconcileAnalysisStreams(st, computeLock); err != nil {
			log.Printf("replay analysis: reconcile after CS2 read: %v", err)
		}
		kickFloorScan()
	}
	mapPackSvc := &MapPackService{kvs: kvs, st: st, app: app, zoneEmit: appEmit(app), budget: b, skipFirstRunPrompt: opts.skipFirstRunPrompt, onCS2Read: onCS2Read, libraryMaps: libraryMapNames(st), imports: imp, swap: computeLock}
	mapPackSvcRef.Store(mapPackSvc)
	app.RegisterService(application.NewService(mapPackSvc))
	app.RegisterService(application.NewService(&IconService{kvs: kvs, app: app, budget: b}))
	app.RegisterService(application.NewService(&SoundService{kvs: kvs, app: app, budget: b}))
	exportWin := newExportWindowHost(app, exports)
	exportWin.readBusy = cs2ReadRunning
	mapPackSvc.exportBusy = exportWin.Busy
	// The main window's close trap: armed by the frontend while an export runs,
	// because closing this window ends the export (see the WindowClosing hook).
	mainTrap := newCloseTrap(false)
	exportSvc := &ExportService{app: app, mgr: exports, win: exportWin, relay: exportRelay, mainTrap: mainTrap, readBusy: cs2ReadRunning}
	app.RegisterService(application.NewService(exportSvc))
	// DialogService: native save dialogs + writes. SaveExport serves the
	// app's own HTTP export/sidecar routes internally (buffered) so large
	// downloads (library.db, voice WAVs) never ride the bindings.
	app.RegisterService(application.NewService(&DialogService{app: app, serve: serveHandler(assetsHandler)}))

	initUpdater(app)
	svc.upd = newUpdateFlow(app, version)

	// Fill the quit gate declared above (all before app.Run, the first
	// place Request can run): emit through the app's event manager, quit
	// through app.Quit — which consults ShouldQuit first, so the drain's
	// re-issued quit finds the gate open — and the ordered producer
	// stops of the shutdown sequence. Each stop is idempotent because the
	// gate may run one twice (fast path and drain) and main's defers run
	// it again after app.Run returns. The watched-folder scanner has no
	// stop: it runs synchronously on the frontend's request and performs
	// only reads — it never enqueues a write, so there is nothing it can
	// hold up.
	gate.emit = appEmit(app)
	gate.quit = app.Quit
	gate.producers = []func(){
		imp.Shutdown,                // once + wg.Wait (internal/library)
		floorSvc.Close,              // context cancel + <-done
		avatarSvc.Close,             // context cancel + <-done
		analyticsSvc.StopBackground, // refuses new batches, waits for the running member
		metricsSvc.CancelAllRuns,    // interrupts every running statement
	}
	gate.busy = func() bool {
		return imp.Busy() || analyticsSvc.backgroundBusy() || metricsSvc.anyRunsRunning()
	}
	svc.gate = gate

	win := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:     windowTitle,
		Width:     width,
		Height:    height,
		MinWidth:  minWindowWidth,
		MinHeight: minWindowHeight,
		// SPECTRA_START_HASH seeds the initial hash (e.g. '#/?probe=1'
		// → the frameprobe HUD); unset/malformed → the stock "/".
		URL: initialURL(os.Getenv("SPECTRA_START_HASH")),
		// SPECTRA_WINDOW_FULLSCREEN=1 (dev-only repro switch, make probe-run
		// FULLSCREEN=1) starts the window fullscreen; unset = normal.
		StartState: windowStartState(os.Getenv("SPECTRA_WINDOW_FULLSCREEN")),
		// Native file drag-and-drop: the JS runtime only forwards drops
		// (from elements marked data-file-drop-target) when this flag is on;
		// we re-emit them as a normal event the frontend subscribes to.
		EnableFileDrop: true,
	})
	win.OnWindowEvent(events.Common.WindowFilesDropped, func(ev *application.WindowEvent) {
		// A CS2 data read locks the app: a drop meanwhile is not an import.
		if mapPackSvc.AssetRun() != nil {
			return
		}
		if files := ev.Context().DroppedFiles(); len(files) > 0 {
			app.Event.Emit("spectra:files-dropped", filesDroppedEvent{Files: files})
		}
	})
	// Every window close asks the gate: a quit it cannot decide at once
	// is cancelled here (the Saving popup shows) and re-issued by the
	// drain when the flush finishes.
	exportSvc.closeMain = func() { application.InvokeAsync(win.Close) }
	// While an export runs, a close the user has not confirmed is refused here and
	// the frontend asks first (eventWindowCloseRequest, target "main").
	win.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		if !mainTrap.mayClose() {
			e.Cancel()
			appEmit(app)(eventWindowCloseRequest, windowCloseRequest{Target: "main"})
			return
		}
		if !gate.Request() {
			e.Cancel()
			return
		}
		// The main window is going. An export window still open would keep the
		// app alive (the framework quits on the last window's close), so it
		// goes too; its running export ends with it (exportwindow.go).
		_ = exportWin.CloseAll()
	})

	// No native application menu: the update-check action lives in
	// Settings → About (Settings.svelte), which calls
	// AppService.CheckForUpdateNow. The updater is headless; the in-app
	// update dialog renders its state (updatecheck.go).

	svc.maybeCheckForUpdates()

	// Rules reconciliation: matches the previous process left behind the
	// current rules (a rules save or extraction whose batch never drained)
	// re-run in the background — one count query inside the goroutine (the
	// boot path itself pays nothing), then the same batch RecomputeAll
	// submits. The ANALYSIS re-run only: metric values are the read gate's
	// (nothing computes ahead of a read).
	analyticsSvc.reconcileBehindAtStartup()

	if err := app.Run(); err != nil {
		marker.clear() // log.Fatal skips the deferred clear: the run ended on purpose, not in a crash
		log.Fatal(err)
	}
}

// webviewUserDataPath is the WebView2 profile folder on Windows. Empty (the
// Wails default, %APPDATA%\spectra.exe, shared by every spectra.exe) unless
// XDG_DATA_HOME is set, which is how a development instance is selected
// (see src/Makefile). Then the profile lives in that instance's data dir, so
// a dev build never shares web storage with the personal install.
func webviewUserDataPath() string {
	if os.Getenv("XDG_DATA_HOME") == "" {
		return ""
	}
	dir := filepath.Join(data.RootDir(), "webview")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return ""
	}
	return dir
}

// windowStartState maps SPECTRA_WINDOW_FULLSCREEN to the window's start state:
// "1" → fullscreen (the frame-jank repro needs the owner's fullscreen case);
// anything else → the normal state, exactly as before the switch existed.
func windowStartState(v string) application.WindowState {
	if strings.TrimSpace(v) == "1" {
		return application.WindowStateFullscreen
	}
	return application.WindowStateNormal
}

// initialURL is the window's startup URL: the stock "/" unless
// SPECTRA_START_HASH seeds a hash fragment for it — the one-line
// operator affordance for sessions that need a deep link at boot,
// chiefly the frame-time probe's ?probe=1 HUD on a PRODUCTION build,
// where no inspector exists to type the hash into (the full procedure
// lives in frontend/src/lib/replay/frameprobe.js). Validation is strict
// so a bad seed can never break startup: the value must be "#" + non-
// empty content with no ASCII control bytes (a fragment the hash router
// parses). Anything else — unset, empty, a bare "#", a non-hash value,
// control bytes — falls back to "/" EXACTLY as before, so startup with
// the var unset is byte-identical to never having this helper.
func initialURL(hash string) string {
	if len(hash) < 2 || hash[0] != '#' {
		return "/"
	}
	for i := 0; i < len(hash); i++ {
		if c := hash[i]; c < 0x20 || c == 0x7f {
			return "/" // control bytes never reach the webview URL
		}
	}
	return "/" + hash
}

// runImport drives one import headlessly: enqueue, poll the job until it
// terminates, print the outcome, exit non-zero on failure. No window, no
// updater, no events (Emit nil).
func runImport(path string) {
	if err := data.EnsureDirs(); err != nil {
		log.Fatal(err)
	}
	st, err := store.Open(data.DBPath())
	if err != nil {
		log.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	// The metric value read gate: a read computes what it asks for that is
	// missing or behind (metrics.InstallReadGate, LAZY-METRICS-PLAN.md phase 1).
	metrics.InstallReadGate(st)

	// Same prefs as the GUI, loaded straight (no window, no service
	// registration): the headless import honors copy_on_import and
	// parallel_work, and an unset pref keeps the defaults of copying
	// and of running at the machine's work-token budget
	// (budget.MachineTokens). Single producer here, but the same ONE
	// budget shape as the GUI wiring: the job takes one token for its
	// body (Budget below), and the claim admission reads that same
	// budget's live size (Concurrency) — consistent, not load-bearing.
	kvs := kvstore.NewWithConfig(&kvstore.Config{
		Filename: prefsFilename(),
		AutoSave: true,
	})
	if err := kvs.Load(); err != nil {
		log.Printf("prefs: load: %v", err)
	}

	b := budget.New(parallelWorkPref(kvs))
	wireHeadroom(b, kvs, nil) // the stored gate applies; there is no frontend to tell
	// Headless import stores the match and marks it ready; no metric value
	// is computed (the read gate computes values on the first read).
	imp := library.New(library.Options{
		Store:             st,
		Parse:             extract.Parse,
		ParserVersion:     extract.ParserVersion,
		CopyEnabled:       copyOnImportPref(kvs),
		Concurrency:       b.Size,
		Budget:            b,
		EncounterGeometry: renderGeometry.WindowOccluder,
		EncounterMapHash:  renderGeometry.ContentHash,
	})
	defer imp.Shutdown()

	ids := imp.Enqueue([]string{path})
	if len(ids) == 0 {
		log.Fatal("import: no job created")
	}
	deadline := time.Now().Add(15 * time.Minute)
	for {
		jobs, err := st.ListJobs()
		if err != nil {
			log.Fatal(err)
		}
		var job *models.Job
		for i := range jobs {
			if jobs[i].ID == ids[0] {
				job = &jobs[i]
				break
			}
		}
		if job == nil {
			log.Fatal("import: job disappeared")
		}
		switch job.Status {
		case models.JobDone:
			fmt.Printf("import ok: match %d (%s)\n", job.MatchID, path)
			return
		case models.JobFailed, models.JobCancelled:
			fmt.Fprintf(os.Stderr, "import failed: %s\n", job.Error)
			os.Exit(1)
		}
		if time.Now().After(deadline) {
			fmt.Fprintln(os.Stderr, "import: timed out after 15m")
			os.Exit(1)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// handleMapPack serves the extracted map packs from the app data
// dir (written by MapPackService.ExtractAll) over the asset server:
//
//	/api/mappack/<map>/meta.json    pack manifest (assembled from the store: the
//	                                map_packs row and the extracted zone set)
//	/api/mappack/<map>/loading.png  the map tile's blurred, dimmed background
//	/api/mappack/<map>/logo.svg     the map's square logo (the icon manifest's
//	                                `maps` half points here)
//	/api/mappack/<map>/tiles/...    the radar tile pyramid (serveMapTile)
//
// Spectra does not serve a radar picture: the map is drawn from its tiles.
// Paths are strictly validated (map = [a-z0-9_]+, file = validPackFile)
// so a crafted URL can't escape the data dir. 404 when the pack is
// absent — the frontend falls back to the bundled /maps/ copy
// (metadata only, no radar art ships; a map with neither renders a
// plain grid — see frontend/public/maps/README.md).
func handleMapPack(ls *LibraryService, w http.ResponseWriter, r *http.Request, p string) {
	if ls == nil || ls.st == nil {
		http.Error(w, ErrLibraryUnavailable.Error(), http.StatusServiceUnavailable)
		return
	}
	st := ls.st
	if r.Method != http.MethodGet {
		http.NotFound(w, r)
		return
	}
	mapName, file, ok := strings.Cut(p, "/")
	if !ok || file == "" {
		http.NotFound(w, r)
		return
	}
	if !validPackName(mapName) {
		http.NotFound(w, r)
		return
	}
	if strings.HasPrefix(file, "tiles/") {
		serveMapTile(w, r, mapName, file)
		return
	}
	if strings.Contains(file, "/") {
		http.NotFound(w, r)
		return
	}
	if file == mapNoticeFile {
		serveMapNotice(ls, w, r, mapName)
		return
	}
	if !validPackFile(file) {
		http.NotFound(w, r)
		return
	}
	if file == "meta.json" {
		serveMapManifest(st, w, r, mapName)
		return
	}
	path := filepath.Join(data.MapsDir(), mapName, file)
	if _, err := os.Stat(path); err != nil {
		http.NotFound(w, r)
		return
	}
	http.ServeFile(w, r, path)
}

// serveMapTile serves one pyramid file of a map's tiles:
// tiles/<section>/index.json or tiles/<section>/<level>/<x>_<y>.webp
// (the tile format is validPackTile's contract). The file is read from the
// map's high-res render when the setting is on and the map has one, else
// from the radar tiles of its pack (mapTileIsRender decides for the whole
// request, so one map is never served from both). A missing file is a plain
// 404: a map without tiles, and a tile absent from the pyramid, are both
// normal. Cache-Control is no-cache: a cached tile is revalidated before use
// (http.ServeFile's validators). The URL also carries a token that the frontend
// changes when the shown tiles change (an extraction, a render, the high-res
// setting). The query is ignored here: the route reads the path only.
func serveMapTile(w http.ResponseWriter, r *http.Request, mapName, rel string) {
	if !validPackTile(rel) {
		http.NotFound(w, r)
		return
	}
	path := filepath.Join(data.MapsDir(), mapName, filepath.FromSlash(rel))
	if mapTileIsRender(mapName) {
		path = renderTilePath(mapName, rel)
	}
	if _, err := os.Stat(path); err != nil {
		http.NotFound(w, r)
		return
	}
	if strings.HasSuffix(rel, ".json") {
		w.Header().Set("Content-Type", "application/json")
	} else {
		w.Header().Set("Content-Type", "image/webp")
	}
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeFile(w, r, path)
}

// mapTileIsRender reports whether a map's tiles are served from its high-res render: the setting
// "use high-res radar when available" is on and the render folder is there. A render folder is swapped in
// only when every section is drawn (mappack.RenderMapTiles), so its presence is its completeness.
func mapTileIsRender(mapName string) bool {
	s := mapPackSvcRef.Load()
	if s == nil || !s.HighResRadar() {
		return false
	}
	fi, err := os.Stat(filepath.Join(data.MapRendersDir(), mapName))
	return err == nil && fi.IsDir()
}

// validPackTile reports whether rel (the path under <map>/) is a tile file:
// tiles/<section>/index.json, or tiles/<section>/<level>/<x>_<y>.webp.
// section is [a-z0-9_] up to 32 bytes, level 0 to 15, x and y canonical
// decimals of up to 4 digits ("0" or no leading zero), so a tile URL has
// exactly those segments and no other: no "..", no extra depth, no sign,
// no spelling that aliases another tile.
func validPackTile(rel string) bool {
	parts := strings.Split(rel, "/")
	if len(parts) < 3 || len(parts) > 4 || parts[0] != "tiles" || !validTileSection(parts[1]) {
		return false
	}
	if len(parts) == 3 {
		return parts[2] == "index.json"
	}
	level, name := parts[2], parts[3]
	if !validTileDecimal(level) {
		return false
	}
	if n, err := strconv.Atoi(level); err != nil || n > 15 {
		return false
	}
	base, ok := strings.CutSuffix(name, ".webp")
	if !ok {
		return false
	}
	x, y, ok := strings.Cut(base, "_")
	return ok && validTileDecimal(x) && validTileDecimal(y)
}

// validTileSection reports whether s is a tile section name: [a-z0-9_], 1 to 32 bytes.
func validTileSection(s string) bool {
	if s == "" || len(s) > 32 {
		return false
	}
	for _, c := range s {
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '_' {
			return false
		}
	}
	return true
}

// validTileDecimal reports whether s is a canonical decimal index: "0", or
// 1 to 4 digits with no leading zero.
func validTileDecimal(s string) bool {
	if s == "" || len(s) > 4 || (s[0] == '0' && len(s) > 1) {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// mapNoticeFile is the map-content notice document beside a map's pack files:
// /api/mappack/<map>/notice.json answers {"notice": {kind, name, missing, stale} | null}.
const mapNoticeFile = "notice.json"

// serveMapNotice writes a map's content notice. It is evaluated on every request
// from the pack on disk, its stored extractor version (a pack an OLDER
// extractor wrote is stale — the notice asks for a re-read) and the CS2
// install, so a notice clears as soon as the pack lands.
func serveMapNotice(ls *LibraryService, w http.ResponseWriter, r *http.Request, mapName string) {
	doc, err := json.Marshal(struct {
		Notice *models.ContentNotice `json:"notice"`
	}{ls.mapContentNotice(mapName)})
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Length", strconv.Itoa(len(doc)))
	if _, err := w.Write(doc); err != nil {
		log.Printf("mappack: write notice: %v", err)
	}
}

// serveMapManifest writes a map's meta.json: the map_packs row, with its places taken from the
// map's extracted zone set (packsink.go). 404 when the map has no pack row.
func serveMapManifest(st *store.Store, w http.ResponseWriter, r *http.Request, mapName string) {
	if st == nil {
		http.NotFound(w, r)
		return
	}
	pack, ok, err := st.MapPack(mapName)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if !ok {
		http.NotFound(w, r)
		return
	}
	var zones []models.Zone
	sets, err := st.ListZoneSets(mapName, []string{"extracted"})
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if len(sets) > 0 {
		// The extracted set with its zones (an edited set serves its override).
		set, err := st.GetZoneSet(sets[0].ID)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		zones = set.Zones
	}
	doc, err := mappack.ManifestJSON(pack, zones)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Length", strconv.Itoa(len(doc)))
	if _, err := w.Write(doc); err != nil {
		log.Printf("mappack: write manifest: %v", err)
	}
}

// handleDoorGeom serves one map's DOOR GEOMETRY (the <map>.doors
// artifact the asset extraction writes beside the render cache) as the
// replay's draw payload — a separate route from /api/mappack/ so the
// pack's meta.json contract stays untouched:
//
//	/api/elevation/<map>   confirmed elevation columns (elevation.go)
//	/api/doorgeom/<map>    doors at their closed lump pose: hinge
//	                       origin + closed yaw + the leaf's 2D hull
//	                       relative to the hinge (mappack/
//	                       doorgeom.go is the format contract)
//
// The map name passes the same [a-z0-9_]+ validation as the pack route;
// the directory is a parameter (the icons/sounds route pattern — the
// route passes data.RenderGeometryDir()). 404 when the map has no
// artifact — a map without door entities writes none, and the replay
// then draws no door (never a guessed leaf).
func handleDoorGeom(w http.ResponseWriter, r *http.Request, p string) {
	if r.Method != http.MethodGet {
		http.NotFound(w, r)
		return
	}
	if !validPackName(p) {
		http.NotFound(w, r)
		return
	}
	serveDoorGeom(w, r, p, data.RenderGeometryDir())
}

// serveDoorGeom is handleDoorGeom's body with the render-geometry
// directory injected (a parameter for tests, like serveIconFile).
func serveDoorGeom(w http.ResponseWriter, r *http.Request, mapName, dir string) {
	doc, err := mappack.DoorGeometryJSON(dir, mapName)
	if err != nil {
		if os.IsNotExist(err) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Length", strconv.Itoa(len(doc)))
	if _, err := w.Write(doc); err != nil {
		log.Printf("doorgeom: write: %v", err)
	}
}

// validPackName reports whether s is a safe map-pack directory name
// (mirrors the extractor's map-name shape: lowercase, digits, _).
func validPackName(s string) bool {
	if s == "" || len(s) > 64 {
		return false
	}
	for _, c := range s {
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '_' {
			return false
		}
	}
	return true
}

// validPackFile reports whether file is a safe pack filename: meta.json, the
// map tile's background (loading.png, the extractor's fixed name for it) or
// the map's logo (logo.svg). The tiles are served by their own route. The
// names are fixed, so no path segment can pass ("..", "x/../y", any other
// spelling fails).
func validPackFile(file string) bool {
	switch file {
	case "meta.json", "loading.png", "logo.svg":
		return true
	}
	return false
}

// handleIcons serves the extracted equipment icons over the asset server
// (written by the CS2 extraction run):
//
//	/api/icons/manifest.json    the IconManifest, rebuilt from the icons
//	                             dir on every request (never stale)
//	/api/icons/<file>.svg       one silhouette (image/svg+xml)
//	/api/icons/<file>.png       one raster icon (image/png)
//
// Filenames pass a strict whitelist (mappack.ValidIconFileBase: lowercase
// digits/_ + .svg, no path segments — mirrors handleMapPack's rejection
// style), so a crafted URL can't escape the data dir. 404 when an icon is
// absent — the frontend falls back to a text label with the canonical
// equipment name (never an error: no CS2 install / no extraction is a
// fallback state).
func handleIcons(w http.ResponseWriter, r *http.Request, p string) {
	if r.Method != http.MethodGet {
		http.NotFound(w, r)
		return
	}
	if p == "manifest.json" {
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(buildIconManifest(data.IconsDir(), data.MapsDir())); err != nil {
			log.Printf("icons: write manifest: %v", err)
		}
		return
	}
	serveIconFile(w, r, data.IconsDir(), p)
}

// serveIconFile validates name against the icon whitelist and serves the
// file from dir with its extension's content type (image/svg+xml or
// image/png; dir is a parameter for tests; the route passes
// data.IconsDir()).
func serveIconFile(w http.ResponseWriter, r *http.Request, dir, name string) {
	if !mappack.ValidIconFileBase(name) {
		http.NotFound(w, r)
		return
	}
	path := filepath.Join(dir, name)
	if _, err := os.Stat(path); err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", mappack.IconContentType(name))
	http.ServeFile(w, r, path)
}

// handleAvatars serves the player profile pictures (fetched after an import,
// internal/avatars):
//
//	/api/avatars/manifest.json    steam id → picture URL, rebuilt from the
//	                              avatars dir on every request (never stale)
//	/api/avatars/<steam>.jpg      one picture (image/jpeg)
//	/api/avatars/<steam>.png      one picture (image/png)
//
// 404 when a picture is absent: the frontend then shows no picture, never an
// error.
func handleAvatars(w http.ResponseWriter, r *http.Request, p string) {
	if r.Method != http.MethodGet {
		http.NotFound(w, r)
		return
	}
	if p == "manifest.json" {
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(avatars.Manifest(data.AvatarsDir())); err != nil {
			log.Printf("avatars: write manifest: %v", err)
		}
		return
	}
	serveAvatarFile(w, r, data.AvatarsDir(), p)
}

// serveAvatarFile validates name against the picture whitelist and serves the
// file from dir (dir is a parameter for tests; the route passes
// data.AvatarsDir()).
func serveAvatarFile(w http.ResponseWriter, r *http.Request, dir, name string) {
	if !avatars.ValidFileName(name) {
		http.NotFound(w, r)
		return
	}
	path := filepath.Join(dir, name)
	if _, err := os.Stat(path); err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", avatars.ContentType(name))
	http.ServeFile(w, r, path)
}

// handleSounds serves the extracted weapon/utility audio over the asset
// server (written by the CS2 extraction run):
//
//	/api/sounds/manifest.json    the SoundManifest, rebuilt from the
//	                             sounds dir on every request (never stale)
//	/api/sounds/<file>.wav       one decoded sound (audio/wav)
//	/api/sounds/<file>.mp3       one raw MP3 stream (audio/mpeg)
//
// Filenames pass a strict whitelist (mappack.ValidSoundFileBase: lowercase
// digits/_/- + .wav/.mp3, no path segments — mirrors handleIcons), so a
// crafted URL can't escape the data dir. 404 when a sound is absent —
// the replay simply stays silent for that cue (never an error: no CS2
// install / no extraction is a fallback state).
func handleSounds(w http.ResponseWriter, r *http.Request, p string) {
	if r.Method != http.MethodGet {
		http.NotFound(w, r)
		return
	}
	if p == "manifest.json" {
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(buildSoundManifest(data.SoundsDir())); err != nil {
			log.Printf("sounds: write manifest: %v", err)
		}
		return
	}
	serveSoundFile(w, r, data.SoundsDir(), p)
}

// serveSoundFile validates name against the sound whitelist and serves
// the file from dir with its audio content type (dir is a parameter for
// tests; the route passes data.SoundsDir()).
func serveSoundFile(w http.ResponseWriter, r *http.Request, dir, name string) {
	if !mappack.ValidSoundFileBase(name) {
		http.NotFound(w, r)
		return
	}
	path := filepath.Join(dir, name)
	if _, err := os.Stat(path); err != nil {
		http.NotFound(w, r)
		return
	}
	if strings.HasSuffix(name, ".mp3") {
		w.Header().Set("Content-Type", "audio/mpeg")
	} else {
		w.Header().Set("Content-Type", "audio/wav")
	}
	http.ServeFile(w, r, path)
}

// handleSidecar serves a match's sidecars over the asset server (HTTP
// asset-server route, server-side decompress; voice routes):
//
//	/api/sidecar/<matchID>/positions?from=&to=   decompressed q16 frame
//	                                             stream (from/to frame
//	                                             indexes; 0/0 = whole match)
//	/api/sidecar/<matchID>/state?from=&to=       decompressed sparse
//	                                             player-state record
//	                                             stream (frame-indexed
//	                                             changes; 0/0 = whole
//	                                             match; 404 when the
//	                                             match has no state
//	                                             stream)
//	/api/sidecar/<matchID>/meta                  meta.json as JSON
//	/api/sidecar/<matchID>/tracks                grenade flight tracks
//	                                             (tracks.json as JSON;
//	                                             404 when the match has
//	                                             no track stream)
//	/api/sidecar/<matchID>/fires                 inferno cell streams
//	                                             (fires.json as JSON;
//	                                             404 when the match has
//	                                             no cell stream)
//	/api/sidecar/<matchID>/events               replay chat and blind
//	                                             durations (events.json; 404
//	                                             when the match predates them)
//	/api/sidecar/<matchID>/sounds                replay player sound rows
//	                                             (sounds.json; 404 likewise)
//	/api/sidecar/<matchID>/rows                  replay draw and connection
//	                                             event rows keyed by seq
//	                                             (rows.json; 404 likewise)
//	/api/sidecar/<matchID>/generic               replay generic rows: buy
//	                                             time and lingering areas
//	                                             (generic.json; 404 likewise)
//	/api/sidecar/<matchID>/analysis              the replay analysis
//	                                             stream (analysis.json as
//	                                             JSON; 404 when the match
//	                                             is not analyzed yet)
//	/api/sidecar/<matchID>/details               per-event detail payloads
//	                                             (details.json; 404
//	                                             likewise)
//	/api/sidecar/<matchID>/doors                  door pose timeline
//	                                             (doors.json as JSON;
//	                                             404 when the match
//	                                             carried no doors)
//	/api/sidecar/<matchID>/voice/pcm?steamId=&fromTick=&toTick=
//	                                             s16le mono @16 kHz window
//	                                             with a fixed 8-byte header
//	                                             (int32 fromTick, int32
//	                                             sampleRate); gaps zero-
//	                                             filled; ≤60 s windows
//	/api/sidecar/<matchID>/voice/wav?steamId=    full-match WAV download
//
// The sidecar's own files are the gate: a match directory without meta.json
// (sidecar.Open / sidecar.ReadMeta → ErrNoSidecar), or a voice route whose
// voice/*.idx is absent (sidecar.OpenVoice → ErrNoVoiceIndex), is 404 — an
// unknown id is 404 the same way, since its directory does not exist. The
// database is not consulted. No auth: the asset server is only reachable by the app's own
// webview.
func handleSidecar(w http.ResponseWriter, r *http.Request, p string) {
	idStr, rem, ok := strings.Cut(p, "/")
	if !ok {
		http.NotFound(w, r)
		return
	}
	sub, tail, hasTail := strings.Cut(rem, "/")
	// "fires" belongs here too: its case below was unreachable without it
	// (the fire-cell stream's route 404'd at this guard) — fixed while
	// adding "smokevoxels".
	if sub != "positions" && sub != "meta" && sub != "voice" && sub != "state" &&
		sub != "tracks" && sub != "fires" && sub != "doors" &&
		sub != "events" && sub != "sounds" && sub != "generic" && sub != "rows" && sub != "analysis" && sub != "details" {
		http.NotFound(w, r)
		return
	}
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil || id <= 0 {
		http.NotFound(w, r)
		return
	}
	matchDir := filepath.Join(data.MatchesDir(), idStr)
	if sub == "voice" {
		if !hasTail {
			http.NotFound(w, r)
			return
		}
		handleVoice(w, r, matchDir, idStr, tail)
		return
	}
	rd, err := sidecar.Open(matchDir)
	if errors.Is(err, sidecar.ErrNoSidecar) {
		http.NotFound(w, r)
		return
	}
	// Another sidecar format is a match the frontend shows as a plain
	// message (409 with the sentence), never a 404 that reads as no replay.
	if errors.Is(err, sidecar.ErrFormatVersion) {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	switch sub {
	case "meta":
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(rd.Meta()); err != nil {
			log.Printf("sidecar: write meta: %v", err)
		}
	case "positions":
		from, _ := strconv.Atoi(r.URL.Query().Get("from"))
		to, _ := strconv.Atoi(r.URL.Query().Get("to"))
		buf, err := rd.ReadRange(from, to)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Length", strconv.Itoa(len(buf)))
		if _, err := w.Write(buf); err != nil {
			log.Printf("sidecar: write positions: %v", err)
		}
	case "state":
		// Sparse player-state records (state.go). A match without the
		// stream has no state.bin — ErrNoState is absence, not a
		// failure (404, same as a missing sidecar).
		from, _ := strconv.Atoi(r.URL.Query().Get("from"))
		to, _ := strconv.Atoi(r.URL.Query().Get("to"))
		buf, err := rd.ReadStateRange(from, to)
		if errors.Is(err, sidecar.ErrNoState) {
			http.NotFound(w, r)
			return
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Length", strconv.Itoa(len(buf)))
		if _, err := w.Write(buf); err != nil {
			log.Printf("sidecar: write state: %v", err)
		}
	case "tracks":
		// Per-tick grenade flight tracks (sidecar tracks.go): the raw
		// JSON document. A match without them (a parse before the stream
		// existed, or no grenade flights) is 404 — absence, and the
		// replay draws the straight chord between the stored endpoints.
		doc, err := sidecar.ReadTracks(matchDir)
		if errors.Is(err, sidecar.ErrNoTracks) {
			http.NotFound(w, r)
			return
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Content-Length", strconv.Itoa(len(doc)))
		if _, err := w.Write(doc); err != nil {
			log.Printf("sidecar: write tracks: %v", err)
		}
	case "fires":
		// Per-frame inferno cell streams (sidecar fires.go): the raw
		// JSON document. A match without them (a parse before the stream
		// existed, or no fire in a counted round) is 404 — absence, and
		// the replay draws the fixed-radius circle it draws today.
		doc, err := sidecar.ReadFires(matchDir)
		if errors.Is(err, sidecar.ErrNoFires) {
			http.NotFound(w, r)
			return
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Content-Length", strconv.Itoa(len(doc)))
		if _, err := w.Write(doc); err != nil {
			log.Printf("sidecar: write fires: %v", err)
		}
	case "events", "sounds", "generic", "rows", "analysis", "details":
		// The replay's import-time event documents (sidecar events.go): raw JSON,
		// one per kind. A match imported before the streams existed is 404 —
		// absence, and Replay reports the stream as unavailable.
		var doc json.RawMessage
		var err error
		switch sub {
		case "events":
			doc, err = sidecar.ReadEvents(matchDir)
		case "sounds":
			doc, err = sidecar.ReadSounds(matchDir)
		case "rows":
			doc, err = sidecar.ReadRows(matchDir)
		case "analysis":
			doc, err = sidecar.ReadAnalysis(matchDir)
		case "details":
			doc, err = sidecar.ReadDetails(matchDir)
		default:
			doc, err = sidecar.ReadGeneric(matchDir)
		}
		if errors.Is(err, sidecar.ErrNoStream) || errors.Is(err, sidecar.ErrNoAnalysis) {
			http.NotFound(w, r)
			return
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Content-Length", strconv.Itoa(len(doc)))
		if _, err := w.Write(doc); err != nil {
			log.Printf("sidecar: write %s: %v", sub, err)
		}
	case "doors":
		// The per-match door pose timeline (sidecar doors.go): the raw
		// JSON document (pose runs only; the door state spans are in
		// analysis). A match without it (a parse before the stream
		// existed, or a demo whose entity stream carried no doors — the
		// common case) is 404 — absence, and Replay shows no door poses.
		doc, err := sidecar.ReadDoors(matchDir)
		if errors.Is(err, sidecar.ErrNoDoors) {
			http.NotFound(w, r)
			return
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Content-Length", strconv.Itoa(len(doc)))
		if _, err := w.Write(doc); err != nil {
			log.Printf("sidecar: write doors: %v", err)
		}
	}
}

// voiceMaxWindowTicks caps pcm windows at 60 s of match time (60 s
// @16 kHz s16 ≈ 19 MB — keeps one request bounded; the timeline
// engine asks for ≤2 s windows). 64 ticks/s is the fallback when the
// match header lacks a tick rate.
const voiceMaxWindowSeconds = 60

// handleExport serves the heavy-download routes (asset-server
// pattern; reports/export):
//
//	GET /api/export/library.db                best-effort WAL checkpoint,
//	                                          then the SQLite file as a
//	                                          download (application/vnd.sqlite3)
//	GET /api/export/<matchID>/report          rendered report attachment (Markdown)
//	        ?template=<id>                    (ids like match.md are used
//	                                          as-is), optional &steamId=
//	                                          (profile scope; a profile
//	                                          template reads no match, so
//	                                          its matchID is not used)
//
// A missing match/template is 404. No auth: only the app's own webview
// reaches the asset server. (Zip bundle of db + per-match reports is the
// documented §2.5 v1 deferral.)
func handleExport(st *store.Store, w http.ResponseWriter, r *http.Request, p string) {
	if err := requireStore(st); err != nil {
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	if p == "library.db" {
		handleExportLibraryDB(st, w, r)
		return
	}
	idStr, rem, ok := strings.Cut(p, "/")
	if !ok || rem != "report" {
		http.NotFound(w, r)
		return
	}
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil || id <= 0 {
		http.NotFound(w, r)
		return
	}
	q := r.URL.Query()
	templateID := q.Get("template")
	if templateID == "" {
		http.Error(w, "export: missing template", http.StatusBadRequest)
		return
	}
	steamID := q.Get("steamId")
	// The route is match-addressed (the match id is in the path), so it
	// renders match- and profile-scope templates; a map-scope template has
	// no target here and reports its missing map name.
	text, err := renderReportDoc(st, templateID, id, steamID, "")
	if errors.Is(err, report.ErrNotFound) || errors.Is(err, store.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="Spectra-`+idStr+`-`+templateID+`"`)
	if _, err := io.WriteString(w, text); err != nil {
		log.Printf("export: write report: %v", err)
	}
}

// handleExportLibraryDB asks the store to settle the library database
// file for streaming — CheckpointForExport fences on every table and
// runs the WAL checkpoint on the store's own ordered writer, so this
// handler opens no SQLite connection of its own — then streams the file
// as a download. The checkpoint is best-effort, as it always was: a
// failure (a reader holding the WAL) is logged and the stream goes out
// anyway, and the streamed file then carries whatever had already
// settled into it.
func handleExportLibraryDB(st *store.Store, w http.ResponseWriter, r *http.Request) {
	if err := requireStore(st); err != nil {
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	if err := st.CheckpointForExport(r.Context()); err != nil {
		log.Printf("export: wal checkpoint: %v", err)
	}
	path := data.DBPath()
	f, err := os.Open(path)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/vnd.sqlite3")
	w.Header().Set("Content-Disposition", `attachment; filename="Spectra-library.db"`)
	w.Header().Set("Content-Length", strconv.FormatInt(info.Size(), 10))
	if _, err := io.Copy(w, f); err != nil {
		log.Printf("export: write library.db: %v", err)
	}
}

// handleVoice serves the /api/sidecar/<id>/voice/{pcm,wav} routes. Tick
// rate and duration come from the sidecar's meta.json (the one header
// read per request); the chunk index is the sidecar's voice/*.idx.
func handleVoice(w http.ResponseWriter, r *http.Request, matchDir, idStr, kind string) {
	meta, err := sidecar.ReadMeta(matchDir)
	if errors.Is(err, sidecar.ErrNoSidecar) {
		http.NotFound(w, r)
		return
	}
	if errors.Is(err, sidecar.ErrFormatVersion) {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	// The sidecar index is the chunk source: no voice/*.idx is a match
	// without playable voice — 404, the same gate the voice reads use.
	rd, err := sidecar.OpenVoice(matchDir)
	if err != nil {
		if errors.Is(err, sidecar.ErrNoVoiceIndex) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	steamID := r.URL.Query().Get("steamId")
	if steamID == "" {
		http.Error(w, "voice: missing steamId", http.StatusBadRequest)
		return
	}
	tickRate := meta.TickRate
	if tickRate <= 0 {
		tickRate = analytics.DefaultTickRate // CS2's fixed simulation rate
	}

	switch kind {
	case "pcm":
		from := 0
		if v := r.URL.Query().Get("fromTick"); v != "" {
			from, _ = strconv.Atoi(v)
		}
		to := meta.DurationTicks
		if v := r.URL.Query().Get("toTick"); v != "" {
			to, _ = strconv.Atoi(v)
		}
		if from < 0 {
			from = 0
		}
		// A sidecar without a recorded duration (written before the field)
		// clamps nothing: the caller's explicit toTick bounds the window.
		if meta.DurationTicks > 0 && to > meta.DurationTicks {
			to = meta.DurationTicks
		}
		if to <= from {
			http.Error(w, "voice: empty tick range", http.StatusBadRequest)
			return
		}
		if to-from > int(voiceMaxWindowSeconds*tickRate) {
			http.Error(w, "voice: tick range exceeds 60s window", http.StatusBadRequest)
			return
		}
		pcm, err := decodeVoicePCM(rd, matchDir, steamID, from, to, tickRate)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		// Fixed 8-byte header: int32 fromTick | int32 sampleRate (LE), then
		// s16le mono PCM — two writes over the KNOWN Content-Length (no
		// combined out buffer to allocate and copy). A chunk-less window
		// ships the header alone: 8 bytes, 0 samples (the engine treats
		// n === 0 as "no buffer to play", never silence to decode).
		var hdr [8]byte
		binary.LittleEndian.PutUint32(hdr[0:4], uint32(from))
		binary.LittleEndian.PutUint32(hdr[4:8], models.VoiceOutSampleRate)
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Length", strconv.Itoa(8+len(pcm)))
		if _, err := w.Write(hdr[:]); err != nil {
			log.Printf("sidecar: write voice pcm: %v", err)
			return
		}
		if len(pcm) > 0 {
			if _, err := w.Write(pcm); err != nil {
				log.Printf("sidecar: write voice pcm: %v", err)
			}
		}
	case "wav":
		from, to := 0, meta.DurationTicks
		if to <= 0 {
			http.Error(w, "voice: the match duration is not recorded in this sidecar", http.StatusNotFound)
			return
		}
		pcm, err := decodeVoicePCM(rd, matchDir, steamID, from, to, tickRate)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		out := waveFile(pcm, models.VoiceOutSampleRate)
		w.Header().Set("Content-Type", "audio/wav")
		w.Header().Set("Content-Disposition", `attachment; filename="voice-`+steamID+`.wav"`)
		w.Header().Set("Content-Length", strconv.Itoa(len(out)))
		if _, err := w.Write(out); err != nil {
			log.Printf("sidecar: write voice wav: %v", err)
		}
	default:
		http.NotFound(w, r)
	}
}

// voiceSamplesPerTick converts a tick delta to output samples at 16 kHz
// (16000/64 = 250 samples per tick at the Source 2 standard rate).
func voiceSamplesPerTick(tickRate float64) int {
	if tickRate <= 0 {
		return 250
	}
	return int(math.Round(models.VoiceOutSampleRate / tickRate))
}

// maxOpusPacketLen is the largest Opus packet decodeVoicePCM will read
// (RFC 6716's max of 1275 bytes); a larger record only ever comes from
// corruption and is skipped rather than handed to the decoder.
const maxOpusPacketLen = 1275

// decodeVoicePCM decodes one player's chunks in [from,to] onto a
// zero-filled 16 kHz s16le mono timeline. Frames are placed with an
// anchor cursor: at max((tick-from)*samplesPerTick, cursor), where
// cursor is the end of the last placed frame. Frames arriving faster
// than the tick rate (10 ms Opus vs. 15.6 ms ticks at 64 tick) continue
// back-to-back instead of clobbering each other at a shared tick
// offset, while real pauses stay silent — speech stays contiguous and
// on the timeline. The index reader is opened ONCE by the caller (one
// OpenVoice per PCM request); the window's payload span
// [minOff,maxOff) is pulled in a SINGLE ReadAt (chunks are
// append-contiguous, so one pread beats one per chunk). A window with
// NO chunks returns EMPTY pcm — never an allocated silence buffer (the
// route ships the 8-byte header alone and the engine skips the buffer);
// a missing .opus file surfaces as an error; stray undecodable packets
// are skipped.
func decodeVoicePCM(rd *sidecar.VoiceReader, matchDir string, steamID string, from, to int, tickRate float64) ([]byte, error) {
	rows, err := rd.Chunks(steamID, from, to)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil // no chunks in the window: 0 samples, no buffer
	}
	spt := voiceSamplesPerTick(tickRate)
	totalSamples := (to - from) * spt
	pcm := make([]byte, totalSamples*2)                                               // zero-filled: silence = absence of chunks
	f, err := os.Open(filepath.Join(matchDir, sidecar.VoiceDirName, steamID+".opus")) //nolint:gosec // rows above prove the stem is the index's decimal one
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	// One ReadAt over the window's whole payload span: the records' Offs
	// are append-ordered per player, so every chunk sits inside
	// [minOff, maxOff) — a span bounded by the payload size the index
	// records were validated against.
	minOff, maxOff := rows[0].Off, rows[0].Off+rows[0].Len
	for _, row := range rows[1:] {
		if row.Off < minOff {
			minOff = row.Off
		}
		if end := row.Off + row.Len; end > maxOff {
			maxOff = end
		}
	}
	span := make([]byte, maxOff-minOff)
	if len(span) > 0 {
		if _, err := f.ReadAt(span, minOff); err != nil {
			return nil, err
		}
	}
	dec, err := opus.NewDecoderWithOutput(models.VoiceOutSampleRate, 1)
	if err != nil {
		return nil, err
	}
	// 10 ms @ 48 kHz is 480 samples; 2048 leaves headroom for longer frames.
	samples := make([]int16, 2048)
	cursor := 0 // end of the last placed frame; never write before it
	for _, row := range rows {
		if row.Len <= 0 || row.Len > maxOpusPacketLen {
			continue
		}
		pkt := span[row.Off-minOff : row.Off-minOff+row.Len]
		n, derr := dec.DecodeToInt16(pkt, samples)
		if derr != nil || n <= 0 {
			continue // tolerate stray packets: leave the window silent there
		}
		start := (row.Tick - from) * spt
		if start < cursor {
			start = cursor // same-tick/burst frames continue after the last one
		}
		if start >= totalSamples || start < 0 {
			continue
		}
		for i := 0; i < n && start+i < totalSamples; i++ {
			binary.LittleEndian.PutUint16(pcm[(start+i)*2:], uint16(samples[i]))
		}
		cursor = start + n
	}
	return pcm, nil
}

// waveFile wraps s16le mono PCM in a canonical 44-byte RIFF/WAVE header.
func waveFile(pcm []byte, sampleRate int) []byte {
	out := make([]byte, 44+len(pcm))
	copy(out[0:4], "RIFF")
	binary.LittleEndian.PutUint32(out[4:8], uint32(36+len(pcm)))
	copy(out[8:12], "WAVE")
	copy(out[12:16], "fmt ")
	binary.LittleEndian.PutUint32(out[16:20], 16)
	binary.LittleEndian.PutUint16(out[20:22], 1) // PCM
	binary.LittleEndian.PutUint16(out[22:24], 1) // mono
	binary.LittleEndian.PutUint32(out[24:28], uint32(sampleRate))
	binary.LittleEndian.PutUint32(out[28:32], uint32(sampleRate*2)) // byte rate
	binary.LittleEndian.PutUint16(out[32:34], 2)                    // block align
	binary.LittleEndian.PutUint16(out[34:36], 16)                   // bits per sample
	copy(out[36:40], "data")
	binary.LittleEndian.PutUint32(out[40:44], uint32(len(pcm)))
	copy(out[44:], pcm)
	return out
}

// filesDroppedEvent is the payload of spectra:files-dropped: absolute paths
// the user dropped on a data-file-drop-target element (window drag-and-drop
// contract, main.go window setup).
type filesDroppedEvent struct {
	Files []string `json:"files"`
}

// initUpdater wires the framework's updater to this project's GitHub
// releases. SHA256SUMS is a sibling release asset with "sha256sum" output
// lines; the updater verifies the download against it. For tamper resistance
// beyond the registry's TLS, generate a signing key with
// `wails3 updater genkey`, embed the public key here, and sign releases with
// `wails3 updater manifest -key updater.key …` — see
// https://wails.io/guides/updater/.
func initUpdater(app *application.App) {
	gh, err := github.New(github.Config{
		Repository:    updateRepo,
		ChecksumAsset: "SHA256SUMS",
	})
	if err != nil {
		log.Fatalf("updater: %v", err)
	}
	if err := app.Updater.Init(updater.Config{
		CurrentVersion: version,
		Providers:      []updater.Provider{gh},
		Window:         updater.WindowNone,
	}); err != nil {
		log.Fatalf("updater: %v", err)
	}
}

// floorSvcRef holds the floor scan service once it is started; kickFloorScan
// asks it for a pass and does nothing before then.
var floorSvcRef atomic.Pointer[floorlearn.Service]

// mapPackSvcRef holds the CS2 read service once it is built. The floor scan
// starts before it exists, so its Busy reads the read's state through this.
var mapPackSvcRef atomic.Pointer[MapPackService]

// cs2ReadRunning reports whether a CS2 data read is running: the floor scan
// yields to it, so no scan starts while the data is being swapped.
func cs2ReadRunning() bool {
	p := mapPackSvcRef.Load()
	return p != nil && p.AssetRun() != nil
}

// kickFloorScan asks the floor scan for a pass (see floorlearn.Service.Kick).
func kickFloorScan() {
	if f := floorSvcRef.Load(); f != nil {
		f.Kick()
	}
}
