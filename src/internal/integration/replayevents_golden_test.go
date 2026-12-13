package integration_test

import (
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/library"
	"github.com/ChristianWSmith/spectra/internal/sidecar"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// TestGoldenReplayEventsEqualDatabase pins the replay event streams the import
// writes into events.json (library.ReplayEvents) to the store reads Replay used
// before the stream: on every golden demo, the generic rows, chat lines, sound
// rows and blind flash durations deep-equal what the tables hold once
// SaveExtracted has landed (raw-SQL oracles below; the store has no read
// method left for them). Row order is the database read order. Nothing here is analysis output: the
// kill-credit joins and death drops are not in the stream, and no analysis runs
// before SaveExtracted, so the check is the pre-analysis state.
func TestGoldenReplayEventsEqualDatabase(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping golden-demo parse in -short mode")
	}
	files, err := filepath.Glob("../../../golden/*.dem.zst")
	if err != nil {
		t.Fatalf("glob golden demos: %v", err)
	}
	if len(files) == 0 {
		t.Skip("no golden demos present")
	}
	for _, path := range files {
		name := filepath.Base(path)
		if skip, reason := shouldSkip(path); skip {
			t.Logf("%s: %s", name, reason)
			continue
		}
		m := parseGoldenDemo(t, path)
		dbDir := t.TempDir()
		st, err := store.Open(filepath.Join(dbDir, "replayevents.db"))
		if err != nil {
			t.Fatalf("open store: %v", err)
		}
		id, err := st.CreateMatchRow(path, "sha-"+name, 0)
		if err != nil {
			t.Fatalf("CreateMatchRow: %v", err)
		}
		if err := st.SaveExtracted(id, m); err != nil {
			t.Fatalf("%s: SaveExtracted: %v", name, err)
		}

		got := library.ReplayEvents(m)
		sizes := writeReplaySidecarDocs(t, got, name)
		t.Logf("%s: documents %v", name, sizes)

		// Chat, sound, generic and blind durations have no production store read
		// left (Replay was their only reader), so their oracles are the old
		// queries themselves, run against the same database file.
		sqlDB, err := sql.Open("sqlite", filepath.Join(dbDir, "replayevents.db"))
		if err != nil {
			t.Fatalf("open database: %v", err)
		}
		wantChat := queryChatRows(t, sqlDB, id)
		if !equalOrEmpty(got.Chat, wantChat) {
			t.Errorf("%s: chat rows differ from the chat table (got %d, want %d)", name, len(got.Chat), len(wantChat))
		}

		wantSounds := querySoundRows(t, sqlDB, id)
		if !equalOrEmpty(got.Sounds, wantSounds) {
			t.Errorf("%s: sound rows differ from the sound_events table (got %d, want %d)", name, len(got.Sounds), len(wantSounds))
		}

		// generic.json: the store rows Replay reads (buy time, the lingering-area
		// records and the feed's buys), projected to the fields Replay reads with
		// the same payload rules. The row id is the position in the match's full
		// generic list (store.ExtractedGenericEvents' RowID), which the table
		// read reproduces as the position among all of the match's rows.
		wantGen := queryGenericFacts(t, sqlDB, id)
		if !equalOrEmpty(got.Generic, wantGen) {
			t.Errorf("%s: generic rows differ from the generic_events table (got %d, want %d)", name, len(got.Generic), len(wantGen))
		}

		wantBlinds := queryBlindFlashes(t, sqlDB, id)
		if !equalOrEmpty(got.Blinds, wantBlinds) {
			t.Errorf("%s: blind durations differ from the events table:\n got %+v\nwant %+v", name, got.Blinds, wantBlinds)
		}
		_ = sqlDB.Close()
		_ = st.Close()
	}
}

// equalOrEmpty compares two row lists (slices of one row type), treating nil
// and empty as equal.
func equalOrEmpty(a, b any) bool {
	if reflect.ValueOf(a).Len() == 0 && reflect.ValueOf(b).Len() == 0 {
		return true
	}
	return reflect.DeepEqual(a, b)
}

// querySoundRows reads the sound_events table in the order the replay used:
// tick, then insertion order. The fields are the sidecar's sound fact.
func querySoundRows(t *testing.T, db *sql.DB, matchID int64) []sidecar.SoundFact {
	t.Helper()
	rows, err := db.Query(`SELECT tick, round, steam_id, kind, material, team_prefix FROM sound_events WHERE match_id = ? ORDER BY tick, rowid`, matchID)
	if err != nil {
		t.Fatalf("query sound rows: %v", err)
	}
	defer rows.Close()
	var out []sidecar.SoundFact
	for rows.Next() {
		var f sidecar.SoundFact
		if err := rows.Scan(&f.Tick, &f.Round, &f.SteamID, &f.Kind, &f.Material, &f.TeamPrefix); err != nil {
			t.Fatalf("scan sound row: %v", err)
		}
		out = append(out, f)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("sound rows: %v", err)
	}
	return out
}

