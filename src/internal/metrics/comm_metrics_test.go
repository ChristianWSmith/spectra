package metrics

import (
	"database/sql"
	"fmt"
	"math"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/store"
)

// The communication metrics fixture (WORKING-DOC Part 12). Hand-computed; the numbers are
// worked out in the comments and pinned below. Talk time is chunks x 0.01 s.
//
// Players: S, A, E (team a), C, D, Z (team b), and bot B (team a, never counted).
// A match with no comm_segments row for a player is a silent player.
//
//	match 1 (de_comm, present): rounds 1-2 S/A/B ct, C/D/Z t; rounds 3-4 switched; E in rounds 3-4 only.
//	  R1: S 1000-1100 c8, A 1050-1200 c10, D 1000-1100 c4, C 1060-1300 c5, B 1000-1100 c20 (bot)
//	  R2: S 2000-2100 c6, A 2100-2150 c2, C 2050-2080 c3
//	  R3: S 3000-3200 c12, A 3050-3300 c5, E 3100-3150 c3, C 3050-3100 c5
//	  R4: S 4000-4100 c9, A 4000-4050 c7, E 4095-4200 c6
//	  Z is silent in every round (true zero).
//	match 2 (de_comm, absent): players and rounds, no segments. No data.
//	match 3 (de_comm, unknown): players, rounds, and a stray S segment that must not count. No data.
//	match 4 (de_comm, present): R1 S ct, A ct, C t, D t; R2 switched. S 100-200 c4 and A 150-300 c6 in R1; S 100-150 c2 in R2.
//	  C and D silent (zero call-outs, zero talk, share no data: the team spoke for 0 s).
//	match 5 (de_other, present): S ct in R1, S 100-200 c10. Other map, must not reach de_comm pools.
//
// Team talk chunks per round: R1 a=18 (S8+A10), b=9; R2 a=8, b=3; R3 a=20, b=5; R4 a=22, b=0.
//
// Match 1 per player (rounds, ct/t rounds, chunks, ct/t chunks, team chunks, calls, over):
//
//	S: 4 (2/2), 35 (14/21), 68, 4 calls, 0 over. talk .35, per round .0875, ct .07, t .105, share 35/68, cpr 1, len .0875, over 0.
//	A: 4 (2/2), 24 (12/12), 68, 4 calls, 2 over. talk .24, per round .06, ct .06, t .06, share 24/68, cpr 1, len .06, over .5.
//	E: 2 (0/2), 9 (0/9), 42, 2 calls, 2 over. talk .09, per round .045, ct no data (no CT round), t .045, share 9/42, over 1.
//	C: 4 (2/2), 13 (5/8), 17, 3 calls, 1 over (D running at its R1 start). talk .13, per round .0325, ct .025, t .04, share 13/17, cpr .75, len 13/300, over 1/3.
//	D: 4 (2/2), 4 (0/4), 17, 1 call, 0 over. talk .04, per round .01, ct 0 (true zero), t .02, share 4/17, cpr .25, len .04, over 0.
//	Z: 4 (2/2), 0, 17, 0 calls. talk 0, per round 0, ct 0, t 0, share 0 (team talk 17), cpr 0, len no data, over no data.
//
// Match 4 per player:
//
//	S: 2 (1/1), 6 (4/2), 12, 2 calls, 0 over. talk .06, per round .03, ct .04, t .02, share .5, cpr 1, len .03, over 0.
//	A: 2 (1/1), 6 (6/0), 12, 1 call, 1 over. talk .06, per round .03, ct .06, t 0, share .5, cpr .5, len .06, over 1.
//	C, D: 2 rounds, silent. talk 0, per round 0, share no data, len no data, over no data.
//
// Career (readable matches only): S over matches 1, 4, 5: talk .51, rounds 7 (4 CT chunks .28 over 4 CT rounds, T .23 over 3),
// team talk .90, calls 7, over 0. A over matches 1, 4: talk .30, rounds 6 (ct .18/3, t .12/3), team .80, calls 5, over 3.
// Z over match 1 only: talk 0, rounds 4, team 17, calls 0.
//
// Map de_comm (matches 1 and 4 only; players human): talk .97 over 30 player rounds (.032333),
// CT .41 over 14 (.029286), T .56 over 16 (.035), 17 call-outs (.566667 per round), length .97/17,
// over 6/17. Readable matches 2 of the 4 ready matches. Map de_other: talk .10 over 1 round.
const (
	commS = "76561198000000101"
	commA = "76561198000000102"
	commE = "76561198000000103"
	commC = "76561198000000104"
	commD = "76561198000000105"
	commZ = "76561198000000106"
	commB = "76561198000000107" // bot
	commF = "76561198000000108" // match 6 only (de_events): team a
	commG = "76561198000000109" // match 6 only (de_events): team b
)

