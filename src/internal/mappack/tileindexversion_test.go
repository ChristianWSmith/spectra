package mappack

import (
	"os"
	"path/filepath"
	"testing"
)

// writeTileSet lays out root/<map>/<section>/index.json (the map-renders folder) with the given document.
func writeTileSet(t *testing.T, root, mapName, doc string) string {
	t.Helper()
	dir := filepath.Join(root, mapName, "default")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "index.json"), []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(dir, "index.json")
}

// A set of another index version is an unusable set: the map has no complete
// render, and the index file is left byte-identical.
func TestRenderUppRefusesOtherIndexVersion(t *testing.T) {
	root := t.TempDir()
	doc := `{"version":2,"tile":1024,"upp":4.5,"width":1,"height":1,"levels":1,"have":[[]]}`
	path := writeTileSet(t, root, "de_test", doc)
	if upp, ok := RenderUpp(root, "de_test"); ok {
		t.Fatalf("RenderUpp = %v, true for a version-2 set; want no usable render", upp)
	}
	b, err := os.ReadFile(path)
	if err != nil || string(b) != doc {
		t.Fatalf("index.json changed: %v", err)
	}
}

// A set with no version key reads as 1, so its render is usable.
func TestRenderUppMissingVersionReadsAsOne(t *testing.T) {
	root := t.TempDir()
	writeTileSet(t, root, "de_test", `{"tile":1024,"upp":4.5,"width":1,"height":1,"levels":1,"have":[[]]}`)
	upp, ok := RenderUpp(root, "de_test")
	if !ok || upp != 4.5 {
		t.Fatalf("RenderUpp = %v, %v; want 4.5, true", upp, ok)
	}
}
