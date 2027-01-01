// Package sidecar persists the per-match tactical position stream outside
// SQLite: a quantized per-frame player sample written during
// extraction, block-compressed so ranges can be fetched and decompressed
// server-side without the frontend ever owning a zstd decoder.
//
// # Raw stream layout (encoding "q16")
//
// positions.bin decompresses to a concatenation of frames, each:
//
//	tick   int32  little-endian (demo ingame tick)
//	mask   uint16 little-endian, bit i set = slot i has a payload
//	for each set bit in ascending slot order:
//		x      int16 little-endian, world units quantized at 1.0 (clamped ±32767)
//		y      int16 little-endian, same quantization
//		z      int16 little-endian, same quantization
//		yaw    uint8, (deg+180)/360*256 wrapped to 0..255 (deg in -180..180)
//		flags  uint8, bit0 = airborne, bit1 = ducking,
//		       bits2-3 = side (0 unknown, 1 t, 2 ct)
//
// The yaw byte is the player's real view yaw; the flags byte carries
// airborne/ducking plus the per-frame side (bits 2-3).
//
// The slot table (steamID per slot, first-seen order) lives in meta.json;
// slots are assigned at the first frame that carries players and later
// unknown SteamIDs are skipped with a log line (never a parse failure).
// The quantization is 1.0 u int16 — 8 B/player, ~9.1 MB raw / ~2.5 MB zstd
// for the golden demo.
//
// # Files
//
//	positions.bin  concatenated independent zstd frames (one per ≤256-frame
//	               block — EncodeAll, so each block decompresses alone)
//	positions.idx  fixed 16-byte entries per block: firstFrame uint32,
//	               byteOffset uint64, frameCount uint16, pad uint16
//	meta.json      Meta (encoding, tick rate, sample rate, counts,
//	               slot table + its teammate colors, plus the state
//	               stream's weaponNames when present — see state.go)
//
// events.json carries the replay's import-time event streams (chat, generic
// rows, sound rows, blind flash durations) — see events.go.
//
// A second, independent stream (state.bin/state.idx) carries sparse
// per-change player state — see state.go for its layout, rationale and
// measurement. Voice is a third, per-player payload pair under voice/ —
// <steamid>.opus plus its fixed-record chunk index <steamid>.idx — see
// voice.go (writer + record layout) and voicereader.go (reader).
package sidecar

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/bits"
	"os"
	"path/filepath"
	"time"

	"github.com/ChristianWSmith/spectra/internal/extract"
)

// Format constants recorded in meta.json.
const (
	// SampleRate is frames per second: samples are 1:1 with demo frames
	// (full 64 Hz).
	SampleRate = 64
	// Encoding names the quantization scheme of the raw stream.
	Encoding = "q16"
	// BlockFrames is the maximum number of frames per zstd block.
	BlockFrames = 256
	// maxSlots is the alive-mask width (uint16) — the hard slot-table cap.
	maxSlots = 16
	// coordClamp bounds world coordinates into the int16 grid.
	coordClamp = 32767
	// side bits in the flags byte: 0 unknown, 1 t, 2 ct (shift by sideShift
	// at use).
	sideShift       = 2
	flagSideUnknown = 0
	flagSideT       = 1
	flagSideCT      = 2
)

// Sidecar file names inside a match directory.
const (
	BinName  = "positions.bin"
	IdxName  = "positions.idx"
	MetaName = "meta.json"

	// idxEntrySize is the fixed width of one positions.idx entry.
	idxEntrySize = 16
)

// FormatVersion is the replay sidecar's format: the "formatVersion" key of
// meta.json, ONE number for every stream of the match. It is 1 at the
// baseline. Raise it only AFTER the first release, when a stream's layout
// changes in a way an older reader must refuse. A meta.json without the key
// reads as 1; any other number is refused by every reader of the match
// (ErrFormatVersion), never misread and never deleted. parser_version and
// AnalysisStreamVersion are separate numbers and do not move with it.
const FormatVersion = 1

