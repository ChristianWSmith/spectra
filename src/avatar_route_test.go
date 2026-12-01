package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// TestServeAvatarFileServesExistingPicture: /api/avatars/<steam>.jpg serves
// the stored picture with its image content type.
func TestServeAvatarFileServesExistingPicture(t *testing.T) {
	dir := t.TempDir()
	const name = "76561198000000001.jpg"
	if err := os.WriteFile(filepath.Join(dir, name), []byte("jpegbytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	serveAvatarFile(rec, httptest.NewRequest("GET", "/api/avatars/"+name, nil), dir, name)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "image/jpeg" {
		t.Fatalf("Content-Type = %q, want image/jpeg", ct)
	}
	if rec.Body.String() != "jpegbytes" {
		t.Fatalf("body = %q, want the stored picture", rec.Body.String())
	}
}

// TestServeAvatarFileMissingIs404: a player with no picture gets 404, and a
// name outside the whitelist is 404 too.
func TestServeAvatarFileMissingIs404(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"76561198000000009.png", "../etc.jpg"} {
		rec := httptest.NewRecorder()
		serveAvatarFile(rec, httptest.NewRequest("GET", "/api/avatars/"+name, nil), dir, name)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%q: status = %d, want 404", name, rec.Code)
		}
	}
}
