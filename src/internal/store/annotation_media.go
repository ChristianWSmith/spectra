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

// This file is the annotation media rows (annotation_media, annotation_media_refs). The bytes
// are files on disk, named by their hash (the media service in package main owns the files); the
// rows say which files exist, their size and shape, and which note holds them. A ref is written
// with its note in the save's one transaction, and it goes with the note through the FK.

// AnnotationMedia is one stored picture's row.
type AnnotationMedia struct {
	SHA256 string
	Kind   string
	Mime   string
	Size   int
	Width  int
	Height int
}

// annotationMediaWrites is what the media ops write; annotationMediaReads is what their
// admissions read.
var annotationMediaWrites = []string{"annotation_media"}
var annotationMediaDropWrites = []string{"annotation_media"}
var annotationMediaReads = []string{"annotation_media", "annotation_media_refs"}

// annotationMediaPutPayload is the upsert: a new picture, or an existing one whose age is refreshed.
type annotationMediaPutPayload struct {
	Media AnnotationMedia
	Now   time.Time
}

// annotationMediaDropPayload is the sweep's delete: the candidates it found, and the cutoff the
// apply checks again, so a picture re-added or referenced since the candidate read survives.
type annotationMediaDropPayload struct {
	SHA256s []string
	Cutoff  time.Time
}

func init() {
	registerKind("annotation-media-put", 1, annotationMediaWrites, applyAnnotationMediaPut)
	registerKind("annotation-media-drop", 1, annotationMediaDropWrites, applyAnnotationMediaDrop)
}

// PutAnnotationMedia records a stored picture. An existing hash is kept (its bytes are the same
// file) and its created_at is refreshed, so a sweep after the grace period cannot take a picture
// a draft is about to save.
func (s *Store) PutAnnotationMedia(m AnnotationMedia, now time.Time) error {
	return s.admit(admitLocks(annotationMediaWrites, annotationMediaReads...), func() (writeback.Op, error) {
		p := &annotationMediaPutPayload{Media: m, Now: now}
		return writeback.Durable("annotation-media-put", "couldn't save the picture", "", annotationMediaWrites, p, applyAnnotationMediaPut), nil
	})
}

func applyAnnotationMediaPut(tx *sql.Tx, p *annotationMediaPutPayload) error {
	m := p.Media
	if _, err := tx.Exec(`INSERT INTO annotation_media (sha256, kind, mime, size, width, height, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (sha256) DO UPDATE SET created_at = excluded.created_at`,
		m.SHA256, m.Kind, m.Mime, m.Size, m.Width, m.Height, p.Now); err != nil {
		return fmt.Errorf("couldn't save the picture: %w", err)
	}
	return nil
}

