package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/rules"
)

// matchColumns is the full matches column list in scan order — the ONE
// matches list: GetMatch selects it verbatim, SaveExtracted's UPDATE walks
// it (skipping the lifecycle-owned path/sha256/size and the sidecar-owned
// sample_rate/position_frames columns) so a column added
// here cannot silently drift from the extract write.
var matchColumns = []string{
	"id", "path", "sha256", "size", "map", "patch_version", "tick_rate",
	"duration_ticks", "playback_time_s", "frames", "server_name", "client_name",
	"game_dir", "net_proto", "is_pov", "real_rounds",
	"score_ct", "score_t", "half_ct", "half_t", "side_switches", "winner_team",
	"entity_classes", "end_entity_count", "parser_version", "extracted_at",
	"parse_ms", "warnings_count", "status", "error",
	"sample_rate", "position_frames", "position_encoding", "enc_messages",
}

// matchColumnsSQL is matchColumns joined for SELECT text (built once —
// GetMatch runs per view load).
var matchColumnsSQL = strings.Join(matchColumns, ", ")

// matchOwnedElsewhere are the matchColumns SaveExtracted must NOT rewrite:
// path/sha256/size stay lifecycle-owned (CreateMatchRow wrote them) and
// position_* stay sidecar-owned (SetPositionMeta writes them from the
// sidecar's close meta).
// Every match column that is neither extract-owned nor lifecycle-owned is
// listed here so the ownership split is pinned in one place.
var matchOwnedElsewhere = map[string]bool{
	"id": true, "path": true, "sha256": true, "size": true,
	"sample_rate": true, "position_frames": true, "position_encoding": true,
}

// Event limits: DefaultEventLimit is what GetEvents applies when the caller
// asks for <= 0 rows; MaxEventLimit is the largest limit any caller passes
// (the analytics pass — it is a NAMED CEILING, not an enforced clamp:
// queryEvents still honors an explicit larger limit).
const (
	DefaultEventLimit = 50000
	MaxEventLimit     = 100000
)

// Shared SQL expressions — the per-match K/D and KAST% spellings, kept
// next to each other. Both are RETIRED from production: the career-layer
// twins they were paired with died with the career dual-write removal
// (RebuildCareer writes raw counts only — career K/D and KAST% are
// stored metric rows), so what remains here is the reference-oracle pair
// the metric tests compare against.
//
// Zero-denominator spelling, deliberate against the metric's (do NOT
// unify): the store floors the denominator — `MAX(deaths, 1)` — so a
// player with no deaths reports K/D 0 instead of NULL, because this is a
// typed float with no "missing" state. The display surfaces read stored
// metric rows: the trend, history and report
// read-backs render the metric's generic `ratio()` spelling (a NULL
// denominator is the honest "no rows to divide by", shown as value 0
// with N or as "—"). Same intent, two spellings.
const ()

// matchListSort whitelists ListMatches sort keys (identifiers only — every
// user value is bound as a parameter).
//
// The score sort is split into the winner's and the loser's side of the
// final scoreline (MAX/MIN over score_ct, score_t — exactly the two
// columns the Library shows), one key per axis: winner_score desc = most
// decisive finishes (13-1 above 13-12), loser_score asc = most lopsided
// games (a low loser score is a stomp either way: 13-1 or 1-13), desc =
// razor-close. The old composite "score" key ordered by the scoreline's
// SUM — total rounds, which answers neither axis — and died with the
// single Score column. Both score columns are NOT NULL (schema default
// 0), so neither expression is ever NULL and keysetAfter's NULL arms
// never fire for them.
var matchListSort = map[string]string{
	"extracted_at": "COALESCE(m.extracted_at, m.imported_at)",
	"map":          "m.map",
	"size":         "m.size",
	"winner_score": "MAX(m.score_ct, m.score_t)",
	"loser_score":  "MIN(m.score_ct, m.score_t)",
	"duration":     "m.playback_time_s",
	"rounds":       "m.real_rounds",
	"status":       "m.status",
}

// playersJoin renders the ONE players-join idiom (roster display names by
// (match, SteamID)): pass joinLeft for the name-bearing form, joinInner
// where a row without a roster entry must be dropped (GetScoreboard's
// base rows), and guard=true to skip an empty SteamID —
// the fragment then tests the column for non-empty BEFORE the lookup, so a
// world/absent actor never picks up the single players row a match may
// carry with an empty steam_id. Every LEFT JOIN is guarded (that is the
// point of the guard); the INNER forms stay unguarded because guarding
// them would FILTER rows out instead of nulling a name, which is a
// result-set change, not a naming rule.
//
// Deliberately NOT a bot filter: the join only names rows. Which reads
// exclude bots is HumanOnly's call (below) — event-shaped LEFT JOINs
// (eventRowFrom, roundRowSelect) must keep bot names.
const (
	joinLeft  = "LEFT JOIN"
	joinInner = "JOIN"
)

func playersJoin(kind, alias, matchCol, steamCol string, guard bool) string {
	var b strings.Builder
	b.WriteString(kind)
	b.WriteString(" players ")
	b.WriteString(alias)
	b.WriteString(" ON ")
	b.WriteString(alias)
	b.WriteString(".match_id = ")
	b.WriteString(matchCol)
	if guard {
		b.WriteString(" AND ")
		b.WriteString(steamCol)
		b.WriteString(" <> ''")
	}
	b.WriteString(" AND ")
	b.WriteString(alias)
	b.WriteString(".steam_id = ")
	b.WriteString(steamCol)
	return b.String()
}

// HumanOnly is THE humans-only condition — the ONE place the Go side
// decides "this roster/aggregate row belongs to a human". Bots
// (players.is_bot, written from demoinfocs' Player.IsBot at import —
// extract's synthetic 0xFF-prefixed id, see extract.isBotKey) are
// excluded from EVERY roster/aggregate/selection read: GetScoreboard,
// the ListMatches player facet, the career
// rollup (RebuildCareer) and its list/read (ListPlayers, GetCareer) plus
// GetTrend (the one profile read reachable without GetCareer's guard),
// and — through the exported form — the metrics layer's `player` group
// (internal/metrics/compile.go). Event-shaped reads (round MVP/
// first-blood names, kill-feed attacker/victim cells, chat, kill tags)
// deliberately do NOT use it — they record what happened. GetPlayerRefs
// keeps bots WITH the flag (the replay roster needs them).
//
// Two shapes, ONE rule; the frontend twin is frontend/src/lib/players.js
// (isHuman/listedPlayers):
//
//   - HumanOnly(alias) — a players row is already joined under alias
//     (GetScoreboard's WHERE, the player facet's EXISTS,
//     RebuildCareer's players join);
//   - HumanOnlyBySteamID(steamExpr) — the read is keyed by a
//     steam_id expression with no joined row (player_career). matchExpr
//     scopes the lookup to one match (the players PK prefix — required
//     for per-row use); "" is the library-wide form (no match in scope).
func HumanOnly(alias string) string {
	return alias + ".is_bot = 0"
}

// HumanOnlyBySteamID renders the steam-id-keyed form of HumanOnly: no
// players row for this id is a bot. Bot identities are synthetic
// (extract.isBotKey: 0xFF00000000000000|entityID) and can never collide
// with a human SteamID64, so "a bot in ANY match" is "a bot" — which is
// what lets a library-wide career read (no match_id available) express
// the rule without a guess.
func HumanOnlyBySteamID(steamIDExpr string) string {
	// A bot's key is synthetic in every match, so the key alone decides
	// (is_bot_key, internal/store/botkey.go).
	return "NOT is_bot_key(" + steamIDExpr + ")"
}

// eventRowCols/eventRowFrom select typed timeline columns with player
// display names joined for attacker/victim/assister. The trailing
// e.pos_* columns are NULL for events without a source position; the
// e.apos_* columns carry the attacker's position (kill events).
const eventRowCols = `e.id, e.seq, e.tick, e.round, e.kind,
	e.attacker, COALESCE(ap.name, ''), e.victim, COALESCE(vp.name, ''),
	e.assister, COALESCE(asp.name, ''),
	e.weapon, e.headshot, e.wallbang, e.noscope, e.through_smoke,
	e.attacker_blind, e.attacker_inair, e.assisted_flash, e.distance, e.hitgroup, e.dmg, e.site,
	e.pos_x, e.pos_y, e.pos_z, e.apos_x, e.apos_y, e.apos_z, e.post_match,
	kc.counts_as_kill, kc.team_kill, kc.counts_as_death, kc.is_leaver_self_kill, kc.assist_kind`

// eventsBranch projects the events table into the typed-event source shape.
// Every row is sub 0: the kill, damage, blind and every other stored event.
const eventsBranch = `SELECT id, seq, 0 AS sub, match_id, tick, round, kind, attacker, victim, assister, weapon,
	headshot, wallbang, noscope, through_smoke, attacker_blind, post_match, attacker_inair, assisted_flash,
	distance, hitgroup, dmg, capped_dmg, site, detail_json, raw_json, pos_x, pos_y, pos_z, apos_x, apos_y, apos_z
	FROM events`

