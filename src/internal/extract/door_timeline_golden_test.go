package extract

import (
	"context"
	"io"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/klauspost/compress/zstd"

	"github.com/ChristianWSmith/spectra/internal/doorrule"
	"github.com/ChristianWSmith/spectra/internal/encounter"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/smokerule"
)

// doorCaptureSink is the extract.DoorSink test double: it records the
// one delivery so a test can compare it against the raw facts.
type doorCaptureSink struct {
	tracks []encounter.DoorTrack
}

func (s *doorCaptureSink) AddDoors(tracks []encounter.DoorTrack) error {
	s.tracks = tracks
	return nil
}

// doorFactsSink is the extract.AnalysisSink test double's door half: it keeps
// the raw facts the analysis sink receives, so the test can apply the door
// state rule the way analysis does (doorrule.Derive on read).
type doorFactsSink struct {
	facts *doorrule.Facts
}

func (s *doorFactsSink) AddFrame(int32, []PositionPlayer) error         { return nil }
func (s *doorFactsSink) AddTicks(int32, int, []models.TickSample) error { return nil }
func (s *doorFactsSink) AddDoorFacts(f doorrule.Facts) error            { s.facts = &f; return nil }
func (s *doorFactsSink) AddSmokeFacts(smokerule.Facts) error            { return nil }
func (s *doorFactsSink) AddVoice(VoiceFact) error                       { return nil }

