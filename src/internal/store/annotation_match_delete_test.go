package store

import "testing"

// TestUserDeleteRemovesTheNotesOfTheLastCopy: a .dem and its .dem.zst share their notes, every
// annotator's. The first copy's delete keeps them; the last copy's delete removes the documents, the
// records and the picture references, and leaves the picture row for the sweep.
func TestUserDeleteRemovesTheNotesOfTheLastCopy(t *testing.T) {
	s := openMem(t)
	dem := annotatedMatch(t, s, "del-dem", "hash-del")
	zst := annotatedMatch(t, s, "del-zst", "hash-del")
	other := annotatedMatch(t, s, "del-other", "hash-del-other")
	putMedia(t, s, mediaHash('d'), nowMicro())
	if _, err := s.SaveAnnotationRecord(withImages(saveRec(dem, 10, "mine", ""), mediaHash('d'))); err != nil {
		t.Fatalf("own save: %v", err)
	}
	if _, err := s.SaveAnnotationRecord(AnnotationSave{MatchID: dem, AnnotatorUUID: "uuid-b", Nickname: "Bea", Tick: 20, Commentary: "theirs", MarksJSON: testCircleMarks}); err != nil {
		t.Fatalf("foreign save: %v", err)
	}
	if _, err := s.SaveAnnotationRecord(saveRec(other, 5, "elsewhere", "")); err != nil {
		t.Fatalf("save on another demo: %v", err)
	}

	if n, err := s.MatchNotesOnDelete(dem); err != nil || n.Records != 2 || !n.Kept {
		t.Fatalf("MatchNotesOnDelete(.dem) = %+v, %v; want 2 notes kept by the .dem.zst", n, err)
	}
	if err := s.DeleteMatchDataAndNotes(dem); err != nil {
		t.Fatalf("delete of the .dem: %v", err)
	}
	if n := identRows(t, s, `SELECT COUNT(*) FROM annotation_records WHERE match_hash = ?`, "hash-del"); n != 2 {
		t.Fatalf("records after deleting one copy = %d, want 2 (the other copy holds them)", n)
	}
	if n, err := s.MatchNotesOnDelete(zst); err != nil || n.Records != 2 || n.Kept {
		t.Fatalf("MatchNotesOnDelete(.dem.zst) = %+v, %v; want 2 notes that go with it", n, err)
	}

	if err := s.DeleteMatchDataAndNotes(zst); err != nil {
		t.Fatalf("delete of the last copy: %v", err)
	}
	for _, q := range []string{
		`SELECT COUNT(*) FROM annotation_records WHERE match_hash = ?`,
		`SELECT COUNT(*) FROM annotation_documents WHERE match_hash = ?`,
		`SELECT COUNT(*) FROM annotation_media_refs WHERE match_hash = ?`,
	} {
		if n := identRows(t, s, q, "hash-del"); n != 0 {
			t.Errorf("%s after the last copy's delete = %d, want 0", q, n)
		}
	}
	if n := identRows(t, s, `SELECT COUNT(*) FROM annotation_media WHERE sha256 = ?`, mediaHash('d')); n != 1 {
		t.Errorf("the picture row after the delete = %d, want 1 (the sweep removes it after its grace)", n)
	}
	if n := identRows(t, s, `SELECT COUNT(*) FROM annotation_records WHERE match_hash = ?`, "hash-del-other"); n != 1 {
		t.Errorf("another demo's notes after the delete = %d, want 1", n)
	}
}

// TestUserDeleteOfAMatchWithoutNotes: a match with no identity or no notes has nothing to report and
// its delete does not fail.
func TestUserDeleteOfAMatchWithoutNotes(t *testing.T) {
	s := openMem(t)
	id, err := s.CreateMatchRow("/demos/del-raw.dem", "del-raw", 1)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	if n, err := s.MatchNotesOnDelete(id); err != nil || n.Records != 0 || n.Kept {
		t.Fatalf("MatchNotesOnDelete(unidentified) = %+v, %v; want nothing", n, err)
	}
	if err := s.DeleteMatchDataAndNotes(id); err != nil {
		t.Fatalf("DeleteMatchDataAndNotes(unidentified): %v", err)
	}
	if err := s.DeleteMatchDataAndNotes(id); err == nil {
		t.Fatal("a second delete of the same match succeeded")
	}
}
