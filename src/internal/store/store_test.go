package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/models"
)

func openMem(t *testing.T) *Store {
	t.Helper()
	s, err := Open(":memory:")
	if err != nil {
		t.Fatalf("Open(:memory:): %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func openFileStore(t *testing.T) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "spectra.db")
	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open(%s): %v", path, err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s, path
}

// pf is a *float64 literal helper for event positions.
func pf(v float64) *float64 { return &v }

// testExtracted builds a synthetic extract: NUL bytes in player/chat/warning
// strings, 2 players, 1 counted round, 5 events, 3 generic
// events, 2 chat lines, 1 warning, teams, economies and per-round sides. The
// first kill and
// the bomb plant carry positions; the damage event has none (NULL roundtrip).
// Knife/warmup rounds are discarded at ingest, so no fixture here carries a
// non-counted round — a round with no rounds row stands in where a test
// needs "this round does not exist" (round 0 below).
func testExtracted(sha string, extractedAt time.Time) *models.ExtractedMatch {
	return &models.ExtractedMatch{
		Match: models.Match{
			Path: "/demos/te\x00st.dem", SHA256: sha, Size: 1234,
			Map: "De_MiRaGe", PatchVersion: 14000, TickRate: 64,
			DurationTicks: 1000, PlaybackTimeS: 15.625, Frames: 900,
			ServerName: "sv\x00r", ClientName: "GOTV", GameDir: "csgo",
			NetProto: "13371", RealRounds: 1,
			ScoreCT: 1, ScoreT: 0, HalfCT: 1, HalfT: 0,
			EntityClasses: 220, EndEntityCount: 80, ParserVersion: "v6.0.0-rc.1",
			ExtractedAt: extractedAt, ParseMS: 42, WarningsCount: 1,
		},
		Teams: []models.Team{
			{Side: "ct", Name: "alpha", Flag: "se", Score: 1},
			{Side: "t", Name: "beta", Flag: "de", Score: 0},
		},
		Players: []models.Player{
			{SteamID: "100", Name: "al\x00ice", Side: "ct", ClanTag: "cl\x00an", Rank: 4,
				RankType: 6, Wins: 10, Ping: 5, FinalAlive: true, FinalStatePresent: true},
			{SteamID: "200", Name: "bob", Side: "t", FinalStatePresent: false},
		},
		PlayerStats: []models.PlayerStats{
			{SteamID: "100", Side: "ct", Name: "al\x00ice",
				MVPs: 1, Score: 22,
				EntryKills: 1,
				BestStreak: 5,
			},
			{SteamID: "200", Side: "t", Name: "bob",
				Score:       11,
				EntryDeaths: 1,
			},
		},
		Rounds: []models.Round{
			{Number: 1, Winner: "ct", Reason: "CTWin", StartTick: 100,
				EndTick: 7620, MVP: "100", MVPReason: "kill", EquipCT: 25000, EquipT: 20000,
				FreezeEndTick: 150, FirstKillSteam: "100", FirstDeathSteam: "200"},
		},
		RoundEconomy: []models.RoundEconomy{
			{Round: 1, Side: "ct", EquipValue: 25000, MoneySampledSum: 15000, MoneySamples: 5},
			{Round: 1, Side: "t", EquipValue: 20000, MoneySampledSum: 12500, MoneySamples: 5},
		},
		RoundSides: []models.RoundPlayerSide{
			{Round: 1, SteamID: "100", Side: "ct"},
			{Round: 1, SteamID: "200", Side: "t"},
		},
		Events: []models.Event{
			{Tick: 100, Round: 1, Kind: models.EventKill, Attacker: "100", Victim: "200",
				Weapon: "ak47", Headshot: true, AttackerInAir: true, Distance: 12.5, Dmg: 100,
				PosX: pf(123.5), PosY: pf(-456.25), PosZ: pf(12.0),
				AttackerPosX: pf(10.0), AttackerPosY: pf(20.0), AttackerPosZ: pf(30.0),
				DetailJSON: `{"k":1}`, RawJSON: `{"r":1}`},
			{Tick: 99, Round: 1, Kind: models.EventDamage, Attacker: "100", Victim: "200",
				Weapon: "ak47", Dmg: 30},
			{Tick: 200, Round: 1, Kind: models.EventKill, Attacker: "200", Victim: "100",
				Weapon: "awp", Headshot: true},
			{Tick: 150, Round: 1, Kind: models.EventBombPlant, Attacker: "200", Site: "A",
				PosX: pf(100.0), PosY: pf(-200.0), PosZ: pf(1.0)},
			{Tick: 300, Round: 1, Kind: models.EventRoundEnd},
		},
		GenericEvents: []models.GenericEvent{
			{Name: "player_death", Tick: 100, Round: 1, PayloadJSON: `{"a":1}`},
			{Name: "player_death", Tick: 200, Round: 1, PayloadJSON: `{"a":2}`},
			{Name: "bomb_planted", Tick: 150, Round: 1, PayloadJSON: `{"site":"A"}`},
		},
		Chat: []models.Chat{
			// A chat line stamped to a round with no rounds row (round 0
			// never exists): exactRound keeps it out of every round's
			// detail while the match-wide read still returns it.
			{Tick: 5, Round: 0, Kind: "system", Text: "Match started"},
			{Tick: 10, Round: 1, SteamID: "100", Name: "al\x00ice", Text: "gl\x00hf", Kind: "chat", Channel: "all"},
		},
		Warnings: []string{"null\x00byte warning"},
	}
}

func saveTestMatch(t *testing.T, s *Store, path, sha string, at time.Time) int64 {
	t.Helper()
	id, err := s.CreateMatchRow(path, sha, 1234)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	if err := s.SaveExtracted(id, testExtracted(sha, at)); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	// The analyze stage makes a match ready (the library does this after analysis).
	// SaveExtracted writes no derivation stamp, so a fixture that needs a fully
	// analyzed match stamps it itself — see stampAnalyzedDerivations.
	if err := s.SetMatchStatus(id, models.StatusReady, ""); err != nil {
		t.Fatalf("ready: %v", err)
	}
	return id
}

// TestOpenBaselineSchemaIdempotent opens a file database, reopens it (the
// baseline re-applies as a no-op) and checks the schema is complete: a
// representative table from every schema surface, the core tables' column
// definitions, and NO schema_version tracking table (the baseline carries
// no per-file state).
func TestOpenBaselineSchemaIdempotent(t *testing.T) {
	s, path := openFileStore(t)
	if err := s.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	s2, err := Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer func() { _ = s2.Close() }()

	// Tables from every schema surface (core, analytics, voice, metrics/
	// console, platform, round sides).
	for _, table := range []string{
		"matches", "teams", "players", "player_stats", "rounds",
		"round_economy", "events", "generic_events", "chat", "sound_events", "warnings", "jobs",
		"round_classifications", "player_round_stats", "kill_tags",
		"utility_events", "player_career", "saved_filters", "analysis_config",
		"metrics", "saved_queries", "query_history",
		"plugins", "round_player_sides",
		"components", "layout_placements",
	} {
		var name string
		if err := s2.db.QueryRow(
			`SELECT name FROM sqlite_master WHERE type = 'table' AND name = ?`, table,
		).Scan(&name); err != nil {
			t.Errorf("table %s missing: %v", table, err)
		}
	}

	// Core-table column definitions: type, NOT NULL, default / NULL-ability.
	cols := []struct {
		table, column, typ string
		notnull            int
		dflt               string // "" = no default (NULL)
	}{
		{"matches", "sample_rate", "INTEGER", 1, "0"},
		{"matches", "position_frames", "INTEGER", 1, "0"},
		{"matches", "enc_messages", "INTEGER", 1, "0"},
		{"events", "pos_x", "REAL", 0, ""},
		{"events", "pos_y", "REAL", 0, ""},
		{"events", "pos_z", "REAL", 0, ""},
		{"events", "apos_x", "REAL", 0, ""},
		{"events", "apos_y", "REAL", 0, ""},
		{"events", "apos_z", "REAL", 0, ""},
		{"rounds", "freeze_end_tick", "INTEGER", 1, "0"},
		{"chat", "decrypted", "INTEGER", 1, "0"},
		{"chat", "key_source", "TEXT", 1, "''"},
		{"chat", "channel", "TEXT", 1, "''"},
	}
	for _, c := range cols {
		var dflt any
		if c.dflt != "" {
			dflt = c.dflt
		}
		var n int
		if err := s2.db.QueryRow(
			`SELECT COUNT(*) FROM pragma_table_info(?)
			 WHERE name = ? AND type = ? AND "notnull" = ? AND dflt_value IS ?`,
			c.table, c.column, c.typ, c.notnull, dflt,
		).Scan(&n); err != nil || n != 1 {
			t.Errorf("column %s.%s: match count %d (err %v), want %s notnull=%d default=%q",
				c.table, c.column, n, err, c.typ, c.notnull, c.dflt)
		}
	}

	// No schema_version tracking table — the baseline carries no
	// per-file state.
	var n int
	if err := s2.db.QueryRow(
		`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'schema_version'`,
	).Scan(&n); err != nil || n != 0 {
		t.Errorf("schema_version table count = %d (err %v), want 0", n, err)
	}
}

// TestReplayColumnsFreshOpen: a fresh Open creates the tactical-replay
// columns — match-side position mirrors default to 0 and event world
// positions to NULL (events written without positions read as nil).
func TestReplayColumnsFreshOpen(t *testing.T) {
	s := openMem(t)
	id := saveTestMatch(t, s, "/d/replay.dem", "sha-replay", time.Now())
	// Events written without positions read as NULL → nil.
	em := testExtracted("sha-replay", time.Now())
	for i := range em.Events {
		em.Events[i].PosX, em.Events[i].PosY, em.Events[i].PosZ = nil, nil, nil
	}
	if err := s.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}

	m, err := s.GetMatch(id)
	if err != nil {
		t.Fatalf("GetMatch: %v", err)
	}
	if m.SampleRate != 0 || m.PositionFrames != 0 {
		t.Errorf("fresh position columns = %d/%d, want 0/0",
			m.SampleRate, m.PositionFrames)
	}

	rows, err := s.GetEvents(models.EventFilter{MatchID: id})
	if err != nil {
		t.Fatalf("GetEvents: %v", err)
	}
	for _, r := range rows {
		if r.PosX != nil || r.PosY != nil || r.PosZ != nil {
			t.Fatalf("event seq %d has positions %v/%v/%v, want nil (NULL columns)", r.Seq, r.PosX, r.PosY, r.PosZ)
		}
	}
}

// TestSetPositionMeta persists the sidecar mirror columns on the match row.
func TestSetPositionMeta(t *testing.T) {
	s := openMem(t)
	id, err := s.CreateMatchRow("/d/a.dem", "sha-posmeta", 1)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	if err := s.SetPositionMeta(id, 64, 136948, "q16"); err != nil {
		t.Fatalf("SetPositionMeta: %v", err)
	}
	m, err := s.GetMatch(id)
	if err != nil {
		t.Fatalf("GetMatch: %v", err)
	}
	if m.SampleRate != 64 || m.PositionFrames != 136948 {
		t.Errorf("position columns = %d/%d, want 64/136948",
			m.SampleRate, m.PositionFrames)
	}
	// SaveExtracted must not clobber them (it never touches the columns).
	em := testExtracted("sha-posmeta", time.Now())
	if err := s.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	m, err = s.GetMatch(id)
	if err != nil {
		t.Fatalf("GetMatch after save: %v", err)
	}
	if m.SampleRate != 64 || m.PositionFrames != 136948 {
		t.Errorf("position columns after SaveExtracted = %d/%d, want 64/136948",
			m.SampleRate, m.PositionFrames)
	}
	if err := s.SetPositionMeta(999999, 64, 1, "q16"); !errors.Is(err, ErrNotFound) {
		t.Errorf("SetPositionMeta(999999) err = %v, want ErrNotFound", err)
	}
}

// TestSaveExtractedWritesCappedDmg pins the write half of the ingest-owned
// `capped_dmg` stamp (owner ruling 2026-11-17 "fix the metric until they
// match"; M7 weapon-damage gate escalation 2026-11-18): SaveExtracted
// persists the model field into the events column in eventCols order
// (hitgroup, dmg, capped_dmg — an arg swap would silently
// corrupt every damage row). The read path deliberately does NOT carry it
// (eventRowCols stays un-widened; only the metric expressions read it).
func TestSaveExtractedWritesCappedDmg(t *testing.T) {
	s := openMem(t)
	id, err := s.CreateMatchRow("/d/cap.dem", "sha-capped-stamp", 1)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	em := &models.ExtractedMatch{Events: []models.Event{
		{Tick: 10, Round: 1, Kind: models.EventDamage, Attacker: "100", Victim: "200", Dmg: 80, CappedDmg: 40},
		{Tick: 20, Round: 1, Kind: models.EventDamage, Attacker: "100", Victim: "300", Dmg: 10}, // default 0
	}}
	if err := s.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	rows, err := s.db.Query(`SELECT seq, dmg, capped_dmg FROM events WHERE match_id = ? ORDER BY seq`, id)
	if err != nil {
		t.Fatalf("query capped_dmg: %v", err)
	}
	defer rows.Close()
	got := map[int][2]int{}
	for rows.Next() {
		var seq, dmg, cap int
		if err := rows.Scan(&seq, &dmg, &cap); err != nil {
			t.Fatalf("scan capped_dmg: %v", err)
		}
		got[seq] = [2]int{dmg, cap}
	}
	if got[0] != [2]int{80, 40} || got[1] != [2]int{10, 0} {
		t.Errorf("(dmg, capped_dmg) = %v, want {0:{80 40} 1:{10 0}} (stamp written in eventCols order, zero value default)",
			got)
	}
}

func TestSaveExtractedRoundtrip(t *testing.T) {
	s := openMem(t)
	const sha = "sha-roundtrip"
	id, err := s.CreateMatchRow("/demos/te\x00st.dem", sha, 1234)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}

	m, err := s.GetMatch(id)
	if err != nil {
		t.Fatalf("GetMatch before save: %v", err)
	}
	if m.Status != models.StatusQueued {
		t.Errorf("status before save = %q, want queued", m.Status)
	}

	gotSHA, ok, err := s.GetMatchBySHA(sha)
	if err != nil || !ok || gotSHA != id {
		t.Fatalf("GetMatchBySHA(%q) = %d,%v,%v want %d,true,nil", sha, gotSHA, ok, err, id)
	}
	if _, ok, err := s.GetMatchBySHA("nope"); err != nil || ok {
		t.Fatalf("GetMatchBySHA(nope) ok=%v err=%v, want false,nil", ok, err)
	}

	at := time.Now().Truncate(time.Microsecond)
	if err := s.SaveExtracted(id, testExtracted(sha, at)); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}

	m, err = s.GetMatch(id)
	if err != nil {
		t.Fatalf("GetMatch: %v", err)
	}
	if m.Path != "/demos/test.dem" {
		t.Errorf("Path = %q, want NUL-scrubbed /demos/test.dem", m.Path)
	}
	if m.ServerName != "svr" {
		t.Errorf("ServerName = %q, want svr (NUL-scrubbed)", m.ServerName)
	}
	if m.Map != "De_MiRaGe" || m.SHA256 != sha || m.Size != 1234 || m.PatchVersion != 14000 ||
		m.TickRate != 64 || m.DurationTicks != 1000 || m.PlaybackTimeS != 15.625 || m.Frames != 900 ||
		m.ClientName != "GOTV" || m.GameDir != "csgo" || m.NetProto != "13371" || m.IsPOV ||
		m.RealRounds != 1 || m.ScoreCT != 1 || m.ScoreT != 0 ||
		m.HalfCT != 1 || m.HalfT != 0 || m.SideSwitches != 0 || m.EntityClasses != 220 ||
		m.EndEntityCount != 80 || m.ParserVersion != "v6.0.0-rc.1" || m.ParseMS != 42 ||
		m.WarningsCount != 1 || m.Status != models.StatusParsing || m.Error != "" {
		t.Errorf("GetMatch mismatch: %+v", m)
	}
	if !m.ExtractedAt.Equal(at) {
		t.Errorf("ExtractedAt = %v, want %v", m.ExtractedAt, at)
	}

	sums, err := s.ListMatches("", "", false)
	if err != nil {
		t.Fatalf("ListMatches: %v", err)
	}
	if len(sums) != 1 {
		t.Fatalf("ListMatches len = %d, want 1", len(sums))
	}
	sum := sums[0]
	if sum.ID != id || sum.Map != "De_MiRaGe" || sum.CTName != "alpha" || sum.TName != "beta" ||
		sum.ScoreCT != 1 || sum.ScoreT != 0 || sum.RealRounds != 1 || sum.DurationS != 15.625 ||
		sum.Size != 1234 || sum.SHA256 != sha || sum.Status != models.StatusParsing {
		t.Errorf("MatchSummary mismatch: %+v", sum)
	}

	// The scoreboard fold cells read stored metric values (not player_stats columns).
	insertSeedMetricValue(t, s, "match_kills", "100", id, 10, true)
	insertSeedMetricValue(t, s, "match_deaths", "100", id, 0, true)
	insertSeedMetricValue(t, s, "match_assists", "100", id, 2, true)
	insertSeedMetricValue(t, s, "match_adr", "100", id, 60, true)
	board, err := s.GetScoreboard(id, "", false)
	if err != nil {
		t.Fatalf("GetScoreboard: %v", err)
	}
	if len(board) != 2 {
		t.Fatalf("GetScoreboard len = %d, want 2", len(board))
	}
	alice, bob := board[0], board[1]
	if alice.SteamID != "100" || alice.Name != "alice" || alice.Side != "ct" || alice.IsBot {
		t.Errorf("alice row mismatch: %+v", alice)
	}
	// KDA is gone from the row (w13d): the stored `match_kda` metric is THE
	// KDA value — a Go-computed copy would be a second presentation of
	// the same number (models.PlayerStatsRow's doc comment).
	if alice.Kills == nil || *alice.Kills != 10 || alice.Deaths == nil || *alice.Deaths != 0 ||
		alice.Assists == nil || *alice.Assists != 2 || alice.ADR == nil || *alice.ADR != 60 {
		t.Errorf("alice stats mismatch: %+v", alice)
	}
	// bob has no stored scoreboard value: each cell is nil (a dash), never 0.
	if bob.Kills != nil || bob.Deaths != nil || bob.Assists != nil || bob.ADR != nil {
		t.Errorf("bob's unstored cells must be nil, got kills=%v deaths=%v assists=%v adr=%v", bob.Kills, bob.Deaths, bob.Assists, bob.ADR)
	}
	if bob.SteamID != "200" || bob.Name != "bob" || bob.Side != "t" {
		t.Errorf("bob row mismatch: %+v", bob)
	}

	// A round's kill count reads kill_credit (the analyze pass's rule), so the
	// two kill events (seq 0 and seq 2) carry the credit a real analysis stores.
	insertKillCredit(t, s, id, 0, 1, 0, 1, 0, "")
	insertKillCredit(t, s, id, 2, 1, 0, 1, 0, "")

	rounds, err := s.GetRounds(id)
	if err != nil {
		t.Fatalf("GetRounds: %v", err)
	}
	if len(rounds) != 1 {
		t.Fatalf("GetRounds len = %d, want 1 (only counted rounds are stored)", len(rounds))
	}
	r1 := rounds[0] // the last round: start 100 to the demo's last tick 1000 at 64 ticks/s
	if r1.Number != 1 || r1.Winner != "ct" || r1.Reason != "CTWin" || r1.DurationS != 14.0625 ||
		r1.MVP != "100" || r1.MVPName != "alice" || r1.MVPReason != "kill" ||
		r1.FirstKillSteam != "100" || r1.FirstKillName != "alice" ||
		r1.FirstDeathSteam != "200" || r1.FirstDeathName != "bob" || r1.Kills == nil || *r1.Kills != 2 ||
		r1.BombSite != "" || r1.EquipCT != 25000 || r1.EquipT != 20000 {
		t.Errorf("round 1 mismatch: %+v", r1)
	}

	detail, err := roundDetailOf(s, id, 1)
	if err != nil {
		t.Fatalf("roundDetailOf: %v", err)
	}
	if detail.Round.Number != 1 {
		t.Errorf("detail round = %+v", detail.Round)
	}
	if len(detail.Economy) != 2 || detail.Economy[0].Side != "ct" || detail.Economy[0].EquipValue != 25000 ||
		detail.Economy[0].MatchID != id || detail.Economy[0].Round != 1 {
		t.Errorf("detail economy mismatch: %+v", detail.Economy)
	}
	if len(detail.Events) != 5 {
		t.Fatalf("detail events len = %d, want 5", len(detail.Events))
	}
	e0 := detail.Events[0]
	if e0.Seq != 0 || e0.Kind != models.EventKill || e0.Attacker != "100" || e0.AttackerName != "alice" ||
		e0.Victim != "200" || e0.VictimName != "bob" || e0.Weapon != "ak47" || !e0.Headshot ||
		!e0.AttackerInAir || // the raw-payload-only kill flag round-trips its column
		e0.Distance != 12.5 || e0.Dmg != 100 || e0.ID == 0 {
		t.Errorf("first event mismatch: %+v", e0)
	}
	// …and a kill WITHOUT the flag stays false (the column default is 0 —
	// no payload ⇒ never guessed).
	if detail.Events[2].AttackerInAir {
		t.Errorf("third event attackerInAir = true, want false: %+v", detail.Events[2])
	}
	if len(detail.Chat) != 1 || detail.Chat[0].Text != "glhf" || detail.Chat[0].Name != "alice" ||
		detail.Chat[0].Kind != "chat" || detail.Chat[0].Channel != "all" {
		t.Errorf("detail chat mismatch: %+v", detail.Chat)
	}

	// A round number with no rounds row is simply not found — the exact
	// match never falls through to "every row of the match" (round 0
	// never exists; negative numbers are ordinary unknowns since the
	// knife/warmup discard).
	if _, err := roundDetailOf(s, id, 0); !errors.Is(err, ErrNotFound) {
		t.Errorf("roundDetailOf(0) err = %v, want ErrNotFound", err)
	}
	if _, err := roundDetailOf(s, id, -1); !errors.Is(err, ErrNotFound) {
		t.Errorf("roundDetailOf(-1) err = %v, want ErrNotFound", err)
	}
	if _, err := roundDetailOf(s, id, 99); !errors.Is(err, ErrNotFound) {
		t.Errorf("roundDetailOf(99) err = %v, want ErrNotFound", err)
	}

	sides, err := s.GetRoundPlayerSides(id)
	if err != nil {
		t.Fatalf("GetRoundPlayerSides: %v", err)
	}
	if len(sides) != 1 || sides[1]["100"] != "ct" || sides[1]["200"] != "t" {
		t.Errorf("round player sides = %v, want round 1: 100→ct 200→t", sides)
	}

	all, err := s.GetEvents(models.EventFilter{MatchID: id})
	if err != nil {
		t.Fatalf("GetEvents: %v", err)
	}
	if len(all) != 5 {
		t.Fatalf("GetEvents len = %d, want 5", len(all))
	}
	// The timeline read path (eventRowCols → scanEventRow) carries the
	// flag too — same column, second scan site.
	if !all[0].AttackerInAir {
		t.Errorf("GetEvents[0].AttackerInAir = false, want true (column in eventRowCols/scanEventRow)")
	}
	det, err := s.GetEvent(all[0].ID)
	if err != nil {
		t.Fatalf("GetEvent: %v", err)
	}
	if det.DetailJSON != `{"k":1}` || det.RawJSON != `{"r":1}` || det.Seq != 0 {
		t.Errorf("GetEvent mismatch: %+v", det)
	}
	if det.PosX == nil || *det.PosX != 123.5 || det.PosY == nil || *det.PosY != -456.25 ||
		det.PosZ == nil || *det.PosZ != 12.0 {
		t.Errorf("GetEvent positions = %v/%v/%v, want 123.5/-456.25/12", det.PosX, det.PosY, det.PosZ)
	}
	// Attacker position (the kills-heatmap source) roundtrips too; the
	// damage event (seq 1) has no attacker position → nil.
	if det.AttackerPosX == nil || *det.AttackerPosX != 10.0 ||
		det.AttackerPosY == nil || *det.AttackerPosY != 20.0 ||
		det.AttackerPosZ == nil || *det.AttackerPosZ != 30.0 {
		t.Errorf("GetEvent attacker positions = %v/%v/%v, want 10/20/30",
			det.AttackerPosX, det.AttackerPosY, det.AttackerPosZ)
	}
	if all[1].AttackerPosX != nil || all[1].AttackerPosY != nil || all[1].AttackerPosZ != nil {
		t.Errorf("GetEvents seq 1 attacker positions = %v/%v/%v, want nil",
			all[1].AttackerPosX, all[1].AttackerPosY, all[1].AttackerPosZ)
	}
	// Event positions roundtrip through every read path: seq 0 (kill) and
	// seq 3 (plant) carry them, seq 1 (damage) stays NULL → nil.
	if all[0].PosX == nil || *all[0].PosX != 123.5 || *all[0].PosY != -456.25 || *all[0].PosZ != 12.0 {
		t.Errorf("GetEvents seq 0 positions = %v/%v/%v, want 123.5/-456.25/12",
			all[0].PosX, all[0].PosY, all[0].PosZ)
	}
	if all[1].PosX != nil || all[1].PosY != nil || all[1].PosZ != nil {
		t.Errorf("GetEvents seq 1 positions = %v/%v/%v, want nil (no source position)",
			all[1].PosX, all[1].PosY, all[1].PosZ)
	}
	if all[3].Kind != models.EventBombPlant || all[3].PosX == nil || *all[3].PosX != 100.0 ||
		*all[3].PosY != -200.0 || *all[3].PosZ != 1.0 {
		t.Errorf("GetEvents plant positions = %+v, want 100/-200/1", all[3])
	}
	if detail.Events[0].PosX == nil || *detail.Events[0].PosX != 123.5 {
		t.Errorf("roundDetailOf event positions = %v, want 123.5", detail.Events[0].PosX)
	}

	// Landmarks (the Replay draw feed): the canonical drawable-kind set —
	// positioned events plus the bomb/grenade/kill fallbacks and round_end
	// (scrubber round-win markers) — through the ONE event query
	// (queryEvents Kinds). Damage without a position is not drawable.
	// Ordering is the caller's concern (the feed merges by tick
	// client-side), so this sorts by tick before asserting.
	drawKinds := []string{
		models.EventKill, models.EventGrenade, models.EventGrenadeThrow,
		models.EventBombPlant, models.EventBombDefuse, models.EventBombExplode,
		models.EventRoundEnd,
	}
	marks, err := s.GetEvents(models.EventFilter{MatchID: id, Kinds: drawKinds})
	if err != nil {
		t.Fatalf("GetEvents(drawKinds): %v", err)
	}
	if len(marks) != 4 {
		t.Fatalf("draw feed len = %d, want 4 (%+v)", len(marks), marks)
	}
	sort.Slice(marks, func(i, j int) bool { return marks[i].Tick < marks[j].Tick })
	if marks[0].Tick != 100 || marks[0].Kind != models.EventKill ||
		marks[1].Tick != 150 || marks[1].Kind != models.EventBombPlant ||
		marks[2].Tick != 200 || marks[2].Kind != models.EventKill ||
		marks[3].Tick != 300 || marks[3].Kind != models.EventRoundEnd {
		t.Errorf("draw feed order = %+v, want kill@100, plant@150, kill@200, round_end@300", marks)
	}
	if marks[0].PosX == nil || *marks[0].PosX != 123.5 {
		t.Errorf("draw feed 0 pos = %v, want 123.5", marks[0].PosX)
	}
	if marks[1].Site != "A" || marks[1].PosX == nil {
		t.Errorf("plant landmark mismatch: %+v", marks[1])
	}
	if marks[2].PosX != nil {
		t.Errorf("kill without a position still included but pos should be nil, got %v", *marks[2].PosX)
	}
	if _, err := s.GetEvent(999999); !errors.Is(err, ErrNotFound) {
		t.Errorf("GetEvent(999999) err = %v, want ErrNotFound", err)
	}

	chat, err := s.GetChat(id, -1, "")
	if err != nil {
		t.Fatalf("GetChat: %v", err)
	}
	if len(chat) != 2 || chat[0].Tick != 5 || chat[1].Tick != 10 {
		t.Errorf("GetChat mismatch: %+v", chat)
	}
	// channel round-trip: the system row keeps '' (no channel), the chat
	// row keeps its stored channel — the read never invents one.
	if chat[0].Channel != "" || chat[1].Channel != "all" {
		t.Errorf("GetChat channels = %q/%q, want \"\"/\"all\"", chat[0].Channel, chat[1].Channel)
	}

	warns, err := s.GetWarnings(id)
	if err != nil {
		t.Fatalf("GetWarnings: %v", err)
	}
	if len(warns.Messages) != 1 || warns.Messages[0] != "nullbyte warning" || warns.Total != 1 {
		t.Errorf("warnings = %+v, want {Messages:[nullbyte warning] Total:1}", warns)
	}
}

