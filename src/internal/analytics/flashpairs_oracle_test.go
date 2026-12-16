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

// nearestFlashPairRowsSQL is the flash → blind pairing stated in SQL: the oracle
// the stored pairs must equal. It is THE nearest rule — each blind joins AT MOST
// ONE flash detonation (utility_events kind flash): same thrower, same round, at
// or before the blind's tick, whose inclusive [detonation, detonation + 5 s]
// window covers the blind, and the MAXIMUM detonation tick among those candidates
// (candidates tied at that maximum keep no row: fail closed, the same tie rule
// PairFlashes applies). A missing duration reads as 0.
const nearestFlashPairRowsSQL = `WITH fl AS (SELECT u.match_id AS match_id, u.round AS round, u.seq AS fseq, u.thrower AS thrower, u.tick AS dtick, u.tick + 5000 * COALESCE(NULLIF(m.tick_rate, 0), 64) / 1000.0 AS dend FROM utility_events AS u JOIN matches AS m ON m.id = u.match_id WHERE u.match_id = 1 AND u.kind = 'flash'),
bn AS (SELECT e.seq AS brid, e.round AS round, e.tick AS tick, e.attacker AS attacker, e.victim AS victim, CASE WHEN json_valid(e.detail_json) THEN COALESCE(CAST(json_extract(e.detail_json, '$.flashDurationMs') AS INTEGER), 0) ELSE 0 END AS dur FROM events AS e WHERE e.match_id = 1 AND e.kind = 'blind'),
cand AS (SELECT bn.brid AS brid, fl.fseq AS fseq, fl.dtick AS dtick FROM bn JOIN fl ON fl.round = bn.round AND fl.thrower = bn.attacker AND bn.tick >= fl.dtick AND bn.tick <= fl.dend),
best AS (SELECT brid, MAX(dtick) AS dtick FROM cand GROUP BY brid),
one AS (SELECT c.brid AS brid, c.fseq AS fseq FROM cand c JOIN best b ON b.brid = c.brid AND b.dtick = c.dtick GROUP BY c.brid HAVING COUNT(*) = 1)
SELECT one.fseq, bn.tick, bn.victim, bn.dur FROM one JOIN bn ON bn.brid = one.brid ORDER BY one.fseq, bn.tick, bn.victim`

type pairRow struct {
	Seq    int
	Tick   int
	Victim string
	Dur    int
}

