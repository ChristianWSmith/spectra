package store

import (
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// TestEncounterWindowPitchRoundTrip: each side's pitch is written to the
// window samples table and read back on its own side.
func TestEncounterWindowPitchRoundTrip(t *testing.T) {
	s := openMem(t)
	id := saveTestMatch(t, s, "/d/pitch.dem", "sha-pitch", time.Now())
	wins := []models.EncounterWindow{{
		Round: 1, P1: "100", P2: "200", StartTick: 10, EndTick: 11,
		Samples: []models.WindowSample{
			{Tick: 10, P1Eye: [3]float64{1, 2, 64}, P1World: [3]float64{1, 2, 0}, P2Eye: [3]float64{3, 4, 64}, P2World: [3]float64{3, 4, 0}, P1Pitch: -12.5, P2Pitch: 30, P1Yaw: 75, P2Yaw: -90},
			{Tick: 11, P1Eye: [3]float64{1, 2, 64}, P1World: [3]float64{1, 2, 0}, P2Eye: [3]float64{3, 4, 64}, P2World: [3]float64{3, 4, 0}},
		},
	}}
	if err := s.SaveEncounterWindows(id, wins); err != nil {
		t.Fatalf("SaveEncounterWindows: %v", err)
	}
	got, err := s.GetEncounterWindows(id)
	if err != nil {
		t.Fatalf("GetEncounterWindows: %v", err)
	}
	if len(got) != 1 || len(got[0].Samples) != 2 {
		t.Fatalf("windows = %+v", got)
	}
	if sm := got[0].Samples[0]; sm.P1Pitch != -12.5 || sm.P2Pitch != 30 {
		t.Errorf("pitch = (%v, %v), want (-12.5, 30)", sm.P1Pitch, sm.P2Pitch)
	}
	if sm := got[0].Samples[0]; sm.P1Yaw != 75 || sm.P2Yaw != -90 {
		t.Errorf("yaw = (%v, %v), want (75, -90)", sm.P1Yaw, sm.P2Yaw)
	}
	if sm := got[0].Samples[1]; sm.P1Pitch != 0 || sm.P2Pitch != 0 {
		t.Errorf("unset pitch = (%v, %v), want (0, 0)", sm.P1Pitch, sm.P2Pitch)
	}
}

// TestEncounterWindowRoundTrip writes a mutual window (two encounters) with its
// samples, reads it back, and checks that a second save replaces the match's rows.
func TestEncounterWindowRoundTrip(t *testing.T) {
	s := openMem(t)
	id := saveTestMatch(t, s, "/d/enc.dem", "sha-enc", time.Now())
	wins := []models.EncounterWindow{{
		Round: 2, P1: "100", P2: "200", StartTick: 500, EndTick: 502,
		Samples: []models.WindowSample{
			{Tick: 500, P1Eye: [3]float64{1, 2, 64}, P1World: [3]float64{1, 2, 0}, P2Eye: [3]float64{300, 4, 64}, P2World: [3]float64{300, 4, 0}},
			{Tick: 501, P1Eye: [3]float64{1, 2, 64}, P1World: [3]float64{1, 2, 0}, P2Eye: [3]float64{301, 4, 46}, P2World: [3]float64{301, 4, 0}},
		},
		Encounters: []models.Encounter{
			{Shooter: "100", Enemy: "200", StartTick: 500, EndTick: 501, SeedTick: 501},
			{Shooter: "200", Enemy: "100", StartTick: 501, EndTick: 502, SeedTick: 501},
		},
	}}
	if err := s.SaveEncounterWindows(id, wins); err != nil {
		t.Fatalf("SaveEncounterWindows: %v", err)
	}
	if err := s.SaveEncounterWindows(id, wins); err != nil {
		t.Fatalf("SaveEncounterWindows again: %v", err)
	}
	got, err := s.GetEncounterWindows(id)
	if err != nil {
		t.Fatalf("GetEncounterWindows: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("windows = %d, want 1 (a re-save replaces)", len(got))
	}
	w := got[0]
	if w.P1 != "100" || w.P2 != "200" || w.Round != 2 || w.StartTick != 500 || w.EndTick != 502 {
		t.Errorf("window header = %+v", w)
	}
	if len(w.Samples) != 2 || w.Samples[1].P2Eye != [3]float64{301, 4, 46} || w.Samples[0].P1World != [3]float64{1, 2, 0} {
		t.Errorf("samples = %+v", w.Samples)
	}
	if len(w.Encounters) != 2 || w.Encounters[0].Shooter != "100" || w.Encounters[1].Shooter != "200" {
		t.Errorf("encounters = %+v (both sides of the mutual fight)", w.Encounters)
	}
}
