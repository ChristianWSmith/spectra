package library

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/sidecar"
)

// sidecarRoundsFixture is the round list the import writes into meta.json,
// pinned as a file both sides read: this test compares the Go output to it, and
// the frontend test (replay/sidecarRounds.test.js) feeds the same file to
// roundPlayRange and roundIntervalTicks.
const sidecarRoundsFixture = "../../frontend/src/lib/replay/testdata/sidecar-rounds.json"

// TestSidecarRoundsPinned runs the import's own path: the extract's rounds are
// stamped (build does this before ReplayFacts), ReplayFacts builds the facts,
// and the sidecar writer puts them in meta.json. The round rows written there
// must carry roundEndTick under its JSON name, equal to the pinned fixture.
func TestSidecarRoundsPinned(t *testing.T) {
	em := &models.ExtractedMatch{
		Match: models.Match{Map: "de_test", TickRate: 64, DurationTicks: 5000},
		Rounds: []models.Round{
			{Number: 2, Winner: "t", Reason: "TerroristsWin", StartTick: 1000, WinTick: 2400, FreezeEndTick: 1100},
			{Number: 1, Winner: "ct", Reason: "CTWin", BombSite: "A", StartTick: 100, WinTick: 900, FreezeEndTick: 200},
			{Number: 3, Winner: "ct", Reason: "CTWin", StartTick: 2600, WinTick: 4000, FreezeEndTick: 2700},
		},
	}
	models.StampRoundEnds(em.Rounds, em.Match.DurationTicks)

	dir := t.TempDir()
	w, err := sidecar.NewWriter(dir, 0)
	if err != nil {
		t.Fatalf("NewWriter: %v", err)
	}
	w.SetMatchFacts(ReplayFacts(em))
	if _, err := w.Close(em.Match.TickRate); err != nil {
		t.Fatalf("Close: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, sidecar.MetaName))
	if err != nil {
		t.Fatalf("read meta.json: %v", err)
	}
	var doc struct {
		Rounds []map[string]any `json:"rounds"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("meta.json: %v", err)
	}
	var got any = doc.Rounds

	fixtureRaw, err := os.ReadFile(sidecarRoundsFixture)
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	var want any
	if err := json.Unmarshal(fixtureRaw, &want); err != nil {
		t.Fatalf("fixture: %v", err)
	}
	if !reflect.DeepEqual(normalizeJSON(t, got), want) {
		t.Errorf("meta.json rounds differ from %s:\n got %s\nwant %s", sidecarRoundsFixture, mustJSON(t, got), fixtureRaw)
	}
}

// normalizeJSON round-trips a value through JSON so numbers compare as float64.
func normalizeJSON(t *testing.T, v any) any {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var out any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	return out
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return string(raw)
}