// TestGetWarningsCapsWindowAndReportsTotal pins the warnings fetch cap
// (the IPC flood guard): a match with more than WarningsFetchLimit
// warnings yields a bounded window — the FIRST limit rows in seq (emit)
// order, never a random suffix — while Total reports the full count, so
// the view can state the remainder honestly instead of shipping six
// figures of rows over IPC. An under-cap match is untouched by the
// limit: every row, Total == len.
func TestGetWarningsCapsWindowAndReportsTotal(t *testing.T) {
	s := openMem(t)
	const sha = "sha-warn-cap"
	id, err := s.CreateMatchRow("/d/w.dem", sha, 1)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	em := testExtracted(sha, time.Now())
	const total = WarningsFetchLimit + 70
	em.Warnings = make([]string, total)
	for i := range em.Warnings {
		em.Warnings[i] = fmt.Sprintf("warning %04d", i)
	}
	if err := s.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}

	page, err := s.GetWarnings(id)
	if err != nil {
		t.Fatalf("GetWarnings: %v", err)
	}
	if page.Total != total {
		t.Errorf("Total = %d, want the full count %d", page.Total, total)
	}
	if len(page.Messages) != WarningsFetchLimit {
		t.Fatalf("Messages = %d rows, want the capped %d", len(page.Messages), WarningsFetchLimit)
	}
	if page.Messages[0] != "warning 0000" ||
		page.Messages[WarningsFetchLimit-1] != fmt.Sprintf("warning %04d", WarningsFetchLimit-1) {
		t.Errorf("window = %q…%q, want the FIRST %d rows in seq order",
			page.Messages[0], page.Messages[WarningsFetchLimit-1], WarningsFetchLimit)
	}

	// An under-cap match carries every row — the limit never bites.
	em.Warnings = []string{"only one", "only two"}
	if err := s.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted (under cap): %v", err)
	}
	page, err = s.GetWarnings(id)
	if err != nil {
		t.Fatalf("GetWarnings (under cap): %v", err)
	}
	if page.Total != 2 || len(page.Messages) != 2 || page.Messages[0] != "only one" || page.Messages[1] != "only two" {
		t.Errorf("under-cap page = %+v, want both rows and Total 2", page)
	}
}

