package main

// The zone-value bindings: the stored match_zone_<kind> family is the
// canonical behavior, so the match read is pinned DIFFERENTIALLY against
// it (every zone kind, both grains), and each HeatmapFilter predicate is
// pinned against the fixture rows it must keep or drop. The career and
// map bindings are pinned against the heatmap's match-set semantics
// (the profile scope and the map's ready matches) — the stored pools are
// NOT the reference there: they fold stored rows, and this layer mirrors
// the heatmap by ruling.

import (
	"context"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/analytics"
	"github.com/ChristianWSmith/spectra/internal/metrics"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// zoneEmptyFilter is the app's no-restriction filter: both round bounds
// below zero. (The zero value would read as rounds 0..0, which no stored
// round is — every panel sends the sentinel bounds when it restricts
// nothing.)
func zoneEmptyFilter() HeatmapFilter {
	return HeatmapFilter{RoundFrom: -1, RoundTo: -1}
}

// botSteamID is the synthetic bot key extract writes (0xFF << 56 | entity
// id): the string is_bot_key parses to a bot, so the seeds' humans-only
// guard drops it while the heatmap's players-inclusive roster admits it.
func botSteamID() string {
	return strconv.FormatUint(0xFF<<56, 10)
}

// zoneValueEvents is the shared match fixture's events, in seq order:
// kills, a damage, one HE throw and detonation (the detonation carries no
// Z — the unknown-z row the band filter must treat honestly), a bot's
// kill, a second-round kill, one more kill for an uneven K/D, and a kill
// NO linkage names (the unlinked event no population may count).
func zoneValueEvents() []models.Event {
	return []models.Event{
		{Tick: 10, Round: 1, Kind: models.EventKill, Attacker: "100", Victim: "200", Weapon: "ak47",
			PosX: pf(10), PosY: pf(10), PosZ: pf(0),
			AttackerPosX: pf(11), AttackerPosY: pf(11), AttackerPosZ: pf(5)},
		{Tick: 20, Round: 1, Kind: models.EventKill, Attacker: "200", Victim: "100", Weapon: "awp",
			PosX: pf(20), PosY: pf(20), PosZ: pf(0),
			AttackerPosX: pf(21), AttackerPosY: pf(21), AttackerPosZ: pf(0)},
		{Tick: 30, Round: 1, Kind: models.EventDamage, Attacker: "100", Victim: "200", Weapon: "ak47",
			PosX: pf(30), PosY: pf(30), PosZ: pf(0), Dmg: 30},
		{Tick: 40, Round: 1, Kind: models.EventGrenadeThrow, Attacker: "100", Weapon: "HE Grenade",
			PosX: pf(40), PosY: pf(40), PosZ: pf(0)},
		{Tick: 50, Round: 1, Kind: models.EventGrenade, Attacker: "100", Weapon: "HE Grenade",
			PosX: pf(50), PosY: pf(50), PosZ: nil},
		{Tick: 60, Round: 1, Kind: models.EventKill, Attacker: botSteamID(), Victim: "100", Weapon: "ak47",
			PosX: pf(60), PosY: pf(60), PosZ: pf(0),
			AttackerPosX: pf(61), AttackerPosY: pf(61), AttackerPosZ: pf(0)},
		{Tick: 70, Round: 2, Kind: models.EventKill, Attacker: "100", Victim: "200", Weapon: "ak47",
			PosX: pf(70), PosY: pf(70), PosZ: pf(0),
			AttackerPosX: pf(71), AttackerPosY: pf(71), AttackerPosZ: pf(0)},
		{Tick: 80, Round: 1, Kind: models.EventKill, Attacker: "100", Victim: "200", Weapon: "ak47",
			PosX: pf(12), PosY: pf(12), PosZ: pf(0),
			AttackerPosX: pf(13), AttackerPosY: pf(13), AttackerPosZ: pf(0)},
		{Tick: 90, Round: 1, Kind: models.EventKill, Attacker: "200", Victim: "100", Weapon: "ak47",
			PosX: pf(90), PosY: pf(90), PosZ: pf(0),
			AttackerPosX: pf(91), AttackerPosY: pf(91), AttackerPosZ: pf(0)},
	}
}

// zoneValueLinks is the fixture's linkages, in seq order — written the
// way analyze writes them: both parties of every kill, the damage's
// attacker at the honest unknown (zone_key -1 → NULL) and its victim
// zoned, the grenade rows on their thrower, the bot's kill on both
// parties (the guard, not the linkage, must drop the bot's own row), the
// second-round kill at a second zone, and NO row for the unlinked kill.
func zoneValueLinks() []models.EventZone {
	const label = "somewhere"
	at := func(seq int, role string, key int) models.EventZone {
		return models.EventZone{Src: models.EventZoneSrcEvent, Seq: seq, Role: role, Zone: label, ZoneKey: key}
	}
	return []models.EventZone{
		at(0, models.EventZoneRoleAttacker, 0), at(0, models.EventZoneRoleVictim, 0),
		at(1, models.EventZoneRoleAttacker, 0), at(1, models.EventZoneRoleVictim, 0),
		at(2, models.EventZoneRoleAttacker, -1), at(2, models.EventZoneRoleVictim, 0),
		at(3, models.EventZoneRoleAttacker, 0),
		at(4, models.EventZoneRoleAttacker, 0),
		at(5, models.EventZoneRoleAttacker, 0), at(5, models.EventZoneRoleVictim, 0),
		at(6, models.EventZoneRoleAttacker, 1), at(6, models.EventZoneRoleVictim, 1),
		at(7, models.EventZoneRoleAttacker, 0),
	}
}

// seedZoneValueMatch stores the shared filter fixture: one analyzed ready
// match on de_test (players 100 ct / 200 t / a bot, two rounds, round-1
// sides only) with its zone linkages written after the ready flip, the
// order the store's own fixtures use.
func seedZoneValueMatch(t *testing.T, st *store.Store) int64 {
	t.Helper()
	em := &models.ExtractedMatch{
		Match: models.Match{Map: "de_test", TickRate: 64, DurationTicks: 2000, Frames: 100,
			PlaybackTimeS: 31.25, RealRounds: 2, ExtractedAt: time.Now(), ParseMS: 1},
		Players: []models.Player{
			{SteamID: "100", Name: "a", Side: "ct", FinalStatePresent: true},
			{SteamID: "200", Name: "b", Side: "t", FinalStatePresent: true},
			{SteamID: botSteamID(), Name: "BOT", Side: "t", FinalStatePresent: true},
		},
		PlayerStats: []models.PlayerStats{
			{SteamID: "100", Side: "ct", Name: "a"},
			{SteamID: "200", Side: "t", Name: "b"},
		},
		Rounds: []models.Round{
			{Number: 1, Winner: "ct", StartTick: 0, EndTick: 1000},
			{Number: 2, Winner: "t", StartTick: 1000, EndTick: 2000},
		},
		RoundSides: []models.RoundPlayerSide{
			{Round: 1, SteamID: "100", Side: "ct"},
			{Round: 1, SteamID: "200", Side: "t"},
		},
		Events: zoneValueEvents(),
	}
	id, err := st.CreateMatchRow("/d-zone-values.dem", "zone-values-fixture", 1)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	if err := st.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	// The zone counts read the kill and damage credit rows (kill_credit, damage_credit), so the
	// fixture is analyzed the way an import is: the analyze pass (ComputeContextDeferCareer) writes them.
	if err := analytics.ComputeContextDeferCareer(context.Background(), st, id, analytics.Config{}, nil); err != nil {
		t.Fatalf("analyze: %v", err)
	}
	if err := stampMatchLive(st, id); err != nil {
		t.Fatalf("stamp analyzed rule: %v", err)
	}
	if err := st.SetMatchStatus(id, models.StatusReady, ""); err != nil {
		t.Fatalf("ready: %v", err)
	}
	if err := st.WriteDerivation(id, "ZoneLinks", zoneLinksStampOf(t, st, id), zoneValueLinks(), store.Stamped(store.ReplaceEventZonesTx)); err != nil {
		t.Fatalf("ReplaceEventZones: %v", err)
	}
	return id
}

// zonePairs keys one binding's rows by (subject, dim) — the pair the
// stored reads address a value by — and fails on a duplicate pair.
func zonePairs(t *testing.T, rows []ZoneValue) map[string]*float64 {
	t.Helper()
	out := make(map[string]*float64, len(rows))
	for _, r := range rows {
		key := r.Subject + "\x00" + r.Dim
		if _, dup := out[key]; dup {
			t.Fatalf("duplicate zone pair (subject %q, dim %q)", r.Subject, r.Dim)
		}
		out[key] = r.Value
	}
	return out
}

// storedZonePairs is zonePairs over the stored read's shape.
func storedZonePairs(rows []models.MetricValue) map[string]*float64 {
	out := make(map[string]*float64, len(rows))
	for _, r := range rows {
		out[r.SubjectKey+"\x00"+r.Dim] = r.Value
	}
	return out
}

// requireSameZonePairs pins two pair maps equal — row set, and value
// (nil = the stored NULL, ruling 23's dash; a nil/non-nil mismatch or a
// differing number fails).
func requireSameZonePairs(t *testing.T, what string, got, want map[string]*float64) {
	t.Helper()
	for key, wv := range want {
		gv, ok := got[key]
		if !ok {
			t.Errorf("%s: missing (subject, dim) row %q", what, key)
			continue
		}
		switch {
		case wv == nil && gv == nil:
		case wv == nil || gv == nil:
			t.Errorf("%s: row %q value %v, want %v", what, key, zoneVal(gv), zoneVal(wv))
		case *gv != *wv:
			t.Errorf("%s: row %q value %v, want %v", what, key, *gv, *wv)
		}
	}
	for key := range got {
		if _, ok := want[key]; !ok {
			t.Errorf("%s: unexpected (subject, dim) row %q", what, key)
		}
	}
}

// zoneVal renders a possibly-nil value for a failure message.
func zoneVal(v *float64) any {
	if v == nil {
		return "nil"
	}
	return *v
}

// zoneValueKinds is every kind the zone kind table defines — the ids the
// zone panels offer, exactly the heatmap's kind vocabulary.
func zoneValueKinds() []string {
	return []string{
		"presence", "kills", "deaths", "damage", "kd",
		"he_thrown", "he_det", "flash_thrown", "flash_det",
		"smoke_thrown", "smoke_det", "molotov_thrown", "molotov_det",
		"decoy_thrown", "decoy_det",
	}
}

// zoneKindHasFixtureRows reports whether the shared fixture carries rows
// for the kind (kills, a death, damage, one HE throw and detonation, the
// bot's kill and the unlinked kill — every population but the grenade
// kinds the fixture never fires).
func zoneKindHasFixtureRows(kind string) bool {
	switch kind {
	case "presence", "kills", "deaths", "damage", "kd", "he_thrown", "he_det":
		return true
	}
	return false
}

// TestZoneValuesMatchStoredZoneMetrics is the differential pin: with no
// filter, the binding's per-subject rows must equal the stored
// match_zone_<kind> rows and its subject-"" fold must equal the stored
// match_zone_all_<kind> rows, for EVERY zone kind. The stored family is
// the canonical behavior; a divergence is a bug in this read, not an
// accepted change.
func TestZoneValuesMatchStoredZoneMetrics(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "zone-values.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	matchID := seedZoneValueMatch(t, st)
	metrics.InstallReadGate(st)
	as := newTestAnalytics(t, st)

	for _, kind := range zoneValueKinds() {
		t.Run(kind, func(t *testing.T) {
			def, err := st.GetMetricByName("match_zone_" + kind)
			if err != nil {
				t.Fatalf("GetMetricByName(match_zone_%s): %v", kind, err)
			}
			allDef, err := st.GetMetricByName("match_zone_all_" + kind)
			if err != nil {
				t.Fatalf("GetMetricByName(match_zone_all_%s): %v", kind, err)
			}
			stored, err := st.GetMetricValuesForMatch(matchID, []int64{def.ID})
			if err != nil {
				t.Fatalf("GetMetricValuesForMatch(match_zone_%s): %v", kind, err)
			}
			storedAll, err := st.GetMetricValuesForMatch(matchID, []int64{allDef.ID})
			if err != nil {
				t.Fatalf("GetMetricValuesForMatch(match_zone_all_%s): %v", kind, err)
			}
			rows, err := as.GetZoneValues(matchID, kind, zoneEmptyFilter())
			if err != nil {
				t.Fatalf("GetZoneValues(%s): %v", kind, err)
			}
			perSubject := map[string]*float64{}
			all := map[string]*float64{}
			seen := map[string]bool{}
			for _, r := range rows {
				key := r.Subject + "\x00" + r.Dim
				if seen[key] {
					t.Fatalf("duplicate zone pair (subject %q, dim %q)", r.Subject, r.Dim)
				}
				seen[key] = true
				if r.Subject == "" {
					all[key] = r.Value
				} else {
					perSubject[key] = r.Value
				}
			}
			// The fixture carries rows for these kinds — an empty pair on
			// BOTH sides would compare vacuously, so pin the fixture too.
			if zoneKindHasFixtureRows(kind) && len(perSubject) == 0 {
				t.Fatalf("match_zone_%s served no rows: the fixture carries some, the pin would be vacuous", kind)
			}
			requireSameZonePairs(t, "match_zone_"+kind, perSubject, storedZonePairs(stored))
			requireSameZonePairs(t, "match_zone_all_"+kind, all, storedZonePairs(storedAll))
		})
	}
}

// TestZoneValuesRoundRangeSelectsRounds pins the heatmap's round bounds:
// a range keeps only the events of rounds inside it (the second-round
// kill's zone leaves the population), and the full range serves the
// stored population the differential pin compares against.
func TestZoneValuesRoundRangeSelectsRounds(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "zone-values-rounds.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	matchID := seedZoneValueMatch(t, st)
	as := newTestAnalytics(t, st)

	// Round 1 only: the round-2 kill (its own zone key) drops out.
	rows, err := as.GetZoneValues(matchID, "kills", HeatmapFilter{RoundFrom: 1, RoundTo: 1})
	if err != nil {
		t.Fatalf("GetZoneValues(rounds 1..1): %v", err)
	}
	requireSameZonePairs(t, "kills rounds 1..1", zonePairs(t, rows), map[string]*float64{
		"100\x00de_test|0": pf(2),
		"200\x00de_test|0": pf(1),
		"\x00de_test|0":    pf(3),
	})

	// Round 2 only: just the second-round kill remains.
	rows, err = as.GetZoneValues(matchID, "kills", HeatmapFilter{RoundFrom: 2, RoundTo: 2})
	if err != nil {
		t.Fatalf("GetZoneValues(rounds 2..2): %v", err)
	}
	requireSameZonePairs(t, "kills rounds 2..2", zonePairs(t, rows), map[string]*float64{
		"100\x00de_test|1": pf(1),
		"\x00de_test|1":    pf(1),
	})
}

// TestZoneValuesTeamUsesStoredRoundSides pins the side-at-round filter:
// the party's side comes from the exact freeze-end samples of its own
// round — 100 is ct and 200 is t in round 1, and round 2 has no sample,
// so a team filter drops those rows rather than guessing a side.
func TestZoneValuesTeamUsesStoredRoundSides(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "zone-values-team.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	matchID := seedZoneValueMatch(t, st)
	as := newTestAnalytics(t, st)

	// ct: the round-1 kills by 100; 200's kill (t) and the unsided
	// round-2 kill drop.
	rows, err := as.GetZoneValues(matchID, "kills", HeatmapFilter{RoundFrom: -1, RoundTo: -1, Team: "ct"})
	if err != nil {
		t.Fatalf("GetZoneValues(team ct): %v", err)
	}
	requireSameZonePairs(t, "kills team ct", zonePairs(t, rows), map[string]*float64{
		"100\x00de_test|0": pf(2),
		"\x00de_test|0":    pf(2),
	})

	// t: only 200's round-1 kill.
	rows, err = as.GetZoneValues(matchID, "kills", HeatmapFilter{RoundFrom: -1, RoundTo: -1, Team: "t"})
	if err != nil {
		t.Fatalf("GetZoneValues(team t): %v", err)
	}
	requireSameZonePairs(t, "kills team t", zonePairs(t, rows), map[string]*float64{
		"200\x00de_test|0": pf(1),
		"\x00de_test|0":    pf(1),
	})

	// deaths: the victims of round 1 on ct (100 dies twice there — once
	// to 200, once to the bot); 200's death (t) and the unsided
	// round-2 death drop.
	rows, err = as.GetZoneValues(matchID, "deaths", HeatmapFilter{RoundFrom: -1, RoundTo: -1, Team: "ct"})
	if err != nil {
		t.Fatalf("GetZoneValues(deaths team ct): %v", err)
	}
	requireSameZonePairs(t, "deaths team ct", zonePairs(t, rows), map[string]*float64{
		"100\x00de_test|0": pf(2),
		"\x00de_test|0":    pf(2),
	})
}

// TestZoneValuesPlayerFiltersAdmitCorrectly pins the player list
// predicates: the single selector, the team roster (inclusive of bots —
// the heatmap's roster semantic — while the population stays humans-only,
// so a bot-selected read serves no rows), and an empty non-nil roster
// that admits nobody.
func TestZoneValuesPlayerFiltersAdmitCorrectly(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "zone-values-players.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	matchID := seedZoneValueMatch(t, st)
	as := newTestAnalytics(t, st)

	rows, err := as.GetZoneValues(matchID, "kills", HeatmapFilter{RoundFrom: -1, RoundTo: -1, SteamID: "100"})
	if err != nil {
		t.Fatalf("GetZoneValues(steam 100): %v", err)
	}
	requireSameZonePairs(t, "kills steam 100", zonePairs(t, rows), map[string]*float64{
		"100\x00de_test|0": pf(2),
		"100\x00de_test|1": pf(1),
		"\x00de_test|0":    pf(2),
		"\x00de_test|1":    pf(1),
	})

	rows, err = as.GetZoneValues(matchID, "kills",
		HeatmapFilter{RoundFrom: -1, RoundTo: -1, SteamIDs: []string{"100", "200"}})
	if err != nil {
		t.Fatalf("GetZoneValues(steam ids): %v", err)
	}
	requireSameZonePairs(t, "kills roster 100+200", zonePairs(t, rows), map[string]*float64{
		"100\x00de_test|0": pf(2),
		"100\x00de_test|1": pf(1),
		"200\x00de_test|0": pf(1),
		"\x00de_test|0":    pf(3),
		"\x00de_test|1":    pf(1),
	})

	// An empty non-nil roster admits nobody (the heatmap's contract).
	rows, err = as.GetZoneValues(matchID, "kills",
		HeatmapFilter{RoundFrom: -1, RoundTo: -1, SteamIDs: []string{}})
	if err != nil {
		t.Fatalf("GetZoneValues(empty roster): %v", err)
	}
	if len(rows) != 0 {
		t.Errorf("empty roster rows = %v, want none", rows)
	}

	// The roster admits bots (bots-inclusive, as the heatmap's teamIdsFor
	// does) but the zone population is the seeds' humans-only one, so a
	// bot's own figure never exists — no fabricated row, no error.
	rows, err = as.GetZoneValues(matchID, "kills",
		HeatmapFilter{RoundFrom: -1, RoundTo: -1, SteamID: botSteamID()})
	if err != nil {
		t.Fatalf("GetZoneValues(steam bot): %v", err)
	}
	if len(rows) != 0 {
		t.Errorf("bot rows = %v, want none (the population is humans-only)", rows)
	}
}

// TestZoneValuesZBandFiltersEventHeight pins the layer z band: a band
// keeps only the events whose height is inside it (the kills' attacker
// heights are 0 and 5), and a detonation with no stored Z is dropped by
// a band unless IncludeUnknownZ admits it — the heatmap's half-open band
// and missing-Z rules, on the zone population.
func TestZoneValuesZBandFiltersEventHeight(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "zone-values-band.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	matchID := seedZoneValueMatch(t, st)
	as := newTestAnalytics(t, st)

	lo, hi := 10.0, 20.0
	band := func(includeUnknown bool) HeatmapFilter {
		return HeatmapFilter{RoundFrom: -1, RoundTo: -1, ZMin: &lo, ZMax: &hi, IncludeUnknownZ: includeUnknown}
	}
	rows, err := as.GetZoneValues(matchID, "kills", band(false))
	if err != nil {
		t.Fatalf("GetZoneValues(kills band): %v", err)
	}
	if len(rows) != 0 {
		t.Errorf("kills above the band rows = %v, want none (heights are 0 and 5)", rows)
	}

	inLo, inHi := 0.0, 10.0
	inBand := HeatmapFilter{RoundFrom: -1, RoundTo: -1, ZMin: &inLo, ZMax: &inHi}
	rows, err = as.GetZoneValues(matchID, "kills", inBand)
	if err != nil {
		t.Fatalf("GetZoneValues(kills in band): %v", err)
	}
	requireSameZonePairs(t, "kills in band", zonePairs(t, rows), map[string]*float64{
		"100\x00de_test|0": pf(2),
		"200\x00de_test|0": pf(1),
		"100\x00de_test|1": pf(1),
		"\x00de_test|0":    pf(3),
		"\x00de_test|1":    pf(1),
	})

	// The HE detonation carries no Z: a band drops it…
	rows, err = as.GetZoneValues(matchID, "he_det", inBand)
	if err != nil {
		t.Fatalf("GetZoneValues(he_det band): %v", err)
	}
	if len(rows) != 0 {
		t.Errorf("he_det in band rows = %v, want none (no stored height)", rows)
	}
	// …unless the band admits unknown heights (the frontend's layer-0
	// spelling).
	rows, err = as.GetZoneValues(matchID, "he_det", HeatmapFilter{
		RoundFrom: -1, RoundTo: -1, ZMin: &lo, ZMax: &hi, IncludeUnknownZ: true})
	if err != nil {
		t.Fatalf("GetZoneValues(he_det unknown z): %v", err)
	}
	requireSameZonePairs(t, "he_det unknown z", zonePairs(t, rows), map[string]*float64{
		"100\x00de_test|0": pf(1),
		"\x00de_test|0":    pf(1),
	})
}

// TestZoneValuesRejectUnknownKind pins the guard rail: a kind the zone
// kind table does not define is an error, presence and kd included in
// the accepted set (kd composes kills and deaths).
func TestZoneValuesRejectUnknownKind(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "zone-values-kind.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	matchID := seedZoneValueMatch(t, st)
	as := newTestAnalytics(t, st)

	if _, err := as.GetZoneValues(matchID, "bogus", zoneEmptyFilter()); err == nil {
		t.Fatal("unknown kind: err = nil, want the unknown-zone-type error")
	}
	if _, err := as.GetZoneValues(matchID, "kd", zoneEmptyFilter()); err != nil {
		t.Errorf("kd: %v, want the composed fold", err)
	}
	if _, err := as.GetZoneValues(matchID, "presence", zoneEmptyFilter()); err != nil {
		t.Errorf("presence: %v, want the recorded-events population", err)
	}
}

// seedZonePoolMatch stores one pool fixture match: its own map, players
// and round sides, one kill from attacker to victim zoned at zoneKey,
// stamped analyzed (the pool reads probe the rule version) and — when
// ready — flipped to ready so the heatmap's match set admits it.
func seedZonePoolMatch(t *testing.T, st *store.Store, sha, mapName string, ready bool,
	attacker, victim string, zoneKey int, sides []models.RoundPlayerSide) int64 {
	t.Helper()
	em := &models.ExtractedMatch{
		Match: models.Match{Map: mapName, TickRate: 64, DurationTicks: 1000, Frames: 100,
			PlaybackTimeS: 15.625, RealRounds: 1, ExtractedAt: time.Now(), ParseMS: 1},
		Players: []models.Player{
			{SteamID: attacker, Name: "a", Side: "ct", FinalStatePresent: true},
			{SteamID: victim, Name: "b", Side: "t", FinalStatePresent: true},
		},
		PlayerStats: []models.PlayerStats{
			{SteamID: attacker, Side: "ct", Name: "a"},
			{SteamID: victim, Side: "t", Name: "b"},
		},
		Rounds:     []models.Round{{Number: 1, Winner: "ct", StartTick: 0, EndTick: 1000}},
		RoundSides: sides,
		Events: []models.Event{{
			Tick: 10, Round: 1, Kind: models.EventKill, Attacker: attacker, Victim: victim, Weapon: "ak47",
			PosX: pf(1), PosY: pf(1), PosZ: pf(0),
			AttackerPosX: pf(1), AttackerPosY: pf(1), AttackerPosZ: pf(0),
		}},
	}
	id, err := st.CreateMatchRow("/d-"+sha+".dem", sha, 1)
	if err != nil {
		t.Fatalf("CreateMatchRow(%s): %v", sha, err)
	}
	if err := st.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted(%s): %v", sha, err)
	}
	if err := analytics.ComputeContextDeferCareer(context.Background(), st, id, analytics.Config{}, nil); err != nil {
		t.Fatalf("analyze(%s): %v", sha, err)
	}
	if err := stampMatchLive(st, id); err != nil {
		t.Fatalf("stamp analyzed rule: %v", err)
	}
	if ready {
		if err := st.SetMatchStatus(id, models.StatusReady, ""); err != nil {
			t.Fatalf("ready(%s): %v", sha, err)
		}
	}
	links := []models.EventZone{
		{Src: models.EventZoneSrcEvent, Seq: 0, Role: models.EventZoneRoleAttacker, Zone: "z", ZoneKey: zoneKey},
		{Src: models.EventZoneSrcEvent, Seq: 0, Role: models.EventZoneRoleVictim, Zone: "z", ZoneKey: zoneKey},
	}
	if err := st.WriteDerivation(id, "ZoneLinks", zoneLinksStampOf(t, st, id), links, store.Stamped(store.ReplaceEventZonesTx)); err != nil {
		t.Fatalf("ReplaceEventZones(%s): %v", sha, err)
	}
	return id
}

