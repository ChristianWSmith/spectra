package integration_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/doorrule"
	"github.com/ChristianWSmith/spectra/internal/encounter"
	"github.com/ChristianWSmith/spectra/internal/extract"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/smokerule"
	"github.com/klauspost/compress/zstd"
)

// smokeDoorFixturePath is the committed baseline: every golden demo's smoke
// cells and door states as the analysis-side rules produce them over the
// import's raw facts (the import stores facts and pose only — the smoke
// reconstruction and the door state rule both run in analysis). The digests
// must keep reproducing exactly.
const smokeDoorFixturePath = "testdata/smoke_door_golden.json"

// updateSmokeDoor re-pins the fixture from the current outputs. Run it
// deliberately and put the justification in the commit:
//
//	go test ./internal/integration -run '^TestGoldenSmokeDoorOutputsPinned$' -update-smoke-door
var updateSmokeDoor = flag.Bool("update-smoke-door", false, "regenerate testdata/smoke_door_golden.json")

// smokeDoorFixture is one demo's pinned outputs: a count and digest per output
// stream, plus the first few full samples so a digest change is explainable.
type smokeDoorFixture struct {
	Smokes      int      `json:"smokes"`
	SmokeCells  int      `json:"smoke_cells"`
	SmokeSHA256 string   `json:"smoke_sha256"`
	Doors       int      `json:"doors"`
	DoorSpans   int      `json:"door_spans"`
	GoneSpans   int      `json:"gone_spans"`
	DamageSpans int      `json:"damaged_spans"`
	DoorSHA256  string   `json:"door_sha256"`
	SmokeSample []string `json:"smoke_sample"`
	DoorSample  []string `json:"door_sample"`
}

// smokeDoorCapture collects what the import's sinks receive: the raw smoke
// and door facts (the analysis sinks) and the pose tracks (the DoorSink).
// The oracle applies the analysis rules over them (smokerule.Pair,
// doorrule.Derive).
type smokeDoorCapture struct {
	smokes     []smokerule.SmokeVoxRecord
	events     []models.Event
	doors      []encounter.DoorTrack
	facts      *doorrule.Facts
	smokeFacts *smokerule.Facts
}

// AddSmokeFacts captures the RAW smoke facts the analysis sink receives; the
// oracle pairs them (smokerule.Pair, the analysis-side pairing).
func (c *smokeDoorCapture) AddSmokeFacts(f smokerule.Facts) error {
	c.smokeFacts = &f
	return nil
}

// AddVoice: the voice fact stream, unused here.
func (c *smokeDoorCapture) AddVoice(extract.VoiceFact) error { return nil }

// AddFrame, AddTicks: the analysis sink's other streams, unused here (the
// oracle reads the smoke and door facts only).
func (c *smokeDoorCapture) AddFrame(int32, []extract.PositionPlayer) error { return nil }

func (c *smokeDoorCapture) AddTicks(int32, int, []models.TickSample) error { return nil }

// AddDoorFacts captures the RAW facts the analysis sink receives; the oracle
// applies doorrule.Derive to them (the analysis-side door rule).
func (c *smokeDoorCapture) AddDoorFacts(f doorrule.Facts) error {
	c.facts = &f
	return nil
}

func (c *smokeDoorCapture) AddDoors(tracks []encounter.DoorTrack) error {
	c.doors = append(c.doors[:0:0], tracks...)
	return nil
}

// poseTracks strips the door state rule's spans, leaving the pose runs the
// replay stream stores (sidecar/doors.go writes Class, Origin and Runs only),
// and drops a track with no pose evidence (AddDoors does the same).
func poseTracks(ts []encounter.DoorTrack) []encounter.DoorTrack {
	out := make([]encounter.DoorTrack, 0, len(ts))
	for _, tr := range ts {
		if len(tr.Runs) == 0 {
			continue
		}
		out = append(out, encounter.DoorTrack{Class: tr.Class, Origin: tr.Origin, Runs: tr.Runs})
	}
	return out
}

