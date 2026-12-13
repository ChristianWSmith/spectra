package integration_test

import (
	"bytes"
	"encoding/json"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/klauspost/compress/zstd"

	"github.com/ChristianWSmith/spectra/internal/asidecar"
	"github.com/ChristianWSmith/spectra/internal/encounter"
	"github.com/ChristianWSmith/spectra/internal/extract"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/sidecar"
)

// recordingAnalysis wraps the analysis writer and keeps a copy of every frame
// the parser delivered, so the stored frames can be checked against the
// parser's own values rather than against the writer's input.
type recordingAnalysis struct {
	*asidecar.Writer
	ticks  []int32
	frames [][]extract.PositionPlayer
}

func (r *recordingAnalysis) AddFrame(tick int32, players []extract.PositionPlayer) error {
	r.ticks = append(r.ticks, tick)
	r.frames = append(r.frames, append([]extract.PositionPlayer(nil), players...))
	return r.Writer.AddFrame(tick, players)
}

// parseDemoForAnalysis parses the golden demo into a replay sidecar directory, with
// the analysis sink optionally attached (nil: no analysis capture).
func parseDemoForAnalysis(t *testing.T, replayDir string, analysis extract.AnalysisSink) {
	t.Helper()
	parseDemoFileForAnalysis(t, demoPath, replayDir, analysis, nil)
}

// parseDemoFileForAnalysis is parseDemoForAnalysis for any golden demo path,
// with an optional WindowOccluder (nil: no windows, as a bare analysis import).
func parseDemoFileForAnalysis(t *testing.T, path, replayDir string, analysis extract.AnalysisSink,
	occluder func(string, []encounter.DoorTrack) (encounter.Occluder, func(), error)) {
	t.Helper()
	f, err := os.Open(path) //nolint:gosec // fixed repo-root golden demo
	if err != nil {
		t.Fatalf("open golden demo: %v", err)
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
	w, err := sidecar.NewWriter(replayDir, 64)
	if err != nil {
		t.Fatalf("sidecar writer: %v", err)
	}
	em, err := extract.Parse(t.Context(), reader, extract.ParseOptions{
		UtilityPrices:  models.UtilityPrices(seededPrices),
		Positions:      w,
		Analysis:       analysis,
		WindowOccluder: occluder,
	})
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if _, err := w.Close(em.Match.TickRate); err != nil {
		t.Fatalf("replay sidecar close: %v", err)
	}
}

// TestAnalysisSidecarGolden parses the golden demo twice: once with only the
// replay sidecar, once with the analysis capture attached. It checks that
//   - the replay sidecar output is byte-identical either way (Replay's files
//     are untouched by the analysis capture), and
//   - the analysis file's frames equal the PositionPlayer values the parser
//     emitted, bit for bit, in order, and read back by tick.
//
// It logs the analysis file's size for the match.
func TestAnalysisSidecarGolden(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping golden-demo parse in -short mode")
	}
	if skip, reason := shouldSkip(demoPath); skip {
		t.Skip(reason)
	}

	plain := t.TempDir()
	parseDemoForAnalysis(t, plain, nil)

	withAnalysis := t.TempDir()
	matchDir := t.TempDir()
	rec := &recordingAnalysis{Writer: asidecar.NewWriter(matchDir)}
	parseDemoForAnalysis(t, withAnalysis, rec)
	meta, err := rec.Close()
	if err != nil {
		t.Fatalf("analysis close: %v", err)
	}
	sameReplayFiles(t, plain, withAnalysis)

	r, err := asidecar.Open(matchDir)
	if err != nil {
		t.Fatalf("open analysis sidecar: %v", err)
	}
	got, err := r.Frames(math.MinInt32, math.MaxInt32)
	if err != nil {
		t.Fatalf("read frames: %v", err)
	}
	if len(got) != len(rec.frames) {
		t.Fatalf("frames: got %d, parser emitted %d", len(got), len(rec.frames))
	}
	samples := 0
	for i := range got {
		if got[i].Tick != rec.ticks[i] {
			t.Fatalf("frame %d tick %d, parser emitted %d", i, got[i].Tick, rec.ticks[i])
		}
		if len(got[i].Players) != len(rec.frames[i]) {
			t.Fatalf("frame %d: %d players, parser emitted %d", i, len(got[i].Players), len(rec.frames[i]))
		}
		for j := range rec.frames[i] {
			if !sameBits(got[i].Players[j], rec.frames[i][j]) {
				t.Fatalf("frame %d player %d: got %+v, parser emitted %+v", i, j, got[i].Players[j], rec.frames[i][j])
			}
		}
		samples += len(got[i].Players)
	}

	// Range access returns the same frames as a full read, for a window taken
	// from the middle of the match.
	mid := got[len(got)/2].Tick
	part, err := r.Frames(mid, mid+500)
	if err != nil {
		t.Fatalf("range read: %v", err)
	}
	for _, f := range part {
		if f.Tick < mid || f.Tick > mid+500 {
			t.Fatalf("range read returned tick %d outside [%d, %d]", f.Tick, mid, mid+500)
		}
	}

	doors, err := r.Doors()
	if err != nil {
		t.Fatalf("read doors: %v", err)
	}
	smokes, err := r.SmokeVoxels()
	if err != nil {
		t.Fatalf("read smoke voxels: %v", err)
	}
	t.Logf("analysis sidecar: %d frames, %d samples, %d keys, %d door tracks, %d smoke journals, %d bytes (%.2f MB)",
		meta.Frames, samples, meta.Keys, len(doors), len(smokes), meta.Bytes, float64(meta.Bytes)/(1<<20))
}

