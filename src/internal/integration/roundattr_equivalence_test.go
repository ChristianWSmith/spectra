package integration_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/klauspost/compress/zstd"

	"github.com/ChristianWSmith/spectra/internal/analytics"
	"github.com/ChristianWSmith/spectra/internal/extract"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// roundAttrFixturePath is the committed digest of every stored round map on
// the seven golden demos: for each table, the row count and the sha256 of the
// "row-key:round" lines in stored order.
//
// Its provenance is the whole point: the digest was captured (2026-12-14)
// from the OLD import-time attribution — the pre-RoundAttribution extractor
// in a base-commit tree — so it holds what the import USED to write. Never
// regenerate it from current code to turn a red green: that would compare
// new against new and destroy the equivalence the pin proves. Regenerate
// only when the old-code capture itself is deliberately re-taken, with the
// diff explained.
//
// The attributed rounds must equal this map exactly across the owner's
// round-boundary re-attribution (import stores the observed round, analysis
// derives the attributed one).
const roundAttrFixturePath = "testdata/round_attribution.json"

// roundAttrGoldens are the seven golden demos under the repo's golden/ folder.
var roundAttrGoldens = []string{
	"de_ancient", "de_anubis", "de_cache", "de_dust2", "de_inferno", "de_mirage", "de_nuke",
}

// roundMapDigest is one table's stored round map: its row count and the digest.
type roundMapDigest struct {
	Rows   int    `json:"rows"`
	Sha256 string `json:"sha256"`
}

// roundMapDigester accumulates one table's "key:round" lines into a digest.
type roundMapDigester struct {
	h    hash.Hash
	rows int
}

// TestRoundAttributionEquivalence checks the attributed round of every event,
// generic event, chat line and sound event on each golden demo against the
// committed digest. The parse output is the stored round map: the import
// writes these rows in slice order, so the key is the slice index (events.seq,
// the chat and sound and generic insert order).
//
// The comparison is UNIVERSE-NARROWED (2026-12-14): the digest is an opaque
// aggregate over the rows the capture's import knew, so it cannot be keyed
// per row, and the current pipeline stores a SUPERSET of that universe — the
// 2026-12-14 pickup expansion ("extract: store every item_pickup with its
// category") added a weapon_pickup row for every knife/C4/armour acquisition
// the old import dropped, renumbering events.seq behind them.
// storedRounds therefore keeps only the rows in the fixture's universe
// (roundAttrInFixture) and renumbers them in stored order, so the digest
// still pins EVERY row the fixture knows about — count, order and round —
// exactly as before; rows only the new import stores (the "other" pickups)
// are out of this pin's scope and are covered by the extract unit tests and
// the drops goldens. A digest mismatch on a kept row still fails loudly.
func TestRoundAttributionEquivalence(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping golden-demo round equivalence in -short mode")
	}
	got := make(map[string]map[string]roundMapDigest, len(roundAttrGoldens))
	for _, g := range roundAttrGoldens {
		path := filepath.Join("../../../golden", g+".dem.zst")
		if skip, reason := shouldSkip(path); skip {
			t.Skip(reason)
		}
		m := parseRoundAttrDemo(t, path)
		got[g] = roundMapDigests(storedRounds(t, m))
	}
	if *update {
		raw, err := json.MarshalIndent(got, "", "  ")
		if err != nil {
			t.Fatalf("encode the round digests: %v", err)
		}
		if err := os.WriteFile(roundAttrFixturePath, append(raw, '\n'), 0o644); err != nil { //nolint:gosec // fixed testdata path
			t.Fatalf("write %s: %v", roundAttrFixturePath, err)
		}
		t.Logf("re-captured the round digests of %d goldens", len(got))
		return
	}
	raw, err := os.ReadFile(roundAttrFixturePath) //nolint:gosec // fixed testdata path
	if err != nil {
		t.Fatalf("read the round digests (run with -update to create them): %v", err)
	}
	var want map[string]map[string]roundMapDigest
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatalf("parse %s: %v", roundAttrFixturePath, err)
	}
	for _, g := range roundAttrGoldens {
		for _, table := range roundAttrTables {
			w, g2 := want[g][table], got[g][table]
			if w != g2 {
				t.Errorf("%s %s: stored rounds moved: got %d rows %s, want %d rows %s",
					g, table, g2.Rows, g2.Sha256, w.Rows, w.Sha256)
			}
		}
	}
}

// roundAttrTables is the fixed table order of the digest map.
var roundAttrTables = []string{"events", "generic_events", "chat", "sound_events"}

