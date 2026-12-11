package macroopt

import (
	"io"
	"testing"
)

// The per-bucket cost weights (DefWeight, InvWeight, ArgWeight). Two
// properties matter and both are pinned here on hand-computed fixtures:
// the default weight 1 reproduces the unweighted byte arithmetic exactly
// — the manifest's byte-identity guarantee at default flags — and away
// from 1 each weight scales only its own bucket's bytes.

// weightFixture is one hand-built candidate over identical synthetic
// documents, with every figure of the expected score computed by hand:
// want is the net at DefaultConfig (all weights 1), defBytes/invBytes/
// argBytes are the three bucket totals the weights multiply.
type weightFixture struct {
	name     string
	docs     []string
	cand     *candidate
	want     int
	defBytes int
	invBytes int
	argBytes int
}

// weightFixtures returns a fresh fixture set (the candidates are rebuilt
// so no test can leak state into another).
//
// Fixture "literal": one fixed cell over eight tokens of a 37-byte
// statement, four occurrences. The window text and the definition are the
// same 21 bytes ("WHERE a = 1 AND b = 2"); each invocation is the
// provisional id ("opt_001" = 7 bytes) plus "{{" "}}" = 11 bytes; there
// are no arguments. Net at DefaultConfig (penalty 40):
//
//	4×21 − 4×11 − 21 − 40 = −21
//
// Fixture "parameterized": one slot between two fixed cells, three
// occurrences of "SELECT 1 FROM t WHERE x = 1". The window is the five
// bytes "x = 1", the definition is "x{{1}} 1" (8 bytes), the argument is
// the two bytes " =", and each invocation costs 11 + 1 (separator) + 2
// (argument) = 14 bytes. Net at DefaultConfig:
//
//	3×5 − 3×14 − 8 − 40 = −75
func weightFixtures() []weightFixture {
	litDocs := []string{
		"SELECT x FROM t WHERE a = 1 AND b = 2 ORDER BY q",
		"SELECT x FROM t WHERE a = 1 AND b = 2 ORDER BY q",
		"SELECT x FROM t WHERE a = 1 AND b = 2 ORDER BY q",
		"SELECT x FROM t WHERE a = 1 AND b = 2 ORDER BY q",
	}
	paramDocs := []string{
		"SELECT 1 FROM t WHERE x = 1",
		"SELECT 1 FROM t WHERE x = 1",
		"SELECT 1 FROM t WHERE x = 1",
	}
	return []weightFixture{
		{
			name: "literal",
			docs: litDocs,
			cand: &candidate{
				literal: true,
				key:     "literal",
				cells:   []patCell{{s: 0, e: 8, fixed: true, col: -1}},
				L:       8,
				occs:    []candOcc{{doc: 0, start: 4}, {doc: 1, start: 4}, {doc: 2, start: 4}, {doc: 3, start: 4}},
			},
			want:     -21,
			defBytes: 21,
			invBytes: 4 * 11,
			argBytes: 0,
		},
		{
			name: "parameterized",
			docs: paramDocs,
			cand: &candidate{
				key: "parameterized",
				cells: []patCell{
					{s: 0, e: 1, fixed: true, col: -1},
					{s: 1, e: 2, fixed: false, col: 0},
					{s: 2, e: 3, fixed: true, col: -1},
				},
				L:    3,
				occs: []candOcc{{doc: 0, start: 5}, {doc: 1, start: 5}, {doc: 2, start: 5}},
			},
			want:     -75,
			defBytes: 8,
			invBytes: 3 * 12,
			argBytes: 3 * 2,
		},
	}
}

// unweightedNet is the scoring formula exactly as it read before the cost
// weights existed, spelled out here as an independent oracle: the fragment
// bytes of every occurrence, minus every invocation (provisional id,
// separators and escaped argument texts), minus the definition once,
// minus the macro-count penalty. At default weights netScore must equal
// it byte for byte.
func unweightedNet(o *Optimizer, rc *readyCand, occs []candOcc) int {
	idLen := len(o.nextID()) + 4 // "{{" + id + "}}"
	total := 0
	for i, occ := range occs {
		inv := idLen
		if rc.params > 0 {
			d := o.docs[occ.doc]
			args := argsAt(d, occ.start, rc.cells, rc.params)
			inv += 1 + (rc.params - 1) // colon after name, colons between args
			for _, a := range args {
				inv += len(escapeArg(a))
			}
		}
		total += rc.fragLen[i] - inv
	}
	return total - rc.defLen - o.cfg.MacroPenalty
}

