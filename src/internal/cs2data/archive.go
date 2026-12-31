// Package cs2data writes and reads the CS2 data archive: one zip that carries everything a
// read extracted (map packs, render geometry, icons, sounds, high-res renders) plus the
// database rows the read writes, so the data can move to another machine or survive a
// deep clean without a new read.
//
// The archive holds no user data: no matches, demos, avatars, settings, CS2 path or
// absolute paths. manifest.json is the first entry and lists every other entry with its
// size and SHA-256. Import checks the whole archive before anything live changes (Open and
// Check), unpacks into a staging root (Unpack), and the caller promotes it.
package cs2data

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/ChristianWSmith/spectra/internal/atomicfile"
	"github.com/ChristianWSmith/spectra/internal/mappack"
)

// FormatName is the manifest's format field. Anything else is not a CS2 data archive.
const FormatName = "spectra-cs2-data"

// ArchiveVersion is the archive format version: the zip layout, the manifest shape and the
// database.json shape together. Raise it only when an archive written by the old code
// would be read wrongly by the new code (a renamed or re-shaped entry, a changed manifest
// field meaning, a changed database.json row shape). Adding an optional field that old
// readers may ignore does not need a raise. Import refuses every other version.
const ArchiveVersion = 1

// ManifestName and DatabaseName are the two entries that are not data files.
const (
	ManifestName = "manifest.json"
	DatabaseName = "database.json"
)

// Limits on what Import accepts. They bound what a damaged or hostile archive can make Spectra
// write, and they are checked against the bytes really read, not only the headers.
const (
	MaxEntries    = 200000
	MaxFileBytes  = 2 << 30   // one file
	MaxTotalBytes = 128 << 30 // the whole archive, uncompressed
	MaxPathLen    = 240
	MaxDepth      = 8
	MaxManifest   = 64 << 20 // manifest.json and database.json each
)

// FileEntry is one data file in the manifest. Path is the zip entry name (forward slashes).
type FileEntry struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// Manifest is manifest.json, the first entry of every archive.
type Manifest struct {
	Format           string      `json:"format"`
	Version          int         `json:"version"`
	ExtractorVersion int         `json:"extractorVersion"`
	AppVersion       string      `json:"appVersion"`
	Created          time.Time   `json:"created"`
	Maps             []string    `json:"maps"`
	Files            []FileEntry `json:"files"`
}

// Item is one data file to write: Name is its zip entry name, Local the file it is read from.
type Item struct {
	Name  string
	Local string
}

// Progress reports the bytes one phase has moved: done of total, cumulative. done never falls and never
// exceeds total, and a phase that completes ends at (total, total). A nil Progress is silent.
type Progress func(done, total int64)

// meter counts the bytes of one phase against its total and reports them to fn.
type meter struct {
	fn    Progress
	total int64
	done  int64
}

func newMeter(fn Progress, total int64) *meter {
	return &meter{fn: fn, total: total}
}

// add counts n more bytes, never past the total.
func (m *meter) add(n int64) {
	if m == nil || n <= 0 {
		return
	}
	if m.done+n > m.total {
		n = m.total - m.done
	}
	m.done += n
	m.report()
}

// end is the phase's last report: every byte of the total is done.
func (m *meter) end() {
	if m == nil {
		return
	}
	m.done = m.total
	m.report()
}

func (m *meter) report() {
	if m.fn != nil {
		m.fn(m.done, m.total)
	}
}

// reader returns r with its bytes counted by m.
func (m *meter) reader(r io.Reader) io.Reader {
	if m == nil || m.fn == nil {
		return r
	}
	return &meteredReader{r: r, m: m}
}

type meteredReader struct {
	r io.Reader
	m *meter
}

func (mr *meteredReader) Read(b []byte) (int, error) {
	n, err := mr.r.Read(b)
	mr.m.add(int64(n))
	return n, err
}

// Contents is what Write puts in an archive. Database is database.json's bytes (see Database).
type Contents struct {
	Maps       []string
	Items      []Item
	Database   []byte
	AppVersion string
	Now        time.Time
	// Hashed and Written report the two passes over the data files: the digests the manifest needs
	// (the first pass), then the zip entries (the second). Both total the items' bytes.
	Hashed  Progress
	Written Progress
}

