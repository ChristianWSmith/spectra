package metrics

// Plan 9.2, TestRefBindingMatchesPersisted: every builtin dependent
// computed against BOUND upstream rows must produce exactly the rows the
// persisted path produces. Two stores run the same reads over the seeded
// corpus: a TWIN opened before the manual switch (production mode, every
// store op applying as soon as it is enqueued, so a dependent's
// metric('…') reference reads its upstream's persisted rows) and a
// MANUAL-mode store where a just-computed upstream's op stays pending —
// the read gate collects its overlay rows (plan 9.1) and the dependent's
// statement takes the bound json_each arm. Both stores' served rows are
// compared per read; a difference means the binding changed WHICH value
// the reference reads, which it must never do.

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
	"github.com/ChristianWSmith/spectra/internal/store/storetest"
)

// dependentPlan is one builtin dependent this test reads: its name, its
// id in the store it was listed from, and the grain its binds select.
type dependentPlan struct {
	name  string
	id    int64
	shape string // "match" | "round" | "player" | "map" | "library"
}

// builtinDependentPlan lists every ENABLED builtin whose statement reads
// metric('…') — the dependents whose compute owes upstream units — with
// the grain its binds select. A statement the gate refuses is left out
// (it computes nowhere, in either store).
func builtinDependentPlan(t *testing.T, st *store.Store) []dependentPlan {
	t.Helper()
	all, err := st.ListMetrics()
	if err != nil {
		t.Fatalf("ListMetrics: %v", err)
	}
	var out []dependentPlan
	for _, m := range all {
		if m.Origin != "builtin" || !m.Enabled {
			continue
		}
		expr := m.RunExpr
		if expr == "" {
			expr = m.Expr
		}
		g, perr, err := GateSQL(expr, rawExists(st), engineRawBinds)
		if err != nil || perr != nil || len(RefNames(g)) == 0 {
			continue
		}
		used := map[string]bool{}
		for _, b := range g.Binds {
			used[b] = true
		}
		switch {
		case usesLiveBinds(used):
			continue // a live statement is never read through these grains
		case used[rawBindMapName]:
			out = append(out, dependentPlan{name: m.Name, id: m.ID, shape: "map"})
		case used[rawBindSteam]:
			out = append(out, dependentPlan{name: m.Name, id: m.ID, shape: "player"})
		case used[rawBindRound]:
			out = append(out, dependentPlan{name: m.Name, id: m.ID, shape: "round"})
		case used[rawBindMatch]:
			out = append(out, dependentPlan{name: m.Name, id: m.ID, shape: "match"})
		default:
			out = append(out, dependentPlan{name: m.Name, id: m.ID, shape: "library"})
		}
	}
	if len(out) == 0 {
		t.Fatal("no builtin dependent found; the equivalence would prove nothing")
	}
	return out
}

// readKey names one issued read's result slot: the grain, its subject
// (match id, round, steam id or map name) and the metric.
type readKey struct {
	shape   string
	subject string
	metric  string
}

// runDependentReads issues one value read per grain over every dependent
// of that shape and returns the served rows keyed by (read, subject,
// row). The binds counter reports how many computes attached upstream
// overlay rows to their statement (plan 9.1's binding firing).
func runDependentReads(t *testing.T, st *store.Store, plan []dependentPlan, countBinds bool) (map[readKey][]string, int) {
	t.Helper()
	g := InstallReadGate(st)
	bindsFired := 0
	if countBinds {
		inner := g.run
		g.run = func(ctx context.Context, rst *store.Store, id int64, v int, expr string, sc store.RawScope) error {
			if len(refBindsFrom(ctx)) > 0 {
				bindsFired++
			}
			return inner(ctx, rst, id, v, expr, sc)
		}
	}
	byShape := map[string][]int64{}
	ids := map[string]string{}
	for _, d := range plan {
		byShape[d.shape] = append(byShape[d.shape], d.id)
		ids[fmt.Sprintf("%d", d.id)] = d.name
	}
	out := map[readKey][]string{}
	collect := func(shape, subject string, vals []models.MetricValue) {
		for _, v := range vals {
			k := readKey{shape: shape, subject: subject, metric: ids[fmt.Sprintf("%d", v.MetricID)]}
			out[k] = append(out[k], rowString(v))
		}
	}
	// Match grain: every ready match, one read each.
	if len(byShape["match"]) > 0 {
		for _, mid := range readyMatches(t, st) {
			vals, err := st.GetMetricValuesForMatch(mid, byShape["match"])
			if err != nil {
				t.Fatalf("match read %d: %v", mid, err)
			}
			collect("match", fmt.Sprint(mid), vals)
		}
	}
	// Round grain: the first counted round of the first match.
	if len(byShape["round"]) > 0 {
		mid := readyMatches(t, st)[0]
		vals, err := st.GetMetricValuesForRound(mid, 1, byShape["round"])
		if err != nil {
			t.Fatalf("round read: %v", err)
		}
		collect("round", fmt.Sprintf("%d:1", mid), vals)
	}
	// Player grain: two players' career units, plus the whole bucket
	// (which reads the library-shaped units too).
	if len(byShape["player"]) > 0 || len(byShape["library"]) > 0 {
		ids4players := append(append([]int64{}, byShape["player"]...), byShape["library"]...)
		steamIDs := seededHumans(t, st)
		n := 2
		if len(steamIDs) < n {
			n = len(steamIDs)
		}
		for _, steam := range steamIDs[:n] {
			vals, err := st.GetMetricValuesForPlayer(steam, ids4players)
			if err != nil {
				t.Fatalf("player read %s: %v", steam, err)
			}
			collect("player", steam, vals)
		}
		vals, err := st.GetMetricValuesForPlayer("", ids4players)
		if err != nil {
			t.Fatalf("career bucket read: %v", err)
		}
		collect("library", "bucket", vals)
	}
	// Map grain: one official map with ready matches.
	if len(byShape["map"]) > 0 {
		maps, err := st.ReadyMapNames()
		if err != nil || len(maps) == 0 {
			t.Fatalf("ReadyMapNames: %v (%d)", err, len(maps))
		}
		vals, err := st.GetMetricValuesForMap(maps[0], byShape["map"])
		if err != nil {
			t.Fatalf("map read %s: %v", maps[0], err)
		}
		collect("map", maps[0], vals)
	}
	return out, bindsFired
}

