package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/data"
)

// TestValidPackFile pins the /api/mappack file whitelist: meta.json and the
// fixed background (loading.png) and logo (logo.svg) names pass; every other
// name fails, including the radar picture names of earlier packs (Spectra no
// longer serves a radar image) and every path-segment attempt (the whitelist
// is what keeps a crafted URL inside the pack dir).
func TestValidPackFile(t *testing.T) {
	valid := []string{
		"meta.json",
		"loading.png",
		"logo.svg",
	}
	for _, f := range valid {
		if !validPackFile(f) {
			t.Errorf("validPackFile(%q) = false, want true", f)
		}
	}
	invalid := []string{
		"",
		"..",
		"../evil.png",
		"..png",
		"radar..png",      // '.' not in the [0-9a-z_] set
		"radar_../x.png",  // contains '/'
		"radar/x.png",     // contains '/'
		"Radar.png",       // uppercase
		"radar.PNG",       // wrong case suffix
		"other.png",       // not a pack file
		"radar.png",       // no radar picture is served any more
		"radar_lower.png", // no radar picture is served any more
		"meta.json.bak",   // suffix spoof
		"meta.json/x",     // path segment
		"radar_upper.Png", // case
		"radar_a-b.png",   // '-' not allowed
		"loading2.png",    // only the fixed background name passes, no prefix
		"logo.png",        // the logo is SVG only, and the fixed name is logo.svg
		"logo.svg.bak",    // suffix spoof
	}
	for _, f := range invalid {
		if validPackFile(f) {
			t.Errorf("validPackFile(%q) = true, want false", f)
		}
	}
}

// TestValidPackName pins the map-dir whitelist (lowercase/digits/_,
// bounded length) — the pair to validPackFile.
func TestValidPackName(t *testing.T) {
	valid := []string{"de_mirage", "de_nuke", "ar_baggage", "0"}
	for _, s := range valid {
		if !validPackName(s) {
			t.Errorf("validPackName(%q) = false, want true", s)
		}
	}
	invalid := []string{"", "..", "de/mirage", "de Mirage", "De_mirage", "x\\y"}
	for _, s := range invalid {
		if validPackName(s) {
			t.Errorf("validPackName(%q) = true, want false", s)
		}
	}
}

// TestInitialURL pins SPECTRA_START_HASH's validation: a "#"-rooted
// fragment loads as "/" + hash (so location.hash carries the seed and
// the router's firstRoute.query sees it — the ?probe=1 HUD latch, see
// frontend/src/lib/replay/frameprobe.js); everything else — unset/empty,
// a bare "#", a non-hash value, ASCII control bytes — falls back to the
// stock "/" so a bad seed can never change startup, and startup with
// the var unset stays byte-identical to the pre-seed behavior.
func TestInitialURL(t *testing.T) {
	tests := []struct {
		name string
		hash string
		want string
	}{
		{"unset (empty)", "", "/"},
		{"bare hash", "#", "/"},
		{"no hash prefix", "replay/1?probe=1", "/"},
		{"path, not a fragment", "/replay/1", "/"},
		{"query without hash", "?probe=1", "/"},
		{"NUL control byte", "#/x\x00y", "/"},
		{"newline control byte", "#/x\ny", "/"},
		{"DEL control byte", "#/x\x7fy", "/"},
		{"arm at boot", "#/?probe=1", "/#/?probe=1"},
		{"deep link to a replay", "#/replay/12?probe=1", "/#/replay/12?probe=1"},
		{"printable oddities pass through (still #-rooted)", "#/weird path?x=1", "/#/weird path?x=1"},
		{"non-ASCII fragment passes through (UTF-8 bytes are not control bytes)", "#/pÿ", "/#/pÿ"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := initialURL(tt.hash); got != tt.want {
				t.Fatalf("initialURL(%q) = %q, want %q", tt.hash, got, tt.want)
			}
		})
	}
}