// storedExts are the already-compressed kinds: they are stored, not deflated.
var storedExts = map[string]bool{".webp": true, ".png": true, ".mp3": true, ".zst": true}

// digestFile returns the size and SHA-256 of the file at local, counting its bytes on m.
func digestFile(local string, m *meter) (int64, string, error) {
	f, err := os.Open(local)
	if err != nil {
		return 0, "", err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	n, err := io.Copy(h, m.reader(f))
	if err != nil {
		return 0, "", err
	}
	return n, hex.EncodeToString(h.Sum(nil)), nil
}

// Write writes the archive to dest. The bytes go to a temp file beside dest, which is renamed over
// dest only when the whole archive is written, so a failed write leaves no half archive and an
// existing dest survives. Each data file is streamed; nothing is held whole in memory.
func Write(dest string, c Contents) error {
	if err := validateContents(c); err != nil {
		return err
	}
	var total int64
	for _, it := range c.Items {
		fi, err := os.Stat(it.Local)
		if err != nil {
			return fmt.Errorf("export: %s: %w", it.Name, err)
		}
		total += fi.Size()
	}
	// The manifest comes first, so every digest is taken before anything is written (a read pass).
	hashed := newMeter(c.Hashed, total)
	files := make([]FileEntry, 0, len(c.Items))
	for _, it := range c.Items {
		size, sum, err := digestFile(it.Local, hashed)
		if err != nil {
			return fmt.Errorf("export: %s: %w", it.Name, err)
		}
		files = append(files, FileEntry{Path: it.Name, Size: size, SHA256: sum})
	}
	hashed.end()
	created := c.Now
	if created.IsZero() {
		created = time.Now().UTC()
	}
	m := Manifest{
		Format: FormatName, Version: ArchiveVersion, ExtractorVersion: mappack.ExtractorVersion,
		AppVersion: c.AppVersion, Created: created, Maps: c.Maps, Files: files,
	}
	manifest, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return fmt.Errorf("export: manifest: %w", err)
	}

	tmp, err := os.CreateTemp(filepath.Dir(dest), filepath.Base(dest)+".*.tmp")
	if err != nil {
		return fmt.Errorf("export: %w", err)
	}
	tmpName := tmp.Name()
	done := false
	defer func() {
		if !done {
			_ = tmp.Close()
			_ = os.Remove(tmpName)
		}
	}()
	zw := zip.NewWriter(tmp)
	if err := addBytes(zw, ManifestName, manifest, zip.Deflate); err != nil {
		return fmt.Errorf("export: %w", err)
	}
	if err := addBytes(zw, DatabaseName, c.Database, zip.Deflate); err != nil {
		return fmt.Errorf("export: %w", err)
	}
	written := newMeter(c.Written, total)
	for _, it := range c.Items {
		if err := addFile(zw, it, written); err != nil {
			return fmt.Errorf("export: %s: %w", it.Name, err)
		}
	}
	written.end()
	if err := zw.Close(); err != nil {
		return fmt.Errorf("export: %w", err)
	}
	if err := tmp.Chmod(0o644); err != nil {
		return fmt.Errorf("export: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		return fmt.Errorf("export: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("export: %w", err)
	}
	if err := atomicfile.Rename(tmpName, dest); err != nil {
		_ = os.Remove(tmpName)
		done = true
		return fmt.Errorf("export: %w", err)
	}
	done = true
	return nil
}

// validateContents refuses an export whose entries would not pass Open: every name must be an
// allowed entry, and every file must be readable (checked by digestFile in Write).
func validateContents(c Contents) error {
	if len(c.Database) == 0 {
		return errors.New("export: no database rows to write")
	}
	seen := map[string]bool{}
	for _, it := range c.Items {
		if _, ok := ValidEntry(it.Name); !ok {
			return fmt.Errorf("export: %q is not a data file the archive carries", it.Name)
		}
		if seen[it.Name] {
			return fmt.Errorf("export: %q is listed twice", it.Name)
		}
		seen[it.Name] = true
	}
	if len(c.Items) > MaxEntries {
		return errors.New("export: too many files")
	}
	return nil
}

func addBytes(zw *zip.Writer, name string, data []byte, method uint16) error {
	w, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: method, Modified: time.Now()})
	if err != nil {
		return err
	}
	_, err = w.Write(data)
	return err
}