// finalizeFixture finalizes one fixture's candidate under one config and
// checks the candidate survived the way the fixture assumes: every
// occurrence scored, none lost to self-overlap or text variance. The
// optimizer comes back too, because the oracle needs the same instance
// the score was computed on.
func finalizeFixture(t *testing.T, f weightFixture, cfg Config) (*Optimizer, *readyCand) {
	t.Helper()
	o := New(testDocs(f.docs...), cfg)
	rc := o.finalize(f.cand)
	if len(rc.occs) != len(f.cand.occs) {
		t.Fatalf("%s: %d occurrences scored, want %d", f.name, len(rc.occs), len(f.cand.occs))
	}
	return o, rc
}

// TestCostWeightsAreIdentityAtDefault: with the default weights the net
// score is the unweighted byte arithmetic — equal to the pre-weights
// formula on every fixture and to the hand-computed number above — which
// is what keeps a default-flag run byte-identical to a run before the
// weights existed.
func TestCostWeightsAreIdentityAtDefault(t *testing.T) {
	for _, f := range weightFixtures() {
		t.Run(f.name, func(t *testing.T) {
			o, rc := finalizeFixture(t, f, DefaultConfig())
			if got, want := rc.net, unweightedNet(o, rc, rc.occs); got != want {
				t.Errorf("net = %d, want the unweighted formula's %d", got, want)
			}
			if rc.net != f.want {
				t.Errorf("net = %d, want the hand-computed %d", rc.net, f.want)
			}
		})
	}
}

// TestCostWeightScalesOnlyItsBucket: doubling one weight moves the score
// by exactly that bucket's bytes and leaves the other buckets alone —
// the argument weight is a no-op on a fixture with no arguments.
func TestCostWeightScalesOnlyItsBucket(t *testing.T) {
	for _, f := range weightFixtures() {
		t.Run(f.name, func(t *testing.T) {
			_, baseRC := finalizeFixture(t, f, DefaultConfig())
			base := baseRC.net
			if base != f.want {
				t.Fatalf("net = %d, want the hand-computed %d", base, f.want)
			}
			weight := func(name string, set func(*Config), shift int, bucket string) {
				t.Helper()
				cfg := DefaultConfig()
				set(&cfg)
				_, rc := finalizeFixture(t, f, cfg)
				if got := rc.net; got != base-shift {
					t.Errorf("%s: net = %d, want %d (base %d minus the %s bucket %d)",
						name, got, base-shift, base, bucket, shift)
				}
			}
			weight("DefWeight=2", func(c *Config) { c.DefWeight = 2 }, f.defBytes, "definition")
			weight("InvWeight=2", func(c *Config) { c.InvWeight = 2 }, f.invBytes, "invocation")
			weight("ArgWeight=2", func(c *Config) { c.ArgWeight = 2 }, f.argBytes, "argument")
		})
	}
}

// TestDefWeightFlipsExtraction: the weight reaches extraction, not just
// the arithmetic. The fixture's fragment nets 4×23 − 23 − 4×11 − 5 = 20
// against testConfig's floor of 5 and is extracted; with -def-weight 2 the
// definition is charged twice (4×23 − 2×23 − 44 − 5 = −3), the fragment
// falls below the floor, and nothing is extracted. The config comes
// through the production flag parser, so the test proves the command-line
// flag reaches the scoring model.
func TestDefWeightFlipsExtraction(t *testing.T) {
	sqls := []string{
		"s1 WHERE a.k = 1 AND b = 2",
		"s2 WHERE a.k = 1 AND b = 2",
		"s3 WHERE a.k = 1 AND b = 2",
		"s4 WHERE a.k = 1 AND b = 2",
	}
	const frag = "WHERE a.k = 1 AND b = 2"
	run := func(args ...string) *Optimizer {
		cfg := testConfig()
		var opts runOptions
		if _, err := parseFlags(&cfg, &opts, args, io.Discard); err != nil {
			t.Fatalf("parseFlags(%v): %v", args, err)
		}
		return runOpt(t, sqls, cfg)
	}

	def := run()
	if macroByDef(def, frag) == nil {
		t.Fatalf("default weights did not extract %q; macros: %v", frag, defs(def))
	}
	weighted := run("-def-weight=2")
	if macroByDef(weighted, frag) != nil {
		t.Errorf("-def-weight 2 still extracted %q; macros: %v", frag, defs(weighted))
	}
	if len(weighted.macros) != 0 {
		t.Errorf("-def-weight 2 extracted %d macros, want none: %v", len(weighted.macros), defs(weighted))
	}
}
