package integration_test

import (
	"path/filepath"
	"reflect"
	"sort"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/library"
	"github.com/ChristianWSmith/spectra/internal/sidecar"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// TestGoldenReplayFactsEqualDatabase pins the replay sidecar's match facts to the
// database reads they replace: on every golden demo, the facts the import writes
// into meta.json (library.ReplayFacts) deep-equal what the store reads back for
// the same match once SaveExtracted has landed. The rounds are compared on every
// field the replay reads; the kill counts are analysis output and are not facts.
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
		rounds, err := st.GetRounds(id)
		if err != nil {
			t.Fatalf("%s: GetRounds: %v", name, err)
		}

		got := library.ReplayFacts(m)
		// Round sides: the sidecar's list is round_player_sides, row for row, in
		// the store's read order (round, then steamID).
		sides, err := st.GetRoundPlayerSides(id)
		if err != nil {
			t.Fatalf("%s: GetRoundPlayerSides: %v", name, err)
		}
		var wantSides []sidecar.RoundSide
		for round, bySteam := range sides {
			for steam, side := range bySteam {
				wantSides = append(wantSides, sidecar.RoundSide{Round: round, SteamID: steam, Side: side})
			}
		}
		sort.Slice(wantSides, func(i, j int) bool {
			if wantSides[i].Round != wantSides[j].Round {
				return wantSides[i].Round < wantSides[j].Round
			}
			return wantSides[i].SteamID < wantSides[j].SteamID
		})
		if (len(wantSides) > 0 || len(got.RoundSides) > 0) && !reflect.DeepEqual(got.RoundSides, wantSides) {
			t.Errorf("%s: round sides differ from round_player_sides (got %d, want %d rows)", name, len(got.RoundSides), len(wantSides))
		}
		if got.Map != row.Map {
			t.Errorf("%s: map %q, database %q", name, got.Map, row.Map)
		}
		if got.SideSwitches != row.SideSwitches {
			t.Errorf("%s: sideSwitches %d, database %d", name, got.SideSwitches, row.SideSwitches)
		}
		if got.DurationTicks != row.DurationTicks {
			t.Errorf("%s: durationTicks %d, database %d", name, got.DurationTicks, row.DurationTicks)
		}
		if want := (sidecar.TeamNames{CT: ct, T: tn}); got.TeamNames != want {
			t.Errorf("%s: teamNames %+v, database %+v", name, got.TeamNames, want)
		}

		wantRoster := make([]sidecar.RosterEntry, 0, len(refs))
		for _, r := range refs {
			wantRoster = append(wantRoster, sidecar.RosterEntry{SteamID: r.SteamID, Name: r.Name, Side: r.Side, IsBot: r.IsBot})
		}
		if !sameRoster(got.Roster, wantRoster) {
			t.Errorf("%s: roster differs from GetPlayerRefs:\n got %+v\nwant %+v", name, got.Roster, wantRoster)
		}

		wantRounds := make([]sidecar.RoundFact, 0, len(rounds))
		for _, r := range rounds {
			wantRounds = append(wantRounds, sidecar.RoundFact{
				Number: r.Number, Winner: r.Winner, WinnerTeam: r.WinnerTeam, Reason: r.Reason,
				BombSite: r.BombSite, StartTick: r.StartTick, EndTick: r.EndTick, FreezeEndTick: r.FreezeEndTick,
			})
		}
		if !reflect.DeepEqual(got.Rounds, wantRounds) {
			t.Errorf("%s: rounds differ from GetRounds:\n got %+v\nwant %+v", name, got.Rounds, wantRounds)
		}
		for _, r := range rounds {
			if r.Kills != nil {
				t.Errorf("%s: round %d has kill counts before analysis ran", name, r.Number)
				break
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
