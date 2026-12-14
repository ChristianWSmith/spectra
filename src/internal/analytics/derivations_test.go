package analytics

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"unicode"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/rules"
	"github.com/ChristianWSmith/spectra/internal/store"
	"github.com/ChristianWSmith/spectra/internal/thresholds"
)

// TestDerivationRegistryAgreesWithTableClasses holds the registry and the
// store's table classification to each other, both ways: every analysis table
// a derivation names is registered and lists that derivation as its producer,
// and every table a derivation declares names it back.
func TestDerivationRegistryAgreesWithTableClasses(t *testing.T) {
	producers := store.AnalysisProducers()
	for table, names := range producers {
		for _, name := range names {
			d, ok := DerivationNamed(name)
			if !ok {
				t.Errorf("table %q names producer %q, which is not a registered derivation", table, name)
				continue
			}
			if !slices.Contains(d.Tables, table) {
				t.Errorf("table %q names producer %q, but that derivation does not list the table", table, name)
			}
		}
	}
	for _, d := range Derivations {
		for _, table := range d.Tables {
			if !slices.Contains(producers[table], d.Name) {
				t.Errorf("derivation %q writes %q, but tableClasses does not name it as the producer", d.Name, table)
			}
		}
	}
	seen := map[string]bool{}
	for _, d := range Derivations {
		if seen[d.Name] {
			t.Errorf("derivation %q is registered twice", d.Name)
		}
		seen[d.Name] = true
		if d.Version < 1 {
			t.Errorf("derivation %q has version %d; versions start at 1", d.Name, d.Version)
		}
		for _, up := range d.Upstream {
			if _, ok := DerivationNamed(up); !ok {
				t.Errorf("derivation %q names upstream %q, which is not registered", d.Name, up)
			}
		}
	}
}

// configInputs maps each Config field to the declared input it is — every
// field, so a rule value that no derivation declares fails
// TestConfigFieldsAreMapped until it is mapped (see derivations.go: a
// value is an input only through its declared name).
var configInputs = map[string]string{
	"TradeWindowS":      InTradeWindow,
	"TradeOppDistance":  InTradeDistance,
	"Buy":               InBuy,
	"TickRate":          InTickRate,
	"BlindFloorMS":      InBlindFloor,
	"AimEngageWindowMS": InAimEngageWindow,
	"AimShotConeDeg":    InAimShotCone,
	"AimTTKGraceMS":     InAimTTKGrace,
	"BurstGapMS":        InBurstGap,
	"BurstMinShots":     InBurstMinShots,
	"UtilityPrices":     InUtilPrices,
	"WeaponSpeeds":      InWeaponSpeeds,
	"EncounterRule":     InEncounterRule,
}

// TestConfigFieldsAreMapped fails when Config grows a field the registry does
// not classify: a new rule field must be declared as an input (or explicitly
// excluded) before any derivation can read it.
func TestConfigFieldsAreMapped(t *testing.T) {
	ty := reflect.TypeOf(Config{})
	for i := 0; i < ty.NumField(); i++ {
		name := ty.Field(i).Name
		if _, ok := configInputs[name]; !ok {
			t.Errorf("Config.%s has no declared input — map it in configInputs (derivations_test.go) and declare it on the derivations that read it", name)
		}
	}
}

// sourceIndex is the analytics package's non-test source, indexed by name:
// every function and method body, and every package-level var/const value.
type sourceIndex struct {
	nodes map[string][]ast.Node
	// pkgs are the import names of the package's files: a selector on one of
	// them names another package's symbol, never an indexed analytics name.
	pkgs map[string]bool
	// methods are the names declared as methods: reached only through a
	// selector, never as a bare identifier (a local named ticks is not Config.ticks).
	methods map[string]bool
}

func indexSource(t *testing.T) sourceIndex {
	t.Helper()
	fset := token.NewFileSet()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("read analytics source dir: %v", err)
	}
	var files []*ast.File
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatalf("parse analytics source: %v", err)
		}
		files = append(files, f)
	}
	idx := sourceIndex{nodes: map[string][]ast.Node{}, pkgs: map[string]bool{}, methods: map[string]bool{}}
	for _, f := range files {
		for _, imp := range f.Imports {
			name := strings.Trim(imp.Path.Value, `"`)
			if imp.Name != nil {
				name = imp.Name.Name
			} else if i := strings.LastIndex(name, "/"); i >= 0 {
				name = name[i+1:]
			}
			idx.pkgs[name] = true
		}
		for _, decl := range f.Decls {
			switch d := decl.(type) {
			case *ast.FuncDecl:
				if d.Recv != nil {
					idx.methods[d.Name.Name] = true
				}
				if d.Body != nil {
					idx.nodes[d.Name.Name] = append(idx.nodes[d.Name.Name], d.Body)
				}
			case *ast.GenDecl:
				if d.Tok != token.VAR && d.Tok != token.CONST {
					continue
				}
				for _, spec := range d.Specs {
					vs := spec.(*ast.ValueSpec)
					for _, n := range vs.Names {
						for _, v := range vs.Values {
							idx.nodes[n.Name] = append(idx.nodes[n.Name], v)
						}
					}
				}
			}
		}
	}
	return idx
}

