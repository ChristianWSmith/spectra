package main

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/data"
)

// TestCS2ExtractStepOrderIncludesWeapons pins the shared extraction's step
// list: the weapon step is part of the one path the app and the CLI run, in
// last place. With no install (cs2Dir "") nothing is detected or written, so
// every step reports the not-found error.
func TestCS2ExtractStepOrderIncludesWeapons(t *testing.T) {
	rep := runCS2Extraction("", nil, nil)
	var names []string
	for _, st := range rep.Steps {
		names = append(names, st.Name)
		if len(st.Errors) != 1 || st.Errors[0] != cs2NotFound || st.Count != 0 {
			t.Errorf("step %q = %+v, want only the not-found error", st.Name, st)
		}
	}
	if !slices.Equal(names, cs2ExtractOrder) {
		t.Errorf("step order = %v, want %v", names, cs2ExtractOrder)
	}
	if names[len(names)-1] != stepNameWeapons || !slices.Contains(names, stepNameWeapons) {
		t.Errorf("weapons is not the final step: %v", names)
	}
	if !rep.Failed(stepNameWeapons) {
		t.Error("Failed(weapons) = false for a run with no install")
	}
}

// TestAssetsReadyWantsWeaponData pins the readiness gate: weapons.json missing
// keeps the assets not ready, and writing it clears the weapon-data entry.
func TestAssetsReadyWantsWeaponData(t *testing.T) {
	useTempXDG(t)
	if err := data.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	ok, missing := assetsReady()
	if ok {
		t.Fatal("assetsReady = true with no extracted assets")
	}
	if !slices.Contains(missing, "weapon data") {
		t.Errorf("missing = %v, want it to list weapon data", missing)
	}
	if weaponDataReady() {
		t.Error("weaponDataReady = true with no weapons.json")
	}

	if err := os.WriteFile(data.WeaponDataPath(), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, missing = assetsReady()
	if slices.ContainsFunc(missing, func(m string) bool { return strings.Contains(m, "weapon") }) {
		t.Errorf("missing = %v after writing weapons.json, want no weapon entry", missing)
	}
	if !weaponDataReady() {
		t.Error("weaponDataReady = false after writing weapons.json")
	}
}
