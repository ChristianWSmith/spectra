package annotation

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/png"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// readTestPNG is a small valid PNG; its bytes are the picture the bundle carries.
func readTestPNG(t *testing.T, shade uint8) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 4, 4))
	for i := range img.Pix {
		img.Pix[i] = shade
	}
	img.SetNRGBA(0, 0, color.NRGBA{R: 1, G: 2, B: 3, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png: %v", err)
	}
	return buf.Bytes()
}

// writeReadTestBundle writes a bundle of two records that share one picture, and returns its path
// and the picture's hash as stored in the archive (the hash of its bytes).
func writeReadTestBundle(t *testing.T) (string, string) {
	t.Helper()
	pic := readTestPNG(t, 200)
	sum := sha256.Sum256(pic)
	sha := hex.EncodeToString(sum[:])
	at := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	src := BundleSource{
		ProducerVersion: "test",
		ExportedAt:      at,
		MatchHash:       bundleTestMatchHash,
		Annotator:       BundleAnnotator{UUID: "11111111-2222-4333-8444-555555555555", Nickname: "Ann"},
		Document:        BundleDocumentTimes{CreatedAt: at.Add(-time.Hour), UpdatedAt: at.Add(-time.Minute)},
		Records: []BundleRecord{
			{ID: "11111111-2222-4333-8444-000000000001", Tick: 1200, Commentary: "a line", Marks: bundleTestMarks,
				Images: []BundleImage{{SHA256: sha, Mime: "image/png", Width: 4, Height: 4}}, CreatedAt: at, UpdatedAt: at},
			{ID: "11111111-2222-4333-8444-000000000002", Tick: 3000, Images: []BundleImage{{SHA256: sha, Mime: "image/png", Width: 4, Height: 4}},
				CreatedAt: at, UpdatedAt: at},
		},
		OpenMedia: func(string) (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(pic)), nil },
	}
	var buf bytes.Buffer
	if err := WriteBundle(&buf, src); err != nil {
		t.Fatalf("WriteBundle: %v", err)
	}
	path := filepath.Join(t.TempDir(), "notes.spectra-annot")
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return path, sha
}

// TestStageBundleValidatesAndNormalises: a good bundle stages; its records keep their text, marks
// and order, and the picture both records hold is staged once under the hash of its stored bytes.
func TestStageBundleValidatesAndNormalises(t *testing.T) {
	path, _ := writeReadTestBundle(t)
	dir := t.TempDir()
	b, err := StageBundle(path, dir)
	if err != nil {
		t.Fatalf("StageBundle: %v", err)
	}
	if len(b.Records) != 2 || b.Records[0].Commentary != "a line" || b.Records[0].Tick != 1200 {
		t.Fatalf("records = %+v", b.Records)
	}
	if b.Records[1].Marks != "[]" || len(b.Records[1].Images) != 1 {
		t.Fatalf("second record = %+v", b.Records[1])
	}
	if len(b.Pictures) != 1 {
		t.Fatalf("pictures = %d, want 1", len(b.Pictures))
	}
	if b.Records[0].Images[0] != b.Pictures[0].SHA256 {
		t.Fatalf("a record's picture does not name the staged picture")
	}
	if _, err := os.Stat(b.Pictures[0].Path); err != nil {
		t.Fatalf("staged picture is not on disk: %v", err)
	}
}

// rewriteZip copies the archive at path, passing each entry through mutate (name, bytes, mode);
// mutate returns keep=false to drop an entry, and extra entries are appended after the copy.
func rewriteZip(t *testing.T, path string, mutate func(name string, data []byte) (string, []byte, fs.FileMode, bool), extra ...[2]string) string {
	t.Helper()
	src, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = src.Close() }()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range src.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		name, out, mode, keep := mutate(f.Name, data)
		if !keep {
			continue
		}
		hdr := &zip.FileHeader{Name: name, Method: zip.Deflate}
		hdr.SetMode(mode)
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(out); err != nil {
			t.Fatal(err)
		}
	}
	for _, e := range extra {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: e[0], Method: zip.Deflate})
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
	out := filepath.Join(t.TempDir(), "bad.spectra-annot")
	if err := os.WriteFile(out, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return out
}

