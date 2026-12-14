package store

// Tests for the behind-set as a PROBE rather than a list facet: ScopeBehind
// (the render refusal's question: "is this scope's analysis stale?") and the
// behind flag the four direct analytics reads carry. Both spell the same
// predicate — behindCond — so both are pinned against the library's
// {Behind: true} facet, the one other spelling of the question.

import (
	"database/sql"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// behindFacetSet is the facet's answer as a membership set: the ids
// ListMatches returns for {Behind: true} — THE other spelling of the
// question ScopeBehind asks.
func behindFacetSet(t *testing.T, s *Store) map[int64]bool {
	t.Helper()
	out := map[int64]bool{}
	for _, id := range listIDs(t, s, "", MatchListFilter{Behind: true}) {
		out[id] = true
	}
	return out
}

// TestScopeBehindAgreesWithBehindFacet pins the agreement the render
// refusal is built on: for every match the facet's answer is ScopeBehind's
// match-scope answer (never analyzed, current, stale stamp, not ready), and
// each pool scope is "some READY match of the scope's pool is a member of
// that set". Mutation demo: dropping the status = 'ready' arm from
// behindCond flips the not-ready row in both spellings at once, and
// dropping it from only one of them fails this pin.
func TestScopeBehindAgreesWithBehindFacet(t *testing.T) {
	s := mustOpenMemory(t)
	base := time.Now().Truncate(time.Second)
	never := saveTestMatch(t, s, "/d/sb-never.dem", "sha-sb-never", base)
	current := saveTestMatch(t, s, "/d/sb-current.dem", "sha-sb-current", base.Add(time.Hour))
	older := saveTestMatch(t, s, "/d/sb-older.dem", "sha-sb-older", base.Add(2*time.Hour))
	nonReady := saveTestMatch(t, s, "/d/sb-nonready.dem", "sha-sb-nonready", base.Add(3*time.Hour))

	// Live rules; current carries them, older carries a different trade
	// window (a stale stamp), never carries none at all, nonReady is stamped
	// stale too but is queued — never re-runnable, so never "behind".
	cfg := models.AnalysisConfig{TradeWindowS: 5, TradeOppDistance: 1000}
	loadouts := models.DefaultBuyLoadouts()
	if _, _, err := s.setConfigT(cfg, loadouts); err != nil {
		t.Fatalf("SetConfig: %v", err)
	}
	stampMatchAt(t, s, current, testFingerprints(cfg, loadouts))
	stale := cfg
	stale.TradeWindowS = 4
	stampMatchAt(t, s, older, testFingerprints(stale, loadouts))
	stampMatchAt(t, s, nonReady, testFingerprints(stale, loadouts))
	if _, err := s.db.Exec(`UPDATE matches SET status = 'queued' WHERE id = ?`, nonReady); err != nil {
		t.Fatalf("flip non-ready: %v", err)
	}

	facet := behindFacetSet(t, s)
	if len(facet) != 2 || !facet[never] || !facet[older] {
		t.Fatalf("behind facet = %v, want [%d %d]", facet, never, older)
	}

	for _, tc := range []struct {
		name string
		id   int64
		want bool
	}{
		{"never analyzed", never, true},
		{"current stamps", current, false},
		{"stale stamp", older, true},
		{"not ready", nonReady, false},
	} {
		got, err := s.ScopeBehind(RawScope{MatchID: tc.id})
		if err != nil {
			t.Fatalf("ScopeBehind(match %d): %v", tc.id, err)
		}
		if got != tc.want {
			t.Errorf("ScopeBehind(%s) = %v, want %v", tc.name, got, tc.want)
		}
		if got != facet[tc.id] {
			t.Errorf("ScopeBehind(%s) = %v, facet says %v — the two spellings disagree", tc.name, got, facet[tc.id])
		}
	}
	// A match the library does not know is in no set: neither the facet nor
	// the refusal claims it (the render then reports its missing target).
	if got, err := s.ScopeBehind(RawScope{MatchID: 999999}); err != nil || got {
		t.Errorf("ScopeBehind(unknown match) = %v, %v; want false, nil", got, err)
	}

	// Library pool: any behind ready match anywhere.
	if got, err := s.ScopeBehind(RawScope{}); err != nil || !got {
		t.Errorf("ScopeBehind(library) = %v, %v; want true, nil", got, err)
	}

	// Player pool: the fixture roster (100, 200) appears in every match —
	// two of them behind. A player whose only match is queued has no READY
	// pool at all, and one in no match either: neither refuses.
	const queuedOnly = "300"
	if _, err := s.db.Exec(`INSERT INTO players (match_id, steam_id, name, side) VALUES (?, ?, 'p', 'T')`, nonReady, queuedOnly); err != nil {
		t.Fatalf("insert player: %v", err)
	}
	for _, tc := range []struct {
		steam string
		want  bool
	}{{"100", true}, {queuedOnly, false}, {"99999999999999999", false}} {
		got, err := s.ScopeBehind(RawScope{SteamID: tc.steam})
		if err != nil {
			t.Fatalf("ScopeBehind(player %s): %v", tc.steam, err)
		}
		if got != tc.want {
			t.Errorf("ScopeBehind(player %s) = %v, want %v", tc.steam, got, tc.want)
		}
	}

	// Map pool: every seeded fixture shares the fixture map name, so move
	// the rows onto named maps — one official map holding only the behind
	// match (refuses), one holding only the current match (does not), and
	// the unofficial fixture name holding a behind READY match: the pool's
	// IsMapName guard keeps it out (mappack.IsMapName is the one gate on
	// map names; AnalysisPending's map pool guards the same way).
	if _, err := s.db.Exec(`UPDATE matches SET map = 'de_inferno' WHERE id = ?`, never); err != nil {
		t.Fatalf("rename to de_inferno: %v", err)
	}
	if _, err := s.db.Exec(`UPDATE matches SET map = 'de_dust2' WHERE id = ?`, current); err != nil {
		t.Fatalf("rename to de_dust2: %v", err)
	}
	// The current match's EncounterBuild stamp folds in its map's geometry hash;
	// a map with no published hash fails closed (behind), so publish it for the
	// renamed map as the build would have.
	if err := s.PublishMapGeometryHash("de_dust2", testGeometryHash); err != nil {
		t.Fatalf("publish de_dust2 geometry: %v", err)
	}
	for _, tc := range []struct {
		mapName string
		want    bool
	}{
		{"de_inferno", true},    // the behind match's pool
		{"de_dust2", false},     // only the current match
		{"De_MiRaGe", false},    // behind ready match present, unofficial name → no pool
		{"de_not_a_map", false}, // no match at all
	} {
		got, err := s.ScopeBehind(RawScope{Map: tc.mapName})
		if err != nil {
			t.Fatalf("ScopeBehind(map %s): %v", tc.mapName, err)
		}
		if got != tc.want {
			t.Errorf("ScopeBehind(map %s) = %v, want %v", tc.mapName, got, tc.want)
		}
	}
}

// TestDirectReadsCarryBehindFlag pins the four analytics reads' second
// result: false while the match's stamps are current for the tables that
// read's columns come from, true once a producer of THOSE tables goes stale,
// and untouched by a producer another read owns (the flag is the read's own
// touched set, not a library-wide word).
func TestDirectReadsCarryBehindFlag(t *testing.T) {
	s := mustOpenMemory(t)
	id := seedReadyMatch(t, s, "sb-reads")

	type read struct {
		name string
		run  func() (bool, error)
	}
	// The four reads, each reporting only its own behind flag.
	reads := []read{
		{"GetRoundClasses", func() (bool, error) { _, b, err := s.GetRoundClasses(id); return b, err }},
		{"GetEconomy", func() (bool, error) { _, b, err := s.GetEconomy(id); return b, err }},
		{"GetKillTags", func() (bool, error) { _, b, err := s.GetKillTags(id, ""); return b, err }},
		{"GetUtility", func() (bool, error) { _, b, err := s.GetUtility(id); return b, err }},
	}
	for _, r := range reads {
		behind, err := r.run()
		if err != nil {
			t.Fatalf("%s: %v", r.name, err)
		}
		if behind {
			t.Errorf("%s: behind = true on a fully stamped match", r.name)
		}
	}

	// A stamp of a producer ONLY the kill-tag read owns goes stale: that
	// read's flag flips, the other three stay current (they do not touch
	// its tables — the flag is AnalysisPending over the read's own set).
	derivs := derivationsTouching("kill_tags,trade_kill_tags")
	if len(derivs) == 0 {
		t.Fatal("no stamped derivation produces the kill-tag tables")
	}
	live, _, err := s.DerivationStamp(id, derivs[0])
	if err != nil {
		t.Fatalf("DerivationStamp(%s): %v", derivs[0], err)
	}
	if err := s.WriteDerivation(id, derivs[0], "stale-"+derivs[0], func(*sql.Tx) error { return nil }); err != nil {
		t.Fatalf("WriteDerivation: %v", err)
	}
	for _, r := range reads {
		behind, err := r.run()
		if err != nil {
			t.Fatalf("%s: %v", r.name, err)
		}
		want := r.name == "GetKillTags"
		if behind != want {
			t.Errorf("%s: behind = %v with a stale %s stamp, want %v", r.name, behind, derivs[0], want)
		}
	}

	// Restore the stamp: every flag is current again.
	if err := s.WriteDerivation(id, derivs[0], live, func(*sql.Tx) error { return nil }); err != nil {
		t.Fatalf("restore WriteDerivation: %v", err)
	}
	for _, r := range reads {
		behind, err := r.run()
		if err != nil {
			t.Fatalf("%s: %v", r.name, err)
		}
		if behind {
			t.Errorf("%s: behind = true after the stamp was restored", r.name)
		}
	}
}
