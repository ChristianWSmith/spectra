package asidecar

import (
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/extract"
	"github.com/ChristianWSmith/spectra/internal/models"
)

const (
	voiceA = uint64(76561198000000001)
	voiceB = uint64(76561198000000002)
	voiceC = uint64(76561198000000003)
)

// writeVoice writes one analysis file holding only the given voice facts and
// returns its match directory.
func writeVoice(t *testing.T, facts []extract.VoiceFact) string {
	t.Helper()
	dir := t.TempDir()
	w := NewWriter(dir)
	for _, f := range facts {
		if err := w.AddVoice(f); err != nil {
			t.Fatalf("AddVoice: %v", err)
		}
	}
	if _, err := w.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	return dir
}

func openVoice(t *testing.T, dir string) *Reader {
	t.Helper()
	r, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	return r
}

// voiceFixture is delivered in capture order: ties at tick 100 for two
// speakers, one out-of-order tick for A, and a caster.
func voiceFixture() []extract.VoiceFact {
	return []extract.VoiceFact{
		{Tick: 100, Speaker: voiceA, Section: 0},
		{Tick: 100, Speaker: voiceB, Section: 0},
		{Tick: 100, Speaker: voiceA, Section: 1},
		{Tick: 90, Speaker: voiceA, Section: 2},
		{Tick: 95, Speaker: voiceC, Caster: true, Section: 0},
		{Tick: 100, Speaker: voiceB, Section: 5},
	}
}

// voiceWant is voiceFixture in the stored order: speakers in first-appearance
// order, each tick-sorted with equal ticks in delivery order.
func voiceWant() []extract.VoiceFact {
	return []extract.VoiceFact{
		{Tick: 90, Speaker: voiceA, Section: 2},
		{Tick: 100, Speaker: voiceA, Section: 0},
		{Tick: 100, Speaker: voiceA, Section: 1},
		{Tick: 100, Speaker: voiceB, Section: 0},
		{Tick: 100, Speaker: voiceB, Section: 5},
		{Tick: 95, Speaker: voiceC, Caster: true, Section: 0},
	}
}

func TestVoiceSectionRoundTripTiesAndCasters(t *testing.T) {
	r := openVoice(t, writeVoice(t, voiceFixture()))
	got, err := r.Voice(math.MinInt32, math.MaxInt32)
	if err != nil {
		t.Fatalf("Voice: %v", err)
	}
	if !reflect.DeepEqual(got, voiceWant()) {
		t.Fatalf("full read:\n got %+v\nwant %+v", got, voiceWant())
	}
}

func TestVoiceRangeReadEqualsFilteredFullRead(t *testing.T) {
	r := openVoice(t, writeVoice(t, voiceFixture()))
	full, err := r.Voice(math.MinInt32, math.MaxInt32)
	if err != nil {
		t.Fatal(err)
	}
	ranges := [][2]int32{{100, 100}, {91, 99}, {0, 89}, {90, 90}, {95, 100}, {101, 200}, {math.MinInt32, 94}}
	for _, rg := range ranges {
		got, err := r.Voice(rg[0], rg[1])
		if err != nil {
			t.Fatalf("Voice(%d,%d): %v", rg[0], rg[1], err)
		}
		var want []extract.VoiceFact
		for _, f := range full {
			if f.Tick >= rg[0] && f.Tick <= rg[1] {
				want = append(want, f)
			}
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("range [%d,%d]:\n got %+v\nwant %+v", rg[0], rg[1], got, want)
		}
	}
}

