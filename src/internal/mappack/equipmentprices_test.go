package mappack

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/models"
)

// capturePriceSink registers a sink that records what the weapon job
// delivers and returns it for assertions. The restore runs on cleanup, so
// the package-global sink never leaks into another test.
func capturePriceSink(t *testing.T) *[]map[string]int {
	t.Helper()
	var got []map[string]int
	prev := SetEquipmentPriceSink(func(p map[string]int) error {
		got = append(got, p)
		return nil
	})
	t.Cleanup(func() { SetEquipmentPriceSink(prev) })
	return &got
}

// noopPriceSink registers a price sink that accepts every delivery, for
// tests that exercise the stats half only. Restored on cleanup.
func noopPriceSink(t *testing.T) {
	t.Helper()
	prev := SetEquipmentPriceSink(func(map[string]int) error { return nil })
	t.Cleanup(func() { SetEquipmentPriceSink(prev) })
}

// TestEquipmentPricesRealInstall runs the REAL extraction path
// (ExtractWeaponData decodes equipment prices from the install's
// scripts/weapons.vdata_c and delivers them through the price sink — there
// is no equipment_prices.json) and checks the loadout-facing price set:
// every item the default loadouts are built from must carry its game price
// (m_nPrice), so the derived thresholds can exist at all. Skipped without a
// CS2 install.
func TestEquipmentPricesRealInstall(t *testing.T) {
	cs2 := FindCS2("")
	if cs2 == "" {
		t.Skip("no local CS2 install")
	}
	got := capturePriceSink(t)
	out := filepath.Join(t.TempDir(), data.WeaponDataFile)
	if _, err := ExtractWeaponData(cs2, out); err != nil {
		t.Fatalf("extract weapon data: %v", err)
	}
	if len(*got) != 1 {
		t.Fatalf("price deliveries = %d, want exactly 1 per extraction", len(*got))
	}
	prices := (*got)[0]
	// The default loadouts' items (models.DefaultBuyLoadouts) plus the
	// armor/kit and a couple of grenades: names are canonical (the
	// icon-manifest keys), values the game's own list prices.
	want := map[string]int{
		"Kevlar + Helmet":    1000, // item_assaultsuit
		"Kevlar Vest":        650,  // item_kevlar
		"Defuse Kit":         400,  // item_defuser
		"MAC-10":             1050,
		"MP9":                1250,
		"AK-47":              2700,
		"M4A1":               2900, // weapon_m4a1_silencer
		"HE Grenade":         300,
		"Flashbang":          200,
		"Smoke Grenade":      300,
		"Molotov":            400,
		"Incendiary Grenade": 500,
		"Decoy Grenade":      50,
	}
	for name, w := range want {
		got, ok := prices[name]
		if !ok {
			t.Errorf("%s: no extracted price", name)
			continue
		}
		if got != w {
			t.Errorf("%s price = %d, want %d", name, got, w)
		}
	}
	// The grenade prices are the SAME game numbers models.utilityPrices
	// carries (the one canonical buy-price table for the death-drop
	// tiebreak): a fork here would let the two disagree.
	for _, name := range []string{"HE Grenade", "Flashbang", "Smoke Grenade", "Molotov", "Incendiary Grenade", "Decoy Grenade"} {
		if got, w := prices[name], models.UtilityPrice(name); got != w {
			t.Errorf("%s: extracted %d vs models.UtilityPrice %d (one canonical price)", name, got, w)
		}
	}
	// Every loadout-able item must price — a gap would leave the
	// thresholds underivable for that item.
	for id := range models.EquipmentKeys {
		if _, ok := prices[id]; !ok {
			t.Errorf("%s: no price in equipment prices", id)
		}
	}
	// No price file: the store table is the single source of truth, so a
	// price file beside weapons.json would be a second, never-read copy
	// (the name is spelled out here because the file's constants were
	// retired with it).
	if _, err := os.Stat(filepath.Join(filepath.Dir(out), "equipment_prices.json")); !os.IsNotExist(err) {
		t.Errorf("equipment_prices.json written by extraction (stat err = %v), want no price file", err)
	}
}

// TestExtractWeaponDataSurfacesPriceFailures pins the error visibility
// (the writer this replaced swallowed every price error with `err == nil`):
// an unwired sink, a failing delivery, and a price decode that finds no
// m_nPrice each fail the step — and a failed delivery writes no
// weapons.json, so nothing half-delivered is left for a promote. The
// delivery tests skip without a CS2 install (reaching the sink requires
// decoding the real file).
func TestExtractWeaponDataSurfacesPriceFailures(t *testing.T) {
	cs2 := FindCS2("")
	if cs2 == "" {
		t.Skip("no local CS2 install")
	}
	t.Run("no sink registered", func(t *testing.T) {
		prev := SetEquipmentPriceSink(nil)
		t.Cleanup(func() { SetEquipmentPriceSink(prev) })
		out := filepath.Join(t.TempDir(), data.WeaponDataFile)
		_, err := ExtractWeaponData(cs2, out)
		if err == nil || !strings.Contains(err.Error(), "no price sink registered") {
			t.Fatalf("err = %v, want the unwired-sink failure", err)
		}
		if _, statErr := os.Stat(out); !os.IsNotExist(statErr) {
			t.Errorf("weapons.json written despite the price failure (stat err = %v)", statErr)
		}
	})
	t.Run("sink rejects", func(t *testing.T) {
		prev := SetEquipmentPriceSink(func(map[string]int) error {
			return os.ErrPermission // stand-in for a failed store write
		})
		t.Cleanup(func() { SetEquipmentPriceSink(prev) })
		out := filepath.Join(t.TempDir(), data.WeaponDataFile)
		_, err := ExtractWeaponData(cs2, out)
		if err == nil || !errors.Is(err, os.ErrPermission) {
			t.Fatalf("err = %v, want the delivery failure wrapped", err)
		}
		if _, statErr := os.Stat(out); !os.IsNotExist(statErr) {
			t.Errorf("weapons.json written despite the delivery failure (stat err = %v)", statErr)
		}
	})
}

// TestExtractEquipmentPricesDecodeFailure pins the parse half of the same
// contract without a CS2 install: a tree that prices nothing cannot value
// any loadout, so the decode error surfaces instead of being skipped.
func TestExtractEquipmentPricesDecodeFailure(t *testing.T) {
	err := extractEquipmentPrices(map[string]any{})
	if err == nil || !strings.Contains(err.Error(), "m_nPrice") {
		t.Fatalf("err = %v, want the no-prices decode failure", err)
	}
}