func TestSaveExtractedReplaces(t *testing.T) {
	s := openMem(t)
	const sha = "sha-replace"
	id, err := s.CreateMatchRow("/d/a.dem", sha, 1)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	em := testExtracted(sha, time.Now())
	if err := s.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted #1: %v", err)
	}
	em.Match.ScoreCT = 13
	if err := s.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted #2: %v", err)
	}

	checks := []struct {
		name string
		n    int
	}{
		{"board", len(mustBoard(t, s, id))},
		{"rounds", len(mustRounds(t, s, id))},
		{"events", len(mustEvents(t, s, models.EventFilter{MatchID: id}))},
		{"chat", len(mustChat(t, s, id, -1))},
		{"warnings", len(mustWarnings(t, s, id).Messages)},
	}
	want := map[string]int{"board": 2, "rounds": 1, "events": 5, "chat": 2, "warnings": 1}
	for _, c := range checks {
		if c.n != want[c.name] {
			t.Errorf("%s count = %d, want %d (no duplicates)", c.name, c.n, want[c.name])
		}
	}
	sides, err := s.GetRoundPlayerSides(id)
	if err != nil {
		t.Fatalf("GetRoundPlayerSides: %v", err)
	}
	if n := len(sides[1]); n != 2 {
		t.Errorf("round-side rows = %d, want 2 (no duplicates)", n)
	}
	m, err := s.GetMatch(id)
	if err != nil {
		t.Fatalf("GetMatch: %v", err)
	}
	if m.ScoreCT != 13 || m.Status != models.StatusParsing {
		t.Errorf("header not updated on replace: %+v", m)
	}
}

