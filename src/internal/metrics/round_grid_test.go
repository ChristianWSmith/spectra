package metrics

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/store"
)

// roundGridSQL is a synthetic one-match fixture for round_events_grid (DESIGN.md 4.15).
// Match 1 is ready; A, B, C and D are humans. Round 1: A (ct), B (t), C (ct), D (t).
// Round 2: A (ct), C (t); B and D are absent (no player_round_stats row).
//   - A kills B with C assisting (no flash): C gets one assist.
//   - A kills D with C assisting, the kill flash-credited: C gets no assist for it.
//   - A's damage to B is 100 raw; B is at full health, so the HP cap credits all 100
//     (the stamp was hand-set to 60 before the cap moved to analysis, which no replay of
//     this round produces); A's damage to D is 40.
//   - B's damage to A is 30 (not capped).
//   - Round 2: A deals 45 to C (capped 45); C deals 25 to A.
//   - C leaves in round 2: the World self-kill on the disconnect tick is a death for C.
const roundGridSQL = `
INSERT INTO matches (id, path, sha256, size, map, tick_rate, duration_ticks, playback_time_s, frames, server_name, client_name, game_dir, net_proto, real_rounds, score_ct, score_t, half_ct, half_t, side_switches, parser_version, extracted_at, parse_ms, warnings_count, status) VALUES (1, '/grid/match1.dem', 'gridmatch1', 1024, 'de_mirage', 64.0, 307200, 4800.0, 72000, 'grid-server', 'GOTV', 'csgo', '1374', 2, 1, 1, 1, 0, 0, 'v6.0.0-grid', '2026-01-01T00:00:00Z', 100, 0, 'ready');
INSERT INTO players (match_id, steam_id, name, is_bot, side) VALUES (1, '76561198000000001', 'Ann', 0, 'ct'), (1, '76561198000000002', 'Ben', 0, 'ct'), (1, '76561198000000003', 'Cy', 0, 'ct'), (1, '76561198000000004', 'Dee', 0, 't');
INSERT INTO round_player_sides (match_id, round, steam_id, side, team) VALUES
 (1, 1, '76561198000000001', 'ct', ''), (1, 1, '76561198000000002', 't', ''), (1, 1, '76561198000000003', 'ct', ''), (1, 1, '76561198000000004', 't', ''),
 (1, 2, '76561198000000001', 'ct', ''), (1, 2, '76561198000000003', 't', '');
INSERT INTO player_round_stats (match_id, round, steam_id, name, traded, kast, money_start, equip, spent) VALUES
 (1, 1, '76561198000000001', 'Ann', 0, 1, 8000, 3500, 2000),
 (1, 1, '76561198000000002', 'Ben', 0, 0, 8000, 3500, 2000),
 (1, 1, '76561198000000003', 'Cy', 0, 1, 8000, 3500, 2000),
 (1, 1, '76561198000000004', 'Dee', 0, 0, 8000, 3500, 2000),
 (1, 2, '76561198000000001', 'Ann', 0, 1, 8000, 3500, 2000),
 (1, 2, '76561198000000003', 'Cy', 0, 0, 8000, 3500, 2000);
INSERT INTO events (match_id, seq, tick, round, kind, attacker, victim, assister, weapon, assisted_flash, dmg) VALUES
 (1, 0, 100, 1, 'damage', '76561198000000001', '76561198000000002', '', 'ak47', 0, 100),
 (1, 1, 110, 1, 'damage', '76561198000000002', '76561198000000001', '', 'glock', 0, 30),
 (1, 2, 120, 1, 'damage', '76561198000000001', '76561198000000004', '', 'ak47', 0, 40),
 (1, 3, 200, 1, 'kill', '76561198000000001', '76561198000000002', '76561198000000003', 'ak47', 0, 0),
 (1, 4, 300, 1, 'kill', '76561198000000001', '76561198000000004', '76561198000000003', 'ak47', 1, 0),
 (1, 5, 520, 2, 'damage', '76561198000000001', '76561198000000003', '', 'ak47', 0, 45),
 (1, 6, 530, 2, 'damage', '76561198000000003', '76561198000000001', '', 'awp', 0, 25),
 (1, 7, 700, 2, 'player_disconnect', '76561198000000003', '', '', '', 0, 0),
 (1, 8, 700, 2, 'kill', '76561198000000003', '76561198000000003', '', 'World', 0, 0);
`

