package extract

import (
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/golang/geo/r3"
	demoinfocs "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/common"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/events"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/msg"
)

// sideString maps a game team onto the models side vocabulary. Models use
// lowercase "ct"/"t"; spectators and unassigned map to "".
func sideString(t common.Team) string {
	switch t {
	case common.TeamCounterTerrorists:
		return "ct"
	case common.TeamTerrorists:
		return "t"
	default:
		return ""
	}
}

// sameSide reports whether two observed sides are both known and equal
// (an unknown side never matches — permissive attribution for bots /
// unassigned players).
func sameSide(a, b string) bool { return a != "" && a == b }

// finalRoster selects the end-of-demo roster rows that applyFinal folds
// into the accumulators: every participant whose final team state is CT or
// T, including players who disconnected before the demo's last tick.
//
// Participants().Playing() must NOT be used for the snapshot: it iterates
// ByUserID(), which requires IsConnected, so it silently drops every player
// who left the server between the last round and the end of the demo
// stream. That window is routinely non-empty — the golden demo's GOTV tail
// runs ~300 ticks past match point and 7 of its 10 players disconnect
// inside it (ticks 136598..136885 vs the final tick 136896), even though
// their player controller entities and every property applyFinal reads
// (name, side, score, ping, money, crosshair) are still intact. The CT/T
// filter is what made Playing() safe for this snapshot: it drops GOTV's
// own DemoRecorder participant (no team, SteamID 0) and any spectator, and
// a player whose team state is gone is genuinely absent from the snapshot
// (its rows keep their event-derived provenance).
func finalRoster(participants []*common.Player) []*common.Player {
	roster := make([]*common.Player, 0, len(participants))
	for _, pl := range participants {
		if pl == nil {
			continue
		}
		if pl.Team != common.TeamCounterTerrorists && pl.Team != common.TeamTerrorists {
			continue
		}
		roster = append(roster, pl)
	}
	return roster
}

// teammateColor reads one participant's CS2 teammate color — the raw
// int of the player controller property m_iCompTeammateColor (CS2.md
// "Player scoreboard/radar colors"): 0 blue, 1 green, 2 yellow, 3 orange,
// 4 purple, -1 none/GOTV. The value is read RAW: demoinfocs'
// common.Color enum names mislabel CS2 colors (it says 0=Yellow — that is
// the CS:GO ordering), so only the int is ever carried.
//
// Missing entity (a participant whose controller is gone) or a missing /
// unexpected property type yields -1 ("no color") — never a guessed value.
func teammateColor(pl *common.Player) int {
	const noColor = -1
	if pl == nil || pl.Entity == nil {
		return noColor
	}
	v, ok := pl.Entity.PropertyValue("m_iCompTeammateColor")
	if !ok {
		return noColor
	}
	switch n := v.Any.(type) {
	case int32:
		return int(n)
	case int64:
		return int(n)
	case int:
		return n
	case uint32:
		return int(n)
	case uint64:
		return int(n)
	default:
		return noColor
	}
}

// roundStartMoney reads one participant's round-start account — the
// player controller property m_pInGameMoneyServices.m_iStartAccount
// (CS2OpenDev schema: "Money the player held at the start of the
// current round"). It is the money_start source for player_round_stats:
// the game snapshots it at round start, BEFORE any freeze-time buys, and
// it absorbs the game's own money resets (pistol rounds and OT halves)
// — characterized on the golden demo by TestDiagRoundMoneyProps (identity
// startAccount − cashSpentThisRound == account at freeze end; $800 on
// rounds 1 and 13; zero drift freeze end → round end).
//
// ok=false (missing entity or property — a controller the demo never
// transmitted) makes the caller skip the whole money sample rather than
// record a zero that would be indistinguishable from a real $0 start.
func roundStartMoney(pl *common.Player) (int, bool) {
	if pl == nil || pl.Entity == nil {
		return 0, false
	}
	v, ok := pl.Entity.PropertyValue("m_pInGameMoneyServices.m_iStartAccount")
	if !ok || v.Any == nil {
		return 0, false
	}
	return v.Int(), true
}