func TestListMatches(t *testing.T) {
	s := openMem(t)
	base := time.Now().Truncate(time.Second)
	id1 := saveTestMatch(t, s, "/d/a.dem", "sha1", base)
	id2 := saveTestMatch(t, s, "/d/b.dem", "sha2", base.Add(time.Hour))

	// Retarget match 2's map + teams for the LIKE checks, and give it a
	// roster player match 1 does not have (carol) so the "has player X"
	// facet can exclude a match.
	em := testExtracted("sha2", base.Add(time.Hour))
	em.Match.Map = "de_cache"
	em.Teams = []models.Team{
		{Side: "ct", Name: "gamma", Flag: "pl"},
		{Side: "t", Name: "delta", Flag: "dk"},
	}
	em.Players = append(em.Players, models.Player{SteamID: "300", Name: "carol", Side: "ct"})
	if err := s.SaveExtracted(id2, em); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}

	listed, err := s.ListMatches("", "", false)
	if err != nil {
		t.Fatalf("ListMatches: %v", err)
	}
	if len(listed) != 2 || listed[0].ID != id1 || listed[1].ID != id2 {
		t.Fatalf("default asc order = %+v, want [%d %d]", listed, id1, id2)
	}
	desc, err := s.ListMatches("", "extracted_at", true)
	if err != nil {
		t.Fatalf("ListMatches desc: %v", err)
	}
	if len(desc) != 2 || desc[0].ID != id2 || desc[1].ID != id1 {
		t.Errorf("desc order = %+v, want [%d %d]", desc, id2, id1)
	}

	cases := []struct {
		query string
		want  []int64
	}{
		{"", []int64{id1, id2}},
		{"de_", []int64{id1, id2}}, // case-insensitive across both maps
		{"alph", []int64{id1}},
		{"GAMMA", []int64{id2}}, // case-insensitive team name
		{"/d/b.dem", []int64{id2}},
		{"nothing", nil},
	}
	for _, c := range cases {
		got, err := s.ListMatches(c.query, "", false)
		if err != nil {
			t.Fatalf("ListMatches(%q): %v", c.query, err)
		}
		var ids []int64
		for _, g := range got {
			ids = append(ids, g.ID)
		}
		if len(ids) != len(c.want) {
			t.Errorf("ListMatches(%q) ids = %v, want %v", c.query, ids, c.want)
			continue
		}
		for i := range ids {
			if ids[i] != c.want[i] {
				t.Errorf("ListMatches(%q) ids = %v, want %v", c.query, ids, c.want)
				break
			}
		}
	}

	// Structured filters: the map facet and "has player X" (exact SteamID
	// or name substring) — each ANDed with the free-text query and with
	// each other (store.MatchListFilter).
	filterCases := []struct {
		name   string
		query  string
		filter MatchListFilter
		want   []int64
	}{
		{"map facet", "", MatchListFilter{Map: "cache"}, []int64{id2}},
		{"map facet case-insensitive", "", MatchListFilter{Map: "CACHE"}, []int64{id2}},
		{"map facet substring of the other map", "", MatchListFilter{Map: "mira"}, []int64{id1}},
		{"map facet matches both", "", MatchListFilter{Map: "de_"}, []int64{id1, id2}},
		{"map facet no match", "", MatchListFilter{Map: "ancient"}, nil},
		{"blank map facet is no constraint", "", MatchListFilter{Map: "   "}, []int64{id1, id2}},
		{"player by name", "", MatchListFilter{Player: "carol"}, []int64{id2}},
		{"player by name case-insensitive", "", MatchListFilter{Player: "CAROL"}, []int64{id2}},
		{"player by exact steamid", "", MatchListFilter{Player: "300"}, []int64{id2}},
		{"player on both rosters", "", MatchListFilter{Player: "100"}, []int64{id1, id2}},
		{"player no match", "", MatchListFilter{Player: "nobody"}, nil},
		{"filters combine", "", MatchListFilter{Map: "cache", Player: "carol"}, []int64{id2}},
		{"filters combine to the empty set", "", MatchListFilter{Map: "mira", Player: "carol"}, nil},
		{"free-text AND map", "gamma", MatchListFilter{Map: "cache"}, []int64{id2}},
		{"free-text AND map excludes", "alpha", MatchListFilter{Map: "cache"}, nil},
	}
	for _, c := range filterCases {
		got, err := s.ListMatches(c.query, "", false, c.filter)
		if err != nil {
			t.Fatalf("ListMatches(%s): %v", c.name, err)
		}
		var ids []int64
		for _, g := range got {
			ids = append(ids, g.ID)
		}
		if len(ids) != len(c.want) {
			t.Errorf("ListMatches(%s) ids = %v, want %v", c.name, ids, c.want)
			continue
		}
		for i := range ids {
			if ids[i] != c.want[i] {
				t.Errorf("ListMatches(%s) ids = %v, want %v", c.name, ids, c.want)
				break
			}
		}
	}

	// Bogus sort key falls back to extracted_at ascending.
	bogus, err := s.ListMatches("", "status; DROP TABLE matches", false)
	if err != nil {
		t.Fatalf("ListMatches bogus: %v", err)
	}
	if len(bogus) != 2 || bogus[0].ID != id1 || bogus[1].ID != id2 {
		t.Errorf("bogus sortKey order = %+v, want [%d %d]", bogus, id1, id2)
	}
}

// TestListMapNames pins the distinct-maps read behind the Library map
// facet's suggestions: one entry per stored name (duplicates collapse),
// A→Z in storage order (no case folding — the facet's LIKE is the
// case-insensitive side), and blank/whitespace-only maps never offered.
func TestListMapNames(t *testing.T) {
	s := openMem(t)

	// Empty library → no suggestions at all.
	if got, err := s.ListMapNames(); err != nil || len(got) != 0 {
		t.Fatalf("ListMapNames(empty) = %v, %v; want no rows", got, err)
	}

	base := time.Now().Truncate(time.Second)
	saveTestMatch(t, s, "/d/a.dem", "sha-a", base) // De_MiRaGe (testExtracted's map)

	// saveMap writes one more extracted match with the given map name.
	saveMap := func(path, sha, mapName string) {
		t.Helper()
		em := testExtracted(sha, base)
		em.Match.Map = mapName
		id, err := s.CreateMatchRow(path, sha, 1234)
		if err != nil {
			t.Fatalf("CreateMatchRow: %v", err)
		}
		if err := s.SaveExtracted(id, em); err != nil {
			t.Fatalf("SaveExtracted: %v", err)
		}
	}
	saveMap("/d/b.dem", "sha-b", "de_cache")
	saveMap("/d/d.dem", "sha-d", "de_cache") // same map again — DISTINCT collapses
	saveMap("/d/c.dem", "sha-c", "")         // the schema default: not a suggestion
	saveMap("/d/w.dem", "sha-w", "   ")      // padded blank: not a suggestion either

	got, err := s.ListMapNames()
	if err != nil {
		t.Fatalf("ListMapNames: %v", err)
	}
	want := []string{"De_MiRaGe", "de_cache"}
	if len(got) != len(want) {
		t.Fatalf("ListMapNames = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("ListMapNames = %v, want %v", got, want)
		}
	}
}

func TestGetScoreboardSorting(t *testing.T) {
	s := openMem(t)
	id := saveTestMatch(t, s, "/d/a.dem", "sha-sort", time.Now())
	insertSeedMetricValue(t, s, "match_kills", "100", id, 10, true)
	insertSeedMetricValue(t, s, "match_kills", "200", id, 5, true)

	// Default: kills DESC → alice (10), bob (5).
	board, err := s.GetScoreboard(id, "", false)
	if err != nil {
		t.Fatalf("GetScoreboard: %v", err)
	}
	if len(board) != 2 || board[0].SteamID != "100" || board[1].SteamID != "200" {
		t.Fatalf("default order mismatch: %+v", board)
	}

	// kills ASC → bob first.
	board, err = s.GetScoreboard(id, "match_kills", false)
	if err != nil {
		t.Fatalf("GetScoreboard kills asc: %v", err)
	}
	if board[0].SteamID != "200" || board[1].SteamID != "100" {
		t.Errorf("kills asc order = %+v", board)
	}

	// A retired raw-field key (2026-11-18): production sends no column
	// sort through this path any more — Match folds client-side over
	// the id-keyed seed (foldRows) and the metric columns sort through
	// the frontend's `m:` path — so every key except `match_kills` is
	// unknown. Formerly-valid names answer the same kills-DESC
	// fallback as bogus input, the desc flag ignored (the unknown-key
	// arm fixes both order and direction).
	for _, key := range []string{"match_deaths", "name", "match_two_k"} {
		board, err = s.GetScoreboard(id, key, true)
		if err != nil {
			t.Fatalf("GetScoreboard retired key %q: %v", key, err)
		}
		if board[0].SteamID != "100" || board[1].SteamID != "200" {
			t.Errorf("retired key %q order = %+v, want kills DESC fallback", key, board)
		}
	}

	// Bogus key falls back to default kills DESC.
	board, err = s.GetScoreboard(id, "kd; DROP TABLE players", false)
	if err != nil {
		t.Fatalf("GetScoreboard bogus: %v", err)
	}
	if board[0].SteamID != "100" || board[1].SteamID != "200" {
		t.Errorf("bogus key order = %+v", board)
	}
}

func TestGetEventsFilters(t *testing.T) {
	s := openMem(t)
	id := saveTestMatch(t, s, "/d/a.dem", "sha-events", time.Now())

	get := func(f models.EventFilter) []models.EventRow {
		t.Helper()
		f.MatchID = id
		rows, err := s.GetEvents(f)
		if err != nil {
			t.Fatalf("GetEvents(%+v): %v", f, err)
		}
		return rows
	}

	// Both round bounds open = every round of the match (the read the
	// landmark feed, heatmaps and analytics make).
	if got := get(models.EventFilter{}); len(got) != 5 {
		t.Errorf("open round range → len %d, want 5 (hard cap path)", len(got))
	}
	if got := get(models.EventFilter{Kind: models.EventKill}); len(got) != 2 ||
		got[0].Seq != 0 || got[1].Seq != 2 {
		t.Errorf("kind=kill → %+v", got)
	}
	// The round range is INCLUSIVE and PARTIAL: every fixture event sits
	// in round 1, so a bound excluding it yields empty, while 0 on either
	// side is the OPEN sentinel (round 0 is never a bound to clamp to).
	if got := get(models.EventFilter{RoundFrom: 1, RoundTo: 1}); len(got) != 5 {
		t.Errorf("round 1..1 len = %d, want 5", len(got))
	}
	if got := get(models.EventFilter{RoundFrom: 2}); len(got) != 0 {
		t.Errorf("round >= 2 (open max) → %+v", got)
	}
	if got := get(models.EventFilter{RoundTo: 1}); len(got) != 5 {
		t.Errorf("round <= 1 (open min) len = %d, want 5", len(got))
	}
	if got := get(models.EventFilter{RoundFrom: 0, RoundTo: 0}); len(got) != 5 {
		t.Errorf("0/0 = both sides open → len %d, want 5", len(got))
	}
	// SteamID matches attacker OR victim: 200 is victim of seq 0,1 and
	// attacker of seq 2,3; 100 is attacker of 0,1 and victim of 2.
	if got := get(models.EventFilter{SteamID: "200"}); len(got) != 4 {
		t.Errorf("steam=200 len = %d, want 4 (%+v)", len(got), got)
	}
	if got := get(models.EventFilter{SteamID: "100"}); len(got) != 3 {
		t.Errorf("steam=100 len = %d, want 3", len(got))
	}
	if got := get(models.EventFilter{Limit: 2}); len(got) != 2 || got[0].Seq != 0 || got[1].Seq != 1 {
		t.Errorf("limit=2 → %+v", got)
	}
	if got := get(models.EventFilter{Kind: models.EventKill, RoundFrom: 1, RoundTo: 1, SteamID: "100"}); len(got) != 2 ||
		got[0].Seq != 0 || got[1].Seq != 2 {
		t.Errorf("combined filter → %+v", got)
	}
}

// TestGetEventsKillRole pins the KillRole endpoint clause (the FE's
// killRoleFor(cats) — the Kills/Deaths category separation): with a
// player selected, Kills-only matches the ATTACKER of kind="kill" rows
// only and Deaths-only the VICTIM, while every OTHER kind keeps the
// either-endpoint "involved in" semantics of the plain SteamID clause;
// "any"/"" (both or neither category enabled) is today's behavior, and
// a role WITHOUT a player never fires.
func TestGetEventsKillRole(t *testing.T) {
	s := openMem(t)
	id := saveTestMatch(t, s, "/d/kr.dem", "sha-kill-role", time.Now())

	seqs := func(f models.EventFilter) []int {
		t.Helper()
		f.MatchID = id
		rows, err := s.GetEvents(f)
		if err != nil {
			t.Fatalf("GetEvents(%+v): %v", f, err)
		}
		out := make([]int, len(rows))
		for i, r := range rows {
			out[i] = r.Seq
		}
		return out
	}
	want := func(name string, got, exp []int) {
		t.Helper()
		if len(got) != len(exp) {
			t.Fatalf("%s = %v, want %v", name, got, exp)
		}
		for i := range exp {
			if got[i] != exp[i] {
				t.Fatalf("%s = %v, want %v", name, got, exp)
			}
		}
	}

	// The shared fixture (testExtracted): seq0 kill 100→200, seq1 damage
	// 100→200, seq2 kill 200→100, seq3 bomb_plant by 200, seq4 round_end.
	// No player selected → the role NEVER fires (a role without a player
	// is a no-op): all five rows, role ignored.
	want("role/no player", seqs(models.EventFilter{KillRole: "victim"}), []int{0, 1, 2, 3, 4})

	// Either-endpoint baseline — today's behavior, and what "both or
	// neither category" selects (KillRole "any"/""): 100 attacks seq0/1
	// and is the victim of seq2.
	want("plain steam", seqs(models.EventFilter{SteamID: "100"}), []int{0, 1, 2})
	want("role any", seqs(models.EventFilter{SteamID: "100", KillRole: "any"}), []int{0, 1, 2})
	want("role empty", seqs(models.EventFilter{SteamID: "100", KillRole: ""}), []int{0, 1, 2})

	// Kills-only → "X's kills": kill rows match the ATTACKER only — seq2
	// (100 as victim) drops out — while the NON-kill damage row (seq1,
	// 100 attacks it) keeps either-endpoint.
	want("kills/attacker", seqs(models.EventFilter{SteamID: "100", KillRole: "attacker"}), []int{0, 1})

	// Deaths-only → "X's deaths": kill rows match the VICTIM only — seq0
	// (100 as attacker) drops out — and the non-kill rows are untouched:
	// seq1 (damage, 100 attacks it) still matches either-endpoint.
	want("deaths/victim", seqs(models.EventFilter{SteamID: "100", KillRole: "victim"}), []int{1, 2})

	// Non-kill kinds are NEVER role-scoped ("involved in" stays): with
	// 200 under the victim role only seq2's kill drops (200 is its
	// ATTACKER); the damage row (victim 200) and the bomb plant (by 200)
	// keep matching.
	want("deaths/victim 200", seqs(models.EventFilter{SteamID: "200", KillRole: "victim"}), []int{0, 1, 3})

	// The FE's actual query shapes (fetchTyped passes Kinds + the role
	// together): Deaths+player → only the victim's death; Kills+player →
	// only the attacker's kill.
	want("deaths+player query",
		seqs(models.EventFilter{Kinds: []string{models.EventKill}, SteamID: "100", KillRole: "victim"}), []int{2})
	want("kills+player query",
		seqs(models.EventFilter{Kinds: []string{models.EventKill}, SteamID: "100", KillRole: "attacker"}), []int{0})
}

