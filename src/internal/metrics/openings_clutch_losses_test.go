package metrics

import (
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/store"
)

// Known answers for the profile opening rates (DESIGN.md 5.8) and the clutch
// losses by size (5.9). Expectations are derived by hand in the comments.
//
// Clutch losses reuse the two-match clutch fixture of clutch_size_metrics_test.go,
// where subject S (clutchS) has these per-match situations and wins by size:
//
//	match 1: situations {1:3, 2:2, 3:1, 4:4}, wins {1:2, 2:0, 3:1, 4:1}
//	         losses = situations - wins = {1:1, 2:2, 3:0, 4:3}
//	match 2: situations {1:2, 2:1, 3:1}, wins {1:1, 2:0, 3:1}
//	         losses = {1:1, 2:1, 3:0}
//	career (both matches): losses {1:2, 2:3, 3:0, 4:3}, which is also
//	         situations {5, 3, 2, 4} minus wins {3, 0, 2, 1}.
//
// Openings use a one-match fixture (match 1), four humans on two teams:
// A1, A2 (side ct) and B1, B2 (side t); three rounds, every player in every
// round, so match_rounds is 3 for each player.
//
//	round 1, tick 100: A1 kills B1 (the round's opening kill). B2 kills A1 at
//	         tick 200, which answers it inside the window: traded kill tag on
//	         the opening death of B1. The B2 kill at 200 is a trade (B1 died
//	         earlier to A1) and is untraded itself.
//	round 2, tick 300: B2 kills A2 (opening). Nobody answers: untraded.
//	round 3, tick 400: A2 kills B2 (opening). B1 kills A2 at tick 450, which
//	         answers it (traded on the opening death of B2). The B1 kill is a
//	         trade (A2 killed B2, a teammate of B1) and is untraded itself.
//
// Per player: opening attempts (killer or victim of an opening kill tag)
// A1 1, A2 2, B1 1, B2 2. Opening deaths (victim of an opening kill tag)
// A1 0, A2 1, B1 1, B2 1. Traded opening deaths (an opening death answered by a
// traded kill tag) A1 0, A2 0, B1 1, B2 1.
//
// Expected values (rounds = 3 each):
//
//	match_opening_deaths (match 1):          A1 0, A2 1, B1 1, B2 1
//	match_traded_opening_deaths (match 1):   A1 0, A2 0, B1 1, B2 1
//	career_opening_attempt_pct:            A1 1/3, A2 2/3, B1 1/3, B2 2/3
//	career_opening_death_rate (per round):   A1 0, A2 1/3, B1 1/3, B2 1/3
//	career_traded_opening_death_rate:        A1 NULL (no opening deaths), A2 0, B1 1, B2 1
//
// career_opener_wins is the existing metric (entry_kills) and is not re-tested here.

const (
	openSteamA1 = "76561198000000011"
	openSteamA2 = "76561198000000012"
	openSteamB1 = "76561198000000021"
	openSteamB2 = "76561198000000022"
)

// seedOpeningFixture writes the one-match openings fixture above into the store at path.
func seedOpeningFixture(t *testing.T, path string) {
	t.Helper()
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatalf("open seed conn: %v", err)
	}
	defer func() { _ = db.Close() }()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatalf("seed %q: %v", q, err)
		}
	}
	exec(`INSERT INTO matches (id, path, sha256, size, map, status, side_switches) VALUES (1, 'openings.dem', 'openings-sha-1', 1024, 'de_test', 'ready', 0)`)
	players := []string{openSteamA1, openSteamA2, openSteamB1, openSteamB2}
	for _, who := range players {
		exec(`INSERT INTO players (match_id, steam_id, name, is_bot, side) VALUES (1, ?, ?, 0, '')`, who, who)
		exec(`INSERT INTO player_stats (match_id, steam_id) VALUES (1, ?)`, who)
		for round := 1; round <= 3; round++ {
			exec(`INSERT INTO player_round_stats (match_id, round, steam_id) VALUES (1, ?, ?)`, round, who)
		}
	}
	// kill_tags rows: the opening row and the victim-side traded or untraded row
	// of each kill, plus the trade row where the rule makes one.
	type tag struct {
		tick, round          int
		kind, killer, victim string
	}
	tags := []tag{
		{100, 1, "opening", openSteamA1, openSteamB1},
		{100, 1, "traded", openSteamA1, openSteamB1},
		{200, 1, "trade", openSteamB2, openSteamA1},
		{200, 1, "untraded", openSteamB2, openSteamA1},
		{300, 2, "opening", openSteamB2, openSteamA2},
		{300, 2, "untraded", openSteamB2, openSteamA2},
		{400, 3, "opening", openSteamA2, openSteamB2},
		{400, 3, "traded", openSteamA2, openSteamB2},
		{450, 3, "trade", openSteamB1, openSteamA2},
		{450, 3, "untraded", openSteamB1, openSteamA2},
	}
	for i, g := range tags {
		// An opening row carries traded = 1 when a traded row of the same kill exists
		// (KillTags' stored flag; the opening metrics read it).
		traded := 0
		if g.kind == "opening" {
			for _, h := range tags {
				if h.kind == "traded" && h.tick == g.tick && h.killer == g.killer && h.victim == g.victim {
					traded = 1
				}
			}
		}
		exec(`INSERT INTO kill_tags (match_id, seq, tick, round, kind, a_steam, b_steam, distance, won_by, traded) VALUES (1, ?, ?, ?, ?, ?, ?, 0, '', ?)`,
			i, g.tick, g.round, g.kind, g.killer, g.victim, traded)
	}
}

