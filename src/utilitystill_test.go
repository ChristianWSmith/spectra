package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/fpview"
	"github.com/ChristianWSmith/spectra/internal/source2"
)

// TestUtilityStillRoute checks the still route over a synthetic .render file
// (no CS2 install): a valid camera returns a PNG with the untextured header,
// and a malformed camera is a 400 before any render.
func TestUtilityStillRoute(t *testing.T) {
	dir := t.TempDir()
	wall := source2.Mesh{
		Min:       source2.Vec3{200, -100, 0},
		Max:       source2.Vec3{200, 100, 128},
		Vertices:  []source2.Vec3{{200, -100, 0}, {200, 100, 0}, {200, 0, 128}},
		Triangles: []source2.Triangle{{0, 1, 2}},
	}
	var buf bytes.Buffer
	if err := source2.WriteMeshes(&buf, []source2.Mesh{wall}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "testmap.render"), buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	svc := fpview.NewService(dir, nil)

	ok := httptest.NewRecorder()
	handleUtilityStill(svc, ok, httptest.NewRequest(http.MethodGet, "/api/utility-still/testmap?x=0&y=0&z=0&yaw=0&pitch=0&crouched=1", nil), "testmap")
	if ok.Code != http.StatusOK {
		t.Fatalf("valid still: status %d, body %q", ok.Code, ok.Body.String())
	}
	if ct := ok.Header().Get("Content-Type"); ct != "image/png" {
		t.Fatalf("content type %q, want image/png", ct)
	}
	if got := ok.Header().Get("X-Utility-Still-Textured"); got != "false" {
		t.Fatalf("textured header %q, want false (no install)", got)
	}

	bad := httptest.NewRecorder()
	handleUtilityStill(svc, bad, httptest.NewRequest(http.MethodGet, "/api/utility-still/testmap?x=nope&y=0&z=0&yaw=0&pitch=0", nil), "testmap")
	if bad.Code != http.StatusBadRequest {
		t.Fatalf("bad query: status %d, want 400", bad.Code)
	}

	missing := httptest.NewRecorder()
	handleUtilityStill(svc, missing, httptest.NewRequest(http.MethodGet, "/api/utility-still/nomap?x=0&y=0&z=0&yaw=0&pitch=0", nil), "nomap")
	if missing.Code != http.StatusNotFound {
		t.Fatalf("missing map: status %d, want 404", missing.Code)
	}
}
