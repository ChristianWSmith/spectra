package main

import (
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// annotationTestMatch saves a match whose content hash is content and returns its id.
func annotationTestMatch(t *testing.T, st *store.Store, raw, content string) int64 {
	t.Helper()
	id, err := st.CreateMatchRow("/demos/"+raw+".dem", raw, 1)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	em := &models.ExtractedMatch{Match: models.Match{SHA256: raw, Map: "de_mirage", DurationTicks: 1000, TickRate: 64}, ContentSHA256: content}
	if err := st.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	return id
}

// annotationEvents records the change notices a service emits.
type annotationEvents struct {
	names    []string
	matchIDs [][]int64
}

func (e *annotationEvents) emit(name string, payload any) {
	e.names = append(e.names, name)
	ids, _ := payload.(map[string]any)["matchIds"].([]int64)
	e.matchIDs = append(e.matchIDs, ids)
}

const annotationTestMarks = `[{"id":"6f1c2b3a-1111-4222-8333-444455556666","kind":"circle","layer":"default","color":"c1","center":[10,20],"radius":5}]`

// TestAnnotationServiceSaveNeedsANickname: a save with no nickname is refused as nickname_required
// before anything is stored, and the same save goes through once a nickname is set.
func TestAnnotationServiceSaveNeedsANickname(t *testing.T) {
	st := openMemStore(t)
	id := annotationTestMatch(t, st, "svc-nick", "svc-nick-hash")
	ev := &annotationEvents{}
	svc := &AnnotationService{st: st, kvs: testPrefs(t), emit: ev.emit}

	_, err := svc.SaveAnnotationRecord(id, "", 100, "a note", "[]", nil, nil)
	if err == nil || err.Error() != "nickname_required" {
		t.Fatalf("save without a nickname = %v, want nickname_required", err)
	}
	if got, _ := svc.GetMatchAnnotations(id); got.Document != nil || len(got.Records) != 0 {
		t.Fatalf("a refused save stored %+v", got)
	}
	if len(ev.names) != 0 {
		t.Fatalf("a refused save emitted %v", ev.names)
	}

	if _, err := (&AppService{kvs: svc.kvs}).SetAnnotatorNickname("Ann"); err != nil {
		t.Fatalf("SetAnnotatorNickname: %v", err)
	}
	rec, err := svc.SaveAnnotationRecord(id, "", 100, "a note", annotationTestMarks, nil, nil)
	if err != nil {
		t.Fatalf("save with a nickname: %v", err)
	}
	got, err := svc.GetMatchAnnotations(id)
	if err != nil || got.Document == nil || got.Document.AnnotatorNickname != "Ann" || len(got.Records) != 1 || got.Records[0].ID != rec.ID {
		t.Fatalf("GetMatchAnnotations = %+v, %v; want the saved record under Ann", got, err)
	}
	if len(ev.names) != 1 || ev.names[0] != annotationsChanged {
		t.Fatalf("events = %v, want one %s", ev.names, annotationsChanged)
	}
}

// TestAnnotationServiceNoticeNamesEveryCopy: a change to one copy of a demo names both copies, so
// both open views refresh; deleting the record and the document emits again.
func TestAnnotationServiceNoticeNamesEveryCopy(t *testing.T) {
	st := openMemStore(t)
	dem := annotationTestMatch(t, st, "svc-copy-dem", "svc-copy-hash")
	zst := annotationTestMatch(t, st, "svc-copy-zst", "svc-copy-hash")
	ev := &annotationEvents{}
	svc := &AnnotationService{st: st, kvs: testPrefs(t), emit: ev.emit}
	if _, err := (&AppService{kvs: svc.kvs}).SetAnnotatorNickname("Ann"); err != nil {
		t.Fatalf("SetAnnotatorNickname: %v", err)
	}

	rec, err := svc.SaveAnnotationRecord(dem, "", 5, "shared", "[]", nil, nil)
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	if err := svc.DeleteAnnotationRecord(dem, rec.ID); err != nil {
		t.Fatalf("delete record: %v", err)
	}
	if err := svc.DeleteAnnotationDocument(dem); err != nil {
		t.Fatalf("delete document: %v", err)
	}
	if len(ev.matchIDs) != 3 {
		t.Fatalf("notices = %d, want 3", len(ev.matchIDs))
	}
	for i, ids := range ev.matchIDs {
		if len(ids) != 2 || ids[0] != dem || ids[1] != zst {
			t.Errorf("notice %d names %v, want both copies %d and %d", i, ids, dem, zst)
		}
	}
	if got, err := svc.GetMatchAnnotations(zst); err != nil || got.Document != nil {
		t.Errorf("the other copy after the document delete = %+v, %v", got, err)
	}
}

// TestAnnotationServiceRefusesAnUnidentifiedMatch: a match with no content hash cannot hold
// notes, and the refusal text is the stable code the frontend matches.
func TestAnnotationServiceRefusesAnUnidentifiedMatch(t *testing.T) {
	st := openMemStore(t)
	id, err := st.CreateMatchRow("/demos/svc-raw.dem", "svc-raw", 1)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	svc := &AnnotationService{st: st, kvs: testPrefs(t)}
	if _, err := (&AppService{kvs: svc.kvs}).SetAnnotatorNickname("Ann"); err != nil {
		t.Fatalf("SetAnnotatorNickname: %v", err)
	}
	if _, err := svc.SaveAnnotationRecord(id, "", 1, "x", "[]", nil, nil); err == nil || err.Error() != "match_unidentified" {
		t.Fatalf("save on an unidentified match = %v, want match_unidentified", err)
	}
	if _, err := svc.GetMatchAnnotations(id); err == nil || err.Error() != "match_unidentified" {
		t.Fatalf("read on an unidentified match = %v, want match_unidentified", err)
	}
}