type commSeg struct {
	match, round int
	who          string
	start, end   int
	chunks       int
}

type commRound struct {
	match, round int
	who, side    string
	team         string
}

// seedCommFixture writes the fixture above with plain inserts in one transaction.
func seedCommFixture(t *testing.T, path string) {
	t.Helper()
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatalf("open seed conn: %v", err)
	}
	defer func() { _ = db.Close() }()
	tx, err := db.Begin()
	if err != nil {
		t.Fatalf("seed begin: %v", err)
	}
	defer func() { _ = tx.Rollback() }()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := tx.Exec(q, args...); err != nil {
			t.Fatalf("seed %q: %v", q, err)
		}
	}
	type mt struct {
		id          int
		mapName     string
		status      string // voice: present, absent or unknown
		matchStatus string
	}
	matches := []mt{
		{1, "de_comm", "present", "ready"},
		{2, "de_comm", "absent", "ready"},
		{3, "de_comm", "unknown", "ready"},
		{4, "de_comm", "present", "ready"},
		{5, "de_other", "present", "ready"},
		{6, "de_events", "present", "ready"},
	}
	for _, m := range matches {
		exec(`INSERT INTO matches (id, path, sha256, size, map, status, side_switches) VALUES (?, ?, ?, 1024, ?, ?, 0)`,
			m.id, fmt.Sprintf("comm%d.dem", m.id), fmt.Sprintf("comm-sha-%d", m.id), m.mapName, m.matchStatus)
		exec(`INSERT INTO match_voice (match_id, status) VALUES (?, ?)`, m.id, m.status)
	}
	// Roster: the bot (B) is on team a in match 1 only.
	roster := map[int][]struct {
		who string
		bot int
	}{
		1: {{commS, 0}, {commA, 0}, {commE, 0}, {commB, 1}, {commC, 0}, {commD, 0}, {commZ, 0}},
		2: {{commS, 0}, {commA, 0}, {commC, 0}, {commD, 0}},
		3: {{commS, 0}, {commA, 0}, {commC, 0}, {commD, 0}},
		4: {{commS, 0}, {commA, 0}, {commC, 0}, {commD, 0}},
		5: {{commS, 0}},
		6: {{commF, 0}, {commG, 0}},
	}
	for _, m := range matches {
		for _, p := range roster[m.id] {
			exec(`INSERT INTO players (match_id, steam_id, name, is_bot, side) VALUES (?, ?, ?, ?, '')`, m.id, p.who, p.who, p.bot)
		}
	}
	// Sides and team keys per round (round_player_sides.team is the team key, stable across the switch).
	rows := []commRound{}
	add := func(mid, r int, who, side, team string) { rows = append(rows, commRound{mid, r, who, side, team}) }
	// match 1: rounds 1-2 CT for S, A, B; rounds 3-4 switched; E in rounds 3-4.
	for r := 1; r <= 4; r++ {
		sa := "ct"
		sb := "t"
		if r >= 3 {
			sa, sb = "t", "ct"
		}
		add(1, r, commS, sa, "a")
		add(1, r, commA, sa, "a")
		add(1, r, commB, sa, "a")
		add(1, r, commC, sb, "b")
		add(1, r, commD, sb, "b")
		add(1, r, commZ, sb, "b")
		if r >= 3 {
			add(1, r, commE, sa, "a")
		}
	}
	// matches 2, 3: rounds 1-2 (S, A ct; C, D t in round 1, switched in round 2).
	// matches 4: same shape as match 1's first two rounds, S and A on team a.
	for _, mid := range []int{2, 3, 4} {
		for r := 1; r <= 2; r++ {
			sa, sb := "ct", "t"
			if r == 2 {
				sa, sb = "t", "ct"
			}
			add(mid, r, commS, sa, "a")
			add(mid, r, commA, sa, "a")
			add(mid, r, commC, sb, "b")
			add(mid, r, commD, sb, "b")
		}
	}
	add(5, 1, commS, "ct", "a")
	add(6, 1, commF, "ct", "a")
	add(6, 1, commG, "t", "b")
	add(6, 2, commF, "t", "a")
	add(6, 2, commG, "ct", "b")
	for _, r := range rows {
		exec(`INSERT OR IGNORE INTO rounds (match_id, number, winner) VALUES (?, ?, 'ct')`, r.match, r.round)
		exec(`INSERT INTO round_player_sides (match_id, round, steam_id, side, team) VALUES (?, ?, ?, ?, ?)`,
			r.match, r.round, r.who, r.side, r.team)
	}
	seedEventFixture(t, exec)
	segs := []commSeg{
		{1, 1, commS, 1000, 1100, 8}, {1, 1, commA, 1050, 1200, 10}, {1, 1, commD, 1000, 1100, 4},
		{1, 1, commC, 1060, 1300, 5}, {1, 1, commB, 1000, 1100, 20},
		{1, 2, commS, 2000, 2100, 6}, {1, 2, commA, 2100, 2150, 2}, {1, 2, commC, 2050, 2080, 3},
		{1, 3, commS, 3000, 3200, 12}, {1, 3, commA, 3050, 3300, 5}, {1, 3, commE, 3100, 3150, 3}, {1, 3, commC, 3050, 3100, 5},
		{1, 4, commS, 4000, 4100, 9}, {1, 4, commA, 4000, 4050, 7}, {1, 4, commE, 4095, 4200, 6},
		{3, 1, commS, 100, 200, 10},
		{4, 1, commS, 100, 200, 4}, {4, 1, commA, 150, 300, 6}, {4, 2, commS, 100, 150, 2},
		{5, 1, commS, 100, 200, 10},
	}
	for _, s := range segs {
		exec(`INSERT INTO comm_segments (match_id, round, steam_id, start_tick, end_tick, chunk_count, pos_status) VALUES (?, ?, ?, ?, ?, ?, 'no_sample')`,
			s.match, s.round, s.who, s.start, s.end, s.chunks)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("seed commit: %v", err)
	}
}

