package store

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// careerFixtureRow is one player's row of a career fixture match.
type careerFixtureRow struct {
	steam string
	side  string
	won   int
	name  string
}

// careerFixtureMatch saves one READY match with the given patch, extraction
// day (2026-11-day) and roster. Scores are CT 13 – T 7, so CT wins and T
// loses; player_stats.won is the stored flag the streak folds.
func careerFixtureMatch(t *testing.T, s *Store, sha string, patch, day int, rows []careerFixtureRow) int64 {
	t.Helper()
	id, err := s.CreateMatchRow("/d/"+sha+".dem", sha, 5)
	if err != nil {
		t.Fatalf("CreateMatchRow(%s): %v", sha, err)
	}
	// CreateMatchRow admits its row through the writer; the child rows need
	// it applied first. fenceRaw waits without flushing the career rollup.
	if err := s.fenceRaw(context.Background(), "matches"); err != nil {
		t.Fatalf("fence(%s): %v", sha, err)
	}
	at := time.Date(2026, 11, day, 12, 0, 0, 0, time.UTC)
	if _, err := s.db.Exec(
		`UPDATE matches SET status = 'ready', patch_version = ?, score_ct = 13, score_t = 7,
			extracted_at = ?, imported_at = ? WHERE id = ?`,
		patch, at, at, id,
	); err != nil {
		t.Fatalf("match header(%s): %v", sha, err)
	}
	for _, r := range rows {
		if _, err := s.db.Exec(`INSERT INTO players (match_id, steam_id, name) VALUES (?, ?, ?)`,
			id, r.steam, r.name); err != nil {
			t.Fatalf("players(%s): %v", sha, err)
		}
		if _, err := s.db.Exec(`INSERT INTO player_stats (match_id, steam_id, side, won) VALUES (?, ?, ?, ?)`,
			id, r.steam, r.side, r.won); err != nil {
			t.Fatalf("player_stats(%s): %v", sha, err)
		}
	}
	return id
}

// careerFixtureLibrary builds the shared library. Player 300's ready matches
// in extraction order are m1 (patch 2, won), m2 (patch 1, lost), m3 (patch 1,
// won), m4 (patch 1, won); patch order and extraction order disagree, so a
// patch-ordering mistake in the streak changes 300's value. 500 and 600 share
// m5 (500's only match); 600 also plays m6; 700 plays m7 alone. Names change
// across matches, so the latest-name rule is exercised too.
func careerFixtureLibrary(t *testing.T, s *Store) map[string]int64 {
	t.Helper()
	ids := map[string]int64{}
	ids["m1"] = careerFixtureMatch(t, s, "cs-m1", 2, 1, []careerFixtureRow{
		{"300", "ct", 1, "p300-a"}, {"100", "ct", 1, "alpha"}, {"200", "t", 0, "beta"}})
	ids["m2"] = careerFixtureMatch(t, s, "cs-m2", 1, 2, []careerFixtureRow{
		{"300", "t", 0, "p300-b"}, {"100", "ct", 0, "alpha"}, {"200", "t", 1, "beta"}})
	ids["m3"] = careerFixtureMatch(t, s, "cs-m3", 1, 3, []careerFixtureRow{
		{"300", "ct", 1, "p300-c"}, {"200", "t", 0, "beta"}, {"400", "ct", 1, "delta"}})
	ids["m4"] = careerFixtureMatch(t, s, "cs-m4", 1, 4, []careerFixtureRow{
		{"300", "ct", 1, "p300-d"}, {"400", "t", 0, "delta"}})
	ids["m5"] = careerFixtureMatch(t, s, "cs-m5", 1, 5, []careerFixtureRow{
		{"500", "ct", 1, "only500"}, {"600", "t", 0, "six"}})
	ids["m6"] = careerFixtureMatch(t, s, "cs-m6", 2, 6, []careerFixtureRow{
		{"600", "ct", 1, "six"}, {"700", "t", 0, "seven"}})
	ids["m7"] = careerFixtureMatch(t, s, "cs-m7", 1, 7, []careerFixtureRow{
		{"700", "ct", 1, "seven"}})
	return ids
}

