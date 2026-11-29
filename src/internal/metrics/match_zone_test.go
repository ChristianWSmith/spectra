package metrics

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/store"
)

// Known answers for the match-scope zone seeds (match_zone_kills,
// match_zone_deaths, match_zone_kd, match_zone_share) on the zone fixture of
// zone_metrics_test.go (match 1, de_test, zones Bombsite A / Middle / Long Jump).
//
// The fixture's eight kill events (see seedZoneFixture) give, per player,
// the counted kills by the killer position and the counted deaths by the
// victim position. One extra event is added here (seq 9: attacker V9, victim
// O, victim position (1010, 0, 0), i.e. no hull, nearest centre Middle) so a
// zone with deaths and no kills exists.
//
// Hand derivation, S = zoneSubject (76561198000000001):
//
//	kills  (events 1, 2, 3, 6, 7):  Bombsite A 1, Middle 1, Long Jump 2, unplaced 1; total 5
//	deaths (events 4, 5, 8):        Bombsite A 1, Middle 1, Long Jump 1;             total 3
//	kd     = kills / max(deaths, 1): Bombsite A 1/1 = 1, Middle 1/1 = 1, Long Jump 2/1 = 2, unplaced 1/1 = 1
//	share  = (kills + deaths) / 8:  Bombsite A 2/8 = 0.25, Middle 2/8 = 0.25, Long Jump 3/8 = 0.375, unplaced 1/8 = 0.125
//
// O = 76561198000000002:
//
//	kills  (event 4, killer position (0, 0, 0) inside the box):  Bombsite A 1; total 1
//	deaths (event 9):                                            Middle 1;     total 1
//	kd: Bombsite A 1/max(0, 1) = 1; Middle 0/max(1, 1) = 0 (a zone with deaths and no kills)
//	share over total 2: Bombsite A 1/2 = 0.5, Middle 1/2 = 0.5
//
// Only the rows of S and O are asserted; other subjects in the fixture (the
// V-prefixed keys) are not checked here.
const zoneSubjectO = "76561198000000002"

func openMatchZoneStore(t *testing.T) *store.Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), "match_zone.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() {
		_ = st.CloseRO()
		_ = st.Close()
	})
	seedZoneFixture(t, path)
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatalf("open seed conn: %v", err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.Exec(`INSERT INTO events (match_id, seq, tick, kind, attacker, victim, pos_x, pos_y, pos_z, apos_x, apos_y, apos_z) VALUES
		(1, 9, 900, 'kill', 'V9', ?, 1010, 0, 0, NULL, NULL, NULL)`, zoneSubjectO); err != nil {
		t.Fatalf("seed extra death: %v", err)
	}
	return st
}

// storeMatchZoneBases stores the per-match zone counts the K/D and share read
// through metric(), the way the production run writes a dependency first.
func storeMatchZoneBases(t *testing.T, st *store.Store) {
	t.Helper()
	cfg, err := st.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	for _, name := range []string{"match_zone_kills", "match_zone_deaths"} {
		def, err := st.GetMetricByName(name)
		if err != nil {
			t.Fatalf("GetMetricByName %s: %v", name, err)
		}
		if err := RunRaw(t.Context(), st, def.ID, def.Version, cfg.RuleVersion, def.RunExpr, store.RawScope{MatchID: 1}); err != nil {
			t.Fatalf("RunRaw(%s): %v", name, err)
		}
	}
}

// checkMatchZoneRows asserts the rows of each subject in want exactly (every
// expected dim present with its value, nil = NULL, and no other dim for that
// subject). Rows of subjects not in want are ignored.
func checkMatchZoneRows(t *testing.T, name string, got map[string]*float64, want map[string]*float64) {
	t.Helper()
	subjects := map[string]bool{}
	for key := range want {
		subjects[strings.SplitN(key, "|", 2)[0]] = true
	}
	for key, w := range want {
		g, ok := got[key]
		if !ok {
			t.Errorf("%s: missing row %q", name, key)
			continue
		}
		if (w == nil) != (g == nil) || (w != nil && *w != *g) {
			t.Errorf("%s: %q = %v, want %v", name, key, fmtPtr(g), fmtPtr(w))
		}
	}
	for key, g := range got {
		if !subjects[strings.SplitN(key, "|", 2)[0]] {
			continue
		}
		if _, ok := want[key]; !ok {
			t.Errorf("%s: unexpected row %q = %v", name, key, fmtPtr(g))
		}
	}
}

func fmtPtr(v *float64) any {
	if v == nil {
		return "NULL"
	}
	return *v
}

func TestMatchZoneKnownAnswer(t *testing.T) {
	st := openMatchZoneStore(t)
	storeMatchZoneBases(t, st)
	f := func(v float64) *float64 { return &v }
	S, O := zoneSubject, zoneSubjectO
	cases := map[string]map[string]*float64{
		"match_zone_kills": {
			S + "|Bombsite A": f(1), S + "|Middle": f(1), S + "|Long Jump": f(2), S + "|unplaced": f(1),
			O + "|Bombsite A": f(1),
		},
		"match_zone_deaths": {
			S + "|Bombsite A": f(1), S + "|Middle": f(1), S + "|Long Jump": f(1),
			O + "|Middle": f(1),
		},
		"match_zone_kd": {
			S + "|Bombsite A": f(1), S + "|Middle": f(1), S + "|Long Jump": f(2), S + "|unplaced": f(1),
			O + "|Bombsite A": f(1), O + "|Middle": f(0),
		},
		"match_zone_share": {
			S + "|Bombsite A": f(0.25), S + "|Middle": f(0.25), S + "|Long Jump": f(0.375), S + "|unplaced": f(0.125),
			O + "|Bombsite A": f(0.5), O + "|Middle": f(0.5),
		},
	}
	for name, want := range cases {
		checkMatchZoneRows(t, name, runWeaponDuelsSeed(t, st, name), want)
	}
}
