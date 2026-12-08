package floorlearn

import (
	"bufio"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/floors"
	"github.com/ChristianWSmith/spectra/internal/sidecar"
	"github.com/ChristianWSmith/spectra/internal/source2"
)

// TestNukeSamplesConfirm151Floors feeds de_nuke's recorded player samples
// through the learning rule against the floor map built from its worldcol, and
// checks the reference count of confirmed floors. Skipped unless both
// SPECTRA_FLOORS_WORLDCOL (the worldcol cache) and SPECTRA_FLOORS_SAMPLES (a
// players.tsv: tick round sid side x y z inair slot) are set.
func TestNukeSamplesConfirm151Floors(t *testing.T) {
	wcPath := os.Getenv("SPECTRA_FLOORS_WORLDCOL")
	samples := os.Getenv("SPECTRA_FLOORS_SAMPLES")
	if wcPath == "" || samples == "" {
		t.Skip("SPECTRA_FLOORS_WORLDCOL and SPECTRA_FLOORS_SAMPLES not set")
	}
	wc, err := os.Open(wcPath)
	if err != nil {
		t.Fatal(err)
	}
	meshes, hulls, err := source2.ReadShapes(wc)
	wc.Close()
	if err != nil {
		t.Fatal(err)
	}
	f, _, err := floors.Build(floors.Input{Meshes: meshes, Hulls: hulls})
	if err != nil {
		t.Fatal(err)
	}
	frames, err := readSamples(samples)
	if err != nil {
		t.Fatal(err)
	}
	t0 := time.Now()
	known := map[uint32]bool{}
	// The samples are already the 8-a-second set, so every frame is judged.
	spots := Confirm(f, known, "de_nuke", 1, frames, 0, 1)
	t.Logf("samples=%d frames confirmed=%d spots, judged in %.3fs", len(frames), len(spots), time.Since(t0).Seconds())
	if len(known) != 151 {
		t.Fatalf("confirmed floors = %d, want 151", len(known))
	}
	// The spots resolve back to the same floors.
	if n := len(Confirmed(f, spots)); n != 151 {
		t.Fatalf("stored spots resolve to %d floors, want 151", n)
	}
}

// readSamples parses a players.tsv (one row per player sample, header row
// first) into one frame per tick, in tick order, with the rows' players.
func readSamples(path string) ([]sidecar.FrameWithPlayers, error) {
	fh, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer fh.Close()
	sc := bufio.NewScanner(fh)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	var frames []sidecar.FrameWithPlayers
	lastTick := ""
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "tick\t") || line == "" {
			continue
		}
		c := strings.Split(line, "\t")
		if len(c) < 9 {
			continue
		}
		x, err1 := strconv.ParseFloat(c[4], 64)
		y, err2 := strconv.ParseFloat(c[5], 64)
		z, err3 := strconv.ParseFloat(c[6], 64)
		slot, err4 := strconv.Atoi(c[8])
		if err1 != nil || err2 != nil || err3 != nil || err4 != nil {
			continue
		}
		if c[0] != lastTick || len(frames) == 0 {
			frames = append(frames, sidecar.FrameWithPlayers{})
			lastTick = c[0]
		}
		fr := &frames[len(frames)-1]
		fr.Players = append(fr.Players, sidecar.FramePlayer{
			Slot: slot, X: x, Y: y, Z: z, Air: c[7] == "1",
		})
	}
	return frames, sc.Err()
}