// sameTrackSet reports whether two track lists hold the same tracks, in any order.
func sameTrackSet(t *testing.T, a, b []encounter.DoorTrack) bool {
	t.Helper()
	canon := func(ts []encounter.DoorTrack) []string {
		out := make([]string, 0, len(ts))
		for _, d := range ts {
			raw, err := json.Marshal(d)
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, string(raw))
		}
		sort.Strings(out)
		return out
	}
	return reflect.DeepEqual(canon(a), canon(b))
}

// smokeDoorDigest reduces one parse's captured outputs to the fixture shape.
func smokeDoorDigest(t *testing.T, c *smokeDoorCapture) smokeDoorFixture {
	t.Helper()
	smokes := append([]smokerule.SmokeVoxRecord(nil), c.smokes...)
	sort.Slice(smokes, func(i, j int) bool {
		if smokes[i].Round != smokes[j].Round {
			return smokes[i].Round < smokes[j].Round
		}
		return smokes[i].Entity < smokes[j].Entity
	})
	var fx smokeDoorFixture
	h := sha256.New()
	fx.Smokes = len(smokes)
	for i, r := range smokes {
		fx.SmokeCells += len(r.Cells)
		b, err := json.Marshal(struct {
			Round, Entity, DetTick, ExpTick int
			Det                             [3]float64
			Cells                           any
		}{r.Round, r.Entity, r.DetTick, r.ExpTick, [3]float64{r.DetX, r.DetY, r.DetZ}, r.Cells})
		if err != nil {
			t.Fatal(err)
		}
		_, _ = h.Write(b)
		if i < 2 {
			fx.SmokeSample = append(fx.SmokeSample, string(b))
		}
	}
	fx.SmokeSHA256 = hex.EncodeToString(h.Sum(nil))

	// Track order is not pinned: the door timeline's tracks are created as the
	// entities are observed, and two parses of one demo have listed the same
	// tracks in different orders (the digest was not stable run to run). The
	// digest sorts each track's canonical JSON, so it pins the set of tracks.
	var tracks [][]byte
	for _, d := range c.doors {
		fx.DoorSpans += len(d.Runs)
		fx.GoneSpans += len(d.Gone)
		fx.DamageSpans += len(d.Damaged)
		b, err := json.Marshal(d)
		if err != nil {
			t.Fatal(err)
		}
		tracks = append(tracks, b)
	}
	sort.Slice(tracks, func(i, j int) bool { return string(tracks[i]) < string(tracks[j]) })
	dh := sha256.New()
	fx.Doors = len(tracks)
	for i, b := range tracks {
		_, _ = dh.Write(b)
		if i < 2 {
			fx.DoorSample = append(fx.DoorSample, string(b))
		}
	}
	fx.DoorSHA256 = hex.EncodeToString(dh.Sum(nil))
	return fx
}

