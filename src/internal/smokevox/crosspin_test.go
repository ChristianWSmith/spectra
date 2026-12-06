package smokevox

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"testing"
)

// TestCrossPinGoReconstruction asserts the canonical Go reconstruction
// against testdata/crosspin.json — the SYNTHETIC fixture the JS test
// (frontend/src/lib/replay/smokevoxels.test.js) asserts the same way.
// Both implementations decode the same journal and must produce the
// same cells at the same ticks: drift on either side fails its own test
// (the Go↔JS cross-pin the smoke-unity wave requires).
func TestCrossPinGoReconstruction(t *testing.T) {
	raw, err := os.ReadFile("testdata/crosspin.json")
	if err != nil {
		t.Fatalf("read cross-pin fixture: %v", err)
	}
	var fx struct {
		Log     string `json:"log"`
		DetTick int    `json:"detTick"`
		Samples []struct {
			Tick  int   `json:"tick"`
			Cells []int `json:"cells"`
		} `json:"samples"`
	}
	if err := json.Unmarshal(raw, &fx); err != nil {
		t.Fatalf("parse cross-pin fixture: %v", err)
	}
	log, err := base64.StdEncoding.DecodeString(fx.Log)
	if err != nil {
		t.Fatalf("fixture log: %v", err)
	}
	frames, err := DecodeLog(log)
	if err != nil {
		t.Fatalf("DecodeLog: %v", err)
	}
	tl := Reconstruct(frames, fx.DetTick)
	if tl == nil {
		t.Fatal("Reconstruct returned nil")
	}
	for _, s := range fx.Samples {
		got := tl.CellsAt(s.Tick)
		if len(got) != len(s.Cells) {
			t.Errorf("tick %d: %d cells, fixture %d", s.Tick, len(got), len(s.Cells))
			continue
		}
		for i, c := range got {
			if int(c) != s.Cells[i] {
				t.Errorf("tick %d: cell[%d] = %d, fixture %d", s.Tick, i, c, s.Cells[i])
				break
			}
		}
	}
}