// TestGetEventsSideTeam pins the Side/Team clauses (the FE's heatmap
// mirror): Side is the endpoint's side AT THE EVENT'S ROUND
// (round_player_sides — swaps at halftime), Team the endpoint's START
// SIDE identity (players' final side through rules.StartSide — constant
// across the switch). Both compose with the player/KillRole clauses,
// invalid literals add no clause (never a guessed filter), and kinds the
// heatmap never covers stay unconstrained (a side filter must not empty
// the round-start feed).
func TestGetEventsSideTeam(t *testing.T) {
	s := openMem(t)
	id := saveTestMatch(t, s, "/d/side.dem", "sha-side-team", time.Now())

	// Re-save with a halftime flip and a round-2 side swap (the sibling
	// TestGetEventsRoundRange pattern): ONE recorded switch → start side
	// = flip(final) — 100 ended ct → STARTED t, 200 ended t → STARTED ct
	// — while the per-round samples swap across the switch (round 1:
	// 100=ct/200=t, round 2: 100=t/200=ct). Two more kills land in
	// round 2 so the flip is observable per endpoint.
	em := testExtracted("sha-side-team", time.Now())
	em.Match.SideSwitches = 1
	em.RoundSides = append(em.RoundSides,
		models.RoundPlayerSide{Round: 2, SteamID: "100", Side: "t"},
		models.RoundPlayerSide{Round: 2, SteamID: "200", Side: "ct"},
	)
	em.Events = append(em.Events,
		models.Event{Tick: 250, Round: 2, Kind: models.EventKill, Attacker: "200", Victim: "100", Weapon: "ak47"},
		models.Event{Tick: 260, Round: 2, Kind: models.EventKill, Attacker: "100", Victim: "200", Weapon: "awp"},
	)
	if err := s.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}

	seqs := func(f models.EventFilter) []int {
		t.Helper()
		f.MatchID = id
		rows, err := s.GetEvents(f)
		if err != nil {
			t.Fatalf("GetEvents(%+v): %v", f, err)
		}
		out := make([]int, len(rows))
		for i, r := range rows {
			out[i] = r.Seq
		}
		return out
	}
	want := func(name string, got, exp []int) {
		t.Helper()
		if len(got) != len(exp) {
			t.Fatalf("%s = %v, want %v", name, got, exp)
		}
		for i := range exp {
			if got[i] != exp[i] {
				t.Fatalf("%s = %v, want %v", name, got, exp)
			}
		}
	}

	// The fixture after the append: seq0 kill r1 100→200, seq1 damage r1
	// 100→200, seq2 kill r1 200→100, seq3 bomb_plant by 200, seq4
	// round_end, seq5 kill r2 200→100, seq6 kill r2 100→200.
	// Invalid literals add NO clause (the KillRole discipline): the
	// whole fixture comes back.
	want("side invalid literal", seqs(models.EventFilter{Side: "CT"}), []int{0, 1, 2, 3, 4, 5, 6})
	want("team invalid literal", seqs(models.EventFilter{Team: "x"}), []int{0, 1, 2, 3, 4, 5, 6})
	want("side empty", seqs(models.EventFilter{Side: ""}), []int{0, 1, 2, 3, 4, 5, 6})

	// Side (no role → kill rows take EITHER endpoint; damage → the
	// damage heatmap's party, the VICTIM): side=ct drops ONLY the damage
	// row (victim 200 was t in round 1) — every kill has a ct endpoint
	// in its own round, and the unconstrained kinds (plant, round_end)
	// pass — a side filter never empties the playerless rows.
	want("side=ct", seqs(models.EventFilter{Side: "ct"}), []int{0, 2, 3, 4, 5, 6})
	// side=t: both endpoints of every kill plus the victim-side damage
	// row qualify (every row involves a t-side player in its round).
	want("side=t", seqs(models.EventFilter{Side: "t"}), []int{0, 1, 2, 3, 4, 5, 6})

	// THE HALFTIME FLIP — side follows the round, not the identity:
	// with the attacker endpoint (kills view), 200's kill in round 2
	// counts for ct (200 flipped INTO ct) while 100's round-2 kill does
	// not (100 flipped INTO t) — the SAME pair swaps across the switch.
	// The damage row rides its victim (200 was t in round 1): it drops
	// under side=ct and passes under side=t.
	want("side=ct kills/attacker (flipped rounds)",
		seqs(models.EventFilter{Side: "ct", KillRole: "attacker"}), []int{0, 3, 4, 5})
	want("side=t kills/attacker (flipped rounds)",
		seqs(models.EventFilter{Side: "t", KillRole: "attacker"}), []int{1, 2, 3, 4, 6})

	// Team IGNORES the flip — identity is constant: 100 STARTED t, so
	// under team=t the attacker endpoint keeps BOTH of 100's kills (the
	// round-2 one that side=ct rejected above), and 200 (started ct)
	// owns the complement. The damage row follows its victim's identity
	// — victim 200 STARTED ct, so it passes team=ct too (identity, not
	// the round-1 side the side=ct clause dropped it on).
	want("team=t kills/attacker (identity, no flip)",
		seqs(models.EventFilter{Team: "t", KillRole: "attacker"}), []int{0, 3, 4, 6})
	want("team=ct kills/attacker (identity)",
		seqs(models.EventFilter{Team: "ct", KillRole: "attacker"}), []int{1, 2, 3, 4, 5})

	// side + team + player + role compose: only seq6 survives — the
	// round-2 kill where 100 was the T-side attacker (side), STARTED t
	// (team), and is the player's kill (role); the damage row passes the
	// player + side halves but drops on the victim's ct identity.
	want("compose side=t team=t player=100 kills/attacker",
		seqs(models.EventFilter{Side: "t", Team: "t", SteamID: "100", KillRole: "attacker"}),
		[]int{6})
}

// TestGetEventsRoundRange pins the EventFilter round bounds: an
// INCLUSIVE, PARTIAL range where 0 = open on that side (round 0 never
// exists, so 0 can only mean "unset"), negative numbers are ordinary
// bounds of the same open range (the old "Round < 0 = all rounds"
// sentinel is gone; no stored round carries them since the knife/warmup
// discard, but the range arithmetic never special-cases them), and both
// bounds open = every round of the match.
func TestGetEventsRoundRange(t *testing.T) {
	s := openMem(t)
	id := saveTestMatch(t, s, "/d/rr.dem", "sha-round-range", time.Now())
	em := testExtracted("sha-round-range", time.Now())
	em.Rounds = []models.Round{
		{Number: -2, StartTick: 10, EndTick: 20},
		{Number: -1, StartTick: 30, EndTick: 40},
		{Number: 1, Winner: "ct", StartTick: 50, EndTick: 100},
		{Number: 2, Winner: "t", StartTick: 100, EndTick: 150},
	}
	em.Events = []models.Event{
		{Seq: 0, Tick: 15, Round: -2, Kind: models.EventKill, Attacker: "100", Victim: "200"},
		{Seq: 1, Tick: 35, Round: -1, Kind: models.EventKill, Attacker: "200", Victim: "100"},
		{Seq: 2, Tick: 60, Round: 1, Kind: models.EventKill, Attacker: "100", Victim: "200"},
		{Seq: 3, Tick: 110, Round: 2, Kind: models.EventKill, Attacker: "200", Victim: "100"},
	}
	if err := s.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}

	ticks := func(f models.EventFilter) []int {
		t.Helper()
		f.MatchID = id
		rows, err := s.GetEvents(f)
		if err != nil {
			t.Fatalf("GetEvents(%+v): %v", f, err)
		}
		out := make([]int, len(rows))
		for i, r := range rows {
			out[i] = r.Tick
		}
		return out
	}
	want := func(name string, got, exp []int) {
		t.Helper()
		if len(got) != len(exp) {
			t.Fatalf("%s = %v, want %v", name, got, exp)
		}
		for i := range exp {
			if got[i] != exp[i] {
				t.Fatalf("%s = %v, want %v", name, got, exp)
			}
		}
	}

	want("both bounds open", ticks(models.EventFilter{}), []int{15, 35, 60, 110})
	want("0/0 = unset", ticks(models.EventFilter{RoundFrom: 0, RoundTo: 0}), []int{15, 35, 60, 110})
	want("min only", ticks(models.EventFilter{RoundFrom: 1}), []int{60, 110})
	want("max only", ticks(models.EventFilter{RoundTo: 1}), []int{15, 35, 60})
	want("inclusive both ends", ticks(models.EventFilter{RoundFrom: 1, RoundTo: 2}), []int{60, 110})
	want("negative bounds are real rounds", ticks(models.EventFilter{RoundFrom: -2, RoundTo: -1}), []int{15, 35})
	want("negative min only", ticks(models.EventFilter{RoundFrom: -1}), []int{35, 60, 110})
	want("negative max only", ticks(models.EventFilter{RoundTo: -1}), []int{15, 35})
	want("negative point range", ticks(models.EventFilter{RoundFrom: -1, RoundTo: -1}), []int{35})
	want("empty range", ticks(models.EventFilter{RoundFrom: 3}), []int{})
	want("empty negative range", ticks(models.EventFilter{RoundFrom: -3, RoundTo: -3}), []int{})
	// Partial range + another filter AND together (the shared whereClause).
	want(
		"range AND attacker",
		ticks(models.EventFilter{RoundFrom: 1, RoundTo: 1, SteamID: "100"}),
		[]int{60},
	)
}

