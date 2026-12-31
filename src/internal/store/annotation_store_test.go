package store

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/annotation"
)

// testCircleMarks is a one-mark array the marks validator accepts.
const testCircleMarks = `[{"id":"6f1c2b3a-1111-4222-8333-444455556666","kind":"circle","layer":"default","color":"c1","center":[10,20],"radius":5}]`

// annotatedMatch saves a match whose content hash is content (its duration is testExtracted's
// 1000 ticks) and returns its id.
func annotatedMatch(t *testing.T, s *Store, raw, content string) int64 {
	t.Helper()
	id, err := s.CreateMatchRow("/demos/"+raw+".dem", raw, 1)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	em := testExtracted(raw, nowMicro())
	em.ContentSHA256 = content
	if err := s.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	return id
}

// saveRec is a save of the test annotator "uuid-a" named "Ann", with no record id (a new record).
func saveRec(matchID int64, tick int, commentary, marks string) AnnotationSave {
	if marks == "" {
		marks = "[]"
	}
	return AnnotationSave{MatchID: matchID, AnnotatorUUID: "uuid-a", Nickname: "Ann", Tick: tick, Commentary: commentary, MarksJSON: marks}
}

// nowMicro is the clock the fixtures use, truncated like the extract's own stamps.
func nowMicro() time.Time {
	return time.Now().Truncate(time.Microsecond)
}

// refusalCode returns the stable code of a refusal error ("" for nil or a non-refusal).
func refusalCode(err error) string {
	var r *annotation.Refusal
	if errors.As(err, &r) {
		return r.Code
	}
	return ""
}

func TestSaveAnnotationRecordReturnsStoredRecord(t *testing.T) {
	s := openMem(t)
	id := annotatedMatch(t, s, "ann-save", "hash-save")
	rec, err := s.SaveAnnotationRecord(saveRec(id, 640, "  rotate early\nnow  ", testCircleMarks))
	if err != nil {
		t.Fatalf("SaveAnnotationRecord: %v", err)
	}
	if rec.ID == "" || rec.Tick != 640 || rec.Commentary != "rotate early\nnow" {
		t.Fatalf("stored record = %+v", rec)
	}
	if !strings.Contains(rec.Marks, `"kind":"circle"`) {
		t.Errorf("marks = %s, want the canonical circle", rec.Marks)
	}
	if rec.CreatedAt.IsZero() || rec.UpdatedAt.IsZero() {
		t.Errorf("timestamps not set: %+v", rec)
	}

	// The read that follows the acknowledged save sees it, with the document snapshot.
	doc, recs, err := s.AnnotationsOf(id, "uuid-a")
	if err != nil {
		t.Fatalf("AnnotationsOf: %v", err)
	}
	if doc == nil || doc.AnnotatorNickname != "Ann" {
		t.Fatalf("document = %+v, want nickname Ann", doc)
	}
	if len(recs) != 1 || recs[0].ID != rec.ID || recs[0].Commentary != "rotate early\nnow" {
		t.Fatalf("records = %+v, want the saved one", recs)
	}
}

func TestSaveAnnotationRecordReplaceKeepsIdentityAndCreation(t *testing.T) {
	s := openMem(t)
	id := annotatedMatch(t, s, "ann-replace", "hash-replace")
	first, err := s.SaveAnnotationRecord(saveRec(id, 100, "one", ""))
	if err != nil {
		t.Fatalf("first save: %v", err)
	}
	in := saveRec(id, 300, "two", testCircleMarks)
	in.RecordID = first.ID
	second, err := s.SaveAnnotationRecord(in)
	if err != nil {
		t.Fatalf("replace: %v", err)
	}
	if second.ID != first.ID || !second.CreatedAt.Equal(first.CreatedAt) {
		t.Errorf("replace changed identity: first %+v, second %+v", first, second)
	}
	_, recs, err := s.AnnotationsOf(id, "uuid-a")
	if err != nil {
		t.Fatalf("AnnotationsOf: %v", err)
	}
	if len(recs) != 1 || recs[0].Tick != 300 || recs[0].Commentary != "two" {
		t.Fatalf("records after replace = %+v, want one at tick 300", recs)
	}
}

func TestAnnotationRecordOrderAndSameTickAllowed(t *testing.T) {
	s := openMem(t)
	id := annotatedMatch(t, s, "ann-order", "hash-order")
	for _, tick := range []int{500, 100, 500} {
		if _, err := s.SaveAnnotationRecord(saveRec(id, tick, fmt.Sprintf("at %d", tick), "")); err != nil {
			t.Fatalf("save at %d: %v", tick, err)
		}
	}
	_, recs, err := s.AnnotationsOf(id, "uuid-a")
	if err != nil {
		t.Fatalf("AnnotationsOf: %v", err)
	}
	if len(recs) != 3 || recs[0].Tick != 100 || recs[1].Tick != 500 || recs[2].Tick != 500 {
		t.Fatalf("order = %+v, want ticks 100, 500, 500", recs)
	}
	if recs[1].CreatedAt.After(recs[2].CreatedAt) {
		t.Errorf("same-tick records not in creation order: %v then %v", recs[1].CreatedAt, recs[2].CreatedAt)
	}
}

