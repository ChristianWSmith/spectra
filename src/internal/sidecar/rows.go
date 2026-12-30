package sidecar

import (
	"encoding/json"
	"fmt"
)

// rows.json is the replay's typed-event stream for the draw kinds (the
// world anchor, the connection rows and the grenade entities). It is keyed by
// the per-match event seq (events.seq), never by a global database id: a
// match's seq is the identity a sidecar can reproduce.
//
// It holds ONLY the fields Replay reads that are not analysis output. The
// kill-credit flags (countsAsKill, teamKill, countsAsDeath, isLeaverSelfKill,
// assistKind), the kill-row flags throughSmoke, attackerBlind and assistedFlash,
// and the death-drop rows (weapon_drop, which are death_drops) are NOT here:
// Replay reads them from the store through the one analysis overlay
// (lib/replay/analysisoverlay.js), until the analysis stream (S5) carries them.
//
// Columnar layout, one row per event (DB read order: seq, then sub):
//
//	{"s": [strings...],          dictionary: steam ids, names, kinds, weapons...
//	 "rows": [[seq, tick, round, kind, attacker, attackerName, victim, victimName,
//	           assister, assisterName, weapon, flags, distance, hitgroup, dmg,
//	           site, posX, posY, posZ, apX, apY, apZ, entity, cat, c4TimerS,
//	           defuseS], ...]}
//
// String columns are indexes into "s" ("" is its own entry). flags is a bit set
// (rowFlagHeadshot, rowFlagWallbang, rowFlagNoscope, rowFlagAttackerInAir,
// rowFlagPostMatch, rowFlagAttackerInAirKnown). Position columns and entity are
// null when absent. rowFlagAttackerInAir means true only when
// rowFlagAttackerInAirKnown is set; without it the flag is unknown (null).
// cat is the weapon_pickup row's stored classification (detail_json cat:
// "gun"|"util"|"kit"|"other" — extract dropCat) and null on every other kind:
// the drop layer and the drops feed filter a pickup row by it, so it rides the
// row stream instead of a detail read (lib/replay/drops.js DROP_PICKUP_CATS).
// c4TimerS is a bomb_plant row's planted C4 timer in seconds and defuseS a
// bomb_defuse_start row's defuse length (extract detail_json); null on every
// other row, and null when the demo did not carry the value (unknown).
const RowsName = "rows.json"

const (
	rowFlagHeadshot = 1 << iota
	rowFlagWallbang
	rowFlagNoscope
	rowFlagAttackerInAir
	rowFlagPostMatch
	rowFlagAttackerInAirKnown
)

// RowFact is one draw-kind event row Replay reads, without analysis fields.
// The names are the events' display names (the store's roster join); Entity is
// the grenade entity the detail payload carries (nil when absent or not a
// positive number).
type RowFact struct {
	Seq           int
	Tick          int
	Round         int
	Kind          string
	Attacker      string
	AttackerName  string
	Victim        string
	VictimName    string
	Assister      string
	AssisterName  string
	Weapon        string
	Headshot      bool
	Wallbang      bool
	Noscope       bool
	AttackerInAir *bool // nil = unknown (the store's NULL)
	PostMatch     bool
	Distance      float64
	Hitgroup      string
	Dmg           int
	Site          string
	PosX, PosY    *float64
	PosZ          *float64
	AttackerPosX  *float64
	AttackerPosY  *float64
	AttackerPosZ  *float64
	Entity        *int
	// Cat is a weapon_pickup row's stored classification ("gun"|"util"|"kit"
	//|"other", extract dropCat); "" on every other kind, encoded as null.
	Cat string
	// C4TimerS is a bomb_plant row's planted C4 timer (seconds); DefuseS a
	// bomb_defuse_start row's defuse length (seconds). nil = unknown.
	C4TimerS *float64
	DefuseS  *float64
}

// rowsDoc is rows.json.
type rowsDoc struct {
	S    []string `json:"s"`
	Rows [][]any  `json:"rows"`
}

