package integration_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/analytics"
	"github.com/ChristianWSmith/spectra/internal/asidecar"
	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/encbuild"
	"github.com/ChristianWSmith/spectra/internal/encounter"
	"github.com/ChristianWSmith/spectra/internal/floorlearn"
	"github.com/ChristianWSmith/spectra/internal/library"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/sidecar"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// TestGoldenReplayAnalysisStreamEqualsDatabase pins the replay analysis stream
// (analysis.json, SIDECAR-PLAN S5) to the store reads Replay used before it: on
// every golden demo, after the analysis pass, the encoded stream decoded back
// holds the kill-credit columns of every kill row (by seq, the store's order),
// the death-drop rows (by seq and sub, the store's order, with the detail's
// cat, mag and reserve), the merged encounter windows, and floors null (no
// floor file in the test render directory).
func TestGoldenReplayAnalysisStreamEqualsDatabase(t *testing.T) {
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
	dir := data.RenderGeometryDir()
	if _, err := os.Stat(filepath.Join(dir, "de_cache.render")); err != nil {
		t.Skipf("render cache absent (%v): extract the CS2 assets to run this", err)
	}
	cache := encounter.NewGeometryCache(func() string { return dir })
	for _, path := range files {
		name := filepath.Base(path)
		if skip, reason := shouldSkip(path); skip {
			t.Logf("%s: %s", name, reason)
			continue
		}
		root := t.TempDir()
		st, err := store.Open(filepath.Join(t.TempDir(), "replayanalysis.db"))
		if err != nil {
			t.Fatalf("open store: %v", err)
		}
		id, err := st.CreateMatchRow(path, "sha-"+name, 0)
		if err != nil {
			t.Fatalf("CreateMatchRow: %v", err)
		}
		// The real import path: the analysis sidecar is written during the parse,
		// then the EncounterBuild rule runs over it (the windows the stream carries).
		aw := asidecar.NewWriter(filepath.Join(root, strconv.FormatInt(id, 10)))
		m := parseGoldenFile(t, path, aw)
		if _, err := aw.Close(); err != nil {
			t.Fatalf("%s: analysis sidecar close: %v", name, err)
		}
		if err := st.SaveExtracted(id, m); err != nil {
			t.Fatalf("%s: SaveExtracted: %v", name, err)
		}
		src := encbuild.EncounterSource{MatchesDir: root, Geometry: cache.WindowOccluder}
		if err := encbuild.EncounterBuildRun(st, id, src); err != nil {
			t.Fatalf("%s: EncounterBuildRun: %v", name, err)
		}
		cfg := analytics.ConfigFrom(models.AnalysisConfig{
			TradeWindowS:     5.0,
			TradeOppDistance: store.DefaultConfig.TradeOppDistance,
			VisGridN:         store.DefaultConfig.VisGridN, VisRequired: store.DefaultConfig.VisRequired, VisMinTicks: store.DefaultConfig.VisMinTicks, VisGapTicks: store.DefaultConfig.VisGapTicks, VisMaxDistance: store.DefaultConfig.VisMaxDistance,
		}, defaultBuy(), 0)
		if err := analytics.Compute(st, id, cfg); err != nil {
			t.Fatalf("%s: analytics.Compute: %v", name, err)
		}

		doc, err := library.BuildAnalysisDoc(st, id)
		if err != nil {
			t.Fatalf("%s: BuildAnalysisDoc: %v", name, err)
		}
		raw, err := sidecar.EncodeAnalysis(doc)
		if err != nil {
			t.Fatalf("%s: EncodeAnalysis: %v", name, err)
		}
		var got struct {
			Kills   [][]any         `json:"kills"`
			Drops   [][]any         `json:"drops"`
			Windows [][]any         `json:"windows"`
			Floors  json.RawMessage `json:"floors"`
		}
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Fatalf("%s: stream is not JSON: %v", name, err)
		}

		wantKills := expectedKillColumns(t, st, id)
		if !reflect.DeepEqual(got.Kills, wantKills) {
			t.Errorf("%s: kill credit differs from the store (got %d, want %d rows)", name, len(got.Kills), len(wantKills))
		}
		wantDrops := expectedDropColumns(t, st, id)
		if !reflect.DeepEqual(got.Drops, wantDrops) {
			t.Errorf("%s: death drops differ from the store (got %d, want %d rows)", name, len(got.Drops), len(wantDrops))
		}
		wantWindows := expectedWindowColumns(t, st, id)
		if len(wantWindows) == 0 {
			t.Errorf("%s: the encounter build produced no windows; the windows equivalence would be vacuous", name)
		}
		if !reflect.DeepEqual(got.Windows, wantWindows) {
			t.Errorf("%s: encounter windows differ from the store (got %d, want %d)", name, len(got.Windows), len(wantWindows))
		}
		mapName := m.Match.Map
		// The floors section is the elevation document exactly when the map has a
		// floor file in the render directory, and null otherwise.
		_, floorErr := os.Stat(floorlearn.FloorsPath(data.RenderGeometryDir(), mapName))
		hasFloors := floorErr == nil
		if hasFloors == (string(got.Floors) == "null") {
			t.Errorf("%s: floors %.40s with floor file present=%v", name, got.Floors, hasFloors)
		}
		t.Logf("%s: %d kills, %d drops, %d windows, analysis.json %d bytes", name, len(got.Kills), len(got.Drops), len(got.Windows), len(raw))
		_ = st.Close()
	}
}

