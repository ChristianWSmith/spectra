package sidecar

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/extract"
)

// TestGrenadeTracksRoundTrip pins the tracks stream's whole contract:
// samples buffered through AddGrenades serialize to tracks.json at Close
// (entity-id order, tick order, coordinates on the 0.01 u grid) and
// ReadTracks hands the same document back.
func TestGrenadeTracksRoundTrip(t *testing.T) {
	dir := t.TempDir()
	w, err := NewWriter(dir, 64)
	if err != nil {
		t.Fatalf("NewWriter: %v", err)
	}
	// Two projectiles, delivered in two frames, deliberately out of
	// entity order in the second frame — the writer sorts by entity.
	if err := w.AddGrenades([]extract.GrenadeSample{
		{Entity: 7, Tick: 100, X: 1.234, Y: -5.5, Z: 9.876},
	}); err != nil {
		t.Fatalf("AddGrenades: %v", err)
	}
	if err := w.AddGrenades([]extract.GrenadeSample{
		{Entity: 3, Tick: 101, X: 10, Y: 20, Z: 30},
		{Entity: 7, Tick: 101, X: 2.5, Y: -5.5, Z: 8.75},
	}); err != nil {
		t.Fatalf("AddGrenades: %v", err)
	}
	if _, err := w.Close(64); err != nil {
		t.Fatalf("Close: %v", err)
	}
	raw, err := ReadTracks(dir)
	if err != nil {
		t.Fatalf("ReadTracks: %v", err)
	}
	var doc wireTracks
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("tracks.json does not decode: %v", err)
	}
	if len(doc.Tracks) != 2 {
		t.Fatalf("tracks = %d, want 2", len(doc.Tracks))
	}
	if doc.Tracks[0].Entity != 3 || doc.Tracks[1].Entity != 7 {
		t.Errorf("entity order = [%d, %d], want [3 7]", doc.Tracks[0].Entity, doc.Tracks[1].Entity)
	}
	if len(doc.Tracks[1].Samples) != 2 {
		t.Fatalf("entity 7 samples = %d, want 2", len(doc.Tracks[1].Samples))
	}
	// Quantization: 1.234 → 1.23, 9.876 → 9.88; ticks stay exact ints.
	got := doc.Tracks[1].Samples[0]
	want := []float64{100, 1.23, -5.5, 9.88}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("sample[0][%d] = %v, want %v", i, got[i], want[i])
		}
	}
	if doc.Tracks[1].Samples[1][0] != 101 {
		t.Errorf("second sample tick = %v, want 101", doc.Tracks[1].Samples[1][0])
	}
}

// TestGrenadeTracksAbsence pins absence as ordinary behavior: no samples
// → no file (and a stale file from a previous parse is cleared), and
// ReadTracks answers ErrNoTracks — never an error the caller must
// interpret as corruption.
func TestGrenadeTracksAbsence(t *testing.T) {
	dir := t.TempDir()
	// Never written: absence.
	if _, err := ReadTracks(dir); !errors.Is(err, ErrNoTracks) {
		t.Errorf("empty dir err = %v, want ErrNoTracks", err)
	}
	// A parse that collected nothing must clear a stale file.
	if err := os.WriteFile(filepath.Join(dir, TracksName), []byte(`{"tracks":[]}`), 0o644); err != nil {
		t.Fatalf("seed stale tracks: %v", err)
	}
	w, err := NewWriter(dir, 64)
	if err != nil {
		t.Fatalf("NewWriter: %v", err)
	}
	if _, err := w.Close(64); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if _, err := ReadTracks(dir); !errors.Is(err, ErrNoTracks) {
		t.Errorf("after a sample-less parse err = %v, want ErrNoTracks", err)
	}
}