// ErrFormatVersion refuses a match whose replay data was written in another
// sidecar format. It is not ErrNoSidecar: the data exists, this Spectra just
// cannot read it. The text is shown to the user as written.
var ErrFormatVersion = errors.New("This match's replay data was made by a different version of Spectra. Update Spectra to view it.") //nolint:staticcheck // ST1005: user-facing sentence

// checkFormatVersion refuses a meta.json whose formatVersion is another
// number. A missing key is FormatVersion; a value the typed decode cannot
// read is left to that decode to report.
func checkFormatVersion(raw []byte) error {
	var v struct {
		FormatVersion *int `json:"formatVersion"`
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil
	}
	if v.FormatVersion != nil && *v.FormatVersion != FormatVersion {
		return ErrFormatVersion
	}
	return nil
}

// checkDirFormat is the stream readers' gate: the match directory's
// meta.json is checked when it exists. Without one there is no sidecar to
// refuse, and the stream's own read answers as it always has.
func checkDirFormat(dir string) error {
	raw, err := os.ReadFile(filepath.Join(dir, MetaName)) //nolint:gosec // path is the per-match sidecar dir
	if err != nil {
		return nil
	}
	return checkFormatVersion(raw)
}

// Meta is meta.json: the sidecar's self-describing header. It is the
// source of truth for frame count and the slot table; matches.position_*
// mirror it.
type Meta struct {
	// FormatVersion is the sidecar format (FormatVersion above). The writer
	// sets it; SetAnalysisState keeps it when it rewrites the file.
	FormatVersion int       `json:"formatVersion,omitempty"`
	TickRate      float64   `json:"tickRate"`
	SampleRate    int       `json:"sampleRate"` // 64
	Frames        int       `json:"frames"`
	Encoding      string    `json:"encoding"` // "q16"
	Players       []uint64  `json:"players"`  // slot table, first-seen order
	CreatedAt     time.Time `json:"createdAt"`

	// State stream (state.go): WeaponNames is written iff the stream
	// exists — its presence IS the capability marker (absent = no state
	// stream — a parse with no State sink — and readers fail soft,
	// exactly like a missing sidecar). The state record's
	// weapon/inventory bytes are indices into WeaponNames (interned
	// first-seen order, [0] = "Unknown").
	WeaponNames []string `json:"weaponNames,omitempty"`

	// PlayerColors parallels Players BY SLOT INDEX: the raw
	// m_iCompTeammateColor of each slot-table player (CS2.md "Player
	// scoreboard/radar colors": 0 blue, 1 green, 2 yellow, 3 orange,
	// 4 purple, -1 none/GOTV), delivered by extract's RosterSink at the
	// end of the parse. Absent (nil) when the parse carried no roster — consumers report "no
	// color" for a missing or short entry, never a guessed one.
	PlayerColors []int `json:"playerColors,omitempty"`

	// DurationTicks is the match timeline length in ticks (the replay and
	// voice clock). Written at extraction (MatchFacts); 0 when the parse
	// recorded no duration.
	DurationTicks int `json:"durationTicks,omitempty"`

	// Map is the match's map name as the extract recorded it (MatchFacts).
	// "" when the demo named none.
	Map string `json:"map"`

	// SideSwitches is the match's recorded side-switch count (MatchFacts).
	SideSwitches int `json:"sideSwitches"`

	// MpMaxRounds is the match's regulation length (the demo's mp_maxrounds); nil when the
	// demo did not carry it, and the replay then draws no separators (nothing assumed).
	MpMaxRounds *int `json:"mpMaxRounds"`

	// TeamNames are the two clan names the demo recorded (MatchFacts), by
	// side: "" when the demo recorded none (readers show their neutral name).
	TeamNames TeamNames `json:"teamNames"`

	// Roster is every participant of the match (MatchFacts), in extract
	// order: identity, final side and the bot flag. It is the replay's
	// roster and the source of its names. Absent when the parse carried no
	// roster: readers treat that as no replay data, never as an empty roster.
	Roster []RosterEntry `json:"roster,omitempty"`

	// Rounds are the match's round rows in round-number order (MatchFacts):
	// the replay's round ribbon, counted-round gate and playhead round. Kill
	// counts are not here (they are analysis output; see RoundFact). Absent
	// when the parse carried no rounds: readers treat that as no replay data.
	Rounds []RoundFact `json:"rounds,omitempty"`

	// RoundSides are the per-round side samples (MatchFacts): one entry per
	// (round, player) the extractor sampled, the same rows round_player_sides
	// stores. The replay's side and team filters read them; a missing entry is
	// an unknown side (never a guess). Absent = no samples.
	RoundSides []RoundSide `json:"roundSides,omitempty"`

	// Voice is the voice presence header (MatchFacts). Nil = no voice header
	// was written (no voice data) — readers report no voice, never an error.
	Voice *VoiceHeader `json:"voice,omitempty"`

	// Analysis is the analysis stream's state (analysis.go): "pending" until the
	// producer publishes analysis.json for the live fingerprint, then "current".
	// Nil = no analysis state recorded yet (readers treat it as pending: the
	// stream is absent).
	Analysis *AnalysisState `json:"analysis,omitempty"`
}

