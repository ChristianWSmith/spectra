package annotation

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
)

// This file reads a bundle back (WriteBundle's layout, bundle.go). The archive is staged into a
// directory and validated there before anything is written to the database: only the entries the
// manifest lists are read, each one to its declared size, and its SHA-256 is checked as it is
// copied. Pictures are normalised again by the picture pipeline, so the stored bytes are the ones
// this install would have stored itself.

// ErrBundleInvalid is returned for any bundle that fails validation. The detail after it says why.
var ErrBundleInvalid = errors.New("couldn't import the notes: the file is not a valid notes bundle")

var (
	bundleUUID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	bundleSHA  = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// StagedPicture is one file of a validated bundle: a picture, normalised, or a voice note, checked
// and kept as it is. Kind is 'image' or 'audio' (the annotation_media kinds). It is written into
// the staging directory under its SHA256, the name it is stored under. Path is that file.
type StagedPicture struct {
	SHA256 string
	Kind   string
	Mime   string
	Width  int
	Height int
	Size   int
	Path   string
}

// StagedRecord is a record of a validated bundle: the text and marks as they will be stored, and
// the pictures it holds by their staged names, in order.
type StagedRecord struct {
	ID         string
	Tick       int
	Commentary string
	Marks      string
	Images     []string
	Audio      []string
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// StagedBundle is a bundle that passed validation.
type StagedBundle struct {
	Manifest BundleManifest
	Records  []StagedRecord
	Pictures []StagedPicture
}

// StageBundle reads the bundle at bundlePath into dir (an empty directory the caller removes
// afterwards) and validates it. Any refusal is an error wrapping ErrBundleInvalid, or the picture
// pipeline's own refusal for a picture that is not valid.
func StageBundle(bundlePath, dir string) (*StagedBundle, error) {
	zr, err := zip.OpenReader(bundlePath)
	if err != nil {
		return nil, invalid("the file cannot be read as an archive")
	}
	defer func() { _ = zr.Close() }()

	files := map[string]*zip.File{}
	for _, f := range zr.File {
		if !safeBundleName(f.Name) {
			return nil, invalid("entry %q is not part of the bundle layout", f.Name)
		}
		if _, dup := files[f.Name]; dup {
			return nil, invalid("entry %q appears twice", f.Name)
		}
		if !f.Mode().IsRegular() {
			return nil, invalid("entry %q is not a regular file", f.Name)
		}
		files[f.Name] = f
	}
	mf, ok := files[BundleManifestName]
	if !ok {
		return nil, invalid("there is no manifest")
	}
	manBytes, err := readDeclared(mf)
	if err != nil {
		return nil, err
	}
	man, err := decodeManifest(manBytes)
	if err != nil {
		return nil, err
	}

	listed := map[string]BundleEntry{}
	for _, e := range man.Entries {
		if !safeBundleName(e.Name) || e.Name == BundleManifestName {
			return nil, invalid("entry %q is not part of the bundle layout", e.Name)
		}
		if _, dup := listed[e.Name]; dup {
			return nil, invalid("entry %q is listed twice", e.Name)
		}
		if e.Size < 0 || !bundleSHA.MatchString(e.SHA256) {
			return nil, invalid("entry %q has no valid size or hash", e.Name)
		}
		if strings.HasPrefix(e.Name, BundleMediaPrefix) && strings.TrimPrefix(e.Name, BundleMediaPrefix) != e.SHA256 {
			return nil, invalid("picture %q is named for another hash", e.Name)
		}
		listed[e.Name] = e
	}
	for name := range files {
		if name == BundleManifestName {
			continue
		}
		if _, ok := listed[name]; !ok {
			return nil, invalid("entry %q is not in the manifest", name)
		}
	}
	docEntry, ok := listed[BundleDocumentName]
	if !ok {
		return nil, invalid("the manifest does not list the document")
	}

	// Pictures first: every one listed is staged, normalised and named by its new hash.
	pictures := map[string]StagedPicture{}
	var staged []StagedPicture
	for name, e := range listed {
		if !strings.HasPrefix(name, BundleMediaPrefix) {
			continue
		}
		f, ok := files[name]
		if !ok {
			return nil, invalid("picture %q is listed but missing", name)
		}
		if f.UncompressedSize64 != uint64(e.Size) {
			return nil, invalid("picture %q has the wrong size", name)
		}
		p, err := stageFile(f, e, dir)
		if err != nil {
			return nil, err
		}
		pictures[e.SHA256] = p
		staged = append(staged, p)
	}

	// The document: its size and hash are checked, then its records.
	f, ok := files[BundleDocumentName]
	if !ok {
		return nil, invalid("the document is listed but missing")
	}
	if f.UncompressedSize64 != uint64(docEntry.Size) {
		return nil, invalid("the document has the wrong size")
	}
	docBytes, err := readVerified(f, docEntry)
	if err != nil {
		return nil, err
	}
	records, err := stageRecords(docBytes, pictures)
	if err != nil {
		return nil, err
	}
	used := map[string]bool{}
	for _, r := range records {
		for _, sha := range append(append([]string{}, r.Images...), r.Audio...) {
			used[sha] = true
		}
	}
	for _, p := range staged {
		if !used[p.SHA256] {
			return nil, invalid("picture %s is held by no record", p.SHA256)
		}
	}
	return &StagedBundle{Manifest: man, Records: records, Pictures: staged}, nil
}

// invalid wraps ErrBundleInvalid with the reason.
func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrBundleInvalid, fmt.Sprintf(format, args...))
}