// seedZonePoolFixtures seeds the shared pool set: A and B (in every
// scope below), C (never ready — the heatmap's match set is the ready
// pool), D (another map), and E (a match 100 never played). A/B/D zoned
// at keys 0/1/3, C at 2, E at 4 — the dim names the fixture apart.
func seedZonePoolFixtures(t *testing.T, st *store.Store) {
	t.Helper()
	sidesABCD := []models.RoundPlayerSide{
		{Round: 1, SteamID: "100", Side: "ct"},
		{Round: 1, SteamID: "200", Side: "t"},
	}
	sidesE := []models.RoundPlayerSide{
		{Round: 1, SteamID: "300", Side: "ct"},
		{Round: 1, SteamID: "400", Side: "t"},
	}
	seedZonePoolMatch(t, st, "pool-a", "de_test", true, "100", "200", 0, sidesABCD)
	seedZonePoolMatch(t, st, "pool-b", "de_test", true, "100", "200", 1, sidesABCD)
	seedZonePoolMatch(t, st, "pool-c", "de_test", false, "100", "200", 2, sidesABCD)
	seedZonePoolMatch(t, st, "pool-d", "de_other", true, "100", "200", 3, sidesABCD)
	seedZonePoolMatch(t, st, "pool-e", "de_test", true, "300", "400", 4, sidesE)
}

