package integration_test

import (
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/library"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/sidecar"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// TestGoldenReplayDetailsEqualDatabase pins details.json to the store's event
// detail reads: for every feed event of every golden demo, the payloads the
// stream answers by seq (absent = empty) equal GetEventDetails' strings.
func TestGoldenReplayDetailsEqualDatabase(t *testing.T) {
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
		st, err := store.Open(filepath.Join(dbDir, "replaydetails.db"))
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
		facts, err := library.ReplayDetails(st, id)
		if err != nil {
			t.Fatalf("%s: ReplayDetails: %v", name, err)
		}
		raw, err := sidecar.EncodeDetails(facts)
		if err != nil {
			t.Fatalf("%s: EncodeDetails: %v", name, err)
		}
		t.Logf("%s: details.json %d bytes", name, len(raw))
		bySeq := map[int]sidecar.DetailFact{}
		for _, f := range facts {
			bySeq[f.Seq] = f
		}

		kinds := append(append([]string{}, sidecar.ReplayRowKinds...), "weapon_drop")
		events, err := st.GetEvents(models.EventFilter{MatchID: id, Kinds: kinds, Limit: store.MaxEventLimit})
		if err != nil {
			t.Fatalf("%s: GetEvents: %v", name, err)
		}
		ids := make([]int64, 0, len(events))
		for _, e := range events {
			ids = append(ids, e.ID)
		}
		dets, err := st.GetEventDetails(ids)
		if err != nil {
			t.Fatalf("%s: GetEventDetails: %v", name, err)
		}
		want := map[int]models.EventDetail{}
		for _, d := range dets {
			want[d.Seq] = d
		}
		for _, e := range events {
			d := want[e.Seq]
			got := bySeq[e.Seq]
			if got.DetailJSON != d.DetailJSON || got.RawJSON != d.RawJSON {
				t.Errorf("%s: seq %d payloads differ from GetEventDetails (kind %s)", name, e.Seq, e.Kind)
				break
			}
		}
		_ = st.Close()
	}
}
