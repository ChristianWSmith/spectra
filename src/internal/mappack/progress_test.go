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
		// The first call announces the step before any file is opened
		// (0, 0); the second is the early count once the job list is built
		// (0, 3). The per-map ticks follow it unchanged.
		if len(calls) < 2 || calls[0] != (call{0, 0}) || calls[1] != (call{0, 3}) {
			t.Fatalf("map packs: calls = %v, want the announce {0 0} then the count {0 3}", calls)
		}
		assertProgress(t, "map packs", calls[2:], 3)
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
		// One zero call announces the step before the work token and the
		// VPK open: the job list is the static table, known upfront.
		if len(calls) < 1 || calls[0] != (call{0, len(extractTableNames)}) {
			t.Fatalf("icons: calls = %v, want the zero announcement {0 %d}", calls, len(extractTableNames))
		}
		assertProgress(t, "icons", calls[1:], len(extractTableNames))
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
		// The zero announcement comes before the token and the VPK open.
		if len(calls) == 0 || calls[0] != (call{0, len(soundTableNames)}) {
			t.Fatalf("sounds: calls = %v, want the zero announcement {0 %d} first", calls, len(soundTableNames))
		}
		assertProgress(t, "sounds", calls[1:], len(soundTableNames))
	})
}

// TestExtractProgressMapDataStream pins the map-data stream of
// ExtractMapPacksAndGeometry: one stream for the pack and render geometry of
// every map. The step announces itself (0, 0) before any file is opened, then
// (0, jobs) once the job list is built, then one call per completed job (a
// failed one counts). A geometry-only job (no radar pack, a per-map VPK) is
// one job too, so the total is the number of maps the run works on, and the
// stream never reports a second counter that could reach 100% early.
func TestExtractProgressMapDataStream(t *testing.T) {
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

		var calls []call
		_, _, errs, err := ExtractMapPacksAndGeometry(install, t.TempDir(), WithMapSet([]string{"de_ancient", "de_anubis", "de_cache"}),
			WithProgress(func(done, total int) { calls = append(calls, call{done, total}) }),
			WithRenderGeometry(t.TempDir()))
		if err != nil {
			t.Fatal(err)
		}
		if len(errs) > 0 {
			t.Fatalf("unexpected pack errors: %v", errs)
		}
		want := []call{{0, 0}, {0, 3}, {1, 3}, {2, 3}, {3, 3}}
		if !slices.Equal(calls, want) {
			t.Errorf("map data progress = %v, want %v", calls, want)
		}
	})

	t.Run("no radar pack and no install", func(t *testing.T) {
		install := t.TempDir() // no pak01 and no VPK: nothing to work on

		var calls []call
		_, _, _, _ = ExtractMapPacksAndGeometry(install, t.TempDir(),
			WithProgress(func(done, total int) { calls = append(calls, call{done, total}) }),
			WithRenderGeometry(t.TempDir()))
		// Only the announcement: no job exists, so there is no count and no tick.
		if want := []call{{0, 0}}; !slices.Equal(calls, want) {
			t.Errorf("map data progress = %v with no install, want %v", calls, want)
		}
	})
}

// TestExtractPartProgress pins the map data sub-job stream (WithPartProgress):
// a zero call with the weighted total once the job list is built, then one
// weighted tick per finished part, strictly increasing, ending at the total.
// Each supported map contributes its pack, its tiles and, with render geometry, its
// geometry and floors parts, a failed geometry still ticking its floors.
func TestExtractPartProgress(t *testing.T) {
	type call struct{ done, total int }
	install := t.TempDir()
	csgo := filepath.Join(install, "game", "csgo")
	if err := os.MkdirAll(csgo, 0o755); err != nil {
		t.Fatal(err)
	}
	const w, h = 8, 8
	radar := buildVTex(t, w, h, vtexFormatBGRA8888, bgraPix(w, h), true)
	files := map[string][]byte{}
	maps := []string{"de_ancient", "de_anubis", "de_cache"}
	for _, m := range maps {
		files["panorama/images/overheadmaps/"+m+"_radar_psd.vtex_c"] = radar
	}
	buildVPK(t, csgo, files)

	var parts []call
	_, _, _, err := ExtractMapPacksAndGeometry(install, t.TempDir(), WithMapSet(maps),
		WithPartProgress(func(done, total int) { parts = append(parts, call{done, total}) }),
		WithRenderGeometry(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	// A radar job also has its tiles part (the tile share, since the tiles commit).
	perMap := mapPartPack + TileWeight(TileDetailUpp(TileDetailDefault)) + mapPartGeometry + mapPartFloors
	want := len(maps) * perMap
	if len(parts) == 0 || parts[0] != (call{0, want}) {
		t.Fatalf("part calls = %v, want the announcement {0 %d} first", parts, want)
	}
	for i := 1; i < len(parts); i++ {
		if parts[i].done <= parts[i-1].done {
			t.Errorf("part done not increasing at %d: %v", i, parts)
		}
	}
	for _, c := range parts {
		if c.total != want || c.done > want {
			t.Errorf("part call %+v outside the total %d", c, want)
		}
	}
	if last := parts[len(parts)-1]; last != (call{want, want}) {
		t.Errorf("last part call = %+v, want {%d %d}: the stream must end at its total", last, want, want)
	}
}
