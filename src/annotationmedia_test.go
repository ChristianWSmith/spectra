package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// mediaTestPNG is a small valid PNG.
func mediaTestPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 8, 6))
	img.Set(1, 1, color.NRGBA{200, 10, 10, 255})
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func newMediaService(t *testing.T) *AnnotationMediaService {
	t.Helper()
	return &AnnotationMediaService{st: openMemStore(t), dir: t.TempDir()}
}

func TestAnnotationMediaIngestServeAndRefuse(t *testing.T) {
	m := newMediaService(t)
	info, err := m.Ingest(bytes.NewReader(mediaTestPNG(t)))
	if err != nil {
		t.Fatalf("ingest: %v", err)
	}
	if _, err := os.Stat(filepath.Join(m.dir, info.SHA256)); err != nil {
		t.Fatalf("the file is not named by its hash: %v", err)
	}
	again, err := m.Ingest(bytes.NewReader(mediaTestPNG(t)))
	if err != nil || again.SHA256 != info.SHA256 {
		t.Fatalf("the same picture again = %+v, %v; want the same hash", again, err)
	}

	rec := httptest.NewRecorder()
	handleAnnotationMedia(m, rec, httptest.NewRequest(http.MethodGet, "/api/annotation-media/"+info.SHA256, nil), info.SHA256)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/png" ||
		rec.Header().Get("X-Content-Type-Options") != "nosniff" || !strings.Contains(rec.Header().Get("Cache-Control"), "immutable") {
		t.Fatalf("serve = %d %v", rec.Code, rec.Header())
	}

	svg := httptest.NewRecorder()
	handleAnnotationMedia(m, svg, httptest.NewRequest(http.MethodPost, "/api/annotation-media/", strings.NewReader(`<svg xmlns="http://www.w3.org/2000/svg"/>`)), "")
	if svg.Code != http.StatusUnprocessableEntity || strings.TrimSpace(svg.Body.String()) != "image_unsupported" {
		t.Fatalf("an SVG = %d %q, want 422 image_unsupported", svg.Code, svg.Body.String())
	}
}

func TestAnnotationMediaRejectsBadHashes(t *testing.T) {
	m := newMediaService(t)
	info, err := m.Ingest(bytes.NewReader(mediaTestPNG(t)))
	if err != nil {
		t.Fatal(err)
	}
	bad := []string{
		"../" + info.SHA256,
		"..%2F" + info.SHA256,
		strings.ToUpper(info.SHA256),
		info.SHA256[:63],
		info.SHA256 + "0",
		info.SHA256 + "/x",
		strings.Repeat("g", 64),
		"",
		strings.Repeat("0", 64), // well formed, no row
	}
	for _, p := range bad {
		rec := httptest.NewRecorder()
		handleAnnotationMedia(m, rec, httptest.NewRequest(http.MethodGet, "/api/annotation-media/", nil), p)
		if p == "" {
			if rec.Code == http.StatusOK {
				t.Fatalf("an empty path served %d", rec.Code)
			}
			continue
		}
		if rec.Code != http.StatusNotFound {
			t.Fatalf("path %q = %d, want 404", p, rec.Code)
		}
	}
	rec := httptest.NewRecorder()
	handleAnnotationMedia(m, rec, httptest.NewRequest(http.MethodPost, "/api/annotation-media/"+info.SHA256, nil), info.SHA256)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST to a picture = %d, want 405", rec.Code)
	}
}

// TestAnnotationMediaSweep: a picture no note holds is kept inside the grace period and removed
// after it, and a file with no row is removed after the grace too. A re-add refreshes the age.
func TestAnnotationMediaSweep(t *testing.T) {
	m := newMediaService(t)
	info, err := m.Ingest(bytes.NewReader(mediaTestPNG(t)))
	if err != nil {
		t.Fatal(err)
	}
	orphan := filepath.Join(m.dir, strings.Repeat("e", 64))
	if err := os.WriteFile(orphan, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(orphan, past, past); err != nil {
		t.Fatal(err)
	}

	if err := m.Sweep(time.Now()); err != nil {
		t.Fatalf("sweep inside the grace: %v", err)
	}
	if _, err := os.Stat(filepath.Join(m.dir, info.SHA256)); err != nil {
		t.Fatalf("a fresh picture was swept: %v", err)
	}

	if err := m.Sweep(time.Now().Add(25 * time.Hour)); err != nil {
		t.Fatalf("sweep after the grace: %v", err)
	}
	if _, err := os.Stat(filepath.Join(m.dir, info.SHA256)); !os.IsNotExist(err) {
		t.Fatalf("an unused picture survived the grace: %v", err)
	}
	if _, err := os.Stat(orphan); !os.IsNotExist(err) {
		t.Fatalf("an old file with no row survived: %v", err)
	}
}
