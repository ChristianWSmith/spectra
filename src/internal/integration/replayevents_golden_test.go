package integration_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/analytics"
	"github.com/ChristianWSmith/spectra/internal/library"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/sidecar"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// TestGoldenReplayEventsEqualDatabase pins the replay event streams the import
// writes into events.json (library.ReplayEvents) to the store reads in BOTH
// states the document ships in (owner ruling, 2026-12-14):
//
//   - pre-analysis, as the import writes it: the generic rows, chat lines,
//     sound rows and blind flash durations deep-equal what the tables hold
//     once SaveExtracted has landed (raw-SQL oracles below; the store has no
//     read method left for them). Row order is the database read order.
//     Nothing here is analysis output: the kill-credit joins and death drops
//     are not in the stream, and no analysis runs before SaveExtracted, so the
//     check is the pre-analysis state — the state a match whose analysis has
//     not run (or failed) really has on disk;
//   - post-analysis, after the publish's rewrite
//     (library.RewriteReplayRounds): the chat, sound and generic rounds on
//     disk equal the ATTRIBUTED rounds their tables hold (RoundAttribution
//     moved the boundary rows to the next stored round), so Replay's feed
//     scopes a row the way the Match view shows it. Only the chat carries a
//     round in events.json (the blinds are seq and duration); sounds.json's
//     rows are positional and generic.json's are row-id keyed. The golden pool
//     holds no boundary chat line (so the moving chat case is pinned
//     non-vacuously by library.TestPublishAnalysisRewritesReplayRounds) and no
//     boundary generic row, but it DOES carry boundary sound rows — measured
//     1–4 per demo — so the sound pin asserts its pool moves.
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
	movedTotal := 0
	soundMovedTotal := 0
	genericMovedTotal := 0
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
		// SaveExtracted's admission ends at the acknowledgement (admit.go): the call
		// returns at its journal fsync, before the rows land. The oracle
		// reads below go to a raw second connection that never fences, so
		// settle the write first — in Manual mode the pending write would
		// otherwise never apply and every table would read empty.
		if err := st.Fence(context.Background(), "events", "chat", "sound_events", "generic_events"); err != nil {
			t.Fatalf("%s: fence after SaveExtracted: %v", name, err)
		}

		got := library.ReplayEvents(m)
		sizes, docDir := writeReplaySidecarDocs(t, got, name)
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

		// Post-analysis: the run attributes the boundary rows and the publish's
		// rewrite puts the attributed chat, sound and generic rounds on disk.
		cfg := analytics.ConfigFrom(models.AnalysisConfig{
			TradeWindowS:     5.0,
			TradeOppDistance: store.DefaultConfig.TradeOppDistance,
			VisGridN:         store.DefaultConfig.VisGridN, VisRequired: store.DefaultConfig.VisRequired, VisMinTicks: store.DefaultConfig.VisMinTicks, VisGapTicks: store.DefaultConfig.VisGapTicks, VisMaxDistance: store.DefaultConfig.VisMaxDistance,
		}, defaultBuy(), 0)
		if err := analytics.ComputeContextDeferCareer(context.Background(), st, id, cfg, nil); err != nil {
			t.Fatalf("%s: analytics.ComputeContextDeferCareer: %v", name, err)
		}
		if err := library.RewriteReplayRounds(st, id, docDir); err != nil {
			t.Fatalf("%s: RewriteReplayRounds: %v", name, err)
		}
		rewritten, err := readEventsChat(t, docDir)
		if err != nil {
			t.Fatalf("%s: read rewritten events.json: %v", name, err)
		}
		sqlDB, err = sql.Open("sqlite", filepath.Join(dbDir, "replayevents.db"))
		if err != nil {
			t.Fatalf("open database: %v", err)
		}
		wantChatAfter := queryChatRows(t, sqlDB, id)
		_ = sqlDB.Close()
		if !equalOrEmpty(rewritten, wantChatAfter) {
			t.Errorf("%s: rewritten chat rows differ from the attributed chat table (got %d, want %d)", name, len(rewritten), len(wantChatAfter))
		}
		moved := 0
		if len(rewritten) == len(got.Chat) {
			for i := range rewritten {
				if got.Chat[i].Round != rewritten[i].Round {
					moved++
				}
			}
		}
		movedTotal += moved
		t.Logf("%s: %d of %d chat lines rewritten to the attributed round", name, moved, len(rewritten))

		// The same post-analysis check for sounds.json (positional rows: the
		// rows carry no id) and generic.json (row-id keyed): both round columns
		// are patched after a run, and both documents must equal the attributed
		// tables field for field.
		soundRewritten := readSoundsDoc(t, docDir)
		genericRewritten := readGenericDoc(t, docDir)
		sqlDB, err = sql.Open("sqlite", filepath.Join(dbDir, "replayevents.db"))
		if err != nil {
			t.Fatalf("open database: %v", err)
		}
		wantSoundsAfter := querySoundRows(t, sqlDB, id)
		wantGenAfter := queryGenericFacts(t, sqlDB, id)
		_ = sqlDB.Close()
		if !equalOrEmpty(soundRewritten, wantSoundsAfter) {
			t.Errorf("%s: rewritten sound rows differ from the attributed sound_events table (got %d, want %d)", name, len(soundRewritten), len(wantSoundsAfter))
		}
		if !equalOrEmpty(genericRewritten, wantGenAfter) {
			t.Errorf("%s: rewritten generic rows differ from the attributed generic_events table (got %d, want %d)", name, len(genericRewritten), len(wantGenAfter))
		}
		soundMoved := 0
		if len(soundRewritten) == len(got.Sounds) {
			for i := range soundRewritten {
				if got.Sounds[i].Round != soundRewritten[i].Round {
					soundMoved++
				}
			}
		}
		soundMovedTotal += soundMoved
		t.Logf("%s: %d of %d sound rows rewritten to the attributed round", name, soundMoved, len(soundRewritten))
		beforeGeneric := map[int64]int{}
		for _, g := range got.Generic {
			beforeGeneric[g.RowID] = g.Round
		}
		genericMoved := 0
		for _, g := range genericRewritten {
			if before, ok := beforeGeneric[g.RowID]; ok && before != g.Round {
				genericMoved++
			}
		}
		genericMovedTotal += genericMoved
		t.Logf("%s: %d of %d generic rows rewritten to the attributed round", name, genericMoved, len(genericRewritten))
		_ = st.Close()
	}
	// The golden pool carries NO boundary chat line (a chat line on the next
	// round's start tick under the previous round), so movedTotal is 0 here and
	// the equality above would not notice a broken rewrite. The non-vacuous pin
	// for the moving case is library.TestPublishAnalysisRewritesReplayRounds,
	// which seeds one; this pin still fails if the rewrite drops or corrupts a
	// chat row. Do not delete the count: a non-zero pool would show here.
	t.Logf("golden chat lines moved by RoundAttribution: %d", movedTotal)
	// sound_events DOES carry boundary rows on the golden pool (1–4 per demo,
	// measured 2026-12-14), so the sound pin asserts its pool moves: a zero
	// here means the post-analysis sound check proves nothing.
	if soundMovedTotal == 0 {
		t.Error("no golden sound row moved round under RoundAttribution: the post-analysis sound pin is vacuous")
	}
	// generic_events moves none on today's pool (no generic row sits on a
	// boundary tick); the patch is byte-compare-gated, so it costs no write and
	// stays for the identical class. Log only — a non-zero pool would show here.
	t.Logf("golden generic rows moved by RoundAttribution: %d", genericMovedTotal)
}

