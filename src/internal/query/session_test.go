package query_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/metrics"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/query"
	"github.com/ChristianWSmith/spectra/internal/store"
	"github.com/ChristianWSmith/spectra/internal/store/storetest"
)

// seededStore opens a file store with the synthetic corpus (metrics.
// LoadSeed — the shared seed loader, exercised here exactly as the SQL
// console would meet a real library).
func seededStore(t *testing.T) *store.Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), "console.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() {
		_ = st.CloseRO()
		_ = st.Close()
	})
	// synchronous(NORMAL): skips the per-commit fsync but still writes the
	// WAL, so SIGKILL stays recoverable (the next open replays it); only
	// power loss loses the last commits, and no test survives that.
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)&_pragma=synchronous(NORMAL)")
	if err != nil {
		t.Fatalf("open seed conn: %v", err)
	}
	if err := metrics.LoadSeed(db); err != nil {
		t.Fatalf("LoadSeed: %v", err)
	}
	_ = db.Close()
	return st
}

// runRecorded is the console's run-then-record loop: Run, then RecordHistory
// with the run's own figures (the frontend makes the same two calls). Run
// itself writes no history, so the history assertions below go through here.
func runRecorded(s *query.Session, sqlText string) models.QueryResult {
	res := s.Run(context.Background(), sqlText)
	s.RecordHistory(sqlText, res.MS, res.RowCount, res.Err == "")
	return res
}

// TestSessionRunWritesNoHistory: a read has no history side effect — Run
// returns the result and leaves query_history untouched until the caller
// records the run.
func TestSessionRunWritesNoHistory(t *testing.T) {
	st := seededStore(t)
	s := query.New(st)
	if res := s.Run(context.Background(), `SELECT 1`); res.Err != "" {
		t.Fatalf("run error: %s", res.Err)
	}
	if res := s.Run(context.Background(), `SELECT * FROM no_such_table`); res.Err == "" {
		t.Fatal("unknown table ran; want an error result")
	}
	if hist, err := st.ListQueryHistory(0); err != nil || len(hist) != 0 {
		t.Fatalf("history after bare Run = %d (err %v), want 0", len(hist), err)
	}
	s.RecordHistory(`SELECT 1`, 1, 1, true)
	if hist, err := st.ListQueryHistory(0); err != nil || len(hist) != 1 || !hist[0].OK {
		t.Fatalf("history after RecordHistory = %+v (err %v), want one ok entry", hist, err)
	}
}

// TestSessionRunCancelInterruptsTheStatement: Run takes the CALLER'S
// context — cancelling it stops the recursive-CTE bomb (the console's
// escape hatch for a runaway statement), and the result carries the
// canceled failure in Err, never the timeout wording: this path sets no
// deadline of its own.
func TestSessionRunCancelInterruptsTheStatement(t *testing.T) {
	st := seededStore(t)
	s := query.New(st)
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(200 * time.Millisecond)
		cancel()
	}()
	start := time.Now()
	res := s.Run(ctx, `WITH RECURSIVE c(x) AS (VALUES(1) UNION ALL SELECT x+1 FROM c) SELECT COUNT(*) FROM c`)
	el := time.Since(start)
	if !strings.Contains(res.Err, "canceled") {
		t.Fatalf("run error = %q, want the canceled wording", res.Err)
	}
	if strings.Contains(res.Err, "timeout") {
		t.Errorf("run error = %q, a cancel must never wear the timeout wording", res.Err)
	}
	if el > 10*time.Second {
		t.Errorf("interrupt took %s, want the statement stopped promptly", el.Round(time.Millisecond))
	}
	t.Logf("recursive-CTE bomb canceled after %s", el.Round(time.Millisecond))
}

