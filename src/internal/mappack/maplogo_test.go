package mappack

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The map's square logo rides the PACK pass (maplogo.go): extracted per
// selected map beside radar.png, skipped silently when the install has
// no logo for the map, and reported as a NOTE (never an error) only when
// a logo the install does carry cannot be decoded or written.

func TestExtractMapLogoIntoPack(t *testing.T) {
	install := t.TempDir()
	csgo := filepath.Join(install, "game", "csgo")
	if err := os.MkdirAll(csgo, 0o755); err != nil {
		t.Fatal(err)
	}
	const logoSVG = `<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg" width="32" height="32" viewBox="0 0 32 32"><path d="M0 0h32v32H0z"/></svg>` + "\n"
	buildVPK(t, csgo, map[string][]byte{
		mapIconPrefix + mapIconFilePrefix + "de_mirage" + iconSuffix: buildVSVG(t, logoSVG),
		// A logo the decoder cannot read: reported, never fatal.
		mapIconPrefix + mapIconFilePrefix + "de_bad" + iconSuffix: []byte("not a vsvg resource"),
	})
	v, err := openVPK(resolvePak(install))
	if err != nil {
		t.Fatal(err)
	}
	defer v.close()

	// The logo lands as logo.svg beside the pack, byte-identical payload.
	dir := t.TempDir()
	if note := extractMapLogo(v, "de_mirage", dir); note != "" {
		t.Errorf("extractMapLogo note = %q, want none", note)
	}
	got, err := os.ReadFile(filepath.Join(dir, packLogoSVG))
	if err != nil {
		t.Fatalf("logo not written: %v", err)
	}
	if string(got) != logoSVG {
		t.Errorf("%s = %q, want %q", packLogoSVG, got, logoSVG)
	}

	// A map the install carries no logo for is skipped silently: no file,
	// no note (the frontend renders the bare map name — a missing logo is
	// a normal state, not a finding).
	empty := t.TempDir()
	if note := extractMapLogo(v, "de_dust2", empty); note != "" {
		t.Errorf("map without a logo: note = %q, want none", note)
	}
	if _, err := os.Stat(filepath.Join(empty, packLogoSVG)); !os.IsNotExist(err) {
		t.Errorf("stat %s = %v, want not-exist", packLogoSVG, err)
	}

	// An undecodable logo is a NOTE naming the map, never an error.
	bad := t.TempDir()
	note := extractMapLogo(v, "de_bad", bad)
	if note == "" || !strings.Contains(note, "de_bad") || !strings.Contains(note, "map logo not written") {
		t.Errorf("undecodable logo: note = %q, want a de_bad 'map logo not written' finding", note)
	}
	if _, err := os.Stat(filepath.Join(bad, packLogoSVG)); !os.IsNotExist(err) {
		t.Errorf("a failed logo must never be written (stat = %v)", err)
	}
}

// TestMapLogosListsPackLogos pins the manifest's source for the `maps`
// half: only an IsMapName directory that actually carries logo.svg lists,
// so an older pack (no logo), an unrelated directory and a stray file
// never produce an entry.
func TestMapLogosListsPackLogos(t *testing.T) {
	root := t.TempDir()
	write := func(mapName, file string) {
		t.Helper()
		dir := filepath.Join(root, mapName)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if file != "" {
			if err := os.WriteFile(filepath.Join(dir, file), []byte("<svg/>"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	write("de_mirage", packLogoSVG) // an extracted pack
	write("de_dust2", "")           // a pack an older extractor wrote: no logo
	write("not-a-map", packLogoSVG) // not a map directory
	if err := os.WriteFile(filepath.Join(root, packLogoSVG), []byte("<svg/>"), 0o644); err != nil {
		t.Fatal(err) // a file at the root: never a pack
	}

	logos := MapLogos(root)
	if len(logos) != 1 || logos["de_mirage"] != packLogoSVG {
		t.Errorf("MapLogos = %v, want de_mirage → %s only", logos, packLogoSVG)
	}
	// A missing root reads as an empty listing, not an error.
	if got := MapLogos(filepath.Join(root, "nope")); len(got) != 0 {
		t.Errorf("MapLogos(missing dir) = %v, want empty", got)
	}
}
