// Voice vocabulary (M4): the sidecar's chunk-index row shape. Audio payloads
// and their index live entirely in the per-match sidecar (<matchDir>/voice/<steamid>.opus +
// <steamid>.idx — internal/sidecar): the database IS NOT the index.
package models

// VoiceOutSampleRate is the PCM decode output rate served by the voice
// HTTP routes (16 kHz mono is speech-band sufficient).
const VoiceOutSampleRate = 16000

// CommSegment is one talk segment (the CommSegments derivation): one continuous stretch of
// voice chunks by one player inside one round. SteamID is the decimal SteamID64 string, the
// same form as the other steam_id columns. ChunkCount chunks are chunk_count * 10 ms of
// talk; EndTick-StartTick is the span, which includes the short pauses the silence
// threshold allows, so it is wall time, not talk time.
//
// The anchor is the speaker's place at StartTick (see store/schema.sql comm_segments).
// PosStatus is one of the Pos* values; the anchor fields are nil unless it is PosSampled,
// and AnchorZone is nil when the point has no zone.
type CommSegment struct {
	Round      int      `json:"round"`
	SteamID    string   `json:"steamId"`
	StartTick  int      `json:"startTick"`
	EndTick    int      `json:"endTick"`
	ChunkCount int      `json:"chunkCount"`
	PosStatus  string   `json:"posStatus"`
	AnchorX    *float64 `json:"anchorX"`
	AnchorY    *float64 `json:"anchorY"`
	AnchorZ    *float64 `json:"anchorZ"`
	AnchorZone *string  `json:"anchorZone"`
}

// Positional anchor states (comm_segments.pos_status).
const (
	// PosSampled: the speaker's counted sample at the grid point carries a position.
	PosSampled = "sampled"
	// PosDead: the speaker's alive bit is off at the grid point.
	PosDead = "dead"
	// PosNoSample: no counted sample with a position for the speaker at the grid point.
	PosNoSample = "no_sample"
)

// VoiceIndexRow is one chunk of a player's voice index (the <steamid>.idx
// record, internal/sidecar). SteamID is the decimal SteamID64 string;
// Off/Len address the payload inside that player's .opus file. It is
// written by the sidecar VoiceWriter and read back by the sidecar voice
// reader — nothing in SQLite carries it. There is deliberately no round:
// the index is tick-ordered only, and a round can be derived at read time
// via store.RoundForTick when a caller needs one.
type VoiceIndexRow struct {
	Tick    int    `json:"tick"`
	SteamID string `json:"steamId"`
	Off     int64  `json:"off"`
	Len     int64  `json:"len"`
	Caster  bool   `json:"caster"`
	Section uint32 `json:"section"`
}