// EncodeRows marshals the rows into rows.json bytes. Deterministic: the same
// rows give the same bytes (the dictionary is first-seen order).
func EncodeRows(rows []RowFact) ([]byte, error) {
	dict := newDictionary()
	doc := rowsDoc{Rows: make([][]any, 0, len(rows))}
	for _, r := range rows {
		flags := 0
		if r.Headshot {
			flags |= rowFlagHeadshot
		}
		if r.Wallbang {
			flags |= rowFlagWallbang
		}
		if r.Noscope {
			flags |= rowFlagNoscope
		}
		if r.AttackerInAir != nil {
			flags |= rowFlagAttackerInAirKnown
			if *r.AttackerInAir {
				flags |= rowFlagAttackerInAir
			}
		}
		if r.PostMatch {
			flags |= rowFlagPostMatch
		}
		var entity any
		if r.Entity != nil {
			entity = *r.Entity
		}
		// cat rides only the pickup rows: null everywhere else (the column
		// is that row's stored classification, never a guess).
		var cat any
		if r.Cat != "" {
			cat = dict.of(r.Cat)
		}
		doc.Rows = append(doc.Rows, []any{
			r.Seq, r.Tick, r.Round, dict.of(r.Kind),
			dict.of(r.Attacker), dict.of(r.AttackerName), dict.of(r.Victim), dict.of(r.VictimName),
			dict.of(r.Assister), dict.of(r.AssisterName), dict.of(r.Weapon),
			flags, r.Distance, dict.of(r.Hitgroup), r.Dmg, dict.of(r.Site),
			optFloat(r.PosX), optFloat(r.PosY), optFloat(r.PosZ),
			optFloat(r.AttackerPosX), optFloat(r.AttackerPosY), optFloat(r.AttackerPosZ),
			entity, cat, optFloat(r.C4TimerS), optFloat(r.DefuseS),
		})
	}
	doc.S = dict.list
	raw, err := json.Marshal(doc)
	if err != nil {
		return nil, fmt.Errorf("couldn't encode the replay rows: %w", err)
	}
	return raw, nil
}

// optFloat is the JSON value of an optional coordinate: nil when absent.
func optFloat(p *float64) any {
	if p == nil {
		return nil
	}
	return *p
}

// WriteRows writes rows.json into a match's sidecar directory, atomically (a
// temp file and a rename): a reader never catches a torn document, and a crash
// leaves the previous rows (or none). The import writes it after the store has
// the match's events (the rows are the store's draw-kind reads), so a match
// whose write failed or never ran has no document and Replay reports the stream
// unavailable — and the post-analysis rewrite (library.RewriteReplayRounds)
// only rewrites a document that exists.
func WriteRows(dir string, rows []RowFact) error {
	raw, err := EncodeRows(rows)
	if err != nil {
		return err
	}
	return writeFileAtomic(dir, RowsName, raw)
}

// ReadRows returns rows.json as raw JSON; ErrNoStream when the directory lacks it.
func ReadRows(dir string) (json.RawMessage, error) { return readDocument(dir, RowsName) }

// ReplayRowKinds are the event kinds rows.json carries: the frontend DRAW_KINDS
// (lib/replay/landmarks.js) without weapon_drop, which is a death_drops row
// (analysis), plus bot_takeover (the control re-assumption playercard.js reads)
// and blind (the flash-white rows; their durations are in events.json).
// boundary_test pins the list against DRAW_KINDS (replayrows_test.go).
var ReplayRowKinds = []string{
	"kill", "damage",
	"grenade", "grenade_throw", "grenade_bounce", "decoy_activated",
	"bomb_plant", "bomb_defuse", "bomb_explode", "bomb_drop", "bomb_pickup",
	"bomb_plant_begin", "bomb_plant_abort", "bomb_defuse_start", "bomb_defuse_abort",
	"weapon_pickup", "blind", "item_land",
	"extinguish", "start_failed", "fade_out",
	"round_start", "round_end",
	"player_connect", "player_disconnect", "bot_takeover",
}
