package annotation

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"time"
)

// A bundle is one annotator's notes on one match content, as a zip archive. It is self-contained:
// it names the demo by its content hash only (no match ids, no paths, no demo content), and every
// picture a note holds travels inside it.
//
//	manifest.json   format, format_version, producer_version, exported_at (RFC 3339, UTC),
//	                match_hash, annotator {uuid, nickname}, document {created_at, updated_at},
//	                entries [{name, sha256, size, mime?}] for every other entry
//	document.json   records [{id, tick, commentary, marks, images [{sha256, mime, width, height}],
//	                audio [{sha256, mime, width, height}], created_at, updated_at}] in tick order;
//	                a record's text, marks and media references travel together
//	media/<sha256>  one entry per distinct picture or voice note, its normalised bytes (a voice
//	                note's mime is AudioMime); a file held by several notes is stored once
//
// The manifest is the last entry written, so it can list every entry with its size and SHA-256.
// Import validates the archive from the manifest alone (see the bundle tests for the reader).

// Bundle entry names and the manifest's format tag.
const (
	BundleFormat        = "spectra-annotations"
	BundleFormatVersion = 1
	BundleManifestName  = "manifest.json"
	BundleDocumentName  = "document.json"
	BundleMediaPrefix   = "media/"
)

// ErrBundleMediaMissing is returned when a picture a note holds has no file to copy.
var ErrBundleMediaMissing = errors.New("couldn't export the notes: a picture is missing from the store")

// ErrBundleMediaDamaged is returned when a picture's bytes no longer hash to its name.
var ErrBundleMediaDamaged = errors.New("couldn't export the notes: a picture no longer matches its name")

var bundleHash = regexp.MustCompile(`^[0-9a-f]{64}$`)

// BundleAnnotator names whose notes the bundle holds.
type BundleAnnotator struct {
	UUID     string `json:"uuid"`
	Nickname string `json:"nickname"`
}

// BundleImage is one picture a record holds, in the record's order.
type BundleImage struct {
	SHA256 string `json:"sha256"`
	Mime   string `json:"mime"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

// BundleRecord is one moment: its tick, its text, its marks (the canonical marks array as JSON),
// its pictures and its voice notes.
type BundleRecord struct {
	ID         string          `json:"id"`
	Tick       int             `json:"tick"`
	Commentary string          `json:"commentary"`
	Marks      json.RawMessage `json:"marks"`
	Images     []BundleImage   `json:"images"`
	Audio      []BundleImage   `json:"audio"`
	CreatedAt  time.Time       `json:"created_at"`
	UpdatedAt  time.Time       `json:"updated_at"`
}

// BundleDocument is document.json.
type BundleDocument struct {
	Records []BundleRecord `json:"records"`
}

// BundleDocumentTimes are the local document's timestamps the recency rule compares.
type BundleDocumentTimes struct {
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// BundleEntry lists one entry of the archive with its size and SHA-256. Mime is set for pictures.
type BundleEntry struct {
	Name   string `json:"name"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
	Mime   string `json:"mime,omitempty"`
}

// BundleManifest is manifest.json.
type BundleManifest struct {
	Format          string              `json:"format"`
	FormatVersion   int                 `json:"format_version"`
	ProducerVersion string              `json:"producer_version"`
	ExportedAt      time.Time           `json:"exported_at"`
	MatchHash       string              `json:"match_hash"`
	Annotator       BundleAnnotator     `json:"annotator"`
	Document        BundleDocumentTimes `json:"document"`
	Entries         []BundleEntry       `json:"entries"`
}

// BundleSource is everything a bundle is written from. OpenMedia opens a picture by its hash; the
// writer streams each one into the archive, so no picture is held in memory whole.
type BundleSource struct {
	ProducerVersion string
	ExportedAt      time.Time
	MatchHash       string
	Annotator       BundleAnnotator
	Document        BundleDocumentTimes
	Records         []BundleRecord
	OpenMedia       func(sha256 string) (io.ReadCloser, error)
}

