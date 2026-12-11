// Package macroopt is the SQL macro optimizer dev tool (cmd/macroopt): it
// analyzes the fully expanded SQL of every builtin metric and discovers a
// compact macro vocabulary — literal and parameterized — whose invocations
// reconstruct each metric's SQL byte for byte.
//
// Scope (spec §10): the tool discovers and PROVES a better representation.
// It never edits the metric catalog, never touches a user database (the
// corpus renders through store.Open(":memory:") and the production
// expansion pipeline), and never writes anything but its own manifest and
// report. Integrating the proposal is a later, separate task.
//
// Shape: tokenize → discover candidates (literal repeated sequences and
// parameterized anti-unified patterns) → score by net representation
// savings → greedily extract the best candidate → re-discover against the
// modified corpus → stop when nothing clears the bar. Every proposed
// expression is then validated with exact string equality against the
// original expansion through store.ExpandMetricMacros; a single failure
// fails the run.
//
// Reporting: the report leads with both catalogs priced by ONE
// representation accounting (cost.go) — today's shipped macro catalog
// against the proposal — and keeps the fully expanded SQL as a labelled
// reference figure that exact reconstruction makes immutable. Today's
// catalog (statements and definitions) is captured from the production
// pipeline and pinned by a committed baseline
// (testdata/catalog_baseline.json, regenerated deliberately with the
// baseline test's -update flag).
//
// Determinism: identical input and config produce identical output —
// discovery order is fixed (metric name, then token position), candidate
// ties break on a canonical pattern key, provisional ids are assigned in
// extraction order, and the manifest carries no timestamps or durations.
package macroopt

// Config holds the optimizer's tunables (spec §5). Zero values are not
// meaningful; use DefaultConfig. The knobs cover the spec's list: minimum
// occurrence count, minimum candidate length, minimum fixed structure in
// parameterized candidates, maximum parameter count, macro-count penalty
// and minimum net savings — plus the three cost weights that scale the
// scoring model's byte buckets (spec §2: definition, invocation syntax and
// parameter arguments) — and the search bounds that keep the heuristic
// fast (spec §8: bounded heuristics, sensible defaults).
type Config struct {
	// MinOccurrences is the fewest occurrences a fragment needs to be a
	// candidate at all (spec §5: minimum occurrence count).
	MinOccurrences int
	// MinFragmentChars is the shortest literal candidate, in bytes of
	// definition text (spec §5: minimum candidate length).
	MinFragmentChars int
	// MinSeedTokens is the token length the literal search starts from:
	// sequences of at least this many tokens are counted, then extended.
	MinSeedTokens int
	// MaxTokens caps a candidate's token length.
	MaxTokens int
	// MinFixedTokens and MinFixedChars bound a parameterized candidate's
	// fixed (non-parameter) structure (spec §5: minimum fixed structure).
	MinFixedTokens int
	MinFixedChars  int
	// MaxParams is the most parameter slots one macro may have
	// (spec §5: maximum parameter count).
	MaxParams int
	// MaxArgTokens bounds one slot's argument, in tokens (bounded search,
	// spec §3).
	MaxArgTokens int
	// WindowSpan is how many tokens on each side of a seed occurrence the
	// parameterized search considers (bounded search, spec §3).
	WindowSpan int
	// MacroPenalty is a flat byte cost charged once per macro introduced
	// (spec §4: macro-count penalty) — the lever that trades compression
	// for a smaller vocabulary.
	MacroPenalty int
	// MinNetSavings is the smallest net byte saving a candidate must
	// offer before it is extracted (spec §5: minimum net savings).
	MinNetSavings int
	// DefWeight, InvWeight and ArgWeight are integer multipliers over the
	// three byte-cost buckets the scoring model subtracts (spec §2: macro
	// definitions, invocation syntax, parameter arguments). The default 1
	// is exact identity — the plain byte arithmetic — so a run without
	// these flags scores exactly as a run before they existed. Values
	// other than 1 make the net score weighted points rather than bytes.
	DefWeight int
	InvWeight int
	ArgWeight int
	// MaxMacros and MaxIterations bound the greedy loop.
	MaxMacros     int
	MaxIterations int
	// Search bounds (spec §8): caps on the candidate lattice, parameterized
	// seeds and per-seed grouping, so a run stays in seconds.
	MaxCandidates       int
	MaxTotalOccurrences int
	MaxSeeds            int
	MaxSeedOccurrences  int
	MaxGroupsPerSeed    int
	// MaxResiduals bounds the repeated-fragment report (spec §5: visibility
	// into missed opportunities).
	MaxResiduals int
}

// DefaultConfig returns the defaults the tool runs with. They are tuned on
// the real builtin corpus: fragments shorter than ~16 bytes or appearing
// once more than twice rarely pay for a macro, a parameterized pattern must
// keep at least four fixed tokens of real structure, and the penalty plus
// the savings floor together stop the loop before trivial macros appear.
// The three cost weights default to 1 — exact identity with the unweighted
// byte arithmetic.
func DefaultConfig() Config {
	return Config{
		MinOccurrences:      2,
		MinFragmentChars:    16,
		MinSeedTokens:       3,
		MaxTokens:           48,
		MinFixedTokens:      4,
		MinFixedChars:       16,
		MaxParams:           3,
		MaxArgTokens:        6,
		WindowSpan:          6,
		MacroPenalty:        40,
		MinNetSavings:       40,
		DefWeight:           1,
		InvWeight:           1,
		ArgWeight:           1,
		MaxMacros:           200,
		MaxIterations:       100,
		MaxCandidates:       60000,
		MaxTotalOccurrences: 4_000_000,
		MaxSeeds:            2500,
		MaxSeedOccurrences:  300,
		MaxGroupsPerSeed:    40,
		MaxResiduals:        60,
	}
}
