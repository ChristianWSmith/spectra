package sidecar

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"testing"

	"github.com/klauspost/compress/zstd"

	"github.com/ChristianWSmith/spectra/internal/extract"
	"github.com/ChristianWSmith/spectra/internal/models"
)

// TestGoldenSmokeVoxelCellsCarveStream pins the FRESH-parse content of
// smokevoxels.json's `cells` field on the golden demo — the stream the
// replay prefers (smokevoxels.js parseSmokeVoxDoc). A sidecar written by
// an import that predates the stream carries only `log`, and the replay's
// log fallback reconstructs UNCARVED (the HE carve is reconstruction-side,
// see extract materializeSmokeVoxels): the owner's report of an HE popping
// inside a smoke with the outline unchanged is exactly that stale-
// sidecar case, so this test is the line that separates "stale sidecar,
// reprocess" from "the stream itself lost the carve".
//
// What it asserts, through the PRODUCTION sink path (Parse → Writer.Close
// → ReadSmokeVoxels, the bytes the replay actually reads):
//
//   - every captured journal carries a non-empty `cells` stream (the
//     materialization ran — golden's journals all decode);
//   - the stream carries the HE carve: removal deltas exist, and every
//     removal tick IS an HE grenadeBlast tick (a carve can only start at
//     a blast — growth never removes);
//   - every cell a removal takes comes back (regrow = the removal's
//     expiry, the blast's own window end).
//
// Skipped under -short and when the LFS demo is absent/pointer (the
// state-stream test's skip helper). No network.
func TestGoldenSmokeVoxelCellsCarveStream(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping golden-demo parse in -short mode")
	}
	if reason := skipGoldenState(); reason != "" {
		t.Skip(reason)
	}

	f, err := os.Open(goldenStateDemo) //nolint:gosec // fixed repo-root test path
	if err != nil {
		t.Fatalf("open golden demo: %v", err)
	}
	defer func() { _ = f.Close() }()
	magic := make([]byte, 4)
	if _, err := io.ReadFull(f, magic); err != nil {
		t.Fatalf("sniff demo magic: %v", err)
	}
	if !bytes.Equal(magic, []byte{0x28, 0xb5, 0x2f, 0xfd}) {
		t.Fatalf("golden demo magic = %x, want zstd frame", magic)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		t.Fatalf("rewind demo: %v", err)
	}
	zr, err := zstd.NewReader(f)
	if err != nil {
		t.Fatalf("zstd.NewReader: %v", err)
	}
	defer zr.Close()

	dir := t.TempDir()
	w, err := NewWriter(dir, 0)
	if err != nil {
		t.Fatalf("NewWriter: %v", err)
	}
	em, err := extract.Parse(t.Context(), zr, extract.ParseOptions{SmokeVoxels: w})
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if _, err := w.Close(em.Match.TickRate); err != nil {
		t.Fatalf("Close: %v", err)
	}
	raw, err := ReadSmokeVoxels(dir)
	if err != nil {
		t.Fatalf("ReadSmokeVoxels: %v", err)
	}
	var doc wireSmokeVoxels
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("unmarshal smokevoxels.json: %v", err)
	}
	if len(doc.Smokes) == 0 {
		t.Fatal("no smoke journals in a fresh sidecar")
	}

	// The HE blasts the carve is derived from (the same row filter the
	// extraction applies: grenadeBlast + HE, positions only — a row with
	// no position places no sphere, see extract heBlasts).
	blastTick := map[int]bool{}
	var blasts int
	for _, e := range em.Events {
		if e.Kind != models.EventGrenade || models.UtilityWeaponKind(e.Weapon) != "he" {
			continue
		}
		if e.PosX == nil || e.PosY == nil || e.PosZ == nil {
			continue
		}
		blasts++
		blastTick[e.Tick] = true
	}
	if blasts == 0 {
		t.Fatal("golden demo carried no positioned HE blasts — the carve has no input")
	}

	var (
		noCells   int
		smokes    int
		carved    int
		removals  int
		regrows   int
		lostCells int
	)
	for _, s := range doc.Smokes {
		smokes++
		if len(s.Cells) == 0 {
			noCells++
			continue
		}
		// Replay the stream from the empty set (the JS journalCellsAt
		// walk): a cell a removal takes must come back — regrow is the
		// removal's expiry, never a permanent hole.
		seen := map[int]bool{}
		everRemoved := map[int]bool{}
		sawCarve := false
		for _, e := range s.Cells {
			if !ArrayIsTick(e) {
				t.Fatalf("r%d e%d: malformed cells entry %v", s.Round, s.Entity, e)
			}
			tick := CellEntryTick(e)
			removed := CellEntryRemoved(e)
			added := CellEntryAdded(e)
			if len(removed) > 0 {
				removals++
				if !blastTick[tick] {
					t.Errorf("r%d e%d: removal at tick %d, which is no HE blast tick — the carve must start at a blast",
						s.Round, s.Entity, tick)
				}
				sawCarve = true
				for _, c := range removed {
					delete(seen, c)
					everRemoved[c] = true
				}
			}
			for _, c := range added {
				seen[c] = true
				if everRemoved[c] {
					regrows++
					delete(everRemoved, c)
				}
			}
		}
		if sawCarve {
			carved++
		}
		// Every cell still missing at the stream's end was removed and
		// never restored — a permanent hole, not a carve.
		for c := range everRemoved {
			lostCells++
			if lostCells <= 5 {
				t.Errorf("r%d e%d: cell %d removed and never regrown", s.Round, s.Entity, c)
			}
		}
	}

	t.Logf("smokes: %d | with cells: %d | HE blasts: %d | carved smokes: %d | removals: %d | regrow adds: %d",
		smokes, smokes-noCells, blasts, carved, removals, regrows)
	if noCells > 0 {
		t.Errorf("%d/%d fresh journals carry no `cells` stream — the materialization did not reach the writer",
			noCells, smokes)
	}
	if carved == 0 {
		t.Error("no fresh journal carries a carve removal — the HE carve is missing from the stream")
	}
	if regrows == 0 {
		t.Error("no removal was ever restored — the stream carries holes, not carves")
	}
	if lostCells > 0 {
		t.Errorf("%d cells removed and never regrown", lostCells)
	}
}

// ArrayIsTick / CellEntryTick / CellEntryAdded / CellEntryRemoved read one
// wire `cells` entry [tick, added?, removed?] (the sidecar smokevoxels.go
// header) without re-encoding it — the test asserts the bytes the replay
// parses, not a second shape.
func ArrayIsTick(e []any) bool {
	if len(e) == 0 {
		return false
	}
	_, ok := e[0].(float64)
	return ok
}

func CellEntryTick(e []any) int {
	return int(e[0].(float64))
}

func CellEntryAdded(e []any) []int {
	if len(e) < 2 {
		return nil
	}
	return anyInts(e[1])
}

func CellEntryRemoved(e []any) []int {
	if len(e) < 3 {
		return nil
	}
	return anyInts(e[2])
}

func anyInts(v any) []int {
	arr, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]int, 0, len(arr))
	for _, x := range arr {
		n, ok := x.(float64)
		if !ok {
			return nil
		}
		out = append(out, int(n))
	}
	return out
}
