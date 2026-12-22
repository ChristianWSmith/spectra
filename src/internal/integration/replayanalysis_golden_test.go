package integration_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/analytics"
	"github.com/ChristianWSmith/spectra/internal/asidecar"
	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/doorrule"
	"github.com/ChristianWSmith/spectra/internal/encbuild"
	"github.com/ChristianWSmith/spectra/internal/encounter"
	"github.com/ChristianWSmith/spectra/internal/floorlearn"
	"github.com/ChristianWSmith/spectra/internal/library"
	"github.com/ChristianWSmith/spectra/internal/metrics/eagertest"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/sidecar"
	"github.com/ChristianWSmith/spectra/internal/smokerule"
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
		src := encbuild.EncounterSource{MatchesDir: root, Geometry: cache.WindowOccluder, MapHash: cache.ContentHash}
		if err := encbuild.EncounterBuildRun(st, id, src); err != nil {
			t.Fatalf("%s: EncounterBuildRun: %v", name, err)
		}
		cfg := analytics.ConfigFrom(models.AnalysisConfig{
			TradeWindowS:     5.0,
			TradeOppDistance: store.DefaultConfig.TradeOppDistance,
			VisGridN:         store.DefaultConfig.VisGridN, VisRequired: store.DefaultConfig.VisRequired, VisMinTicks: store.DefaultConfig.VisMinTicks, VisGapTicks: store.DefaultConfig.VisGapTicks, VisMaxDistance: store.DefaultConfig.VisMaxDistance,
		}, defaultBuy(), 0)
		if err := analytics.ComputeContextDeferCareer(context.Background(), st, id, cfg, nil); err != nil {
			t.Fatalf("%s: analytics.ComputeContextDeferCareer: %v", name, err)
		}

		// The scoreboard reads the stored metric values (eagertest writes them,
		// for a ready match only).
		if err := st.SetMatchStatus(id, "ready", ""); err != nil {
			t.Fatalf("%s: SetMatchStatus: %v", name, err)
		}
		if err := analytics.PublishLiveFingerprints(st); err != nil {
			t.Fatalf("%s: PublishLiveFingerprints: %v", name, err)
		}
		if err := eagertest.All(context.Background(), st); err != nil {
			t.Fatalf("%s: eagertest.All: %v", name, err)
		}
		doc, err := library.BuildAnalysisDoc(st, id, root)
		if err != nil {
			t.Fatalf("%s: BuildAnalysisDoc: %v", name, err)
		}
		raw, err := sidecar.EncodeAnalysis(doc)
		if err != nil {
			t.Fatalf("%s: EncodeAnalysis: %v", name, err)
		}
		var got struct {
			Kills   [][]any `json:"kills"`
			Drops   [][]any `json:"drops"`
			Windows [][]any `json:"windows"`
			Stats   struct {
				KDA    [][]any `json:"kda"`
				Dmg    [][]any `json:"dmg"`
				Rounds [][]any `json:"rounds"`
			} `json:"stats"`
			Floors json.RawMessage `json:"floors"`
			Smokes [][]any         `json:"smokes"`
			Doors  [][]any         `json:"doors"`
			Teams  [][]any         `json:"teams"`
			Alive  [][]any         `json:"alive"`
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
		checkStatsEqualScoreboard(t, st, id, name, got.Stats.KDA, got.Stats.Dmg, got.Stats.Rounds)
		mapName := m.Match.Map
		// The floors section is the elevation document exactly when the map has a
		// floor file in the render directory, and null otherwise.
		_, floorErr := os.Stat(floorlearn.FloorsPath(data.RenderGeometryDir(), mapName))
		hasFloors := floorErr == nil
		if hasFloors == (string(got.Floors) == "null") {
			t.Errorf("%s: floors %.40s with floor file present=%v", name, got.Floors, hasFloors)
		}
		checkSmokeDoorBlocks(t, root, id, name, got.Smokes, got.Doors)
		checkTeamBlock(t, st, id, name, got.Teams)
		// The alive block is the AliveCounts derivation's rows verbatim.
		wantAlive := expectedAliveColumns(t, st, id)
		if !reflect.DeepEqual(got.Alive, wantAlive) {
			t.Errorf("%s: alive counts differ from the store (got %d, want %d rows)", name, len(got.Alive), len(wantAlive))
		}
		t.Logf("%s: %d kills, %d drops, %d windows, %d smokes, %d doors, analysis.json %d bytes", name, len(got.Kills), len(got.Drops), len(got.Windows), len(got.Smokes), len(got.Doors), len(raw))
		_ = st.Close()
	}
}

