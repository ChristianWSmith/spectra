package integration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/klauspost/compress/zstd"

	"github.com/ChristianWSmith/spectra/internal/analytics"
	"github.com/ChristianWSmith/spectra/internal/asidecar"
	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/encbuild"
	"github.com/ChristianWSmith/spectra/internal/encounter"
	"github.com/ChristianWSmith/spectra/internal/extract"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// dmgEquivFixturePath pins the per-player damage credit and entry/streak values
// and the per-round first kill/death of every golden demo. It is captured from
// the import-stored values before the rules moved into analysis, and asserted
// against the derivation outputs after.
const dmgEquivFixturePath = "testdata/dmgentry_equivalence.json"

type dmgEquivPlayer struct {
	Steam       string `json:"steam"`
	CapAll      int64  `json:"capAll"`
	CapCounted  int64  `json:"capCounted"`
	EntryKills  int64  `json:"entryKills"`
	EntryDeaths int64  `json:"entryDeaths"`
	BestStreak  int64  `json:"bestStreak"`
}

type dmgEquivRound struct {
	Number     int64  `json:"number"`
	FirstKill  string `json:"firstKill"`
	FirstDeath string `json:"firstDeath"`
}

type dmgEquivMatch struct {
	Demo    string           `json:"demo"`
	Players []dmgEquivPlayer `json:"players"`
	Rounds  []dmgEquivRound  `json:"rounds"`
}

// dmgEquivCapSQL is the damage credit query: the per-attacker capped sums over
// every live damage row, and over the counted rows only. Capture ran it on the
// import column (events.capped_dmg) before the move; the post-move form reads
// the derivation column (damage_credit.capped_dmg), which must reproduce it.
var dmgEquivCapSQL = map[string]string{
	"capAll":     `SELECT e.attacker, SUM(dc.capped_dmg) FROM events e JOIN damage_credit dc ON dc.match_id = e.match_id AND dc.seq = e.seq WHERE e.match_id = ? AND e.kind = 'damage' AND e.post_match = 0 GROUP BY e.attacker ORDER BY e.attacker`,
	"capCounted": `SELECT e.attacker, SUM(dc.capped_dmg) FROM events e JOIN damage_credit dc ON dc.match_id = e.match_id AND dc.seq = e.seq WHERE e.match_id = ? AND e.kind = 'damage' AND e.post_match = 0 AND dc.counts = 1 GROUP BY e.attacker ORDER BY e.attacker`,
}

// dmgEquivCapture reads the captured values of one stored match.
func dmgEquivCapture(t *testing.T, st *store.Store, id int64, demo string) dmgEquivMatch {
	t.Helper()
	ctx := context.Background()
	run := func(q string, args ...any) [][]any {
		t.Helper()
		res, err := st.QueryMetric(ctx, q, args)
		if err != nil {
			t.Fatalf("query %q: %v", q, err)
		}
		return res.Rows
	}
	byAttacker := map[string]*dmgEquivPlayer{}
	get := func(steam string) *dmgEquivPlayer {
		p := byAttacker[steam]
		if p == nil {
			p = &dmgEquivPlayer{Steam: steam}
			byAttacker[steam] = p
		}
		return p
	}
	for _, r := range run(dmgEquivCapSQL["capAll"], id) {
		get(fmt.Sprint(r[0])).CapAll = toInt64(r[1])
	}
	for _, r := range run(dmgEquivCapSQL["capCounted"], id) {
		get(fmt.Sprint(r[0])).CapCounted = toInt64(r[1])
	}
	for _, r := range run(`SELECT ps.steam_id, COALESCE(es.entry_kills, 0), COALESCE(es.entry_deaths, 0), COALESCE(es.best_streak, 0) FROM player_stats ps LEFT JOIN player_streaks es ON es.match_id = ps.match_id AND es.steam_id = ps.steam_id WHERE ps.match_id = ? ORDER BY ps.steam_id`, id) {
		p := get(fmt.Sprint(r[0]))
		p.EntryKills, p.EntryDeaths, p.BestStreak = toInt64(r[1]), toInt64(r[2]), toInt64(r[3])
	}
	out := dmgEquivMatch{Demo: demo}
	keys := make([]string, 0, len(byAttacker))
	for k := range byAttacker {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		out.Players = append(out.Players, *byAttacker[k])
	}
	for _, r := range run(`SELECT r.number, COALESCE(re.first_kill_steam, ''), COALESCE(re.first_death_steam, '') FROM rounds r LEFT JOIN round_entries re ON re.match_id = r.match_id AND re.round = r.number WHERE r.match_id = ? ORDER BY r.number`, id) {
		out.Rounds = append(out.Rounds, dmgEquivRound{Number: toInt64(r[0]), FirstKill: fmt.Sprint(r[1]), FirstDeath: fmt.Sprint(r[2])})
	}
	return out
}

