package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/ChristianWSmith/spectra/internal/annotation"
	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// This file is the bundle import (internal/annotation/bundle_read.go validates; this file stages,
// previews and commits). The import belongs to one match, the one loaded in the replay: a bundle
// whose match hash is not that match's content identity is refused as bundle_other_match, and
// nothing is kept. One import is pending at a time: PreviewBundleImport stages and validates a file
// into a temporary directory and says what a commit would do; CommitBundleImport writes the pictures
// and replaces the document in one op; CancelBundleImport drops the staging. Nothing is written to
// the database before a commit.

// BundleImportPreview is what the owner sees before an import is committed.
type BundleImportPreview struct {
	MatchHash    string                     `json:"matchHash"`
	Annotator    annotation.BundleAnnotator `json:"annotator"`
	OwnAnnotator bool                       `json:"ownAnnotator"`
	ExportedAt   time.Time                  `json:"exportedAt"`
	RecordCount  int                        `json:"recordCount"`
	PictureCount int                        `json:"pictureCount"`
	VoiceCount   int                        `json:"voiceCount"`
	LocalUpdated *time.Time                 `json:"localUpdatedAt"`
	// Decision is what a commit does: "new" (no local document), "replace" (the bundle is newer),
	// or "older" and "equal" (refused: the local document is as new or newer).
	Decision string `json:"decision"`
}

// stagedImport is the pending import: its staging directory and the validated bundle.
type stagedImport struct {
	dir    string
	bundle *annotation.StagedBundle
}

// checkBundleMatch refuses a bundle that is not the match's: the bundle's match hash must be the
// content identity of the match the import was asked for. The caller drops its staging on error.
func (a *AnnotationService) checkBundleMatch(matchID int64, hash string) error {
	mine, err := a.st.MatchContentHash(matchID)
	if err != nil {
		return err
	}
	if mine != hash {
		return &annotation.Refusal{Code: annotation.CodeBundleOtherMatch}
	}
	return nil
}

// PreviewBundleImport stages and validates the bundle at path for the match matchID and reports what
// committing it would do. It replaces any import still pending. A file that fails validation, or
// belongs to another match, is refused with nothing kept.
func (a *AnnotationService) PreviewBundleImport(matchID int64, path string) (BundleImportPreview, error) {
	uuid, err := annotatorUUID(a.kvs)
	if err != nil {
		return BundleImportPreview{}, err
	}
	if err := os.MkdirAll(data.TempDir(), 0o755); err != nil {
		return BundleImportPreview{}, fmt.Errorf("couldn't import the notes: %w", err)
	}
	dir, err := os.MkdirTemp(data.TempDir(), "annot-import-*")
	if err != nil {
		return BundleImportPreview{}, fmt.Errorf("couldn't import the notes: %w", err)
	}
	bundle, err := annotation.StageBundle(path, dir)
	if err != nil {
		_ = os.RemoveAll(dir)
		return BundleImportPreview{}, err
	}
	hash := bundle.Manifest.MatchHash
	if err := a.checkBundleMatch(matchID, hash); err != nil {
		_ = os.RemoveAll(dir)
		return BundleImportPreview{}, err
	}
	local, err := a.st.LocalAnnotationDocument(hash, bundle.Manifest.Annotator.UUID)
	if err != nil {
		_ = os.RemoveAll(dir)
		return BundleImportPreview{}, err
	}
	preview := BundleImportPreview{
		MatchHash:    hash,
		Annotator:    bundle.Manifest.Annotator,
		OwnAnnotator: bundle.Manifest.Annotator.UUID == uuid,
		ExportedAt:   bundle.Manifest.ExportedAt,
		RecordCount:  len(bundle.Records),
		PictureCount: countStaged(bundle.Pictures, "image"),
		VoiceCount:   countStaged(bundle.Pictures, "audio"),
		Decision:     "new",
	}
	if local != nil {
		updated := local.UpdatedAt
		preview.LocalUpdated = &updated
		switch {
		case bundle.Manifest.ExportedAt.After(updated):
			preview.Decision = "replace"
		case bundle.Manifest.ExportedAt.Equal(updated):
			preview.Decision = "equal"
		default:
			preview.Decision = "older"
		}
	}
	a.importMu.Lock()
	a.dropPendingLocked()
	a.pending = &stagedImport{dir: dir, bundle: bundle}
	a.importMu.Unlock()
	return preview, nil
}