// TestCareerZoneValuesPoolMatchesProfileScope pins the career binding's
// match set to the heatmap's: the profile scope at all-window, all-side
// (the ready pool on one map), so the not-ready match, the other map and
// the match 100 never played all stay out, and 'all' pools every map.
func TestCareerZoneValuesPoolMatchesProfileScope(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "zone-values-career.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	seedZonePoolFixtures(t, st)
	metrics.InstallReadGate(st)
	ps := &ProfileService{st: st}

	rows, err := ps.GetCareerZoneValues("100", "de_test", "kills", zoneEmptyFilter())
	if err != nil {
		t.Fatalf("GetCareerZoneValues(de_test): %v", err)
	}
	requireSameZonePairs(t, "career de_test kills", zonePairs(t, rows), map[string]*float64{
		"100\x00de_test|0": pf(1),
		"100\x00de_test|1": pf(1),
		"\x00de_test|0":    pf(1),
		"\x00de_test|1":    pf(1),
	})

	// 'all' adds the other map's match; the not-ready match (key 2) and
	// the match 100 did not play (key 4) never enter the scope.
	rows, err = ps.GetCareerZoneValues("100", "all", "kills", zoneEmptyFilter())
	if err != nil {
		t.Fatalf("GetCareerZoneValues(all): %v", err)
	}
	pairs := zonePairs(t, rows)
	for _, absent := range []string{"100\x00de_test|2", "100\x00de_test|4"} {
		if _, ok := pairs[absent]; ok {
			t.Errorf("career all: row %q present, want absent (out of scope)", absent)
		}
	}
	requireSameZonePairs(t, "career all kills", pairs, map[string]*float64{
		"100\x00de_test|0":  pf(1),
		"100\x00de_test|1":  pf(1),
		"100\x00de_other|3": pf(1),
		"\x00de_test|0":     pf(1),
		"\x00de_test|1":     pf(1),
		"\x00de_other|3":    pf(1),
	})

	// The side-at-round filter resolves each match's own samples: every
	// fixture's attacker is ct, so a t filter serves nothing.
	rows, err = ps.GetCareerZoneValues("100", "de_test", "kills",
		HeatmapFilter{RoundFrom: -1, RoundTo: -1, Team: "t"})
	if err != nil {
		t.Fatalf("GetCareerZoneValues(team t): %v", err)
	}
	if len(rows) != 0 {
		t.Errorf("career team t rows = %v, want none", rows)
	}
}