func TestJobsLifecycle(t *testing.T) {
	s := openMem(t)

	j1, err := s.CreateJob("import", "/p\x00ath/a.dem")
	if err != nil {
		t.Fatalf("CreateJob: %v", err)
	}
	jobs, err := s.ListJobs()
	if err != nil {
		t.Fatalf("ListJobs: %v", err)
	}
	if len(jobs) != 1 {
		t.Fatalf("ListJobs len = %d, want 1", len(jobs))
	}
	j := jobs[0]
	if j.ID != j1 || j.Kind != "import" || j.Path != "/path/a.dem" ||
		j.Status != models.JobQueued || j.Stage != models.StageQueued || j.Progress != 0 ||
		j.Error != "" || j.StartedAt != nil || j.FinishedAt != nil || j.MatchID != 0 || j.CreatedAt.IsZero() {
		t.Errorf("fresh job mismatch: %+v", j)
	}

	if err := s.SetJobMatch(j1, 7); err != nil {
		t.Fatalf("SetJobMatch: %v", err)
	}
	if err := s.UpdateJob(j1, models.JobRunning, models.StageParse, 0.5, ""); err != nil {
		t.Fatalf("UpdateJob running: %v", err)
	}
	jobs, err = s.ListJobs()
	if err != nil {
		t.Fatalf("ListJobs: %v", err)
	}
	j = jobs[0]
	if j.Status != models.JobRunning || j.Stage != models.StageParse || j.Progress != 0.5 ||
		j.MatchID != 7 || j.StartedAt == nil || j.FinishedAt != nil {
		t.Errorf("running job mismatch: %+v", j)
	}

	if err := s.UpdateJob(j1, models.JobDone, models.StageDone, 1, ""); err != nil {
		t.Fatalf("UpdateJob done: %v", err)
	}
	jobs, _ = s.ListJobs()
	if jobs[0].Status != models.JobDone || jobs[0].FinishedAt == nil {
		t.Errorf("done job mismatch: %+v", jobs[0])
	}

	if err := s.UpdateJob(999999, models.JobRunning, models.StageParse, 0, ""); !errors.Is(err, ErrNotFound) {
		t.Errorf("UpdateJob(999999) err = %v, want ErrNotFound", err)
	}

	j2, err := s.CreateJob("reprocess", "/b.dem")
	if err != nil {
		t.Fatalf("CreateJob #2: %v", err)
	}
	if err := s.CancelJob(j2); err != nil {
		t.Fatalf("CancelJob: %v", err)
	}
	if err := s.CancelJob(999999); !errors.Is(err, ErrNotFound) {
		t.Errorf("CancelJob(999999) err = %v, want ErrNotFound", err)
	}
	jobs, err = s.ListJobs()
	if err != nil {
		t.Fatalf("ListJobs: %v", err)
	}
	// created_at DESC, id DESC → j2 first.
	if len(jobs) != 2 || jobs[0].ID != j2 || jobs[1].ID != j1 {
		t.Fatalf("job order = %+v", jobs)
	}
	if jobs[0].Status != models.JobCancelled || jobs[0].FinishedAt == nil {
		t.Errorf("cancelled job mismatch: %+v", jobs[0])
	}
}