func toInt64(v any) int64 {
	switch x := v.(type) {
	case int64:
		return x
	case float64:
		return int64(x)
	case []byte:
		n, _ := strconv.ParseInt(string(x), 10, 64)
		return n
	case string:
		n, _ := strconv.ParseInt(x, 10, 64)
		return n
	}
	return 0
}

// dmgEquivStore parses one golden demo through the real pipeline and runs
// analytics.ComputeContextDeferCareer, the same path loadGoldenStore takes for the golden demo.
func dmgEquivStore(t *testing.T, path string) (*store.Store, int64) {
	t.Helper()
	dir := data.RenderGeometryDir()
	f, err := os.Open(path) //nolint:gosec // fixed repo-root golden demo
	if err != nil {
		t.Fatalf("open demo: %v", err)
	}
	defer func() { _ = f.Close() }()
	head := make([]byte, len(zstdMagic))
	if _, err := io.ReadFull(f, head); err != nil {
		t.Fatalf("sniff demo magic: %v", err)
	}
	reader := io.MultiReader(bytes.NewReader(head), f)
	if bytes.Equal(head, zstdMagic[:]) {
		zr, zerr := zstd.NewReader(reader)
		if zerr != nil {
			t.Fatalf("zstd.NewReader: %v", zerr)
		}
		defer zr.Close()
		reader = zr
	}
	gst, err := store.Open(filepath.Join(t.TempDir(), "dmgequiv.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = gst.Close() })
	gid, err := gst.CreateMatchRow(filepath.Base(path), "sha-dmgequiv-"+filepath.Base(path), 0)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	matchesDir := t.TempDir()
	aw := asidecar.NewWriter(filepath.Join(matchesDir, strconv.FormatInt(gid, 10)))
	m, err := extract.Parse(context.Background(), reader, extract.ParseOptions{
		Voice: &countingVoiceSink{}, Analysis: aw,
	})
	if err != nil {
		t.Fatalf("extract.Parse: %v", err)
	}
	if _, err := aw.Close(); err != nil {
		t.Fatalf("analysis sidecar close: %v", err)
	}
	if err := gst.SaveExtracted(gid, m); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	src := encbuild.EncounterSource{MatchesDir: matchesDir, Geometry: encounter.NewGeometryCache(func() string { return dir }).WindowOccluder}
	if err := encbuild.EncounterBuildRun(gst, gid, src); err != nil {
		t.Fatalf("EncounterBuildRun: %v", err)
	}
	cfg := analytics.ConfigFrom(models.AnalysisConfig{
		TradeWindowS:     5.0,
		TradeOppDistance: store.DefaultConfig.TradeOppDistance,
		VisGridN:         store.DefaultConfig.VisGridN, VisRequired: store.DefaultConfig.VisRequired, VisMinTicks: store.DefaultConfig.VisMinTicks, VisGapTicks: store.DefaultConfig.VisGapTicks, VisMaxDistance: store.DefaultConfig.VisMaxDistance,
	}, defaultBuy(), 0)
	if err := analytics.PublishLiveFingerprints(gst); err != nil {
		t.Fatalf("PublishLiveFingerprints: %v", err)
	}
	if err := analytics.ComputeContextDeferCareer(context.Background(), gst, gid, cfg, nil); err != nil {
		t.Fatalf("analytics.ComputeContextDeferCareer: %v", err)
	}
	return gst, gid
}

// TestDmgEntryEquivalenceCapture pins the golden demos' damage credit, entry
// kills/deaths, best streak and first kill/death. -update rewrites the fixture.
func TestDmgEntryEquivalenceCapture(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping golden-demo capture in -short mode")
	}
	paths, err := filepath.Glob("../../../golden/*.dem.zst")
	if err != nil || len(paths) == 0 {
		t.Skip("no golden demos present")
	}
	sort.Strings(paths)
	var got []dmgEquivMatch
	for _, p := range paths {
		if skip, reason := shouldSkip(p); skip {
			t.Skip(reason)
		}
		st, id := dmgEquivStore(t, p)
		got = append(got, dmgEquivCapture(t, st, id, strings.TrimSuffix(filepath.Base(p), ".dem.zst")))
	}
	raw, err := json.MarshalIndent(got, "", " ")
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	raw = append(raw, '\n')
	if *update {
		if err := os.WriteFile(dmgEquivFixturePath, raw, 0o600); err != nil {
			t.Fatalf("write fixture: %v", err)
		}
		return
	}
	want, err := os.ReadFile(dmgEquivFixturePath) //nolint:gosec // committed fixture
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	if !bytes.Equal(raw, want) {
		t.Errorf("dmgentry equivalence values moved; run with -update and review the diff")
	}
}
