package main

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/store"
)

func fileDigest(t *testing.T, path string) [32]byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return sha256.Sum256(b)
}

// damagedLibrary builds a library, then overwrites its database header
// with garbage (the unrecoverable shape) and returns the path plus the
// refusal Open gives for it. A matches directory beside it must survive.
func damagedLibrary(t *testing.T) (dbPath string, refusal error) {
	t.Helper()
	dir := t.TempDir()
	dbPath = filepath.Join(dir, "spectra.db")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("baseline open: %v", err)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("baseline close: %v", err)
	}
	if err := os.WriteFile(dbPath, bytes.Repeat([]byte("garbage "), 512), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "matches"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "matches", "m.bin"), []byte("demo"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, refusal = store.Open(dbPath)
	if !errors.Is(refusal, store.ErrLibraryUnrecoverable) {
		t.Fatalf("damaged library opened with %v; want an unrecoverable refusal", refusal)
	}
	return dbPath, refusal
}

func TestLibraryHealthReportsTheRefusal(t *testing.T) {
	dbPath, refusal := damagedLibrary(t)
	h := (&LibraryStatusService{dbPath: dbPath, reason: refusal}).GetLibraryHealth()
	if h.OK || !h.CanReset || h.Restart {
		t.Fatalf("health = %+v; want corrupted with reset offered", h)
	}
	if h.Message != "Library is corrupted" || h.Detail != refusal.Error() {
		t.Fatalf("health message/detail = %q / %q", h.Message, h.Detail)
	}
	healthy := (&LibraryStatusService{dbPath: dbPath}).GetLibraryHealth()
	if !healthy.OK {
		t.Fatalf("healthy library reported %+v", healthy)
	}
}

func TestResetLibraryRequiresTheConfirmToken(t *testing.T) {
	dbPath, refusal := damagedLibrary(t)
	before := fileDigest(t, dbPath)
	svc := &LibraryStatusService{dbPath: dbPath, reason: refusal}
	if err := svc.ResetLibrary(""); err == nil {
		t.Fatal("reset without the confirm token succeeded")
	}
	if err := svc.ResetLibrary("yes"); err == nil {
		t.Fatal("reset with a wrong token succeeded")
	}
	if fileDigest(t, dbPath) != before {
		t.Fatal("a refused reset changed the database")
	}
	if matches, _ := filepath.Glob(dbPath + ".corrupt-*"); len(matches) != 0 {
		t.Fatalf("a refused reset moved files aside: %v", matches)
	}
}

func TestResetLibraryRenamesAsideAndCreatesAFreshLibrary(t *testing.T) {
	dbPath, refusal := damagedLibrary(t)
	before := fileDigest(t, dbPath)
	matchesFile := filepath.Join(filepath.Dir(dbPath), "matches", "m.bin")
	svc := &LibraryStatusService{dbPath: dbPath, reason: refusal}
	if err := svc.ResetLibrary(resetLibraryToken); err != nil {
		t.Fatalf("reset: %v", err)
	}
	aside, _ := filepath.Glob(dbPath + ".corrupt-*")
	if len(aside) != 1 {
		t.Fatalf("aside files = %v; want exactly one renamed database", aside)
	}
	if fileDigest(t, aside[0]) != before {
		t.Fatal("the renamed file is not the damaged bytes (it was altered or replaced)")
	}
	if fileDigest(t, matchesFile) != sha256.Sum256([]byte("demo")) {
		t.Fatal("the matches directory changed")
	}
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("a second open after reset failed: %v", err)
	}
	_ = st.Close()
	h := svc.GetLibraryHealth()
	if h.OK || !h.Restart || h.CanReset {
		t.Fatalf("health after reset = %+v; want restart-required", h)
	}
	if err := svc.ResetLibrary(resetLibraryToken); err == nil {
		t.Fatal("a second reset in the same process succeeded")
	}
}

func TestResetLibraryRefusesAHealthyLibrary(t *testing.T) {
	dbPath, _ := damagedLibrary(t)
	svc := &LibraryStatusService{dbPath: dbPath}
	if err := svc.ResetLibrary(resetLibraryToken); err == nil {
		t.Fatal("reset of a healthy library succeeded")
	}
}

