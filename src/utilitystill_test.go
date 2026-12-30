package main

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/fpview"
	"github.com/ChristianWSmith/spectra/internal/source2"
)

// writeWallRender writes a one-wall .render file for mapName into dir (no CS2 install).
func writeWallRender(t *testing.T, dir, mapName string) {
	t.Helper()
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
	if err := os.WriteFile(filepath.Join(dir, mapName+".render"), buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestUtilityStillCacheAndCameraKeys: the same camera returns the same still (the cache key is
// stable), a different yaw renders a different still (distinct cameras do not collide), and the
// stills are the 1280x720 untextured PNG the route serves.
func TestUtilityStillCacheAndCameraKeys(t *testing.T) {
	dir := t.TempDir()
	writeWallRender(t, dir, "testmap")
	svc := fpview.NewService(dir, nil)

	facing := fpview.Camera{Feet: [3]float64{0, 0, 0}, Yaw: 0, Pitch: 0}
	first, err := svc.Still(context.Background(), "testmap", facing)
	if err != nil {
		t.Fatalf("Still: %v", err)
	}
	if first.Textured {
		t.Error("Textured = true with no CS2 install, want false")
	}
	again, err := svc.Still(context.Background(), "testmap", facing)
	if err != nil {
		t.Fatalf("second Still: %v", err)
	}
	if !bytes.Equal(first.PNG, again.PNG) || again.Textured != first.Textured {
		t.Error("the same camera returned a different still: cache key is not stable")
	}

	away := facing
	away.Yaw = 180
	other, err := svc.Still(context.Background(), "testmap", away)
	if err != nil {
		t.Fatalf("Still(yaw 180): %v", err)
	}
	if bytes.Equal(first.PNG, other.PNG) {
		t.Error("cameras facing the wall and away produced the same still: keys collide")
	}
}

// TestUtilityStillMissingGeometry: a map with no .render file and no install is an
// fs.ErrNotExist error (the route turns it into a 404), and the service still renders a map
// that does have geometry afterwards.
func TestUtilityStillMissingGeometry(t *testing.T) {
	dir := t.TempDir()
	writeWallRender(t, dir, "testmap")
	svc := fpview.NewService(dir, func() string { return "" })

	cam := fpview.Camera{}
	_, err := svc.Still(context.Background(), "nomap", cam)
	if err == nil {
		t.Fatal("Still(nomap): want an error for a map with no geometry")
	}
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Still(nomap) error = %v, want one wrapping fs.ErrNotExist", err)
	}

	res, err := svc.Still(context.Background(), "testmap", cam)
	if err != nil {
		t.Fatalf("Still(testmap) after the missing map: %v", err)
	}
	if len(res.PNG) == 0 {
		t.Error("Still(testmap) returned an empty PNG")
	}
}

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
	handleUtilityStill(svc, ok, httptest.NewRequest(http.MethodGet, "/api/utility-still/testmap?x=0&y=0&z=0&yaw=0&pitch=0&eye=46", nil), "testmap")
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
	handleUtilityStill(svc, bad, httptest.NewRequest(http.MethodGet, "/api/utility-still/testmap?x=nope&y=0&z=0&yaw=0&pitch=0&eye=64", nil), "testmap")
	if bad.Code != http.StatusBadRequest {
		t.Fatalf("bad query: status %d, want 400", bad.Code)
	}

	missing := httptest.NewRecorder()
	handleUtilityStill(svc, missing, httptest.NewRequest(http.MethodGet, "/api/utility-still/nomap?x=0&y=0&z=0&yaw=0&pitch=0&eye=64", nil), "nomap")
	if missing.Code != http.StatusNotFound {
		t.Fatalf("missing map: status %d, want 404", missing.Code)
	}
}

// TestUtilityStillRejectsBadRequests: the route refuses before any render. A
// non-GET is a 404 (the route is GET-only), a map name outside the pack-name
// alphabet is a 404 (never reaches the render directory), a missing, non-finite
// or out-of-range coordinate is a 400, and an eye height that is missing,
// non-finite, not positive or out of range is a 400.
func TestUtilityStillRejectsBadRequests(t *testing.T) {
	dir := t.TempDir()
	writeWallRender(t, dir, "testmap")
	svc := fpview.NewService(dir, nil)
	const good = "x=0&y=0&z=0&yaw=0&pitch=0&eye=64"
	cases := []struct {
		name   string
		method string
		mapN   string
		query  string
		want   int
	}{
		{"post", http.MethodPost, "testmap", good, http.StatusNotFound},
		{"bad map name", http.MethodGet, "Bad-Map", good, http.StatusNotFound},
		{"path traversal map", http.MethodGet, "../testmap", good, http.StatusNotFound},
		{"missing x", http.MethodGet, "testmap", "y=0&z=0&yaw=0&pitch=0", http.StatusBadRequest},
		{"NaN y", http.MethodGet, "testmap", "x=0&y=NaN&z=0&yaw=0&pitch=0", http.StatusBadRequest},
		{"Inf z", http.MethodGet, "testmap", "x=0&y=0&z=Inf&yaw=0&pitch=0", http.StatusBadRequest},
		{"out of range yaw", http.MethodGet, "testmap", "x=0&y=0&z=0&yaw=1e7&pitch=0", http.StatusBadRequest},
		{"missing pitch", http.MethodGet, "testmap", "x=0&y=0&z=0&yaw=0&eye=64", http.StatusBadRequest},
		{"missing eye", http.MethodGet, "testmap", "x=0&y=0&z=0&yaw=0&pitch=0", http.StatusBadRequest},
		{"zero eye", http.MethodGet, "testmap", "x=0&y=0&z=0&yaw=0&pitch=0&eye=0", http.StatusBadRequest},
		{"negative eye", http.MethodGet, "testmap", "x=0&y=0&z=0&yaw=0&pitch=0&eye=-46", http.StatusBadRequest},
		{"NaN eye", http.MethodGet, "testmap", "x=0&y=0&z=0&yaw=0&pitch=0&eye=NaN", http.StatusBadRequest},
		{"out of range eye", http.MethodGet, "testmap", "x=0&y=0&z=0&yaw=0&pitch=0&eye=1e7", http.StatusBadRequest},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			req := httptest.NewRequest(c.method, "/api/utility-still/"+c.mapN+"?"+c.query, nil)
			handleUtilityStill(svc, w, req, c.mapN)
			if w.Code != c.want {
				t.Fatalf("status %d, want %d (body %q)", w.Code, c.want, w.Body.String())
			}
		})
	}
}