// queryGenericFacts reads the generic_events table in rowid order and keeps
// the names Replay reads, projected the way the replay's generic source does.
// RowID is the position among all of the match's rows (not only the kept ones).
func queryGenericFacts(t *testing.T, db *sql.DB, matchID int64) []sidecar.GenericFact {
	t.Helper()
	rows, err := db.Query(`SELECT name, tick, round, payload_json FROM generic_events WHERE match_id = ? ORDER BY rowid`, matchID)
	if err != nil {
		t.Fatalf("query generic rows: %v", err)
	}
	defer rows.Close()
	var out []sidecar.GenericFact
	position := int64(0)
	for rows.Next() {
		var name, payload string
		var tick, round int
		if err := rows.Scan(&name, &tick, &round, &payload); err != nil {
			t.Fatalf("scan generic row: %v", err)
		}
		position++
		if !isReplayGeneric(name) {
			continue
		}
		f := sidecar.GenericFact{Name: name, Tick: tick, Round: round, RowID: position}
		f.EntityID, f.X, f.Y = oraclePayload(payload)
		if sidecar.StoresGenericPayload(name) {
			f.Payload = payload
			f.Who, f.Label = library.LabelGenericEvent(name, payload)
		}
		out = append(out, f)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("generic rows: %v", err)
	}
	return out
}

// queryChatRows reads the chat table in the order the replay used: tick, then
// id. The fields are the sidecar's chat fact, with the id the table assigned.
func queryChatRows(t *testing.T, db *sql.DB, matchID int64) []sidecar.ChatFact {
	t.Helper()
	rows, err := db.Query(`SELECT id, tick, round, steam_id, name, text, kind, channel, decrypted FROM chat WHERE match_id = ? ORDER BY tick, id`, matchID)
	if err != nil {
		t.Fatalf("query chat: %v", err)
	}
	defer rows.Close()
	var out []sidecar.ChatFact
	for rows.Next() {
		var c sidecar.ChatFact
		var decrypted int64
		if err := rows.Scan(&c.ID, &c.Tick, &c.Round, &c.SteamID, &c.Name, &c.Text, &c.Kind, &c.Channel, &decrypted); err != nil {
			t.Fatalf("scan chat: %v", err)
		}
		c.Decrypted = decrypted != 0
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("chat rows: %v", err)
	}
	return out
}

// queryBlindFlashes reads each blind row's flashDurationMs the way the replay's
// flash overlay did (json_valid guard, integer or real number, CAST to integer),
// in events.seq order; a blind without a recorded duration is left out.
func queryBlindFlashes(t *testing.T, db *sql.DB, matchID int64) []sidecar.BlindFact {
	t.Helper()
	rows, err := db.Query(
		`SELECT seq,
		   CASE WHEN json_valid(detail_json) AND json_type(detail_json, '$.flashDurationMs') IN ('integer', 'real')
		        THEN CAST(json_extract(detail_json, '$.flashDurationMs') AS INTEGER)
		        ELSE NULL END
		  FROM events WHERE match_id = ? AND kind = 'blind' ORDER BY seq`, matchID)
	if err != nil {
		t.Fatalf("query blind durations: %v", err)
	}
	defer rows.Close()
	var out []sidecar.BlindFact
	for rows.Next() {
		var seq int
		var ms sql.NullInt64
		if err := rows.Scan(&seq, &ms); err != nil {
			t.Fatalf("scan blind duration: %v", err)
		}
		if ms.Valid {
			out = append(out, sidecar.BlindFact{Seq: seq, Ms: int(ms.Int64)})
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("blind durations: %v", err)
	}
	return out
}

// isReplayGeneric reports whether Replay reads a generic name.
func isReplayGeneric(name string) bool {
	for _, n := range sidecar.ReplayGenericNames {
		if n == name {
			return true
		}
	}
	return false
}

// oraclePayload is the payload projection the replay reads, written from the
// frontend's rules: entityid coerced like JavaScript's Number() and kept when
// positive; x and y kept only as numbers, both or neither.
func oraclePayload(payload string) (entity, x, y *float64) {
	var p map[string]any
	if err := json.Unmarshal([]byte(payload), &p); err != nil || p == nil {
		return nil, nil, nil
	}
	var id float64
	ok := true
	switch v := p["entityid"].(type) {
	case float64:
		id = v
	case bool:
		if v {
			id = 1
		}
	case string:
		n, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
		id, ok = n, err == nil
	default:
		ok = false
	}
	if ok && id > 0 {
		entity = &id
	}
	px, okX := p["x"].(float64)
	py, okY := p["y"].(float64)
	if okX && okY {
		x, y = &px, &py
	}
	return entity, x, y
}

// writeReplaySidecarDocs writes the import payload through the sidecar writer
// (one empty match directory) and returns each document's on-disk size. When
// REPLAY_STREAM_DUMP names a directory, the documents are copied there under
// the demo's name, for measuring the frontend decode.
func writeReplaySidecarDocs(t *testing.T, ev sidecar.ReplayEvents, demo string) map[string]int64 {
	t.Helper()
	dir := t.TempDir()
	w, err := sidecar.NewWriter(dir, 0)
	if err != nil {
		t.Fatalf("NewWriter: %v", err)
	}
	w.SetReplayEvents(ev)
	if _, err := w.Close(64); err != nil {
		t.Fatalf("writer Close: %v", err)
	}
	out := map[string]int64{}
	for _, n := range []string{sidecar.EventsName, sidecar.SoundsName, sidecar.GenericName} {
		raw, err := os.ReadFile(filepath.Join(dir, n))
		if err != nil {
			t.Fatalf("read %s: %v", n, err)
		}
		out[n] = int64(len(raw))
		if dump := os.Getenv("REPLAY_STREAM_DUMP"); dump != "" {
			target := filepath.Join(dump, strings.TrimSuffix(demo, ".dem.zst")+"."+n)
			if err := os.WriteFile(target, raw, 0o644); err != nil { //nolint:gosec // developer measurement dump
				t.Fatalf("dump %s: %v", target, err)
			}
		}
	}
	return out
}