// checkStatsEqualScoreboard folds the live-stats contribution stream to end of
// match (every tick) and compares each scoreboard row's K, D, A, DMG and ADR
// with store.GetScoreboard: the stream is the scoreboard's rule, written once.
func checkStatsEqualScoreboard(t *testing.T, st *store.Store, id int64, name string, kda, dmg, rounds [][]any) {
	t.Helper()
	type tally struct{ k, d, a, dmg int }
	by := map[string]*tally{}
	get := func(sid string) *tally {
		if by[sid] == nil {
			by[sid] = &tally{}
		}
		return by[sid]
	}
	num := func(v any) int { f, _ := v.(float64); return int(f) }
	str := func(v any) string { s, _ := v.(string); return s }
	for _, r := range kda {
		if k := str(r[2]); k != "" {
			get(k).k++
		}
		if v := str(r[3]); v != "" {
			get(v).d++
		}
		if a := str(r[4]); a != "" {
			get(a).a++
		}
	}
	for _, r := range dmg {
		if a := str(r[2]); a != "" {
			get(a).dmg += num(r[3])
		}
	}
	if len(rounds) == 0 {
		t.Errorf("%s: no round rows in the stats stream", name)
		return
	}
	total := num(rounds[len(rounds)-1][1])
	rows, err := st.GetScoreboard(id, "match_kills", true)
	if err != nil {
		t.Fatalf("%s: GetScoreboard: %v", name, err)
	}
	for _, r := range rows {
		got := by[r.SteamID]
		if got == nil {
			got = &tally{}
		}
		if r.Kills == nil || *r.Kills != got.k || r.Deaths == nil || *r.Deaths != got.d ||
			r.Assists == nil || *r.Assists != got.a || r.TotalDamage == nil || *r.TotalDamage != got.dmg {
			t.Errorf("%s: %s K/D/A/DMG differs from the scoreboard (stream %d/%d/%d/%d; scoreboard %s/%s/%s/%s)", name, r.SteamID, got.k, got.d, got.a, got.dmg,
				ptrStr(r.Kills), ptrStr(r.Deaths), ptrStr(r.Assists), ptrStr(r.TotalDamage))
			continue
		}
		if r.ADR == nil || total == 0 || *r.ADR != float64(got.dmg)/float64(total) {
			t.Errorf("%s: %s ADR differs from the scoreboard (stream %d over %d rounds)", name, r.SteamID, got.dmg, total)
		}
	}
}

