package annotation

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"sort"
	"strings"
	"testing"
	"time"
)

// bundleTestPictures stores the given bytes under their hashes, the way OpenMedia serves them.
func bundleTestPictures(blobs ...string) (map[string][]byte, []string) {
	files := map[string][]byte{}
	var names []string
	for _, b := range blobs {
		sum := sha256.Sum256([]byte(b))
		h := hex.EncodeToString(sum[:])
		files[h] = []byte(b)
		names = append(names, h)
	}
	return files, names
}

func bundleTestOpener(files map[string][]byte) func(string) (io.ReadCloser, error) {
	return func(sha string) (io.ReadCloser, error) {
		data, ok := files[sha]
		if !ok {
			return nil, errors.New("no such file")
		}
		return io.NopCloser(bytes.NewReader(data)), nil
	}
}

var bundleTestMatchHash = strings.Repeat("ab", 32)

var bundleTestMarks = json.RawMessage(`[{"id":"6f1c2b3a-1111-4222-8333-444455556666","kind":"circle","layer":"default","color":"c1","center":[10,20],"radius":5}]`)

// bundleTestSource is two notes: the first holds a picture and a shared picture, the second
// holds the shared picture again and has no marks of its own.
func bundleTestSource(t *testing.T) (BundleSource, map[string][]byte) {
	t.Helper()
	files, names := bundleTestPictures("picture one bytes", "shared picture bytes")
	at := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	info := func(h string) BundleImage {
		return BundleImage{SHA256: h, Mime: "image/png", Width: 10, Height: 20}
	}
	src := BundleSource{
		ProducerVersion: "test",
		ExportedAt:      at,
		MatchHash:       bundleTestMatchHash,
		Annotator:       BundleAnnotator{UUID: "11111111-2222-4333-8444-555555555555", Nickname: "Ann"},
		Document:        BundleDocumentTimes{CreatedAt: at.Add(-time.Hour), UpdatedAt: at.Add(-time.Minute)},
		Records: []BundleRecord{
			{ID: "rec-a", Tick: 1200, Commentary: "a line\nand another", Marks: bundleTestMarks,
				Images: []BundleImage{info(names[0]), info(names[1])}, CreatedAt: at, UpdatedAt: at},
			{ID: "rec-b", Tick: 3000, Commentary: "", Images: []BundleImage{info(names[1])}, CreatedAt: at, UpdatedAt: at},
		},
		OpenMedia: bundleTestOpener(files),
	}
	return src, files
}

// readBundle reads an archive the way an importer would: every entry is opened, its bytes hashed
// and checked against the manifest, and the manifest's list must name exactly the entries present.
func readBundle(t *testing.T, data []byte) (BundleManifest, BundleDocument, map[string][]byte) {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("zip.NewReader: %v", err)
	}
	entries := map[string][]byte{}
	for _, f := range zr.File {
		if _, dup := entries[f.Name]; dup {
			t.Fatalf("duplicate entry %q", f.Name)
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("open %q: %v", f.Name, err)
		}
		body, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatalf("read %q: %v", f.Name, err)
		}
		entries[f.Name] = body
	}
	man, ok := entries[BundleManifestName]
	if !ok {
		t.Fatalf("no %s", BundleManifestName)
	}
	var m BundleManifest
	dec := json.NewDecoder(bytes.NewReader(man))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&m); err != nil {
		t.Fatalf("manifest: %v", err)
	}
	listed := map[string]bool{}
	for _, e := range m.Entries {
		listed[e.Name] = true
		body, ok := entries[e.Name]
		if !ok {
			t.Fatalf("manifest lists %q, not in the archive", e.Name)
		}
		sum := sha256.Sum256(body)
		if got := hex.EncodeToString(sum[:]); got != e.SHA256 {
			t.Fatalf("%s: sha256 %s, manifest says %s", e.Name, got, e.SHA256)
		}
		if int64(len(body)) != e.Size {
			t.Fatalf("%s: %d bytes, manifest says %d", e.Name, len(body), e.Size)
		}
	}
	for name := range entries {
		if name != BundleManifestName && !listed[name] {
			t.Fatalf("archive holds %q, the manifest does not list it", name)
		}
	}
	var doc BundleDocument
	dec = json.NewDecoder(bytes.NewReader(entries[BundleDocumentName]))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&doc); err != nil {
		t.Fatalf("document: %v", err)
	}
	return m, doc, entries
}