// CommitBundleImport commits the pending import to the match matchID: the pictures the store does
// not hold yet are written, then the document is replaced in one op. A bundle that belongs to another
// match is refused (bundle_other_match) and dropped; one that is not newer than the local document is
// refused (import_not_newer) and nothing changes. On success the staging is removed.
func (a *AnnotationService) CommitBundleImport(matchID int64) error {
	a.importMu.Lock()
	defer a.importMu.Unlock()
	p := a.pending
	if p == nil {
		return errors.New("couldn't import the notes: nothing is waiting to be imported")
	}
	b := p.bundle
	if err := a.checkBundleMatch(matchID, b.Manifest.MatchHash); err != nil {
		a.dropPendingLocked()
		return err
	}
	if b.Manifest.ExportedAt.IsZero() {
		return errors.New("couldn't import the notes: the preview is out of date")
	}
	uuid := b.Manifest.Annotator.UUID
	in := store.AnnotationImport{
		MatchHash:     b.Manifest.MatchHash,
		AnnotatorUUID: uuid,
		Nickname:      b.Manifest.Annotator.Nickname,
		ExportedAt:    b.Manifest.ExportedAt,
		CreatedAt:     b.Manifest.Document.CreatedAt,
	}
	if err := a.pics.storeStaged(b.Pictures); err != nil {
		return err
	}
	for _, pic := range b.Pictures {
		in.Media = append(in.Media, store.AnnotationMedia{SHA256: pic.SHA256, Kind: pic.Kind, Mime: pic.Mime,
			Size: pic.Size, Width: pic.Width, Height: pic.Height})
	}
	for _, r := range b.Records {
		in.Records = append(in.Records, store.AnnotationImportRecord{ID: r.ID, Tick: r.Tick, Commentary: r.Commentary,
			Marks: r.Marks, Images: r.Images, Audio: r.Audio, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt})
	}
	if err := a.st.ImportAnnotationDocument(in); err != nil {
		return err
	}
	a.pending = nil
	_ = os.RemoveAll(p.dir)
	if ids, err := a.st.MatchIDsOfHash(in.MatchHash); err == nil && len(ids) > 0 && a.emit != nil {
		a.emit(annotationsChanged, map[string]any{"matchIds": ids})
	}
	return nil
}

// CancelBundleImport drops the pending import's staging, if any.
func (a *AnnotationService) CancelBundleImport() {
	a.importMu.Lock()
	defer a.importMu.Unlock()
	a.dropPendingLocked()
}

// dropPendingLocked removes the pending staging. The caller holds importMu.
func (a *AnnotationService) dropPendingLocked() {
	if a.pending != nil {
		_ = os.RemoveAll(a.pending.dir)
		a.pending = nil
	}
}

// ListOrphanDocuments lists the documents whose match is not on this install, newest first.
func (a *AnnotationService) ListOrphanDocuments() ([]models.OrphanAnnotationDocument, error) {
	return a.st.OrphanAnnotationDocuments()
}

// DeleteOrphanDocument removes one orphaned document and its records.
func (a *AnnotationService) DeleteOrphanDocument(matchHash, annotatorUUID string) error {
	return a.st.DeleteOrphanAnnotationDocument(matchHash, annotatorUUID)
}

// DeleteOrphanDocuments removes every orphaned document.
func (a *AnnotationService) DeleteOrphanDocuments() error {
	return a.st.DeleteOrphanAnnotationDocuments()
}

// storeStaged copies each staged picture the store does not hold yet into the picture directory,
// under the media lock so the sweep cannot remove a file between this write and its row. A picture
// already on disk is the same bytes (its name is its hash) and is kept.
func (m *AnnotationMediaService) storeStaged(pics []annotation.StagedPicture) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, pic := range pics {
		dst := filepath.Join(m.dir, pic.SHA256)
		if _, err := os.Stat(dst); err == nil {
			continue
		} else if !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("couldn't save the picture: %w", err)
		}
		f, err := os.Open(pic.Path)
		if err != nil {
			return fmt.Errorf("couldn't save the picture: %w", err)
		}
		err = writeFileAtomic(m.dir, dst, f)
		_ = f.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

// countStaged counts the staged files of one kind ('image' or 'audio').
func countStaged(files []annotation.StagedPicture, kind string) int {
	n := 0
	for _, f := range files {
		if f.Kind == kind {
			n++
		}
	}
	return n
}
