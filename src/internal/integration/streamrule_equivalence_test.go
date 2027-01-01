package integration_test

// The stream-rule equivalence capture. The producer's two pairing/window
// rules (analytics.DropWindows for the analysis stream's drops windows,
// analytics.ActionIntervals for its bomb block) are PORTS of the JS
// rules Replay used to run (drops.js dropWindow/buildDropWindows,
// bomb.js actionIntervals). This test captures, on the golden demo, the
// rules' INPUTS (the stored rows) and their OUTPUTS (what the producer
// stores); the frontend replays the JS rules over the same inputs and
// must reproduce the outputs byte for byte:
//
//	node --test src/lib/replay/streamrules.test.js   (from frontend/)
//
// Regenerate deliberately (the diff belongs in the commit message):
//
//	SPECTRA_STREAM_RULES_UPDATE=1 ../scripts/heavy-test go test ./internal/integration -run '^TestStreamRuleEquivalenceCapture$' -count=1

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/analytics"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

const streamRulesFixturePath = "../../frontend/test/fixtures/stream-rule-inputs.json"

// streamBombKinds is the producer's lifecycle read (library.bombActionKinds):
// the attempt kinds plus the round rows the pairing falls back to.
var streamBombKinds = []string{
	models.EventBombPlantBegin, models.EventBombPlant, models.EventBombPlantAbort,
	models.EventBombDefuseStart, models.EventBombDefuse, models.EventBombDefuseAbort,
	models.EventRoundEnd, models.EventRoundStart,
}

// streamRulesFixture is the committed fixture's shape: inputs and the Go
// rules' outputs over them, for both rules.
type streamRulesFixture struct {
	Generator string `json:"generator"`
	Match     string `json:"match"`
	// DropWindows is analytics.DropWindows' input (the stored rows) and
	// output (the stream's per-drop windows; to null = unbounded).
	DropWindows dropWindowsCapture `json:"dropWindows"`
	// BombActions is analytics.ActionIntervals' input (the lifecycle
	// rows) and output (the stream's bomb block).
	BombActions bombActionsCapture `json:"bombActions"`
}

type dropWindowsCapture struct {
	Drops       []dropWinDropJSON   `json:"drops"`
	Pickups     []dropWinPickupJSON `json:"pickups"`
	RoundStarts []int               `json:"roundStarts"`
	Windows     []dropWindowJSON    `json:"windows"`
}

type dropWinDropJSON struct {
	ID     int64    `json:"id"`
	Tick   int      `json:"tick"`
	Round  int      `json:"round"`
	Weapon string   `json:"weapon"`
	X      *float64 `json:"x"`
	Y      *float64 `json:"y"`
}

type dropWinPickupJSON struct {
	Tick   int    `json:"tick"`
	Round  int    `json:"round"`
	Weapon string `json:"weapon"`
	Cat    string `json:"cat"`
}

type dropWindowJSON struct {
	ID   int64 `json:"id"`
	From int   `json:"from"`
	To   *int  `json:"to"`
}

type bombActionsCapture struct {
	Rows      []actionKindJSON     `json:"rows"`
	Intervals []actionIntervalJSON `json:"intervals"`
}

type actionKindJSON struct {
	Kind     string `json:"kind"`
	Tick     int    `json:"tick"`
	Round    int    `json:"round"`
	Attacker string `json:"attacker"`
}

type actionIntervalJSON struct {
	Action   string `json:"action"`
	Start    int    `json:"start"`
	End      int    `json:"end"`
	ClosedBy string `json:"closedBy"`
	SteamID  string `json:"steamId"`
	Round    int    `json:"round"`
}