func TestSessionRunHappyPath(t *testing.T) {
	st := seededStore(t)
	s := query.New(st)

	res := runRecorded(s, `SELECT kind, COUNT(*) AS n FROM events GROUP BY kind ORDER BY kind`)
	if res.Err != "" {
		t.Fatalf("run error: %s", res.Err)
	}
	if len(res.Columns) != 2 || res.Columns[0] != "kind" {
		t.Errorf("columns = %v", res.Columns)
	}
	if res.RowCount != 3 { // damage | blind | kill
		t.Errorf("rowCount = %d, want 3", res.RowCount)
	}
	if res.MS <= 0 {
		t.Logf("MS = %d (fast host — 0 is legal)", res.MS)
	}
	if res.Truncated {
		t.Errorf("truncated on 3 rows")
	}

	// History recorded the successful run.
	hist, err := st.ListQueryHistory(10)
	if err != nil || len(hist) != 1 {
		t.Fatalf("history = %d (err %v), want 1", len(hist), err)
	}
	if !hist[0].OK || hist[0].Rows != 3 || !strings.Contains(hist[0].SQL, "GROUP BY kind") {
		t.Errorf("history entry = %+v", hist[0])
	}
}

// TestSessionRejectsMultiStatement: `SELECT 1; DROP TABLE matches` must be
// rejected BEFORE execution — the table survives and history logs ok=false.
// TestSessionRefusesMetricStoredTables: the console refuses a statement
// naming any stored-value table, with the component gate's replacement
// clause, and records the refusal in history (ok=false).
func TestSessionRefusesMetricStoredTables(t *testing.T) {
	st := seededStore(t)
	s := query.New(st)
	for _, table := range []string{"metric_values", "metric_runs", "metric_deps", "metric_mark_seq"} {
		for _, q := range []string{
			`SELECT COUNT(*) FROM ` + table,
			`SELECT * FROM "` + table + `"`,
			`WITH x AS (SELECT * FROM ` + table + `) SELECT COUNT(*) FROM x`,
		} {
			res := runRecorded(s, q)
			if res.Err == "" {
				t.Errorf("Run(%q) ran; want a refusal", q)
				continue
			}
			if !strings.Contains(res.Err, "the console cannot read stored metric values directly") ||
				!strings.Contains(res.Err, "use metric(...)") {
				t.Errorf("Run(%q) err = %q, want the console refusal pointing to metric(...)", q, res.Err)
			}
		}
	}
	hist, err := st.ListQueryHistory(20)
	if err != nil {
		t.Fatalf("ListQueryHistory: %v", err)
	}
	for _, h := range hist {
		if h.OK {
			t.Errorf("refused statement recorded ok=true: %q", h.SQL)
		}
	}
}

// TestSessionMetricRefRunsThroughGate: a console statement reading a builtin
// through metric('name') runs (the read gate computes the named metric on
// demand), names no stored table in its own text, and an unknown name is
// refused with the metric's own wording.
func TestSessionMetricRefRunsThroughGate(t *testing.T) {
	st := seededStore(t)
	seedReadyHumanMatch(t, st)
	metrics.InstallReadGate(st)
	s := query.New(st)

	q := `SELECT subject_key, value FROM metric('career_kd')`
	if err := store.ValidateConsoleReadSQL(q); err != nil {
		t.Fatalf("ValidateConsoleReadSQL(%q) refused a metric reference: %v", q, err)
	}
	res := runRecorded(s, q)
	if res.Err != "" {
		t.Fatalf("Run(%q) err: %s", q, res.Err)
	}
	if res.RowCount == 0 {
		t.Fatalf("Run(%q) returned no rows; want the builtin's career values", q)
	}

	bad := runRecorded(s, `SELECT value FROM metric('no_such_metric_here')`)
	if !strings.Contains(bad.Err, "no metric named") {
		t.Errorf("unknown metric err = %q, want \"no metric named ...\"", bad.Err)
	}
}

// TestSessionFactsQueryStillRuns: a facts read and a metric catalogue read
// run through the console gate.
func TestSessionFactsQueryStillRuns(t *testing.T) {
	st := seededStore(t)
	s := query.New(st)
	for _, q := range []string{
		`SELECT COUNT(*) AS n FROM events`,
		`SELECT name FROM metrics`,
	} {
		if res := runRecorded(s, q); res.Err != "" {
			t.Errorf("Run(%q) refused: %s", q, res.Err)
		}
	}
}

