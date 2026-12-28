package main

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/ChristianWSmith/spectra/internal/store"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/services/kvstore"
)

// Degraded start: when the library files are damaged in a way the store
// refuses to open (store.ErrLibraryUnrecoverable), the app still starts.
// There is no store object in this mode, so nothing reads or writes the
// library: only the store-free services are registered (the app service,
// prefs, the updater and LibraryStatusService), the asset server answers
// every /api/ route with 503, and the frontend shows the corrupted-library
// panel with a reset. The reset renames the damaged files aside (it never
// deletes them) and creates a fresh library; the running process keeps
// the degraded services, so the user restarts Spectra to use the new one.

// ErrLibraryUnavailable is the typed refusal for a library-backed request
// while no library is open. Store-dependent services must return it (via
// requireStore) rather than dereference a nil store.
var ErrLibraryUnavailable = errors.New("the library is unavailable until Spectra restarts")

// resetLibraryToken is the confirmation ResetLibrary requires. The
// frontend sends it only after the user confirms the reset dialog, so a
// stray call cannot move the library aside.
const resetLibraryToken = "RESET LIBRARY"

// requireStore is the single guard every store-dependent path uses: it
// refuses with ErrLibraryUnavailable when no library is open.
func requireStore(st *store.Store) error {
	if st == nil {
		return ErrLibraryUnavailable
	}
	return nil
}

// LibraryHealth is what the frontend asks before it reads the library.
// OK is true for a healthy library. In a degraded start Message is the
// short headline, Detail the underlying refusal, CanReset whether the
// reset action is offered, and Restart that a reset finished and the app
// must restart to use the new library.
type LibraryHealth struct {
	OK       bool   `json:"ok"`
	Message  string `json:"message"`
	Detail   string `json:"detail"`
	CanReset bool   `json:"canReset"`
	Restart  bool   `json:"restart"`
	// Version is true when the library was written by another Spectra
	// version (store.ErrLibraryVersion): the panel says so, offers no reset.
	Version bool `json:"version"`
}

// LibraryStatusService reports the library's health and performs the
// reset. It is store-free and registered in both modes: with reason nil
// it reports a healthy library and refuses to reset it.
type LibraryStatusService struct {
	dbPath string
	reason error // the Open refusal in a degraded start; nil when healthy

	mu    sync.Mutex
	reset bool // a reset completed in this process
}

// GetLibraryHealth reports whether the library opened. In a degraded start
// it carries the refusal the store gave, for the panel to show.
func (s *LibraryStatusService) GetLibraryHealth() LibraryHealth {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case s.reason == nil:
		return LibraryHealth{OK: true}
	case errors.Is(s.reason, store.ErrLibraryVersion):
		return LibraryHealth{Message: "Library from another version", Detail: s.reason.Error(), Version: true}
	case s.reset:
		return LibraryHealth{Message: "Library reset", Detail: s.reason.Error(), Restart: true}
	default:
		return LibraryHealth{Message: "Library is corrupted", Detail: s.reason.Error(), CanReset: true}
	}
}

// ResetLibrary moves the damaged library files aside (renamed to
// "*.corrupt-<time>", never deleted), then opens and closes a fresh
// library to prove it can be created. It requires the confirmation token
// and a degraded start, and it does not swap the running services: the
// user restarts Spectra afterwards.
func (s *LibraryStatusService) ResetLibrary(confirm string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.reason == nil {
		return errors.New("the library is not damaged; there is nothing to reset")
	}
	if s.reset {
		return errors.New("the library was already reset; restart Spectra to use it")
	}
	if errors.Is(s.reason, store.ErrLibraryVersion) {
		return errors.New("the library was made by a different version of Spectra and is not reset; update Spectra to open it")
	}
	if confirm != resetLibraryToken {
		return errors.New("the reset was not confirmed")
	}
	moved, err := store.RenameLibraryAside(s.dbPath, time.Now())
	for _, p := range moved {
		log.Printf("spectra: library file moved aside: %s", p)
	}
	if err != nil {
		return fmt.Errorf("couldn't move the damaged library aside: %w", err)
	}
	st, err := store.Open(s.dbPath)
	if err != nil {
		return fmt.Errorf("the damaged files were moved aside, but a new library couldn't be created: %w", err)
	}
	if err := st.Close(); err != nil {
		return fmt.Errorf("the new library was created but didn't close cleanly: %w", err)
	}
	s.reset = true
	return nil
}

// degradedAssetHandler serves the bundled frontend and answers every API
// route with 503: no route in a degraded start has a library behind it.
func degradedAssetHandler(bundled http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			http.Error(w, ErrLibraryUnavailable.Error(), http.StatusServiceUnavailable)
			return
		}
		bundled.ServeHTTP(w, r)
	})
}

// runDegraded starts the app with no library: the store-free services
// and the bundled frontend, whose first screen is the corrupted-library
// panel. It returns when the window closes.
func runDegraded(kvs *kvstore.KVStoreService, width, height int, reason error, dbPath string) error {
	lib := &LibraryStatusService{dbPath: dbPath, reason: reason}
	svc := &AppService{kvs: kvs}
	app := application.New(application.Options{
		Name:        appName,
		Description: "A powerful, feature-rich CS2 demo viewer and match analysis toolkit.",
		Services: []application.Service{
			application.NewService(kvs),
			application.NewService(svc),
			application.NewService(lib),
		},
		Assets: application.AssetOptions{
			Handler: degradedAssetHandler(application.AssetFileServerFS(assets)),
		},
		Windows: application.WindowsOptions{
			WebviewUserDataPath: webviewUserDataPath(),
		},
	})
	svc.app = app
	initUpdater(app)
	svc.upd = newUpdateFlow(app, version)
	app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:      windowTitle,
		Width:      width,
		Height:     height,
		MinWidth:   minWindowWidth,
		MinHeight:  minWindowHeight,
		URL:        initialURL(os.Getenv("SPECTRA_START_HASH")),
		StartState: windowStartState(os.Getenv("SPECTRA_WINDOW_FULLSCREEN")),
	})
	svc.maybeCheckForUpdates()
	return app.Run()
}
