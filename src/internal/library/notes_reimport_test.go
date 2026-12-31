package library

import (
	"strings"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// waitImportedMatch runs one job through the importer's real queue and returns its match id.
func waitImportedMatch(t *testing.T, st *store.Store, ids []int64) int64 {
	t.Helper()
	if len(ids) != 1 {
		t.Fatalf("Enqueue returned %d ids, want 1", len(ids))
	}
	job := waitStatus(t, st, ids[0], models.JobDone)
	if job.MatchID == 0 {
		t.Fatal("job has no match link")
	}
	return job.MatchID
}

// TestReimportRoutesKeepTheNotes: a note with a picture on an imported demo survives every route
// that brings the same demo through the import again: the same file enqueued again, and a reprocess
// (the reparse, which re-runs the extraction and the analysis into the same match row). Only the
// user's delete of the match removes notes, and none of these routes calls it. The picture survives
// the sweep that runs after each route, with its file on disk.
func TestReimportRoutesKeepTheNotes(t *testing.T) {
	im, st := newTestImporter(t, fakeParse)
	path := writeDemo(t, "keep-notes.dem", "not-really-a-demo")
	matchID := waitImportedMatch(t, st, im.Enqueue([]string{path}))
	hash, err := st.ContentSHA256(matchID)
	if err != nil {
		t.Fatalf("ContentSHA256: %v", err)
	}

	// The picture row the note references (the sweep's candidates are the unreferenced rows only).
	picture := strings.Repeat("ab", 32)
	if err := st.PutAnnotationMedia(store.AnnotationMedia{SHA256: picture, Kind: "image", Mime: "image/png", Size: 10, Width: 4, Height: 4}, time.Now()); err != nil {
		t.Fatalf("PutAnnotationMedia: %v", err)
	}
	if _, err := st.SaveAnnotationRecord(store.AnnotationSave{MatchID: matchID, AnnotatorUUID: "uuid-keep", Nickname: "Ann",
		Tick: 0, Commentary: "keep me", MarksJSON: "[]", Images: []string{picture}}); err != nil {
		t.Fatalf("SaveAnnotationRecord: %v", err)
	}

	assertKept := func(route string) {
		t.Helper()
		_, recs, err := st.AnnotationsOf(matchID, "uuid-keep")
		if err != nil || len(recs) != 1 || recs[0].Commentary != "keep me" || len(recs[0].Images) != 1 {
			t.Fatalf("%s: notes after the route = %+v, %v; want the note with its picture", route, recs, err)
		}
		// The sweep removes only unreferenced pictures past their grace: this one must not be a candidate.
		cands, err := st.UnreferencedMediaBefore(time.Now().Add(48 * time.Hour))
		if err != nil {
			t.Fatalf("%s: UnreferencedMediaBefore: %v", route, err)
		}
		for _, c := range cands {
			if c == picture {
				t.Fatalf("%s: the referenced picture is a sweep candidate", route)
			}
		}
		if _, err := st.AnnotationMediaOf(picture); err != nil {
			t.Fatalf("%s: the picture row is gone: %v", route, err)
		}
	}

	// Route 1: the same file imported again.
	// The same file is refused as already imported (the match row is untouched); the refusal must not
	// take the notes with it.
	ids := im.Enqueue([]string{path})
	if len(ids) != 1 {
		t.Fatalf("Enqueue returned %d ids, want 1", len(ids))
	}
	refused := waitStatus(t, st, ids[0], models.JobFailed)
	if !strings.Contains(refused.Error, "already imported (match 1)") {
		t.Fatalf("re-enqueue error = %q; want already imported (match %d)", refused.Error, matchID)
	}
	if got, err := st.ContentSHA256(matchID); err != nil || got != hash {
		t.Fatalf("identity after the refused import = %q, %v; want %q", got, err, hash)
	}
	assertKept("same file enqueued again (refused as already imported)")

	// Route 2: reprocess (reparse and re-analysis of the stored match row).
	if _, err := im.Reprocess(matchID); err != nil {
		t.Fatalf("Reprocess: %v", err)
	}
	waitStatus(t, st, latestJobFor(t, st, matchID), models.JobDone)
	assertKept("reprocess")
}

// latestJobFor returns the id of the newest job linked to the match.
func latestJobFor(t *testing.T, st *store.Store, matchID int64) int64 {
	t.Helper()
	jobs, err := st.ListJobs()
	if err != nil {
		t.Fatalf("ListJobs: %v", err)
	}
	for _, j := range jobs {
		if j.MatchID == matchID {
			return j.ID
		}
	}
	t.Fatalf("no job linked to match %d", matchID)
	return 0
}