// keepAll is the identity mutation.
func keepAll(name string, data []byte) (string, []byte, fs.FileMode, bool) {
	return name, data, 0o644, true
}

// TestStageBundleRefusesHostileArchives: each archive breaks one rule, and staging refuses it
// with ErrBundleInvalid (or a picture refusal) before anything is kept.
func TestStageBundleRefusesHostileArchives(t *testing.T) {
	good, _ := writeReadTestBundle(t)
	cases := map[string]string{
		"path escape":    rewriteZip(t, good, keepAll, [2]string{"../escape.json", "x"}),
		"unlisted entry": rewriteZip(t, good, keepAll, [2]string{"extra.txt", "x"}),
		"wrong document hash": rewriteZip(t, good, func(name string, data []byte) (string, []byte, fs.FileMode, bool) {
			if name == BundleDocumentName {
				data = bytes.Replace(data, []byte(`"a line"`), []byte(`"a lime"`), 1)
			}
			return name, data, 0o644, true
		}),
		"symlink": rewriteZip(t, good, func(name string, data []byte) (string, []byte, fs.FileMode, bool) {
			if name == BundleDocumentName {
				return name, []byte("../secret"), fs.ModeSymlink | 0o777, true
			}
			return name, data, 0o644, true
		}),
		"missing picture": rewriteZip(t, good, func(name string, data []byte) (string, []byte, fs.FileMode, bool) {
			return name, data, 0o644, !strings.HasPrefix(name, BundleMediaPrefix)
		}),
		"not a bundle": rewriteZip(t, good, func(name string, data []byte) (string, []byte, fs.FileMode, bool) {
			if name == BundleManifestName {
				data = bytes.Replace(data, []byte(`"format_version": 1`), []byte(`"format_version": 2`), 1)
			}
			return name, data, 0o644, true
		}),
	}
	for name, path := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			_, err := StageBundle(path, dir)
			if err == nil {
				t.Fatalf("staged a hostile archive")
			}
			if !errors.Is(err, ErrBundleInvalid) {
				t.Fatalf("err = %v, want ErrBundleInvalid", err)
			}
		})
	}
}

// TestStageBundleRefusesPictureThatIsNotAPicture: a picture entry whose bytes are not an image is
// refused by the picture pipeline.
func TestStageBundleRefusesPictureThatIsNotAPicture(t *testing.T) {
	bad := []byte("plain text, not a picture")
	sum := sha256.Sum256(bad)
	sha := hex.EncodeToString(sum[:])
	at := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	src := BundleSource{
		ProducerVersion: "test",
		ExportedAt:      at,
		MatchHash:       bundleTestMatchHash,
		Annotator:       BundleAnnotator{UUID: "11111111-2222-4333-8444-555555555555", Nickname: "Ann"},
		Document:        BundleDocumentTimes{CreatedAt: at, UpdatedAt: at},
		Records: []BundleRecord{{ID: "11111111-2222-4333-8444-000000000001", Tick: 5, Marks: json.RawMessage("[]"),
			Images: []BundleImage{{SHA256: sha, Mime: "image/png"}}, CreatedAt: at, UpdatedAt: at}},
		OpenMedia: func(string) (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(bad)), nil },
	}
	var buf bytes.Buffer
	if err := WriteBundle(&buf, src); err != nil {
		t.Fatalf("WriteBundle: %v", err)
	}
	path := filepath.Join(t.TempDir(), "text.spectra-annot")
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := StageBundle(path, t.TempDir())
	var ref *Refusal
	if !errors.As(err, &ref) || ref.Code != CodeImageUnsupported {
		t.Fatalf("err = %v, want image_unsupported", err)
	}
}
