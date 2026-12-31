package main

import (
	"math"
	"path/filepath"

	"github.com/adrg/xdg"
	"github.com/wailsapp/wails/v3/pkg/services/kvstore"

	"github.com/ChristianWSmith/spectra/internal/budget"
	"github.com/ChristianWSmith/spectra/internal/mappack"
)

// Preference keys stored in the app's kvstore (a JSON file under the OS
// config directory — see prefsFilename).
const (
	// prefsWindowWidthKey / prefsWindowHeightKey persist the window size.
	prefsWindowWidthKey  = "window_width"
	prefsWindowHeightKey = "window_height"

	// prefsMapPackCS2PathKey holds a manually chosen CS2 folder (empty =
	// auto-detect through Steam). Written through
	// MapPackService.SetCS2Dir. Nothing else is persisted for the launch
	// prompt: it is computed fresh every launch (it re-opens while an asset
	// is missing or an extracted pack is stale).
	prefsMapPackCS2PathKey = "mappack_cs2_path"

	// prefsMapsOnKey and prefsMapsOffKey hold the user's map deltas: the maps
	// turned on that the default selection (active-duty pool plus maps on
	// disk) does not hold, and the maps turned off that it does. Both are
	// string lists; a map at its default state has no entry. Written through
	// MapPackService.SetMapSelected, read at every extraction (mapselection.go).
	prefsMapsOnKey  = "mappack_maps_on"
	prefsMapsOffKey = "mappack_maps_off"

	// prefsMapTileDetailKey is the resolution of the next high-res render of every map: one of the export
	// resolution keys (sd, hd, fhd, qhd, uhd4k). Written by MapPackService.SetTileDetail; read by
	// mapTileDetailPref. Unset, unknown or "radar" reads as mappack.TileDetailDefault.
	prefsMapTileDetailKey = "map_tile_detail"

	// prefsHighResRadarKey is the setting "use high-res radar when available": when on (the default,
	// unset is on) the app shows a map's render where one is complete, else the game's radar.
	prefsHighResRadarKey = "high_res_radar"

	// prefsDemoDirsKey holds the "import dirs" folder list the
	// Library scans (absolute paths, normalized by library.NormalizeDirs).
	// Unset = the defaults (library.DefaultDemoDirs: Downloads + CS2's
	// replay folder), recomputed on every read; an empty list = scan
	// nothing. Written and read by LibraryService — the frontend goes
	// through GetDemoDirs/SetDemoDirs/ResetDemoDirs, never the raw key.
	prefsDemoDirsKey = "demo_dirs"

	// prefsCopyOnImportKey toggles whether an import copies the demo into
	// the managed demo dir (data.DemosDir) — the copy that lets Reprocess
	// survive the source file going away. Boolean, DEFAULT true (unset =
	// copy). Written by LibraryService.SetDemoCopyOnImport, read by
	// library.Options.CopyEnabled PER JOB at process time (a toggle in
	// Settings applies to jobs already queued) and surfaced by
	// GetDemoCopyOnImport — the frontend never touches the raw key.
	prefsCopyOnImportKey = "copy_on_import"

	// prefsParallelWorkKey is the machine-level "parallel work" setting:
	// how many heavy background tasks (imports, rules re-runs, asset
	// extraction, future work) run at once — i.e. the SIZE of the ONE
	// shared work-token budget (internal/budget). Integer, DEFAULT
	// budget.MachineTokens (unset ⇒ parallelWorkPref below decides).
	// Written by LibraryService.SetParallelWork (which also resizes the
	// live budget), read at startup to size the budget (main) and on
	// every setting read — surfaced by GetParallelWork; the frontend
	// never touches the raw key. It subsumed the import-scoped
	// concurrency setting, so there is exactly ONE concurrency knob.
	prefsParallelWorkKey = "parallel_work"

	// prefsMemoryHeadroomKey is the machine-level "memory headroom"
	// setting: system free memory must be ABOVE this before budgeted
	// background work (imports, rules re-runs, asset extraction) is
	// allowed to START — it stays queued, never failed or cancelled,
	// until memory frees (internal/budget's gate; owner 2026-12-07).
	// Integer BYTES, DEFAULT budget.DefaultHeadroom (1 GiB, unset ⇒
	// memoryHeadroomPref below decides). Stored in bytes — the gate's
	// own unit — so ONE constant is the whole default story and no
	// second unit can drift; the Settings control converts to/from MB
	// for display (MB is the unit a user reasons in, and the pref's
	// value is always a whole MiB). Written by
	// LibraryService.SetMemoryHeadroom (which also re-gates the live
	// budget), read at startup through wireHeadroom and on every
	// setting read — surfaced by GetMemoryHeadroom; the frontend never
	// touches the raw key. 0 = the gate is off (never hold work).
	prefsMemoryHeadroomKey = "memory_headroom"

	// prefsFirstReserveKey is the machine-level "first-job reserve"
	// setting: the starting placeholder of a map render until one is
	// measured, the memory it counts on top of the headroom before it
	// starts beside others (budget.SetFirstReserve). Integer BYTES like the headroom,
	// DEFAULT budget.FirstJobReserve (4 GiB, unset or unreadable ⇒
	// firstReservePref decides). Written by LibraryService.SetFirstReserve,
	// read at startup through wireHeadroom; 0 = no extra reserve.
	prefsFirstReserveKey = "first_job_reserve"

	// The replay-audio fader levels (voice, guns, utility, C4, announcer,
	// footsteps and drops; 0..1, default 0.8) are read and written by the frontend directly
	// through the kvstore service; Go never consumes them, so they have no
	// constant here.
	// The replay-audio starting mutes (mute_voice, mute_guns, mute_utility, mute_c4,
	// mute_announcer, mute_footsteps, mute_drops; booleans, footsteps and drops default true) are frontend-owned
	// too: every replay opens with them, and Settings writes them.
	// The Library's dismissed import-problem mark (library_problems_dismissed: {id, at})
	// is frontend-owned too: read and written through the kvstore service (importproblems.js).

	// prefsAnnotatorUUIDKey is this install's annotator id (a v4 UUID, created on first need by
	// annotatorUUID) and prefsAnnotatorNicknameKey the nickname the annotations are signed with.
	// Both are read and written only by annotator.go; annotation documents are keyed by the UUID.
	prefsAnnotatorUUIDKey     = "annotator_uuid"
	prefsAnnotatorNicknameKey = "annotator_nickname"

	// prefsAudioInputKey is the capture device voice notes and the settings test record from ("" is
	// the system default). Read and written only by voicenoteservice.go.
	prefsAudioInputKey = "audio_input_device"
)