// VoiceHeader is meta.json's voice block: the counts the voice badge and
// the provenance panel read. The playable index stays in voice/*.idx; this
// header only describes it.
type VoiceHeader struct {
	Chunks   int  `json:"chunks"`
	Players  int  `json:"players"`
	Casters  int  `json:"casters"`
	KeyFound bool `json:"keyFound"`
	// ChatLocked is the header's chat-lock state: the match carried encrypted chat (EncryptedMessages > 0)
	// and no decryption key was found on import. Written at import from the extract's counter.
	ChatLocked bool `json:"chatLocked"`
}

// TeamNames are the two clan names of a match, by side.
type TeamNames struct {
	CT string `json:"ct"`
	T  string `json:"t"`
}

// RosterEntry is one participant of a match: the SteamID (decimal string,
// the stable join key), the roster name, the final side ("ct", "t" or "")
// and the bot flag.
type RosterEntry struct {
	SteamID string `json:"steamId"`
	Name    string `json:"name"`
	Side    string `json:"side"`
	IsBot   bool   `json:"isBot"`
}

// RoundFact is one round row as the replay reads it: the same JSON names as
// models.RoundRow for these columns. It carries no kill counts or first
// kill/death: the kill counts are analysis output (kill_credit), and the replay
// does not read them yet (S5 owns them).
type RoundFact struct {
	Number        int    `json:"number"`
	Winner        string `json:"winner"`
	Reason        string `json:"reason"`
	BombSite      string `json:"bombSite"`
	StartTick     int    `json:"startTick"`
	WinTick       int    `json:"winTick"`
	FreezeEndTick int    `json:"freezeEndTick"`
	// RoundEndTick is the round's last tick (models.Round.RoundEndTick): the
	// replay's play-the-round bound and the export interval read it.
	RoundEndTick int `json:"roundEndTick"`
}

// NamesBySteamID maps each roster SteamID to its name. A SteamID with no
// roster row has no entry.
func (m Meta) NamesBySteamID() map[string]string {
	names := make(map[string]string, len(m.Roster))
	for _, r := range m.Roster {
		names[r.SteamID] = r.Name
	}
	return names
}

// MatchFacts are the match-level facts meta.json carries beside the stream,
// set on the Writer before Close (SetMatchFacts). Each field maps onto the
// Meta field of the same name.
type MatchFacts struct {
	DurationTicks int
	Map           string
	SideSwitches  int
	MpMaxRounds   *int
	TeamNames     TeamNames
	Roster        []RosterEntry
	Rounds        []RoundFact
	RoundSides    []RoundSide
	Voice         *VoiceHeader
}

// RoundSide is one per-round side sample: the side a player stood on at a round
// (ct or t; "" when the extractor recorded none).
type RoundSide struct {
	Round   int    `json:"round"`
	SteamID string `json:"steamId"`
	Side    string `json:"side"`
}

// idxEntry mirrors one 16-byte positions.idx record.
type idxEntry struct {
	firstFrame uint32
	byteOffset uint64
	frameCount uint16
}

