package store

import (
	"fmt"

	"github.com/ChristianWSmith/spectra/internal/mappack"
)

// ScopeBehind reports whether the behind-set covers a RENDER scope's match
// pool: some ready match of the scope carries a stamp that is not current
// for every stamped derivation (or carries none at all — a never-analyzed
// ready match is behind, fail-closed), where "behind" is the ONE spelling
// behindCond (queries.go) — the same arm MatchListFilter.Behind builds its
// facet from. Report refusal (renderTemplateDoc) asks this and refuses while
// it answers true; nothing else in the app may grow a second spelling.
//
// The scope's pool is the scope's own membership:
//
//	MatchID  that one match (the facet arm over one row: a match that is not
//	         ready is not in the behind-set, so a queued/parsing target is
//	         NOT refused — it simply cannot be re-run yet; a FAILED target is
//	         refused by the render funnel's separate status probe,
//	         store.MatchAnalysisFailed → errReportAnalysisFailed in
//	         platformservice.go — same render entry, deliberately not this
//	         spelling),
//	SteamID  every ready match the player appears in as a human
//	         (readyMatchIDsForPlayer's membership),
//	Map      every ready match on that official map
//	         (readyMatchIDsForMap's membership; a name that is not an
//	         official map has no pool),
//	none     the library pool (every ready match).
//
// A pool probe answers the OWNER rule for multi-match scopes: one behind
// match refuses the whole profile/map report. AnalysisPending's semantics
// are deliberately untouched by this — that predicate serves the read gate's
// metric refusal and keeps its own (ready-less) match branch.
// DATA-BOUNDARY-EXCEPTION-1 — non-current analysis is refused or worded failed+reason, never rendered stale; declared in PRODUCT.md Constitution·Freshness.
func (s *Store) ScopeBehind(scope RawScope) (bool, error) {
	// The arm, spelled once: NOT stampsCurrent(alias) AND alias.status ready.
	cond, cargs := behindCond("m")
	var (
		q    string
		args []any
	)
	switch {
	case scope.MatchID > 0:
		q = `SELECT EXISTS (SELECT 1 FROM matches m WHERE m.id = ? AND ` + cond + `)`
		args = append([]any{scope.MatchID}, cargs...)
	case scope.SteamID != "":
		q = `SELECT EXISTS (SELECT 1 FROM players p
			JOIN matches m ON m.id = p.match_id
			WHERE p.steam_id = ? AND ` + HumanOnly("p") + ` AND ` + cond + `)`
		args = append([]any{scrub(scope.SteamID)}, cargs...)
	case scope.Map != "" && mappack.IsMapName(scope.Map):
		q = `SELECT EXISTS (SELECT 1 FROM matches m WHERE m.map = ? AND ` + cond + `)`
		args = append([]any{scope.Map}, cargs...)
	case scope.Map != "":
		return false, nil
	default:
		q = `SELECT EXISTS (SELECT 1 FROM matches m WHERE ` + cond + `)`
		args = cargs
	}
	var behind bool
	if err := s.rdb().QueryRow(q, args...).Scan(&behind); err != nil {
		return false, fmt.Errorf("couldn't read the analysis state: %w", err)
	}
	return behind, nil
}