func addFile(zw *zip.Writer, it Item, m *meter) error {
	in, err := os.Open(it.Local)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	method := zip.Deflate
	if storedExts[strings.ToLower(path.Ext(it.Name))] {
		method = zip.Store
	}
	w, err := zw.CreateHeader(&zip.FileHeader{Name: it.Name, Method: method, Modified: time.Now()})
	if err != nil {
		return err
	}
	_, err = io.Copy(w, m.reader(in))
	return err
}

// Archive is an opened archive. Open reads only the manifest and the entry list; Check reads every
// entry and verifies it; Unpack writes the entries into a staging root.
type Archive struct {
	Manifest Manifest
	zr       *zip.ReadCloser
	byName   map[string]*zip.File
}

// Open opens path and checks what can be checked without reading the data: the manifest comes
// first and names this format, archive version and extractor version (each refusal names both
// versions); every entry is an allowed name, appears once, and is listed in the manifest; every
// manifest file is in the zip; the counts and declared sizes are within the limits.
func Open(src string) (*Archive, error) {
	zr, err := zip.OpenReader(src)
	if err != nil {
		return nil, fmt.Errorf("the file is not a readable archive (it may be cut off or damaged): %w", err)
	}
	a := &Archive{zr: zr, byName: map[string]*zip.File{}}
	if err := a.open(); err != nil {
		_ = zr.Close()
		return nil, err
	}
	return a, nil
}

// Close releases the zip file.
func (a *Archive) Close() error { return a.zr.Close() }

// checkMapOf refuses a map file of a map the manifest does not list (its pack, geometry or render
// would otherwise be written with no row or no archive map to match it).
func (a *Archive) checkMapOf(name string, mapSet map[string]bool) error {
	parts := strings.Split(name, "/")
	if len(parts) < 2 {
		return nil
	}
	switch parts[0] {
	case "maps", "map-renders":
		if !mapSet[parts[1]] {
			return fmt.Errorf("the archive holds %q, but the manifest does not list the map %s", name, parts[1])
		}
	case "render":
		stem, _, _ := strings.Cut(parts[1], ".")
		if !mapSet[stem] {
			return fmt.Errorf("the archive holds %q, but the manifest does not list the map %s", name, stem)
		}
	}
	return nil
}

