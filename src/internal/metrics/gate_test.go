package metrics

import (
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/store"
)

func lookupOf(names ...string) RefLookup {
	set := map[string]bool{}
	for _, n := range names {
		set[n] = true
	}
	return func(name string) (bool, error) { return set[name], nil }
}

// TestGateSQLRefusals pins the gate's refusal per rule over author SQL.
func TestGateSQLRefusals(t *testing.T) {
	cases := []struct{ name, q, want string }{
		{"multi-statement", "SELECT 1 FROM players; SELECT 1 FROM players", "single statement"},
		{"write verb", "UPDATE players SET name = ''", "update statements are not allowed"},
		{"create view", "CREATE VIEW v AS SELECT * FROM players", "create statements are not allowed"},
		{"ddl drop", "DROP TABLE players", "drop statements are not allowed"},
		{"table not on the allowlist", "SELECT * FROM players JOIN jobs ON 1", `metrics can't read "jobs"`},
		{"raw payload table", "SELECT * FROM saved_queries", `metrics can't read "saved_queries"`},
		{"sqlite table", "SELECT * FROM sqlite_master", `metrics can't read "sqlite_master"`},
		{"metric() to a missing metric", "SELECT * FROM metric('match_kills') k, metric('nope') n", `unknown metric reference "nope"`},
		{"positional bind", "SELECT * FROM players WHERE steam_id = ?", "bind ? isn't available"},
		{"unreserved named bind", "SELECT * FROM players WHERE steam_id = :who", "bind :who isn't available"},
		{"reserved bind not supplied", "SELECT * FROM players WHERE steam_id = :steam_id", "bind :steam_id isn't supplied"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, perr, err := GateSQL(c.q, lookupOf("match_kills"), nil)
			if err != nil {
				t.Fatal(err)
			}
			if perr == nil || !strings.Contains(perr.Message, c.want) {
				t.Fatalf("%q: got %v, want refusal %q", c.q, perr, c.want)
			}
		})
	}
	// The missing-reference refusal points at the quoted name.
	q := "SELECT * FROM metric('nope')"
	_, perr, _ := GateSQL(q, lookupOf(), nil)
	if perr == nil || perr.Pos != strings.Index(q, "'nope'") {
		t.Fatalf("missing-ref position: %+v", perr)
	}
}

// TestGateSQLAccepts pins the accepted shape: touched tables, refs, and the
// reserved binds the engine supplies.
func TestGateSQLAccepts(t *testing.T) {
	q := "WITH k AS (SELECT steam_id, kills FROM player_stats WHERE match_id = :match_id) SELECT k.steam_id, k.kills / m.value FROM k, metric('match_rounds_played') m, players p WHERE p.steam_id = k.steam_id"
	g, perr, err := GateSQL(q, lookupOf("match_rounds_played"), map[string]bool{":match_id": true})
	if err != nil || perr != nil {
		t.Fatalf("refused: %v %v", perr, err)
	}
	// A metric() reference adds metric_values to the touched set (freshness
	// only: the rewrite reads the stored values; the author still cannot).
	if !reflect.DeepEqual(g.Touched, []string{"metric_values", "player_stats", "players"}) {
		t.Fatalf("touched = %v", g.Touched)
	}
	if len(g.Refs) != 1 || g.Refs[0].Name != "match_rounds_played" {
		t.Fatalf("refs = %+v", g.Refs)
	}
	boom := errors.New("catalog down")
	if _, _, err := GateSQL("SELECT * FROM metric('x')", func(string) (bool, error) { return false, boom }, nil); !errors.Is(err, boom) {
		t.Fatalf("lookup failure not surfaced: %v", err)
	}
}

// liveBuiltinBind matches a live-scope bind in a builtin statement (the same
// pattern as the integration preview test). Such a builtin needs its binds
// supplied at run time, so the save gate cannot run it bare; it is read through
// ReadLiveMetricRows and covered by the metrics equality tests.
var liveBuiltinBind = regexp.MustCompile(`:(window|map|side|baseline)\b`)

