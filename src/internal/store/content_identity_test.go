package store

import (
	"errors"
	"testing"
	"time"
)

// identRows counts the rows of one annotation or identity table for a match hash or match id
// (a raw read after the writer settles).
func identRows(t *testing.T, s *Store, query string, arg any) int {
	t.Helper()
	settle(t, s)
	var n int
	if err := s.db.QueryRow(query, arg).Scan(&n); err != nil {
		t.Fatalf("count (%s): %v", query, err)
	}
	return n
}

// TestContentIdentityFollowsExtract pins the identity row: a save writes the extract's content
// hash, a reprocess rewrites it with the new save's hash, and deleting the match removes it.
func TestContentIdentityFollowsExtract(t *testing.T) {
	s := openMem(t)
	id, err := s.CreateMatchRow("/demos/ident.dem", "raw-ident", 1)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	at := time.Now().Truncate(time.Microsecond)
	if _, err := s.ContentSHA256(id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("ContentSHA256 before save: err = %v, want ErrNotFound", err)
	}

	em := testExtracted("raw-ident", at)
	em.ContentSHA256 = "content-one"
	if err := s.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	if got, err := s.ContentSHA256(id); err != nil || got != "content-one" {
		t.Fatalf("ContentSHA256 = %q, %v; want content-one", got, err)
	}

	em.ContentSHA256 = "content-two"
	if err := s.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted (reprocess): %v", err)
	}
	if got, err := s.ContentSHA256(id); err != nil || got != "content-two" {
		t.Fatalf("ContentSHA256 after reprocess = %q, %v; want content-two", got, err)
	}
	if n := identRows(t, s, `SELECT COUNT(*) FROM match_content_identity WHERE match_id = ?`, id); n != 1 {
		t.Fatalf("identity rows after reprocess = %d, want 1", n)
	}

	if err := s.DeleteMatchData(id); err != nil {
		t.Fatalf("DeleteMatchData: %v", err)
	}
	if n := identRows(t, s, `SELECT COUNT(*) FROM match_content_identity WHERE match_id = ?`, id); n != 0 {
		t.Fatalf("identity rows after delete = %d, want 0", n)
	}
}

// TestAnnotationRowsSurviveMatchLifecycle pins the rule that annotations are never child data:
// a reprocess and a delete of the match leave its annotation rows exactly as they were, and only
// deleting a document removes its records.
func TestAnnotationRowsSurviveMatchLifecycle(t *testing.T) {
	s := openMem(t)
	id, err := s.CreateMatchRow("/demos/notes.dem", "raw-notes", 1)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	at := time.Now().Truncate(time.Microsecond)
	em := testExtracted("raw-notes", at)
	em.ContentSHA256 = "hash-notes"
	if err := s.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	settle(t, s)
	if _, err := s.db.Exec(`INSERT INTO annotation_documents (match_hash, annotator_uuid, annotator_nickname, created_at, updated_at)
		VALUES ('hash-notes', 'uuid-a', 'Ann', ?, ?)`, at, at); err != nil {
		t.Fatalf("seed document: %v", err)
	}
	if _, err := s.db.Exec(`INSERT INTO annotation_records (match_hash, annotator_uuid, record_id, tick, commentary, created_at, updated_at)
		VALUES ('hash-notes', 'uuid-a', 'rec-1', 640, 'rotate early', ?, ?)`, at, at); err != nil {
		t.Fatalf("seed record: %v", err)
	}

	em.ContentSHA256 = "hash-notes"
	if err := s.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted (reprocess): %v", err)
	}
	if n := identRows(t, s, `SELECT COUNT(*) FROM annotation_records WHERE match_hash = ?`, "hash-notes"); n != 1 {
		t.Fatalf("records after reprocess = %d, want 1", n)
	}
	if err := s.DeleteMatchData(id); err != nil {
		t.Fatalf("DeleteMatchData: %v", err)
	}
	if n := identRows(t, s, `SELECT COUNT(*) FROM annotation_documents WHERE match_hash = ?`, "hash-notes"); n != 1 {
		t.Fatalf("documents after delete = %d, want 1", n)
	}
	if n := identRows(t, s, `SELECT COUNT(*) FROM annotation_records WHERE match_hash = ?`, "hash-notes"); n != 1 {
		t.Fatalf("records after delete = %d, want 1", n)
	}

	if _, err := s.db.Exec(`DELETE FROM annotation_documents WHERE match_hash = ?`, "hash-notes"); err != nil {
		t.Fatalf("delete document: %v", err)
	}
	if n := identRows(t, s, `SELECT COUNT(*) FROM annotation_records WHERE match_hash = ?`, "hash-notes"); n != 0 {
		t.Fatalf("records after their document is deleted = %d, want 0", n)
	}
}
