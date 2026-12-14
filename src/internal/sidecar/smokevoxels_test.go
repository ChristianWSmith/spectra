package sidecar

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/smokerule"
)

// The smoke voxel journal stream (smokevoxels.go): one JSON document of
// VERBATIM m_VoxelFrameData logs keyed (round, entity), detonation
// pairing included; absence answers ErrNoSmokeVoxels; a stale document is
// removed when the reparse captured nothing; the document bytes are
// deterministic (the writer is the determinism boundary).
func TestSmokeVoxelJournalsRoundTrip(t *testing.T) {
	dir := t.TempDir()
	w, err := NewWriter(dir, 64)
	if err != nil {
		t.Fatalf("NewWriter: %v", err)
	}
	recs := []smokerule.SmokeVoxRecord{
		{Entity: 7, Round: 2, DetTick: 100, ExpTick: 1512,
			DetX: 12.34, DetY: -5.67, DetZ: 4.0, Log: []byte{0x01, 0x02, 0x03}},
		{Entity: 9, Round: 1, DetTick: 50, Log: []byte{0xff, 0x00, 0x7f}},
	}
	if err := w.AddSmokeVoxels(recs); err != nil {
		t.Fatalf("AddSmokeVoxels: %v", err)
	}
	if _, err := w.Close(64); err != nil {
		t.Fatalf("Close: %v", err)
	}
	raw, err := ReadSmokeVoxels(dir)
	if err != nil {
		t.Fatalf("ReadSmokeVoxels: %v", err)
	}
	var doc wireSmokeVoxels
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(doc.Smokes) != 2 {
		t.Fatalf("got %d journals, want 2", len(doc.Smokes))
	}
	// ordered by (round, entity): round 1 first.
	a, b := doc.Smokes[0], doc.Smokes[1]
	if a.Round != 1 || a.Entity != 9 || a.DetTick != 50 {
		t.Errorf("first journal = {r:%d e:%d dt:%d}, want {r:1 e:9 dt:50}", a.Round, a.Entity, a.DetTick)
	}
	if !bytes.Equal(a.Log, []byte{0xff, 0x00, 0x7f}) {
		t.Errorf("first journal log = %v, want verbatim [255 0 127]", a.Log)
	}
	if b.Round != 2 || b.Entity != 7 || b.DetTick != 100 || b.ExpTick != 1512 {
		t.Errorf("second journal = {r:%d e:%d dt:%d et:%d}, want {r:2 e:7 dt:100 et:1512}",
			b.Round, b.Entity, b.DetTick, b.ExpTick)
	}
	// coordinates quantized to the 0.1 u grid.
	if b.Det[0] != 12.3 || b.Det[1] != -5.7 || b.Det[2] != 4.0 {
		t.Errorf("det position = %v, want [12.3 -5.7 4]", b.Det)
	}
	// `et` is additive-optional: exactly one key (the expired smoke).
	if n := bytes.Count(raw, []byte(`"et":`)); n != 1 {
		t.Errorf(`document carries %d "et" keys, want 1`, n)
	}
}

// Absence: a match directory without smokevoxels.json answers
// ErrNoSmokeVoxels, and a STALE document is removed when a reparse
// captures no journals (a failed/empty reprocess must not serve the
// previous parse's logs).
func TestSmokeVoxelJournalsAbsence(t *testing.T) {
	dir := t.TempDir()
	stale := []byte(`{"smokes":[{"r":1,"e":3,"dt":9,"p":[0,0,0],"log":"AA=="}]}`)
	if err := os.WriteFile(filepath.Join(dir, SmokeVoxName), stale, 0o644); err != nil {
		t.Fatalf("seed stale document: %v", err)
	}
	w, err := NewWriter(dir, 64)
	if err != nil {
		t.Fatalf("NewWriter: %v", err)
	}
	if _, err := w.Close(64); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if _, err := ReadSmokeVoxels(dir); !errors.Is(err, ErrNoSmokeVoxels) {
		t.Fatalf("ReadSmokeVoxels after an empty reparse = %v, want ErrNoSmokeVoxels", err)
	}
}

// Determinism: the same capture batch in any delivery order yields the
// same document bytes (the writer sorts (round, entity, detTick)).
func TestSmokeVoxelJournalsDeterministic(t *testing.T) {
	recs := []smokerule.SmokeVoxRecord{
		{Entity: 4, Round: 3, DetTick: 200, DetX: 1.5, Log: []byte{1, 2, 3, 4}},
		{Entity: 4, Round: 1, DetTick: 60, DetX: -2, Log: []byte{9, 8}},
		{Entity: 2, Round: 1, DetTick: 70, DetX: 7.25, ExpTick: 999, Log: []byte{5}},
	}
	var first []byte
	for i := 0; i < 2; i++ {
		dir := t.TempDir()
		w, err := NewWriter(dir, 64)
		if err != nil {
			t.Fatalf("NewWriter: %v", err)
		}
		order := []smokerule.SmokeVoxRecord{recs[0], recs[1], recs[2]}
		if i == 1 {
			order = []smokerule.SmokeVoxRecord{recs[2], recs[0], recs[1]}
		}
		if err := w.AddSmokeVoxels(order); err != nil {
			t.Fatalf("AddSmokeVoxels: %v", err)
		}
		if _, err := w.Close(64); err != nil {
			t.Fatalf("Close: %v", err)
		}
		raw, err := ReadSmokeVoxels(dir)
		if err != nil {
			t.Fatalf("ReadSmokeVoxels: %v", err)
		}
		if i == 0 {
			first = append([]byte(nil), raw...)
		} else if !bytes.Equal(first, raw) {
			t.Fatalf("document bytes differ across delivery orders:\n%s\n%s", first, raw)
		}
	}
}
