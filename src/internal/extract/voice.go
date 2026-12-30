package extract

import (
	"fmt"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// VoiceChunk is one CSVCMsg_VoiceData capture unit. Payload is exactly one
// raw Opus packet (no TOC/length wrapper, 10 ms mono frame); Tick is
// GameState().IngameTick() at handler
// time (the message's own tick field is 0 in SourceTV demos); Section is the
// per-sender chunk counter used to detect rare gaps. XUID is the sender's
// SteamID64 (0 when absent).
type VoiceChunk struct {
	Tick    int
	XUID    uint64
	Payload []byte
	Caster  bool
	Section uint32
}

// VoiceSink receives one call per captured voice chunk. Implementations
// must consume Payload synchronously (the slice is only valid for the call
// — same contract as PositionSink). An error returned from Add aborts the
// parse.
type VoiceSink interface {
	Add(c VoiceChunk) error
}

// voiceGate buffers the voice chunks captured during ONE frame while
// extract.Parse's sanitization gate may still be closed (owner ruling,
// 2026-11-12: no data before the first counted round's start tick). The
// gate signal — the first counted round exists — only becomes known at
// events.RoundStart, which demoinfocs dispatches at the END of the frame,
// after the frame's net messages, so a chunk cannot be delivered (or
// refused) at handler time.
//
// INVARIANT (pinned by TestVoiceGate and the golden-parse pins): no chunk
// with tick < the first counted round's startTick ever reaches the sink;
// chunks AT startTick ARE kept — they arrive in the boundary frame, whose
// frameEnd already sees the gate open.
//
// The buffer is frame-scoped: frameEnd must run once per FrameDone (Parse
// also runs it once after ParseToEnd for late end-of-demo messages), and it
// either flushes every buffered chunk to the sink (gate open) or discards
// them (gate closed) — at most one frame of chunks is ever held in memory.
type voiceGate struct {
	pending []VoiceChunk
	// raw counts every CSVCMsg_VoiceData message, before the audio checks
	// and whatever the gate or the sinks do with it: the match's voice
	// presence is "a voice message was seen", not "a chunk was kept".
	raw int
}

// add buffers one chunk (net-message handler time).
func (g *voiceGate) add(c VoiceChunk) {
	g.pending = append(g.pending, c)
}

// frameEnd flushes the frame's buffered chunks to sink when the gate is
// open, discards them when it is closed, and clears the buffer either way.
// A sink error is returned wrapped exactly like Parse's other sink errors
// (the caller cancels the parse).
func (g *voiceGate) frameEnd(open bool, sink VoiceSink) error {
	if open && sink != nil {
		for _, c := range g.pending {
			if err := sink.Add(c); err != nil {
				g.pending = g.pending[:0]
				return fmt.Errorf("extract: voice sink: %w", err)
			}
		}
	}
	g.pending = g.pending[:0]
	return nil
}

// VoiceFact is one accepted chunk's ANALYSIS fact: the same chunk the replay
// index stores, without its payload (audio never leaves the replay sidecar).
// Tick, Speaker (the sender's XUID), Caster and Section are VoiceChunk's
// fields, so the analysis section and the replay index agree chunk for chunk.
type VoiceFact struct {
	Tick    int32
	Speaker uint64
	Caster  bool
	Section uint32
}

// VoiceFactSink receives one VoiceFact per chunk the voice gate delivers, on
// the same gate and in the same order as VoiceSink. An error aborts the parse.
type VoiceFactSink interface {
	AddVoice(f VoiceFact) error
}

// voiceTally counts the delivered chunks for the match's voice provenance
// row (models.VoiceProvenance): chunks, and the distinct speakers and
// casters among them.
type voiceTally struct {
	chunks   int
	speakers map[uint64]struct{}
	casters  map[uint64]struct{}
}

func (t *voiceTally) add(c VoiceChunk) {
	if t.speakers == nil {
		t.speakers = make(map[uint64]struct{})
		t.casters = make(map[uint64]struct{})
	}
	t.chunks++
	if c.Caster {
		t.casters[c.XUID] = struct{}{}
	} else {
		t.speakers[c.XUID] = struct{}{}
	}
}

// voiceRoute delivers one gate-passed chunk to the replay sink (when wired),
// to the analysis fact sink (when wired) and to the tally. It is the only
// VoiceSink the gate sees, so both consumers get identical chunks.
type voiceRoute struct {
	replay VoiceSink
	facts  VoiceFactSink
	tally  *voiceTally
}

func (r voiceRoute) Add(c VoiceChunk) error {
	r.tally.add(c)
	if r.replay != nil {
		if err := r.replay.Add(c); err != nil {
			return err
		}
	}
	if r.facts != nil {
		return r.facts.AddVoice(VoiceFact{Tick: int32(c.Tick), Speaker: c.XUID, Caster: c.Caster, Section: c.Section})
	}
	return nil
}

// voiceProvenance builds the match's voice row from the parse's counts. The
// status rule: present when any voice message was seen (raw, ungated);
// unknown when none was seen and encrypted messages arrived without a net
// key (voice may sit inside them); absent otherwise.
func voiceProvenance(raw, encrypted int, netKey []byte, t *voiceTally) models.VoiceProvenance {
	v := models.VoiceProvenance{VoiceMessages: raw, Chunks: t.chunks,
		Speakers: len(t.speakers), Casters: len(t.casters)}
	switch {
	case raw > 0:
		v.Status = models.VoicePresent
	case encrypted > 0 && len(netKey) == 0:
		v.Status = models.VoiceUnknown
	default:
		v.Status = models.VoiceAbsent
	}
	return v
}