// TestBombHandoutBelongsToTheStartingRound pins the C4 hand-out's half of the
// boundary rule end to end: the game dispatches the hand-out on the next
// round's start tick before RoundStart, so the import stores the round that
// was open at dispatch (observed_round — extract pins that half in
// extract.TestBombHandoutKeepsDispatchRoundAtImport), and RoundAttribution
// moves the row to the round starting on that tick. A mid-round pickup stays
// where it was dispatched.
func TestBombHandoutBelongsToTheStartingRound(t *testing.T) {
	em := &models.ExtractedMatch{
		Match: models.Match{Map: "de_test", TickRate: 64},
		Rounds: []models.Round{
			{Number: 1, Winner: "t", Reason: "TargetBombed", StartTick: 100, EndTick: 900},
			{Number: 2, Winner: "ct", Reason: "CTWin", StartTick: 1000, EndTick: 1900},
		},
		Events: []models.Event{
			{Tick: 300, Round: 1, Kind: models.EventBombPickup, Attacker: "76561198000000002"},
			// Round 2's hand-out, dispatched on its start tick before
			// RoundStart: round 1 was still the round open at dispatch.
			{Tick: 1000, Round: 1, Kind: models.EventBombPickup, Attacker: "76561198000000002"},
		},
	}
	dbPath := filepath.Join(t.TempDir(), "bomb_handout.db")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("open the store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	gid, err := st.CreateMatchRow("bomb-handout.dem", "sha-bomb-handout", 0)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	if err := st.SaveExtracted(gid, em); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	// The import's fact: both rows sit on the round open at dispatch, and
	// observed_round keeps it even where the round column will move.
	assertPickupRounds(t, st, gid, "import", []pickupRow{
		{300, 1, 1},
		{1000, 1, 1},
	})
	if err := analytics.AttributeRounds(st, gid); err != nil {
		t.Fatalf("AttributeRounds: %v", err)
	}
	// The attributed rule: the hand-out belongs to the round starting on its
	// tick; observed_round is untouched.
	assertPickupRounds(t, st, gid, "attributed", []pickupRow{
		{300, 1, 1},
		{1000, 2, 1},
	})
}

// pickupRow is one stored bomb_pickup's (tick, round, observed_round).
type pickupRow struct{ tick, round, observed int }

// assertPickupRounds checks the stored (tick, round, observed_round) of every
// bomb_pickup row of one match against want, in insertion order.
func assertPickupRounds(t *testing.T, st *store.Store, gid int64, phase string, want []pickupRow) {
	t.Helper()
	res, err := st.RunReadOnly(
		`SELECT tick, round, observed_round FROM events WHERE match_id = ? AND kind = 'bomb_pickup' ORDER BY seq`,
		[]any{gid}, 10, 5000)
	if err != nil {
		t.Fatalf("%s: read the bomb pickups: %v", phase, err)
	}
	if len(res.Rows) != len(want) {
		t.Fatalf("%s: bomb pickups = %d rows, want %d", phase, len(res.Rows), len(want))
	}
	for i, w := range want {
		var got [3]int
		for j, v := range res.Rows[i] {
			n, ok := v.(int64)
			if !ok {
				t.Fatalf("%s: pickup %d column %d = %T %v, want an integer", phase, i, j, v, v)
			}
			got[j] = int(n)
		}
		if got != [3]int{w.tick, w.round, w.observed} {
			t.Fatalf("%s: pickup %d = (tick %d, round %d, observed %d), want (tick %d, round %d, observed %d)",
				phase, i, got[0], got[1], got[2], w.tick, w.round, w.observed)
		}
	}
}

// roundMapDigests digests every table's stored round map (the attributed rounds
// the stores hold, in key order).
func roundMapDigests(rounds map[string][]int) map[string]roundMapDigest {
	out := make(map[string]roundMapDigest, len(roundAttrTables))
	for _, table := range roundAttrTables {
		d := newRoundMapDigester()
		for i, r := range rounds[table] {
			d.add(i, r)
		}
		out[table] = d.sum()
	}
	return out
}

func newRoundMapDigester() *roundMapDigester {
	return &roundMapDigester{h: sha256.New()}
}

func (d *roundMapDigester) add(key, round int) {
	if _, err := fmt.Fprintf(d.h, "%d:%d\n", key, round); err != nil {
		panic(err)
	}
	d.rows++
}

func (d *roundMapDigester) sum() roundMapDigest {
	return roundMapDigest{Rows: d.rows, Sha256: hex.EncodeToString(d.h.Sum(nil))}
}

// storedRounds stores one parse in a fresh analytics database, runs the
// RoundAttribution derivation and returns every round table's stored round by row
// key order (the attributed round every reader sees), narrowed to the
// fixture's row universe: events rows the capture's import did not store (the
// "other" pickups) are dropped and the rest renumbered in stored order, which
// is exactly the index space the digest was captured in.
func storedRounds(t *testing.T, m *models.ExtractedMatch) map[string][]int {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "round_attribution.db")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("open the store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	gid, err := st.CreateMatchRow("round-attribution", "sha-round-attribution", 0)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	if err := st.SaveExtracted(gid, m); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	if err := analytics.AttributeRounds(st, gid); err != nil {
		t.Fatalf("AttributeRounds: %v", err)
	}
	// The fenced read: AttributeRounds reaches WriteDerivation, whose enqueue
	// does not wait for the commit, and it writes exactly these four tables —
	// a read below the store's abstraction could observe the pending write as
	// absent (the pre-attribution rounds). RunReadOnly takes the read fence
	// first and replaces the test's own read-only connection.
	out := make(map[string][]int, len(roundAttrTables))
	for _, table := range roundAttrTables {
		key := map[string]string{"events": "seq", "chat": "id"}[table]
		if key == "" {
			key = "rowid"
		}
		cols := "round"
		if table == "events" {
			cols = "round, kind, detail_json"
		}
		res, err := st.RunReadOnly(`SELECT `+cols+` FROM `+table+` WHERE match_id = ? ORDER BY `+key, []any{gid}, -1, 60000)
		if err != nil {
			t.Fatalf("read %s.round: %v", table, err)
		}
		var rounds []int
		outside := 0
		for _, row := range res.Rows {
			n, ok := row[0].(int64)
			if !ok {
				t.Fatalf("scan %s.round: %v", table, fmt.Errorf("round = %T %v, want an integer", row[0], row[0]))
			}
			if table != "events" {
				rounds = append(rounds, int(n))
				continue
			}
			kind, ok := row[1].(string)
			if !ok {
				t.Fatalf("scan %s row: %v", table, fmt.Errorf("kind = %T %v, want a string", row[1], row[1]))
			}
			detail, ok := row[2].(string)
			if !ok {
				t.Fatalf("scan %s row: %v", table, fmt.Errorf("detail_json = %T %v, want a string", row[2], row[2]))
			}
			if !roundAttrInFixture(t, kind, detail) {
				outside++
				continue
			}
			rounds = append(rounds, int(n))
		}
		if outside > 0 {
			t.Logf("%s: %d rows outside the fixture's universe (the stored pickups the capture's import dropped)", table, outside)
		}
		out[table] = rounds
	}
	return out
}