// roundGridStore opens a file-backed store holding only the round grid fixture.
func roundGridStore(t *testing.T) *store.Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), "grid.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() {
		_ = st.CloseRO()
		_ = st.Close()
	})
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatalf("open fixture conn: %v", err)
	}
	defer func() { _ = db.Close() }()
	// One transaction for the whole fixture (seedKillCreditAll opens its own
	// once this one commits): the ad-hoc connection carries no synchronous
	// pragma, so an autocommit statement per row costs one full WAL fsync
	// apiece — see killcredit_fixture_test.go.
	tx, err := db.Begin()
	if err != nil {
		t.Fatalf("fixture begin: %v", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(roundGridSQL); err != nil {
		t.Fatalf("load round grid fixture: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("fixture commit: %v", err)
	}
	seedKillCreditAll(t, db)
	return st
}

// TestRoundGridRows runs round_events_grid over the fixture and checks every
// stored row: capped damage as value, kills, assists (flash excluded) and
// deaths (disconnect self-kill counted) in row_json, absent player-rounds
// emitting nothing, and the match maximum row.
func TestRoundGridRows(t *testing.T) {
	st := roundGridStore(t)
	m, err := st.GetMetricByName("match_round_events_grid")
	if err != nil {
		t.Fatalf("GetMetricByName: %v", err)
	}
	stores, err := runRawMetric(context.Background(), st, m)
	if err := finishRawStores(context.Background(), st, stores, err); err != nil {
		t.Fatalf("runRawMetric: %v", err)
	}
	res, err := st.RunReadOnly(
		`SELECT subject_key, dim, value, row_json FROM metric_values
		 WHERE metric_id = ? AND match_id = 1 AND scope_round = 0 AND scope_steam_id = ''`,
		[]any{m.ID}, 100, 5000,
	)
	if err != nil {
		t.Fatalf("read stored rows: %v", err)
	}

	type want struct {
		value                  float64
		kills, assists, deaths float64
	}
	const (
		ann = "76561198000000001"
		ben = "76561198000000002"
		cy  = "76561198000000003"
		dee = "76561198000000004"
	)
	expect := map[string]want{
		ann + "|1": {140, 2, 0, 0},
		ben + "|1": {30, 0, 0, 1},
		cy + "|1":  {0, 0, 1, 0},
		dee + "|1": {0, 0, 0, 1},
		ann + "|2": {45, 0, 0, 0},
		cy + "|2":  {25, 0, 0, 1},
		"|max":     {140, 0, 0, 0}, // the max row carries no per-player columns; checked by value only
	}
	seen := map[string]bool{}
	for _, r := range res.Rows {
		key := fmt.Sprintf("%v|%v", r[0], r[1])
		seen[key] = true
		w, ok := expect[key]
		if !ok {
			t.Errorf("unexpected stored row %s (value %v)", key, r[2])
			continue
		}
		if r[2] == nil || toFloat(r[2]) != w.value {
			t.Errorf("%s value = %v, want %v", key, r[2], w.value)
		}
		if key == "|max" {
			continue
		}
		var extra map[string]any
		if r[3] == nil {
			t.Errorf("%s has no row_json", key)
			continue
		}
		if err := json.Unmarshal([]byte(fmt.Sprint(r[3])), &extra); err != nil {
			t.Fatalf("%s row_json %v: %v", key, r[3], err)
		}
		for name, v := range map[string]float64{"kills": w.kills, "assists": w.assists, "deaths": w.deaths} {
			if toFloat(extra[name]) != v {
				t.Errorf("%s %s = %v, want %v", key, name, extra[name], v)
			}
		}
	}
	for key := range expect {
		if !seen[key] {
			t.Errorf("no stored row %s (absent player-rounds must emit nothing; present zero counts must emit 0)", key)
		}
	}
	if len(res.Rows) != len(expect) {
		t.Errorf("stored %d rows, want %d", len(res.Rows), len(expect))
	}
}