func (a *Archive) open() error {
	if len(a.zr.File) == 0 || a.zr.File[0].Name != ManifestName {
		return errors.New("the archive does not start with manifest.json, so it is not a Spectra CS2 data archive")
	}
	if len(a.zr.File) > MaxEntries {
		return fmt.Errorf("the archive holds %d entries; the limit is %d", len(a.zr.File), MaxEntries)
	}
	raw, err := readLimited(a.zr.File[0], MaxManifest)
	if err != nil {
		return fmt.Errorf("the manifest could not be read: %w", err)
	}
	var m Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return fmt.Errorf("the manifest is damaged: %w", err)
	}
	if m.Format != FormatName {
		return fmt.Errorf("the archive is not a Spectra CS2 data archive (format %q)", m.Format)
	}
	if m.Version != ArchiveVersion {
		return fmt.Errorf("the archive is format version %d, and this Spectra reads only version %d; use a Spectra that writes version %d", m.Version, ArchiveVersion, m.Version)
	}
	if m.ExtractorVersion != mappack.ExtractorVersion {
		return fmt.Errorf("the archive was extracted with extractor version %d, and this Spectra uses extractor version %d; read the CS2 data again on this version", m.ExtractorVersion, mappack.ExtractorVersion)
	}
	mapSet := map[string]bool{}
	for _, name := range m.Maps {
		if !mappack.IsMapName(name) {
			return fmt.Errorf("the manifest names %q as a map, which is not an official map", name)
		}
		if mapSet[name] {
			return fmt.Errorf("the manifest lists the map %s twice", name)
		}
		mapSet[name] = true
	}
	listed := map[string]FileEntry{}
	var total int64
	for _, f := range m.Files {
		if _, ok := ValidEntry(f.Path); !ok {
			return fmt.Errorf("the manifest names %q, which is not a data file the archive carries", f.Path)
		}
		if _, dup := listed[f.Path]; dup {
			return fmt.Errorf("the manifest lists %q twice", f.Path)
		}
		if f.Size < 0 || f.Size > MaxFileBytes {
			return fmt.Errorf("%q is %d bytes; the limit is %d", f.Path, f.Size, int64(MaxFileBytes))
		}
		if !validSHA(f.SHA256) {
			return fmt.Errorf("the manifest has no valid checksum for %q", f.Path)
		}
		total += f.Size
		if total > MaxTotalBytes {
			return fmt.Errorf("the archive holds more than %d bytes of data; the limit is %d", total, int64(MaxTotalBytes))
		}
		listed[f.Path] = f
	}
	if len(m.Files) > MaxEntries {
		return fmt.Errorf("the manifest lists %d files; the limit is %d", len(m.Files), MaxEntries)
	}
	for _, zf := range a.zr.File[1:] {
		if _, ok := ValidEntry(zf.Name); !ok {
			return fmt.Errorf("the archive holds %q, which is not a data file it may carry", zf.Name)
		}
		if _, dup := a.byName[zf.Name]; dup {
			return fmt.Errorf("the archive holds %q twice", zf.Name)
		}
		if zf.Name == DatabaseName {
			if zf.UncompressedSize64 > MaxManifest {
				return fmt.Errorf("%s is too large", DatabaseName)
			}
		} else if _, ok := listed[zf.Name]; !ok {
			return fmt.Errorf("the archive holds %q, which the manifest does not list", zf.Name)
		}
		if err := a.checkMapOf(zf.Name, mapSet); err != nil {
			return err
		}
		a.byName[zf.Name] = zf
	}
	for name := range listed {
		if _, ok := a.byName[name]; !ok {
			return fmt.Errorf("the archive is missing %q, which the manifest lists", name)
		}
	}
	if _, ok := a.byName[DatabaseName]; !ok {
		return errors.New("the archive has no database.json")
	}
	a.Manifest = m
	return nil
}

// Database returns database.json's bytes (read whole: it is small, and capped by MaxManifest).
func (a *Archive) Database() ([]byte, error) {
	return readLimited(a.byName[DatabaseName], MaxManifest)
}

// Size is the total of the data files' declared sizes: the bytes Check and Unpack walk.
func (a *Archive) Size() int64 {
	var total int64
	for _, f := range a.Manifest.Files {
		total += f.Size
	}
	return total
}

// Check reads every data file and verifies its real size and SHA-256 against the manifest. It writes
// nothing. A cut-off or damaged entry, or one that decompresses past its declared size, is an error.
// progress reports the bytes read against Size (nil is silent).
func (a *Archive) Check(progress Progress) error {
	m := newMeter(progress, a.Size())
	for _, f := range a.Manifest.Files {
		if err := verifyEntry(a.byName[f.Path], f, m); err != nil {
			return err
		}
	}
	m.end()
	return nil
}

// Unpack writes every data file under root, at its entry name (root/maps/de_dust2/...). Each file is
// verified while it is written; a mismatch is an error and the caller discards root. The caller passes
// a fresh staging root; Unpack never touches a live directory. progress reports the bytes written
// against Size (nil is silent).
func (a *Archive) Unpack(root string, progress Progress) error {
	m := newMeter(progress, a.Size())
	for _, f := range a.Manifest.Files {
		if err := unpackEntry(a.byName[f.Path], f, filepath.Join(root, filepath.FromSlash(f.Path)), m); err != nil {
			return err
		}
	}
	m.end()
	return nil
}