// realPeriod reports whether stats-eligible (real) play is underway: the
// match has started, warmup is over, and the game phase has advanced past
// Pregame. IsWarmupPeriod() alone misses two polluters observed in real
// demos:
//
//   - pre-match (knife) rounds: warmup=false, IsMatchStarted()=true,
//     GamePhase()==Pregame — the scoreboard resets to 0-0 afterwards and
//     the game's own counters exclude them (golden demo round 1);
//   - post-match cooldown kills: IsMatchStarted() flips back to false
//     after the final round (golden demo's trailing World suicides).
//
// RoundStart pairs it with IsWarmupPeriod to decide whether a round is
// DISCARDED (knife/warmup — agg.roundStart); the stat gates keep reading
// it for the post-match case, where the current round is a stored one but
// play is no longer stats-eligible.
func realPeriod(gs *demoinfocs.GameState) bool {
	return gs != nil && gs.IsMatchStarted() && !gs.IsWarmupPeriod() &&
		gs.GamePhase() >= common.GamePhaseStartGamePhase
}

func hitGroupName(h events.HitGroup) string {
	switch h {
	case events.HitGroupGeneric:
		return "Generic"
	case events.HitGroupHead:
		return "Head"
	case events.HitGroupChest:
		return "Chest"
	case events.HitGroupStomach:
		return "Stomach"
	case events.HitGroupLeftArm:
		return "LeftArm"
	case events.HitGroupRightArm:
		return "RightArm"
	case events.HitGroupLeftLeg:
		return "LeftLeg"
	case events.HitGroupRightLeg:
		return "RightLeg"
	default:
		return fmt.Sprintf("Unknown(%d)", h)
	}
}

// roundEndReasonName is the v6 port's hand-written reason map (v6's
// RoundEndReason has no String()). It renders HUMAN-READABLE names — this
// string is what the Rounds table's Reason column and the round detail
// summary show ("Bomb defused", "Elimination"), not the enum identifier.
// The raw game-event payload (raw_json) still carries the original value.
func roundEndReasonName(r events.RoundEndReason) string {
	switch r {
	case events.RoundEndReasonStillInProgress:
		return "In progress"
	case events.RoundEndReasonTargetBombed:
		return "Bomb exploded"
	case events.RoundEndReasonVIPEscaped:
		return "VIP escaped"
	case events.RoundEndReasonVIPKilled:
		return "VIP killed"
	case events.RoundEndReasonTerroristsEscaped:
		return "Terrorists escaped"
	case events.RoundEndReasonCTStoppedEscape:
		return "Escape stopped"
	case events.RoundEndReasonTerroristsStopped:
		return "Terrorists stopped"
	case events.RoundEndReasonBombDefused:
		return "Bomb defused"
	case events.RoundEndReasonCTWin, events.RoundEndReasonTerroristsWin:
		// Round decided by eliminating the other team — the Winner column
		// already says WHICH team did it.
		return "Elimination"
	case events.RoundEndReasonDraw:
		return "Draw"
	case events.RoundEndReasonHostagesRescued:
		return "Hostages rescued"
	case events.RoundEndReasonTargetSaved:
		return "Time expired"
	case events.RoundEndReasonHostagesNotRescued:
		return "Hostages not rescued"
	case events.RoundEndReasonTerroristsNotEscaped:
		return "Terrorists did not escape"
	case events.RoundEndReasonVIPNotEscaped:
		return "VIP not escaped"
	case events.RoundEndReasonGameStart:
		return "Game start"
	case events.RoundEndReasonTerroristsSurrender:
		return "Terrorists surrendered"
	case events.RoundEndReasonCTSurrender:
		return "CTs surrendered"
	case events.RoundEndReasonTerroristsPlanted:
		return "Bomb planted"
	case events.RoundEndReasonCTsReachedHostage:
		return "CTs reached hostage"
	default:
		return fmt.Sprintf("Reason%d", r)
	}
}

func mvpReasonName(r events.RoundMVPReason) string {
	switch r {
	case events.MVPReasonMostEliminations:
		return "MostEliminations"
	case events.MVPReasonBombDefused:
		return "BombDefused"
	case events.MVPReasonBombPlanted:
		return "BombPlanted"
	default:
		return fmt.Sprintf("Reason%d", r)
	}
}

