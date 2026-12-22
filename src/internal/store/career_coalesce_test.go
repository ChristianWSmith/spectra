package store

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// coalesceImport is one match of the equality library: its players (steamID
// and side), its score, and its analysis time.
type coalesceImport struct {
	sha     string
	players [][2]string // {steamID, side}
	ct, t   int
}

// coalesceLibrary is the fixture both paths import. Players overlap across
// matches so the streak and the counts both move; 100 is the only player in
// the first import and the last one is a fresh player.
var coalesceLibrary = []coalesceImport{
	{sha: "eq1", players: [][2]string{{"100", "ct"}, {"200", "t"}}, ct: 2, t: 1},
	{sha: "eq2", players: [][2]string{{"100", "t"}, {"300", "ct"}}, ct: 0, t: 1},
	{sha: "eq3", players: [][2]string{{"200", "ct"}, {"300", "t"}}, ct: 3, t: 1},
	{sha: "eq4", players: [][2]string{{"100", "ct"}, {"200", "ct"}, {"300", "t"}}, ct: 1, t: 4},
	{sha: "eq5", players: [][2]string{{"400", "t"}, {"100", "ct"}}, ct: 5, t: 2},
}

// saveCoalesceMatch creates and extracts one library match (not yet ready).
func saveCoalesceMatch(t *testing.T, s *Store, i int, m coalesceImport) int64 {
	t.Helper()
	id, err := s.CreateMatchRow("/d/"+m.sha+".dem", m.sha, 1234)
	if err != nil {
		t.Fatalf("CreateMatchRow(%s): %v", m.sha, err)
	}
	em := testExtracted(m.sha, time.Now().Add(time.Duration(i)*time.Hour))
	em.Match.ScoreCT, em.Match.ScoreT = m.ct, m.t
	em.PlayerStats = nil
	em.Players = nil
	for _, p := range m.players {
		em.PlayerStats = append(em.PlayerStats, models.PlayerStats{SteamID: p[0], Side: p[1], Name: "n" + p[0]})
		em.Players = append(em.Players, models.Player{SteamID: p[0], Name: "n" + p[0], Side: p[1]})
	}
	em.Rounds = nil
	em.RoundEconomy = nil
	em.Events = nil
	if err := s.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted(%s): %v", m.sha, err)
	}
	return id
}

// coalesceSnapshot is the observable outcome of an import sequence: every
// career row (bar updated_at, which is the apply's clock) and, per player, how
// many of the career metric's rows are still stored. A cleared row is one the
// rebuild invalidated.
func coalesceSnapshot(t *testing.T, s *Store, metricID int64, players []string) string {
	t.Helper()
	if err := s.Fence(context.Background(), "player_career", "metric_values", "metric_runs", "metric_mark_seq", "matches"); err != nil {
		t.Fatalf("fence: %v", err)
	}
	rows, err := s.db.Query(`SELECT steam_id, name, matches, wins, COALESCE(longest_win_streak, -1) FROM player_career ORDER BY steam_id`)
	if err != nil {
		t.Fatalf("career rows: %v", err)
	}
	var b strings.Builder
	for rows.Next() {
		var id, name string
		var matches, wins, streak int
		if err := rows.Scan(&id, &name, &matches, &wins, &streak); err != nil {
			t.Fatalf("scan career: %v", err)
		}
		fmt.Fprintf(&b, "career %s %s m=%d w=%d streak=%d\n", id, name, matches, wins, streak)
	}
	_ = rows.Close()
	for _, p := range players {
		vals, err := s.GetMetricValuesForPlayer(p, []int64{metricID})
		if err != nil {
			t.Fatalf("metric rows for %s: %v", p, err)
		}
		fmt.Fprintf(&b, "metric %s rows=%d\n", p, len(vals))
	}
	return b.String()
}

