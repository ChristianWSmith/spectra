package extract

import (
	"reflect"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// recordingFacts is a VoiceFactSink that keeps every delivered fact in order.
type recordingFacts struct {
	facts []VoiceFact
}

func (s *recordingFacts) AddVoice(f VoiceFact) error {
	s.facts = append(s.facts, f)
	return nil
}

// TestVoiceRouteDeliversSameChunksToBothSinks pins the chunk-for-chunk rule: the replay sink
// and the analysis fact sink see the same gate-passed chunks, in the same order, and a
// chunk the gate discards reaches neither. The tally counts what was delivered.
func TestVoiceRouteDeliversSameChunksToBothSinks(t *testing.T) {
	replay := &recordingVoice{}
	facts := &recordingFacts{}
	var tally voiceTally
	route := voiceRoute{replay: replay, facts: facts, tally: &tally}
	var g voiceGate

	// A frame the gate closes: its chunks must not reach either sink.
	g.add(VoiceChunk{Tick: 80, XUID: 1, Section: 0})
	if err := g.frameEnd(false, route); err != nil {
		t.Fatalf("closed frame: %v", err)
	}
	// The boundary frame and one later frame, with a caster and a tie at tick 100.
	g.add(VoiceChunk{Tick: 100, XUID: 1, Section: 1})
	g.add(VoiceChunk{Tick: 100, XUID: 2, Section: 7, Caster: true})
	if err := g.frameEnd(true, route); err != nil {
		t.Fatalf("open frame: %v", err)
	}
	g.add(VoiceChunk{Tick: 104, XUID: 1, Section: 2})
	if err := g.frameEnd(true, route); err != nil {
		t.Fatalf("open frame 2: %v", err)
	}

	wantTicks := []int{100, 100, 104}
	if !reflect.DeepEqual(replay.ticks, wantTicks) {
		t.Fatalf("replay ticks = %v, want %v", replay.ticks, wantTicks)
	}
	wantFacts := []VoiceFact{
		{Tick: 100, Speaker: 1, Section: 1},
		{Tick: 100, Speaker: 2, Caster: true, Section: 7},
		{Tick: 104, Speaker: 1, Section: 2},
	}
	if !reflect.DeepEqual(facts.facts, wantFacts) {
		t.Fatalf("analysis facts = %+v, want %+v", facts.facts, wantFacts)
	}
	if tally.chunks != 3 || len(tally.speakers) != 1 || len(tally.casters) != 1 {
		t.Fatalf("tally = chunks %d speakers %d casters %d, want 3, 1, 1",
			tally.chunks, len(tally.speakers), len(tally.casters))
	}
}

// TestVoiceProvenanceStates pins the three presence states. Raw messages decide
// present; with none, encrypted messages without a key make the state unknown.
func TestVoiceProvenanceStates(t *testing.T) {
	var tally voiceTally
	tally.add(VoiceChunk{XUID: 5})
	tally.add(VoiceChunk{XUID: 5})
	tally.add(VoiceChunk{XUID: 6, Caster: true})
	key := []byte{1}
	cases := []struct {
		name      string
		raw, enc  int
		netKey    []byte
		want      string
		wantChunk int
	}{
		{"raw messages are present", 4, 0, nil, models.VoicePresent, 3},
		{"raw messages are present even with encrypted and a key", 4, 2, key, models.VoicePresent, 3},
		{"encrypted without a key is unknown", 0, 2, nil, models.VoiceUnknown, 3},
		{"encrypted with a key and no voice is absent", 0, 2, key, models.VoiceAbsent, 3},
		{"neither is absent", 0, 0, nil, models.VoiceAbsent, 3},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			v := voiceProvenance(c.raw, c.enc, c.netKey, &tally)
			if v.Status != c.want {
				t.Fatalf("status = %q, want %q", v.Status, c.want)
			}
			if v.VoiceMessages != c.raw || v.Chunks != c.wantChunk || v.Speakers != 1 || v.Casters != 1 {
				t.Fatalf("counts = %+v", v)
			}
		})
	}
}

// TestVoiceRawCountIsUngated: the raw counter is what presence reads, and it counts a
// message the gate discards too (presence is a fact about the demo, not about the rounds).
func TestVoiceRawCountIsUngated(t *testing.T) {
	var g voiceGate
	g.raw++
	g.add(VoiceChunk{Tick: 1})
	if err := g.frameEnd(false, nil); err != nil {
		t.Fatal(err)
	}
	if g.raw != 1 || len(g.pending) != 0 {
		t.Fatalf("raw = %d, pending = %d; want the message counted and the chunk dropped", g.raw, len(g.pending))
	}
}