// careerFixtureMetrics seeds one per-player career metric bound to the rollup
// and one bound to player_stats for every player, so the invalidation is
// observable in metric_values (and metric_runs, when the run writes one).
func careerFixtureMetrics(t *testing.T, s *Store, players []string) []int64 {
	t.Helper()
	rollup := touchedMetric(t, s, "career_scoped_rollup", "profile",
		"SELECT :steam_id AS subject_key, '' AS dim, (SELECT pc.longest_win_streak FROM player_career pc WHERE pc.steam_id = :steam_id) AS value",
		[]string{"player_career"})
	stats := touchedMetric(t, s, "career_scoped_stats", "profile",
		"SELECT :steam_id AS subject_key, '' AS dim, (SELECT COUNT(*) FROM player_stats ps WHERE ps.steam_id = :steam_id) AS value",
		[]string{"player_stats"})
	for _, m := range []models.MetricRow{rollup, stats} {
		for _, p := range players {
			own := []RawMetricRow{{SubjectKey: p, Dim: "", Value: ptrFloat(1)}}
			if err := s.ReplaceRawMetricValues(m.ID, m.Version, RawScope{SteamID: p}, own); err != nil {
				t.Fatalf("seed career metric: %v", err)
			}
		}
	}
	return []int64{rollup.ID, stats.ID}
}

// careerFullRebuild is the baseline and the reference: the full apply in its
// own transaction, then the dirty set is cleared.
func careerFullRebuild(t *testing.T, s *Store, steamIDs []string) {
	t.Helper()
	tx, err := s.db.Begin()
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	if err := applyRebuildCareer(tx, &rebuildCareerPayload{steamIDs: steamIDs}); err != nil {
		_ = tx.Rollback()
		t.Fatalf("applyRebuildCareer: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit: %v", err)
	}
	s.careerDirty = nil
}

// careerScopedRebuild applies the scoped path over the dirty set in its own
// transaction and clears the dirty set.
func careerScopedRebuild(t *testing.T, s *Store, steamIDs []string) {
	t.Helper()
	tx, err := s.db.Begin()
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	if err := applyRebuildCareerScoped(tx, steamIDs); err != nil {
		_ = tx.Rollback()
		t.Fatalf("applyRebuildCareerScoped: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit: %v", err)
	}
	s.careerDirty = nil
}

// dirtySet returns the owed dirty set, sorted, the way flushCareer reads it.
func dirtySet(s *Store) []string {
	out := make([]string, 0, len(s.careerDirty))
	for id := range s.careerDirty {
		out = append(out, id)
	}
	slices.Sort(out)
	return out
}

// dumpRows renders every row of a query as one "|"-joined line per row, with
// NULLs shown as NULL. It reads the database directly, so no flush runs.
func dumpRows(t *testing.T, s *Store, query string, args ...any) []string {
	t.Helper()
	rows, err := s.db.Query(query, args...)
	if err != nil {
		t.Fatalf("dump %q: %v", query, err)
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		t.Fatalf("columns: %v", err)
	}
	var out []string
	for rows.Next() {
		vals := make([]sql.NullString, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			t.Fatalf("scan: %v", err)
		}
		parts := make([]string, len(cols))
		for i, v := range vals {
			if v.Valid {
				parts[i] = v.String
			} else {
				parts[i] = "NULL"
			}
		}
		out = append(out, strings.Join(parts, "|"))
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows: %v", err)
	}
	return out
}

// careerSnapshot is the comparable state: the rollup rows (updated_at left
// out), and the career metric rows and runs of the fixture metrics.
func careerSnapshot(t *testing.T, s *Store, metricIDs []int64) string {
	t.Helper()
	in := make([]string, len(metricIDs))
	args := make([]any, len(metricIDs))
	for i, id := range metricIDs {
		in[i] = "?"
		args[i] = id
	}
	list := strings.Join(in, ",")
	var b strings.Builder
	for _, line := range dumpRows(t, s, `SELECT steam_id, name, matches, wins, longest_win_streak FROM player_career ORDER BY steam_id`) {
		fmt.Fprintf(&b, "career %s\n", line)
	}
	for _, line := range dumpRows(t, s, `SELECT metric_id, match_id, subject_key, dim, value, metric_version, scope_steam_id, scope_round
		FROM metric_values WHERE metric_id IN (`+list+`) ORDER BY metric_id, match_id, subject_key, dim, scope_steam_id, scope_round`, args...) {
		fmt.Fprintf(&b, "value %s\n", line)
	}
	for _, line := range dumpRows(t, s, `SELECT metric_id, match_id, scope_steam_id, scope_round, metric_version
		FROM metric_runs WHERE metric_id IN (`+list+`) ORDER BY metric_id, match_id, scope_steam_id, scope_round`, args...) {
		fmt.Fprintf(&b, "run %s\n", line)
	}
	return b.String()
}

