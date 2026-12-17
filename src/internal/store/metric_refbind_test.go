package store

// Plan 9.2's arm-level companion to TestRefBindingMatchesPersisted: the
// BOUND arm must actually serve the pending unit's rows when its guard
// holds at the statement's snapshot, and must fall back to the persisted
// rows when the guard has broken — the two halves of the binding's
// equivalence, pinned with rows that differ between the overlay and
// metric_values so the source of every served row is unambiguous.

import (
	"database/sql"
	"fmt"
	"strconv"
	"testing"
)

// runBoundRef runs MetricRefSQLBound with its JSON parameters bound the
// way the executor binds them in production, and returns the rows a
// statement would see.
func runBoundRef(t *testing.T, s *Store, name string, binds map[string]string, pending []RefBind) []refRow {
	t.Helper()
	names := make([]string, 0, len(binds))
	for k := range binds {
		names = append(names, ":"+k)
	}
	q, args, err := MetricRefSQLBound(name, names, pending, 0)
	if err != nil {
		t.Fatalf("MetricRefSQLBound: %v", err)
	}
	q = "SELECT subject_key, dim, value FROM " + q
	// The statement's own binds are named too; the executor supplies all
	// of them together (ComputeRaw's args).
	full := append([]any{}, args...)
	for k, v := range binds {
		full = append(full, sql.Named(k, v))
	}
	// The executor binds the reserved binds as their scope types — an
	// int64 for :match_id — and SQLite compares an INTEGER column to
	// bound TEXT by class, not value, so the numeric binds must not
	// arrive as strings here either.
	for i, a := range full {
		if na, ok := a.(sql.NamedArg); ok && na.Name == "match_id" {
			n, err := strconv.ParseInt(na.Value.(string), 10, 64)
			if err != nil {
				t.Fatalf("match_id: %v", err)
			}
			full[i] = sql.Named("match_id", n)
		}
	}
	rows, err := s.db.Query(q, full...)
	if err != nil {
		t.Fatalf("run bound reference: %v\n%s", err, q)
	}
	defer rows.Close()
	var out []refRow
	for rows.Next() {
		var r refRow
		if err := rows.Scan(&r.subject, &r.dim, &r.value); err != nil {
			t.Fatalf("scan bound reference: %v", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("bound reference rows: %v", err)
	}
	return sortedKeys(out)
}

// refBindRowText renders rows as comparable tokens.
func refBindRowText(rows []refRow) string {
	parts := make([]string, 0, len(rows))
	for _, r := range rows {
		parts = append(parts, fmt.Sprintf("%s|%s|%v", r.subject, r.dim, r.value.Float64))
	}
	return fmt.Sprint(parts)
}

// TestRefBindArmServesPendingRows: a bound unit whose guard holds serves
// the OVERLAY rows (the pending op's own rows), never the persisted
// ones; the same unit with a moved mark axis serves the persisted rows
// through the fallback — the guard is what decides, at the statement's
// snapshot, and exactly one arm answers.
func TestRefBindArmServesPendingRows(t *testing.T) {
	s, _ := openFileStore(t)
	match := seedReadyMatch(t, s, "refbind-serve")
	m := seedOrderMetric(t, s, "refbind_serve", "user")

	const persistedSubject = "76561198000000001"
	if err := s.InsertMetricValues(m.ID, m.Version, []MetricValueRow{
		{MatchID: match, SubjectKey: persistedSubject, Value: 1},
	}); err != nil {
		t.Fatalf("insert persisted: %v", err)
	}
	scope := RawScope{MatchID: match}
	stamp, err := s.StampUnit(m.ID, scope)
	if err != nil {
		t.Fatalf("StampUnit: %v", err)
	}
	pendingV := 9.0
	pending := []RawMetricRow{
		{SubjectKey: persistedSubject, Value: &pendingV},
		{SubjectKey: "76561198000000009", Value: &pendingV},
	}
	seedEntry := func(stamp UnitStamp) {
		s.overlay.mu.Lock()
		defer s.overlay.mu.Unlock()
		s.overlay.putLocked(unitKeyString(m.ID, scope), overlayEntry{
			seq: 1, metricID: m.ID, scope: scope, version: m.Version,
			stamp: stamp, rows: pending,
		})
	}
	binds := map[string]string{"match_id": strconv.FormatInt(match, 10)}

	// Guard holds (the stamp IS the unit's current state): the bound arm
	// serves the overlay rows — the persisted row of the same subject
	// would read 1, the pending row 9.
	seedEntry(stamp)
	b, ok := s.RefBindFor(m.ID, scope, m.Touched)
	if !ok {
		t.Fatal("RefBindFor missed the seeded entry")
	}
	got := refBindRowText(runBoundRef(t, s, m.Name, binds, []RefBind{b}))
	want := refBindRowText(sortedKeys([]refRow{
		{subject: persistedSubject, value: sql.NullFloat64{Float64: 9, Valid: true}},
		{subject: "76561198000000009", value: sql.NullFloat64{Float64: 9, Valid: true}},
	}))
	if got != want {
		t.Errorf("guard held: bound arm served %s, want the overlay rows %s", got, want)
	}
	if unbound := refBindRowText(sortedKeys(runRef(t, s, m.Name, binds))); unbound == got {
		t.Errorf("the bound arm served the persisted rows (%s); it never exercised the bind", got)
	}

	// Guard broken (the mark axis moved since the stamp): the unit falls
	// back to the persisted arm — exactly what the fence path read.
	moved := stamp
	moved.MarkSeq = stamp.MarkSeq + 1
	seedEntry(moved)
	b, ok = s.RefBindFor(m.ID, scope, m.Touched)
	if !ok {
		t.Fatal("RefBindFor missed the seeded entry")
	}
	got = refBindRowText(runBoundRef(t, s, m.Name, binds, []RefBind{b}))
	want = refBindRowText(sortedKeys(runRef(t, s, m.Name, binds)))
	if got != want {
		t.Errorf("guard broken: bound read served %s, want the persisted %s", got, want)
	}
}
