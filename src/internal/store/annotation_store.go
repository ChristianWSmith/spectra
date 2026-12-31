package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/ChristianWSmith/spectra/internal/annotation"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/writeback"
)

// This file is the owner's annotations (annotation_documents, annotation_records, schema.sql).
// A document is one annotator's notes on one match CONTENT: the match is resolved to its content
// hash (match_content_identity), so a .dem and a .dem.zst of one demo share the notes. A record is
// one moment: a tick, commentary and the marks array. Nothing here is child data of the match:
// delete, reprocess and re-import never touch these rows (childTables does not list them).
//
// Every write is one admission: the validation reads the match's identity and its last tick on the
// fenced read surface, and the op is enqueued under the admission locks. Reads fence on the same
// tables, so a read that follows an acknowledged save sees it.

// AnnotationSave is one record save. RecordID "" creates a record; otherwise it replaces that record.
type AnnotationSave struct {
	MatchID       int64
	AnnotatorUUID string
	Nickname      string
	RecordID      string
	Tick          int
	Commentary    string
	MarksJSON     string
	Images        []string
	Audio         []string
}

// annotationWrites is what the annotation ops write, and what their admissions lock.
var annotationWrites = []string{"annotation_documents", "annotation_records", "annotation_media_refs"}

// annotationReads is what the annotation validations read: the match's identity and last tick
// (matches, match_content_identity) and the document and records they check.
var annotationReads = []string{"annotation_documents", "annotation_records", "annotation_media", "annotation_media_refs", "match_content_identity", "matches"}

// annotationSavePayload is the save op: the document's snapshot and the record as stored.
type annotationSavePayload struct {
	MatchHash     string
	AnnotatorUUID string
	Nickname      string
	MatchLabel    string
	Now           time.Time
	Record        models.AnnotationRecord
	Images        []string
	Audio         []string
}

// annotationDeleteRecordPayload is the delete-record op's key and the time its document is touched.
type annotationDeleteRecordPayload struct {
	MatchHash     string
	AnnotatorUUID string
	RecordID      string
	Now           time.Time
}

// annotationDeleteDocumentPayload is the delete-document op's key.
type annotationDeleteDocumentPayload struct {
	MatchHash     string
	AnnotatorUUID string
}

func init() {
	registerKind("annotation-save-record", 1, annotationWrites, applyAnnotationSave)
	registerKind("annotation-delete-record", 1, annotationWrites, applyAnnotationDeleteRecord)
	registerKind("annotation-delete-document", 1, annotationWrites, applyAnnotationDeleteDocument)
}

// annotationMatch is a match's identity as the annotations read it.
type annotationMatch struct {
	Hash     string
	LastTick int
	Label    string
}

// annotationMatchOf reads a match's content hash, last tick and map name. A match without an
// identity row is refused as match_unidentified: its annotations have no key.
func annotationMatchOf(q rowQuerier, matchID int64) (annotationMatch, error) {
	var a annotationMatch
	err := q.QueryRow(`SELECT c.content_sha256, m.duration_ticks, m.map FROM match_content_identity c
		JOIN matches m ON m.id = c.match_id WHERE c.match_id = ?`, matchID).Scan(&a.Hash, &a.LastTick, &a.Label)
	switch {
	case err == nil:
		return a, nil
	case errors.Is(err, sql.ErrNoRows):
		return a, &annotation.Refusal{Code: annotation.CodeMatchUnidentified}
	default:
		return a, fmt.Errorf("couldn't read the match: %w", err)
	}
}

// annotationRecordCreated reads one record's created_at; found is false when the record is absent.
func annotationRecordCreated(q rowQuerier, hash, uuid, recordID string) (time.Time, bool, error) {
	var created time.Time
	err := q.QueryRow(`SELECT created_at FROM annotation_records WHERE match_hash = ? AND annotator_uuid = ? AND record_id = ?`,
		hash, uuid, recordID).Scan(&created)
	switch {
	case err == nil:
		return created, true, nil
	case errors.Is(err, sql.ErrNoRows):
		return time.Time{}, false, nil
	default:
		return time.Time{}, false, fmt.Errorf("couldn't read the annotation: %w", err)
	}
}

// annotationDocumentExists reports whether the annotator has a document on the content hash.
func annotationDocumentExists(q rowQuerier, hash, uuid string) (bool, error) {
	var one int
	err := q.QueryRow(`SELECT 1 FROM annotation_documents WHERE match_hash = ? AND annotator_uuid = ?`, hash, uuid).Scan(&one)
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, sql.ErrNoRows):
		return false, nil
	default:
		return false, fmt.Errorf("couldn't read the annotations: %w", err)
	}
}

