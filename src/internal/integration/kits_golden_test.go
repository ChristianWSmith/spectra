package integration_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/analytics"
	"github.com/ChristianWSmith/spectra/internal/asidecar"
	"github.com/ChristianWSmith/spectra/internal/library"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// kitFixture is testdata/kits/<map>.json: the OLD frontend kits.js (pre-port)
// run over one golden match's inputs (expect), and the analysis stream's kits
// block the producer writes for that match (stream). Rows are [steamId, from,
// to|null] and [dropId, from, to|null].
type kitFixture struct {
	Map      string  `json:"map"`
	TickRate float64 `json:"tickRate"`
	Expect   struct {
		Ticks       []int             `json:"ticks"`
		Held        map[string]string `json:"held"`
		NullSamples int               `json:"nullSamples"`
		Windows     []kitWindowRow    `json:"windows"`
	} `json:"expect"`
	Stream struct {
		Holds   []kitHoldRow   `json:"holds"`
		Windows []kitWindowRow `json:"windows"`
	} `json:"stream"`
}

type kitHoldRow struct {
	SteamID string
	From    int
	To      *int
}

type kitWindowRow struct {
	ID   int64
	From int
	To   *int
}

func (h *kitHoldRow) UnmarshalJSON(b []byte) error {
	var v []json.RawMessage
	if err := json.Unmarshal(b, &v); err != nil || len(v) != 3 {
		return fmt.Errorf("kit hold row: %s", b)
	}
	if err := json.Unmarshal(v[0], &h.SteamID); err != nil {
		return err
	}
	if err := json.Unmarshal(v[1], &h.From); err != nil {
		return err
	}
	return json.Unmarshal(v[2], &h.To)
}

func (w *kitWindowRow) UnmarshalJSON(b []byte) error {
	var v []json.RawMessage
	if err := json.Unmarshal(b, &v); err != nil || len(v) != 3 {
		return fmt.Errorf("kit window row: %s", b)
	}
	if err := json.Unmarshal(v[0], &w.ID); err != nil {
		return err
	}
	if err := json.Unmarshal(v[1], &w.From); err != nil {
		return err
	}
	return json.Unmarshal(v[2], &w.To)
}

// TestGoldenKitEvidenceReproducesOldRule runs the producer's kit rule
// (analytics.DefuseKits via library.BuildAnalysisDoc) over each golden match and
// asserts it reproduces the old frontend rule: the held state at every sample
// tick and the drawn window of every kit drop, and that the analysis stream's
// kits block is exactly the committed stream.
func TestGoldenKitEvidenceReproducesOldRule(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping golden-demo parse in -short mode")
	}
	files, err := filepath.Glob("testdata/kits/*.json")
	if err != nil || len(files) == 0 {
		t.Fatalf("kit fixtures: %v", err)
	}
	for _, fixture := range files {
		raw, err := os.ReadFile(fixture) //nolint:gosec // fixed testdata path
		if err != nil {
			t.Fatal(err)
		}
		var fx kitFixture
		if err := json.Unmarshal(raw, &fx); err != nil {
			t.Fatalf("%s: %v", fixture, err)
		}
		path := filepath.Join("../../../golden", fx.Map+".dem.zst")
		if skip, reason := shouldSkip(path); skip {
			t.Logf("%s: %s", fx.Map, reason)
			continue
		}
		t.Run(fx.Map, func(t *testing.T) {
			m := parseGoldenDemo(t, path)
			st, err := store.Open(filepath.Join(t.TempDir(), "kits.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = st.Close() }()
			id, err := st.CreateMatchRow(path, "sha-"+fx.Map, 0)
			if err != nil {
				t.Fatal(err)
			}
			if err := st.SaveExtracted(id, m); err != nil {
				t.Fatal(err)
			}
			in, err := st.GetAnalysisInput()
			if err != nil {
				t.Fatal(err)
			}
			if err := analytics.ComputeContextDeferCareer(context.Background(), st, id, analytics.ConfigFrom(in.Config, in.Buy, 0), nil); err != nil {
				t.Fatal(err)
			}
			// The producer reads the match's analysis sidecar for the door and smoke
			// blocks; this test is about the kit block, so the sidecar is empty.
			matches := t.TempDir()
			if _, err := asidecar.NewWriter(filepath.Join(matches, strconv.FormatInt(id, 10))).Close(); err != nil {
				t.Fatal(err)
			}
			doc, err := library.BuildAnalysisDoc(st, id, matches)
			if err != nil {
				t.Fatal(err)
			}
			var holds []kitHoldRow
			for _, h := range doc.Kits.Holds {
				holds = append(holds, kitHoldRow{SteamID: h.SteamID, From: h.From, To: h.To})
			}
			var windows []kitWindowRow
			for _, w := range doc.Kits.Windows {
				windows = append(windows, kitWindowRow{ID: w.ID, From: w.From, To: w.To})
			}
			if !reflect.DeepEqual(holds, fx.Stream.Holds) {
				t.Errorf("holds differ from the committed stream: got %d, want %d", len(holds), len(fx.Stream.Holds))
			}
			if !reflect.DeepEqual(windows, fx.Stream.Windows) {
				t.Errorf("windows differ from the committed stream: got %d, want %d", len(windows), len(fx.Stream.Windows))
			}
			if !reflect.DeepEqual(windowsByID(windows), windowsByID(fx.Expect.Windows)) {
				t.Errorf("kit windows differ from the old rule")
			}
			for sid, want := range fx.Expect.Held {
				var got strings.Builder
				for _, tick := range fx.Expect.Ticks {
					got.WriteByte(map[bool]byte{true: '1', false: '0'}[kitHeldAt(holds, sid, tick)])
				}
				if got.String() != want {
					t.Errorf("held state for %s differs from the old rule", sid)
				}
			}
		})
	}
}

// windowsByID keys the windows by drop id (the producer's order is the store's
// drop order; the old rule's expectations are sorted by id).
func windowsByID(ws []kitWindowRow) map[int64]kitWindowRow {
	out := make(map[int64]kitWindowRow, len(ws))
	for _, w := range ws {
		out[w.ID] = w
	}
	return out
}

// kitHeldAt reads a player's held intervals at one tick (the frontend lookup).
func kitHeldAt(holds []kitHoldRow, sid string, tick int) bool {
	for _, h := range holds {
		if h.SteamID == sid && tick >= h.From && (h.To == nil || tick < *h.To) {
			return true
		}
	}
	return false
}