// Match 6 (de_events, present, 64 tick): the zone and event fixture. Freeze time ends at tick
// 1000 in round 1 and at 4500 in round 2. Rounds 1 and 2 hold these events (kills count only
// when counts_as_kill is set; the window is 5 s = 320 ticks either side):
//
//	R1: kill 2000 (F->G), kill 2500 (G->F), plant 3000. First blood = 2000.
//	R2: kill 4900 (G->F, not counted: team kill), kill 5000 (G->F). First blood = 5000.
//	F R1: 500 c8 zone A (freeze time, left out); 1800 c10 zone A (kill and first blood);
//	      2600 c4 zone B (kill); 2800 c6 no zone (dead; kill and plant).
//	G R1: 1990 c2 zone B (kill and first blood).
//	G R2: 4650 c3 zone A (near nothing); 4950 c5 zone A (kill and first blood); 5400 c7 zone B (near nothing).
//
// Zone talk (live talk only): F A .10, B .04, no zone .06; G B .09 (c2 + c7), A .08 (c3 + c5).
// Call-outs by zone: F one each; G B 2, A 2.
// Talk around events: F kill .20, plant .06, first_blood .10; G kill .07, first_blood .07.
func seedEventFixture(t *testing.T, exec func(q string, args ...any)) {
	t.Helper()
	exec(`UPDATE matches SET tick_rate = 64 WHERE id = 6`)
	exec(`UPDATE rounds SET freeze_end_tick = 1000 WHERE match_id = 6 AND number = 1`)
	exec(`UPDATE rounds SET freeze_end_tick = 4500 WHERE match_id = 6 AND number = 2`)
	type ev struct {
		seq, tick, round int
		kind             string
		att, vic         string
		counts           int
	}
	for _, e := range []ev{
		{1, 2000, 1, "kill", commF, commG, 1},
		{2, 2500, 1, "kill", commG, commF, 1},
		{3, 3000, 1, "bomb_plant", commF, "", 0},
		{4, 4900, 2, "kill", commG, commF, 0},
		{5, 5000, 2, "kill", commG, commF, 1},
	} {
		exec(`INSERT INTO events (match_id, seq, tick, observed_round, round, kind, attacker, victim) VALUES (6, ?, ?, ?, ?, ?, ?, ?)`,
			e.seq, e.tick, e.round, e.round, e.kind, e.att, e.vic)
		if e.kind == "kill" {
			exec(`INSERT INTO kill_credit (match_id, seq, counts_as_kill, team_kill, counts_as_death, is_leaver_self_kill, assist_kind) VALUES (6, ?, ?, 0, 1, 0, '')`,
				e.seq, e.counts)
		}
	}
	type sg struct {
		round      int
		who        string
		start, end int
		chunks     int
		zone       any // nil = no zone
	}
	for _, g := range []sg{
		{1, commF, 500, 550, 8, "A"},
		{1, commF, 1800, 1850, 10, "A"},
		{1, commF, 2600, 2650, 4, "B"},
		{1, commF, 2800, 2850, 6, nil},
		{1, commG, 1990, 2040, 2, "B"},
		{2, commG, 4650, 4700, 3, "A"},
		{2, commG, 4950, 5000, 5, "A"},
		{2, commG, 5400, 5450, 7, "B"},
	} {
		pos := "no_sample"
		if g.zone != nil {
			pos = "sampled"
		}
		exec(`INSERT INTO comm_segments (match_id, round, steam_id, start_tick, end_tick, chunk_count, pos_status, anchor_zone) VALUES (6, ?, ?, ?, ?, ?, ?, ?)`,
			g.round, g.who, g.start, g.end, g.chunks, pos, g.zone)
	}
}