// TestSkipFirstRunPromptFlagParses pins the developer-only
// -skip-first-run-prompt flag: it is off by default (the first-run prompt
// still blocks), it parses alongside the existing flags, and it is the only
// option it sets.
func TestSkipFirstRunPromptFlagParses(t *testing.T) {
	def, err := parseCLIArgs(nil)
	if err != nil {
		t.Fatal(err)
	}
	if def.skipFirstRunPrompt {
		t.Error("skipFirstRunPrompt is true without the flag; the first-run prompt must still block by default")
	}

	on, err := parseCLIArgs([]string{"-skip-first-run-prompt"})
	if err != nil {
		t.Fatalf("parse -skip-first-run-prompt: %v", err)
	}
	if !on.skipFirstRunPrompt {
		t.Error("-skip-first-run-prompt did not set skipFirstRunPrompt")
	}
	if on.doExtract || on.importPath != "" || on.cs2Dir != "" {
		t.Errorf("-skip-first-run-prompt set other options: %+v", on)
	}

	both, err := parseCLIArgs([]string{"-skip-first-run-prompt", "-extract", "-cs2", "/x"})
	if err != nil {
		t.Fatalf("parse combined flags: %v", err)
	}
	if !both.skipFirstRunPrompt || !both.doExtract || both.cs2Dir != "/x" {
		t.Errorf("combined flags = %+v, want skip, extract and cs2=/x", both)
	}
	if _, err := parseCLIArgs([]string{"-no-such-flag"}); err == nil {
		t.Error("an unknown flag parsed without error")
	}
}

// TestMapsFlagParses pins -maps: it takes the run's map list with -extract and
// is empty by default (the saved selection applies).
func TestMapsFlagParses(t *testing.T) {
	def, err := parseCLIArgs([]string{"-extract"})
	if err != nil {
		t.Fatal(err)
	}
	if def.maps != "" {
		t.Errorf("maps = %q without the flag, want empty (the saved selection)", def.maps)
	}
	o, err := parseCLIArgs([]string{"-extract", "-maps", "de_dust2,de_nuke"})
	if err != nil {
		t.Fatalf("parse -maps: %v", err)
	}
	if got := parseMapList(o.maps); len(got) != 2 || got[0] != "de_dust2" || got[1] != "de_nuke" {
		t.Errorf("parsed maps = %v, want de_dust2 and de_nuke", got)
	}
}

// TestValidPackTile pins the radar tile route: tiles/<section>/index.json
// and tiles/<section>/<level>/<x>_<y>.webp pass; any other depth, a
// traversal, a sign, a leading zero (an alias of the same tile), an
// over-long or non-canonical field, or a level past 15 fails.
func TestValidPackTile(t *testing.T) {
	valid := []string{
		"tiles/default/index.json",
		"tiles/lower/index.json",
		"tiles/default/0/0_0.webp",
		"tiles/lower/3/4_5.webp",
		"tiles/upper_2/15/0_1023.webp",
		"tiles/a/6/9999_9999.webp",
	}
	for _, f := range valid {
		if !validPackTile(f) {
			t.Errorf("validPackTile(%q) = false, want true", f)
		}
	}
	invalid := []string{
		"",
		"tiles",
		"tiles/",
		"tiles//index.json",
		"tiles/default",
		"tiles/default/index.jpg",
		"tiles/default/index.json/x",
		"tiles/default/0/0_0.webp/x",
		"tiles/default/0/0_0.png",
		"tiles/default/0/0_0",
		"tiles/default/0/0-0.webp",
		"tiles/default/0/0_0_1.webp",
		"tiles/default/0/_0.webp",
		"tiles/default/0/0_.webp",
		"tiles/default/0/00_1.webp",                          // leading zero: alias of 0_1
		"tiles/default/0/01_1.webp",                          // leading zero
		"tiles/default/0/-1_0.webp",                          // sign
		"tiles/default/0/+1_0.webp",                          // sign
		"tiles/default/0/12345_0.webp",                       // more than 4 digits
		"tiles/default/0/1a_0.webp",                          // not decimal
		"tiles/default/16/0_0.webp",                          // level past 15
		"tiles/default/015/0_0.webp",                         // leading zero level
		"tiles/default/-1/0_0.webp",                          // negative level
		"tiles/default/00/0_0.webp",                          // leading zero level
		"tiles/default/0/..webp",                             // traversal shape
		"tiles/../0/0_0.webp",                                // traversal section
		"tiles/..%2Fx/index.json",                            // escaped slash in the section
		"tiles/Default/index.json",                           // uppercase section
		"tiles/default.x/index.json",                         // dot in section
		"tiles/default-x/index.json",                         // dash in section
		"tiles/abcdefghijklmnopqrstuvwxyz0123456/index.json", // 33-byte section
		"tiles/default/0/0_0.webp/../../meta.json",
		"other/default/index.json",
		"tiles/default/0/0_0.webp.bak",
	}
	for _, f := range invalid {
		if validPackTile(f) {
			t.Errorf("validPackTile(%q) = true, want false", f)
		}
	}
}

// writeTileIndexFixture writes the tile index of a map's default section in the
// live maps folder: the file that makes a pack's files complete (mappack.TilesComplete).
func writeTileIndexFixture(t *testing.T, name string) {
	t.Helper()
	dir := filepath.Join(data.MapsDir(), name, "tiles", "default")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "index.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
}
