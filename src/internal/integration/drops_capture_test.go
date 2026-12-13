package integration_test

// The drops read-side equivalence oracle. The golden demo runs through the real
// import, analyze and sweep path, and the read surface a drop reaches the UI by
// is captured into testdata/drops_read.golden.json: every typed event row in
// timeline order (id and seq dropped, ORDER kept), the drop rows' detail and
// position, and the stored match_weapon_drops values. The capture is taken
// BEFORE the read side moves, and the moved read side must reproduce it exactly.
//
// Regenerate (only when the capture itself is meant to change):
//
//	DROPS_READ_UPDATE=1 ../scripts/heavy-test go test ./internal/integration -run '^TestDropsReadCapture$' -count=1

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

const dropsReadGolden = "testdata/drops_read.golden.json"

// dropsReadCapture is the golden file's shape. Every value is content only.
type dropsReadCapture struct {
	// Events is GetEvents with no filter, every kind, unlimited, in its order.
	Events []map[string]any `json:"events"`
	// Drops is every weapon_drop row in the same order, read through
	// GetEventDetails: tick, round, attacker, weapon, position, and the
	// detail's cat/mag/reserve (the drop fields the readers consume).
	Drops []dropReadRow `json:"drops"`
	// MatchWeaponDrops is the stored match_weapon_drops metric per subject.
	MatchWeaponDrops []dropMetricRow `json:"match_weapon_drops"`
}

type dropReadRow struct {
	Tick     int      `json:"tick"`
	Round    int      `json:"round"`
	Attacker string   `json:"attacker"`
	Weapon   string   `json:"weapon"`
	X        *float64 `json:"x"`
	Y        *float64 `json:"y"`
	Z        *float64 `json:"z"`
	Cat      any      `json:"cat"`
	Mag      any      `json:"mag"`
	Reserve  any      `json:"reserve"`
}

type dropMetricRow struct {
	SubjectKey string `json:"subject_key"`
	Dim        string `json:"dim"`
	Value      any    `json:"value"`
}

// TestDropsReadCapture pins the drop read surface on the golden demo. Without
// DROPS_READ_UPDATE it compares against the golden file; with it, it writes.
func TestDropsReadCapture(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping golden-demo drops capture in -short mode")
	}
	if skip, reason := shouldSkip(demoPath); skip {
		t.Skip(reason)
	}
	st, id, _, _ := loadGoldenStore(t)

	rows, err := st.GetEvents(models.EventFilter{MatchID: id, Limit: store.MaxEventLimit})
	if err != nil {
		t.Fatalf("GetEvents: %v", err)
	}
	got := dropsReadCapture{Events: []map[string]any{}, Drops: []dropReadRow{}}
	var dropIDs []int64
	for _, r := range rows {
		if r.Kind == string(models.EventWeaponDrop) {
			dropIDs = append(dropIDs, r.ID)
		}
		got.Events = append(got.Events, eventReadFields(r))
	}
	details, err := st.GetEventDetails(dropIDs)
	if err != nil {
		t.Fatalf("GetEventDetails: %v", err)
	}
	for _, d := range details {
		var payload struct {
			Cat     any `json:"cat"`
			Mag     any `json:"mag"`
			Reserve any `json:"reserve"`
		}
		if err := json.Unmarshal([]byte(d.DetailJSON), &payload); err != nil {
			t.Fatalf("weapon_drop detail %q: %v", d.DetailJSON, err)
		}
		got.Drops = append(got.Drops, dropReadRow{
			Tick: d.Tick, Round: d.Round, Attacker: d.Attacker, Weapon: d.Weapon,
			X: d.PosX, Y: d.PosY, Z: d.PosZ,
			Cat: payload.Cat, Mag: payload.Mag, Reserve: payload.Reserve,
		})
	}

	def, err := st.GetMetricByName("match_weapon_drops")
	if err != nil {
		t.Fatalf("GetMetricByName: %v", err)
	}
	// The metric's statement run for this match. The stored read is not used:
	// the live fingerprints of this fixture do not match its Compute config, so
	// the read gate would hold the unit behind. The statement is the same one
	// the stored unit runs.
	res, err := st.QueryMetric(context.Background(), def.RunExpr, []any{sql.Named("match_id", id)})
	if err != nil {
		t.Fatalf("QueryMetric(match_weapon_drops): %v", err)
	}
	got.MatchWeaponDrops = []dropMetricRow{}
	for _, r := range res.Rows {
		got.MatchWeaponDrops = append(got.MatchWeaponDrops, dropMetricRow{
			SubjectKey: fmt.Sprint(r[0]), Dim: fmt.Sprint(r[1]), Value: r[2],
		})
	}

	raw, err := json.MarshalIndent(got, "", "  ")
	if err != nil {
		t.Fatalf("marshal capture: %v", err)
	}
	raw = append(raw, '\n')
	if os.Getenv("DROPS_READ_UPDATE") != "" {
		if err := os.WriteFile(dropsReadGolden, raw, 0o600); err != nil {
			t.Fatalf("write %s: %v", dropsReadGolden, err)
		}
		t.Logf("wrote %s: %d events, %d drops, %d metric rows", dropsReadGolden, len(got.Events), len(got.Drops), len(got.MatchWeaponDrops))
		return
	}
	want, err := os.ReadFile(dropsReadGolden) //nolint:gosec // fixed testdata path
	if err != nil {
		t.Fatalf("read %s: %v (regenerate with DROPS_READ_UPDATE=1)", dropsReadGolden, err)
	}
	if string(want) != string(raw) {
		t.Fatalf("drops read surface moved: %d events, %d drops, %d metric rows; diff %s against the capture", len(got.Events), len(got.Drops), len(got.MatchWeaponDrops), dropsReadGolden)
	}
}

// eventReadFields is one EventRow as the oracle keeps it: every field but the
// row id and the seq (renumbering is expected; the order is what is pinned).
func eventReadFields(r models.EventRow) map[string]any {
	b, _ := json.Marshal(r)
	var out map[string]any
	_ = json.Unmarshal(b, &out)
	delete(out, "id")
	delete(out, "seq")
	return out
}