// commFixtureStore opens a fresh store on the fixture, stamps its matches and computes every
// stored value (the upstream match rows the career and map pools read).
func commFixtureStore(t *testing.T) *store.Store {
	t.Helper()
	st, _ := commFixtureAt(t)
	return st
}

// commFixtureAt is commFixtureStore that also returns the database path, for a test that
// writes a stamp beside the store.
func commFixtureAt(t *testing.T) (*store.Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "comm.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() {
		_ = st.CloseRO()
		_ = st.Close()
	})
	seedCommFixture(t, path)
	stampSeededMatches(t, st, path)
	if err := eagerAll(t.Context(), st); err != nil {
		t.Fatalf("eagerAll: %v", err)
	}
	return st, path
}

// TestCommValuesGoBehindWhenTalkSegmentsRederive: the comm values touch comm_segments, so their
// freshness is the CommSegments stamp. A re-derive that moves the stamp (a silence threshold
// change publishes a new fingerprint) makes the affected match behind and no other match.
func TestCommValuesGoBehindWhenTalkSegmentsRederive(t *testing.T) {
	st, path := commFixtureAt(t)
	name := "match_comm_talk_seconds"
	{
		def, err := st.GetMetricByName(name)
		if err != nil {
			t.Fatalf("GetMetricByName(%s): %v", name, err)
		}
		g, gperr, err := GateSQL(def.RunExpr, rawExists(st), rawSuppliedFor(store.RawScope{MatchID: 1}))
		if err != nil || gperr != nil {
			t.Fatalf("gate %s: %v %v", name, err, gperr)
		}
		fresh := func(mid int64) bool {
			t.Helper()
			ok, err := st.UnitFresh(def.ID, def.Version, g.Touched, store.RawScope{MatchID: mid})
			if err != nil {
				t.Fatalf("UnitFresh(%s, match %d): %v", name, mid, err)
			}
			return ok
		}
		if !fresh(1) || !fresh(4) {
			t.Fatalf("%s not fresh after its sweep (match 1 %v, match 4 %v)", name, fresh(1), fresh(4))
		}
		db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)")
		if err != nil {
			t.Fatalf("open: %v", err)
		}
		if _, err := db.Exec(`UPDATE match_derivation_stamps SET input_hash = 'rederived' WHERE match_id = 1 AND derivation = 'CommSegments'`); err != nil {
			t.Fatalf("restamp: %v", err)
		}
		_ = db.Close()
		if fresh(1) {
			t.Errorf("%s: match 1 still fresh after CommSegments re-derived", name)
		}
		if !fresh(4) {
			t.Errorf("%s: match 4 went behind though its CommSegments stamp did not move", name)
		}
	}
}

// commPreview runs one metric's stored expression for a scope, the way the read gate's
// statement runs: metric references resolve to the stored values, and the scope binds
// are supplied. It returns the rows keyed by subject_key|dim.
func commPreview(t *testing.T, st *store.Store, name string, rs store.RawScope) map[string]*float64 {
	t.Helper()
	def, err := st.GetMetricByName(name)
	if err != nil {
		t.Fatalf("GetMetricByName(%s): %v", name, err)
	}
	g, gperr, err := GateSQL(def.RunExpr, rawExists(st), rawSuppliedFor(rs))
	if err != nil {
		t.Fatalf("gate %s: %v", name, err)
	}
	if gperr != nil {
		t.Fatalf("gate %s (%+v): %s", name, rs, gperr.Message)
	}
	var args []any
	for _, b := range g.Binds {
		switch b {
		case rawBindMatch:
			args = append(args, sql.Named("match_id", rs.MatchID))
		case rawBindSteam:
			args = append(args, sql.Named("steam_id", rs.SteamID))
		case rawBindMapName:
			args = append(args, sql.Named("map_name", rs.Map))
		}
	}
	q, _, rerr := rewriteRawRefsBound(def.RunExpr, g, nil)
	if rerr != nil {
		t.Fatalf("rewrite %s: %v", name, rerr)
	}
	res, err := st.QueryMetric(t.Context(), q, args)
	if err != nil {
		t.Fatalf("run %s (%+v): %v", name, rs, err)
	}
	rows, err := rawResultRows(res)
	if err != nil {
		t.Fatalf("result %s (%+v): %v", name, rs, err)
	}
	out := map[string]*float64{}
	for _, r := range rows {
		key := r.SubjectKey + "|" + r.Dim
		if _, dup := out[key]; dup {
			t.Fatalf("%s (%+v): duplicate row %q", name, rs, key)
		}
		out[key] = r.Value
	}
	return out
}

