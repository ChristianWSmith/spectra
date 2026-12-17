package store

import "fmt"

// The read gate seam (LAZY-METRICS-PLAN.md, phase 1). A metric value read
// serves fresh rows only, but a missing or behind unit must be computed
// first. The compute lives in the metrics package (it runs RunRaw, which
// needs *Store), and metrics imports store, so store cannot call it
// directly. Instead store holds a gate function that metrics installs
// (metrics.InstallReadGate). Every fresh-value read in this package calls
// the gate before its query, so the store-internal callers (GetTrend, the
// profile and weapon reads, the query helpers) and the report and service
// callers all read through the same gate.

// ValueReadGrain is the grain a value read asked for.
type ValueReadGrain int

const (
	// GrainMatch is GetMetricValuesForMatch: one match, the match-shaped metrics.
	GrainMatch ValueReadGrain = iota + 1
	// GrainRound is GetMetricValuesForRound: one round, the round-shaped metrics.
	GrainRound
	// GrainPlayer is GetMetricValuesForPlayer: one player's career bucket, or
	// the whole bucket when SteamID is "".
	GrainPlayer
	// GrainSeries is GetPlayerMetricSeries: one player's per-match rows.
	GrainSeries
	// GrainMap is GetMetricValuesForMap: one official map's map-scoped rows
	// (Map names the map; "" is every map's unit).
	GrainMap
	// GrainLive is one profile's live-scope read (LAZY-METRICS-PLAN phase 4):
	// the metrics that bind :window, :map, :side or :baseline, for one player
	// under one window, map, side and baseline. Its unit is that whole scope.
	GrainLive
)

// ValueReadRequest describes one value read to the gate. Its fields are the
// same binds the read itself runs with, so the gate computes the units the
// read will then serve. Window, Map, Side and Baseline are the live-scope
// binds (GrainLive only); the other grains leave them empty.
type ValueReadRequest struct {
	Grain     ValueReadGrain
	MatchID   int64
	Round     int64
	SteamID   string
	MetricIDs []int64
	Window    string
	Map       string
	Side      string
	Baseline  string
}

// ValueReadGate computes what a value read needs before it serves rows. It
// returns an error when a needed compute fails, naming the metric.
type ValueReadGate func(req ValueReadRequest) error

// SetValueReadGate installs the read gate. It is set once, before the store
// serves reads (the metrics package does it at startup).
func (s *Store) SetValueReadGate(g ValueReadGate) { s.gate = g }

// gateValueRead runs the installed gate, if any.
func (s *Store) gateValueRead(req ValueReadRequest) error {
	if s.gate == nil {
		return nil
	}
	return s.gate(req)
}

// readyMatchCond is THE spelling of "only ready matches count" in SQL text:
// the predicate a pooled read puts on the matches it pools over, so every
// pool agrees with map_matches / map_rounds and with the compute pool (which
// enumerates ready matches only: ReadyMatchIDs, ReadyMatchIDsForPlayer,
// ReadyMatchIDsForMap, IsReadyMatch below). A match that leaves the ready
// pool keeps its extracted rows (a failed reprocess deletes nothing), so a
// pool without this predicate would count rows the rest of the system excludes.
// Write it through this constant — never as a literal at a call site; the
// seed macro {{READY_COND:alias}} is its schema.sql spelling (seed_macros.go).
const readyMatchCond = "status = 'ready'"

// IsReadyMatch reports whether a match is ready (its facts are extracted).
// The read gate computes match units only for ready matches, as the sweep does.
func (s *Store) IsReadyMatch(matchID int64) (bool, error) {
	var n int
	if err := s.queryRow(`SELECT COUNT(*) FROM matches WHERE id = ? AND status = 'ready'`, matchID).Scan(&n); err != nil {
		return false, fmt.Errorf("couldn't read the match: %w", err)
	}
	return n > 0, nil
}

// ReadyMatchIDsForPlayer lists the ready matches a human player appears in,
// ascending. A bot id yields none.
func (s *Store) ReadyMatchIDsForPlayer(steamID string) ([]int64, error) {
	return readyMatchIDsForPlayer(fencedQuerier{s}, steamID)
}

// The four "was this unit ever computed" probes below read metric_RUNS, not
// metric_values, because that is the table the schema defines as the proof:
// "A run that returned zero rows leaves no metric_values row, so this table
// is what proves the scope was computed" (schema.sql, metric_runs). A
// GROUP-BY statement that produced no row for a subject — first-bloods,
// clutches, any threshold that no row clears — holds only its run record, so
// a value-row probe would never see the unit and the empty-pool recompute
// below could not be reached for it. Reading runs loses nothing: the run
// record and the value rows are written in ONE transaction
// (replaceRawMetricValues deletes and reinserts both together), so every
// scope that holds value rows holds a run record too.