// WriteBundle writes the archive to w. Any error leaves w with a partial archive; the caller
// writes to a temporary file and only moves it into place when WriteBundle returns nil.
func WriteBundle(w io.Writer, src BundleSource) error {
	if !bundleHash.MatchString(src.MatchHash) {
		return errors.New("couldn't export the notes: the match has no content identity")
	}
	doc := BundleDocument{Records: src.Records}
	for i := range doc.Records {
		if len(doc.Records[i].Marks) == 0 {
			doc.Records[i].Marks = json.RawMessage("[]")
		}
		if doc.Records[i].Images == nil {
			doc.Records[i].Images = []BundleImage{}
		}
		if doc.Records[i].Audio == nil {
			doc.Records[i].Audio = []BundleImage{}
		}
	}
	docBytes, err := json.Marshal(doc)
	if err != nil {
		return fmt.Errorf("couldn't export the notes: %w", err)
	}
	zw := zip.NewWriter(w)
	entries := []BundleEntry{}
	docEntry, err := writeBundleEntry(zw, BundleDocumentName, zip.Deflate, src.ExportedAt, docBytes)
	if err != nil {
		return err
	}
	entries = append(entries, docEntry)

	seen := map[string]bool{}
	for _, rec := range src.Records {
		for _, media := range append(append([]BundleImage{}, rec.Images...), rec.Audio...) {
			if seen[media.SHA256] {
				continue
			}
			seen[media.SHA256] = true
			entry, err := writeMediaEntry(zw, src, media)
			if err != nil {
				return err
			}
			entries = append(entries, entry)
		}
	}

	manifest := BundleManifest{
		Format:          BundleFormat,
		FormatVersion:   BundleFormatVersion,
		ProducerVersion: src.ProducerVersion,
		ExportedAt:      src.ExportedAt,
		MatchHash:       src.MatchHash,
		Annotator:       src.Annotator,
		Document:        src.Document,
		Entries:         entries,
	}
	manBytes, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return fmt.Errorf("couldn't export the notes: %w", err)
	}
	if _, err := writeBundleEntry(zw, BundleManifestName, zip.Deflate, src.ExportedAt, manBytes); err != nil {
		return err
	}
	if err := zw.Close(); err != nil {
		return fmt.Errorf("couldn't export the notes: %w", err)
	}
	return nil
}

// writeBundleEntry writes one entry whose bytes are in memory and returns its manifest line.
func writeBundleEntry(zw *zip.Writer, name string, method uint16, at time.Time, data []byte) (BundleEntry, error) {
	fw, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: method, Modified: at})
	if err != nil {
		return BundleEntry{}, fmt.Errorf("couldn't export the notes: %w", err)
	}
	if _, err := fw.Write(data); err != nil {
		return BundleEntry{}, fmt.Errorf("couldn't export the notes: %w", err)
	}
	sum := sha256.Sum256(data)
	return BundleEntry{Name: name, SHA256: hex.EncodeToString(sum[:]), Size: int64(len(data))}, nil
}

// writeMediaEntry streams one picture into the archive, hashing it as it goes. A picture whose
// bytes do not hash to its name is refused, so an archive never names a file it does not hold.
func writeMediaEntry(zw *zip.Writer, src BundleSource, img BundleImage) (BundleEntry, error) {
	if !bundleHash.MatchString(img.SHA256) {
		return BundleEntry{}, ErrBundleMediaDamaged
	}
	rc, err := src.OpenMedia(img.SHA256)
	if err != nil {
		return BundleEntry{}, ErrBundleMediaMissing
	}
	defer func() { _ = rc.Close() }()
	name := BundleMediaPrefix + img.SHA256
	fw, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store, Modified: src.ExportedAt})
	if err != nil {
		return BundleEntry{}, fmt.Errorf("couldn't export the notes: %w", err)
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(fw, h), rc)
	if err != nil {
		return BundleEntry{}, fmt.Errorf("couldn't export the notes: %w", err)
	}
	if hex.EncodeToString(h.Sum(nil)) != img.SHA256 {
		return BundleEntry{}, ErrBundleMediaDamaged
	}
	return BundleEntry{Name: name, SHA256: img.SHA256, Size: n, Mime: img.Mime}, nil
}
