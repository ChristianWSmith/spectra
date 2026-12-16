package store

import (
	"context"
	"slices"
	"strconv"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/writeback"
)

// libraryUnitAnswer is the per-unit answer the library coverage gives one unit:
// the listed units when the metric lists any, else the library Behind word.
func libraryUnitAnswer(c MetricCoverage, listed []string, unit string) bool {
	if len(listed) > 0 {
		return slices.Contains(listed, unit)
	}
	return c.Behind
}

// TestUnitCoverageMatchesLibrary: for every bind shape, the per-unit view
// answers each unit exactly as the library coverage does (the listed units,
// or the Behind word for a shape with no per-unit list), and the metric order
// and enabled flags are the library's.
func TestUnitCoverageMatchesLibrary(t *testing.T) {
	s, _ := openFileStore(t)
	m1 := seedReadyMatch(t, s, "uc-a")
	m2 := seedReadyMatch(t, s, "uc-b")
	unready, err := s.CreateMatchRow("/d/uc-q.dem", "uc-q", 1)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	// CreateMatchRow is ack-only: the row applies at a fence (Manual
	// mode), and the players insert below has a foreign key to it.
	if err := s.Fence(context.Background(), writeback.AllTables); err != nil {
		t.Fatalf("settle the match row: %v", err)
	}
	for _, p := range []struct {
		match int64
		steam string
		bot   int
	}{
		{m1, "76561198000000001", 0}, {m1, "76561198000000002", 0}, {m1, "BOT1", 1},
		{m2, "76561198000000002", 0}, {m2, "76561198000000003", 0},
		{unready, "76561198000000004", 0},
	} {
		if _, err := s.db.Exec(`INSERT INTO players (match_id, steam_id, is_bot) VALUES (?, ?, ?)`, p.match, p.steam, p.bot); err != nil {
			t.Fatalf("insert player: %v", err)
		}
	}

	matchM := seedValueMetric(t, s, "uc_match", "match")
	steamOnly, err := s.SaveMetricWithDeps(models.MetricRow{Name: "uc_steam_only", Title: "uc_steam_only", Origin: "user",
		Expr: "SELECT steam_id AS subject_key, '' AS dim, COUNT(*) AS value FROM players WHERE steam_id = :steam_id AND is_bot = 0"}, nil, false)

	if err != nil {
		t.Fatalf("SaveMetricWithDeps(steam): %v", err)
	}
	markTouched(t, s, steamOnly.ID)
	// The round and steam-with-match shapes: no per-unit list, so the library
	// word answers them (or a constant behind for steam with match).
	roundExpr := "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM rounds WHERE match_id = :match_id AND number = :round"
	roundM := seedValueMetric(t, s, "uc_round", "match")
	if _, err := s.db.Exec(`UPDATE metrics SET expr = ?, run_expr = '' WHERE id = ?`, roundExpr, roundM.ID); err != nil {
		t.Fatalf("set round expr: %v", err)
	}
	steamMatchM, err := s.SaveMetricWithDeps(models.MetricRow{Name: "uc_steam_match", Title: "uc_steam_match", Origin: "user",
		Expr: "SELECT steam_id AS subject_key, '' AS dim, COUNT(*) AS value FROM players WHERE steam_id = :steam_id AND match_id = :match_id"}, nil, false)

	if err != nil {
		t.Fatalf("SaveMetricWithDeps(steam+match): %v", err)
	}
	markTouched(t, s, steamMatchM.ID)
	libM := seedValueMetric(t, s, "uc_library", "profile")
	untouched, err := s.SaveMetricWithDeps(models.MetricRow{Name: "uc_untouched", Title: "uc_untouched", Origin: "user",
		Expr: rawCountSQL("events", "match")}, nil, false)

	if err != nil {
		t.Fatalf("SaveMetricWithDeps(untouched): %v", err)
	}
	disabled := seedValueMetric(t, s, "uc_disabled", "match")
	if err := s.SetMetricEnabled(disabled.ID, false); err != nil {
		t.Fatalf("SetMetricEnabled: %v", err)
	}

	// Fresh units: match one for the match metric, a player for the steam
	// metric, and the library unit for the library metric.
	stampRun(t, s, matchM.ID, m1, matchM.Version)
	stampRun(t, s, libM.ID, 0, libM.Version)
	if _, err := s.db.Exec(`INSERT INTO metric_runs (metric_id, match_id, scope_steam_id, scope_round, metric_version)
		VALUES (?, 0, '76561198000000001', 0, ?)`, steamOnly.ID, steamOnly.Version); err != nil {
		t.Fatalf("stamp steam run: %v", err)
	}

	for want, expr := range map[bindShape]string{
		bindRound:       roundExpr,
		bindConstBehind: "SELECT steam_id AS subject_key, '' AS dim, COUNT(*) AS value FROM players WHERE steam_id = :steam_id AND match_id = :match_id",
		bindMatch:       rawCountSQL("events", "match"),
		bindSteam:       "SELECT steam_id AS subject_key, '' AS dim, COUNT(*) AS value FROM players WHERE steam_id = :steam_id AND is_bot = 0",
		bindLibrary:     rawCountSQL("events", "profile"),
	} {
		if got := classifyBinds(expr); got != want {
			t.Fatalf("classifyBinds(%q) = %d, want %d: the fixture does not exercise its shape", expr, got, want)
		}
	}

	view, err := s.LoadUnitCoverage()
	if err != nil {
		t.Fatalf("LoadUnitCoverage: %v", err)
	}
	all, err := s.MetricCoverage()
	if err != nil {
		t.Fatalf("MetricCoverage: %v", err)
	}

	checkUnits := func(name string, got []UnitCoverage, unit string, listed func(c MetricCoverage) []string) {
		t.Helper()
		if len(got) != len(all) {
			t.Fatalf("%s %s: %d metrics, library has %d", name, unit, len(got), len(all))
		}
		for i, c := range all {
			if got[i].MetricID != c.MetricID || got[i].Enabled != c.Enabled {
				t.Fatalf("%s %s: row %d is metric %d enabled=%v, library %d enabled=%v",
					name, unit, i, got[i].MetricID, got[i].Enabled, c.MetricID, c.Enabled)
			}
			if want := libraryUnitAnswer(c, listed(c), unit); got[i].Behind != want {
				t.Errorf("%s unit %s metric %d: per-unit behind = %v, library = %v", name, unit, c.MetricID, got[i].Behind, want)
			}
		}
	}
	for _, id := range []int64{m1, m2, unready, 9999} {
		got, err := view.ForMatch(id)
		if err != nil {
			t.Fatalf("ForMatch(%d): %v", id, err)
		}
		checkUnits("match", got, strconv.FormatInt(id, 10), func(c MetricCoverage) []string {
			out := make([]string, 0, len(c.BehindMatches))
			for _, m := range c.BehindMatches {
				out = append(out, strconv.FormatInt(m, 10))
			}
			return out
		})
	}
	for _, id := range []string{"76561198000000001", "76561198000000002", "76561198000000003", "76561198000000004", "nobody"} {
		got, err := view.ForSteam(id)
		if err != nil {
			t.Fatalf("ForSteam(%s): %v", id, err)
		}
		checkUnits("steam", got, id, func(c MetricCoverage) []string { return c.BehindSteams })
	}

	// The unit read answers the unit's own state: match one fresh and match
	// two behind for the match metric; the stamped player fresh and the other
	// human behind for the steam metric.
	gotM1, _ := view.ForMatch(m1)
	gotM2, _ := view.ForMatch(m2)
	gotP1, _ := view.ForSteam("76561198000000001")
	gotP2, _ := view.ForSteam("76561198000000002")
	find := func(rows []UnitCoverage, id int64) UnitCoverage {
		for _, r := range rows {
			if r.MetricID == id {
				return r
			}
		}
		t.Fatalf("metric %d missing", id)
		return UnitCoverage{}
	}
	if find(gotM1, matchM.ID).Behind || !find(gotM2, matchM.ID).Behind {
		t.Errorf("match metric: m1 behind=%v m2 behind=%v, want false and true", find(gotM1, matchM.ID).Behind, find(gotM2, matchM.ID).Behind)
	}
	if find(gotP1, steamOnly.ID).Behind || !find(gotP2, steamOnly.ID).Behind {
		t.Errorf("steam metric: p1 behind=%v p2 behind=%v, want false and true", find(gotP1, steamOnly.ID).Behind, find(gotP2, steamOnly.ID).Behind)
	}
	if !find(gotM2, untouched.ID).Behind {
		t.Errorf("an untouched metric must read behind")
	}
	if find(gotM2, disabled.ID).Behind {
		t.Errorf("a disabled metric must never read behind")
	}
}
