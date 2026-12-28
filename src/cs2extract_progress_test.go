package main

import (
	"context"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/mappack"
)

// progressCall is one progress payload a run emitted, by family and stage.
type progressCall struct {
	family, stage string
	done, total   int
}

// TestRunProgressAnnouncesEveryStep pins the payload contract the one overall
// read is computed from (assets.js createRunProgress): every family announces
// itself with a zero call before any work, the done count of a family only
// rises, and it never passes its total. The map-pack step is stubbed (no
// radar fixture here, and the stub reports no payloads of its own; the map
// stream's own announcement is pinned in the mappack package). The icons, sounds and weapons steps run for real
// against an install with no VPK, so they fail the way a missing install does
// and the run is not promoted; the promote step must not announce.
func TestRunProgressAnnouncesEveryStep(t *testing.T) {
	useTempXDG(t)

	cases := []struct {
		name string
		// maps is the map-pack stub: which selected maps it returns, and the
		// per-map errors it reports (a pool map's error fails the step; any
		// other map's error is a note).
		maps func(selected []string) ([]mappack.ExtractResult, []string)
	}{
		{"full", func(sel []string) ([]mappack.ExtractResult, []string) {
			var out []mappack.ExtractResult
			for _, m := range sel {
				out = append(out, mappack.ExtractResult{Map: m})
			}
			return out, nil
		}},
		{"packs missing", func(sel []string) ([]mappack.ExtractResult, []string) {
			var out []mappack.ExtractResult
			for _, m := range sel {
				if m != "de_mirage" {
					out = append(out, mappack.ExtractResult{Map: m})
				}
			}
			return out, nil
		}},
		{"optional map failing", func(sel []string) ([]mappack.ExtractResult, []string) {
			var out []mappack.ExtractResult
			for _, m := range sel {
				if m != "de_ancient" {
					out = append(out, mappack.ExtractResult{Map: m})
				}
			}
			return out, []string{"de_ancient: unknown format"}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			prev := extractMapPacks
			extractMapPacks = func(cs2Dir, outDir string, opts ...mappack.ExtractOption) ([]mappack.ExtractResult, mappack.GeometryOutcome, []string, error) {
				maps, errs := tc.maps(testSelection.Selected)
				return maps, mappack.GeometryOutcome{}, errs, nil
			}
			t.Cleanup(func() { extractMapPacks = prev })

			var got []progressCall
			progress := func(family, stage string, done, total int) {
				got = append(got, progressCall{family, stage, done, total})
			}
			runCS2Extraction(context.Background(), t.TempDir(), testSelection, progress, nil, nil, nil, nil)

			if len(got) == 0 {
				t.Fatal("no progress payloads at all")
			}
			// Every family's first payload is its zero announcement, before any work.
			seen := map[string]bool{}
			last := map[string]int{}
			for i, c := range got {
				if c.done < 0 || c.done > c.total && c.total > 0 {
					t.Errorf("payload %d %+v: done outside 0..total", i, c)
				}
				if !seen[c.family] {
					seen[c.family] = true
					if c.done != 0 {
						t.Errorf("family %s first payload %+v, want the zero announcement", c.family, c)
					}
				}
				if c.done < last[c.family] {
					t.Errorf("family %s went back: %d after %d", c.family, c.done, last[c.family])
				}
				last[c.family] = c.done
			}
			// A run that cannot promote never announces the promote step.
			if seen[assetFamilyPromote] {
				t.Errorf("promote announced for a run that failed its icons, sounds and weapons steps: %+v", got)
			}
		})
	}
}
