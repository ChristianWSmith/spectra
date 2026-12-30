package integration_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/analytics"
	"github.com/ChristianWSmith/spectra/internal/library"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/sidecar"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// TestGoldenReplayRowsEqualDatabase pins the replay row stream (rows.json)
// to the store reads in BOTH states it ships in (owner ruling, 2026-12-14):
//
//   - pre-analysis, the import's own write: the rows carry the round the import
//     OBSERVED at dispatch — the state a match whose analysis has not run (or
//     failed) really has on disk;
//   - post-analysis, the publish rewrite (library.RewriteReplayRounds, which
//     PublishAnalysis runs after every run's DB commits): the rows carry the
//     ATTRIBUTED round RoundAttribution wrote, so sidecar round == DB
//     attributed round and the feed scopes a boundary row the way the Match
//     view shows it.
//
// On every golden demo the rows written to disk, decoded, deep-equal the
// store's GetEvents for sidecar.ReplayRowKinds projected to the fields Replay
// reads, compared by seq and in the store's order. The kill-credit fields are
// absent and are not in the stream; weapon_drop rows (death_drops, analysis)
// never appear in it.
func TestGoldenReplayRowsEqualDatabase(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping golden-demo parse in -short mode")
	}
	files, err := filepath.Glob("../../../golden/*.dem.zst")
	if err != nil {
		t.Fatalf("glob golden demos: %v", err)
	}
	if len(files) == 0 {
		t.Skip("no golden demos present")
	}
	movedTotal, timers, defuses := 0, 0, 0
	for _, path := range files {
		name := filepath.Base(path)
		if skip, reason := shouldSkip(path); skip {
			t.Logf("%s: %s", name, reason)
			continue
		}
		m := parseGoldenDemo(t, path)
		dbDir := t.TempDir()
		st, err := store.Open(filepath.Join(dbDir, "replayrows.db"))
		if err != nil {
			t.Fatalf("open store: %v", err)
		}
		id, err := st.CreateMatchRow(path, "sha-"+name, 0)
		if err != nil {
			t.Fatalf("CreateMatchRow: %v", err)
		}
		if err := st.SaveExtracted(id, m); err != nil {
			t.Fatalf("%s: SaveExtracted: %v", name, err)
		}

		// Pre-analysis: the import's write, carrying the observed rounds.
		got, err := library.ReplayRows(st, id)
		if err != nil {
			t.Fatalf("%s: ReplayRows: %v", name, err)
		}
		if err := sidecar.WriteRows(dbDir, got); err != nil {
			t.Fatalf("%s: WriteRows: %v", name, err)
		}
		raw, err := sidecar.ReadRows(dbDir)
		if err != nil {
			t.Fatalf("%s: ReadRows: %v", name, err)
		}
		decoded := decodeRowsJSON(t, raw)
		t.Logf("%s: %d rows, rows.json %d bytes", name, len(decoded), len(raw))
		for _, f := range decoded {
			if f.C4TimerS != nil {
				timers++
			}
			if f.DefuseS != nil {
				defuses++
			}
		}

		want := oracleRows(t, st, id)
		if len(decoded) == 0 && len(want) == 0 {
			_ = st.Close()
			continue
		}
		if !reflect.DeepEqual(decoded, want) {
			t.Errorf("%s: rows.json differs from the store reads (got %d, want %d rows)", name, len(decoded), len(want))
		}

		// Post-analysis: the analysis run attributes the boundary rows, and the
		// publish's rewrite is what puts the attributed rounds on disk.
		cfg := analytics.ConfigFrom(models.AnalysisConfig{
			TradeWindowS:     5.0,
			TradeOppDistance: store.DefaultConfig.TradeOppDistance,
			VisGridN:         store.DefaultConfig.VisGridN, VisRequired: store.DefaultConfig.VisRequired, VisMaxDistance: store.DefaultConfig.VisMaxDistance,
		}, defaultBuy(), 0)
		if err := analytics.ComputeContextDeferCareer(context.Background(), st, id, cfg, nil); err != nil {
			t.Fatalf("%s: analytics.ComputeContextDeferCareer: %v", name, err)
		}
		if err := library.RewriteReplayRounds(st, id, dbDir); err != nil {
			t.Fatalf("%s: RewriteReplayRounds: %v", name, err)
		}
		rawAfter, err := sidecar.ReadRows(dbDir)
		if err != nil {
			t.Fatalf("%s: ReadRows (after analysis): %v", name, err)
		}
		decodedAfter := decodeRowsJSON(t, rawAfter)
		wantAfter := oracleRows(t, st, id)
		if !reflect.DeepEqual(decodedAfter, wantAfter) {
			t.Errorf("%s: rows.json after analysis differs from the attributed store reads (got %d, want %d rows)", name, len(decodedAfter), len(wantAfter))
		}
		moved := 0
		if len(decodedAfter) == len(decoded) {
			for i := range decodedAfter {
				if decoded[i].Round != decodedAfter[i].Round {
					moved++
				}
			}
		}
		movedTotal += moved
		t.Logf("%s: %d of %d rows rewritten to the attributed round", name, moved, len(decodedAfter))
		_ = st.Close()
	}
	// Non-vacuity: the rewrite exists because boundary rows really move on the
	// golden pool. A zero here means the pin proves nothing — investigate the
	// attribution rule (or the demo pool) rather than deleting this.
	if movedTotal == 0 {
		t.Error("no golden row moved round under RoundAttribution: the post-analysis pin is vacuous")
	}
	if timers == 0 || defuses == 0 {
		t.Errorf("golden rows carry %d C4 timers and %d defuse lengths: the bomb columns are unchecked", timers, defuses)
	}
}