// prefsFilename returns the path of the on-disk prefs file, creating the
// parent directory if needed.
func prefsFilename() string {
	path, err := xdg.ConfigFile(appName + "/prefs.json")
	if err != nil {
		return filepath.Join(xdg.ConfigHome, appName, "prefs.json")
	}
	return path
}

// savedWindowSize returns the persisted window size when both values are
// usable integers in a sane range, else defW x defH. The store decodes JSON
// numbers as float64, so that shape is accepted too; a corrupt or
// out-of-range pref must not break launch.
func savedWindowSize(w, h any, defW, defH int) (int, int) {
	ww, okW := prefInt(w)
	hh, okH := prefInt(h)
	if !okW || !okH || ww < 200 || hh < 200 || ww > 10000 || hh > 10000 {
		return defW, defH
	}
	return ww, hh
}

// prefInt coerces a value read from the prefs store to an int.
func prefInt(v any) (int, bool) {
	switch n := v.(type) {
	case float64:
		if n != math.Trunc(n) {
			return 0, false
		}
		return int(n), true
	case int:
		return n, true
	case int64:
		return int(n), true
	default:
		return 0, false
	}
}

// prefStrings coerces a value read from the prefs store to a string
// slice. ok is false when the value is absent or is not a list of
// strings, so a corrupt pref makes the caller fall back to its default
// instead of breaking the feature. The store round-trips JSON: an array
// arrives as []any of string after a reload and stays []string until
// then — both shapes are accepted.
func prefStrings(v any) ([]string, bool) {
	switch t := v.(type) {
	case []string:
		return t, true
	case []any:
		out := make([]string, 0, len(t))
		for _, e := range t {
			s, ok := e.(string)
			if !ok {
				return nil, false
			}
			out = append(out, s)
		}
		return out, true
	default:
		return nil, false
	}
}

