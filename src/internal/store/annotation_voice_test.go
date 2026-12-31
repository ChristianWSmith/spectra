package store

import (
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/annotation"
)

// putVoice records a voice note created at created.
func putVoice(t *testing.T, s *Store, h string, created time.Time) {
	t.Helper()
	if err := s.PutAnnotationMedia(AnnotationMedia{SHA256: h, Kind: "audio", Mime: annotation.AudioMime, Size: 64}, created); err != nil {
		t.Fatalf("PutAnnotationMedia: %v", err)
	}
}

// TestVoiceNotesSaveWithTheirRecord: a note holds its voice notes apart from its pictures, in
// order; a note with only a voice note is not empty; a picture slot names a picture only.
func TestVoiceNotesSaveWithTheirRecord(t *testing.T) {
	s := openMem(t)
	id := annotatedMatch(t, s, "voice-refs", "hash-voice-refs")
	a, b := mediaHash('a'), mediaHash('b')
	putVoice(t, s, a, nowMicro())
	putVoice(t, s, b, nowMicro())
	putMedia(t, s, mediaHash('c'), nowMicro())

	only := saveRec(id, 10, "", "")
	only.Audio = []string{a, b}
	rec, err := s.SaveAnnotationRecord(only)
	if err != nil {
		t.Fatalf("voice-only save: %v", err)
	}
	_, recs, err := s.AnnotationsOf(id, "uuid-a")
	if err != nil || len(recs) != 1 || len(recs[0].Audio) != 2 || recs[0].Audio[0].SHA256 != a || recs[0].Audio[1].SHA256 != b {
		t.Fatalf("voice notes after save: %+v, %v; want a then b", recs, err)
	}
	if len(recs[0].Images) != 0 || recs[0].Audio[0].Mime != annotation.AudioMime {
		t.Fatalf("shape = images %v audio %+v", recs[0].Images, recs[0].Audio[0])
	}

	mixed := withImages(saveRec(id, 10, "", ""), mediaHash('c'))
	mixed.Audio = []string{b}
	mixed.RecordID = rec.ID
	if _, err := s.SaveAnnotationRecord(mixed); err != nil {
		t.Fatalf("mixed edit: %v", err)
	}
	_, recs, _ = s.AnnotationsOf(id, "uuid-a")
	if len(recs[0].Audio) != 1 || len(recs[0].Images) != 1 {
		t.Fatalf("after the edit: images %v audio %v", recs[0].Images, recs[0].Audio)
	}

	wrong := saveRec(id, 11, "x", "")
	wrong.Images = []string{a}
	if _, err := s.SaveAnnotationRecord(wrong); refusalCode(err) != annotation.CodeImageNotFound {
		t.Fatalf("a voice note in a picture slot = %v, want image_not_found", err)
	}
	missing := saveRec(id, 11, "", "")
	missing.Audio = []string{mediaHash('d')}
	if _, err := s.SaveAnnotationRecord(missing); refusalCode(err) != annotation.CodeAudioNotFound {
		t.Fatalf("a missing voice note = %v, want audio_not_found", err)
	}
}
