package extract

import (
	"context"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/doorrule"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/smokerule"
)

// recordingSmokeVoxSink keeps one parse's captured journal batch: the raw
// facts the analysis sink receives, paired the way analysis pairs them.
type recordingSmokeVoxSink struct {
	recs []smokerule.SmokeVoxRecord
}

func (s *recordingSmokeVoxSink) AddFrame(int32, []PositionPlayer) error         { return nil }
func (s *recordingSmokeVoxSink) AddTicks(int32, int, []models.TickSample) error { return nil }
func (s *recordingSmokeVoxSink) AddDoorFacts(doorrule.Facts) error              { return nil }
func (s *recordingSmokeVoxSink) AddVoice(VoiceFact) error                       { return nil }

func (s *recordingSmokeVoxSink) AddSmokeFacts(f smokerule.Facts) error {
	s.recs = append(s.recs, smokerule.Pair(f.Gens, f.Dets, f.Exps)...)
	return nil
}

// Characterization of the voxel-journal capture (smokevox.go) on golden
// de_cache:
//
//   - every captured journal's log walks exactly under the frame layout
//     TestGoldenSmokeVoxelFormat pinned (decodeVoxFrameList), opens with
//     the 40–44 cell seed list, and is non-empty;
//   - detonation pairing produced a tick and position for every record;
//   - wiring the sink leaves the stored rows byte-identical (the
//     grenade-row digest pin — both sidecar streams ride one FrameDone
//     block, so a capture must not perturb the rows);
//   - the capture's sizes are reported (the storage-contract note:
//     golden's 127 smokes ≈ 335 KB raw).
//
// Skips in -short and when the golden demo is absent or an LFS pointer.
// No network.
func TestGoldenSmokeVoxelCapture(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping golden-demo parse in -short mode")
	}
	sink := &recordingSmokeVoxSink{}
	m, err := Parse(context.Background(), openGoldenDemo(t), ParseOptions{Analysis: sink})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}

	// Characterization first: the stored rows are untouched by the
	// journal capture (the same digest pin the fire-cell stream holds).
	digest, _ := grenadeRowDigest(m)
	if digest != grenadeRowDigestPin {
		t.Errorf("grenade rows changed with the smoke voxel sink wired:\n got %s\nwant %s",
			digest, grenadeRowDigestPin)
	}

	if len(sink.recs) == 0 {
		t.Fatal("no smoke journals captured")
	}
	total := 0
	minFrames, maxFrames := int(^uint(0)>>1), 0
	for i, r := range sink.recs {
		if len(r.Log) == 0 {
			t.Errorf("journal %d (entity %d): empty log", i, r.Entity)
			continue
		}
		if r.DetTick <= 0 {
			t.Errorf("journal %d (entity %d): no detonation tick", i, r.Entity)
		}
		if r.Round <= 0 {
			t.Errorf("journal %d (entity %d): round %d outside the counted rounds", i, r.Entity, r.Round)
		}
		frames, err := decodeVoxFrameList(r.Log, len(r.Log))
		if err != nil {
			t.Errorf("journal %d (entity %d): frame decode: %v", i, r.Entity, err)
			continue
		}
		if len(frames) < minFrames {
			minFrames = len(frames)
		}
		if len(frames) > maxFrames {
			maxFrames = len(frames)
		}
		if len(frames) == 0 || len(frames[0].cells) < 40 || len(frames[0].cells) > 44 {
			n := -1
			if len(frames) > 0 {
				n = len(frames[0].cells)
			}
			t.Errorf("journal %d (entity %d): seed list has %d cells, want 40–44 at frame 0", i, r.Entity, n)
		}
		total += len(r.Log)
	}
	t.Logf("captured %d journals, %d bytes raw (avg %d), frames [%d, %d]",
		len(sink.recs), total, total/len(sink.recs), minFrames, maxFrames)
	// Storage sanity band: r11 sized golden's whole pool at ≈335 KB raw
	// (≈2.6 KB per smoke) — a capture far off that means the wrong bytes
	// were kept (a frozen buffer, or the whole 3072-slot array per read).
	per := total / len(sink.recs)
	if per < 1000 || per > 8000 {
		t.Errorf("avg journal %d bytes, want 1000–8000 (the pinned ~2.6 KB)", per)
	}
}
