package integration_test

import (
	"math"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/asidecar"
	"github.com/ChristianWSmith/spectra/internal/commseg"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/thresholds"
	"github.com/ChristianWSmith/spectra/internal/zones"
)

// TestCommSegmentsGolden pins the talk segments of the golden demo: every delivered chunk
// lands in exactly one segment (all ten speakers are playing participants, no caster), so the
// segments' chunk counts sum to the 121,900 delivered chunks. The segment count is the first
// measured value of VOICE_SILENCE_TICKS on de_cache.
func TestCommSegmentsGolden(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping golden-demo parse in -short mode")
	}
	if skip, reason := shouldSkip(demoPath); skip {
		t.Skip(reason)
	}
	matchDir := t.TempDir()
	aw := asidecar.NewWriter(matchDir)
	em := parseDemoWithVoice(t, &voiceRecorder{}, aw)
	if _, err := aw.Close(); err != nil {
		t.Fatalf("analysis close: %v", err)
	}
	r, err := asidecar.Open(matchDir)
	if err != nil {
		t.Fatalf("open analysis sidecar: %v", err)
	}
	voice, err := r.Voice(math.MinInt32, math.MaxInt32)
	if err != nil {
		t.Fatalf("read voice section: %v", err)
	}
	ticks, err := r.RawTicks(math.MinInt32, math.MaxInt32)
	if err != nil {
		t.Fatalf("read tick samples: %v", err)
	}
	players := map[uint64]bool{}
	for _, tf := range ticks {
		for _, s := range tf.Samples {
			players[s.SteamID] = true
		}
	}
	rounds := make([]models.Round, len(em.Rounds))
	copy(rounds, em.Rounds)

	start := time.Now()
	segs, err := commseg.Group(voice, rounds, players, thresholds.VoiceSilenceTicks)
	if err != nil {
		t.Fatalf("Group: %v", err)
	}
	elapsed := time.Since(start)

	// Every segment gets a positional anchor from the counted ticks, and each one is one of the
	// three statuses. The counts are logged, not pinned: no zone set is loaded here.
	anchored, err := commseg.Anchor(segs, rounds, ticks, int(math.Round(em.Match.TickRate)), zones.NewResolver(nil, nil), nil)
	if err != nil {
		t.Fatalf("Anchor: %v", err)
	}
	status := map[string]int{}
	for _, s := range anchored {
		status[s.PosStatus]++
	}
	if len(anchored) != len(segs) || status[models.PosSampled]+status[models.PosDead]+status[models.PosNoSample] != len(segs) {
		t.Errorf("anchored %d of %d segments, statuses %v", len(anchored), len(segs), status)
	}
	t.Logf("golden talk anchors: sampled %d, dead %d, no_sample %d", status[models.PosSampled], status[models.PosDead], status[models.PosNoSample])

	chunks := 0
	speakers := map[string]bool{}
	for _, s := range segs {
		chunks += s.ChunkCount
		speakers[s.SteamID] = true
	}
	if chunks != 121900 {
		t.Errorf("segment chunk total = %d, want 121900 (every delivered chunk)", chunks)
	}
	if len(speakers) != 10 {
		t.Errorf("segment speakers = %d, want 10", len(speakers))
	}
	t.Logf("golden talk segments: %d segments, %d chunks, %d speakers, grouping %s", len(segs), chunks, len(speakers), elapsed)
}