// TestFlashPairsStoredMatchesSQLCTE: the stored utility_flash_blinds rows, written by the one
// Go pairing rule, equal the nearest-detonation SQL pairing (nearestFlashPairRowsSQL) on
// fixtures covering overlapping flashes (one blind inside two windows pairs with exactly the
// nearer one), a blind at the exact window end, a missing duration, a bot victim (kept), a
// self-blind, a team-blind, a victim ” blind, a blind before detonation,
// and a blind by the other team's thrower.
func TestFlashPairsStoredMatchesSQLCTE(t *testing.T) {
	path := filepath.Join(t.TempDir(), "flashpairs.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer func() { _ = st.Close() }()
	// synchronous(NORMAL): skips the per-commit fsync but still writes the
	// WAL, so SIGKILL stays recoverable (the next open replays it); only
	// power loss loses the last commits, and no test survives that.
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)&_pragma=synchronous(NORMAL)")
	if err != nil {
		t.Fatalf("open fixture conn: %v", err)
	}
	defer func() { _ = db.Close() }()
	// One transaction for the whole seed (the metrics.LoadSeed pattern): the
	// seed used to autocommit one statement per row on this ad-hoc
	// connection, and at FULL each of those commits cost one WAL fsync
	// apiece (~150 ms on this disk) — the per-row sync trap
	// killcredit_fixture_test.go documents. One commit for the whole seed,
	// and the deferred rollback keeps the fixture all-or-nothing: a partial
	// fixture is worse than none. The tx commits before the oracle query
	// below (a pooled reader would not see uncommitted rows) and before any
	// store write, so the writer never waits on an open seed tx.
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
	exec(`INSERT INTO matches (id, path, sha256, size, map, status, side_switches, tick_rate) VALUES (1, 'fp.dem', 'fp-sha-1', 1024, 'de_test', 'ready', 0, 64)`)

	// Flash detonations (utility seq, tick, round, thrower). Seq 1 and 2 overlap; 3 is B's.
	flashes := []struct {
		seq, tick, round int
		thrower          string
	}{
		{1, 1000, 1, "A"}, {2, 1200, 1, "A"}, {3, 1000, 1, "B"}, {4, 5000, 2, "A"},
	}
	for _, f := range flashes {
		exec(`INSERT INTO utility_events (match_id, seq, tick, throw_tick, round, thrower, thrower_name, kind) VALUES (1, ?, ?, 0, ?, ?, ?, 'flash')`,
			f.seq, f.tick, f.round, f.thrower, f.thrower)
	}
	// Blind events (events seq, tick, round, attacker, victim, detail). The attacker is the thrower.
	blinds := []struct {
		seq, tick, round int
		attacker, victim string
		detail           string
	}{
		{10, 1150, 1, "A", "E1", `{"flashDurationMs":2000}`},  // flash 1 only
		{11, 1320, 1, "A", "E2", `{"flashDurationMs":500}`},   // exact end of flash 1, inside flash 2 (overlap): nearest pairs it with flash 2 only
		{12, 1321, 1, "A", "E3", `{"flashDurationMs":900}`},   // just past flash 1, inside flash 2
		{13, 1010, 1, "A", "E4", ``},                          // missing duration -> NULL
		{14, 1030, 1, "A", "", `{"flashDurationMs":800}`},     // victim '' (stored, dropped at read)
		{15, 1040, 1, "A", "A", `{"flashDurationMs":700}`},    // self-blind
		{16, 1050, 1, "A", "T1", `{"flashDurationMs":600}`},   // team-blind (side read at read time)
		{17, 1060, 1, "A", "BOT1", `{"flashDurationMs":400}`}, // bot victim
		{18, 1000, 1, "B", "E1", `{"flashDurationMs":1500}`},  // B's blind pairs with flash 3 only
		{19, 995, 1, "A", "E1", `{"flashDurationMs":999}`},    // before detonation -> no pair
		{20, 5320, 2, "A", "E1", `{"flashDurationMs":300}`},   // round 2, exact floor
	}
	for _, b := range blinds {
		exec(`INSERT INTO events (match_id, seq, tick, round, kind, attacker, victim, detail_json) VALUES (1, ?, ?, ?, 'blind', ?, ?, ?)`,
			b.seq, b.tick, b.round, b.attacker, b.victim, b.detail)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("seed commit: %v", err)
	}

	// The nearest-rule SQL pairing (the oracle).
	rows, err := db.Query(nearestFlashPairRowsSQL)
	if err != nil {
		t.Fatalf("nearest-rule CTE: %v", err)
	}
	var want []pairRow
	for rows.Next() {
		var r pairRow
		if err := rows.Scan(&r.Seq, &r.Tick, &r.Victim, &r.Dur); err != nil {
			t.Fatalf("scan oracle: %v", err)
		}
		want = append(want, r)
	}
	_ = rows.Close()

	// The Go pairing rule, from the same rows an analyze pass would hold, stored through the writer.
	var dets, blindEvs []models.Event
	details := map[int]string{}
	for _, f := range flashes {
		dets = append(dets, models.Event{Seq: f.seq, Kind: models.EventGrenade, Tick: f.tick, Round: f.round, Attacker: f.thrower, Weapon: "Flashbang"})
	}
	for _, b := range blinds {
		blindEvs = append(blindEvs, models.Event{Seq: b.seq, Kind: models.EventBlind, Tick: b.tick, Round: b.round, Attacker: b.attacker, Victim: b.victim})
		if b.detail != "" {
			details[b.seq] = b.detail
		}
	}
	pairs := PairFlashes(dets, blindEvs, details, testCfg)
	if err := st.WriteDerivation(1, "FlashBlinds", "seed", pairs, store.Stamped(store.ReplaceFlashBlindsTx)); err != nil {
		t.Fatalf("ReplaceFlashBlinds: %v", err)
	}
	// The write is an op now; the reads below go through the raw fixture
	// connection and bypass the fence, so wait for it.
	if err := st.Fence(context.Background(), writeback.AllTables); err != nil {
		t.Fatalf("fence pending writes: %v", err)
	}
	srows, err := db.Query(`SELECT flash_seq, blind_tick, victim, COALESCE(dur_ms, 0) FROM utility_flash_blinds WHERE match_id = 1 ORDER BY flash_seq, blind_tick, victim`)
	if err != nil {
		t.Fatalf("read stored: %v", err)
	}
	var got []pairRow
	for srows.Next() {
		var r pairRow
		if err := srows.Scan(&r.Seq, &r.Tick, &r.Victim, &r.Dur); err != nil {
			t.Fatalf("scan stored: %v", err)
		}
		got = append(got, r)
	}
	_ = srows.Close()

	if !reflect.DeepEqual(got, want) {
		t.Fatalf("stored pairs != nearest-rule SQL pairing\n got  %+v\n want %+v", got, want)
	}
	if len(want) < 10 {
		t.Fatalf("fixture produced only %d pairs; the oracle is not exercising the cases", len(want))
	}
	// One row per qualifying blind: no blind event may appear under two flashes
	// (the wide join's defect this rule fixes — the overlapping fixture would
	// have doubled blind 11 across flashes 1 and 2).
	var doubled int
	if err := db.QueryRow(`SELECT COUNT(*) FROM (SELECT blind_seq FROM utility_flash_blinds WHERE match_id = 1 GROUP BY blind_seq HAVING COUNT(*) > 1)`).Scan(&doubled); err != nil {
		t.Fatalf("count doubled blinds: %v", err)
	}
	if doubled != 0 {
		t.Errorf("blinds paired with more than one flash = %d, want 0 (one row per blind)", doubled)
	}
	var nulls int
	if err := db.QueryRow(`SELECT COUNT(*) FROM utility_flash_blinds WHERE match_id = 1 AND dur_ms IS NULL`).Scan(&nulls); err != nil {
		t.Fatalf("count nulls: %v", err)
	}
	if nulls != 1 {
		t.Errorf("NULL dur_ms rows = %d, want 1 (the missing-duration blind under flash 1)", nulls)
	}
}

// TestFlashBlindRowsMapsToUtilitySeq: the stored flash seq is the detonation's position in the
// final utility slice (the seq store.ReplaceUtility writes), not its events.seq.
func TestFlashBlindRowsMapsToUtilitySeq(t *testing.T) {
	utils := []models.UtilityEvent{
		{DetSeq: 40, Kind: "he"},
		{DetSeq: 7, Kind: "flash"},
		{DetSeq: 12, Kind: "flash"},
	}
	pairs := []models.FlashBlind{{FlashSeq: 7, BlindSeq: 3}, {FlashSeq: 12, BlindSeq: 4}, {FlashSeq: 99, BlindSeq: 5}}
	got := FlashBlindRows(pairs, utils, nil, nil, Config{BlindFloorMS: 300})
	want := []models.FlashBlind{{FlashSeq: 1, BlindSeq: 3}, {FlashSeq: 2, BlindSeq: 4}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("FlashBlindRows = %+v, want %+v (events seq 7 -> utility seq 1, 12 -> 2; orphan dropped)", got, want)
	}
}