// SaveAnnotationRecord creates a record (RecordID "") or replaces one, and returns it as stored:
// the id, the canonical marks text and the timestamps. The commentary is trimmed and checked, the
// marks go through internal/annotation, and the tick must lie in [0, the match's last tick].
func (s *Store) SaveAnnotationRecord(in AnnotationSave) (models.AnnotationRecord, error) {
	commentary, err := annotation.CleanCommentary(in.Commentary)
	if err != nil {
		return models.AnnotationRecord{}, err
	}
	marks, err := annotation.DecodeMarks(in.MarksJSON)
	if err != nil {
		return models.AnnotationRecord{}, err
	}
	if err := annotation.CheckRecordContent(commentary, marks, len(in.Images), len(in.Audio)); err != nil {
		return models.AnnotationRecord{}, err
	}
	encoded, err := annotation.Encode(marks)
	if err != nil {
		return models.AnnotationRecord{}, err
	}
	var out models.AnnotationRecord
	err = s.admit(admitLocks(nil, annotationReads...), func() (writeback.Op, error) {
		q := fencedReads{s}
		m, err := annotationMatchOf(q, in.MatchID)
		if err != nil {
			return writeback.Op{}, err
		}
		if err := annotation.CheckTick(in.Tick, m.LastTick); err != nil {
			return writeback.Op{}, err
		}
		if err := checkMediaRefs(q, in.Images, mediaKindImage); err != nil {
			return writeback.Op{}, err
		}
		if err := checkMediaRefs(q, in.Audio, mediaKindAudio); err != nil {
			return writeback.Op{}, err
		}
		now := time.Now()
		rec := models.AnnotationRecord{Tick: in.Tick, Commentary: commentary, Marks: string(encoded), CreatedAt: now, UpdatedAt: now}
		if in.RecordID == "" {
			id, err := annotation.NewRecordID()
			if err != nil {
				return writeback.Op{}, err
			}
			rec.ID = id
		} else {
			created, found, err := annotationRecordCreated(q, m.Hash, in.AnnotatorUUID, in.RecordID)
			if err != nil {
				return writeback.Op{}, err
			}
			if !found {
				return writeback.Op{}, &annotation.Refusal{Code: annotation.CodeRecordNotFound}
			}
			rec.ID = in.RecordID
			rec.CreatedAt = created
		}
		out = rec
		p := &annotationSavePayload{MatchHash: m.Hash, AnnotatorUUID: in.AnnotatorUUID, Nickname: in.Nickname,
			MatchLabel: m.Label, Now: now, Record: rec, Images: in.Images, Audio: in.Audio}
		return writeback.Durable("annotation-save-record", "couldn't save the annotation", "", annotationWrites, p, applyAnnotationSave), nil
	})
	if err != nil {
		return models.AnnotationRecord{}, err
	}
	return out, nil
}

// applyAnnotationSave upserts the document (the nickname, label and updated_at refresh; the
// creation time stays) and the record (a replace keeps its created_at).
func applyAnnotationSave(tx *sql.Tx, p *annotationSavePayload) error {
	if _, err := tx.Exec(`INSERT INTO annotation_documents (match_hash, annotator_uuid, annotator_nickname, match_label, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (match_hash, annotator_uuid) DO UPDATE SET annotator_nickname = excluded.annotator_nickname,
			match_label = excluded.match_label, updated_at = excluded.updated_at`,
		p.MatchHash, p.AnnotatorUUID, p.Nickname, p.MatchLabel, p.Now, p.Now); err != nil {
		return fmt.Errorf("couldn't save the annotation: %w", err)
	}
	r := p.Record
	if _, err := tx.Exec(`INSERT INTO annotation_records (match_hash, annotator_uuid, record_id, tick, commentary, marks_json, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (match_hash, annotator_uuid, record_id) DO UPDATE SET tick = excluded.tick,
			commentary = excluded.commentary, marks_json = excluded.marks_json, updated_at = excluded.updated_at`,
		p.MatchHash, p.AnnotatorUUID, r.ID, r.Tick, r.Commentary, r.Marks, r.CreatedAt, r.UpdatedAt); err != nil {
		return fmt.Errorf("couldn't save the annotation: %w", err)
	}
	return replaceRecordRefs(tx, p.MatchHash, p.AnnotatorUUID, r.ID, p.Images, p.Audio)
}