// dropsBranch projects death_drops into the same row shape as a weapon_drop
// event (kind 'weapon_drop'). The drop has no row of its own in events: its
// seq is the kill's seq, its sub orders the drops of one death (gun 1, util 2,
// kit 3) after the kill (sub 0), and its id is the negated death_drops rowid,
// so a drop id is always negative and never collides with an events id.
// attacker is the dead player's steam id, weapon the item, pos_* the victim's
// position at the kill. detail_json carries the keys the old weapon_drop
// detail carried (player, cat, source, and mag/reserve for a gun). post_match
// is the kill's flag, read from the kill row it sits beside.
const dropsBranch = `SELECT -d.rowid AS id, d.seq AS seq,
	CASE d.kind WHEN 'gun' THEN 1 WHEN 'util' THEN 2 ELSE 3 END AS sub,
	d.match_id AS match_id, d.tick AS tick, d.round AS round, '` + models.EventWeaponDrop + `' AS kind,
	d.steam_id AS attacker, '' AS victim, '' AS assister, d.item AS weapon,
	0 AS headshot, 0 AS wallbang, 0 AS noscope, 0 AS through_smoke, 0 AS attacker_blind,
	COALESCE((SELECT k.post_match FROM events k WHERE k.match_id = d.match_id AND k.seq = d.seq AND k.kind = '` + models.EventKill + `'), 0) AS post_match,
	0 AS attacker_inair, 0 AS assisted_flash, 0.0 AS distance, '' AS hitgroup, 0 AS dmg, 0 AS capped_dmg, '' AS site,
	CASE WHEN d.kind = 'gun'
		THEN json_object('cat', d.kind, 'player', COALESCE((SELECT p.name FROM players p WHERE p.match_id = d.match_id AND p.steam_id = d.steam_id), ''), 'mag', d.mag, 'reserve', d.reserve, 'source', 'victim')
		ELSE json_object('cat', d.kind, 'player', COALESCE((SELECT p.name FROM players p WHERE p.match_id = d.match_id AND p.steam_id = d.steam_id), ''), 'source', 'victim')
	END AS detail_json,
	'' AS raw_json, d.x AS pos_x, d.y AS pos_y, d.z AS pos_z, NULL AS apos_x, NULL AS apos_y, NULL AS apos_z
	FROM death_drops d`

// eventRowJoins are the name joins and the kill_credit join every typed-event
// read carries. The kill_credit flags belong to the kill row only (sub 0): a
// drop shares its kill's seq and must not inherit the kill's credit.
var eventRowJoins = playersJoin(joinLeft, "ap", "e.match_id", "e.attacker", true) + `
	` + playersJoin(joinLeft, "vp", "e.match_id", "e.victim", true) + `
	` + playersJoin(joinLeft, "asp", "e.match_id", "e.assister", true) + `
	LEFT JOIN kill_credit kc ON kc.match_id = e.match_id AND kc.seq = e.seq AND e.sub = 0
`

// eventRowFrom is the typed-event source: the events rows UNION ALL the
// death-drop rows (dropsBranch), aliased e, so every eventWhere clause
// (match, kinds, player, role, side, team, weapon, distance, headshot, bbox,
// rounds) applies to drops exactly as to events.
var eventRowFrom = ` FROM (` + eventsBranch + ` UNION ALL ` + dropsBranch + `) e
	` + eventRowJoins

// dropRowFrom is the drop-only source, for a negative (drop) id read.
var dropRowFrom = ` FROM (` + dropsBranch + `) e
	` + eventRowJoins

// roundRowSelect joins display names for MVP/first-kill/first-death
// ("" when the SteamID is absent or unknown). The kill count is NULL for a
// match with no kill_credit rows (not analyzed): missing, never a zero.
// Every stored round is counted play (knife/warmup rounds are discarded at ingest), so no
// warmup/pregame columns exist to select.
//
// The duration is the round's own span: from its start to the next
// round's start (a round owns every tick before the next one). The last
// round runs to the demo's last tick (matches.duration_ticks, the same
// ingame-tick base as the rounds) and falls back to its win tick only when
// that tick is not past the round's start. Never from end_tick: that is
// the tick the round was won.
var roundRowSelect = `SELECT r.number, r.winner, r.winner_team, r.reason,
	COALESCE((SELECT CASE WHEN r.start_tick > 0 AND m2.tick_rate > 0
		THEN CAST(MAX(0, COALESCE(
			(SELECT MIN(n.start_tick) FROM rounds n WHERE n.match_id = r.match_id AND n.start_tick > r.start_tick),
			CASE WHEN m2.duration_ticks > r.start_tick THEN m2.duration_ticks END,
			r.end_tick) - r.start_tick) AS REAL) / m2.tick_rate ELSE 0 END
		FROM matches m2 WHERE m2.id = r.match_id), 0), r.bomb_site,
	r.mvp, COALESCE(mp.name, ''), r.mvp_reason, r.equip_ct, r.equip_t,
	CASE WHEN EXISTS (SELECT 1 FROM kill_credit kc0 WHERE kc0.match_id = r.match_id)
		THEN (SELECT COUNT(*) FROM events e JOIN kill_credit kc ON kc.match_id = e.match_id AND kc.seq = e.seq WHERE e.match_id = r.match_id AND e.round = r.number AND kc.counts_as_kill = 1) END,
	r.first_kill_steam, COALESCE(fp.name, ''), r.first_death_steam, COALESCE(dp.name, ''),
	r.start_tick, r.end_tick, r.freeze_end_tick
	FROM rounds r
	` + playersJoin(joinLeft, "mp", "r.match_id", "r.mvp", true) + `
	` + playersJoin(joinLeft, "fp", "r.match_id", "r.first_kill_steam", true) + `
	` + playersJoin(joinLeft, "dp", "r.match_id", "r.first_death_steam", true) + `
	WHERE r.match_id = ?`

// matchSummaryCols/matchSummaryFrom are the library-list projection and its
// teams join — ONE denormalized read model shared by ListMatches
// (search/sort), GetMatchSummary (one row) and GetTeamNames (names only).
const matchSummaryCols = `m.id, m.path, m.map, m.size, m.score_ct, m.score_t, m.winner_team,
	COALESCE(ct.name, ''), COALESCE(t.name, ''), m.real_rounds, m.playback_time_s,
	m.extracted_at, m.status, m.error, m.sha256`

// matchTeamsJoin is the teams join of the matchSummary projection — the ONE
// spelling of the clan-name read (GetMatchSummary, GetTeamNames and the player
// history all join it onto their own FROM; nobody re-types it).
const matchTeamsJoin = `
	LEFT JOIN teams ct ON ct.match_id = m.id AND ct.side = 'ct'
	LEFT JOIN teams t ON t.match_id = m.id AND t.side = 't'`

const matchSummaryFrom = ` FROM matches m` + matchTeamsJoin

// MatchListFilter narrows ListMatches: the library row's structured
// facets, ANDed with each other and with the free-text query. The zero
// value leaves the list unconstrained. Map is a case-insensitive
// substring match on the map name; Player is the "has player X" facet —
// ONE value matches a roster row by exact SteamID (the 17-digit profile
// deep link, #/library?player=) OR by case-insensitive name substring
// (typing a name), so the frontend needs no exact-vs-name mode switch.
// The roster side of the facet is humans-only (HumanOnly): a bot's name
// or id never matches.
//
// Behind selects the RE-RUNNABLE set that is stale relative to the
// analysis rules: some stamped derivation of the match is not current (its
// stamp differs from the live fingerprint, or is missing, as for a match
// never analyzed) — AND status = 'ready' (a queued/parsing/failed match cannot
// be re-run, so it is never "behind" for this purpose; the re-run list's
// status === 'ready' rule). This predicate is THE behind spelling, and it
// lives here — in behindCond below, the arm matchListWhere's Behind facet
// builds from (and the render refusal reads through it) — so the list, the
// page window, the count and a report's refusal can never disagree about
// who is behind.
type MatchListFilter struct {
	Map    string `json:"map"`
	Player string `json:"player"`
	Behind bool   `json:"behind"`
}

// behindCond renders the behind-set arm for a matches-table alias, with its
// bound arguments: an uncorrelated EXISTS per derivation — one lookup per
// query, never per row. Stamp freshness: behind while any stamped derivation
// is not current for the match (a stale stamp, or none at all, and a
// derivation with no published fingerprint fails closed —
// TestBehindFacetUnpublishedFingerprintsFailClosed pins that arm) — AND
// status = 'ready' (a queued/parsing/failed match cannot be re-run, so it is
// never "behind" for this purpose; the re-run list's status === 'ready' rule).
//
// This is THE behind-set spelling: matchListWhere (the one WHERE behind
// ListMatches/ListMatchesPage/CountMatches share) builds its Behind facet
// from it, and ScopeBehind (behind.go, the render refusal) asks the same
// question of a scope's match pool through it, so the library list and a
// report's refusal can never disagree about who is behind.
func behindCond(alias string) (string, []any) {
	return `NOT ` + stampsCurrentSQL(alias+`.id`, stampedDerivations) + `
			AND ` + alias + `.status = ?`, []any{models.StatusReady}
}

// matchListWhere renders the shared ListMatches/ListMatchesPage filter
// clause (the free-text LIKE group ANDed with every structured facet) and
// its bound arguments — the ONE spelling of the library-list conditions,
// so the paged read can never drift from the full read. Returns "" when
// nothing narrows the list.
func matchListWhere(query string, filters []MatchListFilter) (string, []any) {
	// Conditions join with AND, so the free-text OR group needs its own
	// parentheses (AND binds tighter than OR).
	var conds []string
	var args []any
	if q := scrub(query); q != "" {
		like := "%" + q + "%"
		conds = append(conds, `(m.map LIKE ? OR m.path LIKE ? OR ct.name LIKE ? OR t.name LIKE ?)`)
		args = append(args, like, like, like, like)
	}
	for _, f := range filters {
		if m := strings.TrimSpace(scrub(f.Map)); m != "" {
			conds = append(conds, `m.map LIKE ?`)
			args = append(args, "%"+m+"%")
		}
		if p := strings.TrimSpace(scrub(f.Player)); p != "" {
			// Roster membership: exact SteamID OR name substring. The
			// players PK (match_id, steam_id) makes the EXISTS a lookup.
			// HumanOnly keeps a BOT's name out of the facet (a bot is
			// never a "player this match contains").
			conds = append(conds, `EXISTS (SELECT 1 FROM players p
				WHERE p.match_id = m.id AND `+HumanOnly("p")+` AND (p.steam_id = ? OR p.name LIKE ?))`)
			args = append(args, p, "%"+p+"%")
		}
		if f.Behind {
			cond, cargs := behindCond("m")
			conds = append(conds, cond)
			args = append(args, cargs...)
		}
	}
	if len(conds) == 0 {
		return "", nil
	}
	return " WHERE " + strings.Join(conds, " AND "), args
}

