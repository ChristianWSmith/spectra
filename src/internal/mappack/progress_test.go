package mappack

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// TestExtractProgress pins WithProgress (extractConfig.progress) — the OPTIONAL
// trailing option all three extractors share: exactly one call per
// completed item, done strictly increasing from 1 up to the run's item
// count (the shape of extract.ParseOptions.Progress; see
// internal/extract/agg_test.go TestProgressCallback). Items that fail
// (a texture absent from the VPK, an undecodable resource) still count
// as completed, so the final call always reports the full total. The
// option is optional: every extractor test above runs without it.
func TestExtractProgress(t *testing.T) {
	type call struct{ done, total int }

	assertProgress := func(t *testing.T, family string, calls []call, total int) {
		t.Helper()
		if len(calls) != total {
			t.Fatalf("%s: %d progress calls, want %d: %v", family, len(calls), total, calls)
		}
		for i, c := range calls {
			if c.done != i+1 || c.total != total {
				t.Errorf("%s: call %d = %+v, want {done:%d total:%d}", family, i, c, i+1, total)
			}
			if i > 0 && c.done <= calls[i-1].done {
				t.Errorf("%s: done not increasing: %v", family, calls)
			}
		}
	}

	// Map packs: three radars, no overviews (each is a plain pack).
	t.Run("map packs", func(t *testing.T) {
		install := t.TempDir()
		csgo := filepath.Join(install, "game", "csgo")
		if err := os.MkdirAll(csgo, 0o755); err != nil {
			t.Fatal(err)
		}
		const w, h = 8, 8
		radar := buildVTex(t, w, h, vtexFormatBGRA8888, bgraPix(w, h), true)
		files := map[string][]byte{}
		for _, m := range []string{"de_ancient", "de_anubis", "de_cache"} {
			files["panorama/images/overheadmaps/"+m+"_radar_psd.vtex_c"] = radar
		}
		buildVPK(t, csgo, files)

		var calls []call
		_, _, errs, err := ExtractMapPacksAndGeometry(install, t.TempDir(), WithMapSet([]string{"de_ancient", "de_anubis", "de_cache"}),
			WithProgress(func(done, total int) { calls = append(calls, call{done, total}) }))
		if err != nil {
			t.Fatal(err)
		}
		if len(errs) > 0 {
			t.Fatalf("unexpected errors: %v", errs)
		}
		// The first call is the zero announcement (0, packTotal) that the
		// early count emits once the job list is built; the per-map ticks
		// follow it unchanged.
		if len(calls) == 0 || calls[0] != (call{0, 3}) {
			t.Fatalf("map packs: first call = %v, want the zero call {done:0 total:3}: %v", calls, calls)
		}
		assertProgress(t, "map packs", calls[1:], 3)
	})

	// Icons: one equipment icon present, the rest absent. The total is
	// every canonical icon the run attempts — absent ones land in errs
	// but still complete, so done still reaches the total.
	t.Run("icons", func(t *testing.T) {
		install := t.TempDir()
		csgo := filepath.Join(install, "game", "csgo")
		if err := os.MkdirAll(csgo, 0o755); err != nil {
			t.Fatal(err)
		}
		const svg = `<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg"><path d="M1 1"/></svg>` + "\n"
		buildVPK(t, csgo, map[string][]byte{
			iconPrefix + "ak47" + iconSuffix: buildVSVG(t, svg),
		})

		var calls []call
		_, _, err := ExtractIcons(install, t.TempDir(),
			WithProgress(func(done, total int) { calls = append(calls, call{done, total}) }))
		if err != nil {
			t.Fatal(err)
		}
		assertProgress(t, "icons", calls, len(extractTableNames))
	})

	// Sounds: one single-variant canonical sound present (the Galil),
	// the whole table still attempted — same total rule as icons.
	t.Run("sounds", func(t *testing.T) {
		install := t.TempDir()
		csgo := filepath.Join(install, "game", "csgo")
		if err := os.MkdirAll(csgo, 0o755); err != nil {
			t.Fatal(err)
		}
		buildVPK(t, csgo, map[string][]byte{
			soundTable["Galil AR"][0]: buildVSndV4(t, 44100, 0 /*PCM16*/, 1, 4, make([]byte, 8)),
		})

		var calls []call
		_, _, err := ExtractSounds(install, t.TempDir(),
			WithProgress(func(done, total int) { calls = append(calls, call{done, total}) }))
		if err != nil {
			t.Fatal(err)
		}
		assertProgress(t, "sounds", calls, len(soundTableNames))
	})
}

