package mappack

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/budget"
	"github.com/ChristianWSmith/spectra/internal/data"
)

// TestResolveWeaponNumberInheritance pins the _base walk on a synthetic tree:
// a weapon that sets nothing takes its values from its base, and a value set
// on the weapon wins over the base. Runs without a CS2 install.
func TestResolveWeaponNumberInheritance(t *testing.T) {
	root := map[string]any{
		"base_rifle": map[string]any{
			"_class":             "weapon_cs_base",
			"m_flMaxSpeed":       []any{float64(215), float64(100)},
			"m_flInaccuracyMove": []any{0.2},
		},
		"weapon_x": map[string]any{
			"_class":       "weapon_x",
			"_base":        "base_rifle",
			"m_flMaxSpeed": []any{float64(230)},
		},
	}
	if v, ok := resolveWeaponNumber(root, "weapon_x", weaponKeyMaxSpeed); !ok || v != 230 {
		t.Errorf("own value: got %v %v, want 230 true", v, ok)
	}
	if v, ok := resolveWeaponNumber(root, "weapon_x", weaponKeyMoveInacc); !ok || v != 0.2 {
		t.Errorf("inherited value: got %v %v, want 0.2 true", v, ok)
	}
	if _, ok := resolveWeaponNumber(root, "weapon_missing", weaponKeyMaxSpeed); ok {
		t.Error("unknown weapon resolved a value")
	}
}

// TestWeaponStatsFromTreeSkipsAbstractBases pins that the abstract weapon_cs_base
// entry is not a concrete weapon while a weapon whose _class is its own key is.
func TestWeaponStatsFromTreeSkipsAbstractBases(t *testing.T) {
	root := map[string]any{
		"weapon_base": map[string]any{"_class": "weapon_cs_base", "m_flMaxSpeed": []any{float64(250)}, "m_flInaccuracyMove": []any{0.1}},
		"weapon_x": map[string]any{
			"_class":             "weapon_x",
			"m_flMaxSpeed":       []any{float64(200)},
			"m_flInaccuracyMove": []any{0.1},
		},
	}
	got, err := weaponStatsFromTree(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got["weapon_x"].MaxRunSpeed != 200 {
		t.Errorf("got %+v, want only weapon_x at 200", got)
	}
}

// TestLoadWeaponDataMissingFile pins the typed missing-file error: it names
// the file and is never replaced by an estimate.
func TestLoadWeaponDataMissingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), data.WeaponDataFile)
	_, err := data.LoadWeaponData(path)
	var missing *data.MissingWeaponDataError
	if !errors.As(err, &missing) {
		t.Fatalf("err = %v, want *MissingWeaponDataError", err)
	}
	if missing.Path != path || !strings.Contains(err.Error(), path) {
		t.Errorf("error does not name %s: %v", path, err)
	}
}

// TestReadWeaponStatsRealInstall decodes the real scripts/weapons.vdata_c,
// writes weapons.json, and loads it back. Skipped without a CS2 install.
// A no-op price sink is registered because the job always delivers its
// decoded prices (an unwired sink is a failure) — the price assertions live
// in TestEquipmentPricesRealInstall.
func TestReadWeaponStatsRealInstall(t *testing.T) {
	cs2 := FindCS2("")
	if cs2 == "" {
		t.Skip("no local CS2 install found")
	}
	noopPriceSink(t)
	out := filepath.Join(t.TempDir(), data.WeaponDataFile)
	n, err := ExtractWeaponData(cs2, out)
	if err != nil {
		t.Fatalf("extract weapon data: %v", err)
	}
	if n < 60 {
		t.Errorf("only %d weapons, want >= 60", n)
	}
	got, err := data.LoadWeaponData(out)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if len(got) != n {
		t.Errorf("loaded %d weapons, wrote %d", len(got), n)
	}
	// Values from the decoded install: ak47 run speed 215 and move
	// inaccuracy 0.17506; awp unscoped run speed 200 (scoped is 100).
	// taser sets neither value itself and must resolve through _base.
	checks := map[string]data.WeaponStats{
		"weapon_ak47": {MaxRunSpeed: 215, MoveInaccuracy: 0.17506},
		"weapon_awp":  {MaxRunSpeed: 200, MoveInaccuracy: 0.17648},
	}
	for name, want := range checks {
		s, ok := got[name]
		if !ok {
			t.Errorf("%s missing", name)
			continue
		}
		if s.MaxRunSpeed != want.MaxRunSpeed || math.Abs(float64(s.MoveInaccuracy-want.MoveInaccuracy)) > 1e-6 {
			t.Errorf("%s = %+v, want %+v", name, s, want)
		}
	}
	if _, ok := got["weapon_taser"]; !ok {
		t.Error("weapon_taser missing (inherited values)")
	}
	if _, ok := got["weapon_base"]; ok {
		t.Error("abstract weapon_base present")
	}
	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"max_run_speed"`) || !strings.Contains(string(raw), `"move_inaccuracy"`) {
		t.Errorf("weapons.json field names unexpected: %.200s", raw)
	}
}

// TestExtractWeaponDataHoldsSharedToken pins that the weapon job takes the
// shared "weapons" work token through WithBudget, the same pattern as the
// icon and sound jobs. The run fails fast on a bogus install (no CS2 needed).
func TestExtractWeaponDataHoldsSharedToken(t *testing.T) {
	var jobs []string
	prev := sharedJobHook
	sharedJobHook = func(job string) { jobs = append(jobs, job) }
	t.Cleanup(func() { sharedJobHook = prev })

	b := budget.New(1)
	_, err := ExtractWeaponData(filepath.Join(t.TempDir(), "no-cs2"), filepath.Join(t.TempDir(), "weapons.json"), WithBudget(b))
	if err == nil {
		t.Fatal("want an error for a missing install")
	}
	if len(jobs) != 1 || jobs[0] != "weapons" {
		t.Errorf("shared jobs = %v, want [weapons]", jobs)
	}
	// The token is handed back: a second acquire on the one-token pool does
	// not block.
	b.Acquire()
	b.Release()
}
