package store

import (
	"errors"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// The plugin install gates inside the admission (plan 4.5 item 1):
// two callers released together, exactly one admitted, the loser
// carrying the refusal the caller has always seen, and the writer still
// accepting afterwards (an apply-level refusal would halt it, so every
// later write in the test would fail too).

// TestConcurrentPluginInstallsRefuseTheSameName pins the component and
// zone-set name gates of ReplacePluginComponents / ReplacePluginZoneSets
// — both used to run as a fence pre-check OUTSIDE the admission, where
// two installs released together could each pass and one apply would
// then hit the UNIQUE backstop.
func TestConcurrentPluginInstallsRefuseTheSameName(t *testing.T) {
	cases := []struct {
		name   string
		loser  string
		create func(s *Store, pluginID, name string) error
		exists func(s *Store, name string) (bool, error)
	}{
		{
			name:  "component",
			loser: `already supplied by the plugin`,
			create: func(s *Store, pluginID, name string) error {
				return s.ReplacePluginComponents(pluginID, []PluginComponentDef{{Name: name, Source: "<p/>"}})
			},
			exists: func(s *Store, name string) (bool, error) {
				var n int
				err := s.queryRow(`SELECT COUNT(*) FROM components WHERE name = ?`, name).Scan(&n)
				return n > 0, err
			},
		},
		{
			name:  "zone set",
			loser: `already supplied by the plugin`,
			create: func(s *Store, pluginID, name string) error {
				return s.ReplacePluginZoneSets(pluginID, []models.ZoneSet{{Name: name, Map: "de_mirage"}})
			},
			exists: func(s *Store, name string) (bool, error) {
				var n int
				err := s.queryRow(`SELECT COUNT(*) FROM zone_sets WHERE name = ?`, name).Scan(&n)
				return n > 0, err
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := openMem(t)
			const shared = "race_shared_plugin_name"
			e1, e2 := admitRace(t,
				func() error { return tc.create(s, "race-plugin-a", shared) },
				func() error { return tc.create(s, "race-plugin-b", shared) },
			)
			if (e1 == nil) == (e2 == nil) {
				t.Fatalf("outcomes = (%v, %v): exactly one install may succeed", e1, e2)
			}
			loser := e1
			if loser == nil {
				loser = e2
			}
			if loser == nil || !strings.Contains(loser.Error(), tc.loser) {
				t.Fatalf("loser error = %v, want a %q refusal", loser, tc.loser)
			}
			ok, err := tc.exists(s, shared)
			if err != nil {
				t.Fatalf("exists: %v", err)
			}
			if !ok {
				t.Fatal("the winning install left no row")
			}
			// The writer is alive and accepting: no apply halted it.
			if err := s.AppendQueryHistory(models.QueryHistoryRow{SQL: "SELECT 1", OK: true}); err != nil {
				t.Fatalf("writer after the race: %v", err)
			}
		})
	}
}

// TestConcurrentPluginRowDeletesRefuseOnce pins the registry row gate
// (pluginRowExistsGate) inside the admission: two callers deleting the
// same plugin row together find it exactly once — the loser gets
// ErrNotFound from the gate, with NO op enqueued, so the writer never
// reaches a zero-row DELETE (which for a Durable op would halt it).
// The gate used to run as a fence pre-check outside the admission.
func TestConcurrentPluginRowDeletesRefuseOnce(t *testing.T) {
	s := openMem(t)
	if err := s.UpsertPlugin(PluginRow{ID: "race-plugin", Name: "Race"}); err != nil {
		t.Fatalf("UpsertPlugin: %v", err)
	}
	e1, e2 := admitRace(t,
		func() error { return s.DeletePluginRow("race-plugin") },
		func() error { return s.DeletePluginRow("race-plugin") },
	)
	if (e1 == nil) == (e2 == nil) {
		t.Fatalf("outcomes = (%v, %v): exactly one delete may succeed", e1, e2)
	}
	loser := e1
	if loser == nil {
		loser = e2
	}
	if loser == nil || !errors.Is(loser, ErrNotFound) {
		t.Fatalf("loser error = %v, want ErrNotFound", loser)
	}
	if _, err := s.GetPluginRow("race-plugin"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetPluginRow after the race: err = %v, want ErrNotFound", err)
	}
	// The writer is alive and accepting.
	if err := s.UpsertPlugin(PluginRow{ID: "race-plugin-2", Name: "Race 2"}); err != nil {
		t.Fatalf("writer after the race: %v", err)
	}
}
