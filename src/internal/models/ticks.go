package models

// TickSample is one present participant's merged per-frame sample — the
// unit extract hands the encounter windows and the round money for each
// counted frame. It merges the two per-frame populations extract already samples for the sidecar: the
// state sample (every playing participant, dead included) is the spine,
// and the alive-only position sample joins it by identity (HasPosition).
//
// Every field is a parser read; nothing is inferred. Alive is the
// parser's read (death is evidence), Money is the controller's account as
// read (it survives death; the extractor takes each round's first sample as
// money_start), Weapon
// is the canonical weapon name and only sampled while alive, Side is the
// identity's team at that frame ("ct"/"t", "" when unassigned — never
// guessed). X/Y/Z are the RAW float world positions (the analysis
// sidecar stores counted positions at full precision; the EncounterBuild
// derivation derives speed from them) and InAir the airborne flag — both meaningful only when
// HasPosition.
type TickSample struct {
	SteamID     string // accumulator key (SteamID64, or a bot's synthetic 0xFF key)
	Side        string
	Alive       bool
	Money       int
	Weapon      string
	HasPosition bool
	X, Y, Z     float64
	InAir       bool
}
