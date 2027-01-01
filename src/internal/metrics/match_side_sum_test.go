package metrics

import (
	"database/sql"
	"math"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/store"
)

// sideSumPairs are the countable scoreboard columns: each all-sides metric and its per-side metric. A
// countable value is a sum over the rounds, so its CT and T values must add up to the All value.
var sideSumPairs = []struct{ all, side string }{
	{"match_kills", "match_side_kills"},
	{"match_deaths", "match_side_deaths"},
	{"match_assists", "match_side_assists"},
	{"match_plus_minus", "match_side_plus_minus"},
	{"match_util_dmg", "match_side_util_dmg"},
	{"match_two_k", "match_side_two_k"},
	{"match_three_k", "match_side_three_k"},
	{"match_four_k", "match_side_four_k"},
	{"match_five_k", "match_side_five_k"},
	{"match_entry_kills", "match_side_entry_kills"},
	{"match_entry_deaths", "match_side_entry_deaths"},
	{"match_entry_plus_minus", "match_side_entry_plus_minus"},
	{"match_trade_kills", "match_side_trade_kills"},
}

// TestMatchSideSumsToAll pins that the per-side scoreboard values of every countable column add up to its
// All value, per player, on the rate fixture with the round-grain facts it lacks (kill tiers, opening
// kills, utility damage, trade kills, headshots) written the way analysis writes them. Capped damage is not
// in the fixture (no damage events), so it is not summed here; match_side_dmg has its own known answers.
func TestMatchSideSumsToAll(t *testing.T) {
	st := sideSumStore(t)
	storeSideBases(t, st, "match_side_rounds", "match_side_entry_kills", "match_side_entry_deaths")
	for _, p := range sideSumPairs {
		all := runWeaponDuelsSeed(t, st, p.all)
		side := runWeaponDuelsSeed(t, st, p.side)
		sums := map[string]float64{}
		for key, v := range side {
			subject, dim, _ := strings.Cut(key, "|")
			if dim != "ct" && dim != "t" {
				t.Errorf("%s %s: dim %q, want ct or t (a round with no side leaves the split short)", p.side, subject, dim)
				continue
			}
			if v != nil {
				sums[subject] += *v
			}
		}
		abs := 0.0
		for _, subject := range []string{rateSubject, rateMate, rateO1, rateO2} {
			av := all[subject+"|"]
			if av == nil {
				t.Fatalf("%s %s: no All value", p.all, subject)
			}
			abs += math.Abs(*av)
			if math.Abs(sums[subject]-*av) > 1e-9 {
				t.Errorf("%s %s: ct+t = %v, want All %v (%s)", p.side, subject, sums[subject], *av, p.all)
			}
		}
		if abs == 0 {
			t.Errorf("%s: every All value is 0, so the sum proves nothing", p.all)
		}
	}
}