func openingFixtureStore(t *testing.T) *store.Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), "openings.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() {
		_ = st.CloseRO()
		_ = st.Close()
	})
	seedOpeningFixture(t, path)
	stampSeededMatches(t, st, path)
	return st
}

// TestClutchLossesBySize checks the match-scope losses per match and the
// career profile losses by size for subject S (see the header for the derivation).
func TestClutchLossesBySize(t *testing.T) {
	st := clutchFixtureStore(t)
	lost := clutchRunExpr(t, st, "match_clutch_losses_by_size", "", "")

	wantClutch(t, "match 1 losses", clutchValues(rawPreviewRows(t, st, lost, "match:1"), clutchS), clutchDims(
		clutchS+"|1", 1, clutchS+"|2", 2, clutchS+"|3", 0, clutchS+"|4", 3))
	wantClutch(t, "match 2 losses", clutchValues(rawPreviewRows(t, st, lost, "match:2"), clutchS), clutchDims(
		clutchS+"|1", 1, clutchS+"|2", 1, clutchS+"|3", 0))

	career := clutchRunExpr(t, st, "career_clutch_losses_by_size", "", "")
	storeMatchChain(t, st, career, []int64{1, 2})
	got := clutchValues(rawPreviewSteamRows(t, st, career, clutchS), "")
	wantClutch(t, "career_clutch_losses_by_size", got, clutchDims(
		clutchS+"|1", 2, clutchS+"|2", 3, clutchS+"|3", 0, clutchS+"|4", 3))
}

// TestOpeningDeathsByPlayer checks the match-scope opening death counts for match 1
// (see the header: opening deaths and traded opening deaths per player).
func TestOpeningDeathsByPlayer(t *testing.T) {
	st := openingFixtureStore(t)
	deaths := clutchRunExpr(t, st, "match_opening_deaths", "", "")
	traded := clutchRunExpr(t, st, "match_traded_opening_deaths", "", "")

	wantClutch(t, "match_opening_deaths", clutchValues(rawPreviewRows(t, st, deaths, "match:1"), ""), clutchDims(
		openSteamA1+"|", 0, openSteamA2+"|", 1, openSteamB1+"|", 1, openSteamB2+"|", 1))
	wantClutch(t, "match_traded_opening_deaths", clutchValues(rawPreviewRows(t, st, traded, "match:1"), ""), clutchDims(
		openSteamA1+"|", 0, openSteamA2+"|", 0, openSteamB1+"|", 1, openSteamB2+"|", 1))
}

// TestCareerOpeningRates checks the profile opening rates over match 1 (three rounds
// per player): attempts and deaths per round, and traded deaths per opening death.
func TestCareerOpeningRates(t *testing.T) {
	st := openingFixtureStore(t)
	cases := []struct {
		name string
		want map[string]*float64
	}{
		{"career_opening_attempt_pct", clutchDims(
			openSteamA1+"|", 1.0/3.0, openSteamA2+"|", 2.0/3.0, openSteamB1+"|", 1.0/3.0, openSteamB2+"|", 2.0/3.0)},
		{"career_opening_death_rate", clutchDims(
			openSteamA1+"|", 0, openSteamA2+"|", 1.0/3.0, openSteamB1+"|", 1.0/3.0, openSteamB2+"|", 1.0/3.0)},
		{"career_traded_opening_death_rate", clutchDims(
			openSteamA1+"|", nil, openSteamA2+"|", 0, openSteamB1+"|", 1.0, openSteamB2+"|", 1.0)},
	}
	for _, c := range cases {
		expr := clutchRunExpr(t, st, c.name, "", "")
		storeMatchChain(t, st, expr, []int64{1})
		var rows []store.RawMetricRow
		for _, who := range []string{openSteamA1, openSteamA2, openSteamB1, openSteamB2} {
			rows = append(rows, rawPreviewSteamRows(t, st, expr, who)...)
		}
		wantClutch(t, c.name, clutchValues(rows, ""), c.want)
	}
}
