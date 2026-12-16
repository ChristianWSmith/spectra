package analytics

import (
	"context"
	"database/sql"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
	"github.com/ChristianWSmith/spectra/internal/writeback"
)

// Damage-credit equivalence (damage_credit, DamageCredit): one vector per rule
// edge. The Go flags are pinned per vector, the stored damage_credit rows must
// equal them, and they must equal an oracle copy of the counted-damage
// predicate the metric seeds applied at read time before the rule moved to the
// analysis side (the old edmg / TEAM_FREE / converted EXISTS over kill_credit).
type dcVector struct {
	name string
	ev   models.Event
	want models.DamageCredit
}

func dcVectors() []dcVector {
	d := func(seq int, att, vic, weapon string) models.Event {
		return models.Event{Seq: seq, Tick: 100 + seq, Round: 1, Kind: models.EventDamage,
			Attacker: att, Victim: vic, Weapon: weapon}
	}
	return []dcVector{
		{"enemy damage", d(1, kcT1, kcCT1, "ak47"),
			models.DamageCredit{Seq: 1, Counts: true}},
		{"team damage", d(2, kcCT1, kcCT2, "ak47"),
			models.DamageCredit{Seq: 2, TeamDamage: true}},
		{"self damage (known side)", d(3, kcCT3, kcCT3, "hegrenade"),
			models.DamageCredit{Seq: 3, SelfDamage: true, TeamDamage: true}},
		{"world damage (no attacker)", d(4, "", kcCT2, models.WorldWeapon),
			models.DamageCredit{Seq: 4, SelfDamage: true}},
		{"unknown attacker side counts", d(5, kcUnk, kcCT1, "ak47"),
			models.DamageCredit{Seq: 5, Counts: true}},
		{"known attacker side, unknown victim side (neither, the seeds' NOT)", d(6, kcT1, kcUnk, "ak47"),
			models.DamageCredit{Seq: 6}},
		{"self damage (unknown side)", d(7, kcUnk, kcUnk, "hegrenade"),
			models.DamageCredit{Seq: 7, SelfDamage: true}},
		{"enemy damage converted to a kill", d(8, kcT2, kcCT2, "ak47"),
			models.DamageCredit{Seq: 8, Counts: true, Converted: true}},
		{"team damage, same tick as a team kill (not converted)", d(9, kcCT1, kcCT2, "ak47"),
			models.DamageCredit{Seq: 9, TeamDamage: true}},
		{"enemy damage, kill on the same tick (converted)", d(11, kcT1, kcCT1, "ak47"),
			models.DamageCredit{Seq: 11, Counts: true, Converted: true}},
	}
}

