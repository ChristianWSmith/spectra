package smokevox

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"testing"
)

// TestGenerateCrossPinFixture writes testdata/crosspin.json when
// SMOKEVOX_UPDATE_CROSSPIN=1 (deliberate regeneration only — see the
// fixture's own header). The fixture is SYNTHETIC (built here, no demo
// bytes) and is the Go↔JS drift guard: smokevox_test.go and
// frontend/src/lib/replay/smokevoxels.test.js both assert their
// reconstruction against the same expected cell sets.
func TestGenerateCrossPinFixture(t *testing.T) {
	if os.Getenv("SMOKEVOX_UPDATE_CROSSPIN") == "" {
		t.Skip("set SMOKEVOX_UPDATE_CROSSPIN=1 to regenerate")
	}
	// A synthetic journal: a 5-cell seed, one blocking rejection, 12
	// growth frames, stop-seeding at frame 11.
	seed := [][3]byte{{16, 16, 16}, {17, 16, 16}, {16, 17, 16}, {15, 16, 16}, {16, 15, 16}}
	block := Morton(18, 16, 16)
	rej := Rej{Word: int(block) / 64, Mask: 1 << (uint(block) % 64)}
	frames := [][]byte{frameBytes(t, 0, false, seed, nil), frameBytes(t, 1, false, nil, []Rej{rej})}
	for ord := 2; ord <= 12; ord++ {
		frames = append(frames, frameBytes(t, ord, ord == 12, nil, nil))
	}
	log := buildLog(t, frames...)
	decoded, err := DecodeLog(log)
	if err != nil {
		t.Fatalf("DecodeLog: %v", err)
	}
	tl := Reconstruct(decoded, 1000)
	if tl == nil {
		t.Fatal("Reconstruct nil")
	}
	detTick := 1000
	samples := []int{1000, 1007, 1050, 1100, 2000}
	type sample struct {
		Tick  int   `json:"tick"`
		Cells []int `json:"cells"`
	}
	var out []sample
	for _, tk := range samples {
		cs := tl.CellsAt(tk)
		list := make([]int, len(cs))
		for i, c := range cs {
			list[i] = int(c)
		}
		out = append(out, sample{Tick: tk, Cells: list})
	}
	doc := map[string]any{
		"comment": "SYNTHETIC journal (built by internal/smokevox/crosspin_gen_test.go, no demo bytes). The Go and JS reconstruction tests both assert against `samples`: if either implementation drifts, its test fails. Regenerate only deliberately with SMOKEVOX_UPDATE_CROSSPIN=1.",
		"log":     base64.StdEncoding.EncodeToString(log),
		"detTick": detTick,
		"samples": out,
	}
	raw, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("testdata/crosspin.json", raw, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Logf("wrote testdata/crosspin.json (%d bytes)", len(raw))
}