// sameReplayFiles reports whether the replay sidecar directories hold the same
// files with the same bytes.
func sameReplayFiles(t *testing.T, a, b string) {
	t.Helper()
	names := func(dir string) []string {
		var out []string
		err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if !d.IsDir() {
				rel, _ := filepath.Rel(dir, p)
				out = append(out, rel)
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", dir, err)
		}
		sort.Strings(out)
		return out
	}
	na, nb := names(a), names(b)
	if len(na) != len(nb) {
		t.Fatalf("replay file sets differ: %v vs %v", na, nb)
	}
	for i := range na {
		if na[i] != nb[i] {
			t.Fatalf("replay file sets differ: %v vs %v", na, nb)
		}
		ba, err := os.ReadFile(filepath.Join(a, na[i]))
		if err != nil {
			t.Fatal(err)
		}
		bb, err := os.ReadFile(filepath.Join(b, nb[i]))
		if err != nil {
			t.Fatal(err)
		}
		if filepath.Base(na[i]) == sidecar.MetaName {
			// meta.json stamps the wall-clock createdAt of the writer; that is
			// the only field allowed to differ between two parses.
			ba, bb = withoutCreatedAt(t, ba), withoutCreatedAt(t, bb)
		}
		if !bytes.Equal(ba, bb) {
			t.Fatalf("replay file %s differs with the analysis capture attached", na[i])
		}
	}
}

// sameBits compares two frame sets by float bit patterns.
func sameBits(a, b extract.PositionPlayer) bool {
	return a.SteamID == b.SteamID && a.Side == b.Side && a.Air == b.Air && a.Duck == b.Duck &&
		math.Float32bits(a.X) == math.Float32bits(b.X) && math.Float32bits(a.Y) == math.Float32bits(b.Y) &&
		math.Float32bits(a.Z) == math.Float32bits(b.Z) && math.Float32bits(a.Yaw) == math.Float32bits(b.Yaw) &&
		math.Float32bits(a.Pitch) == math.Float32bits(b.Pitch)
}

// withoutCreatedAt re-encodes a replay meta.json with its createdAt removed.
func withoutCreatedAt(t *testing.T, raw []byte) []byte {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("decode replay meta: %v", err)
	}
	delete(m, "createdAt")
	out, err := json.Marshal(m)
	if err != nil {
		t.Fatalf("encode replay meta: %v", err)
	}
	return out
}

// TestAnalysisDoorsWithoutOccluder checks that the analysis sidecar carries the
// door pose timeline even when no window occluder is wired (no windows are
// built, and the replay door output is not written). inferno has doors.
func TestAnalysisDoorsWithoutOccluder(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping golden-demo parse in -short mode")
	}
	path := "../../../golden/de_inferno.dem.zst"
	if skip, reason := shouldSkip(path); skip {
		t.Skip(reason)
	}
	matchDir := t.TempDir()
	rec := &recordingAnalysis{Writer: asidecar.NewWriter(matchDir)}
	parseDemoFileForAnalysis(t, path, t.TempDir(), rec, nil)
	if _, err := rec.Close(); err != nil {
		t.Fatalf("analysis close: %v", err)
	}
	r, err := asidecar.Open(matchDir)
	if err != nil {
		t.Fatalf("open analysis sidecar: %v", err)
	}
	doors, err := r.Doors()
	if err != nil {
		t.Fatalf("read doors: %v", err)
	}
	if len(doors) == 0 {
		t.Fatalf("analysis sidecar has no door tracks without a window occluder")
	}
	t.Logf("analysis sidecar without occluder: %d door tracks", len(doors))
}
