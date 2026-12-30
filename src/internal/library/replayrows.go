package library

import (
	"encoding/json"
	"strconv"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/sidecar"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// ReplayRows reads one match's replay event rows (rows.json) from the store
// right after SaveExtracted, before any analysis: the draw kinds and the
// connection kinds (sidecar.ReplayRowKinds), keyed by events.seq. weapon_drop
// rows (death_drops) are not read, and the analysis fields are not projected
// (sidecar.RowFact). The store's read is the oracle; the golden test compares
// the written stream against it.
func ReplayRows(st *store.Store, matchID int64) ([]sidecar.RowFact, error) {
	rows, err := st.GetEvents(models.EventFilter{MatchID: matchID, Kinds: sidecar.ReplayRowKinds, Limit: store.MaxEventLimit})
	if err != nil {
		return nil, err
	}
	var detailIDs []int64
	for _, r := range rows {
		if isGrenadeRowKind(r.Kind) || r.Kind == models.EventWeaponPickup || r.Kind == models.EventItemLand ||
			r.Kind == models.EventBombPlant || r.Kind == models.EventBombDefuseStart {
			detailIDs = append(detailIDs, r.ID)
		}
	}
	details := map[int64]string{}
	if len(detailIDs) > 0 {
		dets, err := st.GetEventDetails(detailIDs)
		if err != nil {
			return nil, err
		}
		for _, d := range dets {
			details[d.ID] = d.DetailJSON
		}
	}
	out := make([]sidecar.RowFact, 0, len(rows))
	for _, r := range rows {
		f := sidecar.RowFact{
			Seq: r.Seq, Tick: r.Tick, Round: r.Round, Kind: r.Kind,
			Attacker: r.Attacker, AttackerName: r.AttackerName,
			Victim: r.Victim, VictimName: r.VictimName,
			Assister: r.Assister, AssisterName: r.AssisterName,
			Weapon: r.Weapon, Headshot: r.Headshot, Wallbang: r.Wallbang, Noscope: r.Noscope,
			AttackerInAir: r.AttackerInAir, PostMatch: r.PostMatch,
			Distance: r.Distance, Hitgroup: r.Hitgroup, Dmg: r.Dmg, Site: r.Site,
			PosX: r.PosX, PosY: r.PosY, PosZ: r.PosZ,
			AttackerPosX: r.AttackerPosX, AttackerPosY: r.AttackerPosY, AttackerPosZ: r.AttackerPosZ,
		}
		if isGrenadeRowKind(r.Kind) {
			f.Entity = grenadeEntity(details[r.ID])
		}
		if r.Kind == models.EventWeaponPickup {
			f.Cat = pickupCat(details[r.ID])
		}
		if r.Kind == models.EventItemLand {
			f.Weapon = itemLandCategory(details[r.ID])
		}
		if r.Kind == models.EventBombPlant {
			f.C4TimerS = detailFloat(details[r.ID], "c4TimerS")
		}
		if r.Kind == models.EventBombDefuseStart {
			f.DefuseS = detailFloat(details[r.ID], "defuseS")
		}
		out = append(out, f)
	}
	return out, nil
}

// isGrenadeRowKind marks the grenade kinds whose detail payload carries the
// projectile entity (world.js GRENADE_KINDS).
func isGrenadeRowKind(kind string) bool {
	return kind == "grenade_throw" || kind == "grenade" || kind == "grenade_bounce"
}

// grenadeEntity reads the detail payload's entity the way the frontend did
// (world.js grenadeEntity): Number(entity) kept only when it is a positive
// finite number. Anything else is nil (entity-less, the renderer's fallback).
func grenadeEntity(detail string) *int {
	var p map[string]any
	if detail == "" || json.Unmarshal([]byte(detail), &p) != nil {
		return nil
	}
	var n float64
	switch v := p["entity"].(type) {
	case float64:
		n = v
	case string:
		f, err := strconv.ParseFloat(v, 64)
		if err != nil {
			return nil
		}
		n = f
	default:
		return nil
	}
	if !(n > 0) || n > 1<<53 {
		return nil
	}
	e := int(n)
	return &e
}

// detailFloat reads one numeric key of a detail payload (extract's bomb rows
// store c4TimerS / defuseS only when the demo carried the value). A missing key,
// a payload that does not parse or a non-positive value is nil: unknown.
func detailFloat(detail, key string) *float64 {
	var p map[string]any
	if detail == "" || json.Unmarshal([]byte(detail), &p) != nil {
		return nil
	}
	v, ok := p[key].(float64)
	if !ok || !(v > 0) {
		return nil
	}
	return &v
}

// itemLandCategory reads an item_land row's category (detail_json category,
// extract itemLandDefs: "Rifle", "HEGrenade", "Defuser", …) into rows.json's
// weapon column, the one string column a landing row has. The frontend's
// DROP_GROUPS maps it to the impact sound; a missing payload reads "" and
// plays nothing rather than a guessed group.
func itemLandCategory(detail string) string {
	var p map[string]any
	if detail == "" || json.Unmarshal([]byte(detail), &p) != nil {
		return ""
	}
	cat, _ := p["category"].(string)
	return cat
}

// pickupCat reads a weapon_pickup row's stored classification (detail_json
// cat, extract dropCat) into rows.json's cat column. A missing payload or a
// non-string cat reads "" and encodes as null: the row then fails the
// frontend's drop-layer membership test rather than being guessed into one.
func pickupCat(detail string) string {
	var p map[string]any
	if detail == "" || json.Unmarshal([]byte(detail), &p) != nil {
		return ""
	}
	cat, _ := p["cat"].(string)
	return cat
}

// ReplayDetails reads the event detail payloads Replay's detail pane shows, for
// the feed's kinds (the rows.json kinds plus the death drops), keyed by seq. The
// store's GetEventDetails is the oracle; ids are read in chunks to bound the
// statement size.
func ReplayDetails(st *store.Store, matchID int64) ([]sidecar.DetailFact, error) {
	kinds := append(append([]string{}, sidecar.ReplayRowKinds...), "weapon_drop")
	events, err := st.GetEvents(models.EventFilter{MatchID: matchID, Kinds: kinds, Limit: store.MaxEventLimit})
	if err != nil {
		return nil, err
	}
	const chunk = 500
	seqOf := make(map[int64]int, len(events))
	ids := make([]int64, 0, len(events))
	for _, e := range events {
		seqOf[e.ID] = e.Seq
		ids = append(ids, e.ID)
	}
	var out []sidecar.DetailFact
	for start := 0; start < len(ids); start += chunk {
		end := min(start+chunk, len(ids))
		dets, err := st.GetEventDetails(ids[start:end])
		if err != nil {
			return nil, err
		}
		for _, d := range dets {
			out = append(out, sidecar.DetailFact{Seq: seqOf[d.ID], DetailJSON: d.DetailJSON, RawJSON: d.RawJSON})
		}
	}
	return out, nil
}