// prefBool coerces a value read from the prefs store to a bool. ok is
// false when the value is absent or is not a boolean, so a caller with a
// non-false default (copy-on-import: unset = COPY) can fall back to it
// instead of reading "corrupt" as "off" — the (value, ok) shape mirrors
// prefInt/prefStrings.
func prefBool(v any) (bool, bool) {
	b, ok := v.(bool)
	return b, ok
}

// copyOnImportPref is library.Options.CopyEnabled wired to the kvstore:
// the copy_on_import pref consulted ONCE PER JOB (process time), so a
// Settings toggle applies to jobs already queued. Unset or corrupt ⇒
// true — the default is copying, and a broken pref must never silently
// stop making backups. The kvstore is internally locked (RWMutex), so
// the worker goroutine may call this while Settings writes.
func copyOnImportPref(kvs *kvstore.KVStoreService) func() bool {
	return func() bool {
		enabled, ok := prefBool(kvs.Get(prefsCopyOnImportKey))
		return !ok || enabled
	}
}

// clampParallelWork folds a requested value into [1, budget.MachineTokens()]
// — the ceiling rule in code for the "parallel work" setting: the UI can
// never offer oversubscription, and a stale value from a bigger machine
// still lands at this machine's bound. budget.SetSize clamps the LIVE
// pool to the same bounds with the same ladder (budget.MachineTokens —
// THE thread ladder, 2026-11-13: rung 1 is Go's execution parallelism
// GOMAXPROCS(0), container-quota aware; rung 3, the single-threaded
// floor, is that helper's n < 1 guard), so the stored pref and the pool
// can never disagree. Never a second spelling of the ladder.
func clampParallelWork(n int) int {
	max := budget.MachineTokens()
	if n < 1 {
		return 1
	}
	if n > max {
		return max
	}
	return n
}

// parallelWorkPref reads the parallel_work pref: the shared work-token
// budget's size — main sizes the budget with it at startup, and
// LibraryService.GetParallelWork reports it as the setting's value.
// Unset or corrupt ⇒ the default (budget.MachineTokens — this machine's
// parallelism); an out-of-range integer clamps into [1, max] instead of
// falling back, so a stale pref from a bigger machine still runs here —
// at this machine's bound. The kvstore is internally locked (RWMutex),
// so any goroutine may call this while Settings writes.
func parallelWorkPref(kvs *kvstore.KVStoreService) int {
	n, ok := prefInt(kvs.Get(prefsParallelWorkKey))
	if !ok {
		return budget.MachineTokens()
	}
	return clampParallelWork(n)
}

// mapTileDetailPref reads the map_tile_detail pref as a detail key (mappack.NormalizeTileDetail): an
// unset, unknown or non-string value is the default. The kvstore is internally locked.
func mapTileDetailPref(kvs *kvstore.KVStoreService) string {
	if kvs == nil {
		return mappack.TileDetailDefault
	}
	key, _ := kvs.Get(prefsMapTileDetailKey).(string)
	return mappack.NormalizeTileDetail(key)
}

// highResRadarPref reads the high_res_radar pref: unset or non-bool is on.
func highResRadarPref(kvs *kvstore.KVStoreService) bool {
	if kvs == nil {
		return true
	}
	on, ok := prefBool(kvs.Get(prefsHighResRadarKey))
	return !ok || on
}

// mapTileDetailHeadless is mapTileDetailPref for the command line, which has no running kvstore: the
// prefs file read on its own (an unreadable file reads as the default).
func mapTileDetailHeadless() string {
	kvs := kvstore.NewWithConfig(&kvstore.Config{Filename: prefsFilename()})
	if err := kvs.Load(); err != nil {
		return mappack.TileDetailDefault
	}
	return mapTileDetailPref(kvs)
}

