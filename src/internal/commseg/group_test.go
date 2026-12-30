package commseg

import (
	"errors"
	"reflect"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/asidecar"
	"github.com/ChristianWSmith/spectra/internal/models"
)

const testSilence = 32

// two rounds: round 1 starts at tick 0, round 2 at tick 1000.
var testRounds = []models.Round{{Number: 1, StartTick: 0}, {Number: 2, StartTick: 1000}}

var testPlayers = map[uint64]bool{7: true, 8: true}

func fact(tick int32, speaker uint64) asidecar.VoiceFact {
	return asidecar.VoiceFact{Tick: tick, Speaker: speaker}
}

func seg(round int, speaker string, start, end, chunks int) models.CommSegment {
	return models.CommSegment{Round: round, SteamID: speaker, StartTick: start, EndTick: end, ChunkCount: chunks}
}

func mustGroup(t *testing.T, facts []asidecar.VoiceFact) []models.CommSegment {
	t.Helper()
	got, err := Group(facts, testRounds, testPlayers, testSilence)
	if err != nil {
		t.Fatalf("Group: %v", err)
	}
	return got
}

func TestGroupGapAtThresholdStaysOneSegment(t *testing.T) {
	got := mustGroup(t, []asidecar.VoiceFact{fact(100, 7), fact(100+testSilence, 7)})
	want := []models.CommSegment{seg(1, "7", 100, 100+testSilence, 2)}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("gap equal to the threshold: got %+v, want %+v", got, want)
	}
}

func TestGroupGapOverThresholdSplits(t *testing.T) {
	got := mustGroup(t, []asidecar.VoiceFact{fact(100, 7), fact(100+testSilence+1, 7)})
	want := []models.CommSegment{
		seg(1, "7", 100, 100, 1),
		seg(1, "7", 100+testSilence+1, 100+testSilence+1, 1),
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("gap one over the threshold: got %+v, want %+v", got, want)
	}
}

func TestGroupInterleavedSpeakersGroupSeparately(t *testing.T) {
	// Delivery order interleaves the two speakers; each keeps its own segment.
	facts := []asidecar.VoiceFact{
		fact(10, 7), fact(11, 8), fact(12, 7), fact(13, 8), fact(60, 7), fact(61, 8),
	}
	got := mustGroup(t, facts)
	// Gaps 12 -> 60 and 13 -> 61 (48 each) split the two speakers' second segments.
	want := []models.CommSegment{
		seg(1, "7", 10, 12, 2),
		seg(1, "8", 11, 13, 2),
		seg(1, "7", 60, 60, 1),
		seg(1, "8", 61, 61, 1),
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("interleaved speakers: got %+v, want %+v", got, want)
	}
}

func TestGroupEqualTicksCountEachChunk(t *testing.T) {
	got := mustGroup(t, []asidecar.VoiceFact{fact(50, 7), fact(50, 7), fact(50, 7)})
	want := []models.CommSegment{seg(1, "7", 50, 50, 3)}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("equal ticks: got %+v, want %+v", got, want)
	}
}

func TestGroupDropsCastersAndNonParticipants(t *testing.T) {
	facts := []asidecar.VoiceFact{
		{Tick: 20, Speaker: 7, Caster: true},
		fact(21, 99), // not a playing participant
		fact(22, 8),
	}
	got := mustGroup(t, facts)
	want := []models.CommSegment{seg(1, "8", 22, 22, 1)}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("caster and non-participant: got %+v, want %+v", got, want)
	}
}

func TestGroupCasterDoesNotBridgeAPlayersGap(t *testing.T) {
	// The caster chunk at 20 is skipped and does not reset the player's gap: 10 and 40 are
	// 30 apart, so they stay one segment.
	facts := []asidecar.VoiceFact{fact(10, 7), {Tick: 20, Speaker: 7, Caster: true}, fact(40, 7)}
	got := mustGroup(t, facts)
	want := []models.CommSegment{seg(1, "7", 10, 40, 2)}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("caster between the player's chunks: got %+v, want %+v", got, want)
	}
}

func TestGroupOneChunk(t *testing.T) {
	got := mustGroup(t, []asidecar.VoiceFact{fact(5, 7)})
	want := []models.CommSegment{seg(1, "7", 5, 5, 1)}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("one chunk: got %+v, want %+v", got, want)
	}
}

func TestGroupEmpty(t *testing.T) {
	if got := mustGroup(t, nil); len(got) != 0 {
		t.Fatalf("empty input: got %+v, want none", got)
	}
}

func TestGroupRejectsOutOfOrder(t *testing.T) {
	_, err := Group([]asidecar.VoiceFact{fact(30, 7), fact(20, 7)}, testRounds, testPlayers, testSilence)
	if !errors.Is(err, ErrOutOfOrder) {
		t.Fatalf("out of order: err = %v, want ErrOutOfOrder", err)
	}
}

func TestGroupOutOfOrderAcrossSpeakersIsNotAnError(t *testing.T) {
	// Order is checked per speaker: speaker 8 at tick 5 after speaker 7 at tick 30 is fine.
	got := mustGroup(t, []asidecar.VoiceFact{fact(30, 7), fact(5, 8)})
	want := []models.CommSegment{seg(1, "8", 5, 5, 1), seg(1, "7", 30, 30, 1)}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("two speakers out of global order: got %+v, want %+v", got, want)
	}
}

func TestGroupRoundBoundarySplitsSegment(t *testing.T) {
	// Chunks at 990 (round 1) and 1000 (round 2, its start tick) are 10 apart, well inside
	// the threshold, but a segment belongs to one round, so they split at the start tick.
	got := mustGroup(t, []asidecar.VoiceFact{fact(990, 7), fact(995, 7), fact(1000, 7), fact(1003, 7)})
	want := []models.CommSegment{
		seg(1, "7", 990, 995, 2),
		seg(2, "7", 1000, 1003, 2),
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("round boundary: got %+v, want %+v", got, want)
	}
}

func TestGroupBeforeFirstRoundIsDropped(t *testing.T) {
	rounds := []models.Round{{Number: 1, StartTick: 100}}
	got, err := Group([]asidecar.VoiceFact{fact(50, 7), fact(120, 7)}, rounds, testPlayers, testSilence)
	if err != nil {
		t.Fatalf("Group: %v", err)
	}
	want := []models.CommSegment{seg(1, "7", 120, 120, 1)}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("before the first round: got %+v, want %+v", got, want)
	}
}