// TestBundleRoundTrip: a bundle reads back with its manifest, its records (tick, text, marks and
// picture references together) and every picture byte for byte.
func TestBundleRoundTrip(t *testing.T) {
	src, files := bundleTestSource(t)
	var buf bytes.Buffer
	if err := WriteBundle(&buf, src); err != nil {
		t.Fatalf("WriteBundle: %v", err)
	}
	m, doc, entries := readBundle(t, buf.Bytes())

	if m.Format != BundleFormat || m.FormatVersion != BundleFormatVersion || m.ProducerVersion != "test" {
		t.Fatalf("manifest header = %+v", m)
	}
	if !m.ExportedAt.Equal(src.ExportedAt) || m.MatchHash != bundleTestMatchHash {
		t.Fatalf("manifest exported_at %v hash %s", m.ExportedAt, m.MatchHash)
	}
	if m.Annotator != src.Annotator || !m.Document.UpdatedAt.Equal(src.Document.UpdatedAt) {
		t.Fatalf("manifest annotator %+v document %+v", m.Annotator, m.Document)
	}
	if len(doc.Records) != 2 {
		t.Fatalf("records = %d, want 2", len(doc.Records))
	}
	a := doc.Records[0]
	if a.ID != "rec-a" || a.Tick != 1200 || a.Commentary != "a line\nand another" || len(a.Images) != 2 {
		t.Fatalf("record a = %+v", a)
	}
	var marks []map[string]any
	if err := json.Unmarshal(a.Marks, &marks); err != nil || len(marks) != 1 || marks[0]["kind"] != "circle" {
		t.Fatalf("record a marks = %s, %v", a.Marks, err)
	}
	if doc.Records[1].Tick != 3000 || string(doc.Records[1].Marks) != "[]" {
		t.Fatalf("record b = %+v", doc.Records[1])
	}
	for sha, want := range files {
		if got := entries[BundleMediaPrefix+sha]; !bytes.Equal(got, want) {
			t.Fatalf("picture %s: %d bytes back, want %d", sha, len(got), len(want))
		}
	}
}

// TestBundleSharedPictureStoredOnce: two notes holding the same picture put one media entry in the
// archive, and the manifest lists it once.
func TestBundleSharedPictureStoredOnce(t *testing.T) {
	src, _ := bundleTestSource(t)
	var buf bytes.Buffer
	if err := WriteBundle(&buf, src); err != nil {
		t.Fatalf("WriteBundle: %v", err)
	}
	m, _, _ := readBundle(t, buf.Bytes())
	media := 0
	for _, e := range m.Entries {
		if strings.HasPrefix(e.Name, BundleMediaPrefix) {
			media++
			if e.Mime != "image/png" {
				t.Fatalf("media %s mime = %q", e.Name, e.Mime)
			}
		}
	}
	if media != 2 || len(m.Entries) != 3 {
		t.Fatalf("entries = %+v, want the document and two pictures", m.Entries)
	}
}

// TestBundleMissingPictureFailsCleanly: a picture with no file is refused as ErrBundleMediaMissing.
func TestBundleMissingPictureFailsCleanly(t *testing.T) {
	src, files := bundleTestSource(t)
	var missing string
	for sha := range files {
		missing = sha
	}
	src.OpenMedia = func(sha string) (io.ReadCloser, error) {
		if sha == missing {
			return nil, errors.New("gone")
		}
		return bundleTestOpener(files)(sha)
	}
	var buf bytes.Buffer
	if err := WriteBundle(&buf, src); !errors.Is(err, ErrBundleMediaMissing) {
		t.Fatalf("WriteBundle with a missing picture = %v, want ErrBundleMediaMissing", err)
	}
}

// TestBundleDamagedPictureIsRefused: a picture whose bytes no longer hash to its name is refused
// before the archive names it.
func TestBundleDamagedPictureIsRefused(t *testing.T) {
	src, files := bundleTestSource(t)
	for sha := range files {
		files[sha] = []byte("changed")
	}
	var buf bytes.Buffer
	if err := WriteBundle(&buf, src); !errors.Is(err, ErrBundleMediaDamaged) {
		t.Fatalf("WriteBundle with damaged pictures = %v, want ErrBundleMediaDamaged", err)
	}
}

// TestBundleHoldsNoLocalIdentifiers: the manifest and the records have exactly the fields the format
// names, so no match id, local path or demo field can be carried in.
func TestBundleHoldsNoLocalIdentifiers(t *testing.T) {
	src, _ := bundleTestSource(t)
	var buf bytes.Buffer
	if err := WriteBundle(&buf, src); err != nil {
		t.Fatalf("WriteBundle: %v", err)
	}
	_, _, entries := readBundle(t, buf.Bytes())
	var top map[string]json.RawMessage
	if err := json.Unmarshal(entries[BundleManifestName], &top); err != nil {
		t.Fatal(err)
	}
	var keys []string
	for k := range top {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	want := []string{"annotator", "document", "entries", "exported_at", "format", "format_version", "match_hash", "producer_version"}
	if strings.Join(keys, ",") != strings.Join(want, ",") {
		t.Fatalf("manifest keys = %v, want %v", keys, want)
	}
	var doc struct {
		Records []map[string]json.RawMessage `json:"records"`
	}
	if err := json.Unmarshal(entries[BundleDocumentName], &doc); err != nil {
		t.Fatal(err)
	}
	var got []string
	for k := range doc.Records[0] {
		got = append(got, k)
	}
	sort.Strings(got)
	wantRec := []string{"audio", "commentary", "created_at", "id", "images", "marks", "tick", "updated_at"}
	if strings.Join(got, ",") != strings.Join(wantRec, ",") {
		t.Fatalf("record keys = %v, want %v", got, wantRec)
	}
}
