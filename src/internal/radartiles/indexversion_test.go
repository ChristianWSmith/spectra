package radartiles

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A set written by this code carries version 1 in index.json.
func TestIndexVersionWritten(t *testing.T) {
	dir := t.TempDir()
	if err := writeIndex(dir, &Index{Tile: TileSize, Upp: 1, Levels: 1, Have: [][]string{{}}}); err != nil {
		t.Fatalf("writeIndex: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "index.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"version":1`) {
		t.Fatalf("index.json lacks version 1: %s", raw)
	}
	if err := CheckIndexVersion(raw); err != nil {
		t.Fatalf("a version-1 index refused: %v", err)
	}
}

// An index without the key reads as 1; another number is an unusable set with a reason.
func TestCheckIndexVersion(t *testing.T) {
	if err := CheckIndexVersion([]byte(`{"tile":1024,"upp":1}`)); err != nil {
		t.Fatalf("missing version refused: %v", err)
	}
	for _, doc := range []string{`{"version":1}`, `{"version":2}`, `{"version":0}`} {
		err := CheckIndexVersion([]byte(doc))
		switch doc {
		case `{"version":1}`:
			if err != nil {
				t.Fatalf("%s refused: %v", doc, err)
			}
		default:
			if !errors.Is(err, ErrIndexVersion) {
				t.Fatalf("%s: err = %v, want ErrIndexVersion", doc, err)
			}
		}
	}
}