// rowString is one served row as a comparable, order-independent token.
// NaN normalizes (every NaN compares equal) and a NULL value keeps its
// own marker, so the comparison sees exactly what each store served.
func rowString(v models.MetricValue) string {
	val := "<null>"
	switch {
	case v.Value == nil:
	case math.IsNaN(*v.Value):
		val = "nan"
	default:
		val = fmt.Sprintf("%.12g", *v.Value)
	}
	return fmt.Sprintf("%s|%s|%s", v.SubjectKey, v.Dim, val)
}

// readyMatches lists the corpus's ready matches in id order.
func readyMatches(t *testing.T, st *store.Store) []int64 {
	t.Helper()
	res, err := st.RunReadOnly(`SELECT id FROM matches WHERE status = 'ready' ORDER BY id`, nil, 16, 5000)
	if err != nil || len(res.Rows) == 0 {
		t.Fatalf("list ready matches: %v (%d rows)", err, len(res.Rows))
	}
	out := make([]int64, 0, len(res.Rows))
	for _, r := range res.Rows {
		out = append(out, r[0].(int64))
	}
	return out
}

// seededHumans lists the corpus's human players in id order.
func seededHumans(t *testing.T, st *store.Store) []string {
	t.Helper()
	res, err := st.RunReadOnly(
		`SELECT DISTINCT p.steam_id FROM players p JOIN matches m ON m.id = p.match_id
		 WHERE m.status = 'ready' AND p.is_bot = 0 ORDER BY p.steam_id`, nil, 16, 5000)
	if err != nil || len(res.Rows) == 0 {
		t.Fatalf("list humans: %v (%d rows)", err, len(res.Rows))
	}
	out := make([]string, 0, len(res.Rows))
	for _, r := range res.Rows {
		out = append(out, r[0].(string))
	}
	return out
}

// flatten renders one store's rows as one comparable string per read,
// sorted inside each read (the bound arm's UNION ALL places a bound
// unit's rows beside the persisted arm's, so the row ORDER a statement
// without its own ORDER BY returns is not part of the contract).
func flatten(rows map[readKey][]string) map[readKey]string {
	out := make(map[readKey]string, len(rows))
	for k, v := range rows {
		s := append([]string{}, v...)
		sort.Strings(s)
		out[k] = strings.Join(s, "\n")
	}
	return out
}

// TestRefBindingMatchesPersisted runs every builtin dependent's reads in
// both stores and requires identical served rows (plan 9.2). It also
// requires that the binding actually fired in the manual store — an
// equivalence over computes that never bound anything would prove
// nothing about the bound arm.
func TestRefBindingMatchesPersisted(t *testing.T) {
	// The twin first: it must open before ManualWriteback arms the
	// switch (Open reads it once, at writer creation).
	twin := seededStore(t)
	twinPlan := builtinDependentPlan(t, twin)
	twinRows, _ := runDependentReads(t, twin, twinPlan, false)

	storetest.ManualWriteback(t)
	manual := seededStore(t)
	manualPlan := builtinDependentPlan(t, manual)
	manualRows, bindsFired := runDependentReads(t, manual, manualPlan, true)

	if bindsFired == 0 {
		t.Fatal("no dependent compute attached upstream overlay rows; the binding never fired")
	}
	a, b := flatten(twinRows), flatten(manualRows)
	// Every read both stores issued must be present in both, with the
	// same rows. A read neither issued (no unit for the grain) is absent
	// from both maps and compares equal by construction.
	var diffs []string
	seen := map[readKey]bool{}
	for k := range a {
		seen[k] = true
		if a[k] != b[k] {
			diffs = append(diffs, fmt.Sprintf("read %+v:\ntwin:   %q\nmanual: %q", k, a[k], b[k]))
		}
	}
	for k := range b {
		if seen[k] {
			continue
		}
		diffs = append(diffs, fmt.Sprintf("read %+v served only by the manual store: %q", k, b[k]))
	}
	if len(diffs) > 0 {
		sort.Strings(diffs)
		t.Errorf("%d of %d reads differ between the bound and persisted paths:", len(diffs), len(seen))
		for _, d := range diffs {
			t.Errorf("----\n%s", d)
		}
	}
	if len(a) == 0 {
		t.Fatal("no reads served rows in either store; the equivalence would prove nothing")
	}
}