func TestVoiceEmptySectionIsValid(t *testing.T) {
	dir := writeVoice(t, nil)
	r := openVoice(t, dir)
	got, err := r.Voice(math.MinInt32, math.MaxInt32)
	if err != nil {
		t.Fatalf("empty Voice: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("empty section read %d facts", len(got))
	}
}

func TestVoiceMetaCountsFacts(t *testing.T) {
	dir := t.TempDir()
	w := NewWriter(dir)
	for _, f := range voiceFixture() {
		if err := w.AddVoice(f); err != nil {
			t.Fatal(err)
		}
	}
	meta, err := w.Close()
	if err != nil {
		t.Fatal(err)
	}
	if meta.Voices != len(voiceFixture()) {
		t.Fatalf("Meta.Voices = %d, want %d", meta.Voices, len(voiceFixture()))
	}
}

func TestAddVoiceAfterCloseFails(t *testing.T) {
	w := NewWriter(t.TempDir())
	if _, err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if err := w.AddVoice(extract.VoiceFact{}); err == nil {
		t.Fatal("AddVoice after Close succeeded")
	}
}

// TestVoiceSectionDecodeRejectsCorruption feeds the section decoder damaged
// raw bytes: each must return ErrCorrupt, and none may panic.
func TestVoiceSectionDecodeRejectsCorruption(t *testing.T) {
	good := encodeVoiceSection(voiceFixture())
	if _, err := decodeVoiceSection(good); err != nil {
		t.Fatalf("good section: %v", err)
	}
	cases := map[string][]byte{
		"empty":           {},
		"truncated":       good[:len(good)/2],
		"trailing":        append(append([]byte{}, good...), 0x00),
		"huge speakers":   {0xff, 0xff, 0xff, 0xff, 0x0f},
		"huge members":    {0x01, 0x01, 0xff, 0xff, 0xff, 0xff, 0x0f},
		"no speaker body": {0x01},
	}
	// Out-of-order ticks: speaker A with ticks 10 then 5 (delta -5 as zigzag varint 9).
	cases["ticks decrease"] = []byte{0x01, 0x01, 0x02, 0x14, 0x09, 0x00, 0x00, 0x00, 0x00}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if p := recover(); p != nil {
					t.Fatalf("panic: %v", p)
				}
			}()
			_, err := decodeVoiceSection(raw)
			if !errors.Is(err, ErrCorrupt) {
				t.Fatalf("err = %v, want ErrCorrupt", err)
			}
		})
	}
}