// decodeRowsJSON reads rows.json back into RowFacts with this test's own
// reader, the layout sidecar/rows.go documents. Production reads the file in
// the frontend (expandRows, pinned by eventstream.test.js); this copy exists
// so the golden check decodes the bytes the import wrote.
func decodeRowsJSON(t *testing.T, raw []byte) []sidecar.RowFact {
	t.Helper()
	var doc struct {
		S    []string `json:"s"`
		Rows [][]any  `json:"rows"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("rows.json: %v", err)
	}
	str := func(v any) string {
		f, ok := v.(float64)
		if !ok || int(f) < 0 || int(f) >= len(doc.S) {
			t.Fatalf("rows.json: string index %v out of range", v)
		}
		return doc.S[int(f)]
	}
	num := func(v any) float64 {
		f, _ := v.(float64)
		return f
	}
	opt := func(v any) *float64 {
		f, ok := v.(float64)
		if !ok {
			return nil
		}
		return &f
	}
	var out []sidecar.RowFact
	for _, r := range doc.Rows {
		if len(r) != 26 {
			t.Fatalf("rows.json: a row has %d columns, want 26", len(r))
		}
		flags := int(num(r[11]))
		f := sidecar.RowFact{
			Seq: int(num(r[0])), Tick: int(num(r[1])), Round: int(num(r[2])),
			Kind: str(r[3]), Attacker: str(r[4]), AttackerName: str(r[5]),
			Victim: str(r[6]), VictimName: str(r[7]),
			Assister: str(r[8]), AssisterName: str(r[9]), Weapon: str(r[10]),
			Headshot: flags&1 != 0, Wallbang: flags&2 != 0, Noscope: flags&4 != 0,
			AttackerInAir: inAirFlag(flags), PostMatch: flags&16 != 0,
			Distance: num(r[12]), Hitgroup: str(r[13]), Dmg: int(num(r[14])), Site: str(r[15]),
			PosX: opt(r[16]), PosY: opt(r[17]), PosZ: opt(r[18]),
			AttackerPosX: opt(r[19]), AttackerPosY: opt(r[20]), AttackerPosZ: opt(r[21]),
		}
		if e := opt(r[22]); e != nil {
			n := int(*e)
			f.Entity = &n
		}
		if r[23] != nil { // null = no cat (a non-pickup row)
			f.Cat = str(r[23])
		}
		f.C4TimerS, f.DefuseS = opt(r[24]), opt(r[25])
		out = append(out, f)
	}
	return out
}

// oracleRows reads the store the way Replay did (GetEvents over the stream's
// kinds, every page) and projects each row to the fields rows.json carries.
// The grenade entity is read from the detail payload with the frontend's rule.
func oracleRows(t *testing.T, st *store.Store, matchID int64) []sidecar.RowFact {
	t.Helper()
	events, err := st.GetEvents(models.EventFilter{MatchID: matchID, Kinds: sidecar.ReplayRowKinds, Limit: store.MaxEventLimit})
	if err != nil {
		t.Fatalf("GetEvents: %v", err)
	}
	var out []sidecar.RowFact
	var lastSeq int
	for _, e := range events {
		if e.Kind == "weapon_drop" {
			t.Errorf("GetEvents returned a weapon_drop row (seq %d): death drops must stay out of rows.json", e.Seq)
		}
		if e.Seq < lastSeq {
			t.Errorf("GetEvents order: seq %d after %d", e.Seq, lastSeq)
		}
		lastSeq = e.Seq
		f := sidecar.RowFact{
			Seq: e.Seq, Tick: e.Tick, Round: e.Round, Kind: e.Kind,
			Attacker: e.Attacker, AttackerName: e.AttackerName, Victim: e.Victim, VictimName: e.VictimName,
			Assister: e.Assister, AssisterName: e.AssisterName, Weapon: e.Weapon,
			Headshot: e.Headshot, Wallbang: e.Wallbang, Noscope: e.Noscope,
			AttackerInAir: e.AttackerInAir, PostMatch: e.PostMatch,
			Distance: e.Distance, Hitgroup: e.Hitgroup, Dmg: e.Dmg, Site: e.Site,
			PosX: e.PosX, PosY: e.PosY, PosZ: e.PosZ,
			AttackerPosX: e.AttackerPosX, AttackerPosY: e.AttackerPosY, AttackerPosZ: e.AttackerPosZ,
		}
		if e.Kind == "grenade" || e.Kind == "grenade_throw" || e.Kind == "grenade_bounce" || e.Kind == "weapon_pickup" || e.Kind == "item_land" ||
			e.Kind == "bomb_plant" || e.Kind == "bomb_defuse_start" {
			dets, err := st.GetEventDetails([]int64{e.ID})
			if err != nil {
				t.Fatalf("GetEventDetails: %v", err)
			}
			if len(dets) == 1 {
				switch e.Kind {
				case "weapon_pickup":
					f.Cat = oraclePickupCat(dets[0].DetailJSON)
				case "item_land":
					f.Weapon = oracleItemLandCategory(dets[0].DetailJSON)
				case "bomb_plant":
					f.C4TimerS = oracleSeconds(dets[0].DetailJSON, "c4TimerS")
				case "bomb_defuse_start":
					f.DefuseS = oracleSeconds(dets[0].DetailJSON, "defuseS")
				default:
					f.Entity = oracleEntity(dets[0].DetailJSON)
				}
			}
		}
		out = append(out, f)
	}
	return out
}

// oracleItemLandCategory is library.itemLandCategory: an item_land row's
// category (detail_json category) is rows.json's weapon column, the one
// string column a landing row has; a missing payload reads "".
func oracleItemLandCategory(detail string) string {
	var p map[string]any
	if detail == "" || json.Unmarshal([]byte(detail), &p) != nil {
		return ""
	}
	cat, _ := p["category"].(string)
	return cat
}

// oracleEntity is world.js grenadeEntity: Number(entity), kept when positive.
func oracleEntity(detail string) *int {
	var p map[string]any
	if detail == "" || json.Unmarshal([]byte(detail), &p) != nil {
		return nil
	}
	n, ok := p["entity"].(float64)
	if !ok || !(n > 0) {
		return nil
	}
	e := int(n)
	return &e
}

// oracleSeconds is library.detailFloat: a bomb row's length in seconds, kept
// when positive; a value the demo did not carry is nil.
func oracleSeconds(detail, key string) *float64 {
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

// oraclePickupCat is library.pickupCat: the detail's string cat, else "".
func oraclePickupCat(detail string) string {
	var p map[string]any
	if detail == "" || json.Unmarshal([]byte(detail), &p) != nil {
		return ""
	}
	cat, _ := p["cat"].(string)
	return cat
}

// inAirFlag decodes the replay rows' attacker-in-air bit: unknown (the
// known bit unset) is nil, never false.
func inAirFlag(flags int) *bool {
	if flags&32 == 0 {
		return nil
	}
	v := flags&8 != 0
	return &v
}