// appendIdxEntry appends the little-endian encoding of e to b.
func appendIdxEntry(b []byte, e idxEntry) []byte {
	var raw [idxEntrySize]byte
	binary.LittleEndian.PutUint32(raw[0:4], e.firstFrame)
	binary.LittleEndian.PutUint64(raw[4:12], e.byteOffset)
	binary.LittleEndian.PutUint16(raw[12:14], e.frameCount)
	// raw[14:16] pad stays zero.
	return append(b, raw[:]...)
}

// parseIdxEntries decodes a whole positions.idx payload.
func parseIdxEntries(b []byte) ([]idxEntry, error) {
	if len(b)%idxEntrySize != 0 {
		return nil, fmt.Errorf("the index length %d is not a multiple of %d", len(b), idxEntrySize)
	}
	out := make([]idxEntry, 0, len(b)/idxEntrySize)
	for off := 0; off < len(b); off += idxEntrySize {
		out = append(out, idxEntry{
			firstFrame: binary.LittleEndian.Uint32(b[off : off+4]),
			byteOffset: binary.LittleEndian.Uint64(b[off+4 : off+12]),
			frameCount: binary.LittleEndian.Uint16(b[off+12 : off+14]),
		})
	}
	return out, nil
}

// errCorrupt builds a sidecar integrity error (truncated/misaligned data).
func errCorrupt(msg string) error { return fmt.Errorf("corrupt data: %s", msg) }

// quantCoord truncates a world coordinate onto the int16 @1.0 u grid,
// clamped to ±32767 (the M2-T1 spike's encoding).
func quantCoord(v float32) uint16 {
	c := float64(v)
	if c > coordClamp {
		c = coordClamp
	}
	if c < -coordClamp {
		c = -coordClamp
	}
	return uint16(int16(c))
}

// quantYaw maps a direction in degrees onto 0..255 (spike encoding),
// wrapping any input (real yaw is 0..360; the decode contract is
// -180..180).
func quantYaw(deg float32) byte {
	y := math.Mod(float64(deg)+180.0, 360.0)
	if y < 0 {
		y += 360.0
	}
	return byte(y / 360.0 * 256.0)
}

// sideFlagBits maps a models side string onto the flags-byte side bits.
func sideFlagBits(side string) byte {
	switch side {
	case "t":
		return flagSideT << sideShift
	case "ct":
		return flagSideCT << sideShift
	default:
		return flagSideUnknown << sideShift
	}
}

// encodeFrame appends one frame to dst. bySlot is indexed by slot; only
// slots present in mask are read, in ascending slot order (the on-wire
// order). dst must already be empty of this frame's bytes.
func encodeFrame(dst []byte, tick int32, mask uint16, bySlot *[maxSlots]extract.PositionPlayer) []byte {
	var fh [6]byte
	binary.LittleEndian.PutUint32(fh[0:4], uint32(tick))
	binary.LittleEndian.PutUint16(fh[4:6], mask)
	dst = append(dst, fh[:]...)
	for slot := 0; slot < maxSlots; slot++ {
		if mask&(1<<uint(slot)) == 0 {
			continue
		}
		p := &bySlot[slot]
		var pb [8]byte
		binary.LittleEndian.PutUint16(pb[0:2], quantCoord(p.X))
		binary.LittleEndian.PutUint16(pb[2:4], quantCoord(p.Y))
		binary.LittleEndian.PutUint16(pb[4:6], quantCoord(p.Z))
		pb[6] = quantYaw(p.Yaw)
		var flags byte
		if p.Air {
			flags |= 1
		}
		if p.Duck {
			flags |= 2
		}
		flags |= sideFlagBits(p.Side)
		pb[7] = flags
		dst = append(dst, pb[:]...)
	}
	return dst
}

// frameLen returns the encoded length of the frame starting at off in data
// (or an error when truncated).
func frameLen(data []byte, off int) (int, error) {
	if off+6 > len(data) {
		return 0, errCorrupt("truncated frame header")
	}
	mask := binary.LittleEndian.Uint16(data[off+4 : off+6])
	n := 6 + bits.OnesCount16(mask)*8
	if off+n > len(data) {
		return 0, errCorrupt("truncated frame payload")
	}
	return n, nil
}