// sideSumStore is the rate fixture (match 1) with the round-grain facts the side sums read: every
// player with a side on a round has a round row, kill tiers and headshots are set, opening kills are
// the first counted kill of each round, and utility damage and trade kills are written.
func sideSumStore(t *testing.T) *store.Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), "side.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() {
		_ = st.CloseRO()
		_ = st.Close()
	})
	seedRateFixture(t, path)
	stampSeededMatches(t, st, path)
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatalf("open seed conn: %v", err)
	}
	defer func() { _ = db.Close() }()
	stmts := []string{
		`INSERT OR IGNORE INTO player_round_stats (match_id, round, steam_id, side) SELECT match_id, round, steam_id, side FROM round_player_sides WHERE match_id = 1 AND side <> ''`,
		`INSERT INTO events (match_id, seq, tick, round, kind, attacker, victim) VALUES (1, 9201, 2400, 24, 'kill', '` + rateSubject + `', '` + rateO1 + `'), (1, 9202, 2410, 24, 'kill', '` + rateSubject + `', '` + rateO2 + `'), (1, 9212, 2420, 24, 'kill', '` + rateSubject + `', '` + rateO1 + `'), (1, 9213, 2005, 20, 'kill', '` + rateSubject + `', '` + rateO1 + `'), (1, 9214, 2015, 20, 'kill', '` + rateSubject + `', '` + rateO2 + `'), (1, 9203, 2500, 25, 'kill', '` + rateMate + `', '` + rateO1 + `'), (1, 9204, 2510, 25, 'kill', '` + rateMate + `', '` + rateO2 + `'), (1, 9205, 2520, 25, 'kill', '` + rateMate + `', '` + rateO1 + `'), (1, 9210, 2530, 25, 'kill', '` + rateMate + `', '` + rateO2 + `'), (1, 9211, 2540, 25, 'kill', '` + rateMate + `', '` + rateO1 + `'), (1, 9206, 2600, 23, 'kill', '` + rateSubject + `', '` + rateO1 + `'), (1, 9207, 2610, 23, 'kill', '` + rateSubject + `', '` + rateO2 + `'), (1, 9208, 2620, 23, 'kill', '` + rateSubject + `', '` + rateO1 + `'), (1, 9209, 2630, 23, 'kill', '` + rateSubject + `', '` + rateO2 + `')`,
		`INSERT INTO kill_credit (match_id, seq, counts_as_kill, team_kill, counts_as_death, is_leaver_self_kill, assist_kind) VALUES (1, 9201, 1, 0, 1, 0, ''), (1, 9202, 1, 0, 1, 0, ''), (1, 9203, 1, 0, 1, 0, ''), (1, 9204, 1, 0, 1, 0, ''), (1, 9205, 1, 0, 1, 0, ''), (1, 9206, 1, 0, 1, 0, ''), (1, 9207, 1, 0, 1, 0, ''), (1, 9208, 1, 0, 1, 0, ''), (1, 9209, 1, 0, 1, 0, ''), (1, 9210, 1, 0, 1, 0, ''), (1, 9211, 1, 0, 1, 0, ''), (1, 9212, 1, 0, 1, 0, ''), (1, 9213, 1, 0, 1, 0, ''), (1, 9214, 1, 0, 1, 0, '')`,
		`UPDATE events SET headshot = 1 WHERE match_id = 1 AND kind = 'kill' AND seq % 2 = 0`,
		`UPDATE player_round_stats SET kill_tier = (SELECT CASE WHEN c >= 2 THEN MIN(c, 5) ELSE 0 END FROM (SELECT COUNT(*) AS c FROM events e JOIN kill_credit kc ON kc.match_id = e.match_id AND kc.seq = e.seq WHERE e.match_id = player_round_stats.match_id AND e.round = player_round_stats.round AND e.attacker = player_round_stats.steam_id AND kc.counts_as_kill = 1)) WHERE match_id = 1`,
		`INSERT INTO round_entries (match_id, round, first_kill_steam, first_death_steam) SELECT e.match_id, e.round, e.attacker, e.victim FROM events e JOIN kill_credit kc ON kc.match_id = e.match_id AND kc.seq = e.seq WHERE e.match_id = 1 AND kc.counts_as_kill = 1 AND e.seq = (SELECT MIN(e2.seq) FROM events e2 JOIN kill_credit k2 ON k2.match_id = e2.match_id AND k2.seq = e2.seq WHERE e2.match_id = e.match_id AND e2.round = e.round AND k2.counts_as_kill = 1)`,
		`INSERT INTO player_streaks (match_id, steam_id, entry_kills, entry_deaths, best_streak) SELECT ps.match_id, ps.steam_id, (SELECT COUNT(*) FROM round_entries re WHERE re.match_id = ps.match_id AND re.first_kill_steam = ps.steam_id), (SELECT COUNT(*) FROM round_entries re WHERE re.match_id = ps.match_id AND re.first_death_steam = ps.steam_id), 0 FROM player_stats ps WHERE ps.match_id = 1`,
		`INSERT INTO utility_events (match_id, seq, round, thrower, kind, damage) VALUES (1, 9001, 1, '` + rateSubject + `', 'he', 40), (1, 9002, 2, '` + rateMate + `', 'he', 25), (1, 9003, 13, '` + rateSubject + `', 'molotov', 30), (1, 9004, 14, '` + rateO1 + `', 'he', 10), (1, 9005, 20, '` + rateO2 + `', 'he', 15)`,
		`INSERT INTO trade_kill_tags (match_id, seq, round, a_steam, b_steam) VALUES (1, 9101, 1, '` + rateSubject + `', '` + rateO1 + `'), (1, 9102, 14, '` + rateMate + `', '` + rateO2 + `'), (1, 9103, 22, '` + rateO1 + `', '` + rateSubject + `')`,
	}
	for _, q := range stmts {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("seed %q: %v", q, err)
		}
	}
	return st
}

// TestMatchSideRatioAndStreakRun runs the per-side ratio and streak metrics on the same fixture: each must
// evaluate and address the player's rounds on each side only (no empty dim).
func TestMatchSideRatioAndStreakRun(t *testing.T) {
	st := sideSumStore(t)
	for _, name := range []string{"match_side_hs_pct", "match_side_entry_rate", "match_side_best_streak"} {
		for key := range runWeaponDuelsSeed(t, st, name) {
			if _, dim, _ := strings.Cut(key, "|"); dim != "ct" && dim != "t" {
				t.Errorf("%s %s: dim %q, want ct or t", name, key, dim)
			}
		}
	}
}

// storeSideBases stores the named match-scope bases, the ones a side metric reads through metric().
func storeSideBases(t *testing.T, st *store.Store, names ...string) {
	t.Helper()
	for _, name := range names {
		def, err := st.GetMetricByName(name)
		if err != nil {
			t.Fatalf("GetMetricByName %s: %v", name, err)
		}
		if err := RunRaw(t.Context(), st, def.ID, def.Version, def.RunExpr, store.RawScope{MatchID: 1}); err != nil {
			t.Fatalf("RunRaw(%s): %v", name, err)
		}
	}
}