// commWant is one expected cell: nil means no data (no row, or a NULL value).
func commWant(t *testing.T, name string, rs store.RawScope, subject string, want *float64, got map[string]*float64) {
	t.Helper()
	v, ok := got[subject+"|"]
	if want == nil {
		if ok && v != nil {
			t.Errorf("%s %+v %s: got %v, want no data", name, rs, subject, *v)
		}
		return
	}
	if !ok || v == nil {
		t.Errorf("%s %+v %s: no data, want %v", name, rs, subject, *want)
		return
	}
	if math.Abs(*v-*want) > 1e-9 {
		t.Errorf("%s %+v %s: got %.9f, want %.9f", name, rs, subject, *v, *want)
	}
}

func cf(v float64) *float64 { return &v }

// TestCommMatchValues pins the per-player match metrics on the readable matches, the
// silent player, zero call-outs, the side split and the team share.
func TestCommMatchValues(t *testing.T) {
	st := commFixtureStore(t)
	type cell struct {
		talk, perRound, ct, t, share, calls, callsPerRound, length, over *float64
	}
	// Match 1: the numbers in the fixture header.
	m1 := map[string]cell{
		commS: {cf(0.35), cf(0.0875), cf(0.07), cf(0.105), cf(35.0 / 68), cf(4), cf(1), cf(0.0875), cf(0)},
		commA: {cf(0.24), cf(0.06), cf(0.06), cf(0.06), cf(24.0 / 68), cf(4), cf(1), cf(0.06), cf(0.5)},
		commE: {cf(0.09), cf(0.045), nil, cf(0.045), cf(9.0 / 42), cf(2), cf(1), cf(0.045), cf(1)},
		commC: {cf(0.13), cf(0.0325), cf(0.025), cf(0.04), cf(13.0 / 17), cf(3), cf(0.75), cf(0.13 / 3), cf(1.0 / 3)},
		commD: {cf(0.04), cf(0.01), cf(0), cf(0.02), cf(4.0 / 17), cf(1), cf(0.25), cf(0.04), cf(0)},
		commZ: {cf(0), cf(0), cf(0), cf(0), cf(0), cf(0), cf(0), nil, nil},
	}
	// Match 4: C and D are silent; their team spoke 0 s, so the share has no data.
	m4 := map[string]cell{
		commS: {cf(0.06), cf(0.03), cf(0.04), cf(0.02), cf(0.5), cf(2), cf(1), cf(0.03), cf(0)},
		commA: {cf(0.06), cf(0.03), cf(0.06), cf(0), cf(0.5), cf(1), cf(0.5), cf(0.06), cf(1)},
		commC: {cf(0), cf(0), cf(0), cf(0), nil, cf(0), cf(0), nil, nil},
		commD: {cf(0), cf(0), cf(0), cf(0), nil, cf(0), cf(0), nil, nil},
	}
	check := func(mid int64, want map[string]cell) {
		rs := store.RawScope{MatchID: mid}
		talk := commPreview(t, st, "match_comm_talk_seconds", rs)
		perRound := commPreview(t, st, "match_comm_talk_per_round", rs)
		ct := commPreview(t, st, "match_comm_talk_per_round_ct", rs)
		tt := commPreview(t, st, "match_comm_talk_per_round_t", rs)
		share := commPreview(t, st, "match_comm_share_of_team_talk", rs)
		calls := commPreview(t, st, "match_comm_callouts", rs)
		cpr := commPreview(t, st, "match_comm_callouts_per_round", rs)
		length := commPreview(t, st, "match_comm_callout_seconds", rs)
		over := commPreview(t, st, "match_comm_talk_over_teammates", rs)
		for who, c := range want {
			commWant(t, "talk", rs, who, c.talk, talk)
			commWant(t, "talk per round", rs, who, c.perRound, perRound)
			commWant(t, "talk per CT round", rs, who, c.ct, ct)
			commWant(t, "talk per T round", rs, who, c.t, tt)
			commWant(t, "share", rs, who, c.share, share)
			commWant(t, "call-outs", rs, who, c.calls, calls)
			commWant(t, "call-outs per round", rs, who, c.callsPerRound, cpr)
			commWant(t, "call-out length", rs, who, c.length, length)
			commWant(t, "talking over teammates", rs, who, c.over, over)
		}
		// The bot never has a row, in any readable match.
		for _, m := range []map[string]*float64{talk, calls} {
			if _, ok := m[commB+"|"]; ok {
				t.Errorf("match %d: bot has a row", mid)
			}
		}
	}
	check(1, m1)
	check(4, m4)
}