// ListMatches returns the library list: matches matching query (a
// case-insensitive LIKE across map, path and both team names; "" matches
// all), narrowed by any filters (each ANDed with the query and with the
// other filters — see MatchListFilter), sorted by a whitelisted sortKey
// (default extracted_at).
//
// The filters ride a variadic tail rather than a fixed parameter: the
// zero filter is "no constraint", and every existing call site (import
// scan, single-row readers' tests) passes none — adding a parameter
// would touch callers across the read surface for no gain. The one
// binding that forwards a filter (LibraryService.ListMatches) always
// passes exactly one.
//
// The list is unbounded by design: its readers (Scanner.importIndex's
// import dedupe, MatchPicker, Settings' recompute list) need the WHOLE
// filtered set. The view-facing "Load more" window is ListMatchesPage.
func (s *Store) ListMatches(query, sortKey string, desc bool, filters ...MatchListFilter) ([]models.MatchSummary, error) {
	order, ok := matchListSort[sortKey]
	if !ok {
		order = matchListSort["extracted_at"]
	}
	dir := "ASC"
	if desc {
		dir = "DESC"
	}
	where, args := matchListWhere(query, filters)
	var b strings.Builder
	b.WriteString(`SELECT ` + matchSummaryCols + matchSummaryFrom)
	b.WriteString(where)
	fmt.Fprintf(&b, " ORDER BY %s %s, m.id DESC", order, dir)

	rows, err := s.db.Query(b.String(), args...)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the matches: %w", err)
	}
	defer rows.Close()
	var out []models.MatchSummary
	for rows.Next() {
		mm, err := scanMatchSummary(rows)
		if err != nil {
			return nil, fmt.Errorf("couldn't load the matches: %w", err)
		}
		out = append(out, mm)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't load the matches: %w", err)
	}
	return out, nil
}

// Library-list window bounds (ListMatchesPage's rows per window).
const (
	// ListMatchesPageSize is the default window (the Library's first
	// window and every "Load more" click fetch one of these).
	ListMatchesPageSize = 200
	// ListMatchesPageMaxRows is the largest window any caller may ask
	// for — the roster IN-list and the row scan stay bounded either way.
	ListMatchesPageMaxRows = 5000
)

// ListMatchesPage returns ONE keyset window of the library list: the
// rows strictly after the cursor row (afterID — 0 starts the first
// window), in ListMatches' exact order for query/sortKey/desc with the
// same filters, limited to limit rows (<= 0 means ListMatchesPageSize,
// clamped to ListMatchesPageMaxRows). HasNext reports whether another
// window exists beyond the returned rows (the query reads limit+1 rows —
// a window of exactly limit rows with no successor reports false).
//
// CURSOR: the caller passes the last row's ID, and the store resolves it
// to that row's STORED (sort value, id). Resolving inside the store keeps
// the DATETIME round trip on one driver path (a time parsed out of
// matches.extracted_at is bound back in the exact format it was written
// in — never a JS string), and a cursor row that vanished between
// windows is an ErrNotFound instead of a silently mis-placed page.
//
// KEYSET PREDICATE — E is the whitelisted sort expression, cid the cursor
// row id; the tie-break `E = ? AND m.id < ?` mirrors the ORDER BY's
// `m.id DESC`, so rows sharing one E (batch imports land on the same
// extracted_at second constantly) are neither skipped nor duplicated
// across windows:
//
//	desc, cursor E non-NULL: (E < ?) OR (E = ? AND m.id < ?) OR (E IS NULL)
//	desc, cursor E NULL:     (E IS NULL AND m.id < ?)
//	asc,  cursor E non-NULL: (E > ?) OR (E = ? AND m.id < ?)
//	asc,  cursor E NULL:     (E IS NOT NULL) OR (E IS NULL AND m.id < ?)
//
// NULL sorts smallest in SQLite (first under ASC, last under DESC): the
// explicit IS NULL / IS NOT NULL arms keep that placement reachable. A
// plain `E < ?` compares NULL to anything as NULL (false), so without
// them a DESC window with a non-NULL cursor would drop every queued match
// (extracted_at IS NULL) forever, and a NULL cursor would match nothing.
//
// ROSTERS: the window also carries the matchup-synthesis rosters for its
// rows whose teams rows recorded no clan name (see models.MatchListPage)
// — the ONE batched read that replaced the view's per-row GetScoreboard
// fetches.
func (s *Store) ListMatchesPage(query, sortKey string, desc bool, afterID int64, limit int, filters ...MatchListFilter) (*models.MatchListPage, error) {
	order, ok := matchListSort[sortKey]
	if !ok {
		order = matchListSort["extracted_at"]
	}
	dir := "ASC"
	if desc {
		dir = "DESC"
	}
	if limit <= 0 {
		limit = ListMatchesPageSize
	}
	if limit > ListMatchesPageMaxRows {
		limit = ListMatchesPageMaxRows
	}
	where, args := matchListWhere(query, filters)
	if afterID > 0 {
		after, a, err := s.keysetAfter(order, dir, afterID)
		if err != nil {
			return nil, err
		}
		if where == "" {
			where = " WHERE " + after
		} else {
			where += " AND (" + after + ")"
		}
		args = append(args, a...)
	}
	// limit+1: the extra row is the "there is more" probe, never returned.
	var b strings.Builder
	b.WriteString(`SELECT ` + matchSummaryCols + matchSummaryFrom)
	b.WriteString(where)
	fmt.Fprintf(&b, " ORDER BY %s %s, m.id DESC LIMIT %d", order, dir, limit+1)

	rows, err := s.db.Query(b.String(), args...)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the matches: %w", err)
	}
	defer rows.Close()
	page := &models.MatchListPage{Rows: []models.MatchSummary{}}
	for rows.Next() {
		mm, err := scanMatchSummary(rows)
		if err != nil {
			return nil, fmt.Errorf("couldn't load the matches: %w", err)
		}
		page.Rows = append(page.Rows, mm)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't load the matches: %w", err)
	}
	if len(page.Rows) > limit {
		page.Rows = page.Rows[:limit]
		page.HasNext = true
	}
	if err := s.pageRosters(page); err != nil {
		return nil, err
	}
	return page, nil
}