// TestExtractProgressGeometryTicks pins the early count and the geometry
// stage of ExtractMapPacksAndGeometry. With three radar packs and render
// geometry requested, the map-packs progress opens with the zero call
// (0, 3) and then ticks once per completed map. The geometry stage ticks once
// per selected map (its own total, the number of geometry jobs), a failed
// geometry job counting as completed. The maps/*.vpk files are absent, so
// every geometry job fails, which is the path that still ticks.
// With no radar pack at all the pack stage emits nothing (packTotal 0), while
// the geometry stage still ticks for every supported map.
func TestExtractProgressGeometryTicks(t *testing.T) {
	type call struct{ done, total int }

	t.Run("packs and geometry", func(t *testing.T) {
		install := t.TempDir()
		csgo := filepath.Join(install, "game", "csgo")
		if err := os.MkdirAll(csgo, 0o755); err != nil {
			t.Fatal(err)
		}
		const w, h = 8, 8
		radar := buildVTex(t, w, h, vtexFormatBGRA8888, bgraPix(w, h), true)
		files := map[string][]byte{}
		for _, m := range []string{"de_ancient", "de_anubis", "de_cache"} {
			files["panorama/images/overheadmaps/"+m+"_radar_psd.vtex_c"] = radar
		}
		buildVPK(t, csgo, files)

		var packs, geo []call
		_, _, errs, err := ExtractMapPacksAndGeometry(install, t.TempDir(), WithMapSet([]string{"de_ancient", "de_anubis", "de_cache"}),
			WithProgress(func(done, total int) { packs = append(packs, call{done, total}) }),
			WithGeometryProgress(func(done, total int) { geo = append(geo, call{done, total}) }),
			WithRenderGeometry(t.TempDir()))
		if err != nil {
			t.Fatal(err)
		}
		if len(errs) > 0 {
			t.Fatalf("unexpected pack errors: %v", errs)
		}

		// Pack stage: the zero call first, then one completed tick per map.
		wantPacks := []call{{0, 3}, {1, 3}, {2, 3}, {3, 3}}
		if !slices.Equal(packs, wantPacks) {
			t.Errorf("pack progress = %v, want %v", packs, wantPacks)
		}

		// Geometry stage: no zero call, one tick per geometry job, done 1..total.
		// A supported map with neither a radar pack nor a per-map VPK in the
		// install is skipped (no job, no tick), so the jobs are the three packs.
		wantGeo := wantPacks[len(wantPacks)-1].total
		if len(geo) != wantGeo {
			t.Fatalf("geometry ticks = %d, want %d (one per geometry job): %v", len(geo), wantGeo, geo)
		}
		for i, c := range geo {
			if c.done != i+1 || c.total != wantGeo {
				t.Errorf("geometry call %d = %v, want {done:%d total:%d}", i, c, i+1, wantGeo)
			}
		}
	})

	t.Run("no radar pack", func(t *testing.T) {
		install := t.TempDir() // no pak01 and no VPK: the pack open fails

		var packs, geo []call
		_, _, _, _ = ExtractMapPacksAndGeometry(install, t.TempDir(),
			WithProgress(func(done, total int) { packs = append(packs, call{done, total}) }),
			WithGeometryProgress(func(done, total int) { geo = append(geo, call{done, total}) }),
			WithRenderGeometry(t.TempDir()))
		if len(packs) != 0 {
			t.Errorf("pack progress = %v with no radar pack, want no call (packTotal 0)", packs)
		}
		// Every supported map is absent (no VPK), so no geometry job runs.
		if len(geo) != 0 {
			t.Fatalf("geometry ticks = %d with no install, want 0: %v", len(geo), geo)
		}
	})
}
