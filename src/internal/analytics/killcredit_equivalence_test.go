package analytics

import (
	"context"
	"database/sql"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
	"github.com/ChristianWSmith/spectra/internal/writeback"
)

// Kill-credit equivalence (kill_credit, KillCredit): one vector per rule
// edge. The Go rule's per-kill flags are pinned, the stored kill_credit rows
// must equal them, and the Go per-player kills / deaths / assists must equal
// the SQL metrics match_kills / match_deaths / match_assists (their expanded
// run_expr, which read the stored kill_credit flags through the k CTE).
const (
	kcCT1 = "76561198000000001"
	kcCT2 = "76561198000000002"
	kcCT3 = "76561198000000003"
	kcT1  = "76561198000000011"
	kcT2  = "76561198000000012"
	kcT3  = "76561198000000013"
	kcLvr = "76561198000000021" // T leaver: disconnects at tick 500
	kcUnk = "76561198000000031" // no round_player_sides row (unknown side)
)

type kcVector struct {
	name string
	ev   models.Event
	want models.KillCredit
}

func kcVectors() []kcVector {
	k := func(seq int, att, vic, ast, weapon string, flash bool, post bool) models.Event {
		return models.Event{Seq: seq, Tick: 100 + seq, Round: 1, Kind: models.EventKill,
			Attacker: att, Victim: vic, Assister: ast, Weapon: weapon, AssistedFlash: flash, PostMatch: post}
	}
	return []kcVector{
		{"normal kill", k(1, kcT1, kcCT1, "", "ak47", false, false),
			models.KillCredit{Seq: 1, CountsAsKill: true, CountsAsDeath: true}},
		{"world kill (no attacker)", k(2, "", kcCT2, "", models.WorldWeapon, false, false),
			models.KillCredit{Seq: 2, CountsAsDeath: true}},
		{"suicide (non-World)", k(3, kcCT3, kcCT3, "", "hegrenade", false, false),
			models.KillCredit{Seq: 3, CountsAsDeath: true}},
		{"suicide (World, no disconnect)", k(4, kcCT3, kcCT3, "", models.WorldWeapon, false, false),
			models.KillCredit{Seq: 4, CountsAsDeath: true}},
		{"team kill", k(5, kcCT1, kcCT2, kcT2, "ak47", false, false),
			models.KillCredit{Seq: 5, TeamKill: true, CountsAsDeath: true}},
		{"flash assist", k(6, kcT1, kcCT3, kcT2, "ak47", true, false),
			models.KillCredit{Seq: 6, CountsAsKill: true, CountsAsDeath: true, AssistKind: models.AssistFlash}},
		{"plain assist", k(7, kcT1, kcCT2, kcT3, "ak47", false, false),
			models.KillCredit{Seq: 7, CountsAsKill: true, CountsAsDeath: true, AssistKind: models.AssistPlain}},
		{"assist on a team kill (no credit)", k(8, kcCT1, kcCT2, kcT1, "ak47", false, false),
			models.KillCredit{Seq: 8, TeamKill: true, CountsAsDeath: true}},
		{"assister on the victim's side (no credit)", k(9, kcT1, kcCT1, kcCT2, "ak47", false, false),
			models.KillCredit{Seq: 9, CountsAsKill: true, CountsAsDeath: true}},
		{"leaver disconnect self-kill", k(10, kcLvr, kcLvr, "", models.WorldWeapon, false, false),
			models.KillCredit{Seq: 10, CountsAsDeath: true, IsLeaverSelfKill: true}},
		{"unknown attacker side counts", k(11, kcUnk, kcCT1, "", "ak47", false, false),
			models.KillCredit{Seq: 11, CountsAsKill: true, CountsAsDeath: true}},
		{"unknown assister side counts", k(12, kcT2, kcCT3, kcUnk, "ak47", false, false),
			models.KillCredit{Seq: 12, CountsAsKill: true, CountsAsDeath: true, AssistKind: models.AssistPlain}},
		{"self kill with an assist (no credit)", k(13, kcCT3, kcCT3, kcT1, "ak47", false, false),
			models.KillCredit{Seq: 13, CountsAsDeath: true}},
		{"world kill with an assist (no credit)", k(14, "", kcT3, kcT1, models.WorldWeapon, false, false),
			models.KillCredit{Seq: 14, CountsAsDeath: true}},
	}
}

// kcSides is the round-1 freeze-end sides; kcUnk is deliberately absent.
var kcSides = map[string]string{
	kcCT1: "ct", kcCT2: "ct", kcCT3: "ct",
	kcT1: "t", kcT2: "t", kcT3: "t", kcLvr: "t",
}

