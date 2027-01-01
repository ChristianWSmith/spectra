package analytics

import (
	"context"
	"database/sql"
	"path/filepath"
	"reflect"
	"sort"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
	"github.com/ChristianWSmith/spectra/internal/writeback"
)

// Clutch equivalence (clutches, Clutches): the Go derivation's rows must equal
// the rows the replaced SQL produced (clutchOracleSQL, the HEAD statement) on a
// fixture covering 1v1 to 1v5, a clutch won by a bomb defuse or explosion or the
// round's end (no final kill), a clutcher's death, a team kill during a clutch,
// a round with no clutch, a leaver's disconnect and every bomb state. The stored
// table must read back the same rows through ClutchRows.

type clEvent struct {
	tick                   int
	kind, attacker, victim string
	assister               string
}

type clRound struct {
	number, start, end int
	winner             string
	equipCT, equipT    int
	sides              map[string]string
	events             []clEvent
}

func clKill(tick int, attacker, victim string) clEvent {
	return clEvent{tick: tick, kind: models.EventKill, attacker: attacker, victim: victim}
}

func clBomb(tick int, kind, who string) clEvent {
	return clEvent{tick: tick, kind: kind, attacker: who}
}

// clFixtureRounds: every row is one counted round (see the test's doc above).
func clFixtureRounds() []clRound {
	ct := func(ids ...string) map[string]string { return clSide("ct", ids...) }
	t := func(ids ...string) map[string]string { return clSide("t", ids...) }
	merge := func(a, b map[string]string) map[string]string {
		out := map[string]string{}
		for k, v := range a {
			out[k] = v
		}
		for k, v := range b {
			out[k] = v
		}
		return out
	}
	return []clRound{
		{number: 1, start: 0, end: 500, winner: "ct", equipCT: 4000, equipT: 3000,
			sides: merge(ct("c1", "c2"), t("t1", "t2", "t3")),
			events: []clEvent{clKill(100, "t1", "c2"), clKill(200, "c1", "t1"),
				clKill(300, "c1", "t2"), clKill(400, "c1", "t3")}},
		{number: 2, start: 0, end: 500, winner: "ct", equipCT: 4000, equipT: 3000,
			sides: merge(t("u1", "u2"), ct("v1", "v2", "v3")),
			events: []clEvent{clBomb(50, models.EventBombDrop, "u1"), clKill(100, "v1", "u2"),
				clKill(200, "v2", "u1")}},
		{number: 3, start: 0, end: 500, winner: "ct", equipCT: 4000, equipT: 3000,
			sides: merge(ct("c1", "c2"), t("t1", "t2", "t3", "t4")),
			events: []clEvent{clBomb(50, models.EventBombPlant, "t1"), clKill(100, "t1", "c2"),
				clBomb(500, models.EventBombDefuse, "c1")}},
		{number: 4, start: 0, end: 700, winner: "t", equipCT: 4000, equipT: 3000,
			sides: merge(t("t1", "t2"), ct("v1", "v2", "v3", "v4", "v5")),
			events: []clEvent{clBomb(20, models.EventBombPlant, "t1"), clBomb(50, models.EventBombExplode, "t1"),
				clKill(100, "v1", "t2")}},
		{number: 5, start: 0, end: 500, winner: "t", equipCT: 4000, equipT: 3000,
			sides: merge(ct("c1", "c2"), t("t1", "t2", "t3")),
			events: []clEvent{clKill(100, "t1", "c2"), clKill(120, "c1", "t1"),
				clKill(150, "t2", "t3"), clKill(200, "t2", "c1")}},
		{number: 6, start: 0, end: 500, winner: "ct", equipCT: 4000, equipT: 3000,
			sides:  merge(ct("c1", "c2", "c3", "c4", "c5"), t("t1", "t2", "t3", "t4", "t5")),
			events: []clEvent{clKill(100, "c1", "t1"), clKill(200, "t2", "c2")}},
		{number: 7, start: 0, end: 500, winner: "ct", equipCT: 4000, equipT: 3000,
			sides: merge(ct("c1", "c2"), t("u1", "u2")),
			events: []clEvent{{tick: 90, kind: models.EventDisconnect, attacker: "u2"},
				clKill(100, "u1", "c2"), clKill(200, "c1", "u1")}},
		{number: 8, start: 0, end: 500, winner: "ct", equipCT: 4000, equipT: 3000,
			sides:  merge(ct("c1", "c2"), t("t1", "t2")),
			events: []clEvent{clKill(100, "t1", "c2"), clKill(150, "c1", "t1"), clKill(180, "c1", "t2")}},
		{number: 9, start: 0, end: 500, winner: "ct", equipCT: 4000, equipT: 3000,
			sides: merge(ct("c1", "c2"), t("t1")),
			events: []clEvent{clBomb(40, models.EventBombPlant, "t1"), clBomb(80, models.EventBombDefuse, "c2"),
				clKill(100, "t1", "c2"), clKill(200, "c1", "t1")}},
		{number: 10, start: 0, end: 500, winner: "ct", equipCT: 4000, equipT: 3000,
			sides:  merge(ct("c1", "c2"), t("t1", "t2")),
			events: []clEvent{clKill(100, "t1", "c2"), clKill(600, "c1", "t2")}},
	}
}