// TestMapZoneValuesPoolMatchesReadyMapMatches pins the map binding's
// match set to the heatmap's: every ready match on the map exactly (the
// player who did not play still counts — a map pool has no subject
// filter), the not-ready match and other maps out, and an id that is not
// a defuse map refused.
func TestMapZoneValuesPoolMatchesReadyMapMatches(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "zone-values-map.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	seedZonePoolFixtures(t, st)
	ms := &MapService{st: st}

	rows, err := ms.GetMapZoneValues("de_test", "kills", zoneEmptyFilter())
	if err != nil {
		t.Fatalf("GetMapZoneValues(de_test): %v", err)
	}
	requireSameZonePairs(t, "map de_test kills", zonePairs(t, rows), map[string]*float64{
		"100\x00de_test|0": pf(1),
		"100\x00de_test|1": pf(1),
		"300\x00de_test|4": pf(1),
		"\x00de_test|0":    pf(1),
		"\x00de_test|1":    pf(1),
		"\x00de_test|4":    pf(1),
	})

	rows, err = ms.GetMapZoneValues("de_other", "kills", zoneEmptyFilter())
	if err != nil {
		t.Fatalf("GetMapZoneValues(de_other): %v", err)
	}
	requireSameZonePairs(t, "map de_other kills", zonePairs(t, rows), map[string]*float64{
		"100\x00de_other|3": pf(1),
		"\x00de_other|3":    pf(1),
	})

	// Side-at-round on the map pool: every fixture's attacker is ct.
	rows, err = ms.GetMapZoneValues("de_test", "kills",
		HeatmapFilter{RoundFrom: -1, RoundTo: -1, Team: "t"})
	if err != nil {
		t.Fatalf("GetMapZoneValues(team t): %v", err)
	}
	if len(rows) != 0 {
		t.Errorf("map team t rows = %v, want none", rows)
	}

	if _, err := ms.GetMapZoneValues("workshop/5/de_x", "kills", zoneEmptyFilter()); err == nil {
		t.Fatal("workshop id: err = nil, want the not-a-map-id error")
	}
}

// zoneLinksStampOf is the ZoneLinks stamp analysis wrote for the match: a fixture that replaces
// the linkage rows keeps it, so the match stays current for ZoneLinks.
func zoneLinksStampOf(t *testing.T, st *store.Store, id int64) string {
	t.Helper()
	fp, ok, err := st.DerivationStamp(id, store.ZoneLinksDerivation)
	if err != nil || !ok {
		t.Fatalf("ZoneLinks stamp of match %d = (%q, %v, %v); want the analysis stamp", id, fp, ok, err)
	}
	return fp
}