func TestAnnotationRecordRefusals(t *testing.T) {
	s := openMem(t)
	id := annotatedMatch(t, s, "ann-refuse", "hash-refuse")
	cases := []struct {
		name string
		in   AnnotationSave
		want string
	}{
		{"negative tick", saveRec(id, -1, "x", ""), "tick_out_of_range"},
		{"tick past the last tick", saveRec(id, 1001, "x", ""), "tick_out_of_range"},
		{"tab refused", saveRec(id, 1, "a\tb", ""), "commentary_invalid"},
		{"control refused", saveRec(id, 1, "a\x01b", ""), "commentary_invalid"},
		{"bad utf-8 refused", saveRec(id, 1, "a\xffb", ""), "commentary_invalid"},
		{"empty record", saveRec(id, 1, " \n ", "[]"), "empty_record"},
		{"bad mark", saveRec(id, 1, "x", `[{"id":"6f1c2b3a-1111-4222-8333-444455556666","kind":"line","layer":"default","color":"c1","curved":false,"arrow":false,"points":[[1,1]]}]`), "invalid_mark"},
		{"unknown match", saveRec(9999, 1, "x", ""), "match_unidentified"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := s.SaveAnnotationRecord(c.in)
			if got := refusalCode(err); got != c.want {
				t.Fatalf("code = %q (err %v), want %q", got, err, c.want)
			}
		})
	}

	_, err := s.SaveAnnotationRecord(saveRec(id, 1, "x", `[{"id":"6f1c2b3a-1111-4222-8333-444455556666","kind":"line","layer":"default","color":"c1","curved":false,"arrow":false,"points":[[1,1]]}]`))
	if err == nil || err.Error() != "invalid_mark marks.point_count 0" {
		t.Errorf("invalid mark text = %v, want the rule and index", err)
	}

	in := saveRec(id, 1, "x", "")
	in.RecordID = "no-such-record"
	if _, err := s.SaveAnnotationRecord(in); refusalCode(err) != "record_not_found" {
		t.Errorf("replace of an absent record: %v, want record_not_found", err)
	}
	if _, _, err := s.AnnotationsOf(9999, "uuid-a"); refusalCode(err) != "match_unidentified" {
		t.Errorf("read of an unidentified match: %v, want match_unidentified", err)
	}
}

func TestDeleteAnnotationRecordAndDocument(t *testing.T) {
	s := openMem(t)
	id := annotatedMatch(t, s, "ann-delete", "hash-delete")
	a, err := s.SaveAnnotationRecord(saveRec(id, 10, "a", ""))
	if err != nil {
		t.Fatalf("save a: %v", err)
	}
	b, err := s.SaveAnnotationRecord(saveRec(id, 20, "b", ""))
	if err != nil {
		t.Fatalf("save b: %v", err)
	}
	if err := s.DeleteAnnotationRecord(id, "uuid-a", a.ID); err != nil {
		t.Fatalf("DeleteAnnotationRecord: %v", err)
	}
	if err := s.DeleteAnnotationRecord(id, "uuid-a", a.ID); refusalCode(err) != "record_not_found" {
		t.Errorf("second delete: %v, want record_not_found", err)
	}
	_, recs, err := s.AnnotationsOf(id, "uuid-a")
	if err != nil {
		t.Fatalf("AnnotationsOf: %v", err)
	}
	if len(recs) != 1 || recs[0].ID != b.ID {
		t.Fatalf("records after deleting a = %+v, want only b", recs)
	}

	if err := s.DeleteAnnotationDocument(id, "uuid-a"); err != nil {
		t.Fatalf("DeleteAnnotationDocument: %v", err)
	}
	doc, recs, err := s.AnnotationsOf(id, "uuid-a")
	if err != nil || doc != nil || len(recs) != 0 {
		t.Fatalf("after deleting the document: doc %v, %d records, err %v", doc, len(recs), err)
	}
	if err := s.DeleteAnnotationDocument(id, "uuid-a"); !errors.Is(err, ErrNotFound) {
		t.Errorf("delete of an absent document: %v, want ErrNotFound", err)
	}
}

func TestAnnotationsAreSharedByContentCopies(t *testing.T) {
	s := openMem(t)
	dem := annotatedMatch(t, s, "ann-copy-dem", "hash-copy")
	zst := annotatedMatch(t, s, "ann-copy-zst", "hash-copy")
	other := annotatedMatch(t, s, "ann-copy-other", "hash-other")
	if _, err := s.SaveAnnotationRecord(saveRec(dem, 50, "shared", "")); err != nil {
		t.Fatalf("save on the .dem: %v", err)
	}
	_, recs, err := s.AnnotationsOf(zst, "uuid-a")
	if err != nil || len(recs) != 1 || recs[0].Commentary != "shared" {
		t.Fatalf("the .dem.zst copy reads %+v, %v; want the shared record", recs, err)
	}
	ids, err := s.MatchIDsOfContent(dem)
	if err != nil || len(ids) != 2 || ids[0] != dem || ids[1] != zst {
		t.Fatalf("MatchIDsOfContent = %v, %v; want both copies", ids, err)
	}
	if _, recs, _ := s.AnnotationsOf(other, "uuid-a"); len(recs) != 0 {
		t.Errorf("a different demo reads %d records, want none", len(recs))
	}
}