// TestEveryBuiltinPassesTheGate: every builtin in the catalog validates
// against CheckRawSave — THE save gate (a user save, the Builder's live check
// and preview all run it), so a statement the gate would refuse to an author
// is never shipped as a builtin. The catalog is enumerated from the store
// (origin = builtin), never a hardcoded list, so a newly seeded metric is
// covered without touching this file: the exact builtin count is pinned by
// store's TestBuiltinsDeriveTouchedAtOpen, and the floor below only keeps this
// sweep from running vacuously. Every refusal is collected and reported with
// the gate's own message — one failing builtin must not hide the rest.
//
// The partition is by criterion, not by exception: a stored-scope builtin must
// PASS and carry a derived touched set; a live-scope builtin (one binding
// :window/:map/:side/:baseline) is refused by the save gate by design — a
// stored row is not keyed by them (raw.go's allRawBinds) — and is asserted
// REFUSED here, so a live-bound statement cannot slip into the stored catalog
// unnoticed. The gate that accepts those statements is the engine's
// (engineRawBinds), and the whole catalog's touched-set agreement with the
// gate-derived set is pinned by TestStoredTouchedMatchesTheGateDerivedSet.
func TestEveryBuiltinPassesTheGate(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ms, err := st.ListMetrics()
	if err != nil {
		t.Fatal(err)
	}
	// The exact count is pinned by store.TestBuiltinsDeriveTouchedAtOpen; this
	// is only the anti-vacuity floor. 2026-12-14: the deadscan dead-metric pass
	// retired 107 unread seeds and the display-root follow-up 21 more (the team_*
	// family nothing shipped read), so the catalog is 335 (2026-12-14: round_counted_kills,
	// the round-grain credited kill count, joins the round-grain seeds; the duplicate
	// match_unused_utility_value retired — byte-identical to match_unused_utility_total) and the floor follows it.
	const floor = 330
	builtins, liveScope := 0, 0
	var refused []string
	var liveNames []string
	for _, m := range ms {
		if m.Origin != "builtin" {
			continue
		}
		builtins++
		g, perr, err := CheckRawSave(st, m.Expr)
		if err != nil {
			t.Fatalf("%s: gate lookup failed: %v", m.Name, err)
		}
		isLive := liveBuiltinBind.MatchString(m.RunExpr)
		switch {
		case isLive:
			liveScope++
			liveNames = append(liveNames, m.Name)
			switch {
			case perr == nil:
				t.Errorf("%s: live-scope builtin accepted by the save gate (a stored row cannot be keyed by a live bind)", m.Name)
			case !strings.Contains(perr.Message, "isn't supplied by this metric's run"):
				// Refused for some OTHER reason: the partition's stated ground
				// does not explain it, so it is a finding, not a design refusal.
				t.Errorf("%s: live-scope builtin refused for another reason: %s", m.Name, perr.Message)
			}
			// The two-sided partition: the engine gate (engineRawBinds) is the
			// one that owns a live statement, so every live builtin must pass
			// it — a live builtin refused by both gates is broken, not scoped.
			if _, eperr, eerr := GateSQL(m.RunExpr, rawExists(st), engineRawBinds); eerr != nil {
				t.Fatalf("%s: engine gate lookup failed: %v", m.Name, eerr)
			} else if eperr != nil {
				t.Errorf("%s: live-scope builtin refused by the engine gate too: %s", m.Name, eperr.Message)
			}
		case perr != nil:
			refused = append(refused, fmt.Sprintf("%s: %s", m.Name, perr.Message))
		case len(g.Touched) == 0:
			t.Errorf("%s: touched set not derived", m.Name)
		}
	}
	if builtins < floor {
		t.Fatalf("builtins enumerated = %d, want at least %d (the sweep must not run vacuously)", builtins, floor)
	}
	for _, r := range refused {
		t.Errorf("builtin refused by CheckRawSave: %s", r)
	}
	t.Logf("%d builtins gated: %d stored-scope accepted, %d live-scope refused by the save gate by design",
		builtins, builtins-liveScope-len(refused), liveScope)
	t.Logf("live-scope builtins (refused by CheckRawSave): %s", strings.Join(liveNames, ", "))
}

// TestGateRefusesNonSelect: a statement that is not one SELECT or WITH is
// refused at the gate with the clear message, never parsed as anything else.
func TestGateRefusesNonSelect(t *testing.T) {
	for _, q := range []string{
		"from events: count()",
		"DELETE FROM players",
		"PRAGMA table_info(players)",
	} {
		_, perr, err := GateSQL(q, lookupOf(), nil)
		if err != nil {
			t.Fatalf("%q: %v", q, err)
		}
		if perr == nil {
			t.Errorf("%q: accepted, want refused", q)
		}
	}
	_, perr, _ := GateSQL("from events: count()", lookupOf(), nil)
	if perr == nil || !strings.Contains(perr.Message, "SELECT or WITH") {
		t.Errorf("sugar text refusal = %+v, want the SELECT or WITH message", perr)
	}
}