// safeBundleName accepts only the layout's names: the manifest, the document, and media/<sha256>.
// No absolute path, no backslash, no empty, "." or ".." segment, no directory entry.
func safeBundleName(name string) bool {
	if name == BundleManifestName || name == BundleDocumentName {
		return true
	}
	if !strings.HasPrefix(name, BundleMediaPrefix) {
		return false
	}
	if strings.ContainsAny(name, "\\:") || path.Clean(name) != name {
		return false
	}
	return bundleSHA.MatchString(strings.TrimPrefix(name, BundleMediaPrefix))
}

// readDeclared reads one entry to the size the archive declares for it. Reading stops one byte past
// that size, so an entry that expands further is refused without being read to its end.
func readDeclared(f *zip.File) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, invalid("entry %q cannot be opened", f.Name)
	}
	defer func() { _ = rc.Close() }()
	data, err := io.ReadAll(io.LimitReader(rc, int64(f.UncompressedSize64)+1))
	if err != nil {
		return nil, invalid("entry %q cannot be read", f.Name)
	}
	if uint64(len(data)) != f.UncompressedSize64 {
		return nil, invalid("entry %q is not the size its header declares", f.Name)
	}
	return data, nil
}

// readVerified reads an entry to its manifest size and checks its SHA-256.
func readVerified(f *zip.File, e BundleEntry) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, invalid("entry %q cannot be opened", e.Name)
	}
	defer func() { _ = rc.Close() }()
	h := sha256.New()
	var buf bytes.Buffer
	n, err := io.Copy(io.MultiWriter(&buf, h), io.LimitReader(rc, e.Size+1))
	if err != nil {
		return nil, invalid("entry %q cannot be read", e.Name)
	}
	if n != e.Size || hex.EncodeToString(h.Sum(nil)) != e.SHA256 {
		return nil, invalid("entry %q does not match the manifest", e.Name)
	}
	return buf.Bytes(), nil
}

// stageFile dispatches one picture or voice note on its manifest mime: a voice note is checked as
// a WAV file, anything else goes through the picture pipeline. Image Normalize never sees audio.
func stageFile(f *zip.File, e BundleEntry, dir string) (StagedPicture, error) {
	if e.Mime == AudioMime {
		return stageAudio(f, e, dir)
	}
	return stagePicture(f, e, dir)
}

// stagePicture copies one picture to dir, verifies it, normalises it and writes the normalised
// bytes under their new hash.
func stagePicture(f *zip.File, e BundleEntry, dir string) (StagedPicture, error) {
	if e.Size > MaxImageBytes {
		return StagedPicture{}, &Refusal{Code: CodeImageTooLarge}
	}
	data, err := readVerified(f, e)
	if err != nil {
		return StagedPicture{}, err
	}
	pic, err := Normalize(data)
	if err != nil {
		return StagedPicture{}, err
	}
	dst := filepath.Join(dir, pic.SHA256)
	if err := os.WriteFile(dst, pic.Bytes, 0o600); err != nil {
		return StagedPicture{}, fmt.Errorf("couldn't import the notes: %w", err)
	}
	return StagedPicture{SHA256: pic.SHA256, Kind: "image", Mime: pic.Mime, Width: pic.Width, Height: pic.Height, Size: len(pic.Bytes), Path: dst}, nil
}