func TestSessionRejectsMultiStatement(t *testing.T) {
	st := seededStore(t)
	s := query.New(st)

	res := runRecorded(s, `SELECT 1; DROP TABLE matches`)
	if res.Err == "" {
		t.Fatal("multi-statement input accepted, want rejection")
	}
	if !strings.Contains(res.Err, "single statement") {
		t.Errorf("err = %q, want single-statement message", res.Err)
	}
	// Table intact (the DROP never ran).
	if res := mustScalar(t, st, `SELECT COUNT(*) FROM matches`); res != int64(3) {
		t.Fatalf("matches rows = %v after rejected run, want 3", res)
	}
	// Failure recorded.
	hist, _ := st.ListQueryHistory(10)
	if len(hist) != 1 || hist[0].OK {
		t.Fatalf("history = %+v, want one failed entry", hist)
	}
}

// TestSessionRejectsWrites: write verbs fail with an error result (grid
// shows Err), data untouched, history ok=false.
func TestSessionRejectsWrites(t *testing.T) {
	st := seededStore(t)
	s := query.New(st)
	for _, q := range []string{
		"INSERT INTO matches (path, sha256) VALUES ('x','y')",
		"DELETE FROM events",
		"DROP TABLE rounds",
		"UPDATE players SET name = 'pwned'",
		"ATTACH DATABASE 'evil.db' AS evil",
	} {
		res := runRecorded(s, q)
		if res.Err == "" {
			t.Errorf("Run(%q) accepted, want rejection", q)
		}
	}
	if n := mustScalar(t, st, `SELECT COUNT(*) FROM matches`); n != int64(3) {
		t.Errorf("matches rows = %v, want 3", n)
	}
	if n := mustScalar(t, st, `SELECT COUNT(*) FROM events`); n != int64(1944) {
		t.Errorf("events rows = %v, want 1944", n)
	}
	hist, _ := st.ListQueryHistory(0)
	if len(hist) != 5 {
		t.Errorf("history = %d entries, want 5 (all failures)", len(hist))
	}
	for _, h := range hist {
		if h.OK {
			t.Errorf("failure recorded as ok: %+v", h)
		}
	}
}

// TestSessionRejectsParameterizedStatements: the console supplies no
// values, so a statement carrying parameters (the shape of a metric's
// compiled SQL pasted in) is refused with the clear message instead of
// the driver's raw "missing argument with index 1" — history records the
// failure, a `?` inside a string is still just text, and a plain
// statement runs.
func TestSessionRejectsParameterizedStatements(t *testing.T) {
	st := seededStore(t)
	s := query.New(st)

	const want = "this statement has parameters — replace them with values"
	res := runRecorded(s, `SELECT id FROM matches WHERE id = ?`)
	if res.Err != want {
		t.Errorf("err = %q, want %q", res.Err, want)
	}
	if res.RowCount != 0 || len(res.Columns) != 0 {
		t.Errorf("rows = %d cols = %v, want an empty result", res.RowCount, res.Columns)
	}
	hist, err := st.ListQueryHistory(10)
	if err != nil || len(hist) != 1 || hist[0].OK {
		t.Fatalf("history = %+v (err %v), want one failed entry", hist, err)
	}

	// A '?' inside a string literal is text, not a marker — it runs.
	res = runRecorded(s, `SELECT '?' AS s`)
	if res.Err != "" {
		t.Errorf("quoted '?' rejected: %s", res.Err)
	}
	// A plain statement still runs (and records its success).
	res = runRecorded(s, `SELECT kind FROM events GROUP BY kind ORDER BY kind`)
	if res.Err != "" {
		t.Fatalf("plain run error: %s", res.Err)
	}
	if res.RowCount != 3 {
		t.Errorf("rowCount = %d, want 3", res.RowCount)
	}
	hist, err = st.ListQueryHistory(10)
	if err != nil || len(hist) != 3 || !hist[0].OK || !hist[1].OK || hist[2].OK {
		t.Fatalf("history = %+v (err %v), want newest-first: success, success, failure", hist, err)
	}
}

// TestSessionSchema: notes on known tables/columns, "" fallbacks.
// TestSessionSchemaHidesMetricStoredTables: the console's listing omits the
// the stored-value tables (metric values, runs, dependencies, the mark
// axis); facts and the metric catalogue stay listed.
func TestSessionSchemaHidesMetricStoredTables(t *testing.T) {
	st := seededStore(t)
	tables, err := query.New(st).Schema()
	if err != nil {
		t.Fatalf("Schema: %v", err)
	}
	seen := map[string]bool{}
	for _, tb := range tables {
		seen[tb.Name] = true
	}
	for _, hidden := range []string{"metric_values", "metric_runs", "metric_deps", "metric_mark_seq"} {
		if seen[hidden] {
			t.Errorf("console schema lists %s; want it hidden", hidden)
		}
	}
	for _, shown := range []string{"events", "metrics"} {
		if !seen[shown] {
			t.Errorf("console schema lost %s", shown)
		}
	}
}

