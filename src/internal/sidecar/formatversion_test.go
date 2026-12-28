package sidecar

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeSidecarDir lays out a match directory with a meta.json (metaJSON, or no
// file when metaJSON is "") and one stream document per stream name, so every
// reader has something to read.
func writeSidecarDir(t *testing.T, metaJSON string) string {
	t.Helper()
	dir := t.TempDir()
	if metaJSON != "" {
		if err := os.WriteFile(filepath.Join(dir, MetaName), []byte(metaJSON), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{DoorsName, TracksName, FiresName, EventsName, AnalysisName} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(`{"doc":true}`), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(dir, VoiceDirName), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

// dirBytes maps each file under dir (flat) to its content.
func dirBytes(t *testing.T, dir string) map[string]string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, e := range entries {
		if e.IsDir() {
			out[e.Name()+"/"] = ""
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		out[e.Name()] = string(b)
	}
	return out
}

// The writer stamps the number into meta.json.
func TestSidecarFormatVersionWritten(t *testing.T) {
	dir := t.TempDir()
	w, err := NewWriter(dir, 64)
	if err != nil {
		t.Fatalf("NewWriter: %v", err)
	}
	if _, err := w.Close(64); err != nil {
		t.Fatalf("Close: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, MetaName))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"formatVersion": 1`) {
		t.Fatalf("meta.json lacks formatVersion 1:\n%s", raw)
	}
	meta, err := ReadMeta(dir)
	if err != nil || meta.FormatVersion != 1 {
		t.Fatalf("ReadMeta = %d, %v; want formatVersion 1", meta.FormatVersion, err)
	}
}

// A meta.json without the key reads as 1, for ReadMeta and for every stream.
func TestSidecarFormatVersionMissingReadsAsOne(t *testing.T) {
	dir := writeSidecarDir(t, `{"tickRate": 64}`)
	if _, err := ReadMeta(dir); err != nil {
		t.Fatalf("ReadMeta without formatVersion: %v", err)
	}
	if _, err := ReadDoors(dir); err != nil {
		t.Fatalf("ReadDoors without formatVersion: %v", err)
	}
	if _, err := ReadEvents(dir); err != nil {
		t.Fatalf("ReadEvents without formatVersion: %v", err)
	}
	if _, err := ReadAnalysis(dir); err != nil {
		t.Fatalf("ReadAnalysis without formatVersion: %v", err)
	}
}

// Another number is refused by every reader of the match, with ErrFormatVersion
// (never ErrNoSidecar, which would read as no replay), and nothing is rewritten.
func TestSidecarFormatVersionOtherRefused(t *testing.T) {
	dir := writeSidecarDir(t, `{"tickRate": 64, "formatVersion": 2}`)
	before := dirBytes(t, dir)

	checks := map[string]func() error{
		"ReadMeta":     func() error { _, err := ReadMeta(dir); return err },
		"Open":         func() error { _, err := Open(dir); return err },
		"ReadDoors":    func() error { _, err := ReadDoors(dir); return err },
		"ReadTracks":   func() error { _, err := ReadTracks(dir); return err },
		"ReadFires":    func() error { _, err := ReadFires(dir); return err },
		"ReadEvents":   func() error { _, err := ReadEvents(dir); return err },
		"ReadAnalysis": func() error { _, err := ReadAnalysis(dir); return err },
		"OpenVoice":    func() error { _, err := OpenVoice(dir); return err },
		"SetAnalysisState": func() error {
			return SetAnalysisState(dir, AnalysisState{State: AnalysisCurrent})
		},
	}
	for name, check := range checks {
		err := check()
		if !errors.Is(err, ErrFormatVersion) {
			t.Errorf("%s: err = %v, want ErrFormatVersion", name, err)
		}
		if errors.Is(err, ErrNoSidecar) {
			t.Errorf("%s: a newer sidecar read as no replay data", name)
		}
	}
	after := dirBytes(t, dir)
	if len(after) != len(before) {
		t.Fatalf("files changed: %v -> %v", before, after)
	}
	for name, b := range before {
		if after[name] != b {
			t.Fatalf("%s changed by a refused read or rewrite", name)
		}
	}
}

// SetAnalysisState keeps the number of a current meta.json when it rewrites it.
func TestSetAnalysisStateKeepsFormatVersion(t *testing.T) {
	dir := writeSidecarDir(t, `{"tickRate": 64, "formatVersion": 1}`)
	if err := SetAnalysisState(dir, AnalysisState{State: AnalysisCurrent}); err != nil {
		t.Fatalf("SetAnalysisState: %v", err)
	}
	meta, err := ReadMeta(dir)
	if err != nil || meta.FormatVersion != 1 {
		t.Fatalf("after the rewrite: formatVersion = %d, %v; want 1", meta.FormatVersion, err)
	}
}