// DeleteAnnotationRecord removes one record and touches its document's updated_at. A record the
// annotator does not have is refused as record_not_found in the admission.
func (s *Store) DeleteAnnotationRecord(matchID int64, annotatorUUID, recordID string) error {
	return s.admit(admitLocks(nil, annotationReads...), func() (writeback.Op, error) {
		q := fencedReads{s}
		m, err := annotationMatchOf(q, matchID)
		if err != nil {
			return writeback.Op{}, err
		}
		_, found, err := annotationRecordCreated(q, m.Hash, annotatorUUID, recordID)
		if err != nil {
			return writeback.Op{}, err
		}
		if !found {
			return writeback.Op{}, &annotation.Refusal{Code: annotation.CodeRecordNotFound}
		}
		p := &annotationDeleteRecordPayload{MatchHash: m.Hash, AnnotatorUUID: annotatorUUID, RecordID: recordID, Now: time.Now()}
		return writeback.Durable("annotation-delete-record", "couldn't delete the annotation", "", annotationWrites, p, applyAnnotationDeleteRecord), nil
	})
}

func applyAnnotationDeleteRecord(tx *sql.Tx, p *annotationDeleteRecordPayload) error {
	if _, err := tx.Exec(`DELETE FROM annotation_records WHERE match_hash = ? AND annotator_uuid = ? AND record_id = ?`,
		p.MatchHash, p.AnnotatorUUID, p.RecordID); err != nil {
		return fmt.Errorf("couldn't delete the annotation: %w", err)
	}
	if _, err := tx.Exec(`UPDATE annotation_documents SET updated_at = ? WHERE match_hash = ? AND annotator_uuid = ?`,
		p.Now, p.MatchHash, p.AnnotatorUUID); err != nil {
		return fmt.Errorf("couldn't delete the annotation: %w", err)
	}
	return nil
}

// DeleteAnnotationDocument removes the annotator's document on the match's content and all its
// records. A match with no document is ErrNotFound.
func (s *Store) DeleteAnnotationDocument(matchID int64, annotatorUUID string) error {
	return s.admit(admitLocks(nil, annotationReads...), func() (writeback.Op, error) {
		q := fencedReads{s}
		m, err := annotationMatchOf(q, matchID)
		if err != nil {
			return writeback.Op{}, err
		}
		exists, err := annotationDocumentExists(q, m.Hash, annotatorUUID)
		if err != nil {
			return writeback.Op{}, err
		}
		if !exists {
			return writeback.Op{}, ErrNotFound
		}
		p := &annotationDeleteDocumentPayload{MatchHash: m.Hash, AnnotatorUUID: annotatorUUID}
		return writeback.Durable("annotation-delete-document", "couldn't delete the annotations", "", annotationWrites, p, applyAnnotationDeleteDocument), nil
	})
}

func applyAnnotationDeleteDocument(tx *sql.Tx, p *annotationDeleteDocumentPayload) error {
	if _, err := tx.Exec(`DELETE FROM annotation_records WHERE match_hash = ? AND annotator_uuid = ?`, p.MatchHash, p.AnnotatorUUID); err != nil {
		return fmt.Errorf("couldn't delete the annotations: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM annotation_documents WHERE match_hash = ? AND annotator_uuid = ?`, p.MatchHash, p.AnnotatorUUID); err != nil {
		return fmt.Errorf("couldn't delete the annotations: %w", err)
	}
	return nil
}

// AnnotationsOf returns the annotator's document on the match's content (nil when there is none)
// and its records in order: tick, then creation, then record id. A match with no identity is
// refused as match_unidentified.
func (s *Store) AnnotationsOf(matchID int64, annotatorUUID string) (*models.AnnotationDocument, []models.AnnotationRecord, error) {
	m, err := annotationMatchOf(fencedReads{s}, matchID)
	if err != nil {
		return nil, nil, err
	}
	return s.annotationSetOf(m.Hash, annotatorUUID)
}

// OtherAnnotationSets returns every document on the match's content except the local annotator's,
// each with its records, ordered by the document's creation then annotator UUID. Another install's
// notes are read-only here: nothing in this file edits them except the foreign delete below.
func (s *Store) OtherAnnotationSets(matchID int64, localUUID string) ([]models.AnnotationSet, error) {
	m, err := annotationMatchOf(fencedReads{s}, matchID)
	if err != nil {
		return nil, err
	}
	rows, err := s.query(`SELECT annotator_uuid FROM annotation_documents WHERE match_hash = ? AND annotator_uuid <> ?
		ORDER BY created_at, annotator_uuid`, m.Hash, localUUID)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the annotations: %w", err)
	}
	var uuids []string
	for rows.Next() {
		var u string
		if err := rows.Scan(&u); err != nil {
			rows.Close()
			return nil, fmt.Errorf("couldn't load the annotations: %w", err)
		}
		uuids = append(uuids, u)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, fmt.Errorf("couldn't load the annotations: %w", err)
	}
	rows.Close()
	sets := make([]models.AnnotationSet, 0, len(uuids))
	for _, u := range uuids {
		doc, records, err := s.annotationSetOf(m.Hash, u)
		if err != nil {
			return nil, err
		}
		if doc == nil {
			continue
		}
		sets = append(sets, models.AnnotationSet{Document: *doc, Records: records})
	}
	return sets, nil
}

