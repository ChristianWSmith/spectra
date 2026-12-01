package store

import (
	"database/sql"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// refRow is one row of a metric() reference read, as a statement sees it.
type refRow struct {
	subject, dim string
	value        sql.NullFloat64
}

// runRef runs MetricRefSQL for a metric with the named binds substituted by
// literal values (the statement's executor does that binding in production)
// and returns its rows as a statement would see them.
func runRef(t *testing.T, s *Store, name string, binds map[string]string, rule int) []refRow {
	t.Helper()
	names := make([]string, 0, len(binds))
	for k := range binds {
		names = append(names, ":"+k)
	}
	q := "SELECT subject_key, dim, value FROM " + MetricRefSQL(name, names, rule)
	for k, v := range binds {
		q = strings.ReplaceAll(q, ":"+k, v)
	}
	rows, err := s.db.Query(q)
	if err != nil {
		t.Fatalf("run reference: %v\n%s", err, q)
	}
	defer rows.Close()
	var out []refRow
	for rows.Next() {
		var r refRow
		if err := rows.Scan(&r.subject, &r.dim, &r.value); err != nil {
			t.Fatalf("scan reference: %v", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("reference rows: %v", err)
	}
	return out
}

// sortedKeys orders rows by subject then dim so two reads that carry no
// shared ORDER BY compare as sets.
func sortedKeys(rows []refRow) []refRow {
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].subject != rows[j].subject {
			return rows[i].subject < rows[j].subject
		}
		return rows[i].dim < rows[j].dim
	})
	return rows
}

// TestMetricReferenceReadEqualsMatchRead pins that the builder's scopeRef
// output (a metric('name') reference under a match bind) carries exactly
// the rows GetMetricValuesForMatch serves: the same fresh values, and the
// stale row the match read hides shows up in the reference only as a NULL
// value, the behind mark the statement sees.
func TestMetricReferenceReadEqualsMatchRead(t *testing.T) {
	s, _ := openFileStore(t)
	t.Cleanup(func() { _ = s.CloseRO() })
	cfg, err := s.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	live := cfg.RuleVersion
	match := seedReadyMatch(t, s, "builder-ref-match")
	m := seedOrderMetric(t, s, "builder_ref_match", "user")

	if err := s.InsertMetricValues(m.ID, m.Version, live, []MetricValueRow{
		{MatchID: match, SubjectKey: "76561198000000001", Value: 1},
		{MatchID: match, SubjectKey: "76561198000000002", Value: 2},
	}); err != nil {
		t.Fatalf("insert fresh: %v", err)
	}
	const staleKey = "76561198000000003"
	if err := s.InsertMetricValues(m.ID, 0, live, []MetricValueRow{
		{MatchID: match, SubjectKey: staleKey, Value: 77},
	}); err != nil {
		t.Fatalf("insert stale: %v", err)
	}

	ui, err := s.GetMetricValuesForMatch(match, []int64{m.ID})
	if err != nil {
		t.Fatalf("GetMetricValuesForMatch: %v", err)
	}
	ref := runRef(t, s, m.Name, map[string]string{"match_id": strconv.FormatInt(match, 10)}, live)

	var refFresh, refStale []refRow
	for _, r := range sortedKeys(ref) {
		if r.value.Valid {
			refFresh = append(refFresh, r)
		} else {
			refStale = append(refStale, r)
		}
	}
	if len(refFresh) != len(ui) {
		t.Fatalf("reference fresh rows = %d, match read rows = %d", len(refFresh), len(ui))
	}
	for i, u := range ui {
		want := fmt.Sprintf("%s|%s|%v", u.SubjectKey, u.Dim, *u.Value)
		got := fmt.Sprintf("%s|%s|%v", refFresh[i].subject, refFresh[i].dim, refFresh[i].value.Float64)
		if got != want {
			t.Errorf("row %d: reference %s, match read %s", i, got, want)
		}
	}
	if len(refStale) != 1 || refStale[0].subject != staleKey {
		t.Errorf("reference stale rows = %+v, want exactly the stale subject %s as NULL", refStale, staleKey)
	}
	for _, u := range ui {
		if u.SubjectKey == staleKey {
			t.Errorf("match read served the stale subject %s", staleKey)
		}
	}
}

// TestMetricReferenceReadEqualsPlayerRead pins the career grain: a
// metric('name') reference under a :steam_id bind carries exactly the
// career rows GetMetricValuesForPlayer serves for that player, and no other
// player's rows. The metric is career-only (its rows are the profile
// rows RawScope{SteamID} writes), so the reference's per-match arm is empty
// here; the match rows of the same player are the series read's, not the
// career read's, and are not part of this comparison.
func TestMetricReferenceReadEqualsPlayerRead(t *testing.T) {
	s, _ := openFileStore(t)
	t.Cleanup(func() { _ = s.CloseRO() })
	cfg, err := s.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	live := cfg.RuleVersion
	m := seedOrderMetric(t, s, "builder_ref_player", "user")

	const a, b = "76561198000000011", "76561198000000012"
	for _, steam := range []string{a, b} {
		if err := s.ReplaceRawMetricValues(m.ID, m.Version, live, RawScope{SteamID: steam}, []RawMetricRow{
			{SubjectKey: steam, Dim: "", Value: ptrFloat(5)},
		}); err != nil {
			t.Fatalf("career write %s: %v", steam, err)
		}
	}

	ui, err := s.GetMetricValuesForPlayer(a, []int64{m.ID})
	if err != nil {
		t.Fatalf("GetMetricValuesForPlayer: %v", err)
	}
	ref := runRef(t, s, m.Name, map[string]string{"steam_id": "'" + a + "'"}, live)
	var refFresh []refRow
	for _, r := range ref {
		if r.value.Valid {
			refFresh = append(refFresh, r)
		}
	}
	if len(ui) != 1 || len(refFresh) != 1 {
		t.Fatalf("player read rows = %d, reference fresh rows = %d, want 1 each", len(ui), len(refFresh))
	}
	if refFresh[0].subject != a || ui[0].SubjectKey != a {
		t.Errorf("subject: reference %s, player read %s, want %s", refFresh[0].subject, ui[0].SubjectKey, a)
	}
	if refFresh[0].value.Float64 != *ui[0].Value {
		t.Errorf("value: reference %v, player read %v", refFresh[0].value.Float64, *ui[0].Value)
	}
}

// TestFreshValueBuilderSpellsFreshnessOnce pins the one-spelling rule: every
// statement the builder emits carries metricValueFreshCond exactly once, so
// no read can add a second freshness test of its own.
func TestFreshValueBuilderSpellsFreshnessOnce(t *testing.T) {
	reads := map[string]freshRead{
		"match":  {scope: scopeMatch, binds: map[string]sqlVal{"match_id": argVal(int64(1))}, rule: argVal(1)},
		"round":  {scope: scopeRound, binds: map[string]sqlVal{"match_id": argVal(int64(1)), "round": argVal(int64(2))}, rule: argVal(1)},
		"player": {scope: scopePlayer, rule: argVal(1)},
		"series": {scope: scopeSeries, binds: map[string]sqlVal{"steam_id": argVal("76561198000000001")}, rule: argVal(1)},
		"ref":    {scope: scopeRef, metricName: "x", binds: map[string]sqlVal{"match_id": namedVal("match_id")}, rule: literalVal("1")},
	}
	for name, r := range reads {
		q, _ := freshValueSQL(r)
		if n := strings.Count(q, "v.metric_version >= m.version"); n != 1 {
			t.Errorf("%s: freshness spelled %d times, want 1:\n%s", name, n, q)
		}
	}
}