// readSoundsDoc decodes sounds.json from disk — the document the publish's
// rewrite wrote, dictionaries included (test-local reader: production serves
// the file as raw JSON and parses it in the frontend).
func readSoundsDoc(t *testing.T, dir string) []sidecar.SoundFact {
	t.Helper()
	raw, err := sidecar.ReadSounds(dir)
	if err != nil {
		t.Fatalf("ReadSounds: %v", err)
	}
	var doc struct {
		SteamIDs  []string `json:"steamIds"`
		Kinds     []string `json:"kinds"`
		Materials []string `json:"materials"`
		Teams     []string `json:"teams"`
		Rows      [][]int  `json:"rows"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("sounds.json: %v", err)
	}
	out := make([]sidecar.SoundFact, 0, len(doc.Rows))
	for _, r := range doc.Rows {
		if len(r) != 6 {
			t.Fatalf("sounds.json: a row has %d columns, want 6", len(r))
		}
		out = append(out, sidecar.SoundFact{
			Tick: r[0], Round: r[1], SteamID: doc.SteamIDs[r[2]], Kind: doc.Kinds[r[3]],
			Material: doc.Materials[r[4]], TeamPrefix: doc.Teams[r[5]],
		})
	}
	return out
}

// readGenericDoc decodes generic.json from disk — the document the publish's
// rewrite wrote, projected to the facts the table read reports (the payload
// rules themselves are pinned by the pre-analysis check above).
func readGenericDoc(t *testing.T, dir string) []sidecar.GenericFact {
	t.Helper()
	raw, err := sidecar.ReadGeneric(dir)
	if err != nil {
		t.Fatalf("ReadGeneric: %v", err)
	}
	var doc struct {
		Names []string `json:"names"`
		Rows  [][]any  `json:"rows"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("generic.json: %v", err)
	}
	num := func(v any) float64 {
		f, _ := v.(float64)
		return f
	}
	out := make([]sidecar.GenericFact, 0, len(doc.Rows))
	for _, r := range doc.Rows {
		if len(r) != 8 {
			t.Fatalf("generic.json: a row has %d columns, want 8", len(r))
		}
		f := sidecar.GenericFact{
			Name: doc.Names[int(num(r[2]))], Tick: int(num(r[0])), Round: int(num(r[1])), RowID: int64(num(r[6])),
		}
		if r[3] != nil {
			v := num(r[3])
			f.EntityID = &v
		}
		if r[4] != nil && r[5] != nil {
			x, y := num(r[4]), num(r[5])
			f.X, f.Y = &x, &y
		}
		if s, ok := r[7].(string); ok {
			f.Payload = s
		}
		out = append(out, f)
	}
	return out
}

// readEventsChat decodes events.json's chat rows from disk — the document the
// publish's rewrite wrote (test-local reader: production serves the file as
// raw JSON and parses it in the frontend).
func readEventsChat(t *testing.T, dir string) ([]sidecar.ChatFact, error) {
	t.Helper()
	raw, err := sidecar.ReadEvents(dir)
	if err != nil {
		return nil, err
	}
	var doc struct {
		Chat   []sidecar.ChatFact  `json:"chat"`
		Blinds []sidecar.BlindFact `json:"blinds"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	return doc.Chat, nil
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
// (one match directory) and returns each document's on-disk size plus the
// directory, so a test can run the post-analysis rewrite against the very
// documents the import wrote. When REPLAY_STREAM_DUMP names a directory, the
// documents are copied there under the demo's name, for measuring the frontend
// decode.
func writeReplaySidecarDocs(t *testing.T, ev sidecar.ReplayEvents, demo string) (map[string]int64, string) {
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
	return out, dir
}
