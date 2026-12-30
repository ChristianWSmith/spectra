package store

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/annotation"
)

// mediaHash is a well-formed picture hash made of one repeated digit.
func mediaHash(c byte) string {
	return strings.Repeat(string([]byte{c}), 64)
}

// putMedia records a picture created at created.
func putMedia(t *testing.T, s *Store, h string, created time.Time) {
	t.Helper()
	if err := s.PutAnnotationMedia(AnnotationMedia{SHA256: h, Kind: "image", Mime: "image/png", Size: 10, Width: 4, Height: 3}, created); err != nil {
		t.Fatalf("PutAnnotationMedia: %v", err)
	}
}

// withImages is the save of saveRec with the note's pictures.
func withImages(in AnnotationSave, images ...string) AnnotationSave {
	in.Images = images
	return in
}

func TestAnnotationImagesSaveReplaceAndDelete(t *testing.T) {
	s := openMem(t)
	id := annotatedMatch(t, s, "media-refs", "hash-media-refs")
	a, b := mediaHash('a'), mediaHash('b')
	putMedia(t, s, a, nowMicro())
	putMedia(t, s, b, nowMicro())

	rec, err := s.SaveAnnotationRecord(withImages(saveRec(id, 10, "two", ""), a, b))
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	_, recs, err := s.AnnotationsOf(id, "uuid-a")
	if err != nil || len(recs) != 1 || len(recs[0].Images) != 2 || recs[0].Images[0].SHA256 != a || recs[0].Images[1].SHA256 != b {
		t.Fatalf("images after save: %+v, %v; want a then b", recs, err)
	}
	if recs[0].Images[0].Mime != "image/png" || recs[0].Images[0].Width != 4 {
		t.Fatalf("image shape = %+v", recs[0].Images[0])
	}

	edit := withImages(saveRec(id, 10, "two", ""), b)
	edit.RecordID = rec.ID
	if _, err := s.SaveAnnotationRecord(edit); err != nil {
		t.Fatalf("edit: %v", err)
	}
	if n := identRows(t, s, `SELECT COUNT(*) FROM annotation_media_refs WHERE record_id = ?`, rec.ID); n != 1 {
		t.Fatalf("refs after the edit = %d, want 1", n)
	}

	if err := s.DeleteAnnotationRecord(id, "uuid-a", rec.ID); err != nil {
		t.Fatalf("delete record: %v", err)
	}
	if n := identRows(t, s, `SELECT COUNT(*) FROM annotation_media_refs`, nil); n != 0 {
		t.Fatalf("refs after deleting the note = %d, want 0", n)
	}
	if n := identRows(t, s, `SELECT COUNT(*) FROM annotation_media`, nil); n != 2 {
		t.Fatalf("pictures after deleting the note = %d, want 2 (the rows are the sweep's to remove)", n)
	}
}

func TestAnnotationImagesOnlyNoteAndDocumentDelete(t *testing.T) {
	s := openMem(t)
	id := annotatedMatch(t, s, "media-only", "hash-media-only")
	putMedia(t, s, mediaHash('c'), nowMicro())
	if _, err := s.SaveAnnotationRecord(withImages(saveRec(id, 3, "", ""), mediaHash('c'))); err != nil {
		t.Fatalf("an images-only note: %v", err)
	}
	if err := s.DeleteAnnotationDocument(id, "uuid-a"); err != nil {
		t.Fatalf("delete document: %v", err)
	}
	if n := identRows(t, s, `SELECT COUNT(*) FROM annotation_media_refs`, nil); n != 0 {
		t.Fatalf("refs after deleting the document = %d, want 0", n)
	}
}

