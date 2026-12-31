package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/annotation"
)

// bundleRefusal reports the refusal code an error carries, or "" when it is not one.
func bundleRefusal(err error) string {
	var ref *annotation.Refusal
	if errors.As(err, &ref) {
		return ref.Code
	}
	return ""
}

// TestBundleImportReplacesOnlyWhenNewer: a bundle exported after the local document's last change
// replaces it on the loaded match; once the import has run, the same bundle is older than the
// document and is refused.
func TestBundleImportReplacesOnlyWhenNewer(t *testing.T) {
	svc, _, id, _ := bundleTestNotes(t, "import-recency")
	dest := filepath.Join(t.TempDir(), "notes.spectra-annot")
	if err := svc.ExportBundle(id, dest); err != nil {
		t.Fatalf("ExportBundle: %v", err)
	}

	preview, err := svc.PreviewBundleImport(id, dest)
	if err != nil {
		t.Fatalf("PreviewBundleImport: %v", err)
	}
	if preview.Decision != "replace" || !preview.OwnAnnotator || preview.RecordCount != 2 {
		t.Fatalf("preview = %+v, want replace of 2 records", preview)
	}
	if err := svc.CommitBundleImport(id); err != nil {
		t.Fatalf("CommitBundleImport: %v", err)
	}
	if err := svc.CommitBundleImport(id); err == nil {
		t.Fatal("a second commit of the same preview succeeded")
	}

	again, err := svc.PreviewBundleImport(id, dest)
	if err != nil {
		t.Fatalf("second PreviewBundleImport: %v", err)
	}
	if again.Decision != "older" {
		t.Fatalf("decision after the import = %q, want older", again.Decision)
	}
	err = svc.CommitBundleImport(id)
	if bundleRefusal(err) != annotation.CodeImportNotNewer {
		t.Fatalf("commit of an older bundle = %v, want import_not_newer", err)
	}
	svc.CancelBundleImport()
}

// TestBundleImportRefusesAnotherMatch: a bundle whose match hash is not the loaded match's content
// identity is refused at the preview and at the commit, and nothing is written.
func TestBundleImportRefusesAnotherMatch(t *testing.T) {
	svc, _, id, _ := bundleTestNotes(t, "import-other")
	dest := filepath.Join(t.TempDir(), "notes.spectra-annot")
	if err := svc.ExportBundle(id, dest); err != nil {
		t.Fatalf("ExportBundle: %v", err)
	}
	st2 := openMemStore(t)
	svc2 := &AnnotationService{st: st2, kvs: svc.kvs, pics: &AnnotationMediaService{st: st2, dir: t.TempDir()}}
	other := annotationTestMatch(t, st2, "import-other-demo", "some-other-hash")

	if _, err := svc2.PreviewBundleImport(other, dest); bundleRefusal(err) != annotation.CodeBundleOtherMatch {
		t.Fatalf("preview against another match = %v, want bundle_other_match", err)
	}
	if err := svc2.CommitBundleImport(other); err == nil {
		t.Fatal("a commit after a refused preview succeeded")
	}
	if orphans, _ := svc2.ListOrphanDocuments(); len(orphans) != 0 {
		t.Fatalf("a refused import left %d documents", len(orphans))
	}
	if got, _ := svc2.GetMatchAnnotations(other); got.Document != nil || len(got.Records) != 0 {
		t.Fatalf("a refused import stored notes on the match: %+v", got)
	}

	id2 := annotationTestMatch(t, st2, "import-same-demo", bundleTestHash)
	if _, err := svc2.PreviewBundleImport(id2, dest); err != nil {
		t.Fatalf("preview against the bundle's match: %v", err)
	}
	if err := svc2.CommitBundleImport(other); bundleRefusal(err) != annotation.CodeBundleOtherMatch {
		t.Fatalf("commit against another match = %v, want bundle_other_match", err)
	}
	if err := svc2.CommitBundleImport(id2); err == nil {
		t.Fatal("the pending import was kept after a refused commit")
	}
}

// TestBundleImportLandsOnTheLoadedMatch: the bundle's notes show on the match they were imported to,
// its pictures survive the sweep, and a document whose match is later removed is an orphan that
// can be deleted.
func TestBundleImportLandsOnTheLoadedMatch(t *testing.T) {
	svc, _, id, sha := bundleTestNotes(t, "import-land")
	dest := filepath.Join(t.TempDir(), "notes.spectra-annot")
	if err := svc.ExportBundle(id, dest); err != nil {
		t.Fatalf("ExportBundle: %v", err)
	}

	st2 := openMemStore(t)
	media2 := &AnnotationMediaService{st: st2, dir: t.TempDir()}
	svc2 := &AnnotationService{st: st2, kvs: svc.kvs, pics: media2}
	id2 := annotationTestMatch(t, st2, "import-land-copy", bundleTestHash)
	preview, err := svc2.PreviewBundleImport(id2, dest)
	if err != nil {
		t.Fatalf("PreviewBundleImport: %v", err)
	}
	if preview.Decision != "new" || preview.PictureCount != 1 {
		t.Fatalf("preview = %+v, want a new document with one picture", preview)
	}
	if err := svc2.CommitBundleImport(id2); err != nil {
		t.Fatalf("CommitBundleImport: %v", err)
	}
	if err := media2.Sweep(time.Now().Add(48 * time.Hour)); err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	if _, err := st2.AnnotationMediaOf(sha); err != nil {
		t.Fatalf("a referenced picture did not survive the sweep: %v", err)
	}
	if _, err := os.Stat(filepath.Join(media2.dir, sha)); err != nil {
		t.Fatalf("a referenced picture file did not survive the sweep: %v", err)
	}
	shown, err := svc2.GetMatchAnnotations(id2)
	if err != nil {
		t.Fatalf("GetMatchAnnotations: %v", err)
	}
	if len(shown.Records) != 2 {
		t.Fatalf("the match shows %d notes, want 2", len(shown.Records))
	}
	if orphans, _ := svc2.ListOrphanDocuments(); len(orphans) != 0 {
		t.Fatalf("a document with a local match is listed as an orphan")
	}

	if err := st2.DeleteMatchData(id2); err != nil {
		t.Fatalf("DeleteMatchData: %v", err)
	}
	orphans, err := svc2.ListOrphanDocuments()
	if err != nil {
		t.Fatalf("ListOrphanDocuments: %v", err)
	}
	if len(orphans) != 1 || orphans[0].RecordCount != 2 || orphans[0].MatchHash != bundleTestHash {
		t.Fatalf("orphans = %+v, want one document of 2 records", orphans)
	}
	if err := svc2.DeleteOrphanDocument(bundleTestHash, "not-a-document"); err == nil {
		t.Fatal("deleting a missing orphan succeeded")
	}
	if err := svc2.DeleteOrphanDocuments(); err != nil {
		t.Fatalf("DeleteOrphanDocuments: %v", err)
	}
	if orphans, _ := svc2.ListOrphanDocuments(); len(orphans) != 0 {
		t.Fatalf("orphans after delete-all = %d", len(orphans))
	}
}