func TestRenameLibraryAsideCollisionSuffixNeverDeletes(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "spectra.db")
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	stamp := "corrupt-20261221-100000"
	for _, name := range []string{"spectra.db", "spectra.db." + stamp} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	moved, err := store.RenameLibraryAside(dbPath, now)
	if err != nil {
		t.Fatalf("rename aside: %v", err)
	}
	if len(moved) != 1 || filepath.Base(moved[0]) != "spectra.db."+stamp+"-2" {
		t.Fatalf("moved = %v; want the -2 collision name", moved)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "spectra.db."+stamp)); err != nil || string(b) != "spectra.db."+stamp {
		t.Fatal("an existing aside file was overwritten")
	}
	if _, err := os.Stat(dbPath); !os.IsNotExist(err) {
		t.Fatal("the database was not moved")
	}
}

func TestDegradedAssetHandlerAnswers503ForAPIRoutes(t *testing.T) {
	bundledHits := 0
	h := degradedAssetHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bundledHits++
		w.WriteHeader(http.StatusOK)
	}))
	for _, path := range []string{"/api/export/library.db", "/api/mappack/de_dust2/loading.png", "/api/sidecar/1/x", "/api/avatars/1"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusServiceUnavailable {
			t.Errorf("%s: status %d; want 503", path, rec.Code)
		}
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusOK || bundledHits != 1 {
		t.Errorf("bundled frontend not served: status %d, hits %d", rec.Code, bundledHits)
	}
}

func TestStoreRoutesWithoutAStoreDoNotPanic(t *testing.T) {
	rec := httptest.NewRecorder()
	handleExportLibraryDB(nil, rec, httptest.NewRequest(http.MethodGet, "/api/export/library.db", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("handleExportLibraryDB without a store: %d; want 503", rec.Code)
	}
	rec = httptest.NewRecorder()
	handleExport(nil, rec, httptest.NewRequest(http.MethodGet, "/api/export/library.db", nil), "library.db")
	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("handleExport without a store: %d; want 503", rec.Code)
	}
	rec = httptest.NewRecorder()
	handleMapPack(nil, rec, httptest.NewRequest(http.MethodGet, "/api/mappack/de_dust2/logo.svg", nil), "de_dust2/logo.svg")
	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("handleMapPack without a library service: %d; want 503", rec.Code)
	}
	if err := requireStore(nil); !errors.Is(err, ErrLibraryUnavailable) {
		t.Errorf("requireStore(nil) = %v; want ErrLibraryUnavailable", err)
	}
	if !strings.Contains(ErrLibraryUnavailable.Error(), "unavailable") {
		t.Error("ErrLibraryUnavailable has no user-facing wording")
	}
}

// A library of another version is not damaged: the health snapshot says
// so, offers no reset, and a reset call is refused without touching a file.
func TestLibraryVersionIsNotOfferedAReset(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "spectra.db")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("baseline open: %v", err)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("baseline close: %v", err)
	}
	raw, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`PRAGMA user_version = 2`); err != nil {
		t.Fatal(err)
	}
	_ = raw.Close()
	before := fileDigest(t, dbPath)

	_, refusal := store.Open(dbPath)
	if !errors.Is(refusal, store.ErrLibraryVersion) {
		t.Fatalf("Open = %v; want ErrLibraryVersion", refusal)
	}
	svc := &LibraryStatusService{dbPath: dbPath, reason: refusal}
	h := svc.GetLibraryHealth()
	if h.OK || h.CanReset || h.Restart || !h.Version {
		t.Fatalf("health = %+v; want a version notice with no reset", h)
	}
	if err := svc.ResetLibrary(resetLibraryToken); err == nil {
		t.Fatal("reset of a newer library succeeded")
	}
	if fileDigest(t, dbPath) != before {
		t.Fatal("the newer library was changed")
	}
	if _, err := os.Stat(dbPath); err != nil {
		t.Fatalf("the library was moved aside: %v", err)
	}
}
