package sidecar_test

import (
	"go/ast"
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
	"main.go": "sidecar HTTP route that serves Replay (meta, positions, state, tracks, fires, events, sounds, rows, generic, analysis, details, doors, voice)",
	// Replay-serving: voice plays only during Replay.
	"voiceservice.go": "voice playback for Replay",
	// Writer: the import path writes the replay sidecar (writing is allowed).
	"internal/library/library.go": "writes the replay sidecar at import",
	// The replay row builder the import runs: reads the store, shapes rows.json.
	"internal/library/replayrows.go": "builds the replay rows (rows.json) the import writes",
	// The producer of the replay analysis stream and the meta analysis block
	// (SIDECAR-PLAN S5): writing them after each analysis commit is allowed.
	"internal/library/replayanalysis.go": "writes the replay analysis stream (analysis.json) and its meta state after each analysis commit",
	// The post-analysis rewrite of the round-carrying documents the import
	// writes (owner ruling, 2026-12-14): patching them after each analysis
	// commit is allowed.
	"internal/library/replayrounds.go": "rewrites rows.json, events.json, sounds.json and generic.json with the attributed rounds after each analysis commit",
	// Tests of the Replay-serving and writer code above.
	"perf_dev_test.go":                                          "voice reader test (Replay)",
	"voicepcm_test.go":                                          "voice reader test (Replay)",
	"voiceservice_test.go":                                      "voice service test (Replay)",
	"internal/library/library_test.go":                          "checks the replay sidecar the writer produces",
	"internal/library/voice_test.go":                            "checks the voice stream the writer produces",
	"internal/integration/replay_test.go":                       "replay sidecar golden round trip",
	"internal/integration/asidecar_golden_test.go":              "checks the replay sidecar is unchanged by the analysis capture",
	"internal/integration/replaydetails_golden_test.go":         "checks the detail payloads details.json carries for Replay",
	"internal/integration/replayfacts_golden_test.go":           "checks the match facts meta.json carries for Replay",
	"internal/integration/replayevents_golden_test.go":          "checks the replay event streams the writer produces against the store reads",
	"internal/integration/replayrows_golden_test.go":            "checks the replay rows the import writes (rows.json) against the store reads",
	"sidecar_route_test.go":                                     "serves the Replay sidecar routes with an empty store",
	"internal/library/replayanalysis_test.go":                   "checks the analysis stream the producer writes (analysis.json and its meta state)",
	"internal/library/replayrounds_test.go":                     "checks the post-analysis rewrite of rows.json and events.json",
	"internal/integration/replayanalysis_golden_test.go":        "checks the analysis stream the producer writes against the store reads",
	"internal/integration/replayfeedfilter_golden_test.go":      "regenerates and checks the feed-filter fixture Replay's row filter replays over rows.json",
	"internal/integration/replayfeedfilter_team_golden_test.go": "checks the feed-filter fixture's team cases against the stored tables",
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

// storePath is the import path of the SQLite store.
const storePath = "github.com/ChristianWSmith/spectra/internal/store"

// replayServingFiles are the Replay-serving Go files, relative to the module
// root (src/), that must not read the store: Replay reads nothing but the
// replay sidecar (SIDECAR.md).
var replayServingFiles = []string{"voiceservice.go"}

// replayStoreRatchet names the Replay-serving files that still import the
// store, with the wave that removes the import. An entry the file no longer
// needs is stale and fails.
var replayStoreRatchet = map[string]string{}

// sidecarRouteFunc is the Replay sidecar HTTP route in main.go. Its closure
// within main.go must not reference the store package.
const sidecarRouteFunc = "handleSidecar"

// importsPackage reports whether the Go file at path imports importPath.
func importsPackage(t *testing.T, path, importPath string) bool {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
	if err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	for _, imp := range f.Imports {
		if p, err := strconv.Unquote(imp.Path.Value); err == nil && p == importPath {
			return true
		}
	}
	return false
}

// TestReplayServingFilesDoNotImportStore fails when a Replay-serving file
// imports the store and is not in replayStoreRatchet, and when a ratchet entry
// names a file that no longer imports it (or is not Replay-serving at all).
func TestReplayServingFilesDoNotImportStore(t *testing.T) {
	root := filepath.Join("..", "..")
	serving := map[string]bool{}
	for _, f := range replayServingFiles {
		serving[f] = true
		imp := importsPackage(t, filepath.Join(root, f), storePath)
		_, ratcheted := replayStoreRatchet[f]
		switch {
		case imp && !ratcheted:
			t.Errorf("%s imports the store; Replay-serving code reads only the replay sidecar", f)
		case !imp && ratcheted:
			t.Errorf("replayStoreRatchet lists %s, which no longer imports the store; remove the entry", f)
		}
	}
	for f := range replayStoreRatchet {
		if !serving[f] {
			t.Errorf("replayStoreRatchet lists %s, which is not a Replay-serving file", f)
		}
	}
}

// TestSidecarRouteDoesNotReferenceStore walks main.go's AST from handleSidecar
// through the package-level functions it calls, and fails on any reference to
// the store package (a selector on the store import name, in a signature or a
// body). The walk must reach handleVoice, the voice route it dispatches to, so
// a broken walk cannot pass by reaching nothing.
func TestSidecarRouteDoesNotReferenceStore(t *testing.T) {
	path := filepath.Join("..", "..", "main.go")
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatalf("parse main.go: %v", err)
	}
	storeName := ""
	for _, imp := range f.Imports {
		if p, err := strconv.Unquote(imp.Path.Value); err == nil && p == storePath {
			storeName = "store"
			if imp.Name != nil {
				storeName = imp.Name.Name
			}
		}
	}
	if storeName == "" {
		t.Fatal("main.go does not import the store: the check is stale; rewrite it")
	}
	decls := map[string]*ast.FuncDecl{}
	for _, d := range f.Decls {
		if fd, ok := d.(*ast.FuncDecl); ok && fd.Recv == nil {
			decls[fd.Name.Name] = fd
		}
	}
	root, ok := decls[sidecarRouteFunc]
	if !ok {
		t.Fatalf("main.go has no %s", sidecarRouteFunc)
	}
	reached := map[string]bool{sidecarRouteFunc: true}
	queue := []*ast.FuncDecl{root}
	for len(queue) > 0 {
		fd := queue[0]
		queue = queue[1:]
		ast.Inspect(fd, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.SelectorExpr:
				if id, ok := x.X.(*ast.Ident); ok && id.Name == storeName {
					t.Errorf("%s: %s references %s.%s; the sidecar route must not read the store",
						fset.Position(x.Pos()), fd.Name.Name, storeName, x.Sel.Name)
				}
			case *ast.CallExpr:
				if id, ok := x.Fun.(*ast.Ident); ok && !reached[id.Name] {
					if callee, ok := decls[id.Name]; ok {
						reached[id.Name] = true
						queue = append(queue, callee)
					}
				}
			}
			return true
		})
	}
	if !reached["handleVoice"] {
		t.Fatalf("the walk from %s did not reach handleVoice: the check reached too little", sidecarRouteFunc)
	}
}