// CountMatches counts the rows ListMatches would return for the same
// query and filters — the honest "N matches" behind a facet (the behind
// count the Settings re-run button labels its k/N with). It reuses the
// SAME matchListWhere spelling as the list and the page window, so the
// number shown can never drift from what those return.
func (s *Store) CountMatches(query string, filters ...MatchListFilter) (int, error) {
	where, args := matchListWhere(query, filters)
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*)`+matchSummaryFrom+where, args...).Scan(&n); err != nil {
		return 0, fmt.Errorf("couldn't count the matches: %w", err)
	}
	return n, nil
}

// keysetAfter resolves the cursor row (afterID) to its stored sort value
// and renders the "strictly after" predicate for (order, dir) with its
// bound arguments (see ListMatchesPage's predicate table). E is one of
// matchListSort's whitelisted expressions — identifiers only, never user
// input. ErrNotFound when the cursor row no longer exists.
func (s *Store) keysetAfter(order, dir string, afterID int64) (string, []any, error) {
	var raw any
	err := s.db.QueryRow(
		`SELECT `+order+` FROM matches m WHERE m.id = ?`, afterID,
	).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil, fmt.Errorf("couldn't load the matches: %w", ErrNotFound)
	}
	if err != nil {
		return "", nil, fmt.Errorf("couldn't load the matches: %w", err)
	}
	// TEXT comes back as []byte on some driver paths; bind it back as a
	// string so the comparison stays TEXT-vs-TEXT (a BLOB parameter would
	// never equal a TEXT column, silently breaking the tie-break arm).
	if b, ok := raw.([]byte); ok {
		raw = string(b)
	}
	if raw == nil { // NULL sort value (only extracted_at: a queued match never extracted)
		if dir == "DESC" {
			return "(" + order + " IS NULL AND m.id < ?)", []any{afterID}, nil
		}
		return "(" + order + " IS NOT NULL OR (" + order + " IS NULL AND m.id < ?))", []any{afterID}, nil
	}
	cmp := " > "
	if dir == "DESC" {
		cmp = " < "
	}
	nullArm := ""
	if dir == "DESC" {
		// NULL sorts last under DESC: rows below a non-NULL cursor.
		nullArm = " OR (" + order + " IS NULL)"
	}
	return "(" + order + cmp + "? OR (" + order + " = ? AND m.id < ?)" + nullArm + ")",
		[]any{raw, raw, afterID}, nil
}

// pageRosters fills page.Rosters with the roster rows the Matchup column
// synthesizes `team_<player>` names from — for exactly the window rows
// that recorded no team clan name (both names present → no entry; an
// empty roster → no entry, the cell stays "—"). One call into the shared
// batched read (RostersForMatches).
func (s *Store) pageRosters(page *models.MatchListPage) error {
	var ids []int64
	for _, mm := range page.Rows {
		if mm.CTName == "" || mm.TName == "" {
			ids = append(ids, mm.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	ros, err := s.RostersForMatches(ids)
	if err != nil {
		return err
	}
	page.Rosters = ros
	return nil
}

// RostersForMatches returns match id → the human roster rows a display
// surface synthesizes `team_<player>` team names from, for the given
// matches (ids that carry no player row are absent — the surface keeps its
// "—" placeholder). Humans only (HumanOnly): these rosters feed a display
// listing, so the canonical Go bot filter applies; the frontend runs its
// twin (listedPlayers) on arrival too. ONE chunked IN-list read for the
// whole set — the batched read behind ListMatchesPage's Rosters and the
// heatmap event list's score lines, so a page answers in one call instead
// of one scoreboard fetch per match.
func (s *Store) RostersForMatches(ids []int64) (map[int64][]models.PlayerRef, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	var out map[int64][]models.PlayerRef
	for start := 0; start < len(ids); start += inListChunk {
		part := ids[start:min(start+inListChunk, len(ids))]
		placeholders := strings.TrimSuffix(strings.Repeat("?,", len(part)), ",")
		rows, err := s.db.Query(
			`SELECT p.match_id, p.steam_id, p.name, p.side, p.is_bot
			 FROM players p WHERE p.match_id IN (`+placeholders+`) AND `+HumanOnly("p")+`
			 ORDER BY p.match_id, p.steam_id`, args64(part)...)
		if err != nil {
			return nil, fmt.Errorf("couldn't load the matches: %w", err)
		}
		for rows.Next() {
			var (
				id  int64
				ref models.PlayerRef
			)
			if err := rows.Scan(&id, &ref.SteamID, &ref.Name, &ref.Side, &ref.IsBot); err != nil {
				rows.Close()
				return nil, fmt.Errorf("couldn't load the matches: %w", err)
			}
			if out == nil {
				out = map[int64][]models.PlayerRef{}
			}
			out[id] = append(out[id], ref)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, fmt.Errorf("couldn't load the matches: %w", err)
		}
		rows.Close()
	}
	return out, nil
}

// inListChunk is the ids per IN (...) statement — deliberately well
// under SQLite's bound-parameter ceiling. The one spelling of that
// headroom: pageRosters' roster batch and GetEventDetails' bulk detail
// read share it.
const inListChunk = 400

// args64 boxes int64 ids as bind arguments.
func args64(ids []int64) []any {
	out := make([]any, len(ids))
	for i, id := range ids {
		out[i] = id
	}
	return out
}

// ListMapNames returns the distinct map names present in the library,
// A→Z — the source for the Library map facet's suggestion dropdown. Only
// non-empty names qualify (a row created before extraction, or a demo
// whose map the parser could not read, is never a suggestion), and the
// DISTINCT collapses the per-match rows to one entry each. Names come
// back exactly as stored (no case folding on read — the facet's LIKE is
// the case-insensitive side).
func (s *Store) ListMapNames() ([]string, error) {
	rows, err := s.db.Query(`SELECT DISTINCT map FROM matches
		WHERE TRIM(map) <> '' ORDER BY map`)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the map names: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var m string
		if err := rows.Scan(&m); err != nil {
			return nil, fmt.Errorf("couldn't load the map names: %w", err)
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't load the map names: %w", err)
	}
	return out, nil
}

// GetMatchSummary returns ONE match's library-list row (the ListMatches
// projection, no search/sort) — the single-match read for callers that
// would otherwise list the whole library and filter (ErrNotFound when
// absent).
func (s *Store) GetMatchSummary(id int64) (models.MatchSummary, error) {
	row := s.db.QueryRow(`SELECT `+matchSummaryCols+matchSummaryFrom+` WHERE m.id = ?`, id)
	mm, err := scanMatchSummary(row)
	if errors.Is(err, sql.ErrNoRows) {
		return models.MatchSummary{}, ErrNotFound
	}
	if err != nil {
		return models.MatchSummary{}, fmt.Errorf("couldn't load the match summary: %w", err)
	}
	return mm, nil
}

// GetTeamNames returns a match's two CLAN names exactly as the extract
// recorded them — the raw read under the display names (GetMatch resolves
// clan → `team_<captain>` → "" through teamDisplayName). The score line
// names TEAMS, never sides (sides switch at halftime — see the teams
// join). Both are "" when the extract recorded none. ErrNotFound when the
// match is absent.
func (s *Store) GetTeamNames(id int64) (ctName, tName string, err error) {
	err = s.db.QueryRow(
		`SELECT COALESCE(ct.name, ''), COALESCE(t.name, '')`+matchSummaryFrom+` WHERE m.id = ?`, id,
	).Scan(&ctName, &tName)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", ErrNotFound
	}
	if err != nil {
		return "", "", fmt.Errorf("couldn't load the team names: %w", err)
	}
	return ctName, tName, nil
}

// scanMatchSummary reads the matchSummaryCols projection.
func scanMatchSummary(row interface{ Scan(...any) error }) (models.MatchSummary, error) {
	var (
		mm        models.MatchSummary
		extracted sql.NullTime
	)
	if err := row.Scan(
		&mm.ID, &mm.Path, &mm.Map, &mm.Size, &mm.ScoreCT, &mm.ScoreT, &mm.WinnerTeam, &mm.CTName, &mm.TName,
		&mm.RealRounds, &mm.DurationS, &extracted, &mm.Status, &mm.Error, &mm.SHA256,
	); err != nil {
		return models.MatchSummary{}, err
	}
	mm.ExtractedAt = nullTime(extracted)
	return mm, nil
}

// GetMatch returns one match header row (ErrNotFound when absent).
func (s *Store) GetMatch(id int64) (*models.Match, error) {
	var (
		m         models.Match
		extracted sql.NullTime
		clanCT    string
		clanT     string
		capA      string
		capB      string
	)
	// The teams join is the canonical one (matchTeamsJoin), and the captains
	// join resolves team_captains to its roster names: the header carries the
	// DISPLAY names a score line names TEAMS with — the clan name the extract
	// recorded, else `team_<captain>`, else "" (teamDisplayName; the caller's
	// neutral Team 1/Team 2 — this read never guesses).
	err := s.db.QueryRow(`SELECT `+matchColumnsSQL+`, COALESCE(ct.name, ''), COALESCE(t.name, ''),
		COALESCE(capa.name, ''), COALESCE(capb.name, '')
		FROM matches m`+matchTeamsJoin+captainsJoin+` WHERE m.id = ?`, id).Scan(
		&m.ID, &m.Path, &m.SHA256, &m.Size, &m.Map, &m.PatchVersion, &m.TickRate,
		&m.DurationTicks, &m.PlaybackTimeS, &m.Frames, &m.ServerName, &m.ClientName,
		&m.GameDir, &m.NetProto, &m.IsPOV, &m.RealRounds, &m.ScoreCT,
		&m.ScoreT, &m.HalfCT, &m.HalfT, &m.SideSwitches, &m.WinnerTeam, &m.EntityClasses,
		&m.EndEntityCount, &m.ParserVersion, &extracted, &m.ParseMS, &m.WarningsCount,
		&m.Status, &m.Error, &m.SampleRate, &m.PositionFrames,
		&m.PositionEncoding,
		&m.EncryptedMessages,
		&clanCT, &clanT, &capA, &capB,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("couldn't load the match: %w", err)
	}
	m.CTName = teamDisplayName(clanCT, capA)
	m.TName = teamDisplayName(clanT, capB)
	m.ExtractedAt = nullTime(extracted)
	return &m, nil
}

// scoreboardMetrics are the stored per-match metric values the scoreboard
// cells and its sort read (the builtin fold seeds; raw_* are the rounds
// played and the per-weapon kill counts, which have no builtin twin).
var scoreboardMetrics = []string{"match_kills", "match_deaths", "match_assists", "match_adr", "match_total_damage",
	"match_utility_weapon_damage", "match_raw_rounds_played", "match_kills_by_weapon"}

// GetScoreboard returns one match's roster rows (bots excluded — HumanOnly),
// with the fold cells read from the stored metric values for the match
// (a player with no fresh value leaves that cell nil: JSON null, which the view draws as a dash). The rows are
// sorted by the kills metric (kills DESC by default, ASC when desc is false
// and the key is "match_kills"), then by name.
func (s *Store) GetScoreboard(id int64, sortKey string, desc bool) ([]models.PlayerStatsRow, error) {
	rows, err := s.db.Query(
		`SELECT ps.steam_id, p.name, p.is_bot, p.side, p.final_state_present,
			ps.entry_kills, ps.mvps, ps.score
		FROM player_stats ps
		`+playersJoin(joinInner, "p", "ps.match_id", "ps.steam_id", false)+`
		WHERE ps.match_id = ? AND `+HumanOnly("p")+`
		ORDER BY p.name ASC`,
		id,
	)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the scoreboard: %w", err)
	}
	defer rows.Close()
	var out []models.PlayerStatsRow
	for rows.Next() {
		var r models.PlayerStatsRow
		if err := rows.Scan(
			&r.SteamID, &r.Name, &r.IsBot, &r.Side, &r.FinalStatePresent,
			&r.EntryKills, &r.MVPs, &r.Score,
		); err != nil {
			return nil, fmt.Errorf("couldn't load the scoreboard: %w", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't load the scoreboard: %w", err)
	}

	scalars, weapons, err := s.scoreboardValues(id)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the scoreboard: %w", err)
	}
	for i := range out {
		sid := out[i].SteamID
		v := scalars[sid]
		out[i].Kills = metricIntPtr(v, "match_kills")
		out[i].Deaths = metricIntPtr(v, "match_deaths")
		out[i].Assists = metricIntPtr(v, "match_assists")
		out[i].ADR = metricFloatPtr(v, "match_adr")
		out[i].TotalDamage = metricIntPtr(v, "match_total_damage")
		out[i].UtilityDamage = metricIntPtr(v, "match_utility_weapon_damage")
		out[i].RoundsPlayed = metricIntPtr(v, "match_raw_rounds_played")
		kb := weapons[sid]
		if kb == nil {
			kb = map[string]int{}
		}
		j, err := json.Marshal(kb)
		if err != nil {
			return nil, fmt.Errorf("couldn't load the scoreboard: %w", err)
		}
		out[i].KillsByWeapon = string(j)
	}
	if sortKey != "match_kills" {
		desc = true
	}
	sort.SliceStable(out, func(i, j int) bool {
		// A row with no kills value sorts last whichever way the order runs.
		if out[i].Kills == nil || out[j].Kills == nil {
			return out[i].Kills != nil && out[j].Kills == nil
		}
		if *out[i].Kills == *out[j].Kills {
			return false
		}
		if desc {
			return *out[i].Kills > *out[j].Kills
		}
		return *out[i].Kills < *out[j].Kills
	})
	return out, nil
}

// metricIntPtr is a stored integer metric value of one subject, nil when the metric has no fresh value.
func metricIntPtr(v map[string]float64, name string) *int {
	x, ok := v[name]
	if !ok {
		return nil
	}
	n := int(x)
	return &n
}

// metricFloatPtr is a stored real metric value of one subject, nil when the metric has no fresh value.
func metricFloatPtr(v map[string]float64, name string) *float64 {
	x, ok := v[name]
	if !ok {
		return nil
	}
	return &x
}

// scoreboardValues reads one match's stored scoreboard metric values: the
// scalar cells per subject and the per-weapon kill counts (raw_kills_by_weapon
// rows, one per weapon). Metrics with no catalog row or no fresh value are
// absent from the maps.
func (s *Store) scoreboardValues(matchID int64) (map[string]map[string]float64, map[string]map[string]int, error) {
	names := make(map[int64]string, len(scoreboardMetrics))
	ids := make([]int64, 0, len(scoreboardMetrics))
	for _, name := range scoreboardMetrics {
		m, err := s.GetMetricByName(name)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, nil, err
		}
		names[m.ID] = name
		ids = append(ids, m.ID)
	}
	scalars := map[string]map[string]float64{}
	weapons := map[string]map[string]int{}
	if len(ids) == 0 {
		return scalars, weapons, nil
	}
	vals, err := s.GetMetricValuesForMatch(matchID, ids)
	if err != nil {
		return nil, nil, err
	}
	for _, mv := range vals {
		name := names[mv.MetricID]
		if mv.Value == nil {
			continue
		}
		if name == "match_kills_by_weapon" {
			w := weapons[mv.SubjectKey]
			if w == nil {
				w = map[string]int{}
				weapons[mv.SubjectKey] = w
			}
			w[mv.Dim] = int(*mv.Value)
			continue
		}
		m := scalars[mv.SubjectKey]
		if m == nil {
			m = map[string]float64{}
			scalars[mv.SubjectKey] = m
		}
		m[name] = *mv.Value
	}
	return scalars, weapons, nil
}

// GetRounds returns a match's rounds by number ASC.
func (s *Store) GetRounds(id int64) ([]models.RoundRow, error) {
	rows, err := s.db.Query(roundRowSelect+` ORDER BY r.number ASC`, id)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the rounds: %w", err)
	}
	defer rows.Close()
	var out []models.RoundRow
	for rows.Next() {
		rr, err := scanRoundRow(rows)
		if err != nil {
			return nil, fmt.Errorf("couldn't load the rounds: %w", err)
		}
		out = append(out, rr)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't load the rounds: %w", err)
	}
	return out, nil
}

func scanRoundRow(row interface{ Scan(...any) error }) (models.RoundRow, error) {
	var rr models.RoundRow
	err := row.Scan(
		&rr.Number, &rr.Winner, &rr.WinnerTeam, &rr.Reason, &rr.DurationS, &rr.BombSite,
		&rr.MVP, &rr.MVPName, &rr.MVPReason, &rr.EquipCT, &rr.EquipT, &rr.Kills,
		&rr.FirstKillSteam, &rr.FirstKillName, &rr.FirstDeathSteam, &rr.FirstDeathName,
		&rr.StartTick, &rr.EndTick, &rr.FreezeEndTick,
	)
	return rr, err
}

// whereClause accumulates the optional AND'ed filters of a read whose base
// WHERE clause is fixed (match-scoped): add each fragment with its bound
// values, render with sql() ("" when nothing was added), bind bound() in
// order after the base parameters. This is the ONE optional-filter idiom:
// no bound empty-string parameter is ORed with the real filter (dead
// weight whenever the filter is off) and the placeholder count never
// depends on the filter state.
type whereClause struct {
	parts []string
	args  []any
}

// add appends one AND'ed fragment and its arguments.
func (w *whereClause) add(clause string, args ...any) {
	w.parts = append(w.parts, clause)
	w.args = append(w.args, args...)
}

// sql renders the fragments as ` AND a AND b` (empty string when no filter
// was added — the base WHERE then stands alone).
func (w *whereClause) sql() string {
	if len(w.parts) == 0 {
		return ""
	}
	return " AND " + strings.Join(w.parts, " AND ")
}

// bound returns the filter arguments in clause order.
func (w *whereClause) bound() []any { return w.args }

// kindsToAny lifts a []string to []any for whereClause arg binding.
func kindsToAny(kinds []string) []any {
	out := make([]any, len(kinds))
	for i, k := range kinds {
		out[i] = k
	}
	return out
}

// heatmapScopedGrenades — the grenade projectile rows the heatmap's
// party rule covers (the two the rasterizers query — grenade_throw /
// grenade — plus the bounce/rest siblings of the same throw: same
// thrower, same side — a mixed sided/unsided flight would be
// incoherent).
var heatmapScopedGrenades = []string{
	models.EventGrenade, models.EventGrenadeThrow,
	models.EventGrenadeBounce, models.EventGrenadeLand,
}

// heatmapScopedKinds — every event kind the Side/Team keys constrain:
// kill (the kills AND deaths heatmaps both query EventKill — the
// endpoint comes from the enabled view's KillRole), damage, and the
// grenade projectile rows. Every OTHER kind has no heatmap population:
// the side/team setting is never guessed onto one (this also keeps
// playerless kinds like round_start visible under a side filter).
var heatmapScopedKinds = append([]string{models.EventKill, models.EventDamage}, heatmapScopedGrenades...)

// endpointScopeClause renders ONE Side/Team clause — the per-kind
// endpoint scoping over heatmapScopedKinds, AND'ed into the WHERE by the
// caller:
//
//	(kind = kill       → the KillRole endpoint: kills-only → attacker,
//	                      deaths-only → victim, both/neither → either)
//	OR (kind = damage  → victim)               (the damage heatmap's party)
//	OR (kind IN grenades → the thrower)        (the throw heatmaps' party)
//	OR (kind NOT IN <covered>)                 (no heatmap population:
//	                                            unconstrained)
//
// `endpoint` renders the per-role test with its own arguments: Side
// builds the round_player_sides EXISTS (the endpoint's side AT e.round);
// Team builds the rules.StartSide CASE over the already-joined final
// side (ap/vp.side — eventRowFrom's players joins). killRole selects the
// kill row's endpoint — the same derivation the SteamID clause uses
// (killRoleFor). The caller validates its literal first: an invalid
// side/team never reaches here (no clause — the KillRole discipline).
func endpointScopeClause(endpoint func(role string) (string, []any), killRole string) (string, []any) {
	att, attArgs := endpoint("attacker")
	vic, vicArgs := endpoint("victim")
	kill, killArgs := att, attArgs
	if role := scrub(killRole); role == "victim" {
		kill, killArgs = vic, vicArgs
	} else if role != "attacker" { // "any"/""/unknown → either endpoint
		kill = "(" + att + " OR " + vic + ")"
		killArgs = append(append([]any{}, attArgs...), vicArgs...)
	}
	ph := func(list []string) string {
		return strings.TrimSuffix(strings.Repeat("?,", len(list)), ",")
	}
	clause := "(" +
		"(e.kind = ? AND " + kill + ")" +
		" OR (e.kind = ? AND " + vic + ")" +
		" OR (e.kind IN (" + ph(heatmapScopedGrenades) + ") AND " + att + ")" +
		" OR (e.kind NOT IN (" + ph(heatmapScopedKinds) + ")))"
	args := make([]any, 0, 2+len(killArgs)+len(vicArgs)+len(attArgs)+
		len(heatmapScopedGrenades)+len(heatmapScopedKinds))
	args = append(args, models.EventKill)
	args = append(args, killArgs...)
	args = append(args, models.EventDamage)
	args = append(args, vicArgs...)
	args = append(args, kindsToAny(heatmapScopedGrenades)...)
	args = append(args, attArgs...)
	args = append(args, kindsToAny(heatmapScopedKinds)...)
	return clause, args
}

// GetEvents returns typed timeline rows for a filter, ordered by seq.
// The round bounds are a PARTIAL inclusive range (RoundFrom/RoundTo, 0 =
// open on that side — round 0 never exists, so 0 is the "unset"
// sentinel): both unset selects every round of the match (the read the
// Replay landmark feed, heatmaps and analytics pass make); Kind ""/Kinds
// nil all kinds; SteamID matches attacker or victim. Limit <= 0 means
// the hard cap of DefaultEventLimit. Round detail needs EXACT matching
// for its round instead (the range cannot express round 0 — 0 is the
// open sentinel) — see queryEvents' exactRound.
func (s *Store) GetEvents(f models.EventFilter) ([]models.EventRow, error) {
	return s.queryEvents(f, nil)
}

// playerScope is the player restriction of an event filter. restricted
// false = no player clause. restricted with an empty ids = nobody.
// SteamIDs (non-nil) is the list form; SteamID the single selector; when
// both are set they AND (the intersection), the heatmap raster's rule
// (analytics admitsPlayer). Blank and NUL-bearing ids are dropped.
func playerScope(f models.EventFilter) (ids []string, restricted bool) {
	single := scrub(f.SteamID)
	if f.SteamIDs != nil {
		restricted = true
		for _, id := range f.SteamIDs {
			if id = scrub(id); id != "" {
				ids = append(ids, id)
			}
		}
	}
	if single == "" {
		return ids, restricted
	}
	if !restricted {
		return []string{single}, true
	}
	var both []string
	if slices.Contains(ids, single) {
		both = []string{single}
	}
	return both, true
}

// inList renders a `?,?,…` placeholder list and its args for an IN clause.
func inList(ids []string) (string, []any) {
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	return strings.TrimSuffix(strings.Repeat("?,", len(ids)), ","), args
}

// eventWhere builds THE one typed-event filter → whereClause: every
// optional filter ANDs into the shared builder (no bound empty-string
// parameter, no placeholder-count drift). BOTH typed-event reads share
// it — queryEvents (the rows the feed lists) and GetEventKeys (the
// scrubber-marker answer) — so "what matches" can never drift between
// the list and the markers: ONE matcher, one clause set (round range,
// kinds, player, kill-role, side, team, weapon, distance, headshot,
// bbox). It carries no LIMIT/OFFSET: paging belongs to the caller.
//
// exactRound, when non-nil, replaces the round range with `e.round = ?`
// for THAT number — the round-detail read must match its round exactly
// (an unknown round is simply not found; 0 never matches). nil = the
// documented EventFilter contract: an INCLUSIVE, PARTIAL range where each
// bound adds its own clause only when non-zero, so a negative bound
// filters exactly like a positive one (negative numbers are ordinary
// bounds of the open range — a range flag, not a warmup concept) and 0 on
// a side means "no bound on that side".
func (s *Store) eventWhere(f models.EventFilter, exactRound *int) (whereClause, error) {
	var w whereClause
	if exactRound != nil {
		w.add("e.round = ?", *exactRound)
	} else {
		if f.RoundFrom != 0 {
			w.add("e.round >= ?", f.RoundFrom)
		}
		if f.RoundTo != 0 {
			w.add("e.round <= ?", f.RoundTo)
		}
	}
	if k := scrub(f.Kind); k != "" && len(f.Kinds) == 0 {
		w.add("e.kind = ?", k)
	}
	// Multi-kind form (the Replay landmark feed's category sets): an IN
	// filter that takes precedence over the single Kind clause above.
	if kinds := f.Kinds; len(kinds) > 0 {
		placeholders := strings.TrimSuffix(strings.Repeat("?,", len(kinds)), ",")
		w.add("e.kind IN ("+placeholders+")", kindsToAny(kinds)...)
	}
	if ids, restricted := playerScope(f); restricted {
		if len(ids) == 0 {
			w.add("1 = 0")
		} else {
			in, args := inList(ids)
			w.add("(e.attacker IN ("+in+") OR e.victim IN ("+in+"))", append(append([]any{}, args...), args...)...)
		}
	}
	// Kill-role clause (EventFilter.KillRole — the FE's killRoleFor(cats)
	// derivation over the CATEGORY ids): Kills-only means "X's kills"
	// (attacker), Deaths-only means "X's deaths" (victim). Scoped to
	// kind='kill' rows ONLY — every other kind keeps the either-endpoint
	// "involved in" semantics of the SteamID clause above (damage/blinds:
	// attacker OR victim) — and the sid guard means a role with NO player
	// selected never fires (no-op). "any"/"" (both or neither category
	// enabled) adds no clause: today's behavior. Structurally separate
	// from the round-range block above and the bbox either-endpoint
	// predicate below — the Side/Team clauses (the heatmap mirror) land
	// between this block and the bbox. The kind literal rides a
	// placeholder (models.EventKill), so the clause can never drift from
	// the stored spelling.
	if ids, _ := playerScope(f); len(ids) > 0 {
		in, args := inList(ids)
		switch scrub(f.KillRole) {
		case "attacker":
			w.add("(e.kind != ? OR e.attacker IN ("+in+"))", append([]any{models.EventKill}, args...)...)
		case "victim":
			w.add("(e.kind != ? OR e.victim IN ("+in+"))", append([]any{models.EventKill}, args...)...)
		}
	}
	// Side/Team clauses (EventFilter.Side / EventFilter.Team — the FE's
	// side-at-round / start-side keys): THE mirror of the heatmap's Team
	// selector (analyticservice.heatmapEvents side-checks `party`, the
	// endpoint ITS player filter uses, at the EVENT'S ROUND through
	// round_player_sides) — the owner's rule is that a feed carrying
	// these settings reflects the settings the heatmap was generated
	// from. Both keys are independent AND'ed clauses over the SAME
	// endpoint map (endpointScopeClause): kill → the KillRole endpoint
	// (kills-only → the kills heatmap's attacker, deaths-only → the
	// deaths heatmap's victim, both/neither → either endpoint — no
	// single heatmap view), damage → victim, the grenade projectile
	// rows → the thrower, every other kind UNCONSTRAINED (no heatmap
	// population exists to reflect — the setting is never guessed onto
	// one, which also keeps playerless kinds like round_start visible
	// under a side filter).
	//   Side = the endpoint's side AT e.round: the exact freeze-end
	//     sample (round_player_sides — no sample → no match, mirroring
	//     the heatmap's sideAt "" ≠ "ct"; no parity is ever guessed).
	//   Team = the endpoint's START side (identity): ap/vp.side — the
	//     players joins eventRowFrom already carries — mapped through
	//     rules.StartSide over EACH ROW's match side-switch count (the matches
	//     row of e.match_id, so a multi-match query never shares one count). The heatmap has NO identity
	//     notion (its selector is side-at-round), so Team mirrors Side's
	//     endpoints with the start-side value; the parity lives in
	//     internal/rules, never re-expressed in SQL.
	// Both literals validate FIRST (only the exact "ct"/"t" spellings —
	// anything else adds no clause, the KillRole discipline: never a
	// guessed filter). Structurally separate from the round-range block
	// above, the kill-role clause and the bbox predicate below — the
	// blocks compose (side+team+player+role).
	if sv := scrub(f.Side); sv == "ct" || sv == "t" {
		endpoint := func(role string) (string, []any) {
			col := "attacker"
			if role == "victim" {
				col = "victim"
			}
			// The endpoint's side at THIS event's round — the correlated
			// lookup mirrors the heatmap's exact[round][steam] read.
			return "EXISTS (SELECT 1 FROM round_player_sides rps" +
				" WHERE rps.match_id = e.match_id AND rps.round = e.round" +
				" AND rps.steam_id = e." + col + " AND rps.side = ?)", []any{sv}
		}
		clause, args := endpointScopeClause(endpoint, f.KillRole)
		w.add(clause, args...)
	}
	if tv := scrub(f.Team); tv == "ct" || tv == "t" {
		// The endpoint's team identity at THIS event's match: the final side
		// that starts the match as tv, per the match's own side-switch count.
		// rules.StartSide owns the parity, so each distinct count stored in
		// the matches table goes through it once here, and the row reads its
		// match's count (e.match_id) — never one match's count for every
		// match a multi-match query carries.
		counts, err := s.distinctSideSwitches()
		if err != nil {
			return w, err
		}
		var sw strings.Builder
		var swArgs []any
		if len(counts) == 0 {
			sw.WriteString("NULL")
		} else {
			sw.WriteString("CASE (SELECT m.side_switches FROM matches m WHERE m.id = e.match_id)")
			for _, n := range counts {
				sw.WriteString(" WHEN ? THEN ?")
				swArgs = append(swArgs, n, finalSideForTeam(tv, n))
			}
			sw.WriteString(" END")
		}
		endpoint := func(role string) (string, []any) {
			alias := "ap"
			if role == "victim" {
				alias = "vp"
			}
			return "((" + sw.String() + ") = " + alias + ".side)", swArgs
		}
		clause, args := endpointScopeClause(endpoint, f.KillRole)
		w.add(clause, args...)
	}
	// M3 advanced filters: every clause is an AND'ed bound
	// parameter; zero/""/nil means unconstrained. The distance bounds are
	// a partial range (either side may be open).
	if ww := scrub(f.Weapon); ww != "" {
		w.add("e.weapon = ?", ww)
	}
	if f.DistanceMin > 0 {
		w.add("e.distance >= ?", f.DistanceMin)
	}
	if f.DistanceMax > 0 {
		w.add("e.distance <= ?", f.DistanceMax)
	}
	if f.HeadshotOnly {
		w.add("e.headshot = 1")
	}
	if bb := f.BBox; bb != nil {
		// EITHER endpoint inside the rect = "events touching this region",
		// parenthesized as a whole so it ANDs with the clauses above.
		// e.pos_* is the victim/hit position while e.apos_* is the
		// attacker's (schema.sql events DDL) — and the kills heatmap
		// RASTERIZES THE ATTACKER POSITION (AnalyticsService.GetHeatmap:
		// `kind == "kills"` plots AttackerPosX/Y), so a region click
		// surrounds the KILLER: victim-only matching caught only
		// point-blank kills, where the victim still stood inside the
		// killer's ~40u cell. Damage/grenade rows keep their old
		// behavior through the pos_* half (their apos_* is NULL — SQL
		// three-valued logic: NULL OR TRUE = TRUE, NULL OR FALSE = NULL,
		// both NULL = no match), which the bbox tests pin per case.
		w.add(
			"((e.pos_x BETWEEN ? AND ? AND e.pos_y BETWEEN ? AND ?) OR (e.apos_x BETWEEN ? AND ? AND e.apos_y BETWEEN ? AND ?))",
			bb.MinX, bb.MaxX, bb.MinY, bb.MaxY,
			bb.MinX, bb.MaxX, bb.MinY, bb.MaxY,
		)
	}
	return w, nil
}

// queryEvents is the ROWS read (the feed's typed fetch, the round-detail
// read, the once-per-match world/draw fetch): the shared eventWhere
// clause set plus the row projection, paged by f.Offset/f.Limit (Limit
// <= 0 → the DefaultEventLimit hard cap).
func (s *Store) queryEvents(f models.EventFilter, exactRound *int) ([]models.EventRow, error) {
	w, err := s.eventWhere(f, exactRound)
	if err != nil {
		return nil, err
	}
	limit := f.Limit
	if limit <= 0 {
		limit = DefaultEventLimit
	}
	q := `SELECT ` + eventRowCols + eventRowFrom + ` WHERE e.match_id = ?` + w.sql() + ` ORDER BY e.seq, e.sub LIMIT ?`
	args := make([]any, 0, 1+len(w.args)+2)
	args = append(args, f.MatchID)
	args = append(args, w.bound()...)
	args = append(args, limit)
	if f.Offset > 0 {
		q += ` OFFSET ?`
		args = append(args, f.Offset)
	}

	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the events: %w", err)
	}
	defer rows.Close()
	var out []models.EventRow
	for rows.Next() {
		er, err := scanEventRow(rows)
		if err != nil {
			return nil, fmt.Errorf("couldn't load the events: %w", err)
		}
		out = append(out, er)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't load the events: %w", err)
	}
	return out, nil
}

// careerMatchChunk bounds the match-id list of one IN query in
// ForEachEventsForMatches, so a wide scope never builds an unbounded
// placeholder list (SQLite's bound-parameter ceiling).
const careerMatchChunk = 500

// MatchEventRow is one typed event row tagged with the match it came from
// (EventRow carries no match id; a multi-match read needs it to resolve
// per-match round sides).
type MatchEventRow struct {
	MatchID int64
	Row     models.EventRow
}

// ForEachEventsForMatches visits the typed event rows of several matches under
// one filter — the heatmaps' read (career, map and match). f.MatchID is
// ignored; every other EventFilter clause applies exactly as in GetEvents
// (eventWhere, the one matcher). The ids are read in chunks of
// careerMatchChunk and visit gets one chunk's rows per call, in match-id
// order. There is no row cap: the batch is the bounded unit of memory and the
// caller accumulates across batches. Ordering is per batch by seq; callers
// that need one order sort. A visit error stops the walk and is returned.
func (s *Store) ForEachEventsForMatches(f models.EventFilter, matchIDs []int64, visit func([]MatchEventRow) error) error {
	for start := 0; start < len(matchIDs); start += careerMatchChunk {
		end := min(start+careerMatchChunk, len(matchIDs))
		rows, err := s.queryEventsForMatches(f, matchIDs[start:end], math.MaxInt64)
		if err != nil {
			return err
		}
		if err := visit(rows); err != nil {
			return err
		}
	}
	return nil
}

// matchIDPrefixScan reads the leading e.match_id column of a
// queryEventsForMatches row into mid and hands the remaining columns to
// scanEventRow, so the row projection stays the one scanEventRow owns.
type matchIDPrefixScan struct {
	rows interface{ Scan(...any) error }
	mid  *int64
}

func (m matchIDPrefixScan) Scan(dest ...any) error {
	return m.rows.Scan(append([]any{m.mid}, dest...)...)
}

// queryEventsForMatches is one chunk of ForEachEventsForMatches: the shared
// eventWhere clause set with e.match_id IN (...) and a row cap.
func (s *Store) queryEventsForMatches(f models.EventFilter, matchIDs []int64, limit int) ([]MatchEventRow, error) {
	if len(matchIDs) == 0 {
		return nil, nil
	}
	w, err := s.eventWhere(f, nil)
	if err != nil {
		return nil, err
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(matchIDs)), ",")
	q := `SELECT e.match_id, ` + eventRowCols + eventRowFrom +
		` WHERE e.match_id IN (` + placeholders + `)` + w.sql() + ` ORDER BY e.seq, e.sub LIMIT ?`
	args := make([]any, 0, len(matchIDs)+len(w.args)+1)
	for _, id := range matchIDs {
		args = append(args, id)
	}
	args = append(args, w.bound()...)
	args = append(args, limit)

	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the events: %w", err)
	}
	defer rows.Close()
	var out []MatchEventRow
	for rows.Next() {
		var mid int64
		er, err := scanEventRow(matchIDPrefixScan{rows: rows, mid: &mid})
		if err != nil {
			return nil, fmt.Errorf("couldn't load the events: %w", err)
		}
		out = append(out, MatchEventRow{MatchID: mid, Row: er})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't load the events: %w", err)
	}
	return out, nil
}

// GetEventKeys returns the IDENTITY/TICK/KIND of EVERY event matching
// the filter — the scrubber-marker answer (the replay asks "which world
// rows does the LIST contain?" per filter change). It shares eventWhere
// with GetEvents, so side/team/killRole/bbox/weapon/distance/headshot/
// rounds/player/kinds apply EXACTLY as they do to the list — ONE
// matcher, never a JS re-implementation of the SQL. NO paging at all
// (f.Limit/f.Offset are deliberately ignored): the marker set is the
// whole answer, not a page of it, and the row cap that truncates the
// list must never truncate the markers. Ordered by seq like the list, so
// the two stay comparable row-for-row. A match with no rows — or an
// unknown match — returns an empty slice, never an error.
func (s *Store) GetEventKeys(f models.EventFilter) ([]models.EventKey, error) {
	w, err := s.eventWhere(f, nil)
	if err != nil {
		return nil, err
	}
	q := `SELECT e.id, e.tick, e.kind` + eventRowFrom +
		` WHERE e.match_id = ?` + w.sql() + ` ORDER BY e.seq, e.sub`
	args := make([]any, 0, 1+len(w.args))
	args = append(args, f.MatchID)
	args = append(args, w.bound()...)
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the event keys: %w", err)
	}
	defer rows.Close()
	out := make([]models.EventKey, 0, 64)
	for rows.Next() {
		var k models.EventKey
		if err := rows.Scan(&k.ID, &k.Tick, &k.Kind); err != nil {
			return nil, fmt.Errorf("couldn't load the event keys: %w", err)
		}
		out = append(out, k)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't load the event keys: %w", err)
	}
	return out, nil
}

// GetEvent returns one event with its JSON payloads (ErrNotFound when
// absent).
func (s *Store) GetEvent(id int64) (*models.EventDetail, error) {
	from := eventRowFrom
	if id < 0 {
		from = dropRowFrom
	}
	det, err := scanEventDetail(s.db.QueryRow(
		`SELECT `+eventRowCols+`, `+throwDetailMerged+`, e.raw_json`+from+throwFactsJoin+` WHERE e.id = ?`, id,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("couldn't load the event: %w", err)
	}
	return &det, nil
}

// scanEventDetail scans one `eventRowCols, e.detail_json, e.raw_json`
// row — THE payload-row scan shared by GetEvent and GetEventDetails, so
// a bulk row can never drift from the single read. eventRowCols stays
// payload-free (the typed-columns boundary); the two payload columns are
// appended exactly where GetEvent has always selected them.
func scanEventDetail(row interface{ Scan(...any) error }) (models.EventDetail, error) {
	var d models.EventDetail
	err := row.Scan(
		&d.ID, &d.Seq, &d.Tick, &d.Round, &d.Kind, &d.Attacker, &d.AttackerName,
		&d.Victim, &d.VictimName, &d.Assister, &d.AssisterName, &d.Weapon, &d.Headshot,
		&d.Wallbang, &d.Noscope, &d.ThroughSmoke, &d.AttackerBlind, &d.AttackerInAir, &d.AssistedFlash,
		&d.Distance, &d.Hitgroup, &d.Dmg, &d.Site, &d.PosX, &d.PosY, &d.PosZ,
		&d.AttackerPosX, &d.AttackerPosY, &d.AttackerPosZ, &d.PostMatch,
		&d.CountsAsKill, &d.TeamKill, &d.CountsAsDeath, &d.IsLeaverSelfKill, &d.AssistKind,
		&d.DetailJSON, &d.RawJSON,
	)
	return d, err
}

// GetEventDetails returns the events for the given ids with their JSON
// payloads — the BULK twin of GetEvent (the replay's grenade-entity
// hydration used to read one detail per row; this is the N+1 fix). It:
//
//   - PRESERVES INPUT ORDER: the ids are walked in the order given, so a
//     caller that shuffled them gets its shuffle back (a repeated id
//     yields a repeated row);
//   - SKIPS unknown ids — never a fabricated row (the single read would
//     answer ErrNotFound for the same id);
//   - answers an EMPTY input with an empty result and NO query;
//   - returns rows through the SAME projection as the single read
//     (eventRowCols + the two payload columns through the playersJoin
//     name joins, one scan — scanEventDetail), so bulk == single by
//     construction.
//
// The ids go in chunked IN (...) lists (inListChunk) like every other
// batched read here, so the bound-parameter count stays under SQLite's
// ceiling whatever the caller passes. Ordering across chunks is restored
// by the final input-order walk, not by SQL.
func (s *Store) GetEventDetails(ids []int64) ([]models.EventDetail, error) {
	if len(ids) == 0 {
		return []models.EventDetail{}, nil
	}
	byID := make(map[int64]models.EventDetail, len(ids))
	// A negative id is a death drop (dropsBranch); the rest are events rows.
	// The two sources are read apart so each id hits its own table.
	var eventIDs, dropIDs []int64
	for _, id := range ids {
		if id < 0 {
			dropIDs = append(dropIDs, id)
		} else {
			eventIDs = append(eventIDs, id)
		}
	}
	for _, group := range []struct {
		ids  []int64
		from string
	}{{eventIDs, eventRowFrom}, {dropIDs, dropRowFrom}} {
		for start := 0; start < len(group.ids); start += inListChunk {
			part := group.ids[start:min(start+inListChunk, len(group.ids))]
			placeholders := strings.TrimSuffix(strings.Repeat("?,", len(part)), ",")
			rows, err := s.db.Query(
				`SELECT `+eventRowCols+`, `+throwDetailMerged+`, e.raw_json`+group.from+throwFactsJoin+
					` WHERE e.id IN (`+placeholders+`)`, args64(part)...)
			if err != nil {
				return nil, fmt.Errorf("couldn't load the event details: %w", err)
			}
			for rows.Next() {
				det, err := scanEventDetail(rows)
				if err != nil {
					rows.Close()
					return nil, fmt.Errorf("couldn't load the event details: %w", err)
				}
				byID[det.ID] = det
			}
			if err := rows.Err(); err != nil {
				rows.Close()
				return nil, fmt.Errorf("couldn't load the event details: %w", err)
			}
			rows.Close()
		}
	}
	out := make([]models.EventDetail, 0, len(ids))
	for _, id := range ids {
		if det, ok := byID[id]; ok {
			out = append(out, det)
		}
	}
	return out, nil
}

// GetBlindFlashDetails returns detail_json for every blind event of a
// match, keyed by events.seq (UNIQUE (match_id, seq) — one entry per
// blind row). This is the one payload read outside GetEvent:
// analytics.Compute needs the extractor's flashDurationMs to fill
// utility_events.flash_ms, and widening eventRowCols would drag
// detail_json into every timeline read (the typed-columns boundary —
// models.EventRow — stays payload-free).
func (s *Store) GetBlindFlashDetails(matchID int64) (map[int]string, error) {
	rows, err := s.db.Query(
		`SELECT seq, detail_json FROM events WHERE match_id = ? AND kind = ?`,
		matchID, models.EventBlind,
	)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the blind details: %w", err)
	}
	defer rows.Close()
	out := map[int]string{}
	for rows.Next() {
		var seq int
		var det string
		if err := rows.Scan(&seq, &det); err != nil {
			return nil, fmt.Errorf("couldn't load the blind details: %w", err)
		}
		out[seq] = det
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't load the blind details: %w", err)
	}
	return out, nil
}

// GetBlindFlashDurations returns the extractor's flashDurationMs for
// every blind event of a match, keyed by events.seq (UNIQUE (match_id,
// seq) — one entry per blind row). The SAME narrow payload side channel
// as GetBlindFlashDetails — models.EventRow stays payload-free and
// eventRowCols is not widened — but it pulls only the one integer the
// replay's flash-white overlay needs instead of the whole detail_json.
// json_valid guards malformed payloads (json_extract would error — the
// guard the nearDist reads in analytics.go use); a blind row without the
// field, or a non-number value, is nil: no duration was recorded (the
// caller decides; MatchService.GetBlindDurations drops those rows).
func (s *Store) GetBlindFlashDurations(matchID int64) (map[int]*int, error) {
	rows, err := s.db.Query(
		`SELECT seq,
		   CASE WHEN json_valid(detail_json) AND json_type(detail_json, '$.flashDurationMs') IN ('integer', 'real')
		        THEN CAST(json_extract(detail_json, '$.flashDurationMs') AS INTEGER)
		        ELSE NULL END
		  FROM events
		  WHERE match_id = ? AND kind = ?
		  ORDER BY seq`,
		matchID, models.EventBlind,
	)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the blind durations: %w", err)
	}
	defer rows.Close()
	out := map[int]*int{}
	for rows.Next() {
		var seq int
		var ms sql.NullInt64
		if err := rows.Scan(&seq, &ms); err != nil {
			return nil, fmt.Errorf("couldn't load the blind durations: %w", err)
		}
		if ms.Valid {
			n := int(ms.Int64)
			out[seq] = &n
		} else {
			out[seq] = nil
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't load the blind durations: %w", err)
	}
	return out, nil
}

// GetDeathPositions returns every death_positions row of a match in
// (round, tick, steam_id) order: the victim (alive false) and each living
// participant at every counted death tick. NULL coordinates come back as
// nil. analytics.Compute reads these for the trade-opportunity counts.
func (s *Store) GetDeathPositions(matchID int64) ([]models.DeathPosition, error) {
	rows, err := s.db.Query(
		`SELECT round, tick, steam_id, x, y, z, alive FROM death_positions
		 WHERE match_id = ? ORDER BY round, tick, steam_id`, matchID,
	)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the death positions: %w", err)
	}
	defer rows.Close()
	var out []models.DeathPosition
	for rows.Next() {
		var d models.DeathPosition
		var alive int
		if err := rows.Scan(&d.Round, &d.Tick, &d.SteamID, &d.X, &d.Y, &d.Z, &alive); err != nil {
			return nil, fmt.Errorf("couldn't load the death positions: %w", err)
		}
		d.Alive = alive != 0
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't load the death positions: %w", err)
	}
	return out, nil
}

// GetChat returns a match's chat lines ordered by tick, id. Round < 0
// selects all rounds (same sentinel as GetEvents — the landmark feed's
// match-wide chat read passes -1); round detail reads exact rounds
// instead, see queryChat. player "" = every sender, otherwise an exact
// steam_id match (the landmark feed's player scope).
func (s *Store) GetChat(matchID int64, round int, player string) ([]models.ChatRow, error) {
	return s.queryChat(matchID, round, false, player)
}

// queryChat is GetChat with an exactRound switch: round detail reads
// must match the round exactly (an unknown round yields no rows), while
// the public GetChat sentinel (round < 0 = all rounds) feeds the landmark
// chat source. The typed-event read no longer shares this switch — it
// uses EventFilter's inclusive, partial round range (queryEvents).
func (s *Store) queryChat(matchID int64, round int, exactRound bool, player string) ([]models.ChatRow, error) {
	q := `SELECT id, ` + chatCols + `, decrypted FROM chat WHERE match_id = ?`
	args := []any{matchID}
	if round >= 0 || exactRound {
		q += ` AND round = ?`
		args = append(args, round)
	}
	if player != "" {
		q += ` AND steam_id = ?`
		args = append(args, player)
	}
	q += ` ORDER BY tick, id`
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the chat: %w", err)
	}
	defer rows.Close()
	var out []models.ChatRow
	for rows.Next() {
		var (
			c         models.ChatRow
			decrypted int64
		)
		if err := rows.Scan(&c.ID, &c.Tick, &c.Round, &c.SteamID, &c.Name, &c.Text, &c.Kind, &c.Channel, &decrypted); err != nil {
			return nil, fmt.Errorf("couldn't load the chat: %w", err)
		}
		c.Decrypted = i2b(decrypted)
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't load the chat: %w", err)
	}
	return out, nil
}

// WarningsFetchLimit caps the rows GetWarnings returns for one match —
// a parse can legitimately emit six figures of warnings (the
// demoinfocs rc.1 flood: 170,894 rows), and neither IPC nor the match
// view can carry them all. Total still reports the full count, so the
// caller states the truncation honestly. Keep in sync with Match.svelte's
// WARNINGS_RENDER_CAP — the render layer's independent belt-and-braces
// cap (this one bounds the fetch, that one bounds the DOM).
const WarningsFetchLimit = 200

// GetWarnings returns a match's extraction warnings ordered by seq —
// the first WarningsFetchLimit rows of the emit order, with Total set
// to the match's full warning count (never silently truncated: the page
// always tells the whole truth, it just doesn't ship every row).
func (s *Store) GetWarnings(id int64) (models.WarningListPage, error) {
	var page models.WarningListPage
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM warnings WHERE match_id = ?`, id).Scan(&page.Total); err != nil {
		return models.WarningListPage{}, fmt.Errorf("couldn't count the warnings: %w", err)
	}
	rows, err := s.db.Query(
		`SELECT message FROM warnings WHERE match_id = ? ORDER BY seq LIMIT ?`,
		id, WarningsFetchLimit,
	)
	if err != nil {
		return models.WarningListPage{}, fmt.Errorf("couldn't load the warnings: %w", err)
	}
	defer rows.Close()
	page.Messages = make([]string, 0, min(page.Total, WarningsFetchLimit))
	for rows.Next() {
		var msg string
		if err := rows.Scan(&msg); err != nil {
			return models.WarningListPage{}, fmt.Errorf("couldn't load the warnings: %w", err)
		}
		page.Messages = append(page.Messages, msg)
	}
	if err := rows.Err(); err != nil {
		return models.WarningListPage{}, fmt.Errorf("couldn't load the warnings: %w", err)
	}
	return page, nil
}

