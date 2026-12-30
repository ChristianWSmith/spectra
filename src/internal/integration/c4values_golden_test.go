package integration_test

// Golden read of the C4 timer and the defuse length (CPlantedC4 m_flTimerLength
// and m_flDefuseLength) and the match settings (mp_maxrounds, mp_starting_losses)
// from every golden demo. The probe behind the values: each demo carries the 40 s
// timer on every planted entity, the 10 s (no kit) or 5 s (kit) defuse length at
// each defuse start, and both convars from tick 0. Every value equals the
// constant it replaced, so a missing value here is a demo the app cannot time.

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/klauspost/compress/zstd"

	"github.com/ChristianWSmith/spectra/internal/extract"
	"github.com/ChristianWSmith/spectra/internal/models"
)

// openDemo opens a golden demo by path as a raw .dem stream (zstd-sniffed, the
// same rule as openGoldenDemo, which is fixed to de_cache).
func openDemo(t *testing.T, path string) io.Reader {
	t.Helper()
	f, err := os.Open(path) //nolint:gosec // repo-root golden demo
	if err != nil {
		t.Fatalf("open golden demo: %v", err)
	}
	t.Cleanup(func() { _ = f.Close() })
	head := make([]byte, len(zstdMagic))
	if _, err := io.ReadFull(f, head); err != nil {
		t.Fatalf("sniff demo magic: %v", err)
	}
	reader := io.MultiReader(bytes.NewReader(head), f)
	if bytes.Equal(head, zstdMagic[:]) {
		zr, zerr := zstd.NewReader(reader)
		if zerr != nil {
			t.Fatalf("zstd.NewReader: %v", zerr)
		}
		t.Cleanup(func() { zr.Close() })
		reader = zr
	}
	return reader
}

func TestGoldenC4AndMatchValues(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping golden-demo parse in -short mode")
	}
	kitDefusesAll, noKitDefusesAll := 0, 0
	demos, err := filepath.Glob("../../../golden/*.dem.zst")
	if err != nil || len(demos) == 0 {
		t.Fatalf("glob golden demos: %v", err)
	}
	for _, path := range demos {
		name := strings.TrimSuffix(filepath.Base(path), ".dem.zst")
		t.Run(name, func(t *testing.T) {
			if skip, reason := shouldSkip(path); skip {
				t.Skip(reason)
			}
			m, err := extract.Parse(context.Background(), openDemo(t, path), extract.ParseOptions{})
			if err != nil {
				t.Fatalf("extract.Parse: %v", err)
			}
			if m.Match.MpMaxRounds == nil || *m.Match.MpMaxRounds != 24 {
				t.Errorf("mp_maxrounds = %v, want 24", m.Match.MpMaxRounds)
			}
			if m.Match.MpStartingLosses == nil || *m.Match.MpStartingLosses != 1 {
				t.Errorf("mp_starting_losses = %v, want 1", m.Match.MpStartingLosses)
			}
			plants, timed := 0, 0
			kitDefuses, noKitDefuses := 0, 0
			for _, e := range m.Events {
				switch e.Kind {
				case models.EventBombPlant:
					plants++
					if c4TimerOf(t, e.DetailJSON) == 40 {
						timed++
					}
				case models.EventBombDefuseStart:
					d := defuseLenOf(t, e.DetailJSON)
					kit := hasKitOf(t, e.DetailJSON)
					switch {
					case kit && d != 5:
						t.Errorf("defuse start tick %d with a kit: defuseS = %v, want 5", e.Tick, d)
					case !kit && d != 10:
						t.Errorf("defuse start tick %d without a kit: defuseS = %v, want 10", e.Tick, d)
					}
					if kit {
						kitDefuses++
					} else {
						noKitDefuses++
					}
				}
			}
			if plants > 0 && timed != plants {
				t.Errorf("%d of %d plants carry c4TimerS 40", timed, plants)
			}
			kitDefusesAll += kitDefuses
			noKitDefusesAll += noKitDefuses
		})
	}
	if kitDefusesAll == 0 || noKitDefusesAll == 0 {
		t.Errorf("golden demos must hold both kit (%d) and no-kit (%d) defuse attempts", kitDefusesAll, noKitDefusesAll)
	}
}

func hasKitOf(t *testing.T, detail string) bool {
	t.Helper()
	var d map[string]any
	if err := json.Unmarshal([]byte(detail), &d); err != nil {
		t.Fatalf("defuse detail %q: %v", detail, err)
	}
	v, _ := d["hasKit"].(bool)
	return v
}

func c4TimerOf(t *testing.T, detail string) float64 {
	t.Helper()
	var d map[string]any
	if err := json.Unmarshal([]byte(detail), &d); err != nil {
		t.Fatalf("plant detail %q: %v", detail, err)
	}
	v, _ := d["c4TimerS"].(float64)
	return v
}

func defuseLenOf(t *testing.T, detail string) float64 {
	t.Helper()
	var d map[string]any
	if err := json.Unmarshal([]byte(detail), &d); err != nil {
		t.Fatalf("defuse detail %q: %v", detail, err)
	}
	v, _ := d["defuseS"].(float64)
	return v
}
