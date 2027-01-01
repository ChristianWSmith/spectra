package main

import (
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/asidecar"
	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/extract"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// commsFixtureRounds: round 1 starts at 80 with freeze time 80..90 (live from
// 90), round 2 starts at 300 with no freeze window. Tick 50 is before any round.
func commsFixtureRounds() []models.Round {
	return []models.Round{
		{Number: 1, StartTick: 80, FreezeEndTick: 90, WinTick: 250},
		{Number: 2, StartTick: 300, WinTick: 1000},
	}
}

// commsFixtureFrames are the position frames of the fixture: speaker 100 is
// alive in every frame, speaker 200 in tick 100 only (dead from tick 101 on).
// There is no frame at tick 150.
func commsFixtureFrames() []asidecar.Frame {
	pl := func(id uint64, x, y, z float32) extract.PositionPlayer {
		return extract.PositionPlayer{SteamID: id, X: x, Y: y, Z: z}
	}
	return []asidecar.Frame{
		{Tick: 50, Players: []extract.PositionPlayer{pl(100, 0, 0, 0)}},
		{Tick: 85, Players: []extract.PositionPlayer{pl(100, 0, 0, 0)}},
		{Tick: 100, Players: []extract.PositionPlayer{pl(100, 1, 1, 1), pl(200, 50, 60, 0)}},
		{Tick: 101, Players: []extract.PositionPlayer{pl(100, 2, 2, 2)}},
		{Tick: 200, Players: []extract.PositionPlayer{pl(100, 3, 3, 3)}},
		{Tick: 320, Players: []extract.PositionPlayer{pl(100, 4, 4, 4)}},
	}
}

// commsFixtureVoice covers every skip reason and several packets on one tick.
// 13 packets in all; 7 are plotted (100 twice and 200 once at tick 100, 100
// three times at tick 200, 100 once at tick 320).
func commsFixtureVoice() []extract.VoiceFact {
	v := func(tick int32, speaker uint64, caster bool) extract.VoiceFact {
		return extract.VoiceFact{Tick: tick, Speaker: speaker, Caster: caster}
	}
	return []extract.VoiceFact{
		v(50, 100, false),  // no round
		v(85, 100, false),  // freeze time
		v(100, 100, false), // plotted
		v(100, 100, false), // plotted, same tick
		v(100, 100, true),  // caster
		v(100, 200, false), // plotted: two speakers at once
		v(101, 200, false), // dead speaker
		v(150, 100, false), // no frame at this tick
		v(200, 100, false), // plotted, three packets on one tick
		v(200, 100, false),
		v(200, 100, false),
		v(320, 100, false), // plotted, round 2
		v(400, 100, false), // after the last frame: no frame
	}
}

// commsPt is one expected deposit: its round, speaker and z.
type commsPt struct {
	round   int
	subject string
	z       float64
}

func TestCommsWalkDeposits(t *testing.T) {
	src := presenceSource{matchID: 7, rounds: commsFixtureRounds()}
	d := sidecarData{frames: commsFixtureFrames(), voice: commsFixtureVoice()}
	var tally commsTally
	var got []heatPoint
	emit := func(p heatPoint) error { got = append(got, p); return nil }
	if err := commsKind(&tally).walk(src, d, false, func(int, int) {}, emit); err != nil {
		t.Fatalf("walk: %v", err)
	}

	want := commsTally{Packets: 13, Plotted: 7, Caster: 1, NoFrame: 2, NoRound: 1, Freeze: 1, NoSample: 1}
	if tally != want {
		t.Errorf("tally = %+v, want %+v", tally, want)
	}
	if len(got) != 7 {
		t.Fatalf("plotted %d points, want 7", len(got))
	}
	gotPts := make([]commsPt, 0, len(got))
	for _, p := range got {
		if p.Weight != voicePacketSeconds {
			t.Errorf("weight = %v, want %v (one packet = 10 ms)", p.Weight, voicePacketSeconds)
		}
		if p.MatchID != 7 || !p.HasZ {
			t.Errorf("point %+v: want match 7 and a Z", p)
		}
		gotPts = append(gotPts, commsPt{p.Round, p.Subject, p.Z})
	}
	wantPts := []commsPt{
		{1, "100", 1}, {1, "100", 1}, {1, "200", 0},
		{1, "100", 3}, {1, "100", 3}, {1, "100", 3},
		{2, "100", 4},
	}
	if !reflect.DeepEqual(gotPts, wantPts) {
		t.Errorf("points = %+v\nwant %+v", gotPts, wantPts)
	}
	// Positions come from the frame at the packet's own tick.
	if got[0].X != 1 || got[0].Y != 1 || got[2].X != 50 || got[2].Y != 60 {
		t.Errorf("positions read from the wrong frame: %+v / %+v", got[0], got[2])
	}
}

// commsFixtureMatch seeds one match with the fixture rounds and voice status,
// writes its analysis file (frames and voice) when withFile, and returns its id.
func commsFixtureMatch(t *testing.T, st *store.Store, sha string, voice string, withFile bool) int64 {
	t.Helper()
	id := seedCareerMatchWith(t, st, sha, nil, commsFixtureRounds(), voice)
	if !withFile {
		return id
	}
	dir := filepath.Join(data.MatchesDir(), strconv.FormatInt(id, 10))
	w := asidecar.NewWriter(dir)
	for _, f := range commsFixtureFrames() {
		if err := w.AddFrame(f.Tick, f.Players); err != nil {
			t.Fatalf("AddFrame: %v", err)
		}
	}
	for _, v := range commsFixtureVoice() {
		if err := w.AddVoice(v); err != nil {
			t.Fatalf("AddVoice: %v", err)
		}
	}
	if _, err := w.Close(); err != nil {
		t.Fatalf("Close sidecar: %v", err)
	}
	return id
}

func TestCommsRasterFilters(t *testing.T) {
	useTempXDG(t)
	st, err := store.Open(filepath.Join(t.TempDir(), "comms-filters.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	id := commsFixtureMatch(t, st, "comms-filters", models.VoicePresent, true)
	src, err := presenceSourceFor(st, id)
	if err != nil {
		t.Fatalf("presenceSourceFor: %v", err)
	}
	samples := func(f HeatmapFilter) int {
		g, err := sidecarRaster(commsKind(nil), []presenceSource{src}, f, nil, false)
		if err != nil {
			t.Fatalf("raster: %v", err)
		}
		return g.Samples
	}
	none := HeatmapFilter{RoundFrom: -1, RoundTo: -1}
	if n := samples(none); n != 7 {
		t.Errorf("unfiltered samples = %d, want 7", n)
	}
	if n := samples(HeatmapFilter{RoundFrom: 2, RoundTo: -1}); n != 1 {
		t.Errorf("round from 2 samples = %d, want 1", n)
	}
	if n := samples(HeatmapFilter{RoundFrom: -1, RoundTo: 1}); n != 6 {
		t.Errorf("round to 1 samples = %d, want 6", n)
	}
	if n := samples(HeatmapFilter{RoundFrom: -1, RoundTo: -1, SteamID: "200"}); n != 1 {
		t.Errorf("player 200 samples = %d, want 1", n)
	}
	// Side at the round: 100 is ct in round 1 only (round 2 has no stored side),
	// and round 1 holds the packets at ticks 100 and 200.
	if n := samples(HeatmapFilter{RoundFrom: -1, RoundTo: -1, Team: "ct"}); n != 5 {
		t.Errorf("side ct samples = %d, want 5 (100 in round 1)", n)
	}
	lo, hi := 2.0, 5.0
	if n := samples(HeatmapFilter{RoundFrom: -1, RoundTo: -1, ZMin: &lo, ZMax: &hi}); n != 4 {
		t.Errorf("floor band [2,5) samples = %d, want 4", n)
	}
}

func TestCommsHeatmapVoiceStatus(t *testing.T) {
	useTempXDG(t)
	st, err := store.Open(filepath.Join(t.TempDir(), "comms-status.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	as := newTestAnalytics(t, st)
	none := HeatmapFilter{RoundFrom: -1, RoundTo: -1}

	for _, status := range []string{models.VoiceAbsent, models.VoiceUnknown} {
		id := commsFixtureMatch(t, st, "comms-"+status, status, false)
		g, err := as.GetHeatmap(id, heatmapKindComms, none)
		if err != nil {
			t.Fatalf("GetHeatmap(comms, %s): %v", status, err)
		}
		if g.Voice != status || g.Samples != 0 || g.Kind != heatmapKindComms {
			t.Errorf("%s: voice=%q samples=%d kind=%q, want the status and an empty comms grid",
				status, g.Voice, g.Samples, g.Kind)
		}
	}
	id := commsFixtureMatch(t, st, "comms-present", models.VoicePresent, true)
	g, err := as.GetHeatmap(id, heatmapKindComms, none)
	if err != nil {
		t.Fatalf("GetHeatmap(comms, present): %v", err)
	}
	if g.Voice != "" || g.Samples != 7 {
		t.Errorf("present: voice=%q samples=%d, want no status and 7 samples", g.Voice, g.Samples)
	}
}

func TestCommsPoolAddsNothingWithoutVoice(t *testing.T) {
	useTempXDG(t)
	st, err := store.Open(filepath.Join(t.TempDir(), "comms-pool.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	none := HeatmapFilter{RoundFrom: -1, RoundTo: -1}
	present := commsFixtureMatch(t, st, "pool-present", models.VoicePresent, true)
	absent := commsFixtureMatch(t, st, "pool-absent", models.VoiceAbsent, false)
	unknown := commsFixtureMatch(t, st, "pool-unknown", models.VoiceUnknown, false)

	g, err := matchSetHeatmap(st, []int64{present, absent, unknown}, heatmapKindComms, none)
	if err != nil {
		t.Fatalf("pool with voice-less matches: %v", err)
	}
	if g.Samples != 7 || g.Kind != heatmapKindComms || g.Voice != "" {
		t.Errorf("pool samples=%d kind=%q voice=%q, want the present match's 7", g.Samples, g.Kind, g.Voice)
	}
	empty, err := matchSetHeatmap(st, []int64{absent, unknown}, heatmapKindComms, none)
	if err != nil {
		t.Fatalf("pool of voice-less matches: %v", err)
	}
	if empty.Samples != 0 || empty.Kind != heatmapKindComms || !reflect.DeepEqual(empty.Cells, emptyHeatGrid(heatmapKindComms).Cells) {
		t.Errorf("pool of voice-less matches is not the empty comms grid: samples=%d", empty.Samples)
	}
	if _, err := heatEventList(st, heatTestScope, []int64{present}, heatmapKindComms, none, HeatmapBBox{}, 0, 0); err == nil {
		t.Error("comms must be refused as an event list")
	}
}

// TestCommsIsNotAZoneKind: the zones reads take no comms population: no built-in zone statement
// is declared for comms.
func TestCommsIsNotAZoneKind(t *testing.T) {
	if _, ok := builtinZoneStatements(t)[heatmapKindComms]; ok {
		t.Error("comms must have no built-in zone statement")
	}
}

// TestCommsDepositTotal pins the seconds identity on the fixture: the seconds
// plotted plus the seconds skipped by each reason equal the packets times 10 ms.
func TestCommsDepositTotal(t *testing.T) {
	src := presenceSource{matchID: 7, rounds: commsFixtureRounds()}
	d := sidecarData{frames: commsFixtureFrames(), voice: commsFixtureVoice()}
	var tally commsTally
	var plotted float64
	if err := commsKind(&tally).walk(src, d, false, func(int, int) {}, func(p heatPoint) error {
		plotted += p.Weight
		return nil
	}); err != nil {
		t.Fatalf("walk: %v", err)
	}
	skipped := float64(tally.Caster+tally.NoFrame+tally.NoRound+tally.Freeze+tally.NoSample) * voicePacketSeconds
	total := float64(tally.Packets) * voicePacketSeconds
	if math.Abs(plotted+skipped-total) > 1e-9 {
		t.Errorf("plotted %.3f + skipped %.3f != packets %.3f s", plotted, skipped, total)
	}
}

// TestCommsDevDBBreakdown runs the comms raster over one imported match of the
// developer's real data (SPECTRA_DEV_DB, SPECTRA_DEV_MATCH; the data dir from
// XDG_DATA_HOME). It pins the seconds identity on real packets: the seconds
// plotted plus the seconds skipped, by reason, equal the packets times 10 ms,
// and it logs the breakdown and the one-match generate time. CI skips it.
func TestCommsDevDBBreakdown(t *testing.T) {
	dbPath := os.Getenv("SPECTRA_DEV_DB")
	if dbPath == "" {
		t.Skip("set SPECTRA_DEV_DB to run the comms breakdown on real data")
	}
	matchID, _ := strconv.ParseInt(os.Getenv("SPECTRA_DEV_MATCH"), 10, 64)
	if matchID == 0 {
		matchID = 1
	}
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("open dev db: %v", err)
	}
	defer func() { _ = st.Close() }()
	src, err := presenceSourceFor(st, matchID)
	if err != nil {
		t.Fatalf("presenceSourceFor: %v", err)
	}
	var tally commsTally
	var plotted float64
	t0 := time.Now()
	if _, err := sidecarRaster(commsKind(&tally), []presenceSource{src}, HeatmapFilter{RoundFrom: -1, RoundTo: -1}, nil, false); err != nil {
		t.Fatalf("comms raster: %v", err)
	}
	commsTime := time.Since(t0)
	t0 = time.Now()
	if _, err := sidecarRaster(presenceKind, []presenceSource{src}, HeatmapFilter{RoundFrom: -1, RoundTo: -1}, nil, false); err != nil {
		t.Fatalf("presence raster: %v", err)
	}
	presenceTime := time.Since(t0)
	plotted = float64(tally.Plotted) * voicePacketSeconds
	skipped := float64(tally.Caster+tally.NoFrame+tally.NoRound+tally.Freeze+tally.NoSample) * voicePacketSeconds
	total := float64(tally.Packets) * voicePacketSeconds
	t.Logf("packets=%d plotted=%d caster=%d no-frame=%d no-round=%d freeze=%d no-sample(dead)=%d",
		tally.Packets, tally.Plotted, tally.Caster, tally.NoFrame, tally.NoRound, tally.Freeze, tally.NoSample)
	t.Logf("seconds: plotted=%.2f skipped=%.2f total=%.2f (packets*0.01=%.2f)", plotted, skipped, plotted+skipped, total)
	t.Logf("generate one match: comms %s, presence %s", commsTime.Round(time.Millisecond), presenceTime.Round(time.Millisecond))
	if math.Abs(plotted+skipped-total) > 1e-6 {
		t.Errorf("plotted %.4f + skipped %.4f != packets %.4f s", plotted, skipped, total)
	}
}
