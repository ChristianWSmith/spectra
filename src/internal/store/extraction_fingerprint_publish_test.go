package store

// The extraction's price write and the analysis-fingerprint publish commit
// in ONE transaction (the price-write crash window): the prospective
// fingerprints the caller computed from the NEW prices ride inside
// ApplyExtraction, so a failed apply rolls them back WITH the price rows and
// a successful one writes both in a single call — never a second
// transaction a crash could separate them in.

import (
	"reflect"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// extractionFingerprints is the store-side stand-in for the caller-computed
// prospective fingerprints (analytics.LiveFingerprintsByRate): the fixture
// map at every rate the library needs.
func extractionFingerprints(t *testing.T, st *Store) map[float64]map[string]string {
	t.Helper()
	cfg, err := st.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	loadouts, err := st.GetLoadouts()
	if err != nil {
		t.Fatalf("GetLoadouts: %v", err)
	}
	rates, err := st.FingerprintTickRates()
	if err != nil {
		t.Fatalf("FingerprintTickRates: %v", err)
	}
	fp := testFingerprints(cfg, loadouts)
	out := make(map[float64]map[string]string, len(rates))
	for _, rate := range rates {
		out[rate] = fp
	}
	return out
}

// publishedFingerprints reads the published-fingerprint table back as a
// rate → derivation → fingerprint map, with the derivations the publish
// deliberately drops (stampExcludedDerivations) folded out — that is the
// table's contract, not a gap.
func publishedFingerprints(t *testing.T, st *Store) map[float64]map[string]string {
	t.Helper()
	res, err := st.db.Query(`SELECT derivation, tick_rate, fingerprint FROM analysis_fingerprints`)
	if err != nil {
		t.Fatalf("read published fingerprints: %v", err)
	}
	defer res.Close()
	out := map[float64]map[string]string{}
	for res.Next() {
		var name, fp string
		var rate float64
		if err := res.Scan(&name, &rate, &fp); err != nil {
			t.Fatalf("read published fingerprints: %v", err)
		}
		if out[rate] == nil {
			out[rate] = map[string]string{}
		}
		out[rate][name] = fp
	}
	if err := res.Err(); err != nil {
		t.Fatalf("read published fingerprints: %v", err)
	}
	return out
}

// stampChecked copies a per-rate map down to the derivations the publish
// keeps (the stamp freshness set).
func stampChecked(fps map[float64]map[string]string) map[float64]map[string]string {
	out := make(map[float64]map[string]string, len(fps))
	for rate, m := range fps {
		kept := map[string]string{}
		for name, fp := range m {
			if stampFreshnessDerivation(name) {
				kept[name] = fp
			}
		}
		out[rate] = kept
	}
	return out
}

// TestApplyExtractionPublishesFingerprintsWithThePriceRows pins the crash
// window shut: the prospective fingerprints (computed from the NEW prices
// before the write) land INSIDE ApplyExtraction's transaction — a failing
// apply rolls them back together with the price rows, one successful call
// writes both, and a price-moving write that carries none is refused before
// anything is written.
func TestApplyExtractionPublishesFingerprintsWithThePriceRows(t *testing.T) {
	st := openMem(t)
	// A library holding a non-default-rate match: the publish must cover
	// BOTH rates (the default always ships).
	matchID := seedReadyMatch(t, st, "extract-fp-128")
	if _, err := st.db.Exec(`UPDATE matches SET tick_rate = 128 WHERE id = ?`, matchID); err != nil {
		t.Fatalf("set tick rate: %v", err)
	}
	base := extractionFingerprints(t, st)
	if len(base) != 2 {
		t.Fatalf("fixture rates = %v, want the default and 128", base)
	}
	if err := st.PublishFingerprintsByRate(base); err != nil {
		t.Fatalf("PublishFingerprintsByRate: %v", err)
	}

	prices := map[string]int{"AK-47": 2700}
	next := map[float64]map[string]string{}
	for rate, fps := range base {
		m := make(map[string]string, len(fps))
		for name, fp := range fps {
			m[name] = fp + "|new-prices"
		}
		next[rate] = m
	}

	// A price-moving write with no fingerprints is refused before the
	// transaction opens: the crash window must not be re-openable.
	if _, err := st.ApplyExtraction(ExtractionWrite{PricesSet: true, Prices: prices}); err == nil {
		t.Fatal("price-changing apply without fingerprints succeeded, want a refusal")
	}
	if p, _ := st.EquipmentPrices(); len(p) != 0 {
		t.Errorf("prices after the refused apply = %v, want none", p)
	}

	// A failing apply (the invalid pack) rolls the price rows AND the
	// fingerprint publish back TOGETHER — they are one transaction.
	bad := ExtractionWrite{
		Packs:        []MapPackWrite{{Pack: models.MapPack{Map: "not_an_official_map"}}},
		PricesSet:    true,
		Prices:       prices,
		Fingerprints: next,
	}
	if _, err := st.ApplyExtraction(bad); err == nil {
		t.Fatal("apply with an invalid pack succeeded, want an error")
	}
	if p, _ := st.EquipmentPrices(); len(p) != 0 {
		t.Errorf("prices after a failed apply = %v, want none (rolled back)", p)
	}
	if got, want := publishedFingerprints(t, st), stampChecked(base); !reflect.DeepEqual(got, want) {
		t.Errorf("fingerprints after a failed apply = %v, want the pre-apply %v (rolled back with the prices)", got, want)
	}

	// One successful call writes the prices AND the fingerprints — no
	// separate publish follows it.
	moved, err := st.ApplyExtraction(ExtractionWrite{PricesSet: true, Prices: prices, Fingerprints: next})
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if !moved {
		t.Error("apply with a changed price set reported rulesChanged false, want true")
	}
	if p, err := st.EquipmentPrices(); err != nil || p["AK-47"] != 2700 {
		t.Errorf("prices after apply = %v (%v), want AK-47 2700", p, err)
	}
	if got, want := publishedFingerprints(t, st), stampChecked(next); !reflect.DeepEqual(got, want) {
		t.Errorf("fingerprints after apply = %v, want exactly the prospective %v", got, want)
	}
}