func TestSessionSchema(t *testing.T) {
	st := seededStore(t)
	tables, err := query.New(st).Schema()
	if err != nil {
		t.Fatalf("Schema: %v", err)
	}
	byName := map[string]models.SchemaTableRow{}
	for _, tb := range tables {
		byName[tb.Name] = tb
	}
	matches, ok := byName["matches"]
	if !ok || matches.Note == "" {
		t.Fatalf("matches note = %q, want provenance string", matches.Note)
	}
	events := byName["events"]
	if events.Note == "" {
		t.Error("events note empty")
	}
	var kindNote, pathNote string
	for _, c := range events.Columns {
		if c.Name == "kind" {
			kindNote = c.Note
		}
	}
	for _, c := range matches.Columns {
		if c.Name == "path" {
			pathNote = c.Note
		}
	}
	if kindNote == "" {
		t.Error("events.kind column note empty")
	}
	if pathNote != "" {
		t.Errorf("unnoted column note = %q, want \"\" (contract)", pathNote)
	}
	if byName["metrics"].Note == "" {
		t.Error("metrics table note empty")
	}
}

// TestConsoleTypicalQuery measures console latency on the seed
// (target ms-level for typical queries).
//
// Statistic: the MINIMUM of three repetitions per query, against the
// same < 1 s threshold a single wall-clock sample used to carry.
// Measured, not guessed:
//
//   - quiet box: every query lands at 45–113 ms across three
//     consecutive runs. Measured warm-up effect: the first repetition
//     of a query is mildly and inconsistently slower when it shows at
//     all (+7–46 ms across three runs, ties elsewhere) and never near
//     the threshold — the minimum discards it naturally, so no separate
//     discarded warm-up sample is needed;
//   - full-suite load: `make test-full` runs the store and metrics
//     packages in parallel and saturates the box; the same test then
//     logged 697 ms (passing) and 1.49–1.96 s (failing) for these very
//     queries — one sample measured CPU share and writer scheduling
//     (contention), not the query.
//
// Min-of-3 keeps the guard honest: a query that is genuinely slower
// than 1 s on a quiet machine is slower than 1 s on EVERY repetition,
// so its minimum is still ≥ 1 s and the test still fails. Only the
// contention noise — which does not repeat across all three samples —
// falls out. The log line prints every sample with the winning one
// marked, so a future failure shows the spread it judged on.
func TestConsoleTypicalQuery(t *testing.T) {
	st := seededStore(t)
	s := query.New(st)
	queries := []string{
		"SELECT kind, COUNT(*) FROM events GROUP BY kind",
		"SELECT p.name, SUM(es.entry_kills) AS k FROM player_streaks es JOIN players p ON p.match_id = es.match_id AND p.steam_id = es.steam_id GROUP BY es.steam_id ORDER BY k DESC",
		"SELECT round, COUNT(*) FROM kill_tags WHERE kind = 'opening' GROUP BY round ORDER BY round",
	}
	const reps = 3
	for _, q := range queries {
		var best time.Duration
		var bestRows int
		bestRep := -1
		samples := make([]string, reps)
		for i := 0; i < reps; i++ {
			start := time.Now()
			res := runRecorded(s, q)
			el := time.Since(start)
			if res.Err != "" {
				t.Fatalf("query %q (rep %d): %s", q, i+1, res.Err)
			}
			samples[i] = el.Round(time.Millisecond).String()
			if bestRep < 0 || el < best {
				best, bestRep, bestRows = el, i, res.RowCount
			}
		}
		samples[bestRep] += "*" // the sample the assertion judges on
		t.Logf("console query rows=%-4d %s :: %s (best of %d reps: %s)",
			bestRows, best.Round(time.Millisecond), q, reps, strings.Join(samples, " "))
		if best >= time.Second {
			t.Errorf("typical query took %s at best of %d reps (%s), want ms-level (< 1s)",
				best.Round(time.Millisecond), reps, strings.Join(samples, " "))
		}
	}
}