// TestCommUnreadableMatchesHaveNoRows: an absent or unknown match is no data, so it has no
// row at all for any player, and a stray segment in it does not count.
func TestCommUnreadableMatchesHaveNoRows(t *testing.T) {
	st := commFixtureStore(t)
	for _, mid := range []int64{2, 3} {
		rs := store.RawScope{MatchID: mid}
		for _, name := range []string{"match_comm_talk_seconds", "match_comm_callouts", "match_comm_rounds", "match_comm_talk_over_teammates",
			"match_comm_zone_talk_seconds", "match_comm_zone_callouts", "match_comm_event_talk_seconds",
			"match_comm_freeze_talk_seconds", "match_comm_after_death_talk_seconds"} {
			if got := commPreview(t, st, name, rs); len(got) != 0 {
				t.Errorf("%s match %d: %d rows, want none", name, mid, len(got))
			}
		}
	}
}

// TestCommCareerPooling: career figures are pooled sums over readable matches, the absent and
// unknown matches are left out of numerator and denominator, and the talk-over share is a count.
func TestCommCareerPooling(t *testing.T) {
	st := commFixtureStore(t)
	// S: talk .51 over 7 rounds (ct .28 / 4, t .23 / 3), team talk .90, calls 7, over 0, readable matches 3.
	want := map[string]map[string]*float64{
		"career_comm_talk_per_round":      {commS: cf(0.51 / 7), commA: cf(0.30 / 6), commZ: cf(0)},
		"career_comm_talk_per_round_ct":   {commS: cf(0.28 / 4), commA: cf(0.18 / 3), commZ: cf(0)},
		"career_comm_talk_per_round_t":    {commS: cf(0.23 / 3), commA: cf(0.12 / 3), commZ: cf(0)},
		"career_comm_share_of_team_talk":  {commS: cf(0.51 / 0.90), commA: cf(0.30 / 0.80), commZ: cf(0)},
		"career_comm_callouts_per_round":  {commS: cf(1), commA: cf(5.0 / 6), commZ: cf(0)},
		"career_comm_callout_seconds":     {commS: cf(0.51 / 7), commA: cf(0.30 / 5), commZ: nil},
		"career_comm_talk_over_teammates": {commS: cf(0), commA: cf(0.6), commZ: nil},
		"career_comm_readable_matches":    {commS: cf(3), commA: cf(2), commZ: cf(1)},
	}
	for name, cells := range want {
		for who, w := range cells {
			rs := store.RawScope{SteamID: who}
			commWant(t, name, rs, who, w, commPreview(t, st, name, rs))
		}
	}
}

// TestCommMapPooling: the map figures pool the human player-rounds of the readable matches on
// that map only, and the basis counts its readable matches.
func TestCommMapPooling(t *testing.T) {
	st := commFixtureStore(t)
	rs := store.RawScope{Map: "de_comm"}
	want := map[string]*float64{
		"map_comm_talk_per_round":      cf(0.97 / 30),
		"map_comm_talk_per_round_ct":   cf(0.41 / 14),
		"map_comm_talk_per_round_t":    cf(0.56 / 16),
		"map_comm_callouts_per_round":  cf(17.0 / 30),
		"map_comm_callout_seconds":     cf(0.97 / 17),
		"map_comm_talk_over_teammates": cf(6.0 / 17),
		"map_comm_readable_matches":    cf(2),
	}
	for name, w := range want {
		commWant(t, name, rs, "", w, commPreview(t, st, name, rs))
	}
	other := store.RawScope{Map: "de_other"}
	commWant(t, "map_comm_talk_per_round", other, "", cf(0.10), commPreview(t, st, "map_comm_talk_per_round", other))
	commWant(t, "map_comm_readable_matches", other, "", cf(1), commPreview(t, st, "map_comm_readable_matches", other))
}

// TestCommFreezeAndAfterDeathTalk pins match 6: F dies at 2500 in round 1 and at 4900 in round 2;
// G dies at 2000 in round 1 and never in round 2. F's freeze-time talk is the 500 segment (.08),
// F's after-death talk is the 2600 and 2800 segments (.10): the 1800 segment starts before the
// death, and G has no death in round 2, so G reads a true 0 on both measures (a row, not no data).
// Per round, the map pools its four player-rounds: freeze .08 / 4, after-death .10 / 4.
func TestCommFreezeAndAfterDeathTalk(t *testing.T) {
	st := commFixtureStore(t)
	rs := store.RawScope{MatchID: 6}
	freeze := commPreview(t, st, "match_comm_freeze_talk_seconds", rs)
	dead := commPreview(t, st, "match_comm_after_death_talk_seconds", rs)
	commWant(t, "freeze talk", rs, commF, cf(0.08), freeze)
	commWant(t, "freeze talk", rs, commG, cf(0), freeze)
	commWant(t, "after-death talk", rs, commF, cf(0.10), dead)
	commWant(t, "after-death talk", rs, commG, cf(0), dead)

	career := store.RawScope{SteamID: commF}
	commWant(t, "career freeze per round", career, commF, cf(0.08/2), commPreview(t, st, "career_comm_freeze_talk_per_round", career))
	commWant(t, "career after-death per round", career, commF, cf(0.10/2), commPreview(t, st, "career_comm_after_death_talk_per_round", career))
	gCareer := store.RawScope{SteamID: commG}
	commWant(t, "career freeze per round", gCareer, commG, cf(0), commPreview(t, st, "career_comm_freeze_talk_per_round", gCareer))

	mapRS := store.RawScope{Map: "de_events"}
	commWant(t, "map freeze per round", mapRS, "", cf(0.08/4), commPreview(t, st, "map_comm_freeze_talk_per_round", mapRS))
	commWant(t, "map after-death per round", mapRS, "", cf(0.10/4), commPreview(t, st, "map_comm_after_death_talk_per_round", mapRS))
}

