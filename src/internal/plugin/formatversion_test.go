package plugin

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// withFormatVersion returns goodManifest with its top-level "formatVersion"
// set to raw (the JSON text), or with the key removed when raw is "".
func withFormatVersion(t *testing.T, raw string) string {
	t.Helper()
	base := strings.TrimSpace(goodManifest)
	base = strings.TrimSuffix(base, "}")
	if raw == "" {
		return base + "}"
	}
	return base + `, "formatVersion": ` + raw + "}"
}

// A bundle written with formatVersion 1 reads as 1.
func TestManifestFormatVersionWritten(t *testing.T) {
	m, err := ValidateManifest([]byte(withFormatVersion(t, "1")))
	if err != nil {
		t.Fatalf("ValidateManifest: %v", err)
	}
	if m.FormatVersion != 1 || ManifestFormatVersion != 1 {
		t.Fatalf("FormatVersion = %d, want 1", m.FormatVersion)
	}
}

// A bundle with no formatVersion key (every bundle before the key) reads as 1.
func TestManifestFormatVersionMissingReadsAsOne(t *testing.T) {
	m, err := ValidateManifest([]byte(withFormatVersion(t, "")))
	if err != nil {
		t.Fatalf("ValidateManifest without formatVersion: %v", err)
	}
	if m.FormatVersion != 1 {
		t.Fatalf("FormatVersion = %d, want 1", m.FormatVersion)
	}
}

// Another number, or a non-number, is refused with the plain sentence.
func TestManifestFormatVersionOtherRefused(t *testing.T) {
	for _, raw := range []string{"2", "0", `"1"`} {
		_, err := ValidateManifest([]byte(withFormatVersion(t, raw)))
		if !errors.Is(err, ErrManifestVersion) {
			t.Fatalf("formatVersion %s: err = %v, want ErrManifestVersion", raw, err)
		}
	}
}

// Install refuses another formatVersion and leaves the source bundle and the
// plugin folder byte-identical: nothing is registered, copied or deleted.
func TestInstallRefusesOtherFormatVersion(t *testing.T) {
	st := openStore(t)
	dir := t.TempDir()
	mgr := NewManager(st, dir)
	src := writeGoodManifest(t, t.TempDir(), withFormatVersion(t, "2"))
	before, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.Install(src); !errors.Is(err, ErrManifestVersion) {
		t.Fatalf("Install err = %v, want ErrManifestVersion", err)
	}
	after, err := os.ReadFile(src)
	if err != nil || string(after) != string(before) {
		t.Fatalf("source bundle changed: %v", err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("plugin folder has %d entries after a refused install", len(entries))
	}
	if _, err := os.Stat(filepath.Join(dir, "test-plug")); err == nil {
		t.Fatal("bundle folder was created")
	}
	if n := metricCount(t, st, "test-plug"); n != 0 {
		t.Fatalf("metrics rows = %d after a refused install, want 0", n)
	}
}
