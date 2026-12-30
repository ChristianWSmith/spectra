package main

import (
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
}

// MatchAnnotations is one match's notes for this annotator: the document (nil when none exists
// yet) and its records in order. Each record's marks are the stored marks array as JSON text.
type MatchAnnotations struct {
	Document *models.AnnotationDocument `json:"document"`
	Records  []models.AnnotationRecord  `json:"records"`
}

// GetMatchAnnotations returns the match's document and ordered records. A match with no content
// identity is refused as match_unidentified.
func (a *AnnotationService) GetMatchAnnotations(matchID int64) (MatchAnnotations, error) {
	uuid, err := annotatorUUID(a.kvs)
	if err != nil {
		return MatchAnnotations{}, err
	}
	doc, records, err := a.st.AnnotationsOf(matchID, uuid)
	if err != nil {
		return MatchAnnotations{}, err
	}
	return MatchAnnotations{Document: doc, Records: records}, nil
}

// SaveAnnotationRecord creates a record (recordID "") or replaces one, and returns it as stored.
// marksJSON is the record's marks array as JSON text; images are the note's picture hashes in
// order (the pictures come from the media route first). A save with no nickname set is refused as
// nickname_required, before anything is checked, so the frontend can ask once and retry.
func (a *AnnotationService) SaveAnnotationRecord(matchID int64, recordID string, tick int, commentary, marksJSON string, images []string) (models.AnnotationRecord, error) {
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
		Tick: tick, Commentary: commentary, MarksJSON: marksJSON, Images: images,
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