func scanEventRow(row interface{ Scan(...any) error }) (models.EventRow, error) {
	var er models.EventRow
	err := row.Scan(
		&er.ID, &er.Seq, &er.Tick, &er.Round, &er.Kind, &er.Attacker, &er.AttackerName,
		&er.Victim, &er.VictimName, &er.Assister, &er.AssisterName, &er.Weapon, &er.Headshot,
		&er.Wallbang, &er.Noscope, &er.ThroughSmoke, &er.AttackerBlind, &er.AttackerInAir, &er.AssistedFlash,
		&er.Distance, &er.Hitgroup, &er.Dmg, &er.Site, &er.PosX, &er.PosY, &er.PosZ,
		&er.AttackerPosX, &er.AttackerPosY, &er.AttackerPosZ, &er.PostMatch,
		&er.CountsAsKill, &er.TeamKill, &er.CountsAsDeath, &er.IsLeaverSelfKill, &er.AssistKind,
	)
	return er, err
}

// GetGenericEvents returns raw game-event rows for one event name ("" =
// all names), in insertion order — the landmark feed's generic-event
// source and the payload inspector's data source. Round < 0 selects all
// rounds (the shared sentinel); limit <= 0 defaults to 500 (hard cap
// 5000): payloads are JSON blobs, so callers page (limit + offset) rather
// than pull a whole match's worth. The optional name/round filters go
// through the shared whereClause (no optional-placeholder parameter —
// see TestGetGenericEventsFilterEquivalence).
// RowID (the table has no primary key) is the record identity the
// landmark feed selects on.
func (s *Store) GetGenericEvents(id int64, name string, round int, limit int, offset int) ([]models.GenericEvent, error) {
	if limit <= 0 {
		limit = 500
	}
	if limit > 5000 {
		limit = 5000
	}
	var w whereClause
	if name != "" {
		w.add("name = ?", name)
	}
	if round >= 0 {
		w.add("round = ?", round)
	}
	q := `SELECT rowid, name, tick, round, payload_json FROM generic_events
		WHERE match_id = ?` + w.sql() + ` ORDER BY rowid LIMIT ?`
	args := make([]any, 0, 1+len(w.args)+1)
	args = append(args, id)
	args = append(args, w.bound()...)
	args = append(args, limit)
	if offset > 0 {
		q += ` OFFSET ?`
		args = append(args, offset)
	}
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the events: %w", err)
	}
	defer rows.Close()
	var out []models.GenericEvent
	for rows.Next() {
		var ge models.GenericEvent
		ge.MatchID = id
		if err := rows.Scan(&ge.RowID, &ge.Name, &ge.Tick, &ge.Round, &ge.PayloadJSON); err != nil {
			return nil, fmt.Errorf("couldn't load the events: %w", err)
		}
		out = append(out, ge)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't load the events: %w", err)
	}
	return out, nil
}

// distinctSideSwitches returns the side-switch counts the matches table
// holds, each once. A Team filter maps every count through rules.StartSide.
func (s *Store) distinctSideSwitches() ([]int, error) {
	rows, err := s.db.Query(`SELECT DISTINCT side_switches FROM matches ORDER BY side_switches`)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the side switches: %w", err)
	}
	defer rows.Close()
	var out []int
	for rows.Next() {
		var n int
		if err := rows.Scan(&n); err != nil {
			return nil, fmt.Errorf("couldn't load the side switches: %w", err)
		}
		out = append(out, n)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't load the side switches: %w", err)
	}
	return out, nil
}

// finalSideForTeam is the final side (player_stats.side) whose team starts
// the match as the identity tv, given the match's side-switch count. The
// parity is rules.StartSide's; "" when no final side maps to tv.
func finalSideForTeam(tv string, switches int) string {
	for _, fs := range []string{"ct", "t"} {
		if rules.StartSide(fs, switches) == tv {
			return fs
		}
	}
	return ""
}