// TestStreamRuleEquivalenceCapture writes (with SPECTRA_STREAM_RULES_UPDATE)
// or checks the committed fixture: the two rules' inputs and outputs on the
// golden demo.
func TestStreamRuleEquivalenceCapture(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping golden-demo parse in -short mode")
	}
	path := filepath.Join("../../../golden", "de_cache.dem.zst")
	if skip, reason := shouldSkip(path); skip {
		t.Skipf("de_cache.dem.zst: %s", reason)
	}
	m := parseGoldenDemo(t, path)
	st, err := store.Open(filepath.Join(t.TempDir(), "streamrules.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = st.Close() }()
	id, err := st.CreateMatchRow(path, "sha-de_cache-stream-rules", 0)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	if err := st.SaveExtracted(id, m); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	cfg := analytics.ConfigFrom(models.AnalysisConfig{
		TradeWindowS:     5.0,
		TradeOppDistance: store.DefaultConfig.TradeOppDistance,
		VisGridN:         store.DefaultConfig.VisGridN, VisRequired: store.DefaultConfig.VisRequired, VisMaxDistance: store.DefaultConfig.VisMaxDistance,
	}, defaultBuy(), 0)
	if err := analytics.ComputeContextDeferCareer(context.Background(), st, id, cfg, nil); err != nil {
		t.Fatalf("analytics.ComputeContextDeferCareer: %v", err)
	}

	// --- drop windows: the stored rows the rule reads -----------------------
	dropRows, err := st.GetEvents(models.EventFilter{MatchID: id, Kinds: []string{models.EventRoundStart, models.EventWeaponPickup, models.EventWeaponDrop}, Limit: store.MaxEventLimit})
	if err != nil {
		t.Fatalf("GetEvents: %v", err)
	}
	var pickupIDs []int64
	in := analytics.DropWindowInput{}
	fx := streamRulesFixture{
		Generator: "internal/integration TestStreamRuleEquivalenceCapture (SPECTRA_STREAM_RULES_UPDATE=1); replayed by frontend/src/lib/replay/streamrules.test.js",
		Match:     "de_cache.dem.zst",
	}
	var starts []int
	for _, r := range dropRows {
		switch r.Kind {
		case models.EventRoundStart:
			starts = append(starts, r.Tick)
		case models.EventWeaponPickup:
			pickupIDs = append(pickupIDs, r.ID)
		case models.EventWeaponDrop:
			in.Drops = append(in.Drops, analytics.DropWinDrop{ID: r.ID, Tick: r.Tick, Round: r.Round, Weapon: r.Weapon, X: r.PosX, Y: r.PosY})
			fx.DropWindows.Drops = append(fx.DropWindows.Drops, dropWinDropJSON{ID: r.ID, Tick: r.Tick, Round: r.Round, Weapon: r.Weapon, X: r.PosX, Y: r.PosY})
		}
	}
	if len(pickupIDs) > 0 {
		dets, err := st.GetEventDetails(pickupIDs)
		if err != nil {
			t.Fatalf("GetEventDetails(pickups): %v", err)
		}
		byID := make(map[int64]string, len(dets))
		for _, d := range dets {
			byID[d.ID] = d.DetailJSON
		}
		for _, r := range dropRows {
			if r.Kind != models.EventWeaponPickup {
				continue
			}
			cat := oraclePickupCat(byID[r.ID])
			in.Pickups = append(in.Pickups, analytics.DropWinPickup{Tick: r.Tick, Round: r.Round, Weapon: r.Weapon, Cat: cat})
			fx.DropWindows.Pickups = append(fx.DropWindows.Pickups, dropWinPickupJSON{Tick: r.Tick, Round: r.Round, Weapon: r.Weapon, Cat: cat})
		}
	}
	in.Rounds = storedSpans(t, st, id)
	fx.DropWindows.RoundStarts = starts
	for _, w := range analytics.DropWindows(in) {
		fx.DropWindows.Windows = append(fx.DropWindows.Windows, dropWindowJSON{ID: w.ID, From: w.From, To: w.To})
	}

	// --- bomb actions: the lifecycle rows the rule reads --------------------
	bombRows, err := st.GetEvents(models.EventFilter{MatchID: id, Kinds: streamBombKinds, Limit: store.MaxEventLimit})
	if err != nil {
		t.Fatalf("GetEvents(bomb): %v", err)
	}
	kin := make([]analytics.ActionKind, 0, len(bombRows))
	for _, r := range bombRows {
		kin = append(kin, analytics.ActionKind{Kind: r.Kind, Tick: r.Tick, Round: r.Round, Attacker: r.Attacker})
		fx.BombActions.Rows = append(fx.BombActions.Rows, actionKindJSON{Kind: r.Kind, Tick: r.Tick, Round: r.Round, Attacker: r.Attacker})
	}
	for _, a := range analytics.ActionIntervals(kin, storedSpans(t, st, id)) {
		fx.BombActions.Intervals = append(fx.BombActions.Intervals, actionIntervalJSON{
			Action: a.Action, Start: a.Start, End: a.End, ClosedBy: a.ClosedBy, SteamID: a.SteamID, Round: a.Round,
		})
	}

	out, err := json.MarshalIndent(fx, "", "  ")
	if err != nil {
		t.Fatalf("marshal fixture: %v", err)
	}
	out = append(out, '\n')
	if os.Getenv("SPECTRA_STREAM_RULES_UPDATE") != "" {
		if err := os.WriteFile(streamRulesFixturePath, out, 0o644); err != nil { //nolint:gosec // test fixture
			t.Fatalf("write fixture: %v", err)
		}
		t.Logf("wrote %s: %d drops, %d pickups, %d windows, %d bomb rows, %d intervals",
			streamRulesFixturePath, len(fx.DropWindows.Drops), len(fx.DropWindows.Pickups),
			len(fx.DropWindows.Windows), len(fx.BombActions.Rows), len(fx.BombActions.Intervals))
		return
	}
	committed, err := os.ReadFile(streamRulesFixturePath) //nolint:gosec // fixed testdata path
	if err != nil {
		t.Fatalf("read fixture (regenerate with SPECTRA_STREAM_RULES_UPDATE=1): %v", err)
	}
	if string(committed) != string(out) {
		t.Fatalf("%s is stale (the rules' inputs or outputs moved); regenerate with SPECTRA_STREAM_RULES_UPDATE=1 and explain the diff", streamRulesFixturePath)
	}
}

// storedSpans is one match's stored rounds as the analytics round spans (the
// start tick and rounds.round_end_tick), the same read the producer makes.
func storedSpans(t *testing.T, st *store.Store, id int64) []analytics.RoundSpan {
	t.Helper()
	infos, err := st.GetRoundInfos(id)
	if err != nil {
		t.Fatalf("GetRoundInfos: %v", err)
	}
	out := make([]analytics.RoundSpan, 0, len(infos))
	for _, r := range infos {
		out = append(out, analytics.RoundSpan{Round: r.Number, Start: r.StartTick, End: r.RoundEndTick})
	}
	return out
}
