package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/analytics"
	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/encounter"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// An export rewrites a map's <map>.render and <map>.doors, and the
// EncounterBuild stamp folds their content hash in (analytics.
// EncounterBuildStamp). Publishing that hash at the export's completion
// point (publishGeometryHashes) is the invalidation edge: without it the
// only writer is encbuild.mapHashOf, which runs DURING an analysis pass, so
// a re-exported map's matches kept reading fresh on windows built from the
// old geometry.
func TestGeometryExportPublishesHashSoAFreshMatchReadsBehind(t *testing.T) {
	useTempXDG(t)
	st, err := store.Open(filepath.Join(t.TempDir(), "geometryexportpublish.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	const mapName = "de_test"
	renderDir := data.RenderGeometryDir()
	if err := os.MkdirAll(renderDir, 0o755); err != nil {
		t.Fatalf("MkdirAll(%s): %v", renderDir, err)
	}
	writeRender := func(body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(renderDir, mapName+".render"), []byte(body), 0o644); err != nil {
			t.Fatalf("write the render file: %v", err)
		}
	}
	writeRender("render geometry v1")

	id := seedReadyMatch(t, st, 1)
	// The match is CURRENT: every derivation stamped under the live
	// fingerprints, with the EncounterBuild stamp naming the hash of the
	// files actually on disk — what a completed build writes beside its
	// rows (encbuild.EncounterBuildRun).
	if err := stampMatchLive(st, id); err != nil {
		t.Fatalf("stampMatchLive: %v", err)
	}
	if err := publishGeometryHashes(st, renderDir, []string{mapName}, nil); err != nil {
		t.Fatalf("publishGeometryHashes (v1): %v", err)
	}
	fp, err := analytics.EncounterBuildFingerprintFor(encounter.DefaultRuleCanonical())
	if err != nil {
		t.Fatalf("EncounterBuildFingerprintFor: %v", err)
	}
	h1, err := encounter.GeometryContentHash(renderDir, mapName)
	if err != nil {
		t.Fatalf("GeometryContentHash(v1): %v", err)
	}
	if err := st.WriteDerivation(id, store.EncounterBuildDerivation, fp+":"+h1, struct{}{}, store.Stamped[struct{}](nil)); err != nil {
		t.Fatalf("stamp the encounter build at the file hash: %v", err)
	}
	if stale, err := st.EncounterBuildStale(id); err != nil || stale {
		t.Fatalf("EncounterBuildStale before the export = %v, %v; want current", stale, err)
	}
	if !stampsCurrent(t, st, id) {
		t.Fatal("the match is behind before the export; the fixture must start fresh")
	}

	// The re-export: the file on disk changes, and the export's completion
	// point republishes the map's hash.
	writeRender("render geometry v2 — different bytes")
	if err := publishGeometryHashes(st, renderDir, []string{mapName}, nil); err != nil {
		t.Fatalf("publishGeometryHashes (v2): %v", err)
	}

	// THE PIN: the previously-fresh match now reads behind on the
	// EncounterBuild axis, and the library's behind facet counts it — the
	// recompute batch picks it up and rebuilds the windows on v2.
	if stale, err := st.EncounterBuildStale(id); err != nil || !stale {
		t.Errorf("EncounterBuildStale after the export = %v, %v; want stale", stale, err)
	}
	if stampsCurrent(t, st, id) {
		t.Error("the match still reads current after its map was re-exported")
	}
	n, err := st.CountMatches("", store.MatchListFilter{Behind: true})
	if err != nil {
		t.Fatalf("CountMatches(Behind): %v", err)
	}
	if n != 1 {
		t.Errorf("behind matches after the export = %d, want 1", n)
	}
}

// A map this run did not rewrite publishes nothing (its files are carried
// over unchanged), and a map that cannot be hashed is reported without
// dropping the maps that can.
func TestPublishGeometryHashesReportsPerMapFailures(t *testing.T) {
	useTempXDG(t)
	st, err := store.Open(filepath.Join(t.TempDir(), "geometryexporthashes.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	renderDir := data.RenderGeometryDir()
	if err := os.MkdirAll(renderDir, 0o755); err != nil {
		t.Fatalf("MkdirAll(%s): %v", renderDir, err)
	}
	if err := os.WriteFile(filepath.Join(renderDir, "de_present.render"), []byte("geometry"), 0o644); err != nil {
		t.Fatalf("write the render file: %v", err)
	}

	err = publishGeometryHashes(st, renderDir, []string{"de_absent", "de_present"}, nil)
	if err == nil {
		t.Fatal("publishGeometryHashes = nil, want an error naming the map with no geometry")
	}
	if got, wantErr := err.Error(), "de_absent"; !strings.Contains(got, wantErr) {
		t.Errorf("error = %q, want it to name %q", got, wantErr)
	}
	// The readable map was still published: one bad map never drops the rest.
	want, err := encounter.GeometryContentHash(renderDir, "de_present")
	if err != nil {
		t.Fatalf("GeometryContentHash: %v", err)
	}
	res, err := st.RunReadOnly(`SELECT hash FROM map_geometry_hashes WHERE map = ?`, []any{"de_present"}, -1, 0)
	if err != nil {
		t.Fatalf("read the published hash: %v", err)
	}
	if len(res.Rows) != 1 {
		t.Fatalf("published rows for de_present = %d, want 1", len(res.Rows))
	}
	if got := fmt.Sprint(res.Rows[0][0]); got != want {
		t.Errorf("published hash = %q, want %q", got, want)
	}
}
