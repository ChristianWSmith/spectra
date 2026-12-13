package integration_test

import (
	"path/filepath"
	"reflect"
	"sort"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/library"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/sidecar"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// TestGoldenReplayFactsEqualDatabase pins the replay sidecar's match facts to the
// database reads they replace: on every golden demo, the facts the import writes
// into meta.json (library.ReplayFacts) deep-equal what the store reads back for
// the same match once SaveExtracted has landed. The map notice is compared with
// the same rule the library service evaluates (models.EvaluateContent over the
// stored content facts), under each map state the notice can take.
func TestGoldenReplayFactsEqualDatabase(t *testing.T) {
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
	// Map states the notice can take: unsupported, supported but not extracted, extracted.
	states := map[string]func(string) (supported, extracted bool){
		"unsupported": func(string) (bool, bool) { return false, false },
		"missing":     func(string) (bool, bool) { return true, false },
		"extracted":   func(string) (bool, bool) { return true, true },
	}
	for _, path := range files {
		name := filepath.Base(path)
		if skip, reason := shouldSkip(path); skip {
			t.Logf("%s: %s", name, reason)
			continue
		}
		m := parseGoldenDemo(t, path)
		st, err := store.Open(filepath.Join(t.TempDir(), "replayfacts.db"))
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

		row, err := st.GetMatch(id)
		if err != nil {
			t.Fatalf("%s: GetMatch: %v", name, err)
		}
		ct, tn, err := st.GetTeamNames(id)
		if err != nil {
			t.Fatalf("%s: GetTeamNames: %v", name, err)
		}
		refs, err := st.GetPlayerRefs(id)
		if err != nil {
			t.Fatalf("%s: GetPlayerRefs: %v", name, err)
		}
		facts, err := st.ContentFacts(id)
		if err != nil {
			t.Fatalf("%s: ContentFacts: %v", name, err)
		}

		if row.Map == "" {
			t.Logf("%s: the golden demo names no map", name)
		}
		for stateName, mapState := range states {
			got := library.ReplayFacts(m, mapState)
			where := name + "/" + stateName

			if got.Map != row.Map {
				t.Errorf("%s: map %q, database %q", where, got.Map, row.Map)
			}
			if got.SideSwitches != row.SideSwitches {
				t.Errorf("%s: sideSwitches %d, database %d", where, got.SideSwitches, row.SideSwitches)
			}
			if got.DurationTicks != row.DurationTicks {
				t.Errorf("%s: durationTicks %d, database %d", where, got.DurationTicks, row.DurationTicks)
			}
			if want := (sidecar.TeamNames{CT: ct, T: tn}); got.TeamNames != want {
				t.Errorf("%s: teamNames %+v, database %+v", where, got.TeamNames, want)
			}

			wantRoster := make([]sidecar.RosterEntry, 0, len(refs))
			for _, r := range refs {
				wantRoster = append(wantRoster, sidecar.RosterEntry{SteamID: r.SteamID, Name: r.Name, Side: r.Side, IsBot: r.IsBot})
			}
			if !sameRoster(got.Roster, wantRoster) {
				t.Errorf("%s: roster differs from GetPlayerRefs:\n got %+v\nwant %+v", where, got.Roster, wantRoster)
			}

			notices := models.EvaluateContent(facts,
				func(string) bool { return false },
				func(n string) bool { ok, _ := mapState(n); return ok },
				func(n string) bool { _, ok := mapState(n); return ok })
			var wantNotice *sidecar.MapNotice
			for _, n := range notices {
				if n.Kind == models.ContentMap {
					wantNotice = &sidecar.MapNotice{Name: n.Name, Missing: n.Missing}
				}
			}
			if !reflect.DeepEqual(got.MapNotice, wantNotice) {
				t.Errorf("%s: mapNotice %+v, database rule %+v", where, got.MapNotice, wantNotice)
			}
		}
		_ = st.Close()
	}
}

// sameRoster compares two rosters as sets keyed by SteamID: the database read
// orders by name, the sidecar keeps extract order, and both carry one row per player.
func sameRoster(a, b []sidecar.RosterEntry) bool {
	if len(a) != len(b) {
		return false
	}
	key := func(r []sidecar.RosterEntry) []sidecar.RosterEntry {
		c := append([]sidecar.RosterEntry(nil), r...)
		sort.Slice(c, func(i, j int) bool { return c[i].SteamID < c[j].SteamID })
		return c
	}
	return reflect.DeepEqual(key(a), key(b))
}
