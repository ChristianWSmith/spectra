package sidecar_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// replaySidecarPath is the import path of the replay sidecar package.
const replaySidecarPath = "github.com/ChristianWSmith/spectra/internal/sidecar"

// replayBoundary names every source file allowed to import the replay sidecar,
// with the reason. The rule is one-to-one: the replay sidecar serves Replay and
// nothing else reads it. Only Replay-serving code and the writer that produces
// the file at import may import it; every analysis reader uses the analysis
// sidecar (internal/asidecar). Files are named, not packages, so a new importer
// in an allowed package still fails. Paths are relative to the module root
// (src/).
var replayBoundary = map[string]string{
	// Replay-serving: the HTTP route that serves Replay's frontend streams.
	"main.go": "sidecar HTTP route for Replay (meta, doors, fires, tracks, smoke voxels)",
	// Replay-serving: voice plays only during Replay.
	"voiceservice.go": "voice playback for Replay",
	// Writer: the import path writes the replay sidecar (writing is allowed).
	"internal/library/library.go": "writes the replay sidecar at import",
	// Tests of the Replay-serving and writer code above.
	"perf_dev_test.go":                             "voice reader test (Replay)",
	"voicepcm_test.go":                             "voice reader test (Replay)",
	"voiceservice_test.go":                         "voice service test (Replay)",
	"internal/library/library_test.go":             "checks the replay sidecar the writer produces",
	"internal/library/voice_test.go":               "checks the voice stream the writer produces",
	"internal/integration/replay_test.go":          "replay sidecar golden round trip",
	"internal/integration/asidecar_golden_test.go": "checks the replay sidecar is unchanged by the analysis capture",
}

// TestReplaySidecarImportersAreReplayOnly walks every Go file in the module and
// fails when a file outside replayBoundary imports the replay sidecar, or when
// a listed file no longer does (a stale entry).
func TestReplaySidecarImportersAreReplayOnly(t *testing.T) {
	root := filepath.Join("..", "..")
	importers := map[string]bool{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			name := d.Name()
			if path != root && (strings.HasPrefix(name, ".") || name == "frontend" || name == "node_modules" || name == "testdata") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, imp := range f.Imports {
			p, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				return err
			}
			if p == replaySidecarPath {
				rel, err := filepath.Rel(root, path)
				if err != nil {
					return err
				}
				importers[filepath.ToSlash(rel)] = true
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk module: %v", err)
	}
	if len(importers) == 0 {
		t.Fatal("found no importers of the replay sidecar: the walk did not reach the module")
	}
	for file := range importers {
		if _, ok := replayBoundary[file]; !ok {
			t.Errorf("%s imports the replay sidecar; only Replay-serving code may (read analysis data from internal/asidecar)", file)
		}
	}
	for file := range replayBoundary {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(file))); err != nil {
			t.Errorf("replayBoundary lists %s, which does not exist: %v", file, err)
			continue
		}
		if !importers[file] {
			t.Errorf("replayBoundary lists %s, which no longer imports the replay sidecar; remove the entry", file)
		}
	}
}