// careerStreak reads one player's stored streak, NULL as "NULL".
func careerStreak(t *testing.T, s *Store, steam string) string {
	t.Helper()
	var v sql.NullInt64
	if err := s.db.QueryRow(`SELECT longest_win_streak FROM player_career WHERE steam_id = ?`, steam).Scan(&v); err != nil {
		return "absent"
	}
	if !v.Valid {
		return "NULL"
	}
	return fmt.Sprint(v.Int64)
}

// careerMutateStatus flips one match's status through its real apply and
// marks its roster, the way SetMatchStatus does, but without the writer
// and without flushing the rollup. The roster is read before the change.
func careerMutateStatus(t *testing.T, s *Store, id int64, status string) {
	t.Helper()
	roster, err := playerIDsOf(s.db, []int64{id})
	if err != nil {
		t.Fatalf("roster: %v", err)
	}
	tx, err := s.db.Begin()
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	if err := applySetMatchStatus(tx, &setMatchStatusPayload{ID: id, Status: status}); err != nil {
		_ = tx.Rollback()
		t.Fatalf("applySetMatchStatus: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if err := s.RebuildCareerFor(roster); err != nil {
		t.Fatalf("RebuildCareerFor: %v", err)
	}
}

// careerMutateDelete deletes one match through applyDeleteMatchData and marks
// its roster read before the delete (DeleteMatchData's order).
func careerMutateDelete(t *testing.T, s *Store, id int64) {
	t.Helper()
	roster, err := playerIDsOf(s.db, []int64{id})
	if err != nil {
		t.Fatalf("roster: %v", err)
	}
	tx, err := s.db.Begin()
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	if err := applyDeleteMatchData(tx, &deleteMatchDataPayload{ID: id}); err != nil {
		_ = tx.Rollback()
		t.Fatalf("applyDeleteMatchData: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if err := s.RebuildCareerFor(roster); err != nil {
		t.Fatalf("RebuildCareerFor: %v", err)
	}
}

// careerScopedTestLibrary builds the fixture, its metrics, and the baseline
// full rollup on one store, then applies the same change set to it (a deleted
// match, a status flip, and a new match with its roster marked). It returns
// the metric ids and leaves the dirty set owed.
func careerScopedTestLibrary(t *testing.T, s *Store) ([]int64, map[string]int64) {
	t.Helper()
	ids := careerFixtureLibrary(t, s)
	players := []string{"100", "200", "300", "400", "500", "600", "700"}
	careerFullRebuild(t, s, players)
	// Seeded after the baseline: a rebuild invalidates the career metric rows
	// it covers, so the rows must exist when the change under test runs.
	metrics := careerFixtureMetrics(t, s, players)
	return metrics, ids
}

// TestCareerScopedEqualsFull is the equality proof: the full apply on one copy
// and the scoped apply over the dirty set on an identical copy leave the same
// player_career rows (name, matches, wins, longest_win_streak) and the same
// career metric_values and metric_runs. The change set covers a player whose
// only match was deleted, a status flip that moves a streak, and a new match
// whose roster is marked the way analysis marks it.
func TestCareerScopedEqualsFull(t *testing.T) {
	change := func(s *Store, ids map[string]int64) {
		careerMutateDelete(t, s, ids["m5"])
		careerMutateStatus(t, s, ids["m3"], "failed")
		careerFixtureMatch(t, s, "cs-m8", 2, 8, []careerFixtureRow{
			{"300", "ct", 1, "p300-e"}, {"100", "ct", 1, "alpha"}})
		if err := s.RebuildCareerFor([]string{"300", "100"}); err != nil {
			t.Fatalf("RebuildCareerFor(new match): %v", err)
		}
	}

	full := openMem(t)
	fullMetrics, fullIDs := careerScopedTestLibrary(t, full)
	change(full, fullIDs)
	dirty := dirtySet(full)
	careerFullRebuild(t, full, dirty)

	scoped := openMem(t)
	scopedMetrics, scopedIDs := careerScopedTestLibrary(t, scoped)
	change(scoped, scopedIDs)
	if got := dirtySet(scoped); strings.Join(got, ",") != strings.Join(dirty, ",") {
		t.Fatalf("dirty sets differ: scoped %v, full %v", got, dirty)
	}
	careerScopedRebuild(t, scoped, dirtySet(scoped))

	if a, b := careerSnapshot(t, full, fullMetrics), careerSnapshot(t, scoped, scopedMetrics); a != b {
		t.Fatalf("scoped apply differs from the full apply\nfull:\n%s\nscoped:\n%s", a, b)
	}
	// The change must be visible, or the equality proves nothing.
	if got := careerStreak(t, scoped, "300"); got != "3" {
		t.Errorf("300 streak after the change = %s, want 3 (L W W W in record order)", got)
	}
	if got := careerStreak(t, scoped, "500"); got != "absent" {
		t.Errorf("500 (its only match deleted) row = %s, want absent", got)
	}
}

// TestCareerScopedChangedPlayerOnly: a change that moves one player leaves the
// others' rollup rows and their career metric rows alone, under both applies.
func TestCareerScopedChangedPlayerOnly(t *testing.T) {
	s := openMem(t)
	metrics, ids := careerScopedTestLibrary(t, s)
	before := careerSnapshot(t, s, metrics)
	if !strings.Contains(before, "\nvalue ") {
		t.Fatalf("fixture has no career metric rows to protect:\n%s", before)
	}

	careerMutateStatus(t, s, ids["m7"], "failed")
	dirty := dirtySet(s)
	if strings.Join(dirty, ",") != "700" {
		t.Fatalf("dirty set = %v, want [700]", dirty)
	}
	careerScopedRebuild(t, s, dirty)

	after := careerSnapshot(t, s, metrics)
	for _, line := range strings.Split(before, "\n") {
		if line == "" || strings.Contains(line, "|700|") || strings.HasPrefix(line, "career 700|") {
			continue
		}
		if !strings.Contains(after, line+"\n") {
			t.Errorf("other player's row changed or was invalidated: %q", line)
		}
	}
	for _, p := range []string{"100", "200", "300", "400", "500", "600"} {
		if got := dumpRows(t, s, `SELECT subject_key FROM metric_values WHERE subject_key = ? AND metric_id IN (?, ?)`, p, metrics[0], metrics[1]); len(got) != 2 {
			t.Errorf("player %s career metric rows = %d, want 2 (untouched, not invalidated)", p, len(got))
		}
		if got := dumpRows(t, s, `SELECT metric_id FROM metric_runs WHERE scope_steam_id = ? AND metric_id IN (?, ?)`, p, metrics[0], metrics[1]); len(got) != 2 {
			t.Errorf("player %s career metric runs = %d, want 2 (untouched, not invalidated)", p, len(got))
		}
	}
	if got := dumpRows(t, s, `SELECT subject_key FROM metric_values WHERE subject_key = '700' AND metric_id IN (?, ?)`, metrics[0], metrics[1]); len(got) != 0 {
		t.Errorf("changed player's career metric rows = %d, want 0 (invalidated)", len(got))
	}
	if got := dumpRows(t, s, `SELECT metric_id FROM metric_runs WHERE scope_steam_id = '700' AND metric_id IN (?, ?)`, metrics[0], metrics[1]); len(got) != 0 {
		t.Errorf("changed player's career metric runs = %d, want 0 (invalidated)", len(got))
	}
	// The changed player's own row was rebuilt: 700 has no ready win now.
	if got := careerStreak(t, s, "700"); got != "NULL" {
		t.Errorf("700 streak after its only ready match left the pool = %s, want NULL", got)
	}
}

// TestCareerScopedEmptyDirtyIsNoop: an empty scope touches nothing (no
// invalidation of the library-wide buckets either).
func TestCareerScopedEmptyDirtyIsNoop(t *testing.T) {
	s := openMem(t)
	metrics, _ := careerScopedTestLibrary(t, s)
	before := careerSnapshot(t, s, metrics)
	if !strings.Contains(before, "\nvalue ") || !strings.Contains(before, "\nrun ") {
		t.Fatalf("fixture has no career metric rows or runs to protect:\n%s", before)
	}
	careerScopedRebuild(t, s, nil)
	if after := careerSnapshot(t, s, metrics); after != before {
		t.Errorf("empty scope changed the rollup or its metric rows")
	}
}
