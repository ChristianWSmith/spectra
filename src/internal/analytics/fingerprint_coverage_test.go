package analytics

import (
	"maps"
	"reflect"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// coveragePrices prices every item the default loadouts list, so a loadout
// edit moves the derived thresholds (and never reads as "prices not
// extracted").
var coveragePrices = map[string]int{
	"Glock-18": 200, "Kevlar + Helmet": 1000, "MAC-10": 1250,
	"USP-S": 200, "Kevlar Vest": 650, "MP9": 1250,
	"AK-47": 2700, "M4A1": 3100,
}

// TestEveryRuleValueChangeMovesAFingerprint is the coverage pin for the
// invalidation path: a stored rule value reaches the freshness machinery
// ONLY through a published fingerprint (a derivation whose input it is), so
// every AnalysisConfig field and every loadout list must move at least one
// fingerprint when edited. A rule field with no derivation input would
// silently never invalidate anything — this test fails it instead.
//
// The scalar half is reflection-driven: a NEW field on the analysis rules is
// covered automatically, and an unhandled kind fails the pin until someone
// teaches it how the field moves (or declares, deliberately, that it moves
// nothing — which is exactly the conversation this test exists to force).
func TestEveryRuleValueChangeMovesAFingerprint(t *testing.T) {
	buy := func(l models.BuyLoadouts) models.BuyRules {
		t.Helper()
		r := models.DeriveBuyThresholds(l, coveragePrices)
		if !r.Ready {
			t.Fatalf("loadouts not derivable from the coverage prices: %+v", l)
		}
		return r
	}
	fp := func(c models.AnalysisConfig, l models.BuyLoadouts) map[string]string {
		t.Helper()
		out, err := Fingerprints(ConfigFrom(c, buy(l), 0), "")
		if err != nil {
			t.Fatalf("Fingerprints: %v", err)
		}
		if len(out) == 0 {
			t.Fatal("Fingerprints returned nothing")
		}
		return out
	}

	baseC := store.DefaultConfig // the real seeded defaults, never a bare literal (a zero vis grid is not a rule)
	baseL := models.DefaultBuyLoadouts()
	base := fp(baseC, baseL)

	// The analysis-rule scalars (TradeWindowS, TradeOppDistance, …).
	v := reflect.ValueOf(&baseC).Elem()
	typ := v.Type()
	for i := 0; i < typ.NumField(); i++ {
		f := typ.Field(i)
		if f.PkgPath != "" {
			continue // unexported: not a stored rule value
		}
		fv := v.Field(i)
		orig := reflect.New(fv.Type()).Elem()
		orig.Set(fv)
		switch fv.Kind() {
		case reflect.Float64:
			fv.SetFloat(fv.Float() + 1.5)
		case reflect.Int:
			fv.SetInt(fv.Int() + 250)
		default:
			t.Fatalf("models.AnalysisConfig.%s has kind %s — teach this pin how a change to it moves a fingerprint", f.Name, fv.Kind())
		}
		if got := fp(baseC, baseL); maps.Equal(got, base) {
			t.Errorf("changing AnalysisConfig.%s moved no fingerprint — it can never invalidate stored analysis", f.Name)
		}
		fv.Set(orig)
	}

	// The loadout lists (the buy thresholds' source): walk the nesting
	// (BuyLoadouts → side → T/CT lists) to every item list.
	var lists []struct {
		path string
		v    reflect.Value
	}
	var walk func(path string, v reflect.Value)
	walk = func(path string, v reflect.Value) {
		switch v.Kind() {
		case reflect.Struct:
			t := v.Type()
			for i := 0; i < t.NumField(); i++ {
				f := t.Field(i)
				if f.PkgPath != "" {
					continue
				}
				walk(path+"."+f.Name, v.Field(i))
			}
		case reflect.Slice:
			if v.Len() > 0 && v.Index(0).Kind() == reflect.Struct {
				if q, ok := v.Index(0).Type().FieldByName("Qty"); ok && q.Type.Kind() == reflect.Int {
					lists = append(lists, struct {
						path string
						v    reflect.Value
					}{path, v})
					return
				}
			}
			t.Fatalf("models.BuyLoadouts%s has no item list with a Qty — teach this pin how to edit it", path)
		}
	}
	walk("", reflect.ValueOf(&baseL).Elem())
	if len(lists) == 0 {
		t.Fatal("no loadout item lists found — the pin walks them all")
	}
	for _, l := range lists {
		orig := l.v.Index(0).FieldByName("Qty").Int()
		l.v.Index(0).FieldByName("Qty").SetInt(orig + 1)
		if got := fp(baseC, baseL); maps.Equal(got, base) {
			t.Errorf("changing BuyLoadouts%s moved no fingerprint — it can never invalidate stored analysis", l.path)
		}
		l.v.Index(0).FieldByName("Qty").SetInt(orig)
	}
}
