package main

import (
	"context"
	"log"
	"sync"

	"github.com/ChristianWSmith/spectra/internal/analytics"
	"github.com/ChristianWSmith/spectra/internal/avatars"
	"github.com/ChristianWSmith/spectra/internal/budget"
	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/extract"
	"github.com/ChristianWSmith/spectra/internal/floorlearn"
	"github.com/ChristianWSmith/spectra/internal/library"
	"github.com/ChristianWSmith/spectra/internal/store"
	"github.com/wailsapp/wails/v3/pkg/services/kvstore"
)

// newImporter is THE importer constructor: the app (main) and the command
// line (-import) both build it here, so the copy pref, the budget's live
// size, the compute lock, the encounter geometry and the after-import hook
// are the same whoever runs the import. emit may be nil (no events);
// afterImport runs once the match is analyzed, before its job is done.
func newImporter(st *store.Store, kvs *kvstore.KVStoreService, b *budget.Budget,
	computeLock *sync.Mutex, emit func(string, any), afterImport func(matchID int64)) *library.Importer {
	return library.New(library.Options{
		Store:             st,
		Parse:             extract.Parse,
		Emit:              emit,
		ParserVersion:     extract.ParserVersion,
		CopyEnabled:       copyOnImportPref(kvs),
		Concurrency:       b.Size,
		ComputeLock:       computeLock,
		Budget:            b,
		AfterImport:       afterImport,
		EncounterGeometry: renderGeometry.WindowOccluder,
		EncounterMapHash:  renderGeometry.ContentHash,
	})
}

// floorOptions is the floor scan's wiring, shared by the app's background
// service and the command line's one pass. busy may be nil (never busy).
func floorOptions(st *store.Store, b *budget.Budget, busy func() bool) floorlearn.Options {
	return floorlearn.Options{
		Store: st, MatchesDir: data.MatchesDir(), FloorsDir: data.RenderGeometryDir(),
		Budget: b, Busy: busy,
		Republish: func(mapName string) error { return library.RepublishMapFloors(st, mapName) },
	}
}

// importFollowUp is the command line's after-import hook: the match's profile
// pictures, fetched now (the app queues them in the background instead). A
// failure is logged and never fails the import.
func importFollowUp(ctx context.Context, st *store.Store, matchID int64) {
	f := avatars.NewFetcher(st, data.AvatarsDir())
	if err := f.RequestMatch(ctx, matchID); err != nil && ctx.Err() == nil {
		log.Printf("avatars: match %d: %v", matchID, err)
	}
}

// floorFollowUp runs one floor scan pass after an import, outside the
// import's work token (the scan takes its own). A failure is logged.
func floorFollowUp(ctx context.Context, st *store.Store, b *budget.Budget) {
	if _, err := floorlearn.Once(ctx, floorOptions(st, b, nil)); err != nil && ctx.Err() == nil {
		log.Printf("floor scan: %v", err)
	}
}

// startLibrary is the start-up every opener of the library runs before it
// reads or writes it: the live analysis fingerprints under the stored rules
// (an upgrade that moved a derivation's Version bumps the metrics it reaches),
// then the replay analysis streams reconcile, so a match whose stream is stale
// is marked pending before Replay can open it. The app (main) and the command
// line (importWith) call it; a failed fingerprint publish is returned, a failed
// reconcile is logged.
func startLibrary(st *store.Store, computeLock *sync.Mutex) error {
	if err := analytics.PublishLiveFingerprints(st); err != nil {
		return err
	}
	if err := library.ReconcileAnalysisStreams(st, computeLock); err != nil {
		log.Printf("replay analysis: reconcile: %v", err)
	}
	return nil
}
