package metrics

import (
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/store"
)

// Known answers for the Match duels pair share and most-died-to rows (DESIGN.md
// 6.8) and the opening split by side (DESIGN.md 5.8). The fixture is the one-match
// openings fixture of openings_clutch_losses_test.go (match 1, humans A1 A2 and
// B1 B2, three rounds) plus two additions written here: the side each player was on
// in each round (round_player_sides) and the kill events (events, kind kill).
//
// Sides per round (the sides switch between round 1 and rounds 2 and 3):
//
//	round 1: A1 ct, A2 ct, B1 t,  B2 t
//	round 2: A1 t,  A2 t,  B1 ct, B2 ct
//	round 3: A1 t,  A2 t,  B1 ct, B2 ct
//
// Openings are the kill_tags rows of the openings fixture (unchanged):
//
//	round 1 tick 100: A1 kills B1 (opening)
//	round 2 tick 300: B2 kills A2 (opening)
//	round 3 tick 400: A2 kills B2 (opening)
//
// Kill events (kind kill; every kill is an enemy kill, since the sides differ):
//
//	tick 100  round 1  A1 -> B1
//	tick 200  round 1  B2 -> A1
//	tick 300  round 2  B2 -> A2
//	tick 310  round 2  B1 -> A2
//	tick 400  round 3  A2 -> B2
//	tick 410  round 3  A2 -> B1
//
// Deaths per player (victim of a kill event): A1 1 (B2), A2 2 (B2, B1),
// B1 2 (A1, A2), B2 1 (A2). The deaths metric counts these.
//
// Derived expectations (subject|dim; the share is kills by killer on the victim
// over the victim's deaths):
//
//	match_pair_share (subject = victim, dim = killer):
//	  A1|B2 = 1/1 = 1;  A2|B2 = 1/2 = 0.5;  A2|B1 = 1/2 = 0.5;
//	  B1|A1 = 1/2 = 0.5;  B1|A2 = 1/2 = 0.5;  B2|A2 = 1/1 = 1
//	  (no row for a victim-killer pair without kills; no NULL row arises, because
//	  a killed-by row exists only where the victim has at least one death)
//
//	match_opening_traded_death_rate (from the openings fixture, opening deaths
//	  A1 0, A2 1, B1 1, B2 1 and traded A1 0, A2 0, B1 1, B2 1):
//	  A1 NULL (no opening deaths), A2 0/1 = 0, B1 1/1 = 1, B2 1/1 = 1
//
//	match_most_died_to_opening (subject = victim, dim = killer; one opening death
//	  per victim, so one tied leader each):
//	  B1|A1 = 1;  A2|B2 = 1;  B2|A2 = 1  (A1 has no opening deaths, so no row)
//
//	match_opening_attempts_by_side (killer or victim of an opening, by the side in
//	  that round):
//	  A1|ct = 1 (round 1 kill);  A2|t = 2 (rounds 2 and 3);
//	  B1|t = 1 (round 1 death);  B2|ct = 2 (rounds 2 and 3)
//
//	match_opening_deaths_by_side:
//	  A2|t = 1 (round 2);  B1|t = 1 (round 1);  B2|ct = 1 (round 3); A1 no row
//
//	career_opening_attempts_by_side (profile, the match-1 rows of the same sums):
//	  A1|ct = 1;  A2|t = 2;  B1|t = 1;  B2|ct = 2
const (
	duelsA1 = openSteamA1
	duelsA2 = openSteamA2
	duelsB1 = openSteamB1
	duelsB2 = openSteamB2
)

// seedDuelsSplitFixture writes the side rows and the kill events on top of the
// openings fixture (which it seeds first).
func seedDuelsSplitFixture(t *testing.T, path string) {
	t.Helper()
	seedOpeningFixture(t, path)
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
	sides := map[int]map[string]string{
		1: {duelsA1: "ct", duelsA2: "ct", duelsB1: "t", duelsB2: "t"},
		2: {duelsA1: "t", duelsA2: "t", duelsB1: "ct", duelsB2: "ct"},
		3: {duelsA1: "t", duelsA2: "t", duelsB1: "ct", duelsB2: "ct"},
	}
	for round, bySteam := range sides {
		for who, side := range bySteam {
			exec(`INSERT INTO round_player_sides (match_id, round, steam_id, side) VALUES (1, ?, ?, ?)`, round, who, side)
		}
	}
	kills := []struct {
		tick, round    int
		attacker, vict string
	}{
		{100, 1, duelsA1, duelsB1},
		{200, 1, duelsB2, duelsA1},
		{300, 2, duelsB2, duelsA2},
		{310, 2, duelsB1, duelsA2},
		{400, 3, duelsA2, duelsB2},
		{410, 3, duelsA2, duelsB1},
	}
	for i, k := range kills {
		exec(`INSERT INTO events (match_id, seq, tick, round, kind, attacker, victim, weapon, headshot) VALUES (1, ?, ?, ?, 'kill', ?, ?, 'AK-47', 0)`,
			i+1, k.tick, k.round, k.attacker, k.vict)
	}
	seedKillCreditAll(t, db)
}