func TestOpenMarksStaleJobsInterrupted(t *testing.T) {
	s, path := openFileStore(t)

	done, err := s.CreateJob("import", "/done.dem")
	if err != nil {
		t.Fatalf("CreateJob: %v", err)
	}
	if err := s.UpdateJob(done, models.JobRunning, models.StageParse, 0.1, ""); err != nil {
		t.Fatalf("UpdateJob running: %v", err)
	}
	if err := s.UpdateJob(done, models.JobDone, models.StageDone, 1, ""); err != nil {
		t.Fatalf("UpdateJob done: %v", err)
	}
	stale, err := s.CreateJob("import", "/stale.dem")
	if err != nil {
		t.Fatalf("CreateJob #2: %v", err)
	}
	if err := s.UpdateJob(stale, models.JobRunning, models.StageParse, 0.4, ""); err != nil {
		t.Fatalf("UpdateJob running #2: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	s2, err := Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer func() { _ = s2.Close() }()
	jobs, err := s2.ListJobs()
	if err != nil {
		t.Fatalf("ListJobs: %v", err)
	}
	if len(jobs) != 2 {
		t.Fatalf("ListJobs len = %d, want 2", len(jobs))
	}
	byID := map[int64]models.Job{}
	for _, j := range jobs {
		byID[j.ID] = j
	}
	if j := byID[stale]; j.Status != models.JobFailed || j.Error != interruptedJobErr || j.FinishedAt == nil {
		t.Errorf("stale job = %+v, want failed/%q", j, interruptedJobErr)
	}
	if j := byID[done]; j.Status != models.JobDone {
		t.Errorf("done job changed on reopen: %+v", j)
	}
}

// TestFindPendingJobLookups pins the two dedupe/coalesce lookups: only
// queued/running jobs count as pending (terminal ones never merge a new
// request), path matches exactly as stored, match matches the linked
// reprocess job, and the newest pending job wins when several qualify.
func TestFindPendingJobLookups(t *testing.T) {
	s := openMem(t)

	// Nothing pending yet.
	if _, found, err := s.FindPendingJobByPath("/p/a.dem"); err != nil || found {
		t.Errorf("FindPendingJobByPath(fresh) = (%v, %v), want (false, nil)", found, err)
	}
	if _, found, err := s.FindPendingJobByMatch(7); err != nil || found {
		t.Errorf("FindPendingJobByMatch(fresh) = (%v, %v), want (false, nil)", found, err)
	}

	a, err := s.CreateJob("import", "/p/a.dem")
	if err != nil {
		t.Fatalf("CreateJob: %v", err)
	}
	// Queued → pending.
	if job, found, err := s.FindPendingJobByPath("/p/a.dem"); err != nil || !found || job.ID != a {
		t.Errorf("FindPendingJobByPath(queued) = (%+v, %v, %v), want job %d", job, found, err, a)
	}
	// A different path never matches (no fuzzy join).
	if _, found, err := s.FindPendingJobByPath("/p/other.dem"); err != nil || found {
		t.Errorf("FindPendingJobByPath(other path) found = %v, want false", found)
	}
	// Running → still pending.
	if err := s.UpdateJob(a, models.JobRunning, models.StageParse, 0.3, ""); err != nil {
		t.Fatalf("UpdateJob running: %v", err)
	}
	if job, found, err := s.FindPendingJobByPath("/p/a.dem"); err != nil || !found || job.ID != a {
		t.Errorf("FindPendingJobByPath(running) = (%+v, %v, %v), want job %d", job, found, err, a)
	}
	// Terminal → not pending (a finished job must not swallow a new
	// request — that path already imported).
	if err := s.UpdateJob(a, models.JobDone, models.StageDone, 1, ""); err != nil {
		t.Fatalf("UpdateJob done: %v", err)
	}
	if _, found, err := s.FindPendingJobByPath("/p/a.dem"); err != nil || found {
		t.Errorf("FindPendingJobByPath(done) found = %v, want false", found)
	}

	// Match lookup: linked reprocess job, pending → found.
	b, err := s.CreateJob("reprocess", "/p/b.dem")
	if err != nil {
		t.Fatalf("CreateJob #2: %v", err)
	}
	if err := s.SetJobMatch(b, 7); err != nil {
		t.Fatalf("SetJobMatch: %v", err)
	}
	if job, found, err := s.FindPendingJobByMatch(7); err != nil || !found || job.ID != b {
		t.Errorf("FindPendingJobByMatch(7) = (%+v, %v, %v), want job %d", job, found, err, b)
	}
	if _, found, err := s.FindPendingJobByMatch(8); err != nil || found {
		t.Errorf("FindPendingJobByMatch(8) found = %v, want false", found)
	}
	// Cancelled → not pending (a dequeued reprocess coalesces nothing).
	if err := s.CancelJob(b); err != nil {
		t.Fatalf("CancelJob: %v", err)
	}
	if _, found, err := s.FindPendingJobByMatch(7); err != nil || found {
		t.Errorf("FindPendingJobByMatch(cancelled) found = %v, want false", found)
	}

	// Several pending on one path → the NEWEST wins (created_at DESC, id DESC).
	c1, err := s.CreateJob("import", "/p/twin.dem")
	if err != nil {
		t.Fatalf("CreateJob twin 1: %v", err)
	}
	c2, err := s.CreateJob("import", "/p/twin.dem")
	if err != nil {
		t.Fatalf("CreateJob twin 2: %v", err)
	}
	if job, found, err := s.FindPendingJobByPath("/p/twin.dem"); err != nil || !found || job.ID != c2 {
		t.Errorf("FindPendingJobByPath(twins) = (%d, %v, %v), want the newest %d", job.ID, found, err, c2)
	}
	if c1 == c2 {
		t.Fatal("test setup: twin jobs share an id")
	}
}

// TestUpdateJobProgressRunningOnly pins the progress writer's status
// guard: it stamps stage/progress on a running job, and writes NOTHING
// on a queued or terminal job — in particular it must never resurrect a
// job a concurrent Cancel already moved to cancelled (UpdateJob, the
// explicit lifecycle writer, has no such guard).
func TestUpdateJobProgressRunningOnly(t *testing.T) {
	s := openMem(t)
	id, err := s.CreateJob("import", "/p/progress.dem")
	if err != nil {
		t.Fatalf("CreateJob: %v", err)
	}
	// Queued: not running → untouched.
	if err := s.UpdateJobProgress(id, models.StageHash, 0.05); err != nil {
		t.Fatalf("UpdateJobProgress(queued): %v", err)
	}
	if j := jobByID(t, s, id); j.Stage != models.StageQueued || j.Progress != 0 {
		t.Errorf("queued job after progress write = %q/%v, want queued/0", j.Stage, j.Progress)
	}
	// Running: stamped.
	if err := s.UpdateJob(id, models.JobRunning, models.StageQueued, 0, ""); err != nil {
		t.Fatalf("UpdateJob running: %v", err)
	}
	if err := s.UpdateJobProgress(id, models.StageParse, 0.42); err != nil {
		t.Fatalf("UpdateJobProgress(running): %v", err)
	}
	if j := jobByID(t, s, id); j.Stage != models.StageParse || j.Progress != 0.42 {
		t.Errorf("running job after progress write = %q/%v, want parse/0.42", j.Stage, j.Progress)
	}
	// Cancelled: not running → the write must not resurrect it.
	if err := s.CancelJob(id); err != nil {
		t.Fatalf("CancelJob: %v", err)
	}
	if err := s.UpdateJobProgress(id, models.StageParse, 0.9); err != nil {
		t.Fatalf("UpdateJobProgress(cancelled): %v", err)
	}
	j := jobByID(t, s, id)
	if j.Status != models.JobCancelled {
		t.Errorf("status after a progress write racing Cancel = %q, want cancelled", j.Status)
	}
	if j.Progress != 0.42 {
		t.Errorf("progress after a post-cancel write = %v, want the pre-cancel 0.42", j.Progress)
	}
	// Unknown id: progress is advisory, an absent row is not an error.
	if err := s.UpdateJobProgress(999999, models.StageParse, 0.5); err != nil {
		t.Errorf("UpdateJobProgress(unknown) err = %v, want nil", err)
	}
}

// jobByID returns the one job row (tests here create at most a handful).
func jobByID(t *testing.T, s *Store, id int64) models.Job {
	t.Helper()
	jobs, err := s.ListJobs()
	if err != nil {
		t.Fatalf("ListJobs: %v", err)
	}
	for _, j := range jobs {
		if j.ID == id {
			return j
		}
	}
	t.Fatalf("job %d not found", id)
	return models.Job{}
}

// TestOpenMarksStaleMatchesInterrupted is the matches half of the crash
// repair (beside TestOpenMarksStaleJobsInterrupted): rows left
// queued/parsing with NO live job become failed "interrupted by restart"
// — the jobs repair runs first, so a row whose job just failed counts as
// jobless — while rows that are ready (or already failed) stay put. The
// point: a dead worker must never leave a match row stuck behind a queue
// that no longer exists (its Reprocess/Delete buttons would be disabled
// forever).
func TestOpenMarksStaleMatchesInterrupted(t *testing.T) {
	s, path := openFileStore(t)

	// A: parsing with a RUNNING job (the crash shape) → both repaired.
	a, err := s.CreateMatchRow("/d/a.dem", "sha-crash-a", 1)
	if err != nil {
		t.Fatalf("CreateMatchRow A: %v", err)
	}
	if err := s.SetMatchStatus(a, models.StatusParsing, ""); err != nil {
		t.Fatalf("SetMatchStatus A: %v", err)
	}
	jobA, err := s.CreateJob("reprocess", "/d/a.dem")
	if err != nil {
		t.Fatalf("CreateJob A: %v", err)
	}
	if err := s.SetJobMatch(jobA, a); err != nil {
		t.Fatalf("SetJobMatch A: %v", err)
	}
	if err := s.UpdateJob(jobA, models.JobRunning, models.StageParse, 0.5, ""); err != nil {
		t.Fatalf("UpdateJob A: %v", err)
	}

	// B: queued with NO job at all (an import that died before linking)
	// → repaired.
	b, err := s.CreateMatchRow("/d/b.dem", "sha-crash-b", 1)
	if err != nil {
		t.Fatalf("CreateMatchRow B: %v", err)
	}

	// C: parsing whose job already finished (no live job) → repaired.
	c, err := s.CreateMatchRow("/d/c.dem", "sha-crash-c", 1)
	if err != nil {
		t.Fatalf("CreateMatchRow C: %v", err)
	}
	if err := s.SetMatchStatus(c, models.StatusParsing, ""); err != nil {
		t.Fatalf("SetMatchStatus C: %v", err)
	}
	jobC, err := s.CreateJob("import", "/d/c.dem")
	if err != nil {
		t.Fatalf("CreateJob C: %v", err)
	}
	if err := s.SetJobMatch(jobC, c); err != nil {
		t.Fatalf("SetJobMatch C: %v", err)
	}
	if err := s.UpdateJob(jobC, models.JobFailed, models.StageParse, 0.5, "boom"); err != nil {
		t.Fatalf("UpdateJob C: %v", err)
	}

	// D: ready → untouched. E: failed → untouched.
	d, err := s.CreateMatchRow("/d/d.dem", "sha-crash-d", 1)
	if err != nil {
		t.Fatalf("CreateMatchRow D: %v", err)
	}
	if err := s.SetMatchStatus(d, models.StatusReady, ""); err != nil {
		t.Fatalf("SetMatchStatus D: %v", err)
	}
	e, err := s.CreateMatchRow("/d/e.dem", "sha-crash-e", 1)
	if err != nil {
		t.Fatalf("CreateMatchRow E: %v", err)
	}
	if err := s.SetMatchStatus(e, models.StatusFailed, "boom"); err != nil {
		t.Fatalf("SetMatchStatus E: %v", err)
	}

	if err := s.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	s2, err := Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer func() { _ = s2.Close() }()

	for _, id := range []int64{a, b, c} {
		m, err := s2.GetMatch(id)
		if err != nil {
			t.Fatalf("GetMatch(%d): %v", id, err)
		}
		if m.Status != models.StatusFailed || m.Error != interruptedJobErr {
			t.Errorf("stuck match %d = %q/%q, want failed/%q", id, m.Status, m.Error, interruptedJobErr)
		}
	}
	for _, tc := range []struct {
		id     int64
		want   string
		errMsg string
	}{{d, models.StatusReady, ""}, {e, models.StatusFailed, "boom"}} {
		m, err := s2.GetMatch(tc.id)
		if err != nil {
			t.Fatalf("GetMatch(%d): %v", tc.id, err)
		}
		if m.Status != tc.want || m.Error != tc.errMsg {
			t.Errorf("match %d after reopen = %q/%q, want %q/%q", tc.id, m.Status, m.Error, tc.want, tc.errMsg)
		}
	}
	// The running job was repaired first (jobs before matches).
	if j := jobByID(t, s2, jobA); j.Status != models.JobFailed || j.Error != interruptedJobErr {
		t.Errorf("stale job = %q/%q, want failed/%q", j.Status, j.Error, interruptedJobErr)
	}
}

func TestSetMatchStatus(t *testing.T) {
	s := openMem(t)
	id, err := s.CreateMatchRow("/d/a.dem", "sha-status", 1)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	if err := s.SetMatchStatus(id, models.StatusParsing, ""); err != nil {
		t.Fatalf("SetMatchStatus: %v", err)
	}
	m, err := s.GetMatch(id)
	if err != nil {
		t.Fatalf("GetMatch: %v", err)
	}
	if m.Status != models.StatusParsing {
		t.Errorf("status = %q, want parsing", m.Status)
	}
	if err := s.SetMatchStatus(id, models.StatusFailed, "bad\x00input"); err != nil {
		t.Fatalf("SetMatchStatus failed: %v", err)
	}
	m, _ = s.GetMatch(id)
	if m.Error != "badinput" {
		t.Errorf("error = %q, want NUL-scrubbed badinput", m.Error)
	}
	if err := s.SetMatchStatus(999999, models.StatusReady, ""); !errors.Is(err, ErrNotFound) {
		t.Errorf("SetMatchStatus(999999) err = %v, want ErrNotFound", err)
	}
}

func TestDeleteMatchData(t *testing.T) {
	s := openMem(t)
	id := saveTestMatch(t, s, "/d/a.dem", "sha-del", time.Now())

	if err := s.DeleteMatchData(id); err != nil {
		t.Fatalf("DeleteMatchData: %v", err)
	}
	if _, err := s.GetMatch(id); !errors.Is(err, ErrNotFound) {
		t.Errorf("GetMatch after delete err = %v, want ErrNotFound", err)
	}
	if sums, err := s.ListMatches("", "", false); err != nil || len(sums) != 0 {
		t.Errorf("ListMatches after delete = %v, %v; want empty", sums, err)
	}
	if err := s.DeleteMatchData(id); !errors.Is(err, ErrNotFound) {
		t.Errorf("second DeleteMatchData err = %v, want ErrNotFound", err)
	}
}

func mustBoard(t *testing.T, s *Store, id int64) []models.PlayerStatsRow {
	t.Helper()
	b, err := s.GetScoreboard(id, "", false)
	if err != nil {
		t.Fatalf("GetScoreboard: %v", err)
	}
	return b
}

func mustRounds(t *testing.T, s *Store, id int64) []models.RoundRow {
	t.Helper()
	r, err := s.GetRounds(id)
	if err != nil {
		t.Fatalf("GetRounds: %v", err)
	}
	return r
}

func mustEvents(t *testing.T, s *Store, f models.EventFilter) []models.EventRow {
	t.Helper()
	e, err := s.GetEvents(f)
	if err != nil {
		t.Fatalf("GetEvents: %v", err)
	}
	return e
}

func mustChat(t *testing.T, s *Store, id int64, round int) []models.ChatRow {
	t.Helper()
	c, err := s.GetChat(id, round, "")
	if err != nil {
		t.Fatalf("GetChat: %v", err)
	}
	return c
}

func mustWarnings(t *testing.T, s *Store, id int64) models.WarningListPage {
	t.Helper()
	w, err := s.GetWarnings(id)
	if err != nil {
		t.Fatalf("GetWarnings: %v", err)
	}
	return w
}

// TestGetBlindFlashDetails pins the analytics payload side channel: only
// blind rows contribute, keyed by their match-scoped seq (the key
// models.Event.Seq carries into Utility), detail_json roundtrips, and
// other kinds/matches stay out.
func TestGetBlindFlashDetails(t *testing.T) {
	s := openMem(t)
	id, err := s.CreateMatchRow("/demos/flash.dem", "sha-flash-details", 0)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	if err := s.SaveExtracted(id, &models.ExtractedMatch{Events: []models.Event{
		{Tick: 100, Round: 1, Kind: models.EventBlind, Attacker: "100", Victim: "200",
			DetailJSON: `{"player":"bob","flashDurationMs":3200}`},
		{Tick: 101, Round: 1, Kind: models.EventBlind, Attacker: "100", Victim: "300"},
		{Tick: 102, Round: 1, Kind: models.EventKill, Attacker: "100", Victim: "200",
			DetailJSON: `{"not":"blind"}`},
	}}); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	det, err := s.GetBlindFlashDetails(id)
	if err != nil {
		t.Fatalf("GetBlindFlashDetails: %v", err)
	}
	if len(det) != 2 {
		t.Fatalf("GetBlindFlashDetails len = %d (%v), want 2 blind rows only", len(det), det)
	}
	if det[0] != `{"player":"bob","flashDurationMs":3200}` {
		t.Errorf("seq 0 detail = %q, want the stored flashDurationMs payload", det[0])
	}
	if det[1] != "" {
		t.Errorf("seq 1 detail = %q, want empty (no detail stored)", det[1])
	}
	other, err := s.CreateMatchRow("/demos/other.dem", "sha-other", 0)
	if err != nil {
		t.Fatalf("CreateMatchRow(other): %v", err)
	}
	if d, err := s.GetBlindFlashDetails(other); err != nil || len(d) != 0 {
		t.Errorf("empty match = %v, %v; want empty map, nil", d, err)
	}
}

// TestGetBlindFlashDurations pins the replay's flash-white side channel:
// only THIS match's blind rows contribute, keyed by match-scoped seq;
// a blind row without flashDurationMs — and one with a malformed
// payload — map to 0 instead of erroring (json_valid guards the
// json_extract), and other kinds stay out.
func TestGetBlindFlashDurations(t *testing.T) {
	s := openMem(t)
	id, err := s.CreateMatchRow("/demos/flash-dur.dem", "sha-blind-durations", 0)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	if err := s.SaveExtracted(id, &models.ExtractedMatch{Events: []models.Event{
		{Tick: 100, Round: 1, Kind: models.EventBlind, Victim: "200",
			DetailJSON: `{"player":"bob","flashDurationMs":3200}`},
		{Tick: 101, Round: 1, Kind: models.EventBlind, Victim: "300"}, // no detail → 0
		{Tick: 102, Round: 1, Kind: models.EventBlind, Victim: "400",
			DetailJSON: `{not json`}, // malformed → json_valid guards → 0
		{Tick: 103, Round: 1, Kind: models.EventKill, Victim: "200",
			DetailJSON: `{"flashDurationMs":999}`}, // not a blind row
	}}); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	ms, err := s.GetBlindFlashDurations(id)
	if err != nil {
		t.Fatalf("GetBlindFlashDurations: %v", err)
	}
	if len(ms) != 3 {
		t.Fatalf("GetBlindFlashDurations len = %d (%v), want 3 blind rows only", len(ms), ms)
	}
	if ms[0] == nil || *ms[0] != 3200 {
		t.Errorf("seq 0 ms = %v, want the stored flashDurationMs (3200)", ms[0])
	}
	// A missing or non-numeric payload is nil (no recorded duration), never 0.
	if ms[1] != nil || ms[2] != nil {
		t.Errorf("seq 1/2 ms = %v/%v, want nil/nil (missing or malformed payload)", ms[1], ms[2])
	}
	other, err := s.CreateMatchRow("/demos/other.dem", "sha-other-durations", 0)
	if err != nil {
		t.Fatalf("CreateMatchRow(other): %v", err)
	}
	if m, err := s.GetBlindFlashDurations(other); err != nil || len(m) != 0 {
		t.Errorf("empty match = %v, %v; want empty map, nil", m, err)
	}
}

// TestDeathDropsReadAsWeaponDropEvents pins the drop read side: a death_drops row
// reads as a weapon_drop event through every typed-event read, in timeline
// order (the kill, then its gun, util and kit drops), under the same filters
// as the events table, with a negative id that routes GetEvent and
// GetEventDetails to the drop row.
func TestDeathDropsReadAsWeaponDropEvents(t *testing.T) {
	s := openMem(t)
	id, err := s.CreateMatchRow("/demos/drops.dem", "sha-drop-reads", 0)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	if err := s.SaveExtracted(id, &models.ExtractedMatch{
		Players: []models.Player{{SteamID: "300", Name: "carol"}, {SteamID: "100", Name: "alice"}},
		Events: []models.Event{
			{Tick: 100, Round: 1, Kind: models.EventKill, Attacker: "100", Victim: "300", Weapon: "ak47"},
			{Tick: 200, Round: 2, Kind: models.EventKill, Attacker: "100", Victim: "300", Weapon: "awp"},
		},
	}); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	x, y, z := 1.5, 2.5, 3.5
	if err := s.ReplaceDeathDrops(id, []models.DeathDrop{
		{Seq: 0, Round: 1, Tick: 100, SteamID: "300", Kind: "gun", Item: "AK-47", Mag: intPtr(30), Reserve: intPtr(90), X: &x, Y: &y, Z: &z},
		{Seq: 0, Round: 1, Tick: 100, SteamID: "300", Kind: "util", Item: "HE Grenade", X: &x, Y: &y, Z: &z},
		{Seq: 0, Round: 1, Tick: 100, SteamID: "300", Kind: "kit", Item: "Defuse Kit", X: &x, Y: &y, Z: &z},
		{Seq: 1, Round: 2, Tick: 200, SteamID: "300", Kind: "gun", Item: "AWP", Mag: intPtr(5), Reserve: intPtr(10)},
	}); err != nil {
		t.Fatalf("ReplaceDeathDrops: %v", err)
	}

	all, err := s.GetEvents(models.EventFilter{MatchID: id, Limit: 100})
	if err != nil {
		t.Fatalf("GetEvents: %v", err)
	}
	var kinds []string
	for _, r := range all {
		kinds = append(kinds, r.Kind)
	}
	wantKinds := []string{"kill", "weapon_drop", "weapon_drop", "weapon_drop", "kill", "weapon_drop"}
	if !reflect.DeepEqual(kinds, wantKinds) {
		t.Fatalf("GetEvents kinds = %v, want %v (kill, then its gun, util, kit drops)", kinds, wantKinds)
	}
	gun := all[1]
	if gun.ID >= 0 || gun.Weapon != "AK-47" || gun.Attacker != "300" || gun.Round != 1 || gun.Tick != 100 ||
		gun.PosX == nil || *gun.PosX != x || gun.Seq != all[0].Seq {
		t.Fatalf("gun drop row = %+v, want a negative id, the gun, the victim, the kill's seq and the position", gun)
	}
	if gun.AttackerName != "carol" {
		t.Errorf("gun drop attacker name = %q, want carol", gun.AttackerName)
	}
	if all[0].ID < 0 {
		t.Errorf("kill row id = %d, want the events id (positive)", all[0].ID)
	}

	weapons, err := s.GetEvents(models.EventFilter{MatchID: id, Kinds: []string{"weapon_drop"}, Limit: 100})
	if err != nil {
		t.Fatalf("GetEvents(kinds): %v", err)
	}
	if len(weapons) != 4 {
		t.Fatalf("weapon_drop kinds filter = %d rows, want 4", len(weapons))
	}
	if r, err := s.GetEvents(models.EventFilter{MatchID: id, RoundFrom: 2, RoundTo: 2, Limit: 100}); err != nil || len(r) != 2 {
		t.Errorf("round 2 = %d rows (%v), want the kill and its gun drop", len(r), err)
	}
	if r, err := s.GetEvents(models.EventFilter{MatchID: id, Weapon: "AK-47", Limit: 100}); err != nil || len(r) != 1 || r[0].Kind != "weapon_drop" {
		t.Errorf("weapon filter = %+v (%v), want the AK-47 drop only", r, err)
	}
	if r, err := s.GetEvents(models.EventFilter{MatchID: id, SteamID: "100", Limit: 100}); err != nil || len(r) != 2 {
		t.Errorf("attacker alice = %d rows (%v), want her two kills and no drops", len(r), err)
	}
	if keys, err := s.GetEventKeys(models.EventFilter{MatchID: id, Kind: "weapon_drop"}); err != nil || len(keys) != 4 || keys[0].ID >= 0 {
		t.Errorf("event keys = %+v (%v), want four negative-id drop keys", keys, err)
	}

	got, err := s.GetEvent(gun.ID)
	if err != nil {
		t.Fatalf("GetEvent(drop): %v", err)
	}
	if got.Kind != "weapon_drop" || !strings.Contains(got.DetailJSON, `"mag":30`) || !strings.Contains(got.DetailJSON, `"cat":"gun"`) {
		t.Errorf("GetEvent(drop) detail = %q, want the gun's cat and mag", got.DetailJSON)
	}
	det, err := s.GetEventDetails([]int64{all[0].ID, gun.ID, 999999})
	if err != nil {
		t.Fatalf("GetEventDetails: %v", err)
	}
	if len(det) != 2 || det[0].ID != all[0].ID || det[1].ID != gun.ID {
		t.Errorf("GetEventDetails = %d rows, want the kill then the gun in input order, unknown id skipped", len(det))
	}

	multi := 0
	if err := s.ForEachEventsForMatches(models.EventFilter{Kinds: []string{"weapon_drop"}}, []int64{id}, func(rows []MatchEventRow) error {
		multi += len(rows)
		return nil
	}); err != nil {
		t.Fatalf("ForEachEventsForMatches: %v", err)
	}
	if multi != 4 {
		t.Errorf("multi-match drops = %d, want 4", multi)
	}

	other, err := s.CreateMatchRow("/demos/other-drops.dem", "sha-other-drops", 0)
	if err != nil {
		t.Fatalf("CreateMatchRow(other): %v", err)
	}
	if r, err := s.GetEvents(models.EventFilter{MatchID: other, Limit: 100}); err != nil || len(r) != 0 {
		t.Errorf("empty match = %v, %v; want no rows", r, err)
	}
}

// A round's duration runs from its start to the next round's start, not to
// its win tick (EndTick is the win). The last round runs to the demo's last
// tick, and falls back to its win tick only when the demo ends before it.
func TestRoundDurationRunsToNextStart(t *testing.T) {
	s := openMem(t)
	id := saveTestMatch(t, s, "/d/dur.dem", "sha-round-dur", time.Now())
	em := testExtracted("sha-round-dur", time.Now())
	em.Match.DurationTicks = 1000
	em.Rounds = []models.Round{
		{Number: 1, Winner: "ct", StartTick: 100, EndTick: 150},
		{Number: 2, Winner: "t", StartTick: 300, EndTick: 350},
		{Number: 3, Winner: "ct", StartTick: 500, EndTick: 560},
	}
	if err := s.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	rounds := mustRounds(t, s, id)
	want := []float64{200.0 / 64, 200.0 / 64, 500.0 / 64}
	if len(rounds) != len(want) {
		t.Fatalf("rounds = %d, want %d", len(rounds), len(want))
	}
	for i, r := range rounds {
		if r.DurationS != want[i] {
			t.Errorf("round %d duration = %v, want %v", r.Number, r.DurationS, want[i])
		}
	}
}

func intPtr(n int) *int { return &n }

// TestMatchWeaponDropsReadsZeroForADropLessPlayer pins the match_weapon_drops
// known answer: every player who attacks in the match is a subject, a player
// with no death_drops rows reads 0 (not missing), and a player with drops reads
// their count.
func TestMatchWeaponDropsReadsZeroForADropLessPlayer(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "weapon-drops.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	id, err := s.CreateMatchRow("/demos/weapon-drops.dem", "sha-weapon-drops", 0)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	if err := s.SaveExtracted(id, &models.ExtractedMatch{Events: []models.Event{
		{Tick: 100, Round: 1, Kind: models.EventKill, Attacker: "100", Victim: "300", Weapon: "ak47"},
		{Tick: 200, Round: 1, Kind: models.EventKill, Attacker: "300", Victim: "200", Weapon: "awp"},
	}}); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	if err := s.ReplaceDeathDrops(id, []models.DeathDrop{
		{Seq: 0, Round: 1, Tick: 100, SteamID: "300", Kind: "gun", Item: "AK-47", Mag: intPtr(30), Reserve: intPtr(90)},
	}); err != nil {
		t.Fatalf("ReplaceDeathDrops: %v", err)
	}
	const expr = "SELECT grp AS subject_key, '' AS dim, v AS value FROM (SELECT subj.match_id AS mid, subj.steam_id AS grp, SUM(COALESCE(dd.n, 0)) AS v FROM (SELECT DISTINCT match_id, attacker AS steam_id FROM events WHERE events.match_id = :match_id AND (attacker <> '' AND NOT is_bot_key(events.attacker))) subj LEFT JOIN (SELECT steam_id, COUNT(*) AS n FROM death_drops WHERE death_drops.match_id = :match_id GROUP BY steam_id) dd ON dd.steam_id = subj.steam_id WHERE subj.match_id = :match_id GROUP BY mid, grp ORDER BY mid, grp) WHERE mid = :match_id"
	res, err := s.QueryMetric(context.Background(), expr, []any{sql.Named("match_id", id)})
	if err != nil {
		t.Fatalf("QueryMetric: %v", err)
	}
	got := map[string]any{}
	for _, r := range res.Rows {
		got[fmt.Sprint(r[0])] = r[2]
	}
	want := map[string]any{"100": int64(0), "300": int64(1)}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("match_weapon_drops = %v, want %v (the drop-less attacker reads 0)", got, want)
	}
}

