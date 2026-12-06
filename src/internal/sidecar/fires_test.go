package sidecar

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/extract"
)

// TestInfernoCellStreamsRoundTrip pins the cell stream's contract:
// samples buffered through AddFireCells serialize to fires.json at
// Close (round order, then entity order; samples by (tick, cell),
// coordinates on the 0.1 u grid, burning as 0/1) and ReadFires hands
// the same document back. The same inferno entity id in two rounds
// stays TWO entries — the round scope is part of the key.
func TestInfernoCellStreamsRoundTrip(t *testing.T) {
	dir := t.TempDir()
	w, err := NewWriter(dir, 64)
	if err != nil {
		t.Fatalf("NewWriter: %v", err)
	}
	// Two frames of round 1 (deliberately out of entity/cell order in
	// the second delivery — the writer sorts), plus the SAME entity id
	// reused in round 2.
	if err := w.AddFireCells(1, []extract.FireCellSample{
		{Entity: 7, Cell: 3, Tick: 100, X: 1.24, Y: -5.55, Z: 9.86, Burning: true},
	}); err != nil {
		t.Fatalf("AddFireCells: %v", err)
	}
	if err := w.AddFireCells(1, []extract.FireCellSample{
		{Entity: 7, Cell: 0, Tick: 101, X: 2.55, Y: -5.55, Z: 8.74, Burning: false},
		{Entity: 3, Cell: 1, Tick: 101, X: 10, Y: 20, Z: 30, Burning: true},
		{Entity: 7, Cell: 3, Tick: 101, X: 1.24, Y: -5.55, Z: 9.86, Burning: false},
	}); err != nil {
		t.Fatalf("AddFireCells: %v", err)
	}
	if err := w.AddFireCells(2, []extract.FireCellSample{
		{Entity: 7, Cell: 0, Tick: 300, X: 1, Y: 2, Z: 3, Burning: true},
	}); err != nil {
		t.Fatalf("AddFireCells: %v", err)
	}
	// One flame-out stamp (the `o` field): entity 7 round 1 only — the
	// other two fires decode as absent.
	if err := w.AddFireOut(1, 7, 105); err != nil {
		t.Fatalf("AddFireOut: %v", err)
	}
	if _, err := w.Close(64); err != nil {
		t.Fatalf("Close: %v", err)
	}
	raw, err := ReadFires(dir)
	if err != nil {
		t.Fatalf("ReadFires: %v", err)
	}
	var doc wireFires
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("fires.json does not decode: %v", err)
	}
	if len(doc.Fires) != 3 {
		t.Fatalf("fires = %d, want 3 (round 1 entities 3+7, round 2 entity 7)", len(doc.Fires))
	}
	if doc.Fires[0].Round != 1 || doc.Fires[0].Entity != 3 ||
		doc.Fires[1].Round != 1 || doc.Fires[1].Entity != 7 ||
		doc.Fires[2].Round != 2 || doc.Fires[2].Entity != 7 {
		t.Errorf("fire order = (%d,%d) (%d,%d) (%d,%d), want (1,3) (1,7) (2,7)",
			doc.Fires[0].Round, doc.Fires[0].Entity,
			doc.Fires[1].Round, doc.Fires[1].Entity,
			doc.Fires[2].Round, doc.Fires[2].Entity)
	}
	// Entity 7 round 1: sorted by (tick, cell) — the second delivery's
	// out-of-order cells land sorted: the tick-100 birth, then tick 101's
	// cell 0 and cell-3 death.
	cell7 := doc.Fires[1].Samples
	if len(cell7) != 3 {
		t.Fatalf("entity 7 round 1 samples = %d, want 3", len(cell7))
	}
	if cell7[0][1] != 3 || cell7[1][1] != 0 || cell7[2][1] != 3 {
		t.Errorf("cell order = [%v %v %v], want [3 0 3] ((tick,cell) order)",
			cell7[0][1], cell7[1][1], cell7[2][1])
	}
	// Quantization: 1.24 → 1.2, -5.55 → -5.6 (round-half-away), 9.86 → 9.9;
	// tick/cell/burning stay exact.
	want := []float64{100, 3, 1.2, -5.6, 9.9, 1}
	for i := range want {
		if cell7[0][i] != want[i] {
			t.Errorf("first sample[%d] = %v, want %v", i, cell7[0][i], want[i])
		}
	}
	if cell7[2][5] != 0 {
		t.Errorf("death sample burning = %v, want 0", cell7[2][5])
	}
	// The `o` stamp round-trips onto exactly the fire it names.
	if doc.Fires[1].FireOut == nil || *doc.Fires[1].FireOut != 105 {
		t.Errorf("entity 7 round 1 fireOut = %v, want 105", doc.Fires[1].FireOut)
	}
	if doc.Fires[0].FireOut != nil || doc.Fires[2].FireOut != nil {
		t.Errorf("unstamped fires decoded an o: %v / %v", doc.Fires[0].FireOut, doc.Fires[2].FireOut)
	}
}