func TestAnnotationImagesRefusals(t *testing.T) {
	s := openMem(t)
	id := annotatedMatch(t, s, "media-refusals", "hash-media-refusals")
	putMedia(t, s, mediaHash('d'), nowMicro())

	cases := []struct {
		name string
		in   AnnotationSave
		code string
	}{
		{"unknown picture", withImages(saveRec(id, 1, "x", ""), mediaHash('e')), annotation.CodeImageNotFound},
		{"no text, marks or picture", saveRec(id, 1, "", ""), annotation.CodeEmptyRecord},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := s.SaveAnnotationRecord(c.in)
			var ref *annotation.Refusal
			if !errors.As(err, &ref) || ref.Code != c.code {
				t.Fatalf("err %v, want refusal %s", err, c.code)
			}
		})
	}
	if _, recs, _ := s.AnnotationsOf(id, "uuid-a"); len(recs) != 0 {
		t.Fatalf("a refused save left %d records", len(recs))
	}
}

func TestAnnotationImagesSurviveTheMatchLifecycle(t *testing.T) {
	s := openMem(t)
	id := annotatedMatch(t, s, "media-life", "hash-media-life")
	putMedia(t, s, mediaHash('f'), nowMicro())
	if _, err := s.SaveAnnotationRecord(withImages(saveRec(id, 5, "pic", ""), mediaHash('f'))); err != nil {
		t.Fatalf("save: %v", err)
	}
	em := testExtracted("media-life", nowMicro())
	em.ContentSHA256 = "hash-media-life"
	if err := s.SaveExtracted(id, em); err != nil {
		t.Fatalf("reprocess: %v", err)
	}
	if _, recs, _ := s.AnnotationsOf(id, "uuid-a"); len(recs) != 1 || len(recs[0].Images) != 1 {
		t.Fatalf("after a reprocess: %+v; want the note and its picture", recs)
	}
	if err := s.DeleteMatchData(id); err != nil {
		t.Fatalf("DeleteMatchData: %v", err)
	}
	if n := identRows(t, s, `SELECT COUNT(*) FROM annotation_media_refs`, nil); n != 1 {
		t.Fatalf("refs after deleting the match = %d, want 1", n)
	}
	if n := identRows(t, s, `SELECT COUNT(*) FROM annotation_media`, nil); n != 1 {
		t.Fatalf("pictures after deleting the match = %d, want 1", n)
	}
}

func TestAnnotationMediaSweepGraceAndReferences(t *testing.T) {
	s := openMem(t)
	now := nowMicro()
	old := now.Add(-48 * time.Hour)
	cutoff := now.Add(-24 * time.Hour)
	putMedia(t, s, mediaHash('1'), old)
	putMedia(t, s, mediaHash('2'), now)
	putMedia(t, s, mediaHash('3'), old)
	id := annotatedMatch(t, s, "media-sweep", "hash-media-sweep")
	if _, err := s.SaveAnnotationRecord(withImages(saveRec(id, 1, "kept", ""), mediaHash('3'))); err != nil {
		t.Fatalf("save: %v", err)
	}

	cands, err := s.UnreferencedMediaBefore(cutoff)
	if err != nil || len(cands) != 1 || cands[0] != mediaHash('1') {
		t.Fatalf("candidates = %v, %v; want only the old unreferenced picture", cands, err)
	}
	if err := s.DropUnreferencedMedia(cands, cutoff); err != nil {
		t.Fatalf("drop: %v", err)
	}
	gone, err := s.MissingAnnotationMedia([]string{mediaHash('1'), mediaHash('2'), mediaHash('3')})
	if err != nil || len(gone) != 1 || gone[0] != mediaHash('1') {
		t.Fatalf("missing = %v, %v; want the dropped picture only", gone, err)
	}
}

func TestAnnotationMediaReingestRefreshesAge(t *testing.T) {
	s := openMem(t)
	now := nowMicro()
	h := mediaHash('4')
	putMedia(t, s, h, now.Add(-48*time.Hour))
	putMedia(t, s, h, now)
	cands, err := s.UnreferencedMediaBefore(now.Add(-24 * time.Hour))
	if err != nil || len(cands) != 0 {
		t.Fatalf("a re-added picture is a candidate: %v, %v", cands, err)
	}
}