// UnreferencedMediaBefore returns the hashes of pictures no note holds whose row is older than
// cutoff: the sweep's candidates.
func (s *Store) UnreferencedMediaBefore(cutoff time.Time) ([]string, error) {
	rows, err := s.query(`SELECT m.sha256 FROM annotation_media m
		WHERE m.created_at < ? AND NOT EXISTS (SELECT 1 FROM annotation_media_refs r WHERE r.sha256 = m.sha256)
		ORDER BY m.sha256`, cutoff)
	if err != nil {
		return nil, fmt.Errorf("couldn't find the unused pictures: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var h string
		if err := rows.Scan(&h); err != nil {
			return nil, fmt.Errorf("couldn't find the unused pictures: %w", err)
		}
		out = append(out, h)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't find the unused pictures: %w", err)
	}
	return out, nil
}

// DropUnreferencedMedia admits the sweep's delete of the candidates. The apply deletes only the
// rows that are still unreferenced and still older than cutoff. The call returns at the
// acknowledgement; MissingAnnotationMedia then says which rows are gone.
func (s *Store) DropUnreferencedMedia(sha256s []string, cutoff time.Time) error {
	if len(sha256s) == 0 {
		return nil
	}
	return s.admit(admitLocks(annotationMediaDropWrites, annotationMediaReads...), func() (writeback.Op, error) {
		p := &annotationMediaDropPayload{SHA256s: sha256s, Cutoff: cutoff}
		return writeback.Durable("annotation-media-drop", "couldn't remove the unused pictures", "", annotationMediaDropWrites, p, applyAnnotationMediaDrop), nil
	})
}

func applyAnnotationMediaDrop(tx *sql.Tx, p *annotationMediaDropPayload) error {
	for _, h := range p.SHA256s {
		if _, err := tx.Exec(`DELETE FROM annotation_media WHERE sha256 = ? AND created_at < ?
			AND NOT EXISTS (SELECT 1 FROM annotation_media_refs r WHERE r.sha256 = annotation_media.sha256)`,
			h, p.Cutoff); err != nil {
			return fmt.Errorf("couldn't remove the unused pictures: %w", err)
		}
	}
	return nil
}

// MissingAnnotationMedia returns the hashes among sha256s that have no row.
func (s *Store) MissingAnnotationMedia(sha256s []string) ([]string, error) {
	var missing []string
	for _, h := range sha256s {
		var one int
		err := s.queryRow(`SELECT 1 FROM annotation_media WHERE sha256 = ?`, h).Scan(&one)
		switch {
		case err == nil:
		case errors.Is(err, sql.ErrNoRows):
			missing = append(missing, h)
		default:
			return nil, fmt.Errorf("couldn't read the pictures: %w", err)
		}
	}
	return missing, nil
}

// annotationImagesOf reads the images of every record of the annotator's document on the hash,
// keyed by record id, in slot order.
func annotationImagesOf(q rowQuerier, hash, uuid string) (map[string][]models.AnnotationImage, error) {
	rows, err := q.Query(`SELECT r.record_id, m.sha256, m.mime, m.width, m.height FROM annotation_media_refs r
		JOIN annotation_media m ON m.sha256 = r.sha256
		WHERE r.match_hash = ? AND r.annotator_uuid = ? ORDER BY r.record_id, r.slot`, hash, uuid)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the annotations: %w", err)
	}
	defer rows.Close()
	out := map[string][]models.AnnotationImage{}
	for rows.Next() {
		var id string
		var img models.AnnotationImage
		if err := rows.Scan(&id, &img.SHA256, &img.Mime, &img.Width, &img.Height); err != nil {
			return nil, fmt.Errorf("couldn't load the annotations: %w", err)
		}
		out[id] = append(out[id], img)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't load the annotations: %w", err)
	}
	return out, nil
}

// checkImageRefs refuses a note with too many images, or one that names a picture with no row.
func checkImageRefs(q rowQuerier, images []string) error {
	if len(images) > annotation.MaxImagesPerNote {
		return &annotation.Refusal{Code: annotation.CodeTooManyImages}
	}
	for _, h := range images {
		var one int
		err := q.QueryRow(`SELECT 1 FROM annotation_media WHERE sha256 = ?`, h).Scan(&one)
		switch {
		case err == nil:
		case errors.Is(err, sql.ErrNoRows):
			return &annotation.Refusal{Code: annotation.CodeImageNotFound}
		default:
			return fmt.Errorf("couldn't read the pictures: %w", err)
		}
	}
	return nil
}

// replaceRecordRefs rewrites a record's refs to the ordered list of picture hashes.
func replaceRecordRefs(tx *sql.Tx, hash, uuid, recordID string, images []string) error {
	if _, err := tx.Exec(`DELETE FROM annotation_media_refs WHERE match_hash = ? AND annotator_uuid = ? AND record_id = ?`,
		hash, uuid, recordID); err != nil {
		return fmt.Errorf("couldn't save the annotation: %w", err)
	}
	for slot, h := range images {
		if _, err := tx.Exec(`INSERT INTO annotation_media_refs (sha256, match_hash, annotator_uuid, record_id, slot)
			VALUES (?, ?, ?, ?, ?)`, h, hash, uuid, recordID, slot); err != nil {
			return fmt.Errorf("couldn't save the annotation: %w", err)
		}
	}
	return nil
}

// AnnotationMediaOf returns one picture's row by hash. ErrNotFound when there is none.
func (s *Store) AnnotationMediaOf(sha256 string) (AnnotationMedia, error) {
	var m AnnotationMedia
	err := s.queryRow(`SELECT sha256, kind, mime, size, width, height FROM annotation_media WHERE sha256 = ?`, sha256).
		Scan(&m.SHA256, &m.Kind, &m.Mime, &m.Size, &m.Width, &m.Height)
	switch {
	case err == nil:
		return m, nil
	case errors.Is(err, sql.ErrNoRows):
		return m, ErrNotFound
	default:
		return m, fmt.Errorf("couldn't read the picture: %w", err)
	}
}
