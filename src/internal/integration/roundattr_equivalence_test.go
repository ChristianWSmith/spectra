package integration_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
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
// "row-key:round" lines in stored order. Regenerate deliberately with
//
//	go test ./internal/integration -run TestRoundAttributionEquivalence -update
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
// key order (the attributed round every reader sees).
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
	db, err := sql.Open("sqlite", dbPath+"?mode=ro&_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatalf("open the store read-only: %v", err)
	}
	defer func() { _ = db.Close() }()
	out := make(map[string][]int, len(roundAttrTables))
	for _, table := range roundAttrTables {
		key := map[string]string{"events": "seq", "chat": "id"}[table]
		if key == "" {
			key = "rowid"
		}
		rows, err := db.Query(`SELECT round FROM `+table+` WHERE match_id = ? ORDER BY `+key, gid)
		if err != nil {
			t.Fatalf("read %s.round: %v", table, err)
		}
		var rounds []int
		for rows.Next() {
			var r int
			if err := rows.Scan(&r); err != nil {
				t.Fatalf("scan %s.round: %v", table, err)
			}
			rounds = append(rounds, r)
		}
		if err := rows.Err(); err != nil {
			t.Fatalf("read %s.round: %v", table, err)
		}
		_ = rows.Close()
		out[table] = rounds
	}
	return out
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