// TestClutchRoundKillsRunPastThePoint pins a 'round' clutch's kill ticks to the
// round's real end, not the point tick: round 10's c1 kills t2 at tick 600,
// after the round's point at 500, and the round (the last one) runs on past it.
func TestClutchRoundKillsRunPastThePoint(t *testing.T) {
	fx := clSeedFixture(t)
	derived := Clutches(fx.evs, fx.credits, fx.sides, fx.infos, fx.players)
	for _, c := range derived {
		if c.Round != 10 {
			continue
		}
		if c.How != "round" || c.Size != 2 || c.KillTicks != "[600]" {
			t.Fatalf("round 10 clutch = %+v, want a 'round' 1v2 with kill_ticks [600]", c)
		}
		return
	}
	t.Fatalf("round 10 has no clutch")
}

func clSide(side string, ids ...string) map[string]string {
	out := map[string]string{}
	for _, id := range ids {
		out[id] = side
	}
	return out
}

// clOut is the comparable column set of one clutch (the oracle's columns).
type clOut struct {
	Round, Size, StartTick, EndTick, Equip int
	SteamID, Side, Name, How, BombState    string
	Won                                    bool
	KillTicks                              string
}

// clFixture is the seeded clutch fixture: the store and the write connection,
// the match, and the derivation inputs (live events, round sides, kill credit,
// rounds, players) the Go derivations read.
type clFixture struct {
	st      *store.Store
	db      *sql.DB
	matchID int64
	evs     []models.Event
	sides   map[int]map[string]string
	credits []models.KillCredit
	infos   []models.RoundInfo
	players []models.PlayerRef
}