// reach returns every name the entry functions reach through the package's
// source (identifiers and selectors that name an indexed function, method or
// value), and the config fields / thresholds constants those bodies touch.
func (idx sourceIndex) reach(entries []string) (names map[string]bool, cfgFields, thresholdConsts map[string]bool) {
	names = map[string]bool{}
	cfgFields = map[string]bool{}
	thresholdConsts = map[string]bool{}
	stack := slices.Clone(entries)
	for len(stack) > 0 {
		name := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if names[name] {
			continue
		}
		names[name] = true
		for _, node := range idx.nodes[name] {
			ast.Inspect(node, func(n ast.Node) bool {
				switch x := n.(type) {
				case *ast.Ident:
					if _, ok := idx.nodes[x.Name]; ok && !idx.pkgs[x.Name] && !idx.methods[x.Name] {
						stack = append(stack, x.Name)
					}
				case *ast.SelectorExpr:
					if id, ok := x.X.(*ast.Ident); ok && idx.pkgs[id.Name] {
						if id.Name == "thresholds" {
							thresholdConsts[x.Sel.Name] = true
						}
						return true
					}
					if id, ok := x.X.(*ast.Ident); ok && (id.Name == "cfg" || id.Name == "c") {
						cfgFields[x.Sel.Name] = true
					}
					if _, ok := idx.nodes[x.Sel.Name]; ok {
						stack = append(stack, x.Sel.Name)
					}
				}
				return true
			})
		}
	}
	return names, cfgFields, thresholdConsts
}

// constToEntry is the thresholds registry name of a Go const (UtilFlashWindowS
// → UTIL_FLASH_WINDOW_S).
func constToEntry(c string) string {
	rs := []rune(c)
	var b strings.Builder
	for i, r := range rs {
		if i > 0 && unicode.IsUpper(r) {
			prevLower := unicode.IsLower(rs[i-1]) || unicode.IsDigit(rs[i-1])
			// An acronym's last capital starts the next word: HEWindow → HE_WINDOW.
			nextLower := i+1 < len(rs) && unicode.IsLower(rs[i+1])
			if prevLower || (unicode.IsUpper(rs[i-1]) && nextLower) {
				b.WriteByte('_')
			}
		}
		b.WriteRune(unicode.ToUpper(r))
	}
	return b.String()
}

// TestDerivationDeclarationsMatchSource walks each derivation's entry functions
// through the package source and holds the declaration to what the code reads:
// the config fields and thresholds it touches must be exactly the declared
// inputs and thresholds (undeclared reads fail; over-declaration fails too), and
// every other derivation it reaches must be a declared upstream.
func TestDerivationDeclarationsMatchSource(t *testing.T) {
	idx := indexSource(t)
	registered := map[string]bool{}
	entryOwner := map[string]string{}
	for _, d := range Derivations {
		registered[d.Name] = true
		for _, e := range d.Entry {
			entryOwner[e] = d.Name
		}
	}
	for _, d := range Derivations {
		if d.Rollup {
			continue
		}
		if len(d.Entry) == 0 {
			// EncounterBuild: its code lives in encbuild, outside this package's
			// source walk. Its declared rule input and threshold are pinned by
			// TestEncounterBuildFingerprintFollowsItsInputs.
			continue
		}
		names, cfgFields, thrConsts := idx.reach(d.Entry)

		gotInputs := map[string]bool{}
		for f := range cfgFields {
			if in, ok := configInputs[f]; ok {
				gotInputs[in] = true
			}
		}
		wantInputs := map[string]bool{}
		for _, in := range d.Inputs {
			if _, code := codeRuleValue(in); in == InZoneSet || code {
				continue // not Config fields: the zone set is passed in, the code rules are constants
			}
			wantInputs[in] = true
		}
		for in := range gotInputs {
			if !wantInputs[in] {
				t.Errorf("derivation %s reads input %q but does not declare it", d.Name, in)
			}
		}
		for in := range wantInputs {
			if !gotInputs[in] {
				t.Errorf("derivation %s declares input %q but its code does not read it", d.Name, in)
			}
		}

		gotThr := map[string]bool{}
		for c := range thrConsts {
			gotThr[constToEntry(c)] = true
		}
		wantThr := map[string]bool{}
		for _, th := range d.Thresholds {
			wantThr[th] = true
		}
		for th := range gotThr {
			if !wantThr[th] {
				t.Errorf("derivation %s reads thresholds %q but does not declare it", d.Name, th)
			}
		}
		for th := range wantThr {
			if !gotThr[th] {
				t.Errorf("derivation %s declares threshold %q but its code does not read it", d.Name, th)
			}
		}

		// Upstream: every other derivation whose entry the code reaches must be
		// a declared upstream (directly or through a declared upstream).
		upstream := transitiveUpstream(d.Name)
		for name := range names {
			owner, ok := entryOwner[name]
			if !ok || owner == d.Name {
				continue
			}
			if !upstream[owner] {
				t.Errorf("derivation %s consumes %s (via %s) but does not declare it upstream", d.Name, owner, name)
			}
		}
	}
}