// eventWeaponName is the name a weapon EVENT row stores (shot, kill, throw):
// wepName, except a weapon the parser could not name (EqUnknown) keeps the
// raw name its game event carried (OriginalString, e.g. "xyz_new" for a
// weapon demoinfocs does not know yet). A new CS2 weapon therefore reaches the
// events table under its own name, which the content check reads
// (models.EvaluateContent); "Unknown" remains only for an entity with no raw
// name. The replay's state stream keeps wepName: its sentinel is the literal
// "Unknown" (sidecar unknownWeaponName, playercard.js).
func eventWeaponName(w *common.Equipment) string {
	if w != nil && w.Type == common.EqUnknown && w.OriginalString != "" {
		return w.OriginalString
	}
	return wepName(w)
}

func wepName(w *common.Equipment) string {
	if w == nil {
		return "Unknown"
	}
	return w.Type.String()
}

// gearItem is one item type in a player's freeze-time-end loadout: the
// canonical name and how many the player held of it — the quantized row
// models.FreezeGearItem stores (round_player_freeze_gear).
type gearItem struct {
	name string
	qty  int
	// owner is the SteamID64 (decimal) of the held instance's original owner,
	// set only for a single held instance (qty 1); '' = not recorded
	// (models.FreezeGearItem.OriginalOwner).
	owner string
}

// originalOwnerOf reads a held weapon's original-owner SteamID64 off its
// entity (m_OriginalOwnerXuidLow/High — the weapon's issuer or buyer, which
// equals the holder when self-owned and differs when the weapon was picked up
// from another player). ” when the entity or either prop is absent.
func originalOwnerOf(w *common.Equipment) string {
	if w == nil || w.Entity == nil {
		return ""
	}
	lo, okLo := w.Entity.PropertyValue("m_OriginalOwnerXuidLow")
	hi, okHi := w.Entity.PropertyValue("m_OriginalOwnerXuidHigh")
	if !okLo || !okHi {
		return ""
	}
	l, okL := uintProp(lo.Any)
	h, okH := uintProp(hi.Any)
	if !okL || !okH {
		return ""
	}
	id := h<<32 | l
	if id == 0 {
		return ""
	}
	return keyStr(id)
}

// uintProp widens an entity property's unsigned or signed 32/64-bit value.
func uintProp(v any) (uint64, bool) {
	switch x := v.(type) {
	case uint32:
		return uint64(x), true
	case uint64:
		return x, true
	case int32:
		return uint64(uint32(x)), true
	case int64:
		return uint64(x), true
	}
	return 0, false
}

// freezeGearOf reads one participant's freeze-time-end loadout as
// quantized item types in ascending name order: every inventory entry
// (Weapons()'s canonical demoinfocs EquipmentType.String() spelling — the
// same names events.weapon, the mappack icon table and the loadout
// definitions use) plus the three possession flags the inventory never
// carries: the defuse kit (models.DefuseKitName), armor and the helmet
// over it (the exact "Kevlar Vest" / "Kevlar + Helmet" spellings
// EqKevlar/EqHelmet stringify to). The handler reads those three off the
// pawn's item services (the death-drop kit read's path) — they are
// arguments here so this half stays pure and plain-node testable.
//
// An entry with no name (EqUnknown, whose String() is the literal
// "UNKNOWN") is dropped: a loadout row only ever holds a name a reader or
// the icon map can resolve. The flags never duplicate an inventory
// spelling of the same item, and the vest row is the helmet row's
// subsumed case (never both). Sampled at the same instant and from the
// same participant as moneySample.equip (the handler below), so the two
// row sets share their key. Pure — freeze_equip_test.go pins it.
func freezeGearOf(weapons []*common.Equipment, kit, helmet bool, armor int) []gearItem {
	counts := map[string]int{}
	owners := map[string]string{}
	for _, w := range weapons {
		if w == nil {
			continue
		}
		name := w.Type.String()
		if name == "" || name == "UNKNOWN" {
			continue
		}
		counts[name]++
		owners[name] = originalOwnerOf(w)
	}
	pose := func(name string) { // one row, never twice
		if counts[name] == 0 {
			counts[name] = 1
		}
	}
	if kit {
		pose(models.DefuseKitName)
	}
	if armor > 0 {
		if helmet {
			pose("Kevlar + Helmet")
		} else {
			pose("Kevlar Vest")
		}
	}
	out := make([]gearItem, 0, len(counts))
	for _, name := range slices.Sorted(maps.Keys(counts)) {
		owner := ""
		if counts[name] == 1 { // a quantized row names no single owner
			owner = owners[name]
		}
		out = append(out, gearItem{name: name, qty: counts[name], owner: owner})
	}
	return out
}