// cs2DirHeadless is the CS2 install a command-line mode uses: the -cs2 folder when given (it wins), else
// the folder saved in Settings (the manual pref, as the app's own resolution reads it), else auto-detection.
func cs2DirHeadless(flagDir string) string {
	if flagDir != "" {
		return flagDir
	}
	manual := ""
	kvs := kvstore.NewWithConfig(&kvstore.Config{Filename: prefsFilename()})
	if err := kvs.Load(); err == nil {
		manual, _ = kvs.Get(prefsMapPackCS2PathKey).(string)
	}
	return mappack.FindCS2(manual)
}

// memoryHeadroomMaxMB is the ceiling on the "memory headroom" control:
// it exists only to bound a fat-fingered number (any value at or above
// a machine's total RAM already means "never start", which is a legal
// if odd choice — the hint copy says so). The clamp lives in ONE place
// (clampMemoryHeadroom, bytes) and the control's max attr mirrors it
// through GetMemoryHeadroom, so the input can never land outside it.
// 1048576 MB is the byte-identical analogue of the ceiling this setting
// shipped with ([0, 1024] GiB): the UI moved to MB, but the byte
// ceiling (1 TiB) is unchanged, so no stored value changes meaning
// with the unit (owner, 2026-12-07 — "express it in MB, at least
// through the UI").
const memoryHeadroomMaxMB = 1024 * 1024

// clampMemoryHeadroom folds a requested headroom in bytes into
// [0, memoryHeadroomMaxMB<<20] — negative becomes 0 (the gate off)
// instead of an error, mirroring clampParallelWork's "a number out of
// range lands at the nearest bound, never an error".
func clampMemoryHeadroom(v int64) int64 {
	if v < 0 {
		return 0
	}
	if max := int64(memoryHeadroomMaxMB) << 20; v > max {
		return max
	}
	return v
}

// memoryHeadroomPref reads the memory_headroom pref in bytes: the gate
// internal/budget enforces at job start. Unset or corrupt ⇒
// budget.DefaultHeadroom (1 GiB — the owner's spec, and the same
// constant the budget itself defaults to); an out-of-range integer
// clamps into [0, ceiling] instead of falling back, so a stale or
// fat-fingered value degrades to something sane rather than silently
// resetting the setting. The kvstore is internally locked (RWMutex), so
// any goroutine may call this while Settings writes.
func memoryHeadroomPref(kvs *kvstore.KVStoreService) int64 {
	n, ok := prefInt(kvs.Get(prefsMemoryHeadroomKey))
	if !ok {
		return budget.DefaultHeadroom
	}
	return clampMemoryHeadroom(int64(n))
}

// firstReservePref reads the first_job_reserve pref in bytes. Unset or
// corrupt ⇒ budget.FirstJobReserve (4 GiB, the default the budget itself
// uses); a value outside [0, ceiling] clamps like the headroom does.
func firstReservePref(kvs *kvstore.KVStoreService) int64 {
	n, ok := prefInt(kvs.Get(prefsFirstReserveKey))
	if !ok {
		return budget.FirstJobReserve
	}
	return clampMemoryHeadroom(int64(n))
}

// wireHeadroom is the STARTUP half of the budget settings (the
// SetParallelWork precedent's other half): it applies the stored
// headroom and first-job reserve to the live budget, and — when publish
// is non-nil — registers the hold publication that carries
// budget.EventWorkHold to the frontend. Both the app (main) and the
// command line call it once per budget they wire, so both read the same
// settings through this one path; publish is nil where there is no
// frontend to tell (headless), and a nil budget is a no-op (the
// pref-only tests' seam).
func wireHeadroom(b *budget.Budget, kvs *kvstore.KVStoreService, publish func(held int)) {
	b.SetHeadroom(memoryHeadroomPref(kvs))
	b.SetFirstReserve(firstReservePref(kvs))
	if publish != nil {
		b.SetHoldNotify(publish)
	}
}
