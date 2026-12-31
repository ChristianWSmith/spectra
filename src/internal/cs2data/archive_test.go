package cs2data

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/mappack"
	"github.com/ChristianWSmith/spectra/internal/models"
)

// synthetic writes a small fake data set under a temp dir and returns its contents.
func synthetic(t *testing.T) (string, Contents) {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"maps/de_dust2/tiles/0.webp":      "tile-bytes",
		"maps/de_dust2/loading.png":       "loading",
		"render/de_dust2.render":          "render",
		"render/de_dust2.doors":           "doors",
		"icons/ak47.svg":                  "<svg/>",
		"sounds/nova-1.wav":               "wav",
		"map-renders/de_dust2/fhd/a.webp": "r",
	}
	var items []Item
	for name, body := range files {
		local := filepath.Join(dir, "src", filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(local), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(local, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		items = append(items, Item{Name: name, Local: local})
	}
	db, err := EncodeDatabase(Database{
		Packs:   []PackRow{{Pack: models.MapPack{Map: "de_dust2", ExtractorVersion: mappack.ExtractorVersion}}},
		Weapons: []WeaponRow{{Key: "ak47", MaxRunSpeed: 215, MoveInaccuracy: 1.5}},
		Prices:  map[string]int{"ak47": 2700},
		Sides:   map[string]string{"ak47": "t"},
	})
	if err != nil {
		t.Fatal(err)
	}
	return dir, Contents{Maps: []string{"de_dust2"}, Items: items, Database: db, AppVersion: "test"}
}

// buildZip writes a raw archive: the manifest first, then the entries as given (name, body).
func buildZip(t *testing.T, path string, m Manifest, db []byte, entries [][2]string) {
	t.Helper()
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range append([][2]string{{ManifestName, string(raw)}, {DatabaseName, string(db)}}, entries...) {
		w, err := zw.Create(e[0])
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(e[1])); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func goodManifest(entries map[string]string) Manifest {
	m := Manifest{Format: FormatName, Version: ArchiveVersion, ExtractorVersion: mappack.ExtractorVersion, Maps: []string{"de_dust2"}}
	for name, body := range entries {
		size, sum := int64(len(body)), sha(body)
		m.Files = append(m.Files, FileEntry{Path: name, Size: size, SHA256: sum})
	}
	return m
}

func TestRoundTripUnpacksTheSameBytes(t *testing.T) {
	src, c := synthetic(t)
	dest := filepath.Join(t.TempDir(), "data.zip")
	if err := Write(dest, c); err != nil {
		t.Fatal(err)
	}
	a, err := Open(dest)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = a.Close() }()
	if err := a.Check(nil); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if err := a.Unpack(root, nil); err != nil {
		t.Fatal(err)
	}
	for _, it := range c.Items {
		want, _ := os.ReadFile(it.Local)
		got, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(it.Name)))
		if err != nil || !bytes.Equal(want, got) {
			t.Fatalf("%s: unpacked bytes differ (%v)", it.Name, err)
		}
	}
	_ = src
	// The manifest is the first entry, and the stored kinds are stored, not deflated.
	zr, err := zip.OpenReader(dest)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = zr.Close() }()
	if zr.File[0].Name != ManifestName {
		t.Fatalf("first entry is %s, want %s", zr.File[0].Name, ManifestName)
	}
	for _, f := range zr.File {
		if strings.HasSuffix(f.Name, ".webp") && f.Method != zip.Store {
			t.Fatalf("%s is deflated; compressed kinds must be stored", f.Name)
		}
	}
}

func TestWriteFailureKeepsExistingFileAndLeavesNoTemp(t *testing.T) {
	_, c := synthetic(t)
	dir := t.TempDir()
	dest := filepath.Join(dir, "data.zip")
	if err := os.WriteFile(dest, []byte("previous"), 0o644); err != nil {
		t.Fatal(err)
	}
	c.Items = append(c.Items, Item{Name: "icons/missing.svg", Local: filepath.Join(dir, "nope.svg")})
	if err := Write(dest, c); err == nil {
		t.Fatal("a missing data file must fail the export")
	}
	if got, _ := os.ReadFile(dest); string(got) != "previous" {
		t.Fatalf("existing file changed: %q", got)
	}
	left, _ := filepath.Glob(filepath.Join(dir, "*.tmp"))
	if len(left) != 0 {
		t.Fatalf("temp files left behind: %v", left)
	}
}

func TestRefusesWrongFormatAndVersions(t *testing.T) {
	db := mustDB(t)
	cases := map[string]func(m *Manifest){
		"format":    func(m *Manifest) { m.Format = "other" },
		"archive":   func(m *Manifest) { m.Version = ArchiveVersion + 1 },
		"extractor": func(m *Manifest) { m.ExtractorVersion = mappack.ExtractorVersion + 1 },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			m := goodManifest(map[string]string{})
			mutate(&m)
			path := filepath.Join(t.TempDir(), "a.zip")
			buildZip(t, path, m, db, nil)
			_, err := Open(path)
			if err == nil {
				t.Fatal("refused version or format expected")
			}
			if name == "archive" && !strings.Contains(err.Error(), "version 1") {
				t.Fatalf("message must name both versions: %v", err)
			}
		})
	}
}