func TestDamageCreditEquivalence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "damagecredit.db")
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

	matchID, err := st.CreateMatchRow(path, "sha-damagecredit", 1234)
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
	vecs := dcVectors()
	for _, v := range vecs {
		e := v.ev
		mustExec(`INSERT INTO events (match_id, seq, tick, round, kind, attacker, victim, weapon, post_match)
			VALUES (?, ?, ?, 1, 'damage', ?, ?, ?, 0)`, matchID, e.Seq, e.Tick, e.Attacker, e.Victim, e.Weapon)
	}
	// Kills on the same tick and pair as damage 8 (credited: T2 on CT2), damage 9's
	// team kill (CT1 on CT2, not credited), and damage 11's kill (T1 on CT1).
	kills := []models.Event{
		{Seq: 50, Tick: 108, Round: 1, Kind: models.EventKill, Attacker: kcT2, Victim: kcCT2, Weapon: "ak47"},
		{Seq: 51, Tick: 109, Round: 1, Kind: models.EventKill, Attacker: kcCT1, Victim: kcCT2, Weapon: "ak47"},
		{Seq: 52, Tick: 111, Round: 1, Kind: models.EventKill, Attacker: kcT1, Victim: kcCT1, Weapon: "ak47"},
	}
	for _, e := range kills {
		mustExec(`INSERT INTO events (match_id, seq, tick, round, kind, attacker, victim, weapon, post_match)
			VALUES (?, ?, ?, 1, 'kill', ?, ?, ?, 0)`, matchID, e.Seq, e.Tick, e.Attacker, e.Victim, e.Weapon)
	}
	// A post-match damage (post_match = 1): no row.
	mustExec(`INSERT INTO events (match_id, seq, tick, round, kind, attacker, victim, weapon, post_match)
		VALUES (?, 60, 900, 1, 'damage', ?, ?, 'ak47', 1)`, matchID, kcT1, kcCT1)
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
	dmgs := DamageCredit(evs, sides, credits)
	if err := st.WriteDerivation(matchID, "KillCredit", "seed", credits, store.Stamped(store.ReplaceKillCreditTx)); err != nil {
		t.Fatalf("ReplaceKillCredit: %v", err)
	}
	// The write is an op now; the oracle below reads kill_credit through
	// the raw connection and bypasses the fence, so wait for it.
	if err := st.Fence(context.Background(), writeback.AllTables); err != nil {
		t.Fatalf("fence pending writes: %v", err)
	}

	// 1. Flags: one row per live damage, equal to the pinned vector; no post-match row.
	byseq := map[int]models.DamageCredit{}
	for _, c := range dmgs {
		byseq[c.Seq] = c
	}
	if _, ok := byseq[60]; ok {
		t.Errorf("post-match damage (seq 60) produced a damage credit row")
	}
	for _, v := range vecs {
		if got := byseq[v.ev.Seq]; !reflect.DeepEqual(got, v.want) {
			t.Errorf("%s: Go credit = %+v, want %+v", v.name, got, v.want)
		}
	}
	if len(dmgs) != len(vecs) {
		t.Errorf("damage credit rows = %d, want %d", len(dmgs), len(vecs))
	}

	// 2. Oracle: the counted-damage predicate the seeds applied before the rule
	// moved to damage_credit, over the stored events and sides.
	oracle := map[int]models.DamageCredit{}
	orows, err := db.Query(`SELECT e.seq,
		CASE WHEN e.attacker = '' OR e.attacker = e.victim THEN 1 ELSE 0 END,
		CASE WHEN COALESCE(sa.side, '') <> '' AND sa.side = sv.side THEN 1 ELSE 0 END,
		CASE WHEN e.attacker <> '' AND e.attacker <> e.victim AND NOT (COALESCE(sa.side, '') <> '' AND sa.side = sv.side) THEN 1 ELSE 0 END,
		CASE WHEN EXISTS (SELECT 1 FROM events AS x JOIN kill_credit AS kc ON kc.match_id = x.match_id AND kc.seq = x.seq AND kc.counts_as_kill = 1
			WHERE x.match_id = e.match_id AND x.kind = 'kill' AND x.post_match = 0 AND x.tick = e.tick AND x.attacker = e.attacker AND x.victim = e.victim) THEN 1 ELSE 0 END
		FROM events AS e
		LEFT JOIN round_player_sides AS sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker
		LEFT JOIN round_player_sides AS sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim
		WHERE e.match_id = ? AND e.kind = 'damage' AND e.post_match = 0`, matchID)
	if err != nil {
		t.Fatalf("oracle query: %v", err)
	}
	for orows.Next() {
		var c models.DamageCredit
		var self, team, counts, conv int
		if err := orows.Scan(&c.Seq, &self, &team, &counts, &conv); err != nil {
			t.Fatalf("scan oracle: %v", err)
		}
		c.SelfDamage, c.TeamDamage, c.Counts, c.Converted = self == 1, team == 1, counts == 1, conv == 1
		oracle[c.Seq] = c
	}
	_ = orows.Close()
	if !reflect.DeepEqual(byseq, oracle) {
		t.Errorf("Go damage credit differs from the seed predicate oracle:\n go     %+v\n oracle %+v", byseq, oracle)
	}

	// 3. Stored rows equal the Go output.
	if err := st.WriteDerivation(matchID, "DamageCredit", "seed", dmgs, store.Stamped(store.ReplaceDamageCreditTx)); err != nil {
		t.Fatalf("ReplaceDamageCredit: %v", err)
	}
	// The write is an op now; the read below goes through the raw
	// connection and bypasses the fence, so wait for it.
	if err := st.Fence(context.Background(), writeback.AllTables); err != nil {
		t.Fatalf("fence pending writes: %v", err)
	}
	stored := map[int]models.DamageCredit{}
	srows, err := db.Query(`SELECT seq, counts, team_damage, self_damage, converted FROM damage_credit WHERE match_id = ?`, matchID)
	if err != nil {
		t.Fatalf("select damage_credit: %v", err)
	}
	for srows.Next() {
		var c models.DamageCredit
		var cn, tm, sf, cv int
		if err := srows.Scan(&c.Seq, &cn, &tm, &sf, &cv); err != nil {
			t.Fatalf("scan damage_credit: %v", err)
		}
		c.Counts, c.TeamDamage, c.SelfDamage, c.Converted = cn == 1, tm == 1, sf == 1, cv == 1
		stored[c.Seq] = c
	}
	_ = srows.Close()
	if !reflect.DeepEqual(stored, byseq) {
		t.Errorf("stored damage_credit rows differ from the Go output:\nstored %+v\n    go %+v", stored, byseq)
	}
}
