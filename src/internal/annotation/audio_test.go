package annotation

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// testVoiceNote is a voice note of n samples: the canonical header and a ramp of samples.
func testVoiceNote(n int) []byte {
	data := make([]byte, 2*n)
	for i := 0; i < n; i++ {
		binary.LittleEndian.PutUint16(data[2*i:], uint16(i))
	}
	return append(WAVHeader(uint32(len(data))), data...)
}

func TestCheckWAVAcceptsTheCanonicalLayout(t *testing.T) {
	wav := testVoiceNote(3)
	got, err := CheckWAV(wav[:WAVHeaderSize], int64(len(wav)))
	if err != nil {
		t.Fatalf("CheckWAV: %v", err)
	}
	if got != 3 {
		t.Errorf("samples = %d, want 3", got)
	}
	if n, err := CheckWAV(WAVHeader(0), WAVHeaderSize); err != nil || n != 0 {
		t.Errorf("empty recording = %d, %v; want 0, nil", n, err)
	}
}

func TestCheckWAVRefusesOtherLayoutsAndSizes(t *testing.T) {
	good := testVoiceNote(4)
	mutate := func(f func(b []byte)) []byte {
		b := append([]byte(nil), good...)
		f(b)
		return b
	}
	cases := map[string]struct {
		file []byte
		size int64
	}{
		"sample rate 44100": {mutate(func(b []byte) { binary.LittleEndian.PutUint32(b[24:28], 44100) }), int64(len(good))},
		"stereo":            {mutate(func(b []byte) { binary.LittleEndian.PutUint16(b[22:24], 2) }), int64(len(good))},
		"8-bit":             {mutate(func(b []byte) { binary.LittleEndian.PutUint16(b[34:36], 8) }), int64(len(good))},
		"not a RIFF file":   {mutate(func(b []byte) { copy(b[0:4], "JUNK") }), int64(len(good))},
		"RIFF size wrong":   {mutate(func(b []byte) { binary.LittleEndian.PutUint32(b[4:8], 99) }), int64(len(good))},
		"data size wrong":   {mutate(func(b []byte) { binary.LittleEndian.PutUint32(b[40:44], 6) }), int64(len(good))},
		"truncated file":    {good[:len(good)-2], int64(len(good) - 2)},
		"trailing bytes":    {append(append([]byte(nil), good...), 0, 0), int64(len(good) + 2)},
		"odd data length":   {append(WAVHeader(3), 1, 2, 3), 47},
		"shorter than head": {good[:10], 10},
	}
	for name, c := range cases {
		if _, err := CheckWAV(c.file[:min(len(c.file), WAVHeaderSize)], c.size); refusalOf(err) != CodeAudioUnreadable {
			t.Errorf("%s: err = %v, want audio_unreadable", name, err)
		}
	}
}

// TestStageBundleKeepsVoiceNotes: a voice note in a bundle stages as audio, byte for byte, and its
// record holds it in the audio list; a picture entry that a record names as audio is refused.
func TestStageBundleKeepsVoiceNotes(t *testing.T) {
	voice := testVoiceNote(160)
	sum := sha256.Sum256(voice)
	sha := hex.EncodeToString(sum[:])
	at := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	src := BundleSource{
		ProducerVersion: "test",
		ExportedAt:      at,
		MatchHash:       bundleTestMatchHash,
		Annotator:       BundleAnnotator{UUID: "11111111-2222-4333-8444-555555555555", Nickname: "Ann"},
		Document:        BundleDocumentTimes{CreatedAt: at.Add(-time.Hour), UpdatedAt: at.Add(-time.Minute)},
		Records: []BundleRecord{
			{ID: "11111111-2222-4333-8444-000000000001", Tick: 1200,
				Audio: []BundleImage{{SHA256: sha, Mime: AudioMime}}, CreatedAt: at, UpdatedAt: at},
		},
		OpenMedia: func(string) (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(voice)), nil },
	}
	var buf bytes.Buffer
	if err := WriteBundle(&buf, src); err != nil {
		t.Fatalf("WriteBundle: %v", err)
	}
	path := filepath.Join(t.TempDir(), "notes.spectra-annot")
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	b, err := StageBundle(path, dir)
	if err != nil {
		t.Fatalf("StageBundle: %v", err)
	}
	if len(b.Pictures) != 1 || b.Pictures[0].Kind != "audio" || b.Pictures[0].SHA256 != sha {
		t.Fatalf("pictures = %+v, want one audio file named %s", b.Pictures, sha)
	}
	if got := b.Records[0].Audio; len(got) != 1 || got[0] != sha || len(b.Records[0].Images) != 0 {
		t.Errorf("record audio = %v images = %v", got, b.Records[0].Images)
	}
	kept, err := os.ReadFile(filepath.Join(dir, sha))
	if err != nil || !bytes.Equal(kept, voice) {
		t.Errorf("staged bytes differ from the voice note (err %v)", err)
	}
}

// A voice note's length comes from its size alone: the data after the header at 16 kHz, 16-bit mono.
func TestAudioSecondsReadsTheLengthFromTheSize(t *testing.T) {
	if got := AudioSeconds(WAVHeaderSize); got != 0 {
		t.Fatalf("a header with no data is 0 seconds, got %v", got)
	}
	if got := AudioSeconds(WAVHeaderSize + 32000); got != 1 {
		t.Fatalf("one second of audio, got %v", got)
	}
	if got := AudioSeconds(WAVHeaderSize + 7*32000); got != 7 {
		t.Fatalf("seven seconds of audio, got %v", got)
	}
	if got := AudioSeconds(10); got != 0 {
		t.Fatalf("a file shorter than its header is 0 seconds, got %v", got)
	}
}