// TestBundleImportCancelLeavesNothing: a previewed import that is cancelled writes no document, and
// there is nothing left to commit.
func TestBundleImportCancelLeavesNothing(t *testing.T) {
	svc, _, id, _ := bundleTestNotes(t, "import-cancel")
	dest := filepath.Join(t.TempDir(), "notes.spectra-annot")
	if err := svc.ExportBundle(id, dest); err != nil {
		t.Fatalf("ExportBundle: %v", err)
	}
	st2 := openMemStore(t)
	svc2 := &AnnotationService{st: st2, kvs: svc.kvs, pics: &AnnotationMediaService{st: st2, dir: t.TempDir()}}
	id2 := annotationTestMatch(t, st2, "import-cancel-copy", bundleTestHash)
	if _, err := svc2.PreviewBundleImport(id2, dest); err != nil {
		t.Fatalf("PreviewBundleImport: %v", err)
	}
	svc2.CancelBundleImport()
	if err := svc2.CommitBundleImport(id2); err == nil {
		t.Fatal("a commit after a cancel succeeded")
	}
	if got, _ := svc2.GetMatchAnnotations(id2); got.Document != nil || len(got.Records) != 0 {
		t.Fatalf("a cancelled import stored notes: %+v", got)
	}
}

// TestBundleImportTicksAreCheckedAgainstTheMatch: a bundle whose moments fall past the match's last
// tick is refused as tick_out_of_range at the commit.
func TestBundleImportTicksAreCheckedAgainstTheMatch(t *testing.T) {
	at := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	var buf bytes.Buffer
	err := annotation.WriteBundle(&buf, annotation.BundleSource{
		ProducerVersion: "test",
		ExportedAt:      at,
		MatchHash:       bundleTestHash,
		Annotator:       annotation.BundleAnnotator{UUID: "11111111-2222-4333-8444-555555555555", Nickname: "Ann"},
		Document:        annotation.BundleDocumentTimes{CreatedAt: at.Add(-time.Hour), UpdatedAt: at.Add(-time.Minute)},
		Records: []annotation.BundleRecord{{ID: "11111111-2222-4333-8444-000000000001", Tick: 3000, Commentary: "late",
			Marks: json.RawMessage("[]"), CreatedAt: at, UpdatedAt: at}},
	})
	if err != nil {
		t.Fatalf("WriteBundle: %v", err)
	}
	path := filepath.Join(t.TempDir(), "late.spectra-annot")
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	svc, _, id, _ := bundleTestNotes(t, "import-ticks")
	if _, err := svc.PreviewBundleImport(id, path); err != nil {
		t.Fatalf("PreviewBundleImport: %v", err)
	}
	if bundleRefusal(svc.CommitBundleImport(id)) != annotation.CodeTickOutOfRange {
		t.Fatal("commit with a tick past the match did not refuse as tick_out_of_range")
	}
	svc.CancelBundleImport()
}

// TestBundleImportCountsVoiceNotesApart: a voice note in the bundle is counted as a voice note, not a
// picture, and the picture stays a picture.
func TestBundleImportCountsVoiceNotesApart(t *testing.T) {
	svc, media, id, _ := bundleTestNotes(t, "import-voice")
	voice, err := media.IngestAudio(bytes.NewReader(voiceTestWAV(320)))
	if err != nil {
		t.Fatalf("IngestAudio: %v", err)
	}
	if _, err := svc.SaveAnnotationRecord(id, "", 300, "spoken", "[]", nil, []string{voice.SHA256}); err != nil {
		t.Fatalf("save voice note: %v", err)
	}
	dest := filepath.Join(t.TempDir(), "notes.spectra-annot")
	if err := svc.ExportBundle(id, dest); err != nil {
		t.Fatalf("ExportBundle: %v", err)
	}

	preview, err := svc.PreviewBundleImport(id, dest)
	if err != nil {
		t.Fatalf("PreviewBundleImport: %v", err)
	}
	defer svc.CancelBundleImport()
	if preview.PictureCount != 1 || preview.VoiceCount != 1 {
		t.Fatalf("preview pictures = %d, voices = %d; want 1 and 1", preview.PictureCount, preview.VoiceCount)
	}
}