func TestRefusesDamagedArchives(t *testing.T) {
	db := mustDB(t)
	good := map[string]string{"icons/ak47.svg": "<svg/>"}
	cases := map[string]func(t *testing.T, dir string) string{
		"damaged data": func(t *testing.T, dir string) string {
			// The manifest names the right size and digest, the entry holds other bytes.
			m := goodManifest(good)
			path := filepath.Join(dir, "a.zip")
			buildZip(t, path, m, db, [][2]string{{"icons/ak47.svg", "<svg/>X"}})
			return path
		},
		"extra entry": func(t *testing.T, dir string) string {
			path := filepath.Join(dir, "a.zip")
			buildZip(t, path, goodManifest(good), db, [][2]string{{"icons/ak47.svg", "<svg/>"}, {"icons/extra.svg", "x"}})
			return path
		},
		"missing entry": func(t *testing.T, dir string) string {
			path := filepath.Join(dir, "a.zip")
			buildZip(t, path, goodManifest(good), db, nil)
			return path
		},
		"traversal": func(t *testing.T, dir string) string {
			path := filepath.Join(dir, "a.zip")
			buildZip(t, path, goodManifest(map[string]string{"maps/de_dust2/../../evil": "x"}), db, [][2]string{{"maps/de_dust2/../../evil", "x"}})
			return path
		},
		"oversized": func(t *testing.T, dir string) string {
			m := goodManifest(good)
			m.Files[0].Size = MaxFileBytes + 1
			path := filepath.Join(dir, "a.zip")
			buildZip(t, path, m, db, [][2]string{{"icons/ak47.svg", "<svg/>"}})
			return path
		},
		"cut off": func(t *testing.T, dir string) string {
			src := filepath.Join(dir, "good.zip")
			buildZip(t, src, goodManifest(good), db, [][2]string{{"icons/ak47.svg", "<svg/>"}})
			raw, _ := os.ReadFile(src)
			path := filepath.Join(dir, "cut.zip")
			_ = os.WriteFile(path, raw[:len(raw)/2], 0o644)
			return path
		},
	}
	for name, make := range cases {
		t.Run(name, func(t *testing.T) {
			path := make(t, t.TempDir())
			a, err := Open(path)
			if err == nil {
				defer func() { _ = a.Close() }()
				err = a.Check(nil)
			}
			if err == nil {
				t.Fatalf("%s must be refused", name)
			}
		})
	}
}

func TestEntryNames(t *testing.T) {
	ok := []string{"database.json", "maps/de_dust2/tiles/0_0.webp", "map-renders/de_dust2/fhd/x.webp",
		"render/de_dust2.render", "render/de_dust2.render.mats", "render/de_dust2.doors", "icons/ak47.svg",
		"sounds/nova-1.wav"}
	for _, n := range ok {
		if _, valid := ValidEntry(n); !valid {
			t.Errorf("%q should be allowed", n)
		}
	}
	bad := []string{"", "/etc/passwd", "maps/de_dust2/../x", "maps/../x", "maps\\de_dust2\\x", "C:/x",
		"maps/de_dust2/", "maps/de_dust2//x", "maps/notamap/x", "render/de_dust2.exe", "icons/ak47.exe",
		"libraries/x.json", "matches/1/demo.dem", "settings.json", "avatars/76561198.jpg", "maps/de_dust2/.hidden"}
	for _, n := range bad {
		if _, valid := ValidEntry(n); valid {
			t.Errorf("%q must be refused", n)
		}
	}
}

func TestDecodeDatabaseRefusesBadRows(t *testing.T) {
	maps := []string{"de_dust2"}
	bad := map[string]string{
		"unknown field":       `{"packs":[],"weapons":[{"key":"a","maxRunSpeed":1,"moveInaccuracy":1}],"prices":{"a":1},"sides":{},"extra":1}`,
		"no weapons":          `{"packs":[],"weapons":[],"prices":{"a":1}}`,
		"negative price":      `{"packs":[],"weapons":[{"key":"a","maxRunSpeed":1,"moveInaccuracy":1}],"prices":{"a":-1}}`,
		"pack not in archive": `{"packs":[{"pack":{"Map":"de_inferno","ExtractorVersion":1}}],"weapons":[{"key":"a","maxRunSpeed":1,"moveInaccuracy":1}],"prices":{"a":1}}`,
	}
	for name, raw := range bad {
		if _, err := DecodeDatabase([]byte(raw), maps); err == nil {
			t.Errorf("%s: must be refused", name)
		}
	}
}

func sha(body string) string {
	h := sha256.Sum256([]byte(body))
	return hex.EncodeToString(h[:])
}

func mustDB(t *testing.T) []byte {
	t.Helper()
	db, err := EncodeDatabase(Database{Weapons: []WeaponRow{{Key: "ak47", MaxRunSpeed: 1, MoveInaccuracy: 1}}, Prices: map[string]int{"ak47": 1}})
	if err != nil {
		t.Fatal(err)
	}
	return db
}