// roundAttrInFixture reports whether a stored events row belongs to the row
// universe the fixture captured. The capture's import stored a weapon_pickup
// only for gun/util/kit items (dropCat's non-empty classes); since the
// 2026-12-14 pickup expansion every item_pickup is stored, with the
// knife/C4/armour/unknown acquisitions stamped cat "other" — exactly the rows
// the capture did not know. Every other kind is in the universe unchanged.
func roundAttrInFixture(t *testing.T, kind, detail string) bool {
	t.Helper()
	// Rows the capture's import did not store: the item landings (19b433af)
	// and the voluntary gun drops (cac1b4a9, detail source "inventory").
	// Death drops are not events rows (they live in death_drops), so a
	// weapon_drop events row is always a voluntary drop here. Same rule as
	// the pickups below: a row only the new import stores is out of this
	// pin's scope.
	if kind == models.EventItemLand {
		return false
	}
	if kind == models.EventWeaponDrop {
		var d struct {
			Source string `json:"source"`
		}
		if err := json.Unmarshal([]byte(detail), &d); err != nil {
			t.Fatalf("parse the %s detail payload %q: %v", kind, detail, err)
		}
		if d.Source == "inventory" {
			return false
		}
	}
	if kind != models.EventWeaponPickup {
		return true
	}
	var d struct {
		Cat string `json:"cat"`
	}
	if err := json.Unmarshal([]byte(detail), &d); err != nil {
		t.Fatalf("parse the %s detail payload %q: %v", kind, detail, err)
	}
	return d.Cat != "other"
}

// parseRoundAttrDemo parses one demo file (zstd or raw) with the import's
// default options.
func parseRoundAttrDemo(t *testing.T, path string) *models.ExtractedMatch {
	t.Helper()
	f, err := os.Open(path) //nolint:gosec // fixed repo-root golden demo
	if err != nil {
		t.Fatalf("open golden demo: %v", err)
	}
	defer func() { _ = f.Close() }()
	head := make([]byte, len(zstdMagic))
	if _, err := io.ReadFull(f, head); err != nil {
		t.Fatalf("sniff demo magic: %v", err)
	}
	reader := io.MultiReader(bytes.NewReader(head), f)
	if bytes.Equal(head, zstdMagic[:]) {
		zr, zerr := zstd.NewReader(reader)
		if zerr != nil {
			t.Fatalf("zstd.NewReader: %v", zerr)
		}
		defer zr.Close()
		reader = zr
	}
	m, err := extract.Parse(context.Background(), reader, extract.ParseOptions{Voice: &countingVoiceSink{}})
	if err != nil {
		t.Fatalf("extract.Parse %s: %v", filepath.Base(path), err)
	}
	return m
}