// TestCareerRebuildCoalescedEqualsSequential is the equality proof for the
// import's career path. REFERENCE imports the library the way the pre-change
// code did: per match, a full rebuild for its roster applied before the flip,
// then the flip's own second rebuild. COALESCED imports the same library with
// the new path: the flips are queued back to back (manual writeback, so the
// rebuilds stay pending and supersede each other) and the rebuilds collapse
// into one merged rebuild that runs after the last flip. Both must leave the
// same player_career rows and the same invalidated career metric rows.
func TestCareerRebuildCoalescedEqualsSequential(t *testing.T) {
	ref := openMem(t)
	ManualWriteback(t)
	coal := openMem(t)

	players := []string{"100", "200", "300", "400"}
	seed := func(s *Store) int64 {
		// A metric whose ONLY touched table is the rollup: the flip's own match
		// marks never reach it, so its rows are cleared by the rebuild's
		// invalidation alone (the scope under test).
		career := touchedMetric(t, s, "career_eq", "profile",
			"SELECT :steam_id AS subject_key, '' AS dim, (SELECT pc.longest_win_streak FROM player_career pc WHERE pc.steam_id = :steam_id) AS value",
			[]string{"player_career"})
		for _, p := range players {
			own := []RawMetricRow{{SubjectKey: p, Dim: "", Value: ptrFloat(1)}}
			if err := s.ReplaceRawMetricValues(career.ID, career.Version, RawScope{SteamID: p}, own); err != nil {
				t.Fatalf("seed: %v", err)
			}
		}
		return career.ID
	}
	refMetric := seed(ref)
	coalMetric := seed(coal)

	// REFERENCE: sequential, each import's rebuilds applied before the next one
	// is queued (the reads fence them), exactly the pre-change order.
	for i, m := range coalesceLibrary {
		id := saveCoalesceMatch(t, ref, i, m)
		roster := rosterOf(m)
		if err := ref.RebuildCareerFor(roster); err != nil {
			t.Fatalf("reference analysis rebuild: %v", err)
		}
		if _, err := ref.GetCareer(roster[0]); err != nil { // fence: apply it
			t.Fatalf("fence: %v", err)
		}
		if err := ref.SetMatchStatus(id, models.StatusReady, ""); err != nil {
			t.Fatalf("reference ready flip: %v", err)
		}
	}
	want := coalesceSnapshot(t, ref, refMetric, players)

	// COALESCED: every match is saved and flipped ready first (no rebuild:
	// the rollup is still unbuilt), then the rebuilds the imports would queue
	// are queued back to back with nothing applied between them, so each one
	// supersedes the pending one and the whole burst collapses into one merged
	// rebuild with the union of the rosters.
	for i, m := range coalesceLibrary {
		id := saveCoalesceMatch(t, coal, i, m)
		if err := coal.SetMatchStatus(id, models.StatusReady, ""); err != nil {
			t.Fatalf("ready flip: %v", err)
		}
	}
	for _, m := range coalesceLibrary {
		if err := coal.RebuildCareerFor(rosterOf(m)); err != nil {
			t.Fatalf("coalesced rebuild: %v", err)
		}
	}
	// The burst owes one rebuild over the union of the rosters (the dirty
	// set), not one queued rebuild per import: nothing has superseded anything.
	if n := len(coal.careerDirty); n != len(players) {
		t.Fatalf("dirty players = %d, want the union of the rosters (%d)", n, len(players))
	}
	got := coalesceSnapshot(t, coal, coalMetric, players)

	if got != want {
		t.Errorf("coalesced path differs from sequential reference\nwant:\n%s\ngot:\n%s", want, got)
	}
	if !strings.Contains(want, "career 100") || !strings.Contains(want, "career 400") {
		t.Fatalf("fixture did not build a career: %s", want)
	}
}

// rosterOf lists one import's players, in fixture order.
func rosterOf(m coalesceImport) []string {
	out := make([]string, 0, len(m.players))
	for _, p := range m.players {
		out = append(out, p[0])
	}
	return out
}

// TestSetMatchStatusAnalyzedBuildsUnbuiltRollup: the import's flip builds the
// rollup on the first import, when no rollup exists yet (the analyze pass no
// longer does), and the match is counted by that build.
func TestSetMatchStatusAnalyzedBuildsUnbuiltRollup(t *testing.T) {
	s := openMem(t)
	id := saveCoalesceMatch(t, s, 0, coalesceLibrary[0])
	if err := s.SetMatchStatusAnalyzed(id, models.StatusReady, ""); err != nil {
		t.Fatalf("SetMatchStatusAnalyzed: %v", err)
	}
	c, err := s.GetCareer("100")
	if err != nil {
		t.Fatalf("GetCareer(100): %v", err)
	}
	if c.Matches != 1 || c.Wins != 1 {
		t.Errorf("career 100 = matches %d wins %d, want 1/1 (ct wins 2-1)", c.Matches, c.Wins)
	}
}