// utilEquipmentTypes is extract's copy of the utility set: the equipment
// types a player's ACTIVE weapon must be for the frame's held-utility note
// (noteHeldUtil — the death-drop "last held util" rule — and
// noteHeldGrenade's snapshot, both per-frame from FrameDone). The parser
// gate sees equipment TYPES, not the canonical names models.IsUtilityWeapon
// keys on (demoinfocs resolves the raw weapon string to a type first), so
// the two representations are pinned together by
// TestUtilityWeaponSetsIdentical — a grenade added here must be added to
// models.utilityWeaponKinds too.
var utilEquipmentTypes = []common.EquipmentType{
	common.EqHE, common.EqMolotov, common.EqIncendiary, common.EqDecoy, common.EqSmoke, common.EqFlash,
}

// isUtilityEquipment reports whether t is one of utilEquipmentTypes.
func isUtilityEquipment(t common.EquipmentType) bool {
	for _, u := range utilEquipmentTypes {
		if u == t {
			return true
		}
	}
	return false
}

// bombSite renders the raw site rune as "A"/"B"; anything else is "".
func bombSite(s events.Bombsite) string {
	switch s {
	case events.BombsiteA:
		return "A"
	case events.BombsiteB:
		return "B"
	default:
		return ""
	}
}

// playerKey returns the accumulator key for a participant: its SteamID64, or
// a synthetic 0xFF-prefixed key derived from the entity-ID for bots (which
// have no SteamID64). The 0xFF prefix cannot collide with a real SteamID64.
func playerKey(pl *common.Player) uint64 {
	if pl == nil {
		return 0
	}
	if pl.SteamID64 != 0 {
		return pl.SteamID64
	}
	return 0xFF00000000000000 | uint64(pl.EntityID&0x0FFFFFFF)
}

// isBotKey reports whether an accumulator key is the synthetic bot key.
func isBotKey(key uint64) bool {
	return models.IsBotKey(key)
}

// keyStr is the string form of an accumulator key ("" for none) — the
// SteamID64 join key used across models rows.
func keyStr(key uint64) string {
	if key == 0 {
		return ""
	}
	return strconv.FormatUint(key, 10)
}

// posPtrs converts a world position into the Event.Pos* triple. The zero
// vector means "no position available" (demoinfocs reports {0,0,0} when
// the pawn/entity backing the position is gone) — it yields nils so the
// store keeps the column NULL instead of stamping a bogus map-center point.
func posPtrs(v r3.Vector) (px, py, pz *float64) {
	if v.X == 0 && v.Y == 0 && v.Z == 0 {
		return nil, nil, nil
	}
	x, y, z := v.X, v.Y, v.Z
	return &x, &y, &z
}

// pos3 is posPtrs for plain coordinates (grenade blasts carry x/y/z
// already extracted from the event).
func pos3(x, y, z float64) (px, py, pz *float64) {
	if x == 0 && y == 0 && z == 0 {
		return nil, nil, nil
	}
	return &x, &y, &z
}

