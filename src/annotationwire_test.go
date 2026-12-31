package main

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// annotationSaveWireID is the method id the frontend binding sends for SaveAnnotationRecord
// (frontend/bindings/.../annotationservice.js). The test calls it the way the webview does.
const annotationSaveWireID = 2288936949

// wireCall binds svc the way the app does and calls the method by the id the frontend sends,
// with the arguments as the webview JSON-encodes them.
func wireCall(t *testing.T, svc *AnnotationService, id uint32, args ...any) (any, error) {
	t.Helper()
	if application.Get() == nil {
		application.New(application.Options{Name: "spectra-test"})
	}
	// The app's generator names the package "main"; the test binary's path differs, so the
	// frontend's id is registered for the method here.
	application.RegisterBindingMethodID((*AnnotationService).SaveAnnotationRecord, id)
	defer application.UnregisterBindingMethodID((*AnnotationService).SaveAnnotationRecord)
	b := application.NewBindings(func(err error) []byte {
		out, _ := json.Marshal(map[string]string{"message": err.Error()})
		return out
	}, nil)
	if err := b.Add(application.NewService(svc)); err != nil {
		t.Fatalf("bind: %v", err)
	}
	m := b.GetByID(id)
	if m == nil {
		t.Fatalf("no bound method for id %d: the frontend binding is stale", id)
	}
	raw := make([]json.RawMessage, len(args))
	for i, a := range args {
		v, err := json.Marshal(a)
		if err != nil {
			t.Fatalf("arg %d: %v", i, err)
		}
		raw[i] = v
	}
	return m.Call(context.Background(), raw)
}

// TestSaveAnnotationRecordWireArguments: a save from the webview, with the arguments
// services.js sends (match id, record id, tick, commentary, marks text, pictures, voice notes),
// reaches SaveAnnotationRecord and is stored. Without a nickname it is refused as
// nickname_required, the code the frontend matches to ask for one.
func TestSaveAnnotationRecordWireArguments(t *testing.T) {
	st := openMemStore(t)
	id := annotationTestMatch(t, st, "wire-save", "wire-save-hash")
	ev := &annotationEvents{}
	svc := &AnnotationService{st: st, kvs: testPrefs(t), emit: ev.emit}
	args := []any{id, "", 100, "a note", "[]", []string{}, []string{}}

	_, err := wireCall(t, svc, annotationSaveWireID, args...)
	if err == nil || err.Error() != "nickname_required" {
		t.Fatalf("wire save without a nickname = %v, want nickname_required", err)
	}

	if _, err := (&AppService{kvs: svc.kvs}).SetAnnotatorNickname("Ann"); err != nil {
		t.Fatalf("SetAnnotatorNickname: %v", err)
	}
	if _, err := wireCall(t, svc, annotationSaveWireID, args...); err != nil {
		t.Fatalf("wire save with a nickname: %v", err)
	}
	if got, _ := svc.GetMatchAnnotations(id); len(got.Records) != 1 {
		t.Fatalf("the wire save stored %d records, want 1", len(got.Records))
	}
}