func TestKillCreditEquivalence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "killcredit.db")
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

	matchID, err := st.CreateMatchRow(path, "sha-killcredit", 1234)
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
	allPlayers := []string{kcCT1, kcCT2, kcCT3, kcT1, kcT2, kcT3, kcLvr, kcUnk}
	for _, p := range allPlayers {
		mustExec(`INSERT INTO player_stats (match_id, steam_id, name, team) VALUES (?, ?, ?, '')`, matchID, p, p)
	}
	for p, side := range kcSides {
		mustExec(`INSERT INTO round_player_sides (match_id, round, steam_id, side) VALUES (?, 1, ?, ?)`, matchID, p, side)
	}
	// The leaver's disconnect at tick 500 (the leaverDisconnectKeys input).
	mustExec(`INSERT INTO events (match_id, seq, tick, round, kind, attacker) VALUES (?, 100, 500, 1, 'player_disconnect', ?)`, matchID, kcLvr)
	// Every kill vector goes to events; the leaver's World self-kill sits on tick 500.
	vecs := kcVectors()
	for _, v := range vecs {
		e := v.ev
		if e.Seq == 10 {
			e.Tick = 500
		}
		mustExec(`INSERT INTO events (match_id, seq, tick, round, kind, attacker, victim, assister, weapon, assisted_flash, post_match)
			VALUES (?, ?, ?, 1, 'kill', ?, ?, ?, ?, ?, ?)`,
			matchID, e.Seq, e.Tick, e.Attacker, e.Victim, e.Assister, e.Weapon, b2i(e.AssistedFlash), b2i(e.PostMatch))
	}
	// A post-match kill (post_match = 1) that must produce no row and no credit.
	mustExec(`INSERT INTO events (match_id, seq, tick, round, kind, attacker, victim, weapon, post_match)
		VALUES (?, 15, 900, 1, 'kill', ?, ?, 'ak47', 1)`, matchID, kcT1, kcCT1)
	if err := tx.Commit(); err != nil {
		t.Fatalf("seed commit: %v", err)
	}

	// The Go side reads the live events exactly as ComputeContextDeferCareer does.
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

	// 1. Flags: one row per live kill, equal to the pinned vector; no post-match row.
	byseq := map[int]models.KillCredit{}
	for _, c := range credits {
		byseq[c.Seq] = c
	}
	if _, ok := byseq[15]; ok {
		t.Errorf("post-match kill (seq 15) produced a kill credit row")
	}
	for _, v := range vecs {
		if got := byseq[v.ev.Seq]; !reflect.DeepEqual(got, v.want) {
			t.Errorf("%s: Go credit = %+v, want %+v", v.name, got, v.want)
		}
	}

	// 2. Stored rows equal the Go output, and join back to the event row by seq.
	if err := st.WriteDerivation(matchID, "KillCredit", "seed", credits, store.Stamped(store.ReplaceKillCreditTx)); err != nil {
		t.Fatalf("ReplaceKillCredit: %v", err)
	}
	// The write is an op now; the reads below go through the raw fixture
	// connection and bypass the fence, so wait for it.
	if err := st.Fence(context.Background(), writeback.AllTables); err != nil {
		t.Fatalf("fence pending writes: %v", err)
	}
	stored := map[int]models.KillCredit{}
	srows, err := db.Query(`SELECT seq, counts_as_kill, team_kill, counts_as_death, is_leaver_self_kill, assist_kind
		FROM kill_credit WHERE match_id = ?`, matchID)
	if err != nil {
		t.Fatalf("select kill_credit: %v", err)
	}
	for srows.Next() {
		var c models.KillCredit
		var ck, tk, cd, ls int
		if err := srows.Scan(&c.Seq, &ck, &tk, &cd, &ls, &c.AssistKind); err != nil {
			t.Fatalf("scan kill_credit: %v", err)
		}
		c.CountsAsKill, c.TeamKill, c.CountsAsDeath, c.IsLeaverSelfKill = ck == 1, tk == 1, cd == 1, ls == 1
		stored[c.Seq] = c
	}
	_ = srows.Close()
	if !reflect.DeepEqual(stored, byseq) {
		t.Errorf("stored kill_credit rows differ from the Go output:\nstored %+v\n    go %+v", stored, byseq)
	}
	var joined int
	if err := db.QueryRow(`SELECT COUNT(*) FROM kill_credit kc JOIN events e ON e.match_id = kc.match_id AND e.seq = kc.seq
		WHERE kc.match_id = ? AND e.kind = 'kill' AND e.post_match = 0`, matchID).Scan(&joined); err != nil {
		t.Fatalf("join kill_credit to events: %v", err)
	}
	if joined != len(vecs) {
		t.Errorf("kill_credit rows joined to live kill events = %d, want %d", joined, len(vecs))
	}

	// 3. Per-player kills / deaths / assists: Go (from the credit flags) equal
	// the SQL metrics' expanded run_expr.
	goK, goD, goA := map[string]int{}, map[string]int{}, map[string]int{}
	for _, e := range evs {
		c, ok := byseq[e.Seq]
		if !ok || e.Kind != models.EventKill {
			continue
		}
		if c.CountsAsKill {
			goK[e.Attacker]++
		}
		if c.CountsAsDeath {
			goD[e.Victim]++
		}
		if c.AssistKind == models.AssistPlain {
			goA[e.Assister]++
		}
	}
	for name, goMap := range map[string]map[string]int{"match_kills": goK, "match_deaths": goD, "match_assists": goA} {
		var expr string
		if err := db.QueryRow(`SELECT run_expr FROM metrics WHERE name = ?`, name).Scan(&expr); err != nil {
			t.Fatalf("read %s run_expr: %v", name, err)
		}
		expr = strings.ReplaceAll(expr, ":match_id", strconv.FormatInt(matchID, 10))
		res, err := db.Query(expr)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		sqlMap := map[string]int{}
		for res.Next() {
			var steam string
			var dim sql.NullString
			var val sql.NullInt64
			if err := res.Scan(&steam, &dim, &val); err != nil {
				t.Fatalf("scan %s: %v", name, err)
			}
			sqlMap[steam] = int(val.Int64)
		}
		_ = res.Close()
		for _, p := range allPlayers {
			if sqlMap[p] != goMap[p] {
				t.Errorf("%s[%s]: SQL = %d, Go = %d", name, p, sqlMap[p], goMap[p])
			}
		}
	}
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}