// annotationSetOf reads one annotator's document on a content hash (nil when there is none) and
// its records in order, each with its pictures.
func (s *Store) annotationSetOf(hash, annotatorUUID string) (*models.AnnotationDocument, []models.AnnotationRecord, error) {
	var doc models.AnnotationDocument
	err := s.queryRow(`SELECT annotator_uuid, annotator_nickname, match_label, created_at, updated_at
		FROM annotation_documents WHERE match_hash = ? AND annotator_uuid = ?`, hash, annotatorUUID).
		Scan(&doc.AnnotatorUUID, &doc.AnnotatorNickname, &doc.MatchLabel, &doc.CreatedAt, &doc.UpdatedAt)
	var document *models.AnnotationDocument
	switch {
	case err == nil:
		document = &doc
	case errors.Is(err, sql.ErrNoRows):
	default:
		return nil, nil, fmt.Errorf("couldn't load the annotations: %w", err)
	}
	rows, err := s.query(`SELECT record_id, tick, commentary, marks_json, created_at, updated_at FROM annotation_records
		WHERE match_hash = ? AND annotator_uuid = ? ORDER BY tick, created_at, record_id`, hash, annotatorUUID)
	if err != nil {
		return nil, nil, fmt.Errorf("couldn't load the annotations: %w", err)
	}
	defer rows.Close()
	records := []models.AnnotationRecord{}
	for rows.Next() {
		var r models.AnnotationRecord
		if err := rows.Scan(&r.ID, &r.Tick, &r.Commentary, &r.Marks, &r.CreatedAt, &r.UpdatedAt); err != nil {
			return nil, nil, fmt.Errorf("couldn't load the annotations: %w", err)
		}
		records = append(records, r)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, fmt.Errorf("couldn't load the annotations: %w", err)
	}
	media, err := annotationMediaOf(fencedReads{s}, hash, annotatorUUID)
	if err != nil {
		return nil, nil, err
	}
	for i := range records {
		files := media[records[i].ID]
		records[i].Images = files.Images
		records[i].Audio = files.Audio
		if records[i].Images == nil {
			records[i].Images = []models.AnnotationImage{}
		}
		if records[i].Audio == nil {
			records[i].Audio = []models.AnnotationImage{}
		}
	}
	return document, records, nil
}

// DeleteOtherAnnotationDocument removes another annotator's document on the match, with all its
// records. The local annotator's own document is not another's: it is ErrNotFound here, so the
// local document is only ever removed through DeleteAnnotationDocument.
func (s *Store) DeleteOtherAnnotationDocument(matchID int64, localUUID, annotatorUUID string) error {
	if annotatorUUID == localUUID {
		return ErrNotFound
	}
	return s.DeleteAnnotationDocument(matchID, annotatorUUID)
}

// AnnotationMatchHash returns the content hash a match's notes are keyed by. A match with no
// identity is refused as match_unidentified.
func (s *Store) AnnotationMatchHash(matchID int64) (string, error) {
	m, err := annotationMatchOf(fencedReads{s}, matchID)
	if err != nil {
		return "", err
	}
	return m.Hash, nil
}

// MatchIDsOfContent returns every match that shares matchID's content hash (a .dem and its
// .dem.zst), so a change to the notes can name every match whose view shows them.
func (s *Store) MatchIDsOfContent(matchID int64) ([]int64, error) {
	rows, err := s.query(`SELECT match_id FROM match_content_identity WHERE content_sha256 =
		(SELECT content_sha256 FROM match_content_identity WHERE match_id = ?) ORDER BY match_id`, matchID)
	if err != nil {
		return nil, fmt.Errorf("couldn't find the match's copies: %w", err)
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("couldn't find the match's copies: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't find the match's copies: %w", err)
	}
	return ids, nil
}