// clSeedFixture seeds clFixtureRounds into a fresh store and stores its kill
// credit (the Clutches and AliveCounts derivations' upstream).
func clSeedFixture(t *testing.T) clFixture {
	t.Helper()
	path := filepath.Join(t.TempDir(), "clutch.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	// synchronous(NORMAL): skips the per-commit fsync but still writes the
	// WAL, so SIGKILL stays recoverable (the next open replays it); only
	// power loss loses the last commits, and no test survives that.
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)&_pragma=synchronous(NORMAL)")
	if err != nil {
		t.Fatalf("open write conn: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	matchID, err := st.CreateMatchRow(path, "sha-clutch-equivalence", 1234)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	// One transaction for the whole seed (the metrics.LoadSeed pattern): the
	// seed used to autocommit one statement per row on this ad-hoc
	// connection, and at FULL each of those commits cost one WAL fsync
	// apiece (~150 ms on this disk) — the per-row sync trap
	// killcredit_fixture_test.go documents. One commit for the whole seed,
	// and the deferred rollback keeps the fixture all-or-nothing: a partial
	// fixture is worse than none. The tx commits before any store write
	// below, so the writer never waits on an open seed tx.
	tx, err := db.Begin()
	if err != nil {
		t.Fatalf("seed begin: %v", err)
	}
	defer func() { _ = tx.Rollback() }()
	mustExec := func(q string, args ...any) {
		t.Helper()
		if _, err := tx.Exec(q, args...); err != nil {
			t.Fatalf("exec %q: %v", q, err)
		}
	}
	seq := 0
	seen := map[string]bool{}
	for _, r := range clFixtureRounds() {
		mustExec(`INSERT INTO rounds (match_id, number, winner, start_tick, win_tick, equip_ct, equip_t)
			VALUES (?, ?, ?, ?, ?, ?, ?)`, matchID, r.number, r.winner, r.start, r.end, r.equipCT, r.equipT)
		for sid, side := range r.sides {
			if !seen[sid] {
				seen[sid] = true
				mustExec(`INSERT INTO players (match_id, steam_id, name, side) VALUES (?, ?, ?, ?)`, matchID, sid, "name-"+sid, side)
			}
			mustExec(`INSERT INTO round_player_sides (match_id, round, steam_id, side) VALUES (?, ?, ?, ?)`,
				matchID, r.number, sid, side)
		}
		for _, e := range r.events {
			seq++
			weapon := ""
			if e.kind == models.EventKill {
				weapon = "ak47"
			}
			mustExec(`INSERT INTO events (match_id, seq, tick, round, kind, attacker, victim, assister, weapon, assisted_flash, post_match)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 0, 0)`,
				matchID, seq, e.tick, r.number, e.kind, e.attacker, e.victim, e.assister, weapon)
		}
	}
	// The match's final tick: the latest event or win tick (the fixture carries no demo length).
	mustExec(`UPDATE matches SET duration_ticks = MAX(COALESCE((SELECT MAX(tick) FROM events WHERE match_id = matches.id), 0), COALESCE((SELECT MAX(win_tick) FROM rounds WHERE match_id = matches.id), 0)) WHERE id = ?`, matchID)
	mustExec(`UPDATE rounds SET round_end_tick = COALESCE((SELECT MIN(n.start_tick) FROM rounds n WHERE n.match_id = rounds.match_id AND n.start_tick > rounds.start_tick) - 1, (SELECT m.duration_ticks FROM matches m WHERE m.id = rounds.match_id), 0)`)
	if err := tx.Commit(); err != nil {
		t.Fatalf("seed commit: %v", err)
	}

	rows, err := loadLiveEvents(st, matchID)
	if err != nil {
		t.Fatalf("loadLiveEvents: %v", err)
	}
	evs := make([]models.Event, 0, len(rows))
	for _, r := range rows {
		evs = append(evs, models.EventFromRow(r))
	}
	sides, err := st.GetRoundPlayerSides(matchID)
	if err != nil {
		t.Fatalf("GetRoundPlayerSides: %v", err)
	}
	credits := KillCredit(evs, sides)
	if err := st.WriteDerivation(matchID, "KillCredit", "seed", credits, store.Stamped(store.ReplaceKillCreditTx)); err != nil {
		t.Fatalf("ReplaceKillCredit: %v", err)
	}
	// The write is an op now; the fixture hands consumers a raw connection
	// that bypasses the fence, so settle every pending write before return.
	if err := st.Fence(context.Background(), writeback.AllTables); err != nil {
		t.Fatalf("fence pending writes: %v", err)
	}
	infos, err := st.GetRoundInfos(matchID)
	if err != nil {
		t.Fatalf("GetRoundInfos: %v", err)
	}
	players, err := st.GetPlayerRefs(matchID)
	if err != nil {
		t.Fatalf("GetPlayerRefs: %v", err)
	}
	return clFixture{st: st, db: db, matchID: matchID, evs: evs, sides: sides, credits: credits, infos: infos, players: players}
}

func TestClutchEquivalence(t *testing.T) {
	fx := clSeedFixture(t)
	st, db, matchID := fx.st, fx.db, fx.matchID
	evs, sides, credits, infos, players := fx.evs, fx.sides, fx.credits, fx.infos, fx.players
	derived := Clutches(evs, credits, sides, infos, players)
	if err := st.WriteDerivation(matchID, "Clutches", "seed", derived, store.Stamped(store.ReplaceClutchesTx)); err != nil {
		t.Fatalf("ReplaceClutches: %v", err)
	}
	// The write is an op now; the oracle reads through the raw fixture
	// connection and bypasses the fence, so wait for it.
	if err := st.Fence(context.Background(), writeback.AllTables); err != nil {
		t.Fatalf("fence pending writes: %v", err)
	}

	oracle := queryClutchOracle(t, db, matchID)
	got := make([]clOut, 0, len(derived))
	for _, c := range derived {
		got = append(got, clOut{Round: c.Round, Size: c.Size, StartTick: c.StartTick, EndTick: c.EndTick,
			Equip: c.Equip, SteamID: c.SteamID, Side: c.Side, Name: c.Name, How: c.How, BombState: c.BombState,
			Won: c.Won, KillTicks: c.KillTicks})
	}
	sortClOut(got)
	sortClOut(oracle)
	if !reflect.DeepEqual(got, oracle) {
		t.Fatalf("Go derivation != SQL oracle\n got: %+v\nwant: %+v", got, oracle)
	}

	// The stored table reads back through ClutchRows with the same rows.
	read, err := st.ClutchRows(matchID)
	if err != nil {
		t.Fatalf("ClutchRows: %v", err)
	}
	if len(read) != len(oracle) {
		t.Fatalf("ClutchRows: %d rows, want %d", len(read), len(oracle))
	}
	sortClOut(oracle)
	readOut := make([]clOut, 0, len(read))
	for _, c := range read {
		readOut = append(readOut, clOut{Round: c.Round, Size: c.Size, StartTick: c.StartTick, EndTick: c.EndTick,
			Equip: c.Equip, SteamID: c.SteamID, Name: c.Name, Won: c.Won, KillTicks: c.KillTicks,
			BombState: c.BombState})
	}
	sortClOut(readOut)
	for i, c := range readOut {
		o := oracle[i]
		o.Side, o.How = "", "" // ClutchRows carries neither column
		if c != o {
			t.Fatalf("ClutchRows[%d] = %+v, want %+v", i, c, o)
		}
	}

	// The fixture covers the brief's cases: sizes 1 to 5, every resolution and
	// every bomb state.
	sizes, hows, bombs := map[int]bool{}, map[string]bool{}, map[string]bool{}
	for _, o := range oracle {
		sizes[o.Size] = true
		hows[o.How] = true
		bombs[o.BombState] = true
	}
	for n := 1; n <= 5; n++ {
		if !sizes[n] {
			t.Errorf("fixture has no 1v%d clutch", n)
		}
	}
	for _, h := range []string{"won", "lost", "round"} {
		if !hows[h] {
			t.Errorf("fixture has no %q clutch", h)
		}
	}
	for _, b := range []string{"planted", "exploded", "defused", "dropped", "carried"} {
		if !bombs[b] {
			t.Errorf("fixture has no %q bomb state", b)
		}
	}
}

// sortClOut orders clutches by round, start tick, clutcher and side (the oracle's
// ORDER BY leaves ties open).
func sortClOut(rows []clOut) {
	sort.Slice(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if a.Round != b.Round {
			return a.Round < b.Round
		}
		if a.StartTick != b.StartTick {
			return a.StartTick < b.StartTick
		}
		if a.SteamID != b.SteamID {
			return a.SteamID < b.SteamID
		}
		return a.Side < b.Side
	})
}

// queryClutchOracle runs the HEAD clutch SQL for one match.
func queryClutchOracle(t *testing.T, db *sql.DB, matchID int64) []clOut {
	t.Helper()
	rows, err := db.Query(clutchOracleSQL(), sql.Named("match_id", matchID))
	if err != nil {
		t.Fatalf("clutch oracle: %v", err)
	}
	defer func() { _ = rows.Close() }()
	var out []clOut
	for rows.Next() {
		var c clOut
		var won int
		if err := rows.Scan(&c.Round, &c.Size, &c.SteamID, &c.Side, &c.Name, &c.StartTick, &c.EndTick,
			&c.How, &c.BombState, &c.Equip, &won, &c.KillTicks); err != nil {
			t.Fatalf("scan clutch oracle: %v", err)
		}
		c.Won = won != 0
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("clutch oracle rows: %v", err)
	}
	return out
}