// bombPos reads the bomb entity's position at handler time (nils when the
// bomb has no known location yet — gs.Bomb() itself is never nil).
// plantedC4Value reads one float property of the planted C4 entity
// (CPlantedC4: m_flTimerLength, m_flDefuseLength). nil when the entity or the
// property is absent, or the value is not positive: an unread value is
// unknown, never a default. The timer is set at the plant; the defuse length
// is set at the defuse start (0 before it), so each caller reads it when its
// row is written.
func plantedC4Value(gs *demoinfocs.GameState, prop string) *float64 {
	if gs == nil {
		return nil
	}
	// At most one CPlantedC4 is live at a time: the golden demos never hold two
	// at once (a probe over all seven counted a maximum of 1 per frame), so the
	// map order below cannot pick a different entity than the live one.
	for _, e := range gs.Entities() {
		if e == nil || e.ServerClass() == nil || e.ServerClass().Name() != "CPlantedC4" {
			continue
		}
		v, ok := e.PropertyValue(prop)
		if !ok {
			return nil
		}
		f := float64(v.Float())
		if f <= 0 {
			return nil
		}
		return &f
	}
	return nil
}

func bombPos(gs *demoinfocs.GameState) (px, py, pz *float64) {
	if gs == nil {
		return nil, nil, nil
	}
	return posPtrs(gs.Bomb().Position())
}

// livingPos is one living participant at a death tick: the player's key,
// and its world position (known=false when the source had none).
type livingPos struct {
	key   uint64
	pos   r3.Vector
	known bool
}

// alivePositions returns every participant alive at this death tick, with
// the position it stood at, for the death_positions rows (the trade
// opportunity input: analytics.ComputeContextDeferCareer tests each living teammate of the
// victim against the victim's death position). The victim is excluded: its
// own row is written from the kill's death position. Players with no key
// are skipped; a zero vector is an unknown position (the posPtrs
// convention) and is kept with known=false, so the teammate still counts as
// alive for the traded-death denominator.
func alivePositions(gs *demoinfocs.GameState, victim *common.Player) []livingPos {
	if gs == nil {
		return nil
	}
	var out []livingPos
	for _, team := range []common.Team{common.TeamCounterTerrorists, common.TeamTerrorists} {
		for _, p := range gs.Participants().TeamMembers(team) {
			if p == nil || !p.IsAlive() || p == victim {
				continue
			}
			key := playerKey(p)
			if key == 0 {
				continue
			}
			pos := p.Position()
			known := !(pos.X == 0 && pos.Y == 0 && pos.Z == 0)
			out = append(out, livingPos{key: key, pos: pos, known: known})
		}
	}
	return out
}

// detailJSON marshals a compact derived detail object. Values are plain
// strings/numbers/bools, so marshaling cannot fail in practice.
func detailJSON(v map[string]any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "{}"
	}
	return string(b)
}

// gameEventPayloadJSON converts a decoded legacy game-event payload (the
// generic escape hatch every GenericGameEvent carries) into JSON without
// leaking any demoinfocs/protobuf type.
func gameEventPayloadJSON(data map[string]*msg.CMsgSource1LegacyGameEventKeyT) string {
	if len(data) == 0 {
		return "{}"
	}
	out := make(map[string]any, len(data))
	for k, v := range data {
		out[k] = gameEventValue(v)
	}
	b, err := json.Marshal(out)
	if err != nil {
		return "{}"
	}
	return string(b)
}

// gameEventValue unwraps the payload key's single populated field.
func gameEventValue(k *msg.CMsgSource1LegacyGameEventKeyT) any {
	if k == nil {
		return nil
	}
	if v := k.ValString; v != nil {
		return *v
	}
	if v := k.ValFloat; v != nil {
		f := float64(*v)
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return 0
		}
		return f
	}
	if v := k.ValLong; v != nil {
		return *v
	}
	if v := k.ValShort; v != nil {
		return *v
	}
	if v := k.ValByte; v != nil {
		return *v
	}
	if v := k.ValBool; v != nil {
		return *v
	}
	if v := k.ValUint64; v != nil {
		return *v
	}
	return nil
}

// payloadFlag reads one boolean field from a raw game-event payload (the
// JSON gameEventPayloadJSON produced). Unknown is NIL, never false: an
// unparseable payload, a missing key or a non-bool value gives nil. Used for
// player_death's `attackerinair` (see agg.pairRaw).
func payloadFlag(payload, field string) *bool {
	var m map[string]any
	if err := json.Unmarshal([]byte(payload), &m); err != nil {
		return nil
	}
	b, ok := m[field].(bool)
	if !ok {
		return nil
	}
	return &b
}