// TestSavedQueriesAndHistoryServiceFlow exercises the store CRUD the
// QueryService body wraps (kept here so the console package documents the
// full loop: run → history → save).
func TestSavedQueriesAndHistoryServiceFlow(t *testing.T) {
	st := seededStore(t)
	s := query.New(st)

	runRecorded(s, `SELECT 1`)
	runRecorded(s, `SELECT * FROM no_such_table`) // failed → history ok=false
	hist, err := st.ListQueryHistory(0)
	if err != nil || len(hist) != 2 {
		t.Fatalf("history = %d (err %v), want 2", len(hist), err)
	}
	if hist[0].OK || !hist[1].OK {
		t.Errorf("history ok flags = %v,%v want false,true", hist[0].OK, hist[1].OK)
	}

	q, err := st.SaveQuery("kinds", "SELECT kind, COUNT(*) FROM events GROUP BY kind", "events grouped by kind")
	if err != nil {
		t.Fatalf("SaveQuery: %v", err)
	}
	if q.Description != "events grouped by kind" {
		t.Errorf("saved description = %q, want the stored one", q.Description)
	}
	if _, err := st.SaveQuery("kinds", "SELECT 1", "dup"); err == nil {
		t.Error("duplicate saved name accepted")
	}
	page, err := st.ListSavedQueriesPage("", "", 0)
	if err != nil || len(page.Rows) != 1 || page.Rows[0].ID != q.ID {
		t.Fatalf("list = %+v (err %v)", page.Rows, err)
	}
	list := page.Rows
	if list[0].Description != "events grouped by kind" {
		t.Errorf("listed description = %q, want the stored one", list[0].Description)
	}
	if err := st.ClearHistory(); err != nil {
		t.Fatalf("ClearHistory: %v", err)
	}
	if hist, _ := st.ListQueryHistory(0); len(hist) != 0 {
		t.Fatalf("history after clear = %d", len(hist))
	}
}

// mustScalar runs a scalar SELECT through the read-only session.
func mustScalar(t *testing.T, st *store.Store, q string) any {
	t.Helper()
	res, err := st.RunReadOnly(q, nil, 1, 5000)
	if err != nil {
		t.Fatalf("scalar %q: %v", q, err)
	}
	if len(res.Rows) != 1 || len(res.Rows[0]) != 1 {
		t.Fatalf("scalar %q returned %v", q, res.Rows)
	}
	return res.Rows[0][0]
}

// seedReadyHumanMatch stores one READY, analyzed match with one human player.
// A career metric's console read computes one unit per ready human player, and
// a unit whose touched analysis is pending reads nothing.
func seedReadyHumanMatch(t *testing.T, st *store.Store) {
	t.Helper()
	em := &models.ExtractedMatch{
		Match: models.Match{
			Map: "de_test", TickRate: 64, DurationTicks: 1000, Frames: 100,
			PlaybackTimeS: 15.625, RealRounds: 1, ExtractedAt: time.Now(), ParseMS: 1,
			Path: "/d/console-metric.dem", SHA256: "sha-console-metric", Size: 1,
			ScoreCT: 1, ScoreT: 0, ParserVersion: "v6",
		},
		Players: []models.Player{
			{SteamID: "76561198000000099", Name: "alice", Side: "ct", FinalStatePresent: true},
		},
		PlayerStats: []models.PlayerStats{
			{SteamID: "76561198000000099", Side: "ct", Name: "alice"},
		},
		Rounds: []models.Round{{Number: 1, Winner: "ct", StartTick: 0, EndTick: 1000}},
		RoundSides: []models.RoundPlayerSide{
			{Round: 1, SteamID: "76561198000000099", Side: "ct"},
		},
	}
	id, err := st.CreateMatchRow(em.Match.Path, em.Match.SHA256, 1)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	if err := st.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	if err := st.SetMatchStatus(id, models.StatusReady, ""); err != nil {
		t.Fatalf("SetMatchStatus(ready): %v", err)
	}
	// The analyze stage stamps the match; an unstamped match is pending, and
	// the console read of a career metric waits on pending units (no rows).
	storetest.StampAnalyzed(t, st, id)
}