// stageAudio copies one voice note to dir, streamed and hashed as it goes (no length limit), and
// checks it against the WAV layout and the manifest's size and hash. It is kept byte for byte.
func stageAudio(f *zip.File, e BundleEntry, dir string) (StagedPicture, error) {
	rc, err := f.Open()
	if err != nil {
		return StagedPicture{}, invalid("entry %q cannot be opened", e.Name)
	}
	defer func() { _ = rc.Close() }()
	tmp, err := os.CreateTemp(dir, ".audio-*")
	if err != nil {
		return StagedPicture{}, fmt.Errorf("couldn't import the notes: %w", err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(tmp, h), io.LimitReader(rc, e.Size+1))
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return StagedPicture{}, invalid("entry %q cannot be read", e.Name)
	}
	if n != e.Size || hex.EncodeToString(h.Sum(nil)) != e.SHA256 {
		return StagedPicture{}, invalid("entry %q does not match the manifest", e.Name)
	}
	in, err := os.Open(tmp.Name())
	if err != nil {
		return StagedPicture{}, fmt.Errorf("couldn't import the notes: %w", err)
	}
	defer func() { _ = in.Close() }()
	if _, err := ReadWAVHead(in, n); err != nil {
		return StagedPicture{}, invalid("voice note %q is not a valid recording", e.Name)
	}
	dst := filepath.Join(dir, e.SHA256)
	if err := os.Rename(tmp.Name(), dst); err != nil {
		return StagedPicture{}, fmt.Errorf("couldn't import the notes: %w", err)
	}
	return StagedPicture{SHA256: e.SHA256, Kind: "audio", Mime: AudioMime, Size: int(n), Path: dst}, nil
}

// decodeManifest parses manifest.json and checks its own fields. Unknown fields are refused.
func decodeManifest(data []byte) (BundleManifest, error) {
	var m BundleManifest
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&m); err != nil {
		return m, invalid("the manifest is not readable")
	}
	if dec.More() {
		return m, invalid("the manifest has trailing data")
	}
	if m.Format != BundleFormat || m.FormatVersion != BundleFormatVersion {
		return m, invalid("the format is not %s version %d", BundleFormat, BundleFormatVersion)
	}
	if !bundleSHA.MatchString(m.MatchHash) {
		return m, invalid("the manifest has no valid match hash")
	}
	if !bundleUUID.MatchString(m.Annotator.UUID) {
		return m, invalid("the manifest has no valid annotator")
	}
	if m.ExportedAt.IsZero() {
		return m, invalid("the manifest has no export time")
	}
	return m, nil
}

// stageRecords decodes document.json and validates each record with the same rules a save uses:
// the id, the tick, the commentary, the marks, and a record with some content. Its pictures must be
// in the bundle; they are replaced by their normalised names.
func stageRecords(data []byte, pictures map[string]StagedPicture) ([]StagedRecord, error) {
	var doc BundleDocument
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&doc); err != nil {
		return nil, invalid("the document is not readable")
	}
	if dec.More() {
		return nil, invalid("the document has trailing data")
	}
	seen := map[string]bool{}
	out := make([]StagedRecord, 0, len(doc.Records))
	for i, r := range doc.Records {
		if !bundleUUID.MatchString(r.ID) || seen[r.ID] {
			return nil, invalid("record %d has no valid or unique id", i)
		}
		seen[r.ID] = true
		if r.Tick < 0 {
			return nil, invalid("record %d has a negative tick", i)
		}
		if r.CreatedAt.IsZero() || r.UpdatedAt.IsZero() {
			return nil, invalid("record %d has no timestamps", i)
		}
		commentary, err := CleanCommentary(r.Commentary)
		if err != nil {
			return nil, invalid("record %d has invalid commentary", i)
		}
		raw := r.Marks
		if len(raw) == 0 || string(raw) == "null" {
			raw = json.RawMessage("[]")
		}
		marks, err := Decode(raw)
		if err != nil {
			return nil, invalid("record %d has invalid marks", i)
		}
		encoded, err := Encode(marks)
		if err != nil {
			return nil, invalid("record %d has invalid marks", i)
		}
		rec := StagedRecord{ID: r.ID, Tick: r.Tick, Commentary: commentary, Marks: string(encoded),
			Images: []string{}, Audio: []string{}, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
		for _, img := range r.Images {
			p, ok := pictures[img.SHA256]
			if !ok || p.Kind != "image" {
				return nil, invalid("record %d names a picture the bundle does not hold", i)
			}
			rec.Images = append(rec.Images, p.SHA256)
		}
		for _, a := range r.Audio {
			p, ok := pictures[a.SHA256]
			if !ok || p.Kind != "audio" {
				return nil, invalid("record %d names a voice note the bundle does not hold", i)
			}
			rec.Audio = append(rec.Audio, p.SHA256)
		}
		if err := CheckRecordContent(commentary, marks, len(rec.Images), len(rec.Audio)); err != nil {
			return nil, invalid("record %d is empty", i)
		}
		out = append(out, rec)
	}
	return out, nil
}
