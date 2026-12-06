package extract

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// fireOutKey identifies one inferno's stream: the stored round plus the
// INFERNO entity id — fires.json's key (sidecar fires.go), the same key
// the cell samples and the flame-out stamp ride.
type fireOutKey struct {
	round, entity int
}

// fireOutPair is one FIFO-paired generic startburn→expire record
// (world.js loadAreaEnds' rule: rows in stored order, keyed
// (round, entityid), each end consuming only a PRECEDING start).
type fireOutPair struct{ start, end int }

// Characterization + golden pin for the per-fire flame-out stamp
// (firecells.go FireCellSink.AddFireOut → fires.json's `o`): a full
// extract parse of the golden demo must deliver exactly one stamp per
// fire, on the SAME (round, inferno entity) key as that fire's cell
// stream, agreeing within one tick with the stream's own observed
// flame-out — the tick its LAST cell died (positions never move after
// birth, so the final emission is the last cell's death; the same
// observed active→0 counter TestGoldenInfernoCellsNetworked pins
// against the event).
//
// It also measures, per fire, the delta between the captured FireOut and
// the PAIRED generic inferno_expire — the end the replay draws today
// (world.js loadAreaEnds). The table is the decision input for the
// consume side — MEASURED on golden: delta 0 on all 88 fires (the
// generic inferno_expire lands on the flame-out's own tick, for natural
// burns and smoke-killed early ones alike), so the stamp cannot change
// a drawn end where the pair exists; it only fixes fires whose expire
// pair is MISSING (today: the natural-lifetime guess).
//
// Skip-if-absent: needs the LFS-pulled golden de_cache demo, skips in
// -short (one whole-demo parse). No network.
func TestGoldenFireOutStamp(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping golden-demo parse in -short mode")
	}
	sink := &recordingFireSink{}
	m, err := Parse(context.Background(), openGoldenDemo(t), ParseOptions{FireCells: sink})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}

	// The observed flame-out per fire: its stream's LAST sample tick and
	// the state that emission left behind (must be a death).
	lastTick := map[fireOutKey]int{}
	lastBurning := map[fireOutKey]bool{}
	fires := map[fireOutKey]bool{}
	for _, d := range sink.samples {
		k := fireOutKey{d.Round, d.Sample.Entity}
		fires[k] = true
		if t0, seen := lastTick[k]; !seen || d.Sample.Tick >= t0 {
			lastTick[k] = d.Sample.Tick
			lastBurning[k] = d.Sample.Burning
		}
	}

	// The captured stamps, one per (round, entity).
	stamps := map[fireOutKey]int{}
	for _, o := range sink.outs {
		k := fireOutKey{o.Round, o.Entity}
		if prev, dup := stamps[k]; dup {
			t.Errorf("duplicate fire-out stamp for round %d entity %d: %d then %d",
				o.Round, o.Entity, prev, o.Tick)
			continue
		}
		stamps[k] = o.Tick
	}
	t.Logf("fires with a cell stream=%d fire-out stamps=%d", len(fires), len(stamps))
	if len(fires) != 88 {
		t.Errorf("fires with a cell stream = %d, want 88 (the golden startburn count)", len(fires))
	}
	if len(stamps) != len(fires) {
		t.Errorf("fire-out stamps = %d over %d fires — every fire must be stamped",
			len(stamps), len(fires))
	}

	// Agreement with the observed flame-out: |stamp − last death tick| ≤ 1,
	// the same tolerance the event-vs-observed pin uses.
	mismatch := 0
	for k := range fires {
		stamp, ok := stamps[k]
		if !ok {
			t.Errorf("round %d entity %d: no fire-out stamp", k.round, k.entity)
			continue
		}
		if lastBurning[k] {
			t.Errorf("round %d entity %d: stream's last sample still burns at %d",
				k.round, k.entity, lastTick[k])
		}
		if d := absInt(stamp - lastTick[k]); d > 1 {
			mismatch++
			t.Errorf("round %d entity %d: stamp %d vs observed flame-out %d (delta %d, want ≤ 1)",
				k.round, k.entity, stamp, lastTick[k], d)
		}
	}
	for k := range stamps {
		if !fires[k] {
			t.Errorf("round %d entity %d: stamp with no cell stream", k.round, k.entity)
		}
	}
	if mismatch > 0 {
		t.Errorf("%d stamps disagree with the observed flame-out by >1 tick", mismatch)
	}

	// ---- FireOut vs the PAIRED generic inferno_expire (world.js rule) ----
	pairs := pairGenericFires(m.GenericEvents)
	t.Logf("startburn→inferno_expire FIFO pairs=%d (of %d stamped fires)", len(pairs), len(stamps))

	// The delta table: FireOut − paired expire, per fire, plus the
	// histogram the report quotes.
	deltas := map[int]int{}
	var lines []string
	missing := 0
	for k, st := range stamps {
		pr, ok := pairs[k]
		if !ok {
			missing++
			lines = append(lines, fmt.Sprintf("round %d ent %d: fireOut %d | NO PAIR", k.round, k.entity, st))
			continue
		}
		d := st - pr.end
		deltas[d]++
		lines = append(lines, fmt.Sprintf("round %d ent %d: start %d fireOut %d expire %d delta %+d",
			k.round, k.entity, pr.start, st, pr.end, d))
		// Measured on golden (2026-12-05): the generic inferno_expire is
		// dispatched on the SAME tick as the flame-out — for the natural
		// burns (start→end 352/449/450) AND the smoke-killed early ones
		// (14/72/212/277). So the recorded end the replay draws today
		// already equals FireOut everywhere here; the stamp only changes
		// a drawn end where the expire pair is MISSING (unpaired row →
		// the natural-lifetime guess today). A non-zero delta on golden
		// means either the capture or the pairing drifted.
		if d != 0 {
			t.Errorf("round %d entity %d: FireOut %d vs paired expire %d (delta %+d, golden says 0)",
				k.round, k.entity, st, pr.end, d)
		}
		if st <= pr.start {
			t.Errorf("round %d entity %d: flame-out %d is not after its start %d",
				k.round, k.entity, st, pr.start)
		}
	}
	if missing > 0 {
		t.Errorf("%d stamped fires have no startburn→expire pair", missing)
	}
	sort.Strings(lines)
	for _, l := range lines {
		t.Logf("%s", l)
	}
	keys := make([]int, 0, len(deltas))
	for d := range deltas {
		keys = append(keys, d)
	}
	sort.Ints(keys)
	hist := ""
	for _, d := range keys {
		hist += fmt.Sprintf(" %d:%d", d, deltas[d])
	}
	t.Logf("FireOut − paired inferno_expire histogram:%s", hist)
}

