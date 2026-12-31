package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/annotation"
)

// TestBundleImportReplacesOnlyWhenNewer: a bundle exported after the local document's last change
// replaces it; once the import has run, the same bundle is older than the document and is refused.
func TestBundleImportReplacesOnlyWhenNewer(t *testing.T) {
	svc, _, id, _ := bundleTestNotes(t, "import-recency")
	dest := filepath.Join(t.TempDir(), "notes.spectra-annot")
	if err := svc.ExportBundle(id, dest); err != nil {
		t.Fatalf("ExportBundle: %v", err)
	}

	preview, err := svc.PreviewBundleImport(dest)
	if err != nil {
		t.Fatalf("PreviewBundleImport: %v", err)
	}
	if preview.Decision != "replace" || !preview.OwnAnnotator || preview.RecordCount != 2 || preview.MatchCount != 1 {
		t.Fatalf("preview = %+v, want replace of 2 records on 1 match", preview)
	}
	if err := svc.CommitBundleImport(); err != nil {
		t.Fatalf("CommitBundleImport: %v", err)
	}
	if err := svc.CommitBundleImport(); err == nil {
		t.Fatal("a second commit of the same preview succeeded")
	}

	again, err := svc.PreviewBundleImport(dest)
	if err != nil {
		t.Fatalf("second PreviewBundleImport: %v", err)
	}
	if again.Decision != "older" {
		t.Fatalf("decision after the import = %q, want older", again.Decision)
	}
	err = svc.CommitBundleImport()
	var ref *annotation.Refusal
	if !errors.As(err, &ref) || ref.Code != annotation.CodeImportNotNewer {
		t.Fatalf("commit of an older bundle = %v, want import_not_newer", err)
	}
	svc.CancelBundleImport()
}

// TestBundleImportOrphanAppearsWhenItsMatchIsImported: a bundle for a match this install does not
// have is kept as an orphan, its pictures survive the sweep, and the notes show on the match once
// the match is imported (the same install, so the same annotator).
func TestBundleImportOrphanAppearsWhenItsMatchIsImported(t *testing.T) {
	svc, _, id, sha := bundleTestNotes(t, "import-orphan")
	dest := filepath.Join(t.TempDir(), "notes.spectra-annot")
	if err := svc.ExportBundle(id, dest); err != nil {
		t.Fatalf("ExportBundle: %v", err)
	}

	st2 := openMemStore(t)
	media2 := &AnnotationMediaService{st: st2, dir: t.TempDir()}
	svc2 := &AnnotationService{st: st2, kvs: svc.kvs, pics: media2}
	preview, err := svc2.PreviewBundleImport(dest)
	if err != nil {
		t.Fatalf("PreviewBundleImport: %v", err)
	}
	if preview.Decision != "new" || preview.MatchCount != 0 || preview.PictureCount != 1 {
		t.Fatalf("preview = %+v, want a new orphan with one picture", preview)
	}
	if err := svc2.CommitBundleImport(); err != nil {
		t.Fatalf("CommitBundleImport: %v", err)
	}
	orphans, err := svc2.ListOrphanDocuments()
	if err != nil {
		t.Fatalf("ListOrphanDocuments: %v", err)
	}
	if len(orphans) != 1 || orphans[0].RecordCount != 2 || orphans[0].MatchHash != bundleTestHash {
		t.Fatalf("orphans = %+v, want one document of 2 records", orphans)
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

	id2 := annotationTestMatch(t, st2, "import-orphan-later", bundleTestHash)
	shown, err := svc2.GetMatchAnnotations(id2)
	if err != nil {
		t.Fatalf("GetMatchAnnotations: %v", err)
	}
	if len(shown.Records) != 2 {
		t.Fatalf("the imported match shows %d notes, want 2", len(shown.Records))
	}
	if orphans, _ := svc2.ListOrphanDocuments(); len(orphans) != 0 {
		t.Fatalf("a document with a local match is still listed as an orphan")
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
	if _, err := svc2.PreviewBundleImport(dest); err != nil {
		t.Fatalf("PreviewBundleImport: %v", err)
	}
	svc2.CancelBundleImport()
	if err := svc2.CommitBundleImport(); err == nil {
		t.Fatal("a commit after a cancel succeeded")
	}
	if orphans, _ := svc2.ListOrphanDocuments(); len(orphans) != 0 {
		t.Fatalf("a cancelled import left %d documents", len(orphans))
	}
}

// TestDeleteOrphanDocumentsRemovesOnlyOrphans: deleting a missing orphan is refused, and delete-all
// removes the orphan.
func TestDeleteOrphanDocumentsRemovesOnlyOrphans(t *testing.T) {
	svc, _, id, _ := bundleTestNotes(t, "import-delete")
	dest := filepath.Join(t.TempDir(), "notes.spectra-annot")
	if err := svc.ExportBundle(id, dest); err != nil {
		t.Fatalf("ExportBundle: %v", err)
	}
	st2 := openMemStore(t)
	svc2 := &AnnotationService{st: st2, kvs: svc.kvs, pics: &AnnotationMediaService{st: st2, dir: t.TempDir()}}
	if _, err := svc2.PreviewBundleImport(dest); err != nil {
		t.Fatalf("PreviewBundleImport: %v", err)
	}
	if err := svc2.CommitBundleImport(); err != nil {
		t.Fatalf("CommitBundleImport: %v", err)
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