// roundTrip normalises a Go value the way the stream's JSON reads back, so the
// expected columns compare equal to the decoded stream.
func roundTrip(t *testing.T, v any) []any {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal expected: %v", err)
	}
	var out []any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("unmarshal expected: %v", err)
	}
	return out
}

// expectedKillColumns is the kill rows as the store reads them, in the stream's
// column order (seq, countsAsKill, teamKill, countsAsDeath, isLeaverSelfKill,
// assistKind, throughSmoke, attackerBlind, assistedFlash).
func expectedKillColumns(t *testing.T, st *store.Store, id int64) [][]any {
	t.Helper()
	rows, err := st.GetEvents(models.EventFilter{MatchID: id, Kinds: []string{models.EventKill}, Limit: store.MaxEventLimit})
	if err != nil {
		t.Fatalf("GetEvents kill: %v", err)
	}
	out := [][]any{}
	for _, r := range rows {
		out = append(out, roundTrip(t, []any{
			r.Seq, r.CountsAsKill, r.TeamKill, r.CountsAsDeath, r.IsLeaverSelfKill,
			r.AssistKind, r.ThroughSmoke, r.AttackerBlind, r.AssistedFlash,
		}))
	}
	return out
}

// expectedDropColumns is the death-drop rows as the store reads them (weapon_drop
// events and their details), in the stream's column order. sub is the drop's
// category order (gun 1, util 2, kit 3).
func expectedDropColumns(t *testing.T, st *store.Store, id int64) [][]any {
	t.Helper()
	rows, err := st.GetEvents(models.EventFilter{MatchID: id, Kinds: []string{models.EventWeaponDrop}, Limit: store.MaxEventLimit})
	if err != nil {
		t.Fatalf("GetEvents weapon_drop: %v", err)
	}
	if len(rows) == 0 {
		return [][]any{}
	}
	ids := make([]int64, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	details, err := st.GetEventDetails(ids)
	if err != nil {
		t.Fatalf("GetEventDetails drops: %v", err)
	}
	byID := map[int64]string{}
	for _, d := range details {
		byID[d.ID] = d.DetailJSON
	}
	out := [][]any{}
	for _, r := range rows {
		var p struct {
			Cat     string `json:"cat"`
			Mag     *int   `json:"mag"`
			Reserve *int   `json:"reserve"`
		}
		if err := json.Unmarshal([]byte(byID[r.ID]), &p); err != nil {
			t.Fatalf("drop detail %d: %v", r.ID, err)
		}
		sub := 3
		switch p.Cat {
		case "gun":
			sub = 1
		case "util":
			sub = 2
		}
		out = append(out, roundTrip(t, []any{
			r.Seq, sub, r.ID, r.Tick, r.Round, r.Attacker, r.AttackerName, r.Weapon, r.PostMatch,
			r.PosX, r.PosY, r.PosZ, p.Cat, p.Mag, p.Reserve,
		}))
	}
	return out
}

// expectedWindowColumns is the merged encounter windows as the store reads them.
func expectedWindowColumns(t *testing.T, st *store.Store, id int64) [][]any {
	t.Helper()
	ws, err := st.ListEnemyVisibility(id, 0)
	if err != nil {
		t.Fatalf("ListEnemyVisibility: %v", err)
	}
	out := [][]any{}
	for _, w := range ws {
		out = append(out, roundTrip(t, []any{w.SteamID, w.Round, w.StartTick, w.EndTick}))
	}
	return out
}
