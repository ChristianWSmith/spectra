package analytics

import (
	"context"
	"database/sql"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/store"
	"github.com/ChristianWSmith/spectra/internal/writeback"
)

// Alive-count equivalence (round_alive_counts, AliveCounts): the rows the Go
// derivation stores must equal the counts the replaced SQL macro produced
// (aliveOracleTemplate, the verbatim HEAD body, in clutch_oracle_test.go) on the
// clutch fixture (clSeedFixture), and the store.AliveCTE macro, now a thin read of
// the stored rows, must yield the same counts per kill tick and side. The stored
// seq is the lowest counting death seq at the tick.

// aliveOut is the comparable column set of one alive-count row.
type aliveOut struct {
	Round, Tick, Alive, Seq int
	Side                    string
}

// aliveKey is the per-(round, tick, side) identity of an alive-count row.
func aliveKey(o aliveOut) string { return fmt.Sprintf("%d|%d|%s", o.Round, o.Tick, o.Side) }

func sortAliveOut(rows []aliveOut) {
	sort.Slice(rows, func(i, j int) bool { return aliveKey(rows[i]) < aliveKey(rows[j]) })
}

func TestAliveCountsEquivalence(t *testing.T) {
	fx := clSeedFixture(t)
	derived := AliveCounts(fx.evs, fx.credits, fx.sides, fx.infos)
	if err := fx.st.WriteDerivation(fx.matchID, "AliveCounts", "seed", derived, store.Stamped(store.ReplaceAliveCountsTx)); err != nil {
		t.Fatalf("ReplaceAliveCounts: %v", err)
	}
	// The write is an op now; the reads below go through the raw fixture
	// connection and bypass the fence, so wait for it (and the fixture's
	// earlier KillCredit write).
	if err := fx.st.Fence(context.Background(), writeback.AllTables); err != nil {
		t.Fatalf("fence pending writes: %v", err)
	}

	// The verbatim HEAD alive CTE, read per kill tick and side, with the seq of
	// the lowest counting death at the tick.
	oracleSQL := "WITH " + strings.ReplaceAll(strings.ReplaceAll(aliveOracleTemplate,
		"{{SCOPE_E}}", "e.match_id = :match_id"), "{{SIDE_DOMAIN}}", "sd AS (SELECT 'ct' AS side UNION ALL SELECT 't')") +
		` SELECT cnt.round, cnt.tick, cnt.side, cnt.n, (SELECT MIN(e.seq) FROM events e JOIN kill_credit kc ON kc.match_id = e.match_id AND kc.seq = e.seq WHERE e.match_id = cnt.match_id AND e.round = cnt.round AND e.tick = cnt.tick AND kc.counts_as_death = 1) AS seq FROM cnt WHERE cnt.match_id = :match_id`
	oracle := readAliveRows(t, fx.db, oracleSQL, fx.matchID)

	// The store.AliveCTE macro (the thin read) over the same match.
	macro := readAliveRows(t, fx.db, store.AliveCTE+` SELECT cnt.round, cnt.tick, cnt.side, cnt.n, 0 AS seq FROM cnt WHERE cnt.match_id = :match_id`, fx.matchID)

	// The stored table's rows, as the derivation wrote them.
	stored := readAliveRows(t, fx.db, `SELECT round, tick, side, alive, seq FROM round_alive_counts WHERE match_id = :match_id`, fx.matchID)

	got := make([]aliveOut, 0, len(derived))
	for _, r := range derived {
		got = append(got, aliveOut{Round: r.Round, Tick: r.Tick, Alive: r.Alive, Seq: r.Seq, Side: r.Side})
	}
	sortAliveOut(got)
	sortAliveOut(oracle)
	sortAliveOut(stored)
	if len(oracle) == 0 {
		t.Fatal("alive oracle has no rows; the fixture must have counted kills")
	}
	if !reflect.DeepEqual(got, oracle) {
		t.Fatalf("AliveCounts != SQL oracle\n got: %+v\nwant: %+v", got, oracle)
	}
	if !reflect.DeepEqual(stored, oracle) {
		t.Fatalf("round_alive_counts != SQL oracle\n got: %+v\nwant: %+v", stored, oracle)
	}
	macroCounts := make([]aliveOut, len(macro))
	for i, m := range macro {
		macroCounts[i] = aliveOut{Round: m.Round, Tick: m.Tick, Side: m.Side, Alive: m.Alive}
	}
	wantCounts := make([]aliveOut, len(oracle))
	for i, o := range oracle {
		wantCounts[i] = aliveOut{Round: o.Round, Tick: o.Tick, Side: o.Side, Alive: o.Alive}
	}
	sortAliveOut(macroCounts)
	sortAliveOut(wantCounts)
	if !reflect.DeepEqual(macroCounts, wantCounts) {
		t.Fatalf("ALIVE_CTE macro != SQL oracle\n got: %+v\nwant: %+v", macroCounts, wantCounts)
	}
}

// readAliveRows runs a statement whose columns are round, tick, side, alive and
// seq, for one match (:match_id).
func readAliveRows(t *testing.T, db *sql.DB, q string, matchID int64) []aliveOut {
	t.Helper()
	rows, err := db.Query(q, sql.Named("match_id", matchID))
	if err != nil {
		t.Fatalf("alive read: %v", err)
	}
	defer func() { _ = rows.Close() }()
	var out []aliveOut
	for rows.Next() {
		var r aliveOut
		if err := rows.Scan(&r.Round, &r.Tick, &r.Side, &r.Alive, &r.Seq); err != nil {
			t.Fatalf("scan alive read: %v", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("alive read rows: %v", err)
	}
	return out
}