// TestCommTalkOverStartRules pins the talk-over rule on the fixture's call-outs, one by one:
// A in R1 starts inside S's call-out (over); A in R2 starts exactly at S's end (not over);
// A in R4 starts at the same tick as S (not over); E in R3 starts while S and A both talk
// (over, counted once); E in R4 starts inside S's call-out (over); C in R1 starts while the
// enemy D talks (over, same team as D, not S); D in R1 starts at the same tick as S but on the
// other team (not over); S never starts during a teammate's call-out.
func TestCommTalkOverStartRules(t *testing.T) {
	st := commFixtureStore(t)
	rs := store.RawScope{MatchID: 1}
	over := commPreview(t, st, "match_comm_callouts_over", rs)
	calls := commPreview(t, st, "match_comm_callouts", rs)
	for who, w := range map[string]float64{commS: 0, commA: 2, commE: 2, commC: 1, commD: 0} {
		commWant(t, "match_comm_callouts_over", rs, who, cf(w), over)
	}
	commWant(t, "match_comm_callouts", rs, commE, cf(2), calls)
}

// TestCommBuiltinsAreSeeded names the comm family: each must be a seeded builtin.
func TestCommBuiltinsAreSeeded(t *testing.T) {
	st := commFixtureStore(t)
	for _, name := range commBuiltinNames {
		if _, err := st.GetMetricByName(name); err != nil {
			t.Errorf("builtin %s: %v", name, err)
		}
	}
}

// commBuiltinNames is the communication family (schema.sql, the comm block).
var commBuiltinNames = []string{
	"match_comm_rounds", "match_comm_rounds_ct", "match_comm_rounds_t",
	"match_comm_talk_seconds", "match_comm_talk_ct_seconds", "match_comm_talk_t_seconds",
	"match_comm_team_talk_seconds", "match_comm_callouts", "match_comm_callouts_over",
	"match_comm_talk_per_round", "match_comm_talk_per_round_ct", "match_comm_talk_per_round_t",
	"match_comm_share_of_team_talk", "match_comm_callouts_per_round", "match_comm_callout_seconds",
	"match_comm_talk_over_teammates",
	"match_comm_freeze_talk_seconds", "match_comm_after_death_talk_seconds",
	"career_comm_talk_per_round", "career_comm_talk_per_round_ct", "career_comm_talk_per_round_t",
	"career_comm_share_of_team_talk", "career_comm_callouts_per_round", "career_comm_callout_seconds",
	"career_comm_talk_over_teammates", "career_comm_readable_matches",
	"career_comm_freeze_talk_per_round", "career_comm_after_death_talk_per_round",
	"map_comm_talk_per_round", "map_comm_talk_per_round_ct", "map_comm_talk_per_round_t",
	"map_comm_callouts_per_round", "map_comm_callout_seconds", "map_comm_talk_over_teammates",
	"map_comm_readable_matches",
	"map_comm_freeze_talk_per_round", "map_comm_after_death_talk_per_round",
	"match_comm_zone_talk_seconds", "match_comm_zone_callouts", "match_comm_event_talk_seconds",
	"career_comm_zone_talk_seconds", "career_comm_zone_callouts", "career_comm_event_talk_seconds",
	"map_comm_zone_talk_seconds", "map_comm_zone_callouts", "map_comm_event_talk_seconds",
}

// commDimWant is one expected cell keyed by subject and dim (the zone or the event). nil means
// no row, or a NULL value.
func commDimWant(t *testing.T, name string, rs store.RawScope, subject, dim string, want *float64, got map[string]*float64) {
	t.Helper()
	v, ok := got[subject+"|"+dim]
	if want == nil {
		if ok && v != nil {
			t.Errorf("%s %+v %s/%q: got %v, want no row", name, rs, subject, dim, *v)
		}
		return
	}
	if !ok || v == nil {
		t.Errorf("%s %+v %s/%q: no row, want %v", name, rs, subject, dim, *want)
		return
	}
	if math.Abs(*v-*want) > 1e-9 {
		t.Errorf("%s %+v %s/%q: got %.9f, want %.9f", name, rs, subject, dim, *v, *want)
	}
}

