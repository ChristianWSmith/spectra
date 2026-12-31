package main

import (
	"bytes"
	"encoding/binary"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/annotation"
)

// voiceTestWAV is a voice note of n samples in the canonical layout.
func voiceTestWAV(n int) []byte {
	data := make([]byte, 2*n)
	for i := 0; i < n; i++ {
		binary.LittleEndian.PutUint16(data[2*i:], uint16(i*7))
	}
	return append(annotation.WAVHeader(uint32(len(data))), data...)
}

// TestVoiceNoteIngestStoresAnAudioRow: a voice note is kept under its hash with kind audio, and a
// picture that is not a voice note is refused on the audio route.
func TestVoiceNoteIngestStoresAnAudioRow(t *testing.T) {
	m := newMediaService(t)
	wav := voiceTestWAV(320)
	info, err := m.IngestAudio(bytes.NewReader(wav))
	if err != nil {
		t.Fatalf("IngestAudio: %v", err)
	}
	if info.Mime != annotation.AudioMime || len(info.SHA256) != 64 {
		t.Fatalf("info = %+v", info)
	}
	row, err := m.st.AnnotationMediaOf(info.SHA256)
	if err != nil || row.Kind != "audio" || row.Size != len(wav) || row.Mime != annotation.AudioMime {
		t.Fatalf("row = %+v, %v", row, err)
	}
	if _, err := os.Stat(filepath.Join(m.dir, info.SHA256)); err != nil {
		t.Fatalf("the file is not named by its hash: %v", err)
	}
	again, err := m.IngestAudio(bytes.NewReader(wav))
	if err != nil || again.SHA256 != info.SHA256 {
		t.Fatalf("the same recording again = %+v, %v", again, err)
	}

	rec := httptest.NewRecorder()
	handleAnnotationMedia(m, rec, httptest.NewRequest(http.MethodGet, "/api/annotation-media/"+info.SHA256, nil), info.SHA256)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != annotation.AudioMime || rec.Body.Len() != len(wav) {
		t.Fatalf("serve = %d %v (%d bytes)", rec.Code, rec.Header(), rec.Body.Len())
	}

	bad := httptest.NewRecorder()
	handleAnnotationMedia(m, bad, httptest.NewRequest(http.MethodPost, "/api/annotation-media/audio", strings.NewReader("not a recording")), "audio")
	if bad.Code != http.StatusUnprocessableEntity || strings.TrimSpace(bad.Body.String()) != "audio_unreadable" {
		t.Fatalf("a non-WAV = %d %q, want 422 audio_unreadable", bad.Code, bad.Body.String())
	}
}