// TestGoldenSmokeDoorOutputsPinned parses every golden demo and pins the smoke
// cells per smoke and the door spans per door that the import produces.
func TestGoldenSmokeDoorOutputsPinned(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping golden-demo parses in -short mode")
	}
	names := []string{"de_ancient", "de_anubis", "de_cache", "de_dust2", "de_inferno", "de_mirage", "de_nuke"}
	repin := map[string]smokeDoorFixture{}
	var want map[string]smokeDoorFixture
	if !*updateSmokeDoor {
		raw, err := os.ReadFile(smokeDoorFixturePath)
		if err != nil {
			t.Fatalf("read fixture: %v", err)
		}
		if err := json.Unmarshal(raw, &want); err != nil {
			t.Fatalf("parse fixture: %v", err)
		}
	}
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join("..", "..", "..", "golden", name+".dem.zst")
			if skip, reason := shouldSkip(path); skip {
				t.Skip(reason)
			}
			c := &smokeDoorCapture{}
			parseGoldenSmokeDoor(t, path, c)
			// The analysis path: the raw facts, through the rule the encounter
			// build applies.
			if c.facts == nil {
				t.Fatal("analysis door facts not delivered")
			}
			// Track order is not stable across parses (see smokeDoorDigest), so
			// the comparison is over the sorted set of canonical track JSON.
			if c.smokeFacts == nil {
				t.Fatal("analysis smoke facts not delivered")
			}
			// The replay's smoke cells as analysis produces them: the pairing and
			// the canonical reconstruction (with the HE carve) over the raw facts.
			// The pins are the import's former replay journals (smokevoxels.json).
			c.smokes = smokerule.Pair(c.smokeFacts.Gens, c.smokeFacts.Dets, c.smokeFacts.Exps)
			smokerule.MaterializeSmokeVoxels(c.smokes, smokerule.HEBlasts(c.events))
			derived := doorrule.Derive(*c.facts)
			// The replay stream (the Doors sink) carries the POSE only — the
			// import applies no rule — so its tracks must be the derived
			// tracks with the rule's spans stripped (the writer stores Class,
			// Origin and Runs).
			if !sameTrackSet(t, c.doors, poseTracks(derived)) {
				t.Fatalf("the replay tracks differ from the derived pose runs")
			}
			c.doors = derived
			got := smokeDoorDigest(t, c)
			if *updateSmokeDoor {
				repin[name] = got
				return
			}
			fx, ok := want[name]
			if !ok {
				t.Fatalf("no pin for %s", name)
			}
			if got.Smokes != fx.Smokes || got.SmokeCells != fx.SmokeCells || got.SmokeSHA256 != fx.SmokeSHA256 {
				t.Errorf("smoke outputs: smokes %d cells %d sha %s; want %d %d %s",
					got.Smokes, got.SmokeCells, got.SmokeSHA256, fx.Smokes, fx.SmokeCells, fx.SmokeSHA256)
			}
			if got.Doors != fx.Doors || got.DoorSpans != fx.DoorSpans || got.GoneSpans != fx.GoneSpans ||
				got.DamageSpans != fx.DamageSpans || got.DoorSHA256 != fx.DoorSHA256 {
				t.Errorf("door outputs: doors %d runs %d gone %d damaged %d sha %s; want %d %d %d %d %s",
					got.Doors, got.DoorSpans, got.GoneSpans, got.DamageSpans, got.DoorSHA256,
					fx.Doors, fx.DoorSpans, fx.GoneSpans, fx.DamageSpans, fx.DoorSHA256)
			}
		})
	}
	if *updateSmokeDoor && len(repin) == len(names) {
		raw, err := json.MarshalIndent(repin, "", "  ")
		if err != nil {
			t.Fatalf("encode the fixture: %v", err)
		}
		if err := os.WriteFile(smokeDoorFixturePath, append(raw, '\n'), 0o644); err != nil { //nolint:gosec // fixed testdata path
			t.Fatalf("write %s: %v", smokeDoorFixturePath, err)
		}
		t.Logf("re-pinned %d golden demos in %s", len(repin), smokeDoorFixturePath)
	}
}

// parseGoldenSmokeDoor parses one golden demo with the smoke and door sinks
// attached (the same sink wiring the import uses).
func parseGoldenSmokeDoor(t *testing.T, path string, c *smokeDoorCapture) {
	t.Helper()
	f, err := os.Open(path) //nolint:gosec // fixed repo-root golden demo
	if err != nil {
		t.Fatalf("open golden demo: %v", err)
	}
	defer func() { _ = f.Close() }()
	zr, err := zstd.NewReader(f)
	if err != nil {
		t.Fatalf("zstd.NewReader: %v", err)
	}
	defer zr.Close()
	m, err := extract.Parse(context.Background(), zr, extract.ParseOptions{
		Doors:    c,
		Analysis: c,
	})
	if err != nil {
		t.Fatalf("extract.Parse: %v", err)
	}
	c.events = m.Events
}
