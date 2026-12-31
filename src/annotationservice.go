package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/services/kvstore"

	"github.com/ChristianWSmith/spectra/internal/annotation"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// annotationsChanged is the event a save or delete emits: the matches whose notes changed (every
// copy of the demo, so a .dem and a .dem.zst refresh together).
const annotationsChanged = "spectra:annotations-changed"

// AnnotationService is the replay's surface for the owner's annotations (store/annotation_store.go).
// Every call is for this install's annotator: the UUID and the nickname come from the prefs
// (annotator.go). A match is named by its id and resolved to its content hash in the store.
type AnnotationService struct {
	st   *store.Store
	kvs  *kvstore.KVStoreService
	emit func(name string, payload any)
	pics *AnnotationMediaService // the pictures' files and rows (the import commits through it)

	importMu sync.Mutex
	pending  *stagedImport // the import previewed and waiting for its commit (annotationimport.go)
}

// MatchAnnotations is one match's notes: this annotator's document (nil when none exists yet) and
// its records in order, and every other annotator's set on the same content (read-only here, from
// bundles imported from other installs). Each record's marks are the stored marks array as JSON text.
type MatchAnnotations struct {
	Document *models.AnnotationDocument `json:"document"`
	Records  []models.AnnotationRecord  `json:"records"`
	Others   []models.AnnotationSet     `json:"others"`
}

// GetMatchAnnotations returns the match's own document and ordered records, and the other sets.
// A match with no content identity is refused as match_unidentified.
func (a *AnnotationService) GetMatchAnnotations(matchID int64) (MatchAnnotations, error) {
	uuid, err := annotatorUUID(a.kvs)
	if err != nil {
		return MatchAnnotations{}, err
	}
	doc, records, err := a.st.AnnotationsOf(matchID, uuid)
	if err != nil {
		return MatchAnnotations{}, err
	}
	others, err := a.st.OtherAnnotationSets(matchID, uuid)
	if err != nil {
		return MatchAnnotations{}, err
	}
	return MatchAnnotations{Document: doc, Records: records, Others: others}, nil
}

// SaveAnnotationRecord creates a record (recordID "") or replaces one, and returns it as stored.
// marksJSON is the record's marks array as JSON text; images and audio are the note's picture and
// voice-note hashes in order (the files come from the media routes first). A save with no nickname set is refused as
// nickname_required, before anything is checked, so the frontend can ask once and retry.
func (a *AnnotationService) SaveAnnotationRecord(matchID int64, recordID string, tick int, commentary, marksJSON string, images, audio []string) (models.AnnotationRecord, error) {
	nickname := annotatorNickname(a.kvs)
	if nickname == "" {
		return models.AnnotationRecord{}, &annotation.Refusal{Code: annotation.CodeNicknameRequired}
	}
	uuid, err := annotatorUUID(a.kvs)
	if err != nil {
		return models.AnnotationRecord{}, err
	}
	rec, err := a.st.SaveAnnotationRecord(store.AnnotationSave{
		MatchID: matchID, AnnotatorUUID: uuid, Nickname: nickname, RecordID: recordID,
		Tick: tick, Commentary: commentary, MarksJSON: marksJSON, Images: images, Audio: audio,
	})
	if err != nil {
		return models.AnnotationRecord{}, err
	}
	a.notify(matchID)
	return rec, nil
}

// DeleteAnnotationRecord removes one record of this annotator's document on the match.
func (a *AnnotationService) DeleteAnnotationRecord(matchID int64, recordID string) error {
	uuid, err := annotatorUUID(a.kvs)
	if err != nil {
		return err
	}
	if err := a.st.DeleteAnnotationRecord(matchID, uuid, recordID); err != nil {
		return err
	}
	a.notify(matchID)
	return nil
}

// DeleteAnnotationDocument removes this annotator's whole document on the match: every record.
func (a *AnnotationService) DeleteAnnotationDocument(matchID int64) error {
	uuid, err := annotatorUUID(a.kvs)
	if err != nil {
		return err
	}
	if err := a.st.DeleteAnnotationDocument(matchID, uuid); err != nil {
		return err
	}
	a.notify(matchID)
	return nil
}