// TestInfernoCellStreamsAbsence pins absence as ordinary behavior: no
// samples → no file (and a stale file from a previous parse is
// cleared), and ReadFires answers ErrNoFires — never an error the
// caller must interpret as corruption.
func TestInfernoCellStreamsAbsence(t *testing.T) {
	dir := t.TempDir()
	if _, err := ReadFires(dir); !errors.Is(err, ErrNoFires) {
		t.Errorf("empty dir err = %v, want ErrNoFires", err)
	}
	// A parse that collected nothing must clear a stale file.
	if err := os.WriteFile(filepath.Join(dir, FiresName), []byte(`{"fires":[]}`), 0o644); err != nil {
		t.Fatalf("seed stale fires: %v", err)
	}
	w, err := NewWriter(dir, 64)
	if err != nil {
		t.Fatalf("NewWriter: %v", err)
	}
	if _, err := w.Close(64); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if _, err := ReadFires(dir); !errors.Is(err, ErrNoFires) {
		t.Errorf("after a sample-less parse err = %v, want ErrNoFires", err)
	}
}

// TestInfernoCellStreamsFireOutOptional pins the ADDITIVE `o` field
// (the per-fire flame-out stamp, extract FireCellSink's AddFireOut): a
// stream stamped for no fire serializes byte-identically to the format
// before the field existed — the exact document literal below, no `o`
// key anywhere — a stamped fire carries its tick right after its samples,
// and an ORPHAN stamp (a fire whose cell stream this parse never
// delivered) is dropped instead of being written alone.
func TestInfernoCellStreamsFireOutOptional(t *testing.T) {
	build := func(stamp func(*Writer) error) []byte {
		dir := t.TempDir()
		w, err := NewWriter(dir, 64)
		if err != nil {
			t.Fatalf("NewWriter: %v", err)
		}
		if err := w.AddFireCells(1, []extract.FireCellSample{
			{Entity: 7, Cell: 3, Tick: 100, X: 1.24, Y: -5.55, Z: 9.86, Burning: true},
		}); err != nil {
			t.Fatalf("AddFireCells: %v", err)
		}
		if stamp != nil {
			if err := stamp(w); err != nil {
				t.Fatalf("AddFireOut: %v", err)
			}
		}
		if _, err := w.Close(64); err != nil {
			t.Fatalf("Close: %v", err)
		}
		raw, err := ReadFires(dir)
		if err != nil {
			t.Fatalf("ReadFires: %v", err)
		}
		return raw
	}
	plain := build(nil)
	want := `{"fires":[{"r":1,"e":7,"s":[[100,3,1.2,-5.6,9.9,1]]}]}`
	if string(plain) != want {
		t.Errorf("unstamped fires.json = %s\nwant %s (the pre-`o` bytes must not change)", plain, want)
	}
	// The stamp joins its fire's stream: `o` sits after `s`, nothing else moves.
	stamped := build(func(w *Writer) error {
		if err := w.AddFireOut(1, 7, 105); err != nil {
			return err
		}
		return w.AddFireOut(2, 9, 500) // orphan: no round-2 stream → dropped
	})
	wantStamped := `{"fires":[{"r":1,"e":7,"s":[[100,3,1.2,-5.6,9.9,1]],"o":105}]}`
	if string(stamped) != wantStamped {
		t.Errorf("stamped fires.json = %s\nwant %s", stamped, wantStamped)
	}
}

// TestInfernoCellStreamsDeterministic pins the byte contract: the same
// deliveries in DIFFERENT insertion orders (a parse's frame cadence
// never reorders within a frame, but the writer must not depend on it)
// produce identical bytes — map iteration never leaks into the file.
func TestInfernoCellStreamsDeterministic(t *testing.T) {
	build := func(order int) []byte {
		dir := t.TempDir()
		w, err := NewWriter(dir, 64)
		if err != nil {
			t.Fatalf("NewWriter: %v", err)
		}
		f1 := []extract.FireCellSample{
			{Entity: 5, Cell: 1, Tick: 10, X: 1, Y: 2, Z: 3, Burning: true},
			{Entity: 5, Cell: 2, Tick: 10, X: 4, Y: 5, Z: 6, Burning: false},
		}
		f2 := []extract.FireCellSample{
			{Entity: 9, Cell: 0, Tick: 12, X: 7, Y: 8, Z: 9, Burning: true},
			{Entity: 5, Cell: 1, Tick: 13, X: 1, Y: 2, Z: 3, Burning: false},
		}
		if order == 1 {
			f1, f2 = f2, f1
		}
		if err := w.AddFireCells(1, f1); err != nil {
			t.Fatalf("AddFireCells: %v", err)
		}
		if err := w.AddFireCells(1, f2); err != nil {
			t.Fatalf("AddFireCells: %v", err)
		}
		if _, err := w.Close(64); err != nil {
			t.Fatalf("Close: %v", err)
		}
		raw, err := ReadFires(dir)
		if err != nil {
			t.Fatalf("ReadFires: %v", err)
		}
		return raw
	}
	a, b := build(0), build(1)
	if !reflect.DeepEqual(a, b) {
		t.Errorf("fires.json depends on delivery order:\n%s\n%s", a, b)
	}
}