// TestCorruptVoiceSectionIsUnreadable damages the stored voice section of a real
// file: Open or Voice must fail with ErrCorrupt, never return a partial read.
func TestCorruptVoiceSectionIsUnreadable(t *testing.T) {
	dir := writeVoice(t, voiceFixture())
	path := Path(dir)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	r := openVoice(t, dir)
	sec := r.ix.Voice
	for i := sec.Off; i < sec.Off+sec.Len; i++ {
		data[i] ^= 0xa5
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	r2, err := Open(dir)
	if err != nil {
		if !errors.Is(err, ErrCorrupt) {
			t.Fatalf("Open err = %v, want ErrCorrupt", err)
		}
		return
	}
	if _, err := r2.Voice(math.MinInt32, math.MaxInt32); !errors.Is(err, ErrCorrupt) {
		t.Fatalf("Voice err = %v, want ErrCorrupt", err)
	}
}

// TestFileWithoutVoiceSectionFailsToOpen rewrites a file's index without its
// voice section (the layout before this change): the file must fail to open,
// never read as a match with no voice.
func TestFileWithoutVoiceSectionFailsToOpen(t *testing.T) {
	dir := writeVoice(t, voiceFixture())
	stripVoiceSection(t, dir)
	_, err := Open(dir)
	if !errors.Is(err, ErrCorrupt) {
		t.Fatalf("Open err = %v, want ErrCorrupt", err)
	}
	if Unreadable(err).Error() != unreadableMessage {
		t.Fatalf("message = %q, want the re-import message", Unreadable(err).Error())
	}
}

// stripVoiceSection rewrites the index JSON of the analysis file without the
// "voice" key, keeping every block where it is.
func stripVoiceSection(t *testing.T, dir string) {
	t.Helper()
	path := Path(dir)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	idxOff, _, err := checkHeader(data)
	if err != nil {
		t.Fatal(err)
	}
	var ix map[string]any
	if err := json.Unmarshal(data[idxOff:], &ix); err != nil {
		t.Fatal(err)
	}
	delete(ix, "voice")
	idx, err := json.Marshal(ix)
	if err != nil {
		t.Fatal(err)
	}
	out := append(append([]byte{}, data[:idxOff]...), idx...)
	putLE64(out[16:24], uint64(len(idx)))
	if err := os.WriteFile(path, out, 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestTickBlockKeepsEveryPlayingParticipant pins the tick encoding: a dead
// participant and one without a position are stored (alive and has-position bits,
// zero position bits for the missing position), Z round-trips, RawTicks returns
// them all in written order, and Ticks keeps only the positioned ones.
func TestTickBlockKeepsEveryPlayingParticipant(t *testing.T) {
	dir := t.TempDir()
	w := NewWriter(dir)
	if err := w.AddTicks(500, 3, []models.TickSample{
		{SteamID: "76561198000000001", Alive: true, HasPosition: true, Weapon: "ak47", InAir: true, X: 1.5, Y: -2, Z: 64, Side: "t"},
		{SteamID: "76561198000000002", Alive: false, HasPosition: false, Side: "ct"},
		{SteamID: "76561198000000003", Alive: true, HasPosition: false, Weapon: "usp", X: 9, Y: 9, Z: 9, Side: "ct"},
		{SteamID: "76561198000000004", Alive: true, HasPosition: true, Weapon: "m4a1", X: -3.25, Y: 7, Z: -0.25, Side: "t"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := w.AddTicks(501, 3, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Close(); err != nil {
		t.Fatal(err)
	}
	r := openVoice(t, dir)

	raw, err := r.RawTicks(0, math.MaxInt32)
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) != 2 || len(raw[0].Samples) != 4 {
		t.Fatalf("raw ticks: %d ticks, first has %d samples; want 2 and 4", len(raw), len(raw[0].Samples))
	}
	want := []TickSample{
		{SteamID: voiceA, Weapon: "ak47", InAir: true, Alive: true, HasPosition: true, X: 1.5, Y: -2, Z: 64},
		{SteamID: voiceB},
		{SteamID: voiceB + 1, Weapon: "usp", Alive: true},
		{SteamID: voiceB + 2, Weapon: "m4a1", Alive: true, HasPosition: true, X: -3.25, Y: 7, Z: -0.25},
	}
	if !reflect.DeepEqual(raw[0].Samples, want) {
		t.Fatalf("raw samples:\n got %+v\nwant %+v", raw[0].Samples, want)
	}
	if raw[0].Tick != 500 || raw[0].Round != 3 || len(raw[1].Samples) != 0 {
		t.Fatalf("tick frame headers wrong: %+v", raw[0:2])
	}

	positioned, err := r.Ticks(0, math.MaxInt32)
	if err != nil {
		t.Fatal(err)
	}
	if len(positioned) != 2 || len(positioned[0].Samples) != 2 {
		t.Fatalf("Ticks: %d ticks, first has %d samples; want 2 and 2", len(positioned), len(positioned[0].Samples))
	}
	for _, s := range positioned[0].Samples {
		if !s.HasPosition {
			t.Fatalf("Ticks returned a sample without a position: %+v", s)
		}
	}
	if positioned[0].Samples[1].Z != -0.25 {
		t.Fatalf("Z lost: %+v", positioned[0].Samples[1])
	}
}

// TestLegacyLayoutFileFailsToOpen opens a real analysis file written by the layout before
// this change (testdata/legacy_layout, produced from the HEAD writer of this package). Its
// header still says version 1, so only the missing voice section tells the layouts apart:
// it must fail with the re-import message, never read as a match with no voice.
func TestLegacyLayoutFileFailsToOpen(t *testing.T) {
	dir := filepath.Join("testdata", "legacy_layout")
	data, err := os.ReadFile(Path(dir))
	if err != nil {
		t.Fatal(err)
	}
	if string(data[:4]) != magic || le32(data[4:8]) != Version {
		t.Fatalf("fixture is not a version %d analysis file", Version)
	}
	_, err = Open(dir)
	if !errors.Is(err, ErrCorrupt) {
		t.Fatalf("Open err = %v, want ErrCorrupt", err)
	}
	if Unreadable(err).Error() != unreadableMessage {
		t.Fatalf("message = %q, want the re-import message", Unreadable(err).Error())
	}
}
