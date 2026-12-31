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

// This file is the bundle import's rows and the orphan documents. A bundle's document is keyed by
// its content hash and its annotator, like any document; a match need not be present for it to be
// stored. An orphan is a document whose content hash no local match has. It shows again when that
// match is imported, because the notes are read by content hash.

// annotationImportWrites is what the import op writes: the document, its records and refs, and the
// picture rows the refs point at.
var annotationImportWrites = []string{"annotation_documents", "annotation_records", "annotation_media", "annotation_media_refs"}

// AnnotationImport is a validated bundle's document, ready to replace the local one.
type AnnotationImport struct {
	MatchHash     string
	AnnotatorUUID string
	Nickname      string
	ExportedAt    time.Time
	CreatedAt     time.Time
	Records       []AnnotationImportRecord
	Media         []AnnotationMedia
}

// AnnotationImportRecord is one record of an import: its stored fields and its pictures by hash.
type AnnotationImportRecord struct {
	ID         string
	Tick       int
	Commentary string
	Marks      string
	Images     []string
	Audio      []string
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// annotationImportPayload is the import op: the replacement document and the picture rows.
type annotationImportPayload struct {
	MatchHash     string
	AnnotatorUUID string
	Nickname      string
	CreatedAt     time.Time
	Now           time.Time
	Records       []AnnotationImportRecord
	Media         []AnnotationMedia
}

// annotationDeleteOrphansPayload is the delete-all op: every orphan key the admission found.
type annotationDeleteOrphansPayload struct {
	Keys []annotationDeleteDocumentPayload
}

func init() {
	registerKind("annotation-import-document", 1, annotationImportWrites, applyAnnotationImport)
	registerKind("annotation-delete-orphans", 1, annotationWrites, applyAnnotationDeleteOrphans)
}

// LocalAnnotationDocument returns the annotator's document on a content hash, nil when there is none.
func (s *Store) LocalAnnotationDocument(hash, uuid string) (*models.AnnotationDocument, error) {
	var doc models.AnnotationDocument
	err := s.queryRow(`SELECT annotator_uuid, annotator_nickname, match_label, created_at, updated_at
		FROM annotation_documents WHERE match_hash = ? AND annotator_uuid = ?`, hash, uuid).
		Scan(&doc.AnnotatorUUID, &doc.AnnotatorNickname, &doc.MatchLabel, &doc.CreatedAt, &doc.UpdatedAt)
	switch {
	case err == nil:
		return &doc, nil
	case errors.Is(err, sql.ErrNoRows):
		return nil, nil
	default:
		return nil, fmt.Errorf("couldn't load the annotations: %w", err)
	}
}

// MatchContentHash returns the content hash of a local match. A match with no identity row is
// refused as match_unidentified: it cannot hold notes, so no bundle can belong to it.
func (s *Store) MatchContentHash(matchID int64) (string, error) {
	m, err := annotationMatchOf(fencedReads{s}, matchID)
	if err != nil {
		return "", err
	}
	return m.Hash, nil
}

// MatchIDsOfHash returns the local matches with a content hash (none for an orphan).
func (s *Store) MatchIDsOfHash(hash string) ([]int64, error) {
	rows, err := s.query(`SELECT match_id FROM match_content_identity WHERE content_sha256 = ? ORDER BY match_id`, hash)
	if err != nil {
		return nil, fmt.Errorf("couldn't find the matches: %w", err)
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("couldn't find the matches: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't find the matches: %w", err)
	}
	return ids, nil
}

// ImportAnnotationDocument replaces the annotator's whole document on the content hash with the
// import, in one op. The recency rule is checked in the admission against the document as it is
// then: a bundle that is not newer than the local document's updated_at is refused as
// import_not_newer and nothing is written. The local creation time is kept when a document exists.
func (s *Store) ImportAnnotationDocument(in AnnotationImport) error {
	return s.admit(admitLocks(annotationImportWrites, annotationReads...), func() (writeback.Op, error) {
		q := fencedReads{s}
		var updated, created time.Time
		err := q.QueryRow(`SELECT created_at, updated_at FROM annotation_documents WHERE match_hash = ? AND annotator_uuid = ?`,
			in.MatchHash, in.AnnotatorUUID).Scan(&created, &updated)
		switch {
		case err == nil:
			if !in.ExportedAt.After(updated) {
				return writeback.Op{}, &annotation.Refusal{Code: annotation.CodeImportNotNewer}
			}
		case errors.Is(err, sql.ErrNoRows):
			created = in.CreatedAt
		default:
			return writeback.Op{}, fmt.Errorf("couldn't read the annotations: %w", err)
		}
		// A local copy of the demo bounds the ticks; an orphan has no match to check against.
		var last int
		err = q.QueryRow(`SELECT m.duration_ticks FROM match_content_identity c JOIN matches m ON m.id = c.match_id
			WHERE c.content_sha256 = ? ORDER BY c.match_id LIMIT 1`, in.MatchHash).Scan(&last)
		switch {
		case err == nil:
			for _, r := range in.Records {
				if err := annotation.CheckTick(r.Tick, last); err != nil {
					return writeback.Op{}, err
				}
			}
		case errors.Is(err, sql.ErrNoRows):
		default:
			return writeback.Op{}, fmt.Errorf("couldn't read the match: %w", err)
		}
		p := &annotationImportPayload{MatchHash: in.MatchHash, AnnotatorUUID: in.AnnotatorUUID, Nickname: in.Nickname,
			CreatedAt: created, Now: time.Now(), Records: in.Records, Media: in.Media}
		return writeback.Durable("annotation-import-document", "couldn't import the notes", "", annotationImportWrites, p, applyAnnotationImport), nil
	})
}

func applyAnnotationImport(tx *sql.Tx, p *annotationImportPayload) error {
	for _, m := range p.Media {
		if _, err := tx.Exec(`INSERT INTO annotation_media (sha256, kind, mime, size, width, height, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (sha256) DO UPDATE SET created_at = excluded.created_at`,
			m.SHA256, m.Kind, m.Mime, m.Size, m.Width, m.Height, p.Now); err != nil {
			return fmt.Errorf("couldn't import the notes: %w", err)
		}
	}
	if _, err := tx.Exec(`INSERT INTO annotation_documents (match_hash, annotator_uuid, annotator_nickname, match_label, created_at, updated_at)
		VALUES (?, ?, ?, '', ?, ?)
		ON CONFLICT (match_hash, annotator_uuid) DO UPDATE SET annotator_nickname = excluded.annotator_nickname,
			updated_at = excluded.updated_at`,
		p.MatchHash, p.AnnotatorUUID, p.Nickname, p.CreatedAt, p.Now); err != nil {
		return fmt.Errorf("couldn't import the notes: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM annotation_records WHERE match_hash = ? AND annotator_uuid = ?`, p.MatchHash, p.AnnotatorUUID); err != nil {
		return fmt.Errorf("couldn't import the notes: %w", err)
	}
	for _, r := range p.Records {
		if _, err := tx.Exec(`INSERT INTO annotation_records (match_hash, annotator_uuid, record_id, tick, commentary, marks_json, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			p.MatchHash, p.AnnotatorUUID, r.ID, r.Tick, r.Commentary, r.Marks, r.CreatedAt, r.UpdatedAt); err != nil {
			return fmt.Errorf("couldn't import the notes: %w", err)
		}
		if err := replaceRecordRefs(tx, p.MatchHash, p.AnnotatorUUID, r.ID, r.Images, r.Audio); err != nil {
			return fmt.Errorf("couldn't import the notes: %w", err)
		}
	}
	return nil
}

// OrphanAnnotationDocuments lists the documents whose content no local match has, newest first.
func (s *Store) OrphanAnnotationDocuments() ([]models.OrphanAnnotationDocument, error) {
	rows, err := s.query(`SELECT d.match_hash, d.annotator_uuid, d.annotator_nickname, d.created_at, d.updated_at,
		(SELECT COUNT(*) FROM annotation_records r WHERE r.match_hash = d.match_hash AND r.annotator_uuid = d.annotator_uuid)
		FROM annotation_documents d
		WHERE NOT EXISTS (SELECT 1 FROM match_content_identity c WHERE c.content_sha256 = d.match_hash)
		ORDER BY d.updated_at DESC, d.match_hash, d.annotator_uuid`)
	if err != nil {
		return nil, fmt.Errorf("couldn't list the orphaned notes: %w", err)
	}
	defer rows.Close()
	out := []models.OrphanAnnotationDocument{}
	for rows.Next() {
		var o models.OrphanAnnotationDocument
		if err := rows.Scan(&o.MatchHash, &o.AnnotatorUUID, &o.AnnotatorNickname, &o.CreatedAt, &o.UpdatedAt, &o.RecordCount); err != nil {
			return nil, fmt.Errorf("couldn't list the orphaned notes: %w", err)
		}
		out = append(out, o)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't list the orphaned notes: %w", err)
	}
	return out, nil
}

// DeleteOrphanAnnotationDocument removes one orphaned document and its records. A document that is
// not an orphan (its match exists) or does not exist is ErrNotFound.
func (s *Store) DeleteOrphanAnnotationDocument(hash, uuid string) error {
	return s.admit(admitLocks(annotationWrites, annotationReads...), func() (writeback.Op, error) {
		q := fencedReads{s}
		orphan, err := isOrphanDocument(q, hash, uuid)
		if err != nil {
			return writeback.Op{}, err
		}
		if !orphan {
			return writeback.Op{}, ErrNotFound
		}
		p := &annotationDeleteDocumentPayload{MatchHash: hash, AnnotatorUUID: uuid}
		return writeback.Durable("annotation-delete-document", "couldn't delete the annotations", "", annotationWrites, p, applyAnnotationDeleteDocument), nil
	})
}

// DeleteOrphanAnnotationDocuments removes every orphaned document in one op. The keys are read in
// the admission, and the apply deletes each one.
func (s *Store) DeleteOrphanAnnotationDocuments() error {
	return s.admit(admitLocks(annotationWrites, annotationReads...), func() (writeback.Op, error) {
		rows, err := fencedReads{s}.Query(`SELECT d.match_hash, d.annotator_uuid FROM annotation_documents d
			WHERE NOT EXISTS (SELECT 1 FROM match_content_identity c WHERE c.content_sha256 = d.match_hash)`)
		if err != nil {
			return writeback.Op{}, fmt.Errorf("couldn't list the orphaned notes: %w", err)
		}
		defer rows.Close()
		p := &annotationDeleteOrphansPayload{}
		for rows.Next() {
			var k annotationDeleteDocumentPayload
			if err := rows.Scan(&k.MatchHash, &k.AnnotatorUUID); err != nil {
				return writeback.Op{}, fmt.Errorf("couldn't list the orphaned notes: %w", err)
			}
			p.Keys = append(p.Keys, k)
		}
		if err := rows.Err(); err != nil {
			return writeback.Op{}, fmt.Errorf("couldn't list the orphaned notes: %w", err)
		}
		return writeback.Durable("annotation-delete-orphans", "couldn't delete the annotations", "", annotationWrites, p, applyAnnotationDeleteOrphans), nil
	})
}

func applyAnnotationDeleteOrphans(tx *sql.Tx, p *annotationDeleteOrphansPayload) error {
	for i := range p.Keys {
		if err := applyAnnotationDeleteDocument(tx, &p.Keys[i]); err != nil {
			return err
		}
	}
	return nil
}

// isOrphanDocument reports whether the document exists and its content hash has no local match.
func isOrphanDocument(q rowQuerier, hash, uuid string) (bool, error) {
	var one int
	err := q.QueryRow(`SELECT 1 FROM annotation_documents d WHERE d.match_hash = ? AND d.annotator_uuid = ?
		AND NOT EXISTS (SELECT 1 FROM match_content_identity c WHERE c.content_sha256 = d.match_hash)`, hash, uuid).Scan(&one)
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, sql.ErrNoRows):
		return false, nil
	default:
		return false, fmt.Errorf("couldn't read the annotations: %w", err)
	}
}
