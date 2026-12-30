package integration_test

import (
	"bytes"
	"cmp"
	"io"
	"math"
	"os"
	"reflect"
	"slices"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/asidecar"
	"github.com/ChristianWSmith/spectra/internal/extract"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/klauspost/compress/zstd"
)

// voiceRecorder is the replay voice sink: it keeps every delivered chunk's fact
// fields (never the payload), in delivery order.
type voiceRecorder struct {
	chunks []extract.VoiceFact
}

func (s *voiceRecorder) Add(c extract.VoiceChunk) error {
	s.chunks = append(s.chunks, extract.VoiceFact{Tick: int32(c.Tick), Speaker: c.XUID, Caster: c.Caster, Section: c.Section})
	return nil
}

// expectedVoiceLayout is the analysis section's stored order applied to the replay
// chunks: speakers in first-appearance order, each stable-sorted by tick.
func expectedVoiceLayout(chunks []extract.VoiceFact) []extract.VoiceFact {
	var speakers []uint64
	groups := map[uint64][]extract.VoiceFact{}
	for _, c := range chunks {
		if _, ok := groups[c.Speaker]; !ok {
			speakers = append(speakers, c.Speaker)
		}
		groups[c.Speaker] = append(groups[c.Speaker], c)
	}
	var out []extract.VoiceFact
	for _, sp := range speakers {
		g := groups[sp]
		slices.SortStableFunc(g, func(a, b extract.VoiceFact) int { return cmp.Compare(a.Tick, b.Tick) })
		out = append(out, g...)
	}
	return out
}

// TestVoiceAnalysisGolden parses the golden de_cache demo with the replay voice sink and the
// analysis capture attached. It checks that the analysis voice section holds the same chunks as
// the replay index, chunk for chunk (the stored layout of the same gate-passed stream), and pins
// the counts: 121,900 chunks, 10 speakers, 0 casters, and the match's voice status present.
func TestVoiceAnalysisGolden(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping golden-demo parse in -short mode")
	}
	if skip, reason := shouldSkip(demoPath); skip {
		t.Skip(reason)
	}
	matchDir := t.TempDir()
	aw := asidecar.NewWriter(matchDir)
	replay := &voiceRecorder{}
	parseDemoWithVoice(t, replay, aw)
	if _, err := aw.Close(); err != nil {
		t.Fatalf("analysis close: %v", err)
	}

	r, err := asidecar.Open(matchDir)
	if err != nil {
		t.Fatalf("open analysis sidecar: %v", err)
	}
	got, err := r.Voice(math.MinInt32, math.MaxInt32)
	if err != nil {
		t.Fatalf("read voice section: %v", err)
	}
	if want := expectedVoiceLayout(replay.chunks); !reflect.DeepEqual(got, want) {
		t.Fatalf("analysis voice section differs from the replay chunks (got %d facts, replay delivered %d)", len(got), len(replay.chunks))
	}

	speakers := map[uint64]bool{}
	casters := 0
	for _, f := range got {
		speakers[f.Speaker] = true
		if f.Caster {
			casters++
		}
	}
	if len(got) != 121900 {
		t.Errorf("analysis voice facts = %d, want 121900 (post-gate)", len(got))
	}
	if len(speakers) != 10 {
		t.Errorf("analysis speakers = %d, want 10", len(speakers))
	}
	if casters != 0 {
		t.Errorf("analysis caster facts = %d, want 0", casters)
	}
}

// TestVoiceStatusGolden pins the match's voice provenance on the golden demo: the raw message
// count covers every delivered chunk, and the status is present.
func TestVoiceStatusGolden(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping golden-demo parse in -short mode")
	}
	if skip, reason := shouldSkip(demoPath); skip {
		t.Skip(reason)
	}
	em := parseDemoWithVoice(t, &voiceRecorder{}, nil)
	v := em.Voice
	if v.Status != models.VoicePresent {
		t.Errorf("voice status = %q, want present", v.Status)
	}
	if v.Chunks != 121900 || v.Speakers != 10 || v.Casters != 0 {
		t.Errorf("voice counts = %+v, want 121900 chunks, 10 speakers, 0 casters", v)
	}
	if v.VoiceMessages < v.Chunks {
		t.Errorf("raw voice messages %d below the delivered chunks %d", v.VoiceMessages, v.Chunks)
	}
	t.Logf("golden voice provenance: %+v", v)
}

// parseDemoWithVoice parses the golden demo with the given replay voice sink and (optionally)
// the analysis sink, and returns the extract output.
func parseDemoWithVoice(t *testing.T, voice extract.VoiceSink, analysis extract.AnalysisSink) *models.ExtractedMatch {
	t.Helper()
	f, err := os.Open(demoPath) //nolint:gosec // fixed repo-root golden demo
	if err != nil {
		t.Fatalf("open golden demo: %v", err)
	}
	defer func() { _ = f.Close() }()
	head := make([]byte, len(zstdMagic))
	if _, err := io.ReadFull(f, head); err != nil {
		t.Fatalf("sniff demo magic: %v", err)
	}
	var reader io.Reader = io.MultiReader(bytes.NewReader(head), f)
	if bytes.Equal(head, zstdMagic[:]) {
		zr, zerr := zstd.NewReader(reader)
		if zerr != nil {
			t.Fatalf("zstd.NewReader: %v", zerr)
		}
		defer zr.Close()
		reader = zr
	}
	opts := extract.ParseOptions{Voice: voice}
	if analysis != nil {
		opts.Analysis = analysis
	}
	em, err := extract.Parse(t.Context(), reader, opts)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	return em
}