// TestAnnotationMediaSaveRacesSweep runs a save that names a picture against the sweep's drop of
// that same picture. Either the save lands and the picture survives, or the save is refused and
// the picture is gone: never a note whose picture has no row.
func TestAnnotationMediaSaveRacesSweep(t *testing.T) {
	s := openMem(t)
	id := annotatedMatch(t, s, "media-race", "hash-media-race")
	now := nowMicro()
	cutoff := now.Add(-24 * time.Hour)
	for i := 0; i < 20; i++ {
		h := mediaHash(byte('A' + i))
		putMedia(t, s, h, now.Add(-48*time.Hour))
		var (
			wg      sync.WaitGroup
			saveErr error
		)
		wg.Add(2)
		go func() {
			defer wg.Done()
			_, saveErr = s.SaveAnnotationRecord(withImages(saveRec(id, i, "race", ""), h))
		}()
		go func() {
			defer wg.Done()
			cands, err := s.UnreferencedMediaBefore(cutoff)
			if err != nil {
				t.Errorf("candidates: %v", err)
				return
			}
			if err := s.DropUnreferencedMedia(cands, cutoff); err != nil {
				t.Errorf("drop: %v", err)
			}
		}()
		wg.Wait()
		gone, err := s.MissingAnnotationMedia([]string{h})
		if err != nil {
			t.Fatalf("missing: %v", err)
		}
		var ref *annotation.Refusal
		switch {
		case saveErr == nil:
			if len(gone) != 0 {
				t.Fatalf("round %d: the save landed but its picture was dropped", i)
			}
		case errors.As(saveErr, &ref) && ref.Code == annotation.CodeImageNotFound:
			if len(gone) != 1 {
				t.Fatalf("round %d: the save was refused but the picture is still there", i)
			}
		default:
			t.Fatalf("round %d: save: %v", i, saveErr)
		}
	}
}

// TestAnnotationImagesManyInOrder: a note holds any number of pictures, in order; the same picture
// twice is kept twice (one ref per slot); an edit that drops one from the middle keeps the rest.
func TestAnnotationImagesManyInOrder(t *testing.T) {
	s := openMem(t)
	id := annotatedMatch(t, s, "media-many", "hash-media-many")
	var hashes []string
	for i := 0; i < 30; i++ {
		h := fmt.Sprintf("%064x", i+1)
		putMedia(t, s, h, nowMicro())
		hashes = append(hashes, h)
	}
	hashes = append(hashes, hashes[0]) // the same picture again, at the end
	rec, err := s.SaveAnnotationRecord(withImages(saveRec(id, 2, "thirty", ""), hashes...))
	if err != nil {
		t.Fatalf("save 31 images: %v", err)
	}
	_, recs, err := s.AnnotationsOf(id, "uuid-a")
	if err != nil || len(recs) != 1 || len(recs[0].Images) != 31 {
		t.Fatalf("read back: %d records, %v", len(recs), err)
	}
	for i, im := range recs[0].Images {
		if im.SHA256 != hashes[i] {
			t.Fatalf("image %d = %s, want %s", i, im.SHA256, hashes[i])
		}
	}
	dropped := append(append([]string(nil), hashes[:14]...), hashes[15:]...)
	edit := withImages(saveRec(id, 2, "thirty", ""), dropped...)
	edit.RecordID = rec.ID
	if _, err := s.SaveAnnotationRecord(edit); err != nil {
		t.Fatalf("edit: %v", err)
	}
	_, recs, _ = s.AnnotationsOf(id, "uuid-a")
	if len(recs[0].Images) != 30 || recs[0].Images[14].SHA256 != hashes[15] {
		t.Fatalf("after removing the middle one: %d images, slot 14 = %s", len(recs[0].Images), recs[0].Images[14].SHA256)
	}
}
