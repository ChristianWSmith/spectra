package sidecar

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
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
//	           site, posX, posY, posZ, apX, apY, apZ, entity], ...]}
//
// String columns are indexes into "s" ("" is its own entry). flags is a bit set
// (rowFlagHeadshot, rowFlagWallbang, rowFlagNoscope, rowFlagAttackerInAir,
// rowFlagPostMatch). Position columns and entity are null when absent.
const RowsName = "rows.json"

const (
	rowFlagHeadshot = 1 << iota
	rowFlagWallbang
	rowFlagNoscope
	rowFlagAttackerInAir
	rowFlagPostMatch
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
	AttackerInAir bool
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
		if r.AttackerInAir {
			flags |= rowFlagAttackerInAir
		}
		if r.PostMatch {
			flags |= rowFlagPostMatch
		}
		var entity any
		if r.Entity != nil {
			entity = *r.Entity
		}
		doc.Rows = append(doc.Rows, []any{
			r.Seq, r.Tick, r.Round, dict.of(r.Kind),
			dict.of(r.Attacker), dict.of(r.AttackerName), dict.of(r.Victim), dict.of(r.VictimName),
			dict.of(r.Assister), dict.of(r.AssisterName), dict.of(r.Weapon),
			flags, r.Distance, dict.of(r.Hitgroup), r.Dmg, dict.of(r.Site),
			optFloat(r.PosX), optFloat(r.PosY), optFloat(r.PosZ),
			optFloat(r.AttackerPosX), optFloat(r.AttackerPosY), optFloat(r.AttackerPosZ),
			entity,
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

// DecodeRows is EncodeRows' inverse: the rows rows.json holds, in stored order.
func DecodeRows(raw []byte) ([]RowFact, error) {
	var doc rowsDoc
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("couldn't decode the replay rows: %w", err)
	}
	str := func(v any) (string, error) {
		f, ok := v.(float64)
		if !ok || int(f) < 0 || int(f) >= len(doc.S) {
			return "", fmt.Errorf("replay rows: string index %v out of range", v)
		}
		return doc.S[int(f)], nil
	}
	num := func(v any) float64 {
		f, _ := v.(float64)
		return f
	}
	optNum := func(v any) *float64 {
		f, ok := v.(float64)
		if !ok {
			return nil
		}
		return &f
	}
	out := make([]RowFact, 0, len(doc.Rows))
	for _, r := range doc.Rows {
		if len(r) != 23 {
			return nil, fmt.Errorf("replay rows: a row has %d columns, want 23", len(r))
		}
		var f RowFact
		f.Seq, f.Tick, f.Round = int(num(r[0])), int(num(r[1])), int(num(r[2]))
		var err error
		if f.Kind, err = str(r[3]); err != nil {
			return nil, err
		}
		if f.Attacker, err = str(r[4]); err != nil {
			return nil, err
		}
		if f.AttackerName, err = str(r[5]); err != nil {
			return nil, err
		}
		if f.Victim, err = str(r[6]); err != nil {
			return nil, err
		}
		if f.VictimName, err = str(r[7]); err != nil {
			return nil, err
		}
		if f.Assister, err = str(r[8]); err != nil {
			return nil, err
		}
		if f.AssisterName, err = str(r[9]); err != nil {
			return nil, err
		}
		if f.Weapon, err = str(r[10]); err != nil {
			return nil, err
		}
		flags := int(num(r[11]))
		f.Headshot = flags&rowFlagHeadshot != 0
		f.Wallbang = flags&rowFlagWallbang != 0
		f.Noscope = flags&rowFlagNoscope != 0
		f.AttackerInAir = flags&rowFlagAttackerInAir != 0
		f.PostMatch = flags&rowFlagPostMatch != 0
		f.Distance = num(r[12])
		if f.Hitgroup, err = str(r[13]); err != nil {
			return nil, err
		}
		f.Dmg = int(num(r[14]))
		if f.Site, err = str(r[15]); err != nil {
			return nil, err
		}
		f.PosX, f.PosY, f.PosZ = optNum(r[16]), optNum(r[17]), optNum(r[18])
		f.AttackerPosX, f.AttackerPosY, f.AttackerPosZ = optNum(r[19]), optNum(r[20]), optNum(r[21])
		if e := optNum(r[22]); e != nil {
			n := int(*e)
			f.Entity = &n
		}
		out = append(out, f)
	}
	return out, nil
}

// WriteRows writes rows.json into a match's sidecar directory. The import
// writes it after the store has the match's events (the rows are the store's
// draw-kind reads), so a match whose write failed or never ran has no document
// and Replay reports the stream unavailable.
func WriteRows(dir string, rows []RowFact) error {
	raw, err := EncodeRows(rows)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, RowsName), raw, 0o644); err != nil { //nolint:gosec // per-match sidecar file
		return fmt.Errorf("couldn't write the replay rows: %w", err)
	}
	return nil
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
	"grenade", "grenade_throw", "grenade_bounce", "grenade_land",
	"bomb_plant", "bomb_defuse", "bomb_explode", "bomb_drop", "bomb_pickup",
	"bomb_plant_begin", "bomb_plant_abort", "bomb_defuse_start", "bomb_defuse_abort",
	"weapon_pickup", "blind",
	"extinguish", "start_failed", "fade_out",
	"round_start", "round_end",
	"player_connect", "player_disconnect", "bot_takeover",
}