// DeleteOtherAnnotationDocument removes another annotator's set of notes on the match (a bundle
// imported from another install). It is the only edit this service makes to a document that is not
// this install's: the store refuses the local annotator's UUID here, so it cannot reach the own set.
func (a *AnnotationService) DeleteOtherAnnotationDocument(matchID int64, otherUUID string) error {
	uuid, err := annotatorUUID(a.kvs)
	if err != nil {
		return err
	}
	if err := a.st.DeleteOtherAnnotationDocument(matchID, uuid, otherUUID); err != nil {
		return err
	}
	a.notify(matchID)
	return nil
}

// ExportBundle writes this annotator's notes on the match to path as one bundle (internal/annotation,
// bundle.go). The archive is written to a temporary file beside path and renamed over it only when
// complete, so a failed export leaves path as it was. A match with no notes is refused as no_notes.
func (a *AnnotationService) ExportBundle(matchID int64, path string) error {
	uuid, err := annotatorUUID(a.kvs)
	if err != nil {
		return err
	}
	hash, err := a.st.AnnotationMatchHash(matchID)
	if err != nil {
		return err
	}
	doc, records, err := a.st.AnnotationsOf(matchID, uuid)
	if err != nil {
		return err
	}
	if doc == nil || len(records) == 0 {
		return &annotation.Refusal{Code: annotation.CodeNoNotes}
	}
	src := annotation.BundleSource{
		ProducerVersion: version,
		ExportedAt:      time.Now().UTC(),
		MatchHash:       hash,
		Annotator:       annotation.BundleAnnotator{UUID: uuid, Nickname: doc.AnnotatorNickname},
		Document:        annotation.BundleDocumentTimes{CreatedAt: doc.CreatedAt, UpdatedAt: doc.UpdatedAt},
		Records:         bundleRecords(records),
		OpenMedia:       func(sha string) (io.ReadCloser, error) { return os.Open(filepath.Join(a.pics.dir, sha)) },
	}
	return writeBundleFile(path, src)
}

// bundleRecords maps the stored records to the bundle's. A record's marks are the stored canonical
// JSON text, carried as they are.
func bundleRecords(records []models.AnnotationRecord) []annotation.BundleRecord {
	out := make([]annotation.BundleRecord, 0, len(records))
	for _, r := range records {
		rec := annotation.BundleRecord{
			ID: r.ID, Tick: r.Tick, Commentary: r.Commentary, Marks: json.RawMessage(r.Marks),
			Images: []annotation.BundleImage{}, Audio: []annotation.BundleImage{}, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
		}
		for _, img := range r.Images {
			rec.Images = append(rec.Images, annotation.BundleImage{SHA256: img.SHA256, Mime: img.Mime, Width: img.Width, Height: img.Height})
		}
		for _, a := range r.Audio {
			rec.Audio = append(rec.Audio, annotation.BundleImage{SHA256: a.SHA256, Mime: a.Mime})
		}
		out = append(out, rec)
	}
	return out
}

// writeBundleFile writes the bundle to a temporary file in path's directory, then renames it to
// path. The temporary file is removed on any failure.
func writeBundleFile(path string, src annotation.BundleSource) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".spectra-annot-*.tmp")
	if err != nil {
		return fmt.Errorf("couldn't export the notes: %w", err)
	}
	name := tmp.Name()
	done := false
	defer func() {
		if !done {
			_ = tmp.Close()
			_ = os.Remove(name)
		}
	}()
	bw := bufio.NewWriter(tmp)
	if err := annotation.WriteBundle(bw, src); err != nil {
		return err
	}
	if err := bw.Flush(); err != nil {
		return fmt.Errorf("couldn't export the notes: %w", err)
	}
	if err := tmp.Chmod(0o644); err != nil {
		return fmt.Errorf("couldn't export the notes: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		return fmt.Errorf("couldn't export the notes: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("couldn't export the notes: %w", err)
	}
	if err := os.Rename(name, path); err != nil {
		return fmt.Errorf("couldn't export the notes: %w", err)
	}
	done = true
	return nil
}

// notify emits the change for every copy of the match. The write has landed before this runs; if
// the copies cannot be looked up, the open views refresh at their next read instead.
func (a *AnnotationService) notify(matchID int64) {
	if a.emit == nil {
		return
	}
	ids, err := a.st.MatchIDsOfContent(matchID)
	if err != nil {
		return
	}
	a.emit(annotationsChanged, map[string]any{"matchIds": ids})
}