// TestEventRowKillCredit pins the kill_credit join on the event read: an
// analyzed kill carries its stored flags (non-nil, including the false
// values), an unanalyzed kill and every non-kill row carry NULLs (nil,
// never a guessed false), and the single-event read (scanEventDetail)
// carries the same flags.
func TestEventRowKillCredit(t *testing.T) {
	s := openMem(t)
	id := saveTestMatch(t, s, "/d/a.dem", "sha-killcredit-row", time.Now())
	// Only seq 0 is analyzed; seq 2 (the other kill) is left unanalyzed.
	if err := s.ReplaceKillCredit(id, []models.KillCredit{{
		Seq: 0, CountsAsKill: true, TeamKill: false, CountsAsDeath: true,
		IsLeaverSelfKill: false, AssistKind: models.AssistFlash,
	}}); err != nil {
		t.Fatalf("ReplaceKillCredit: %v", err)
	}
	rows, err := s.GetEvents(models.EventFilter{MatchID: id})
	if err != nil {
		t.Fatalf("GetEvents: %v", err)
	}
	var analyzed, unanalyzed *models.EventRow
	for i := range rows {
		r := &rows[i]
		switch {
		case r.Seq == 0:
			analyzed = r
		case r.Seq == 2:
			unanalyzed = r
		case r.CountsAsKill != nil || r.TeamKill != nil || r.CountsAsDeath != nil ||
			r.IsLeaverSelfKill != nil || r.AssistKind != nil:
			t.Errorf("non-kill-credit row seq %d (%s) carries flags", r.Seq, r.Kind)
		}
	}
	if analyzed == nil || unanalyzed == nil {
		t.Fatalf("kill rows seq 0 / seq 2 missing from %+v", rows)
	}
	if analyzed.CountsAsKill == nil || !*analyzed.CountsAsKill ||
		analyzed.TeamKill == nil || *analyzed.TeamKill ||
		analyzed.CountsAsDeath == nil || !*analyzed.CountsAsDeath ||
		analyzed.IsLeaverSelfKill == nil || *analyzed.IsLeaverSelfKill ||
		analyzed.AssistKind == nil || *analyzed.AssistKind != models.AssistFlash {
		t.Errorf("analyzed kill flags = %+v, want counts/death true, team/leaver false, assist flash", analyzed)
	}
	if unanalyzed.CountsAsKill != nil || unanalyzed.TeamKill != nil || unanalyzed.CountsAsDeath != nil ||
		unanalyzed.IsLeaverSelfKill != nil || unanalyzed.AssistKind != nil {
		t.Errorf("unanalyzed kill carries flags: %+v, want all nil", unanalyzed)
	}
	detail, err := s.GetEvent(analyzed.ID)
	if err != nil {
		t.Fatalf("GetEvent: %v", err)
	}
	if detail.CountsAsKill == nil || !*detail.CountsAsKill || detail.AssistKind == nil || *detail.AssistKind != models.AssistFlash {
		t.Errorf("GetEvent flags = %+v, want the same stored flags as the list", detail.EventRow)
	}
}
