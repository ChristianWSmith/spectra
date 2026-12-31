package main

import (
	"archive/zip"
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/annotation"
)

// bundleTestNotes saves two notes on the match that hold the same picture, under a nickname, and
// returns the service and the picture's hash.
func bundleTestNotes(t *testing.T, content string) (*AnnotationService, *AnnotationMediaService, int64, string) {
	t.Helper()
	st := openMemStore(t)
	id := annotationTestMatch(t, st, "bundle-"+content, bundleTestHash)
	kvs := testPrefs(t)
	if _, err := (&AppService{kvs: kvs}).SetAnnotatorNickname("Ann"); err != nil {
		t.Fatalf("SetAnnotatorNickname: %v", err)
	}
	media := &AnnotationMediaService{st: st, dir: t.TempDir()}
	pic, err := media.Ingest(bytes.NewReader(mediaTestPNG(t)))
	if err != nil {
		t.Fatalf("Ingest: %v", err)
	}
	svc := &AnnotationService{st: st, kvs: kvs, pics: media}
	if _, err := svc.SaveAnnotationRecord(id, "", 100, "first", annotationTestMarks, []string{pic.SHA256}, nil); err != nil {
		t.Fatalf("save first: %v", err)
	}
	if _, err := svc.SaveAnnotationRecord(id, "", 200, "", "[]", []string{pic.SHA256}, nil); err != nil {
		t.Fatalf("save second: %v", err)
	}
	return svc, media, id, pic.SHA256
}

// TestExportBundleWritesTheNotes: the export lands at the chosen path as a zip with the document
// and the picture once, and leaves no temporary file beside it.
func TestExportBundleWritesTheNotes(t *testing.T) {
	svc, media, id, sha := bundleTestNotes(t, "export")
	dest := filepath.Join(t.TempDir(), "notes.spectra-annot")
	if err := svc.ExportBundle(id, dest); err != nil {
		t.Fatalf("ExportBundle: %v", err)
	}
	data, err := os.ReadFile(dest)
	if err != nil {
		t.Fatalf("read export: %v", err)
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("export is not a zip: %v", err)
	}
	names := map[string]bool{}
	for _, f := range zr.File {
		names[f.Name] = true
	}
	for _, want := range []string{annotation.BundleManifestName, annotation.BundleDocumentName, annotation.BundleMediaPrefix + sha} {
		if !names[want] {
			t.Fatalf("export holds %v, not %s", names, want)
		}
	}
	if len(zr.File) != 3 {
		t.Fatalf("export holds %d entries, want 3 (the picture once)", len(zr.File))
	}
	if strings.Contains(string(data), media.dir) {
		t.Fatal("the export holds a local path")
	}
	entries, _ := os.ReadDir(filepath.Dir(dest))
	if len(entries) != 1 {
		t.Fatalf("the directory holds %d files, want only the export", len(entries))
	}
}

// TestExportBundleWithNoNotesIsRefused: a match with no notes refuses as no_notes and writes nothing.
func TestExportBundleWithNoNotesIsRefused(t *testing.T) {
	st := openMemStore(t)
	id := annotationTestMatch(t, st, "bundle-empty", bundleTestHash)
	svc := &AnnotationService{st: st, kvs: testPrefs(t), pics: &AnnotationMediaService{dir: t.TempDir()}}
	dest := filepath.Join(t.TempDir(), "notes.spectra-annot")
	err := svc.ExportBundle(id, dest)
	var ref *annotation.Refusal
	if !errors.As(err, &ref) || ref.Code != annotation.CodeNoNotes {
		t.Fatalf("export with no notes = %v, want no_notes", err)
	}
	if _, statErr := os.Stat(dest); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("a refused export wrote %s", dest)
	}
}

// TestExportBundleMissingPictureLeavesNoFile: a picture with no file fails the export cleanly; the
// destination is not created and no temporary file is left behind.
func TestExportBundleMissingPictureLeavesNoFile(t *testing.T) {
	svc, media, id, sha := bundleTestNotes(t, "missing")
	if err := os.Remove(filepath.Join(media.dir, sha)); err != nil {
		t.Fatalf("remove picture: %v", err)
	}
	dir := t.TempDir()
	dest := filepath.Join(dir, "notes.spectra-annot")
	err := svc.ExportBundle(id, dest)
	if !errors.Is(err, annotation.ErrBundleMediaMissing) {
		t.Fatalf("export with a missing picture = %v, want ErrBundleMediaMissing", err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 0 {
		t.Fatalf("a failed export left %d files", len(entries))
	}
}

// bundleTestHash is a content hash in the form the store keeps (64 lowercase hex digits).
var bundleTestHash = strings.Repeat("ab", 32)
