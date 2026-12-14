package library

import (
	"encoding/json"
	"maps"
	"slices"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/analytics"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/sidecar"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// boundaryExtracted is one match whose boundary rows sit ON the start tick of
// round 2 while the import recorded them under round 1 (the observed round):
// exactly the rows the RoundAttribution derivation moves to round 2 — a
// grenade row (rows.json), a chat line (events.json), a sound row
// (sounds.json) and a generic row (generic.json). Kill and damage rows never
// move (they keep the round they were counted in), so neither is here. Each
// document also carries one OFF-boundary row that must keep its round.
func boundaryExtracted() *models.ExtractedMatch {
	return &models.ExtractedMatch{
		Match: models.Match{Map: "de_test", TickRate: 64},
		Teams: []models.Team{
			{Side: "ct", Name: "alpha", Flag: "se", Score: 1},
			{Side: "t", Name: "beta", Flag: "de", Score: 0},
		},
		Players: []models.Player{
			{SteamID: "100", Name: "alice", Side: "ct"},
			{SteamID: "200", Name: "bob", Side: "t"},
		},
		Rounds: []models.Round{
			{Number: 1, Winner: "ct", Reason: "CTWin", StartTick: 100, EndTick: 499, FreezeEndTick: 150},
			{Number: 2, Winner: "t", Reason: "TWin", StartTick: 500, EndTick: 899, FreezeEndTick: 550},
		},
		Events: []models.Event{
			{Tick: 100, Round: 1, Kind: models.EventRoundStart},
			{Tick: 490, Round: 1, Kind: models.EventRoundEnd},
			// The boundary row: round 2's start tick, observed round 1.
			{Tick: 500, Round: 1, Kind: models.EventGrenadeThrow, Attacker: "100", Weapon: "Smoke Grenade"},
		},
		Chat: []models.Chat{
			// The boundary chat line: the same tick, the same observed round.
			{Tick: 500, Round: 1, SteamID: "100", Name: "alice", Text: "gl", Kind: "chat", Channel: "all"},
		},
		SoundEvents: []models.SoundEvent{
			{Tick: 120, Round: 1, SteamID: "100", Kind: "step", Material: "concrete", TeamPrefix: "ct"},
			// The boundary sound row: the same tick, the same observed round.
			{Tick: 500, Round: 1, SteamID: "200", Kind: "land", Material: "dirt", TeamPrefix: "t"},
		},
		GenericEvents: []models.GenericEvent{
			{Name: "buytime_ended", Tick: 560, Round: 1, PayloadJSON: `{}`},
			// The boundary generic row: the same tick, the same observed round.
			{Name: "item_purchase", Tick: 500, Round: 1, PayloadJSON: `{"weapon":"ak47"}`},
		},
	}
}

// boundaryFixture saves boundaryExtracted into a streamFixture's match and
// writes the import's OWN documents into the sidecar directory: rows.json from
// the store read, and events/sounds/generic through the sidecar writer — all
// with the observed rounds, exactly as the import leaves them before analysis
// runs.
func boundaryFixture(t *testing.T) (*store.Store, int64, string, *models.ExtractedMatch) {
	t.Helper()
	st, id, dir := streamFixture(t)
	em := boundaryExtracted()
	if err := st.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	if err := st.SetMatchStatus(id, models.StatusReady, ""); err != nil {
		t.Fatalf("SetMatchStatus: %v", err)
	}
	rows, err := ReplayRows(st, id)
	if err != nil {
		t.Fatalf("ReplayRows: %v", err)
	}
	if err := sidecar.WriteRows(dir, rows); err != nil {
		t.Fatalf("WriteRows: %v", err)
	}
	w, err := sidecar.NewWriter(dir, 64)
	if err != nil {
		t.Fatalf("NewWriter: %v", err)
	}
	w.SetReplayEvents(ReplayEvents(em))
	if _, err := w.Close(64); err != nil {
		t.Fatalf("sidecar writer Close: %v", err)
	}
	return st, id, dir, em
}

// rowsRounds reads rows.json's round column back, keyed by seq (test-local
// reader: production serves the file as raw JSON and parses it in the
// frontend).
func rowsRounds(t *testing.T, dir string) map[int]int {
	t.Helper()
	raw, err := sidecar.ReadRows(dir)
	if err != nil {
		t.Fatalf("ReadRows: %v", err)
	}
	var doc struct {
		Rows [][]any `json:"rows"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("rows.json: %v", err)
	}
	out := map[int]int{}
	for _, r := range doc.Rows {
		seq, _ := r[0].(float64)
		round, _ := r[2].(float64)
		out[int(seq)] = int(round)
	}
	return out
}

// chatRounds reads events.json's chat rounds back, keyed by chat id.
func chatRounds(t *testing.T, dir string) map[int64]int {
	t.Helper()
	raw, err := sidecar.ReadEvents(dir)
	if err != nil {
		t.Fatalf("ReadEvents: %v", err)
	}
	var doc struct {
		Chat []sidecar.ChatFact `json:"chat"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("events.json: %v", err)
	}
	out := map[int64]int{}
	for _, c := range doc.Chat {
		out[c.ID] = c.Round
	}
	return out
}

// soundRounds reads sounds.json's round column back, in row order (the rows
// carry no id; their order is the document's contract).
func soundRounds(t *testing.T, dir string) []int {
	t.Helper()
	raw, err := sidecar.ReadSounds(dir)
	if err != nil {
		t.Fatalf("ReadSounds: %v", err)
	}
	var doc struct {
		Rows [][]int `json:"rows"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("sounds.json: %v", err)
	}
	out := make([]int, 0, len(doc.Rows))
	for _, r := range doc.Rows {
		if len(r) < 2 {
			t.Fatalf("sounds.json: a row has %d columns, want at least 2", len(r))
		}
		out = append(out, r[1])
	}
	return out
}

// genericRounds reads generic.json's round column back, keyed by the row id
// the document stores (column 6).
func genericRounds(t *testing.T, dir string) map[int64]int {
	t.Helper()
	raw, err := sidecar.ReadGeneric(dir)
	if err != nil {
		t.Fatalf("ReadGeneric: %v", err)
	}
	var doc struct {
		Rows [][]any `json:"rows"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("generic.json: %v", err)
	}
	out := map[int64]int{}
	for _, r := range doc.Rows {
		if len(r) < 7 {
			t.Fatalf("generic.json: a row has %d columns, want at least 7", len(r))
		}
		id, okID := r[6].(float64)
		round, okRound := r[1].(float64)
		if !okID || !okRound {
			t.Fatalf("generic.json: a row carries a non-numeric id or round: %v", r)
		}
		out[int64(id)] = int(round)
	}
	return out
}

// boundarySeq is the seq of the fixture's boundary grenade row (the row
// RoundAttribution moves).
func boundarySeq(t *testing.T, st *store.Store, id int64) int {
	t.Helper()
	rows, err := st.GetEvents(models.EventFilter{MatchID: id, Kinds: []string{models.EventGrenadeThrow}, Limit: store.MaxEventLimit})
	if err != nil {
		t.Fatalf("GetEvents: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("boundary grenade rows = %d, want 1", len(rows))
	}
	return rows[0].Seq
}

// TestPublishAnalysisRewritesReplayRounds pins the publish path (owner ruling,
// 2026-12-14; the sound and generic extension authorized 2026-12-14): the
// import writes rows.json, events.json, sounds.json and generic.json with the
// OBSERVED rounds before analysis runs, the run attributes the boundary rows,
// and PublishAnalysis — the one seam both analysis paths end in (the import's
// analyze pass and a recompute) — rewrites all four documents with the
// ATTRIBUTED rounds. It runs the derivation RoundAttribution directly (the
// lightest stand in for a full analysis run) and then the publish itself, and
// asserts the pre-state too, so the pin cannot pass vacuously.
func TestPublishAnalysisRewritesReplayRounds(t *testing.T) {
	st, id, dir, _ := boundaryFixture(t)
	seq := boundarySeq(t, st, id)

	// Pre-analysis: every document carries the round the import observed (1).
	if got := rowsRounds(t, dir)[seq]; got != 1 {
		t.Fatalf("rows.json round before analysis = %d, want the observed 1", got)
	}
	if got := chatRounds(t, dir)[1]; got != 1 {
		t.Fatalf("events.json chat round before analysis = %d, want the observed 1", got)
	}
	if got := soundRounds(t, dir); !slices.Equal(got, []int{1, 1}) {
		t.Fatalf("sounds.json rounds before analysis = %v, want [1 1]", got)
	}
	if got := genericRounds(t, dir); !maps.Equal(got, map[int64]int{1: 1, 2: 1}) {
		t.Fatalf("generic.json rounds before analysis = %v, want {1:1 2:1}", got)
	}

	// The analysis run: RoundAttribution moves every boundary row to round 2.
	if err := analytics.AttributeRounds(st, id); err != nil {
		t.Fatalf("AttributeRounds: %v", err)
	}
	rounds, err := st.ChatRounds(id)
	if err != nil {
		t.Fatalf("ChatRounds: %v", err)
	}
	if rounds[1] != 2 {
		t.Fatalf("chat table round after attribution = %d, want 2", rounds[1])
	}
	soundAfter, err := st.SoundRounds(id)
	if err != nil {
		t.Fatalf("SoundRounds: %v", err)
	}
	if !slices.Equal(soundAfter, []int{1, 2}) {
		t.Fatalf("sound table rounds after attribution = %v, want [1 2]", soundAfter)
	}
	genericAfter, err := st.GenericRounds(id)
	if err != nil {
		t.Fatalf("GenericRounds: %v", err)
	}
	if !maps.Equal(genericAfter, map[int64]int{1: 1, 2: 2}) {
		t.Fatalf("generic table rounds after attribution = %v, want {1:1 2:2}", genericAfter)
	}

	// The publish rewrites all four documents before the stream and its
	// "current" state, so a current stream implies current rounds.
	if err := PublishAnalysis(st, id); err != nil {
		t.Fatalf("PublishAnalysis: %v", err)
	}
	if s := metaState(t, dir); s == nil || s.State != sidecar.AnalysisCurrent {
		t.Fatalf("state %+v, want current (the rewrite must not strand the publish)", s)
	}
	if got := rowsRounds(t, dir)[seq]; got != 2 {
		t.Errorf("rows.json round after the publish = %d, want the attributed 2", got)
	}
	if got := chatRounds(t, dir)[1]; got != 2 {
		t.Errorf("events.json chat round after the publish = %d, want the attributed 2", got)
	}
	if got := soundRounds(t, dir); !slices.Equal(got, []int{1, 2}) {
		t.Errorf("sounds.json rounds after the publish = %v, want [1 2]", got)
	}
	if got := genericRounds(t, dir); !maps.Equal(got, map[int64]int{1: 1, 2: 2}) {
		t.Errorf("generic.json rounds after the publish = %v, want {1:1 2:2}", got)
	}
	// Only the boundary row moved: every other row keeps the round it had.
	roundsAfter := rowsRounds(t, dir)
	moved := 0
	for _, r := range roundsAfter {
		if r != 1 {
			moved++
		}
	}
	if moved != 1 {
		t.Errorf("rows.json carries %d rows off round 1, want 1 (the boundary row only)", moved)
	}
}