// TestAnnotationsSurviveTheMatchLifecycle goes through the real paths: a reprocess (SaveExtracted
// again) and a delete (DeleteMatchData). Neither may remove the notes. The delete removes the
// identity row, so the rows are read raw.
func TestAnnotationsSurviveTheMatchLifecycle(t *testing.T) {
	s := openMem(t)
	id := annotatedMatch(t, s, "ann-life", "hash-life")
	rec, err := s.SaveAnnotationRecord(saveRec(id, 77, "keep me", testCircleMarks))
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	em := testExtracted("ann-life", nowMicro())
	em.ContentSHA256 = "hash-life"
	if err := s.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted (reprocess): %v", err)
	}
	if _, recs, err := s.AnnotationsOf(id, "uuid-a"); err != nil || len(recs) != 1 || recs[0].ID != rec.ID {
		t.Fatalf("after a reprocess: %+v, %v; want the record", recs, err)
	}
	if err := s.DeleteMatchData(id); err != nil {
		t.Fatalf("DeleteMatchData: %v", err)
	}
	if n := identRows(t, s, `SELECT COUNT(*) FROM annotation_records WHERE match_hash = ?`, "hash-life"); n != 1 {
		t.Fatalf("records after deleting the match = %d, want 1", n)
	}
	if n := identRows(t, s, `SELECT COUNT(*) FROM annotation_documents WHERE match_hash = ?`, "hash-life"); n != 1 {
		t.Fatalf("documents after deleting the match = %d, want 1", n)
	}
}

// TestOtherAnnotationSetsAreReadOnlyHere: another annotator's document on the content comes back
// as a set with its records, and the local annotator's own document is never one of them. Their
// records cannot be edited or deleted through the local annotator's writes: the record ids are
// looked up under the local UUID, so they are record_not_found.
func TestOtherAnnotationSetsAreReadOnlyHere(t *testing.T) {
	s := openMem(t)
	id := annotatedMatch(t, s, "ann-other", "hash-other")
	own, err := s.SaveAnnotationRecord(saveRec(id, 100, "mine", ""))
	if err != nil {
		t.Fatalf("own save: %v", err)
	}
	foreign := AnnotationSave{MatchID: id, AnnotatorUUID: "uuid-b", Nickname: "Bea", Tick: 300, Commentary: "theirs", MarksJSON: testCircleMarks}
	theirs, err := s.SaveAnnotationRecord(foreign)
	if err != nil {
		t.Fatalf("foreign save: %v", err)
	}

	sets, err := s.OtherAnnotationSets(id, "uuid-a")
	if err != nil {
		t.Fatalf("OtherAnnotationSets: %v", err)
	}
	if len(sets) != 1 || sets[0].Document.AnnotatorUUID != "uuid-b" || sets[0].Document.AnnotatorNickname != "Bea" {
		t.Fatalf("sets = %+v, want Bea's document alone", sets)
	}
	if len(sets[0].Records) != 1 || sets[0].Records[0].ID != theirs.ID {
		t.Fatalf("Bea's records = %+v", sets[0].Records)
	}

	// Editing or deleting Bea's note as the local annotator is refused: it is not in their document.
	edit := saveRec(id, 300, "changed", "")
	edit.RecordID = theirs.ID
	if _, err := s.SaveAnnotationRecord(edit); refusalCode(err) != annotation.CodeRecordNotFound {
		t.Errorf("edit of a foreign record: %v, want record_not_found", err)
	}
	if err := s.DeleteAnnotationRecord(id, "uuid-a", theirs.ID); refusalCode(err) != annotation.CodeRecordNotFound {
		t.Errorf("delete of a foreign record: %v, want record_not_found", err)
	}

	// The local document is never removed as another's set.
	if err := s.DeleteOtherAnnotationDocument(id, "uuid-a", "uuid-a"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete own as other: %v, want ErrNotFound", err)
	}
	if _, recs, _ := s.AnnotationsOf(id, "uuid-a"); len(recs) != 1 || recs[0].ID != own.ID {
		t.Fatalf("own records = %+v, want the one saved note", recs)
	}

	// Deleting Bea's set removes her document and records; the local one stays.
	if err := s.DeleteOtherAnnotationDocument(id, "uuid-a", "uuid-b"); err != nil {
		t.Fatalf("DeleteOtherAnnotationDocument: %v", err)
	}
	if sets, _ := s.OtherAnnotationSets(id, "uuid-a"); len(sets) != 0 {
		t.Errorf("sets after delete = %+v, want none", sets)
	}
	if _, recs, _ := s.AnnotationsOf(id, "uuid-a"); len(recs) != 1 {
		t.Errorf("own records after the other delete = %+v", recs)
	}
}
