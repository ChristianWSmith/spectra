package cs2data

import (
	"path/filepath"
	"strings"
	"testing"
)

// TestRefusesAManifestThatListsAMapTwice: a map named twice in the manifest is refused at Open.
func TestRefusesAManifestThatListsAMapTwice(t *testing.T) {
	db := mustDB(t)
	m := goodManifest(map[string]string{})
	m.Maps = []string{"de_dust2", "de_dust2"}
	path := filepath.Join(t.TempDir(), "a.zip")
	buildZip(t, path, m, db, nil)
	_, err := Open(path)
	if err == nil || !strings.Contains(err.Error(), "twice") {
		t.Fatalf("Open error = %v, want the duplicate map refused", err)
	}
}

// TestFloorsAreAnAllowedRenderEntry: <map>.floors is an allowed entry name (the floor map every read writes).
func TestFloorsAreAnAllowedRenderEntry(t *testing.T) {
	if _, ok := ValidEntry("render/de_dust2.floors"); !ok {
		t.Error("render/<map>.floors must be an allowed entry")
	}
	if _, ok := ValidEntry("render/de_dust2.exe"); ok {
		t.Error("an unknown render extension must be refused")
	}
}
