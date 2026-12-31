package main

import (
	"testing"

	"github.com/ChristianWSmith/spectra/internal/store"
)

// TestReplayTrashRemovesOneOtherSet: another annotator's set on a match is removed by the service's
// DeleteOtherAnnotationDocument (the replay's "Delete these notes"), for every copy of the demo, and
// the signed-in install's own notes stay.
func TestReplayTrashRemovesOneOtherSet(t *testing.T) {
	st := openMemStore(t)
	dem := annotationTestMatch(t, st, "trash-dem", "trash-hash")
	zst := annotationTestMatch(t, st, "trash-zst", "trash-hash")
	ev := &annotationEvents{}
	svc := &AnnotationService{st: st, kvs: testPrefs(t), emit: ev.emit}
	if _, err := (&AppService{kvs: svc.kvs}).SetAnnotatorNickname("Ann"); err != nil {
		t.Fatalf("SetAnnotatorNickname: %v", err)
	}
	if _, err := svc.SaveAnnotationRecord(dem, "", 5, "mine", "[]", nil, nil); err != nil {
		t.Fatalf("own save: %v", err)
	}
	for _, uuid := range []string{"uuid-bea", "uuid-cy"} {
		if _, err := st.SaveAnnotationRecord(store.AnnotationSave{MatchID: dem, AnnotatorUUID: uuid, Nickname: uuid, Tick: 9, Commentary: "theirs", MarksJSON: "[]"}); err != nil {
			t.Fatalf("foreign save %s: %v", uuid, err)
		}
	}
	got, err := svc.GetMatchAnnotations(zst)
	if err != nil || len(got.Others) != 2 {
		t.Fatalf("before the trash: %d other sets, %v; want 2", len(got.Others), err)
	}

	if err := svc.DeleteOtherAnnotationDocument(zst, "uuid-bea"); err != nil {
		t.Fatalf("DeleteOtherAnnotationDocument: %v", err)
	}
	got, err = svc.GetMatchAnnotations(dem)
	if err != nil || len(got.Others) != 1 || got.Others[0].Document.AnnotatorUUID != "uuid-cy" {
		t.Fatalf("after the trash: %+v, %v; want only uuid-cy's set", got.Others, err)
	}
	if len(got.Records) != 1 || got.Records[0].Commentary != "mine" {
		t.Fatalf("own notes after the trash = %+v, want the one saved note", got.Records)
	}
	if err := svc.DeleteOtherAnnotationDocument(dem, "uuid-cy"); err != nil {
		t.Fatalf("second trash: %v", err)
	}
	if got, _ := svc.GetMatchAnnotations(zst); len(got.Others) != 0 || len(got.Records) != 1 {
		t.Fatalf("after both trashes: others %d, own %d; want 0 and 1", len(got.Others), len(got.Records))
	}
	if err := svc.DeleteOtherAnnotationDocument(dem, "uuid-bea"); err == nil {
		t.Fatal("trashing a set that is already gone succeeded")
	}
}
