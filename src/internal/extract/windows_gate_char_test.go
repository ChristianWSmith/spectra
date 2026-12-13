package extract

// Golden detection-gate characterization (owner ruling 2026-12-06: "the
// only thing smokes do is impact visibility DURING that detection"). One
// golden parse feeds BOTH sides of the comparison: the production build
// (gate on) and a replay of the same frames, ticks, occluder and smoke
// clouds with gate=false — the pre-gate baseline. The test reports the
// window/sighting delta table and then runs the full metric compute over
// each window set in its own store, so every stored value that moves is
// listed (the gate's blast radius through detection; metric SQL never
// mentions smoke).
//
// The occluder is pass-through, the established pattern for window tests
// on golden (door_timeline_golden_test, the flag delta test): it isolates
// SMOKE's contribution to visibility from the map geometry.
//
// Skips in -short and when the golden demo is absent or an LFS pointer.
// No network.

import (
	"context"
	"fmt"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/analytics"
	"github.com/ChristianWSmith/spectra/internal/encounter"
	"github.com/ChristianWSmith/spectra/internal/metrics/eagertest"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// gateRecKind discriminates the merged frame/tick event stream: Parse
// delivers wc.add and wc.addTicks interleaved per frame, and the replay
// must reproduce that order exactly (addTicks only enriches the most
// recently added frame, so an all-frames-then-all-ticks replay would lose
// every weapon/speed value but the last frame's).
type gateRecKind int

const (
	gateRecFrame gateRecKind = iota
	gateRecTick
)

type gateRecEvent struct {
	kind    gateRecKind
	tick    int32
	players []PositionPlayer
	round   int
	rate    float64
	samples []models.TickSample
}

// gateRecorder is PositionSink plus the counted-frame samples hook
// (ParseOptions.countedSamples) at once: it copies every delivery (the parse
// reuses its buffers) into one ordered stream, preserving the exact
// interleaving the production windowCollector consumed.
type gateRecorder struct {
	events []gateRecEvent
}

func (r *gateRecorder) AddFrame(tick int32, players []PositionPlayer) error {
	cp := make([]PositionPlayer, len(players))
	copy(cp, players)
	r.events = append(r.events, gateRecEvent{kind: gateRecFrame, tick: tick, players: cp})
	return nil
}

func (r *gateRecorder) addTicks(tick int32, round int, rate float64, samples []models.TickSample) {
	cp := make([]models.TickSample, len(samples))
	copy(cp, samples)
	r.events = append(r.events, gateRecEvent{kind: gateRecTick, tick: tick, round: round, rate: rate, samples: cp})
}

// totalSamples / totalEncounters size one window set for the delta table.
func totalSamples(wins []models.EncounterWindow) int {
	n := 0
	for _, w := range wins {
		n += len(w.Samples)
	}
	return n
}

func totalEncounters(wins []models.EncounterWindow) int {
	n := 0
	for _, w := range wins {
		n += len(w.Encounters)
	}
	return n
}

// gatePair groups windows by their player pair and round — the unit the
// pre/gated delta is reported per (a pair gaining or losing windows is
// how truncation, splits and enemy retargeting surface).
type gatePair struct {
	round  int
	p1, p2 string
}

func pairWindows(wins []models.EncounterWindow) map[gatePair][]models.EncounterWindow {
	out := map[gatePair][]models.EncounterWindow{}
	for _, w := range wins {
		k := gatePair{round: w.Round, p1: w.P1, p2: w.P2}
		out[k] = append(out[k], w)
	}
	return out
}

// metricValueDump saves the match with wins into a fresh store and runs
// the full eager compute (extract → analytics → every enabled metric),
// returning every stored value keyed by its row identity. Two dumps — one
// per window set — are diffed to list exactly which values the gate moved.
func metricValueDump(t *testing.T, label string, m *models.ExtractedMatch, wins []models.EncounterWindow) map[string]string {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "gate-"+label+".db"))
	if err != nil {
		t.Fatalf("store.Open(%s): %v", label, err)
	}
	defer func() { _ = st.Close() }()
	id, err := st.CreateMatchRow("gate-char-"+label, "sha-gate-"+label, 0)
	if err != nil {
		t.Fatalf("CreateMatchRow(%s): %v", label, err)
	}
	if err := st.SaveExtracted(id, m); err != nil {
		t.Fatalf("SaveExtracted(%s): %v", label, err)
	}
	if err := st.SaveEncounterWindows(id, wins, "eb-v1"); err != nil {
		t.Fatalf("SaveEncounterWindows(%s): %v", label, err)
	}
	if err := st.SetMatchStatus(id, "ready", ""); err != nil {
		t.Fatalf("SetMatchStatus(%s): %v", label, err)
	}
	in, err := st.GetAnalysisInput()
	if err != nil {
		t.Fatalf("GetAnalysisInput(%s): %v", label, err)
	}
	if err := analytics.Compute(st, id, analytics.ConfigFrom(in.Config, in.Buy, 0)); err != nil {
		t.Fatalf("analytics.Compute(%s): %v", label, err)
	}
	if err := eagertest.All(ctx, st); err != nil {
		t.Fatalf("eagertest.All(%s): %v", label, err)
	}
	res, err := st.RunReadOnly(
		`SELECT m.name, v.match_id, v.subject_key, v.dim, v.value_key,
			v.scope_steam_id, v.scope_round, v.scope_window, v.scope_map,
			v.scope_side, v.scope_baseline, v.value
			FROM metric_values AS v JOIN metrics AS m ON m.id = v.metric_id`,
		nil, 1000000, 120000)
	if err != nil {
		t.Fatalf("value dump(%s): %v", label, err)
	}
	if res.Truncated {
		t.Fatalf("value dump(%s) hit the row cap — the diff would lie", label)
	}
	out := make(map[string]string, len(res.Rows))
	for _, row := range res.Rows {
		parts := make([]string, 11)
		for i := range parts {
			parts[i] = fmt.Sprint(row[i])
		}
		out[strings.Join(parts, "\x1f")] = fmt.Sprint(row[11])
	}
	return out
}