func duelsSplitStore(t *testing.T) *store.Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), "duels.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() {
		_ = st.CloseRO()
		_ = st.Close()
	})
	seedDuelsSplitFixture(t, path)
	stampSeededMatches(t, st, path)
	return st
}

// TestDuelsPairShareAndMostDied checks the pair share (victim subject, killer dim)
// and the most-died-to opening rows for match 1 (see the header).
func TestDuelsPairShareAndMostDied(t *testing.T) {
	st := duelsSplitStore(t)
	f := func(v float64) *float64 { return &v }
	storeMatchChain(t, st, clutchRunExpr(t, st, "match_pair_share", "", ""), []int64{1})
	wantWeaponDuels(t, "match_pair_share", runWeaponDuelsSeed(t, st, "match_pair_share"), map[string]*float64{
		duelsA1 + "|" + duelsB2: f(1),
		duelsA2 + "|" + duelsB2: f(0.5),
		duelsA2 + "|" + duelsB1: f(0.5),
		duelsB1 + "|" + duelsA1: f(0.5),
		duelsB1 + "|" + duelsA2: f(0.5),
		duelsB2 + "|" + duelsA2: f(1),
	})

	storeMatchChain(t, st, clutchRunExpr(t, st, "match_most_died_to_opening", "", ""), []int64{1})
	wantWeaponDuels(t, "match_most_died_to_opening", runWeaponDuelsSeed(t, st, "match_most_died_to_opening"), map[string]*float64{
		duelsB1 + "|" + duelsA1: f(1),
		duelsA2 + "|" + duelsB2: f(1),
		duelsB2 + "|" + duelsA2: f(1),
	})
}

// TestOpeningTradedDeathRateMatch checks the match-scope traded opening death rate
// (see the header: A1 NULL, A2 0, B1 1, B2 1).
func TestOpeningTradedDeathRateMatch(t *testing.T) {
	st := duelsSplitStore(t)
	f := func(v float64) *float64 { return &v }
	storeMatchChain(t, st, clutchRunExpr(t, st, "match_opening_traded_death_rate", "", ""), []int64{1})
	wantWeaponDuels(t, "match_opening_traded_death_rate", runWeaponDuelsSeed(t, st, "match_opening_traded_death_rate"), map[string]*float64{
		duelsA1 + "|": nil,
		duelsA2 + "|": f(0),
		duelsB1 + "|": f(1),
		duelsB2 + "|": f(1),
	})
}

// TestOpeningSplitBySide checks the opening attempts and deaths by side for match 1,
// and the career attempts by side (see the header).
func TestOpeningSplitBySide(t *testing.T) {
	st := duelsSplitStore(t)
	f := func(v float64) *float64 { return &v }
	wantWeaponDuels(t, "match_opening_attempts_by_side", runWeaponDuelsSeed(t, st, "match_opening_attempts_by_side"), map[string]*float64{
		duelsA1 + "|ct": f(1),
		duelsA2 + "|t":  f(2),
		duelsB1 + "|t":  f(1),
		duelsB2 + "|ct": f(2),
	})
	wantWeaponDuels(t, "match_opening_deaths_by_side", runWeaponDuelsSeed(t, st, "match_opening_deaths_by_side"), map[string]*float64{
		duelsA2 + "|t":  f(1),
		duelsB1 + "|t":  f(1),
		duelsB2 + "|ct": f(1),
	})

	career := clutchRunExpr(t, st, "career_opening_attempts_by_side", "", "")
	storeMatchChain(t, st, career, []int64{1})
	var rows []store.RawMetricRow
	for _, who := range []string{duelsA1, duelsA2, duelsB1, duelsB2} {
		rows = append(rows, rawPreviewSteamRows(t, st, career, who)...)
	}
	wantClutch(t, "career_opening_attempts_by_side", clutchValues(rows, ""), clutchDims(
		duelsA1+"|ct", 1, duelsA2+"|t", 2, duelsB1+"|t", 1, duelsB2+"|ct", 2))
}
