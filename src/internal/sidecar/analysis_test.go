package sidecar

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/encounter"
	"github.com/ChristianWSmith/spectra/internal/smokevox"
)

// TestEncodeAnalysisIsDeterministicAndNullsUnanalysed: the same document gives
// the same bytes, a nil kill flag is null (not analysed), and an absent floor
// document is null.
func TestEncodeAnalysisIsDeterministicAndNullsUnanalysed(t *testing.T) {
	yes, assist := true, "plain"
	doc := AnalysisDoc{
		Fingerprint: "fp",
		Kills: []AnalysisKill{
			{Seq: 3, CountsAsKill: &yes, AssistKind: &assist, ThroughSmoke: true},
			{Seq: 9},
		},
		Windows: []AnalysisWindow{{SteamID: "765", Round: 1, StartTick: 10, EndTick: 20}},
	}
	a, err := EncodeAnalysis(doc)
	if err != nil {
		t.Fatalf("EncodeAnalysis: %v", err)
	}
	b, err := EncodeAnalysis(doc)
	if err != nil {
		t.Fatalf("EncodeAnalysis again: %v", err)
	}
	if !bytes.Equal(a, b) {
		t.Fatal("the same document encodes to different bytes")
	}
	var got struct {
		Kills  [][]any         `json:"kills"`
		Floors json.RawMessage `json:"floors"`
	}
	if err := json.Unmarshal(a, &got); err != nil {
		t.Fatalf("not JSON: %v", err)
	}
	if got.Kills[1][1] != nil || got.Kills[1][6] != false {
		t.Errorf("unanalysed kill row %v: want null flags and false smoke", got.Kills[1])
	}
	if string(got.Floors) != "null" {
		t.Errorf("floors %s, want null", got.Floors)
	}
}

// TestSetAnalysisStateKeepsOtherMetaFields: the atomic meta rewrite changes only
// the analysis block, and leaves no temp file behind.
func TestSetAnalysisStateKeepsOtherMetaFields(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, MetaName), []byte(`{"tickRate":64,"map":"de_x","frames":12}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := SetAnalysisState(dir, AnalysisState{State: AnalysisCurrent, Fingerprint: "fp"}); err != nil {
		t.Fatalf("SetAnalysisState: %v", err)
	}
	m, err := ReadMeta(dir)
	if err != nil {
		t.Fatalf("ReadMeta: %v", err)
	}
	if m.Map != "de_x" || m.Frames != 12 || m.TickRate != 64 {
		t.Errorf("other meta fields changed: %+v", m)
	}
	if m.Analysis == nil || m.Analysis.State != AnalysisCurrent || m.Analysis.Fingerprint != "fp" {
		t.Errorf("analysis block %+v", m.Analysis)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "*.tmp")); len(left) != 0 {
		t.Errorf("temp files left: %v", left)
	}
}

// TestReadAnalysisAbsentIsErrNoAnalysis: a directory with no stream is the
// absence the route answers 404 for.
func TestReadAnalysisAbsentIsErrNoAnalysis(t *testing.T) {
	if _, err := ReadAnalysis(t.TempDir()); err != ErrNoAnalysis {
		t.Fatalf("ReadAnalysis on an empty directory: %v, want ErrNoAnalysis", err)
	}
}

// TestEncodeAnalysisSmokesAndDoorSpans pins the replay's smoke and door blocks:
// a smoke's cells are the resolved delta stream in the wire shape (the expiry is
// null when never observed, the position is 0.1 u), and a door's spans are keyed
// by its class and 0.01 u origin with [start, end) ticks.
func TestEncodeAnalysisSmokesAndDoorSpans(t *testing.T) {
	doc := AnalysisDoc{
		Smokes: []AnalysisSmoke{{
			Round: 2, Entity: 7, DetTick: 100, ExpTick: 0,
			Det:   [3]float64{10.04, -3.26, 0.1},
			Cells: []smokevox.Delta{{Tick: 100, Added: []smokevox.Cell{1, 2}}, {Tick: 107, Removed: []smokevox.Cell{2}}},
		}},
		Doors: []AnalysisDoorSpans{{
			Class:   "prop_door_rotating",
			Origin:  [3]float64{1.004, -2.5, 3},
			Gone:    []encounter.DoorSpan{{Start: 30, End: 40}},
			Damaged: []encounter.DoorSpan{},
		}},
	}
	raw, err := EncodeAnalysis(doc)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Smokes [][]json.RawMessage `json:"smokes"`
		Doors  [][]json.RawMessage `json:"doors"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Smokes) != 1 || len(got.Smokes[0]) != 8 {
		t.Fatalf("smokes = %s, want one 8-column row", raw)
	}
	if string(got.Smokes[0][3]) != "null" || string(got.Smokes[0][4]) != "10" || string(got.Smokes[0][5]) != "-3.3" {
		t.Fatalf("smoke identity/position = %s %s %s", got.Smokes[0][3], got.Smokes[0][4], got.Smokes[0][5])
	}
	if want := `[[100,[1,2]],[107,[],[2]]]`; string(got.Smokes[0][7]) != want {
		t.Fatalf("smoke cells = %s, want %s", got.Smokes[0][7], want)
	}
	if len(got.Doors) != 1 || string(got.Doors[0][1]) != "1" || string(got.Doors[0][4]) != "[[30,40]]" || string(got.Doors[0][5]) != "[]" {
		t.Fatalf("door row = %s", raw)
	}
}