func ptrStr[T any](p *T) string {
	if p == nil {
		return "nil"
	}
	return fmt.Sprint(*p)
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
// expectedAliveColumns is the AliveCounts derivation's stored rows as the
// stream's alive block carries them: [round, tick, seq, side, alive].
func expectedAliveColumns(t *testing.T, st *store.Store, id int64) [][]any {
	t.Helper()
	rows, err := st.ListAliveCounts(id)
	if err != nil {
		t.Fatalf("ListAliveCounts: %v", err)
	}
	out := [][]any{}
	for _, r := range rows {
		out = append(out, roundTrip(t, []any{r.Round, r.Tick, r.Seq, r.Side, r.Alive}))
	}
	return out
}

// storeDropWindows runs the producer's drop-window rule over the store's// rows (the same reads library.attachDropWindows makes) — the oracle the
// analysis-stream test appends to its drops columns. The RULE itself is
// pinned against the JS by frontend streamrules.test.js and the analytics
// unit tests; this pins the producer's wiring: the same inputs, attached
// to the same drops.
func storeDropWindows(t *testing.T, st *store.Store, id int64) map[int64]analytics.DropWindow {
	t.Helper()
	rows, err := st.GetEvents(models.EventFilter{MatchID: id, Kinds: []string{models.EventRoundStart, models.EventWeaponPickup}, Limit: store.MaxEventLimit})
	if err != nil {
		t.Fatalf("GetEvents window rows: %v", err)
	}
	in := analytics.DropWindowInput{}
	var pickupIDs []int64
	for _, r := range rows {
		switch r.Kind {
		case models.EventRoundStart:
			in.RoundStarts = append(in.RoundStarts, r.Tick)
		case models.EventWeaponPickup:
			pickupIDs = append(pickupIDs, r.ID)
		}
	}
	if len(pickupIDs) > 0 {
		dets, err := st.GetEventDetails(pickupIDs)
		if err != nil {
			t.Fatalf("GetEventDetails pickups: %v", err)
		}
		byID := map[int64]string{}
		for _, d := range dets {
			byID[d.ID] = d.DetailJSON
		}
		for _, r := range rows {
			if r.Kind != models.EventWeaponPickup {
				continue
			}
			in.Pickups = append(in.Pickups, analytics.DropWinPickup{Tick: r.Tick, Round: r.Round, Weapon: r.Weapon, Cat: oraclePickupCat(byID[r.ID])})
		}
	}
	dropRows, err := st.GetEvents(models.EventFilter{MatchID: id, Kinds: []string{models.EventWeaponDrop}, Limit: store.MaxEventLimit})
	if err != nil {
		t.Fatalf("GetEvents weapon_drop: %v", err)
	}
	for _, r := range dropRows {
		in.Drops = append(in.Drops, analytics.DropWinDrop{ID: r.ID, Tick: r.Tick, Round: r.Round, Weapon: r.Weapon, X: r.PosX, Y: r.PosY})
	}
	out := map[int64]analytics.DropWindow{}
	for _, w := range analytics.DropWindows(in) {
		out[w.ID] = w
	}
	return out
}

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
	wins := storeDropWindows(t, st, id)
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
		// The window columns the producer attaches (null from, null to =
		// no window / unbounded); the rule over the store rows is
		// storeDropWindows (pinned against the JS by streamrules.test.js).
		var winFrom, winTo any
		if w, ok := wins[r.ID]; ok {
			winFrom = w.From
			if w.To != nil {
				winTo = *w.To
			}
		}
		out = append(out, roundTrip(t, []any{
			r.Seq, sub, r.ID, r.Tick, r.Round, r.Attacker, r.AttackerName, r.Weapon, r.PostMatch,
			r.PosX, r.PosY, r.PosZ, p.Cat, p.Mag, p.Reserve, winFrom, winTo,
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

// checkSmokeDoorBlocks checks the replay's smoke and door blocks against the
// raw facts the import stored: one smoke row per smoke generation the pairing
// keeps (the producer's smokerule.Pair; the cells are the HE-carved reconstruction
// over the match's events), and one door row per door with destroyed or damaged
// spans under doorrule.Derive. The reconstruction itself is pinned by
// TestGoldenSmokeDoorOutputsPinned.
func checkSmokeDoorBlocks(t *testing.T, root string, id int64, name string, smokes, doors [][]any) {
	t.Helper()
	r, err := asidecar.Open(filepath.Join(root, strconv.FormatInt(id, 10)))
	if err != nil {
		t.Fatalf("%s: open analysis sidecar: %v", name, err)
	}
	facts, err := r.SmokeFacts()
	if err != nil {
		t.Fatalf("%s: smoke facts: %v", name, err)
	}
	if want := len(smokerule.Pair(facts.Gens, facts.Dets, facts.Exps)); len(smokes) != want {
		t.Errorf("%s: %d smoke rows, want %d (one per paired generation)", name, len(smokes), want)
	}
	for i, row := range smokes {
		if len(row) != 8 {
			t.Fatalf("%s: smoke row %d has %d columns, want 8", name, i, len(row))
		}
	}
	df, err := r.DoorFacts()
	if err != nil {
		t.Fatalf("%s: door facts: %v", name, err)
	}
	withSpans := 0
	for _, tr := range doorrule.Derive(df) {
		if len(tr.Gone) > 0 || len(tr.Damaged) > 0 {
			withSpans++
		}
	}
	if len(doors) != withSpans {
		t.Errorf("%s: %d door rows, want %d (doors with destroyed or damaged spans)", name, len(doors), withSpans)
	}
}

// wantMatchPointRounds is the teams block's clinch rounds per golden: the rounds whose
// pre-round TEAM scoreline is one win from the match (rules.MatchPoint). Pinned from the
// stored rounds (rounds.winner_team), the same rounds the replay's former side-based
// scoreline gave on five of the seven goldens: it counted round winners by SIDE, which
// is no team's score once the sides switch, so inferno alone agrees with it.
var wantMatchPointRounds = map[string][]int{
	"de_ancient.dem.zst": {24, 28, 29},
	"de_anubis.dem.zst":  {14},
	"de_cache.dem.zst":   {20, 21, 22, 23},
	"de_dust2.dem.zst":   {17},
	"de_inferno.dem.zst": {24},
	"de_mirage.dem.zst":  {18},
	"de_nuke.dem.zst":    {24, 28},
}

// checkTeamBlock compares the teams block with the stored TeamSides rows: one row per
// stored round, the team on each side (round_player_sides.team), the winning team
// (rounds.winner_team), and the clinch rounds pinned per golden.
func checkTeamBlock(t *testing.T, st *store.Store, id int64, name string, teams [][]any) {
	t.Helper()
	rounds, err := st.GetRounds(id)
	if err != nil {
		t.Fatalf("%s: GetRounds: %v", name, err)
	}
	sides, err := st.GetRoundTeamSides(id)
	if err != nil {
		t.Fatalf("%s: GetRoundTeamSides: %v", name, err)
	}
	if len(teams) != len(rounds) {
		t.Fatalf("%s: teams block has %d rows, want %d (one per stored round)", name, len(teams), len(rounds))
	}
	var clinch []int
	for i, r := range rounds {
		row := teams[i]
		round, _ := row[0].(float64)
		if int(round) != r.Number {
			t.Errorf("%s: teams row %d is round %v, want %d", name, i, row[0], r.Number)
		}
		if got, want := str(row[1]), sides[r.Number]["ct"]; got != want {
			t.Errorf("%s: round %d team on CT = %q, stored %q", name, r.Number, got, want)
		}
		if got, want := str(row[2]), sides[r.Number]["t"]; got != want {
			t.Errorf("%s: round %d team on T = %q, stored %q", name, r.Number, got, want)
		}
		if got := str(row[3]); got != r.WinnerTeam {
			t.Errorf("%s: round %d winner = %q, stored winner_team %q", name, r.Number, got, r.WinnerTeam)
		}
		if row[5] == true || row[6] == true {
			clinch = append(clinch, r.Number)
		}
	}
	want := wantMatchPointRounds[name]
	if !reflect.DeepEqual(clinch, want) {
		t.Errorf("%s: match-point rounds = %v, want %v", name, clinch, want)
	}
}

func str(v any) string {
	s, _ := v.(string)
	return s
}