// transitiveUpstream is the set of derivations name consumes, directly or
// through its declared upstreams.
func transitiveUpstream(name string) map[string]bool {
	out := map[string]bool{}
	var walk func(string)
	walk = func(n string) {
		d, ok := DerivationNamed(n)
		if !ok {
			return
		}
		for _, u := range d.Upstream {
			if !out[u] {
				out[u] = true
				walk(u)
			}
		}
	}
	walk(name)
	return out
}

// fingerprintTestConfig is a plausible config: the default trade rule, a 64
// tick match and a buy rule with the four team thresholds set.
func fingerprintTestConfig() Config {
	return Config{
		TradeWindowS:     5,
		TradeOppDistance: 1000,
		TickRate:         64,
		Buy: models.BuyRules{Ready: true, Thresholds: models.BuyThresholds{
			ForceT: 4000, ForceCT: 4200, FullT: 20000, FullCT: 21000, PlayerFullT: 4000, PlayerFullCT: 4200,
		}},
	}
}

// changedDerivations is the sorted set of derivations whose fingerprint differs
// between two configs (both computed against the same zone hash).
func changedDerivations(t *testing.T, a, b Config, zoneA, zoneB string) []string {
	t.Helper()
	fa, err := Fingerprints(a, zoneA)
	if err != nil {
		t.Fatalf("fingerprints (a): %v", err)
	}
	fb, err := Fingerprints(b, zoneB)
	if err != nil {
		t.Fatalf("fingerprints (b): %v", err)
	}
	var out []string
	for name, fp := range fa {
		if fb[name] != fp {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

// TestFingerprintsAreDeterministic: the same inputs give the same map every
// time (no map-order dependence) and every per-match derivation has one.
func TestFingerprintsAreDeterministic(t *testing.T) {
	cfg := fingerprintTestConfig()
	first, err := Fingerprints(cfg, "zh")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 50; i++ {
		again, err := Fingerprints(cfg, "zh")
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(first, again) {
			t.Fatalf("fingerprints differ between two identical calls:\n%v\n%v", first, again)
		}
	}
	var want []string
	for _, d := range Derivations {
		if !d.Rollup {
			want = append(want, d.Name)
		}
	}
	got := make([]string, 0, len(first))
	for name := range first {
		got = append(got, name)
	}
	slices.Sort(got)
	slices.Sort(want)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("fingerprinted derivations = %v, want every per-match derivation %v", got, want)
	}
}

// TestFingerprintSensitivity: changing a DECLARED input changes exactly the
// derivations that declare it (and their downstream consumers); changing an
// UNDECLARED config field changes nothing.
func TestFingerprintSensitivity(t *testing.T) {
	base := fingerprintTestConfig()
	cases := []struct {
		name   string
		mutate func(*Config)
		zone   string
		want   []string
	}{
		{"trade window (declared by PlayerRounds, KillTags, TradeOpps)",
			func(c *Config) { c.TradeWindowS = 6 }, "", []string{"KillTags", "PlayerRounds", "TradeOpps"}},
		{"trade distance (declared by TradeOpps only)",
			func(c *Config) { c.TradeOppDistance = 900 }, "", []string{"TradeOpps"}},
		{"buy rule (declared by Classify only)",
			func(c *Config) { c.Buy.Ready = false }, "", []string{"Classify"}},
		{"buy thresholds (declared by Classify only)",
			func(c *Config) { c.Buy.Thresholds.FullT = 19000 }, "", []string{"Classify"}},
		{"zone set (declared by ZoneLinks only)", func(c *Config) {}, "zh2", []string{"ZoneLinks"}},
		{"weapon max run speed (declared by AimFacts; AimRules through its upstream)",
			func(c *Config) { c.WeaponSpeeds = map[string]float64{"weapon_ak47": 215} }, "", []string{"AimFacts", "AimRules"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mut := base
			tc.mutate(&mut)
			zoneAfter := "zh"
			if tc.zone != "" {
				zoneAfter = tc.zone
			}
			got := changedDerivations(t, base, mut, "zh", zoneAfter)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("changed = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestFingerprintTickRateReachesTheTickReaders: a tick-rate change moves every
// derivation that reads ticks, and nothing that does not (Classify, KillCredit,
// Clutches).
func TestFingerprintTickRateReachesTheTickReaders(t *testing.T) {
	base := fingerprintTestConfig()
	mut := base
	mut.TickRate = 128
	got := changedDerivations(t, base, mut, "zh", "zh")
	for _, must := range []string{"PlayerRounds", "KillTags", "TradeOpps", "FlashPairs", "Utility", "GrenadeLinks"} {
		if !slices.Contains(got, must) {
			t.Errorf("tick rate change left %s unchanged; changed = %v", must, got)
		}
	}
	for _, must := range []string{"Classify", "KillCredit", "Clutches"} {
		if slices.Contains(got, must) {
			t.Errorf("tick rate change moved %s, which reads no ticks; changed = %v", must, got)
		}
	}
}

// TestFingerprintUpstreamPropagates: a Version bump in KillCredit moves every
// derivation that consumes it (Clutches, PlayerRounds, DamageCredit, DeathUtility, and the aim
// facts' kill rows with the rules that read them) and nothing else.
func TestFingerprintUpstreamPropagates(t *testing.T) {
	cfg := fingerprintTestConfig()
	before, err := Fingerprints(cfg, "zh")
	if err != nil {
		t.Fatal(err)
	}
	saved := Derivations
	t.Cleanup(func() { Derivations = saved })
	Derivations = slices.Clone(saved)
	for i := range Derivations {
		if Derivations[i].Name == "KillCredit" {
			Derivations[i].Version++
		}
	}
	after, err := Fingerprints(cfg, "zh")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for name := range before {
		if before[name] != after[name] {
			got = append(got, name)
		}
	}
	slices.Sort(got)
	if want := []string{"AimFacts", "AimRules", "AliveCounts", "Clutches", "DamageCredit", "DeathUtility", "FlashBlinds", "KillCredit", "PlayerRounds"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("a KillCredit Version bump moved %v, want %v", got, want)
	}
}

// TestFingerprintThresholdValueReachesItsReaders: a threshold registry value
// moves exactly the derivations that declare it.
func TestFingerprintThresholdValueReachesItsReaders(t *testing.T) {
	cfg := fingerprintTestConfig()
	before, err := Fingerprints(cfg, "zh")
	if err != nil {
		t.Fatal(err)
	}
	for i := range thresholds.All {
		if thresholds.All[i].Name == "UTIL_FLASH_WINDOW_S" {
			old := thresholds.All[i].Value
			thresholds.All[i].Value = old + 1
			t.Cleanup(func() { thresholds.All[i].Value = old })
		}
	}
	after, err := Fingerprints(cfg, "zh")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for name := range before {
		if before[name] != after[name] {
			got = append(got, name)
		}
	}
	slices.Sort(got)
	if want := []string{"FlashBlinds", "FlashPairs", "Utility", "ZoneLinks"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("UTIL_FLASH_WINDOW_S moved %v, want %v", got, want)
	}
}

// TestFingerprintWeaponSpeedMovesOnlyAimDerivations: a weapon max-run-speed change (the
// weapons table's counter-strafe threshold input) moves the AimFacts fingerprint and the AimRules
// fingerprint through its upstream, and nothing else; a weapon that is added, removed, or
// re-speeded all move it.
func TestFingerprintWeaponSpeedMovesOnlyAimDerivations(t *testing.T) {
	base := fingerprintTestConfig()
	base.WeaponSpeeds = map[string]float64{"weapon_ak47": 215, "weapon_awp": 200}
	cases := map[string]map[string]float64{
		"re-speed":  {"weapon_ak47": 220, "weapon_awp": 200},
		"added":     {"weapon_ak47": 215, "weapon_awp": 200, "weapon_glock": 220},
		"removed":   {"weapon_ak47": 215},
		"no change": {"weapon_ak47": 215, "weapon_awp": 200},
	}
	for name, speeds := range cases {
		t.Run(name, func(t *testing.T) {
			mut := base
			mut.WeaponSpeeds = speeds
			got := changedDerivations(t, base, mut, "zh", "zh")
			want := []string{"AimFacts", "AimRules"}
			if name == "no change" {
				want = nil
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("changed = %v, want %v", got, want)
			}
		})
	}
}

// TestFingerprintPriceChangeMovesOnlyUtilityDerivations: a utility list price
// change moves the fingerprints of the two derivations that read the price table
// (DeathUtility's valuation and DeathDrops' tiebreak) and no other.
func TestFingerprintPriceChangeMovesOnlyUtilityDerivations(t *testing.T) {
	cfg := fingerprintTestConfig()
	before, err := Fingerprints(cfg, "zh")
	if err != nil {
		t.Fatal(err)
	}
	priced := make(map[string]int, len(cfg.UtilityPrices)+1)
	for k, v := range cfg.UtilityPrices {
		priced[k] = v
	}
	priced["Flashbang"] = priced["Flashbang"] + 50
	cfg.UtilityPrices = priced
	after, err := Fingerprints(cfg, "zh")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for name := range before {
		if before[name] != after[name] {
			got = append(got, name)
		}
	}
	slices.Sort(got)
	if want := []string{"DeathDrops", "DeathUtility"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("a utility price change moved %v, want %v", got, want)
	}
}

// fingerprintsWithout is Fingerprints under the registry with one declared
// input (or threshold) removed from one derivation: the test seam for "this
// declaration is what moves that fingerprint". The registry is restored on
// return, so each call starts from the real registry.
func fingerprintsWithout(t *testing.T, cfg Config, derivation, input string) map[string]string {
	t.Helper()
	saved := Derivations
	defer func() { Derivations = saved }()
	Derivations = slices.Clone(saved)
	for i := range Derivations {
		if Derivations[i].Name == derivation {
			Derivations[i].Inputs = slices.DeleteFunc(slices.Clone(Derivations[i].Inputs), func(s string) bool { return s == input })
		}
	}
	out, err := Fingerprints(cfg, "zh")
	if err != nil {
		t.Fatalf("fingerprints without %s.%s: %v", derivation, input, err)
	}
	return out
}

// TestCodeRuleInputsMoveTheirReaders: each code rule input (the side-switch
// cadence, the alive rule, the throw sector table) is a declared input of the
// derivations that read the rule, so the declaration is what moves those
// fingerprints: removing it from a reader moves exactly that reader.
func TestCodeRuleInputsMoveTheirReaders(t *testing.T) {
	cfg := fingerprintTestConfig()
	declared, err := Fingerprints(cfg, "zh")
	if err != nil {
		t.Fatal(err)
	}
	// moved is the set of fingerprints the declaration reaches: the reader and its
	// downstream consumers (EncounterBuild feeds AimFacts, and AimFacts feeds AimRules).
	cases := []struct {
		input  string
		reader string
		moved  []string
	}{
		{InSideSwitchRule, "TeamSides", []string{"Classify", "TeamSides"}},
		{InMoneyResetRule, "TeamSides", []string{"Classify", "TeamSides"}},
		{InAliveRule, "Clutches", []string{"Clutches"}},
		{InAliveRule, "AliveCounts", []string{"AliveCounts"}},
		{InThrowSectors, "ThrowFacts", []string{"ThrowFacts"}},
		{InZoneLinkKinds, "ZoneLinks", []string{"ZoneLinks"}},
		{InEncounterConstants, store.EncounterBuildDerivation, []string{"AimFacts", "AimRules", store.EncounterBuildDerivation}},
	}
	for _, tc := range cases {
		undeclared := fingerprintsWithout(t, cfg, tc.reader, tc.input)
		var got []string
		for name := range declared {
			if declared[name] != undeclared[name] {
				got = append(got, name)
			}
		}
		slices.Sort(got)
		want := slices.Clone(tc.moved)
		slices.Sort(want)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("declaring %s on %s moved %v, want %v", tc.input, tc.reader, got, want)
		}
	}
	if v, err := inputValue(InSideSwitchRule, cfg, "zh"); err != nil || v != rules.SideSwitchCanonical() {
		t.Fatalf("side-switch input = %q (%v), want the rules canonical text", v, err)
	}
}
