package encounter

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// writeGeometry writes a map's render and door files with the given contents.
func writeGeometry(t *testing.T, dir, name, render, doors string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name+".render"), []byte(render), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name+".doors"), []byte(doors), 0o644); err != nil {
		t.Fatal(err)
	}
}

// The content hash follows the bytes, not the file stamps: a rewrite with the
// same content keeps the hash, a content change moves it, and a render/doors
// swap (same bytes, other file) moves it too.
func TestGeometryContentHashFollowsContent(t *testing.T) {
	dir := t.TempDir()
	writeGeometry(t, dir, "de_test", "render-a", "doors-a")
	base, err := GeometryContentHash(dir, "de_test")
	if err != nil {
		t.Fatalf("GeometryContentHash: %v", err)
	}
	writeGeometry(t, dir, "de_test", "render-a", "doors-a")
	touched := time.Now().Add(time.Hour)
	if err := os.Chtimes(filepath.Join(dir, "de_test.render"), touched, touched); err != nil {
		t.Fatal(err)
	}
	if again, _ := GeometryContentHash(dir, "de_test"); again != base {
		t.Errorf("same bytes, new mtime: hash %s, want %s", again, base)
	}
	writeGeometry(t, dir, "de_test", "render-b", "doors-a")
	if changed, _ := GeometryContentHash(dir, "de_test"); changed == base {
		t.Error("changed render bytes kept the hash")
	}
	writeGeometry(t, dir, "de_test", "doors-a", "render-a")
	if swapped, _ := GeometryContentHash(dir, "de_test"); swapped == base {
		t.Error("swapped render and doors kept the hash (the parts are not separated)")
	}
}

// A map with no doors file hashes as a map with no doors (distinct from an
// empty doors file); a missing render file is an error.
func TestGeometryContentHashMissingFileFails(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "de_test.render"), []byte("r"), 0o644); err != nil {
		t.Fatal(err)
	}
	noDoors, err := GeometryContentHash(dir, "de_test")
	if err != nil {
		t.Fatalf("GeometryContentHash with no doors file: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "de_test.doors"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if empty, _ := GeometryContentHash(dir, "de_test"); empty == noDoors {
		t.Error("an empty doors file hashed the same as no doors file")
	}
	if _, err := GeometryContentHash(dir, "missing"); err == nil {
		t.Fatal("GeometryContentHash with no render file = nil error")
	}
}

// ContentHash reads through the cache directory and tracks a rewrite.
func TestGeometryCacheContentHashTracksRewrite(t *testing.T) {
	dir := t.TempDir()
	writeGeometry(t, dir, "de_test", "render-a", "doors-a")
	c := NewGeometryCache(func() string { return dir })
	first, err := c.ContentHash("de_test")
	if err != nil {
		t.Fatalf("ContentHash: %v", err)
	}
	if again, _ := c.ContentHash("de_test"); again != first {
		t.Fatalf("memoized hash %s, want %s", again, first)
	}
	writeGeometry(t, dir, "de_test", "render-b", "doors-a")
	if rewritten, _ := c.ContentHash("de_test"); rewritten == first {
		t.Error("a rewritten map kept its memoized hash")
	}
}