// pairGenericFires replicates world.js loadAreaEnds' FIFO pairing over
// the stored generic rows: (round, entityid) keyed, start ticks queued
// in row order, each inferno_expire consuming the earliest PRECEDING
// start. Rows that cannot honestly pair (no entityid, end before every
// waiting start) are skipped, never force-matched.
func pairGenericFires(rows []models.GenericEvent) map[fireOutKey]fireOutPair {
	waiting := map[fireOutKey][]int{}
	out := map[fireOutKey]fireOutPair{}
	for _, g := range rows {
		if g.Name != "inferno_startburn" && g.Name != "inferno_expire" {
			continue
		}
		id, ok := genericPayloadEntityID(g.PayloadJSON)
		if !ok {
			continue
		}
		k := fireOutKey{g.Round, id}
		if g.Name == "inferno_startburn" {
			waiting[k] = append(waiting[k], g.Tick)
			continue
		}
		q := waiting[k]
		if len(q) == 0 || g.Tick <= q[0] {
			continue // end precedes every waiting start → not this fire's end
		}
		out[k] = fireOutPair{start: q[0], end: g.Tick}
		waiting[k] = q[1:]
	}
	return out
}

// genericPayloadEntityID — the pairing id out of one generic row's
// payload (`entityid`, the same key world.js genericEntityId reads):
// absent / non-numeric / 0 → ok=false (never a guessed id).
func genericPayloadEntityID(payload string) (int, bool) {
	var raw map[string]any
	if err := json.Unmarshal([]byte(payload), &raw); err != nil {
		return 0, false
	}
	switch v := raw["entityid"].(type) {
	case float64:
		if v > 0 {
			return int(v), true
		}
	case string:
		if f, err := strconv.ParseFloat(v, 64); err == nil && f > 0 {
			return int(f), true
		}
	}
	return 0, false
}
