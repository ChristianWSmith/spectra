package extract

import (
	"context"
	"testing"

	"strconv"

	"github.com/ChristianWSmith/spectra/internal/encounter"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/smokevox"
)

func itoa(v int) string { return strconv.Itoa(v) }

// TestGoldenSmokedFlagSphereVsCells is the smoke-unity wave's
// characterization: on golden de_cache, every window sample is stamped
// twice — once through the OLD sphere model (the volumes with their
// reconstructed clouds stripped) and once through the married model
// (cells + HE carve, sphere only as the no-journal fallback) — and the
// delta is reported. The delta is the wave's evidence: which samples
// change, in which direction, and why (carve clears a sightline the
// sphere blocked; the wall-clipped/z-bounded footprint disagrees with the
// bounding sphere in both directions).
//
// Skips in -short and when the golden demo is absent or an LFS pointer.
// No network.
func TestGoldenSmokedFlagSphereVsCells(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping full-demo parse in -short mode")
	}
	sink := &recordingSmokeVoxSink{}
	// A pass-through occluder: this test pins the SMOKE stamping, not the
	// map geometry the window seeds read (door_timeline_golden_test.go's
	// pattern).
	occ := func(string, []encounter.DoorTrack) (encounter.Occluder, func(), error) {
		return func(int, [3]float64, [3]float64) bool { return false }, func() {}, nil
	}
	m, err := Parse(context.Background(), openGoldenDemo(t), ParseOptions{
		SmokeVoxels:    sink,
		WindowOccluder: occ,
	})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(m.Warnings) > 0 {
		for _, w := range m.Warnings {
			t.Logf("warning: %s", w)
		}
	}
	if len(m.Windows) == 0 {
		t.Fatal("no windows built on golden")
	}
	if len(sink.recs) == 0 {
		t.Fatal("no smoke journals captured")
	}

	// The OLD model: the same volumes, clouds stripped (the sphere path
	// encounter.SmokedAt took before the marriage).
	sphereVols := func() []encounter.SmokeVolume {
		vols := smokeVolumes(m)
		for i := range vols {
			vols[i].Cells = nil
		}
		return vols
	}()
	// The NEW model as built: volumes with their joined clouds (built
	// inside windowCollector.build — recompute the join here from the
	// same materialization Parse performed).
	blasts := heBlasts(m)
	cellVols := smokeVolumes(m)
	tls := materializeSmokeVoxels(copyRecs(sink.recs), blasts)
	joined := 0
	for i := range cellVols {
		if tl := tls[smokeVoxKey{round: cellVols[i].Round, entity: cellVols[i].Entity}]; tl != nil {
			cellVols[i].Cells = tl
			joined++
		}
	}
	t.Logf("journals: %d captured, %d volumes, %d joined to a cloud, %d HE blasts",
		len(sink.recs), len(cellVols), joined, len(blasts))

	var (
		samples            int
		smokedSphere       int
		smokedCells        int
		smokeToClear       int // sphere said smoked, cells say clear
		clearToSmoke       int // sphere said clear, cells say smoked
		carveCleared       int // subset of smokeToClear with an HE blast window over the sample
		examplesSmokeClear []string
		examplesClearSmoke []string
	)
	for _, w := range m.Windows {
		for _, s := range w.Samples {
			samples++
			old := encounter.SmokedAt(w.Round, s.Tick, s.P1Eye, s.P2Eye, sphereVols)
			nev := encounter.SmokedAt(w.Round, s.Tick, s.P1Eye, s.P2Eye, cellVols)
			if old {
				smokedSphere++
			}
			if nev {
				smokedCells++
			}
			switch {
			case old && !nev:
				smokeToClear++
				if len(examplesSmokeClear) < 8 {
					examplesSmokeClear = append(examplesSmokeClear,
						formatDelta(w, s, blasts))
				}
			case !old && nev:
				clearToSmoke++
				if len(examplesClearSmoke) < 8 {
					examplesClearSmoke = append(examplesClearSmoke,
						formatDelta(w, s, blasts))
				}
			}
			if old && !nev && anyBlastActive(blasts, s.Tick) {
				carveCleared++
			}
		}
	}
	t.Logf("samples: %d | sphere smoked %d | cells smoked %d", samples, smokedSphere, smokedCells)
	t.Logf("sphere→clear: %d (of which %d under an active HE carve window) | clear→cells: %d",
		smokeToClear, carveCleared, clearToSmoke)
	for _, e := range examplesSmokeClear {
		t.Logf("  sphere→clear: %s", e)
	}
	for _, e := range examplesClearSmoke {
		t.Logf("  clear→cells: %s", e)
	}
	if smokeToClear == 0 && clearToSmoke == 0 {
		t.Error("no flag delta between the sphere and cell models — the marriage changed nothing?")
	}
}

// copyRecs deep-copies the recorded journal batch (materialize mutates
// the records' Cells field; the sink keeps its own).
func copyRecs(in []SmokeVoxRecord) []SmokeVoxRecord {
	out := make([]SmokeVoxRecord, len(in))
	copy(out, in)
	return out
}

// anyBlastActive reports whether an HE carve window covers the tick.
func anyBlastActive(blasts []smokevox.Blast, tick int) bool {
	for _, b := range blasts {
		if tick >= b.Tick && tick <= b.Tick+smokevox.CarveTicks {
			return true
		}
	}
	return false
}

// formatDelta is one reported changed sample: window pair, round, tick,
// and whether an HE carve window was active there.
func formatDelta(w models.EncounterWindow, s models.WindowSample, blasts []smokevox.Blast) string {
	carve := "no-he"
	if anyBlastActive(blasts, s.Tick) {
		carve = "he-active"
	}
	return "r" + itoa(w.Round) + " " + w.P1 + "/" + w.P2 +
		" tick " + itoa(s.Tick) + " (" + carve + ")"
}