// End-to-end (demo → timeline): the golden de_nuke parse must hand the
// replay stream one track per PHYSICAL door — the demo's 112 door entity
// instances (indices recycled as doors enter and re-enter the PVS) collapse
// to de_nuke's four lump doors — each with runs carrying the states and
// poses the stream transmitted; the door state rule over the same parse's
// facts yields the destroyed and damaged spans analysis derives.
//
// Skip-if-absent: needs the LFS-pulled golden de_nuke demo; skips in -short
// (it parses the whole demo, like the other golden tests).
func TestGoldenNukeDoorTimeline(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping full-demo parse in -short mode")
	}
	path := "../../../golden/de_nuke.dem.zst"
	f, err := os.Open(path)
	if err != nil {
		t.Skipf("golden de_nuke demo absent (git lfs pull): %v", err)
	}
	defer f.Close()
	magic := make([]byte, 4)
	if _, err := io.ReadFull(f, magic); err != nil {
		t.Fatal(err)
	}
	if magic[0] != 0x28 || magic[1] != 0xb5 {
		t.Skip("golden de_nuke demo is an LFS pointer, not pulled")
	}
	src := io.MultiReader(magicReader(magic), f)
	dec, err := zstd.NewReader(src)
	if err != nil {
		t.Fatal(err)
	}
	defer dec.Close()

	sink := &doorCaptureSink{}
	facts := &doorFactsSink{}
	opts := ParseOptions{
		// The sidecar stream's ONE delivery (extract.DoorSink): the pose
		// runs the replay stores. The door state rule is analysis's — the
		// facts the analysis sink keeps below are what it reads.
		Doors:    sink,
		Analysis: facts,
	}
	m, err := Parse(context.Background(), dec, opts)
	if err != nil {
		t.Fatalf("parse golden de_nuke: %v", err)
	}
	got := sink.tracks
	if sink.tracks == nil {
		t.Fatal("DoorSink never called: the parse collected a timeline but delivered no stream")
	}
	for _, w := range m.Warnings {
		if strings.Contains(w, "sight-line") {
			t.Errorf("unexpected sight-line warning: %s", w)
		}
	}
	if len(sink.tracks) != 4 {
		t.Fatalf("door tracks = %d, want 4 physical doors (de_nuke's lump), keys: %+v", len(sink.tracks), keys(sink.tracks))
	}
	var runs, states int
	openPose, maxRun := false, 0
	for _, tr := range got {
		if tr.Class != "prop_door_rotating" {
			t.Errorf("track class = %q, want prop_door_rotating", tr.Class)
		}
		if len(tr.Runs) == 0 {
			t.Errorf("door at %v has no runs", tr.Origin)
		}
		for i, r := range tr.Runs {
			if r.End < r.Start {
				t.Errorf("run %d runs backwards: %+v", i, r)
			}
			if r.State == 2 {
				states++
			}
			if r.Yaw >= 80 || r.Yaw <= -80 {
				openPose = true
			}
			if i > 0 && tr.Runs[i-1].End >= r.Start {
				t.Errorf("runs overlap or touch without a frame between them: %+v then %+v", tr.Runs[i-1], r)
			}
		}
		runs += len(tr.Runs)
		if n := len(tr.Runs); n > maxRun {
			maxRun = n
		}
	}
	// The stream carries live transitions (138 state transitions and 1,982
	// pose updates on this demo — CS2.md): a timeline of one run per door
	// would mean the poses never arrived.
	if runs < 500 {
		t.Errorf("runs = %d, want the transmitted swings to show as runs", runs)
	}
	if states == 0 {
		t.Error("no run observed DOOR_STATE_OPEN: doors never opened in the stream")
	}
	if !openPose {
		t.Error("no run observed an open yaw (±90): pose never left the closed pose")
	}
	// The spans the state rule derives from the same parse's facts
	// (doorrule.Derive on read — analysis): the replay stream itself is
	// pose only.
	if facts.facts == nil {
		t.Fatal("analysis door facts never delivered")
	}
	derived := doorrule.Derive(*facts.facts)
	// Destroyed spans: the top-layer door (257,-1310,-416) is deleted alone at
	// tick 63893, twenty-one ticks after its round ended, and no door stands
	// at its origin again before the next round start.
	var destroyed int
	topDestroyed := false
	for _, tr := range derived {
		for _, g := range tr.Gone {
			destroyed++
			if g.End <= g.Start {
				t.Errorf("destroyed span runs backwards: %+v at %v", g, tr.Origin)
			}
			if tr.Origin == [3]float64{257, -1310, -416} && g.Start == 63893 {
				topDestroyed = true
			}
		}
	}
	if destroyed != 24 {
		t.Errorf("destroyed spans = %d, want 24", destroyed)
	}
	if !topDestroyed {
		t.Error("the top-layer door's destruction at tick 63893 is not a destroyed span")
	}
	// Damaged spans: six door entities change their model away from the one
	// they were created with (22342 x2, 61959, 70626, 149758, 149835 — the
	// top-layer door steps 61959 -> 62125 -> 63056 and is destroyed at 63893,
	// so one span runs 61959 to 63893 across its round end).
	var damaged, firstDamaged int
	topDamaged := false
	for _, tr := range derived {
		for _, g := range tr.Damaged {
			damaged++
			if g.Start == 22342 {
				firstDamaged++
			}
			if g.End <= g.Start {
				t.Errorf("damaged span runs backwards: %+v at %v", g, tr.Origin)
			}
			if tr.Origin == [3]float64{257, -1310, -416} && g.Start == 61959 && g.End == 63893 {
				topDamaged = true
			}
		}
	}
	if damaged != 6 {
		t.Errorf("damaged spans = %d, want 6", damaged)
	}
	if firstDamaged != 2 {
		t.Errorf("damaged spans starting at tick 22342 = %d, want 2 (the two doors of the first swap)", firstDamaged)
	}
	if !topDamaged {
		t.Error("the top-layer door's damage is not one span [61959, 63893)")
	}
	t.Logf("tracks=%d runs=%d openRuns=%d maxRunsPerDoor=%d destroyed=%d damaged=%d", len(got), runs, states, maxRun, destroyed, damaged)
}

// keys formats tracks' identity keys for a failure message.
func keys(tracks []encounter.DoorTrack) []string {
	out := make([]string, len(tracks))
	for i, tr := range tracks {
		parts := make([]string, len(tr.Origin))
		for k, x := range tr.Origin {
			parts[k] = strconv.FormatFloat(x, 'g', -1, 64)
		}
		out[i] = tr.Class + "@" + strings.Join(parts, ",")
	}
	return out
}