// TestCommZoneAndEventTalk pins the zone and event talk on match 6: the anchor zone of each
// live segment, the no-zone bucket kept (not dropped), freeze-time talk left out, the event
// window edges (the call-out start, the window, the counted kills only, the first blood of a
// round), and the same figures pooled on career and map.
func TestCommZoneAndEventTalk(t *testing.T) {
	st := commFixtureStore(t)
	rs := store.RawScope{MatchID: 6}
	f := func(v float64) *float64 { return &v }
	zoneTalk := commPreview(t, st, "match_comm_zone_talk_seconds", rs)
	commDimWant(t, "zone talk", rs, commF, "A", f(0.10), zoneTalk)
	commDimWant(t, "zone talk", rs, commF, "B", f(0.04), zoneTalk)
	commDimWant(t, "zone talk", rs, commF, "", f(0.06), zoneTalk)
	commDimWant(t, "zone talk", rs, commG, "B", f(0.09), zoneTalk)
	commDimWant(t, "zone talk", rs, commG, "A", f(0.08), zoneTalk)
	zoneCalls := commPreview(t, st, "match_comm_zone_callouts", rs)
	commDimWant(t, "zone call-outs", rs, commF, "A", f(1), zoneCalls)
	commDimWant(t, "zone call-outs", rs, commF, "B", f(1), zoneCalls)
	commDimWant(t, "zone call-outs", rs, commF, "", f(1), zoneCalls)
	commDimWant(t, "zone call-outs", rs, commG, "B", f(2), zoneCalls)
	commDimWant(t, "zone call-outs", rs, commG, "A", f(2), zoneCalls)

	event := commPreview(t, st, "match_comm_event_talk_seconds", rs)
	commDimWant(t, "event talk", rs, commF, "kill", f(0.20), event)
	commDimWant(t, "event talk", rs, commF, "plant", f(0.06), event)
	commDimWant(t, "event talk", rs, commF, "first_blood", f(0.10), event)
	commDimWant(t, "event talk", rs, commG, "kill", f(0.07), event)
	commDimWant(t, "event talk", rs, commG, "first_blood", f(0.07), event)
	commDimWant(t, "event talk", rs, commG, "plant", nil, event)

	// Career and map pool the same rows (both players appear only in match 6).
	career := store.RawScope{SteamID: commF}
	careerZone := commPreview(t, st, "career_comm_zone_talk_seconds", career)
	commDimWant(t, "career zone talk", career, commF, "A", f(0.10), careerZone)
	commDimWant(t, "career zone talk", career, commF, "", f(0.06), careerZone)
	careerEvent := commPreview(t, st, "career_comm_event_talk_seconds", career)
	commDimWant(t, "career event talk", career, commF, "kill", f(0.20), careerEvent)
	mapRS := store.RawScope{Map: "de_events"}
	mapZone := commPreview(t, st, "map_comm_zone_talk_seconds", mapRS)
	commDimWant(t, "map zone talk", mapRS, commG, "B", f(0.09), mapZone)
	mapEvent := commPreview(t, st, "map_comm_event_talk_seconds", mapRS)
	commDimWant(t, "map event talk", mapRS, commF, "first_blood", f(0.10), mapEvent)
	commDimWant(t, "map event talk", mapRS, commG, "first_blood", f(0.07), mapEvent)
	mapCalls := commPreview(t, st, "map_comm_zone_callouts", mapRS)
	commDimWant(t, "map zone call-outs", mapRS, commG, "A", f(2), mapCalls)
}

// TestCommEventTalkNeedsTickRate: the event window is a tick count from the match's tick rate,
// so a match with no recorded rate has no event talk (no data, never a zero window). Zone talk
// does not read the rate and stays.
func TestCommEventTalkNeedsTickRate(t *testing.T) {
	st, path := commFixtureAt(t)
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if _, err := db.Exec(`UPDATE matches SET tick_rate = 0 WHERE id = 6`); err != nil {
		t.Fatalf("clear tick rate: %v", err)
	}
	_ = db.Close()
	rs := store.RawScope{MatchID: 6}
	if got := commPreview(t, st, "match_comm_event_talk_seconds", rs); len(got) != 0 {
		t.Errorf("event talk without a tick rate: %d rows, want none", len(got))
	}
	if got := commPreview(t, st, "match_comm_zone_talk_seconds", rs); len(got) == 0 {
		t.Errorf("zone talk without a tick rate: no rows, want the zone rows")
	}
}