// TestGoldenDetectionGateCharacterization is the gate's evidence on
// golden: the pre/post-gate window and sighting delta from ONE parse,
// then the stored metric values each window set produces (every movement
// listed — values shift because DETECTION changed, never because SQL
// mentions smoke).
func TestGoldenDetectionGateCharacterization(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping full-demo parse in -short mode")
	}
	sink := &recordingSmokeVoxSink{}
	rec := &gateRecorder{}
	var occ encounter.Occluder
	factory := func(string, []encounter.DoorTrack) (encounter.Occluder, func(), error) {
		occ = func(int, [3]float64, [3]float64) bool { return false }
		return occ, func() {}, nil
	}
	m, err := Parse(context.Background(), openGoldenDemo(t), ParseOptions{
		SmokeVoxels:    sink,
		WindowOccluder: factory,
		Positions:      rec,
		countedSamples: rec.addTicks,
	})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(m.Windows) == 0 {
		t.Fatal("production build produced no windows on golden")
	}
	if occ == nil {
		t.Fatal("window occluder factory never ran")
	}

	// The replay: the same frames, ticks, occluder and joined smoke
	// clouds the production windowCollector consumed, detectable both ways.
	replay := &windowCollector{occ: occ}
	for _, ev := range rec.events {
		switch ev.kind {
		case gateRecFrame:
			replay.add(ev.tick, ev.players)
		case gateRecTick:
			replay.addTicks(ev.tick, ev.round, ev.rate, ev.samples)
		}
	}
	replay.voxels = materializeSmokeVoxels(copyRecs(sink.recs), heBlasts(m))

	gated, stGated := replay.detect(m, true)
	pre, stPre := replay.detect(m, false)
	if !reflect.DeepEqual(gated, m.Windows) {
		t.Fatalf("replayed gated detection differs from the production build: replay %d windows / %d samples, production %d windows / %d samples",
			len(gated), totalSamples(gated), len(m.Windows), totalSamples(m.Windows))
	}

	// --- The window/sighting delta table. ---
	t.Logf("windows: pre %d -> gated %d | samples: %d -> %d | encounters: %d -> %d",
		len(pre), len(gated), totalSamples(pre), totalSamples(gated),
		totalEncounters(pre), totalEncounters(gated))
	t.Logf("seeds: pre qualified %d / no-line-of-sight %d / skipped-covered %d | gated qualified %d / no-line-of-sight %d / skipped-covered %d",
		stPre.Seeds, stPre.NoLineOfSight, stPre.SkippedCovered,
		stGated.Seeds, stGated.NoLineOfSight, stGated.SkippedCovered)

	preBy, gatedBy := pairWindows(pre), pairWindows(gated)
	type pairRow struct {
		key            gatePair
		pw, gw, ps, gs int
	}
	keys := make([]gatePair, 0, len(preBy)+len(gatedBy))
	for k := range preBy {
		keys = append(keys, k)
	}
	for k := range gatedBy {
		if _, ok := preBy[k]; !ok {
			keys = append(keys, k)
		}
	}
	rows := make([]pairRow, 0, len(keys))
	for _, k := range keys {
		pw, gw := len(preBy[k]), len(gatedBy[k])
		var ps, gs int
		for _, w := range preBy[k] {
			ps += len(w.Samples)
		}
		for _, w := range gatedBy[k] {
			gs += len(w.Samples)
		}
		rows = append(rows, pairRow{key: k, pw: pw, gw: gw, ps: ps, gs: gs})
	}
	sort.Slice(rows, func(i, j int) bool {
		di := rows[i].ps - rows[i].gs
		if di < 0 {
			di = -di
		}
		dj := rows[j].ps - rows[j].gs
		if dj < 0 {
			dj = -dj
		}
		if di != dj {
			return di > dj
		}
		if rows[i].key.round != rows[j].key.round {
			return rows[i].key.round < rows[j].key.round
		}
		return rows[i].key.p1+rows[i].key.p2 < rows[j].key.p1+rows[j].key.p2
	})
	changed, vanished, appeared, split := 0, 0, 0, 0
	for _, r := range rows {
		if r.ps == r.gs && r.pw == r.gw {
			continue
		}
		changed++
		if r.gw == 0 {
			vanished++
		}
		if r.pw == 0 {
			appeared++
		}
		if r.gw > r.pw {
			split++
		}
		if changed <= 25 {
			t.Logf("pair r%d %s/%s: windows %d -> %d, samples %d -> %d",
				r.key.round, r.key.p1, r.key.p2, r.pw, r.gw, r.ps, r.gs)
		}
	}
	t.Logf("pair delta: %d pair(s) changed (%d fully swallowed, %d appeared via enemy retargeting, %d split into more windows)",
		changed, vanished, appeared, split)

	// --- Metric-value movement: each window set in its own store. ---
	passPre := metricValueDump(t, "pre", m, pre)
	passGated := metricValueDump(t, "gated", m, m.Windows)
	allKeys := make([]string, 0, len(passPre)+len(passGated))
	for k := range passPre {
		allKeys = append(allKeys, k)
	}
	for k := range passGated {
		if _, ok := passPre[k]; !ok {
			allKeys = append(allKeys, k)
		}
	}
	sort.Strings(allKeys)
	moved, logged := 0, 0
	for _, k := range allKeys {
		a, okA := passPre[k]
		b, okB := passGated[k]
		if okA && okB && a == b {
			continue
		}
		moved++
		if logged < 40 {
			logged++
			if !okA {
				a = "(absent)"
			}
			if !okB {
				b = "(absent)"
			}
			t.Logf("metric value moved: %s | pre=%s gated=%s", k, a, b)
		}
	}
	t.Logf("metric values: pre %d rows, gated %d rows, %d moved", len(passPre), len(passGated), moved)
	if moved == 0 {
		t.Error("the detection gate moved no stored metric value on golden — the characterization found nothing")
	}
}