func unpackEntry(zf *zip.File, want FileEntry, dst string, m *meter) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	rc, err := zf.Open()
	if err != nil {
		return fmt.Errorf("%s: %w", want.Path, err)
	}
	defer func() { _ = rc.Close() }()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(out, h), io.LimitReader(m.reader(rc), want.Size+1))
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return fmt.Errorf("%s: %w", want.Path, err)
	}
	if n != want.Size || hex.EncodeToString(h.Sum(nil)) != want.SHA256 {
		return fmt.Errorf("%s: the data does not match the manifest (the archive is damaged)", want.Path)
	}
	return nil
}

func verifyEntry(zf *zip.File, want FileEntry, m *meter) error {
	rc, err := zf.Open()
	if err != nil {
		return fmt.Errorf("%s: %w", want.Path, err)
	}
	defer func() { _ = rc.Close() }()
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(m.reader(rc), want.Size+1))
	if err != nil {
		return fmt.Errorf("%s: the archive is damaged: %w", want.Path, err)
	}
	if n != want.Size || hex.EncodeToString(h.Sum(nil)) != want.SHA256 {
		return fmt.Errorf("%s: the data does not match the manifest (the archive is damaged)", want.Path)
	}
	return nil
}

func readLimited(zf *zip.File, limit int64) ([]byte, error) {
	rc, err := zf.Open()
	if err != nil {
		return nil, err
	}
	defer func() { _ = rc.Close() }()
	var buf bytes.Buffer
	n, err := io.Copy(&buf, io.LimitReader(rc, limit+1))
	if err != nil {
		return nil, err
	}
	if n > limit {
		return nil, errors.New("entry is larger than the limit")
	}
	return buf.Bytes(), nil
}

func validSHA(s string) bool {
	if len(s) != 64 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

// ---- allowed entry names ----

// segment is one safe path segment: lowercase letters, digits, underscore, hyphen and dot, not
// starting with a dot.
var segment = regexp.MustCompile(`^[a-z0-9_][a-z0-9_.-]{0,127}$`)

// ValidEntry reports whether name is an entry the archive may carry, and its kind: "database", "maps",
// "map-renders", "render", "icons" or "sounds". The shapes are:
//
//	database.json
//	maps/<map>/<file...>            the map packs (tiles, loading.png, logo.svg)
//	map-renders/<map>/<file...>     complete high-res renders
//	render/<map>.render             render geometry, with its .render.mats sidecar, .doors (only maps with doors)
//	                                and .floors (the floor map every read writes)
//	icons/<name>.svg|png            equipment icons
//	sounds/<name>.wav|mp3           sounds
//
// A map is a supported official map name. A path segment must be one safe segment: no "..",
// no slashes other than the separators of the shape, no backslash, no drive letter, no empty
// segment, no absolute path.
func ValidEntry(name string) (string, bool) {
	if name == DatabaseName {
		return "database", true
	}
	if name == "" || len(name) > MaxPathLen || strings.ContainsAny(name, "\\:") || strings.HasPrefix(name, "/") {
		return "", false
	}
	parts := strings.Split(name, "/")
	if len(parts) < 2 || len(parts) > MaxDepth {
		return "", false
	}
	for _, p := range parts {
		if p == "" || p == "." || p == ".." {
			return "", false
		}
	}
	switch parts[0] {
	case "maps", "map-renders":
		if len(parts) < 3 || !mappack.IsMapName(parts[1]) {
			return "", false
		}
		for _, p := range parts[2:] {
			if !segment.MatchString(p) {
				return "", false
			}
		}
		return parts[0], true
	case "render":
		if len(parts) != 2 {
			return "", false
		}
		for _, ext := range []string{".render.mats", ".render", ".doors", ".floors"} {
			if stem, ok := strings.CutSuffix(parts[1], ext); ok && mappack.IsMapName(stem) {
				return "render", true
			}
		}
		return "", false
	case "icons":
		if len(parts) == 2 && mappack.ValidIconFileBase(parts[1]) {
			return "icons", true
		}
	case "sounds":
		if len(parts) == 2 && mappack.ValidSoundFileBase(parts[1]) {
			return "sounds", true
		}
	}
	return "", false
}