// HasSteamMetricValues reports whether a metric has COMPUTED one player's
// career unit (match-less, scope_steam_id) — a run record exists for it,
// even when that run stored zero rows. The read gate uses it when a player
// has no READY match left to enumerate: a unit that exists was computed
// while a match was ready, and a status flip may have marked it behind —
// without a unit it would serve the pending state until that player's next
// ready match, so the unit must be computed anyway and moved to the empty
// pool's honest answer. A subject with no run record and no ready match
// gets no unit: there is nothing to move.
func (s *Store) HasSteamMetricValues(metricID int64, steamID string) (bool, error) {
	var n int
	if err := s.queryRow(
		`SELECT COUNT(*) FROM metric_runs WHERE metric_id = ? AND match_id = 0 AND scope_steam_id = ?`,
		metricID, scrub(steamID)).Scan(&n); err != nil {
		return false, fmt.Errorf("couldn't read the metric's run records: %w", err)
	}
	return n > 0, nil
}

// HasLibraryMetricValues reports whether a metric has COMPUTED its LIBRARY
// unit — a run record at match 0 with every scope tag empty, which is exactly
// the unit scopesFor's library shape enumerates (a map or career row carries
// a scope tag of its own and never counts here). The read gate uses it when
// no READY match is left to enumerate as the library unit: the status flips
// that emptied the pool marked the run record behind, and with no unit it
// would serve the pending state until the next match is imported. A run
// record means the unit was computed once (even to zero rows), so it must be
// computed again over the empty pool for its honest answer; a metric that
// never ran its library unit gets no unit — there is nothing to move.
func (s *Store) HasLibraryMetricValues(metricID int64) (bool, error) {
	var n int
	if err := s.queryRow(
		`SELECT COUNT(*) FROM metric_runs WHERE metric_id = ? AND match_id = 0
		 AND scope_steam_id = '' AND scope_round = 0
		 AND scope_window = '' AND scope_map = '' AND scope_side = '' AND scope_baseline = ''`,
		metricID).Scan(&n); err != nil {
		return false, fmt.Errorf("couldn't read the metric's run records: %w", err)
	}
	return n > 0, nil
}

// StoredSteamIDs lists the subjects a metric has RUN its match-less career
// units for (match 0, a steam scope tag): the read gate unions them into the
// career bucket's enumeration, because a subject whose own ready pool
// emptied is absent from ReadyHumanSteamIDs while its stored unit stays
// behind — the bucket-level twin of HasSteamMetricValues' single-subject
// case. Run records rather than value rows, for the reason above: a subject
// whose run stored zero rows still holds a run record and still has a unit
// to move. A subject that never ran is not listed: there is nothing to move.
func (s *Store) StoredSteamIDs(metricID int64) ([]string, error) {
	rows, err := s.query(`SELECT DISTINCT scope_steam_id FROM metric_runs
		WHERE metric_id = ? AND match_id = 0 AND scope_steam_id <> '' ORDER BY scope_steam_id`, metricID)
	if err != nil {
		return nil, fmt.Errorf("couldn't list the metric's run subjects: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("couldn't list the metric's run subjects: %w", err)
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// StoredMapNames lists the maps a metric has RUN its map-scoped units for
// (match 0, a map scope tag): the read gate unions them into the map bucket's
// enumeration, because a map whose ready pool emptied is absent from
// ReadyMapNames while its stored unit stays behind — the map-level twin of
// HasSteamMetricValues' single-subject case (run records, as above). The
// caller filters to the official defuse maps (mappack.IsMapName), as it does
// for the ready list.
func (s *Store) StoredMapNames(metricID int64) ([]string, error) {
	rows, err := s.query(`SELECT DISTINCT scope_map FROM metric_runs
		WHERE metric_id = ? AND match_id = 0 AND scope_map <> '' ORDER BY scope_map`, metricID)
	if err != nil {
		return nil, fmt.Errorf("couldn't list the metric's run maps: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, fmt.Errorf("couldn't list the metric's run maps: %w", err)
		}
		out = append(out, name)
	}
	return out, rows.Err()
}

// readyMatchForPlayerSQL is ReadyMatchIDsForPlayer's statement: the
// pool a career unit enumerates, shared with the metric read fence's
// table set (sqlTables over these statements can't drift from them).
const readyMatchForPlayerSQL = `SELECT DISTINCT p.match_id FROM players p
	JOIN matches m ON m.id = p.match_id
	WHERE p.steam_id = ? AND p.is_bot = 0 AND m.status = 'ready'
	ORDER BY p.match_id`

// readyMatchIDsForPlayer is ReadyMatchIDsForPlayer on any read surface, so
// the stamp's pool check can run inside the store's transaction.
func readyMatchIDsForPlayer(q rowQuerier, steamID string) ([]int64, error) {
	rows, err := q.Query(readyMatchForPlayerSQL, steamID)
	if err != nil {
		return nil, fmt.Errorf("couldn't list the player's matches: %w", err)
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("couldn't list the player's matches: %w", err)
		}
		out = append(out, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't list the player's matches: %w", err)
	}
	return out, nil
}
