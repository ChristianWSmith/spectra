package store

import (
	"regexp"
	"strings"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// Parameterised seed macros for metric statements. Each expands into the exact text it
// replaces: at seed time for builtins (applySchema, after the plain fragments), and at every
// save for user statements (ExpandMetricMacros, metric_macros.go). The stored run form is
// therefore always the complete formula.

// sideJoinMacro expands `{{SIDE_JOIN:alias:src:col}}`: the player-side join of
// a round_player_sides row for the player named by src.col, in the round and
// match of src. alias names the joined row.
var sideJoinMacro = regexp.MustCompile(`\{\{SIDE_JOIN:(\w+):(\w+):(\w+)\}\}`)

// existsStoredMacro expands `{{EXISTS_STORED:name}}`: the career guard that a
// stored metric has at least one row for the subject.
var existsStoredMacro = regexp.MustCompile(`\{\{EXISTS_STORED:(\w+)\}\}`)

// sideClassJoinMacro expands `{{SIDE_CLASS_JOIN:alias:src}}`: the join of a
// round_player_sides-shaped row (named src in the statement) to its round side class, the
// round_side_classes row of its side, under the name alias. That row names the side's class
// and its team (the team's final side; ” for an unknown side).
var sideClassJoinMacro = regexp.MustCompile(`\{\{SIDE_CLASS_JOIN:(\w+):(\w+)\}\}`)

// sideClassJoinText is the side-class join of src (see sideClassJoinMacro), as the text it expands to.
func sideClassJoinText(alias, src string) string {
	return "JOIN round_side_classes AS " + alias + " ON " + alias + ".match_id = " + src + ".match_id AND " +
		alias + ".round = " + src + ".round AND " + alias + ".side = " + src + ".side"
}

// expandSideJoinMacros applies the side-join, side-class-join and exists-guard macros.
func expandSideJoinMacros(seed string) string {
	seed = expandMacro(seed, sideJoinMacro, func(g []string) string {
		a, src, col := g[1], g[2], g[3]
		return "LEFT JOIN round_player_sides " + a + " ON " + a + ".match_id = " + src + ".match_id AND " +
			a + ".round = " + src + ".round AND " + a + ".steam_id = " + src + "." + col
	})
	seed = expandMacro(seed, sideClassJoinMacro, func(g []string) string {
		return sideClassJoinText(g[1], g[2])
	})
	return expandMacro(seed, existsStoredMacro, func(g []string) string {
		return "WHERE EXISTS (SELECT 1 FROM " + metricSeedRef(g[1]) + ")"
	})
}

// The set-form macros, expanded by expandSetMacros before the fragments are spliced (see
// ExpandMetricMacros). Each names the set CTE its matches come from and expands to the Go builder's
// text for that set: the profile metrics' union-set folds.
var (
	killsSetMacro  = regexp.MustCompile(`\{\{KILLS_SET:(\w+)\}\}`)
	damageSetMacro = regexp.MustCompile(`\{\{DAMAGE_SET:(\w+)\}\}`)
	flashSetMacro  = regexp.MustCompile(`\{\{FLASH_SET:(\w+)\}\}`)
	clutchSetMacro = regexp.MustCompile(`\{\{CLUTCH_SET:(\w+)\}\}`)
	aliveSetMacro  = regexp.MustCompile(`\{\{ALIVE_SET:(\w+)\}\}`)
)

// expandSetMacros applies the set-form macros. The builders' text is written as a seed literal
// (quotes doubled), like every other seed expansion.
func expandSetMacros(seed string) string {
	seed = expandUnusedUtilMacros(seed)
	seed = expandMacro(seed, killsSetMacro, func(g []string) string {
		return sqlLiteral(killsCountedCTEOver(g[1]))
	})
	seed = expandMacro(seed, damageSetMacro, func(g []string) string {
		return sqlLiteral(damageCountedCTEOver(g[1]))
	})
	seed = expandMacro(seed, flashSetMacro, func(g []string) string {
		return sqlLiteral(flashPairCTEOver(g[1]))
	})
	seed = expandMacro(seed, clutchSetMacro, func(g []string) string {
		return sqlLiteral(clutchBody(g[1]))
	})
	return expandMacro(seed, aliveSetMacro, func(g []string) string {
		return sqlLiteral(aliveBody(g[1]))
	})
}

// The parameterised macros, by the pass that expands them (see seedMacroPasses).
// Each is documented where it is defined; this is the catalogue.
//
//	expandZoneMacros (zone_sql.go, FIRST — its bodies carry {{HUMAN:…}})
//	  {{ZONE_COUNT:kind}}        one match's zone count of a heat kind, per player
//	  {{ZONE_TOTAL:kind}}        the same count folded across players (humans only)
//	  {{MAP_DIM_SUM:name}}       one map's pool of a match metric, per player and zone
//	  {{KD_FOLD}}                the K/D fold over the k and d CTEs
//	expandSetMacros (this file, before the fragments are spliced)
//	  {{UNUSED_UTIL_FOLD:KEY}}     the join of a player's deaths to the unused value of one grenade kind
//	  {{KILLS_SET:name}}           the counted-kill fold over the matches of set CTE name
//	  {{DAMAGE_SET:name}}          the counted-damage pair over the matches of set CTE name
//	  {{FLASH_SET:name}}           the flash-blind link over the matches of set CTE name
//	  {{CLUTCH_SET:name}}          the clutch body over the matches of set CTE name
//	  {{ALIVE_SET:name}}           the alive-count body over the matches of set CTE name
//	expandRatioMacros (career_sql.go)
//	  {{RATIO_STORED:num:den}}     career ratio of two stored metrics' guarded sums
//	expandSideJoinMacros (this file)
//	  {{SIDE_JOIN:alias:src:col}}  the round_player_sides join for src.col
//	  {{SIDE_CLASS_JOIN:alias:src}} the round_side_classes join of a round_player_sides-shaped src
//	  {{EXISTS_STORED:name}}       career guard: the stored metric has a row
//	expandProfileMacros (this file, first)
//	  {{PROFILE_STYLE_FOLD_CTES}}  the kill, damage and utility-death CTEs of the profile style and utility metrics
//	expandRowMacros (this file)
//	  {{PROFILE_WINDOW_LIMIT}}     the profile window's row cap
//	  {{PROFILE_WINDOW_SET}}       the window_set CTE: the matches inside the window
//	  {{PROFILE_BASELINE_SET}}     the baseline_set CTE: the matches the window is compared with
//	  {{NOT_SAME_SIDE:a:b}}        the two side-joined rows a and b are not a team pair
//	  {{TEAM_FREE:alias}}          the not-a-team-kill rule of a row aliased alias
//	  {{TEAM_CLASS_WIN:CLASS}}     a team's round win rate in one buy class
//	  {{ZSCORE:name}}              the z-score of a stored metric across the match's players
//	  {{DIM_RATE_ZERO_FILL:num:den}} per dim, den over num, a missing den counting as 0
//	  {{BUY_RANK:col}}             the buy-class order of a class column (pistol 0 to full 4)
//	  {{DIM_SUM:name}}             per-dim sum of a stored metric (career grain)
//	  {{DIM_RATIO:num:den}}        per-dim ratio of two such sums (NULL on zero)
//	  {{ROUND_LABEL_COUNT:x}}      per-player count of counted rounds labelled x
//	  {{SIDE_CLASS_COUNT:x}}       per-player count of side rounds classed x
//	  {{FAKE_KILL}}                the fake-kill flag of a kill row
//	  {{TEAM_ROUND_UTIL:agg}}      the team-by-round statement of a utility aggregate (agg over ue)
//	  {{TOP_PER_MATCH:col}}        head of a match's top subject ranked by col
//	  {{TOP_PER_MATCH_CLOSE}}      tail of that top-per-match statement
//	  {{LIVE_EVENT:alias:kind}}    a live (non-post-match) event of one kind
//	  {{READY_COND:alias}}          the ready-match predicate on a pooled statement's match row
//	  {{FOLD_PIVOT:x}}             per-player pivot of one fold column
//	  {{ROUND_FOLD_PIVOT:x}}       per-round pivot of one fold column
//	  {{SUBJECT_RATIO:num:den}}    per-subject ratio of two stored metrics
//	  {{MATCH_ROUNDS:alias}}       the rounds count of a match alias
//	  {{CLUTCH_STAT:agg}}          a clutch aggregate, humans only
//	  {{ROLLUP_HUMAN_CLOSE:col}}   rollup close with a humans-only guard on col
//	  {{HUMAN:col[:key]}}          humans-only guard of a steam id column
//	  {{NOT_WORLD:col}}            the World pseudo-weapon exclusion of a weapon column
//	expandStoredSumMacros (this file)
//	  {{SUM_STORED:name}}          career guarded sum of one stored metric
//	strings.ReplaceAll (expandRowMacros)
//	  {{TEAM_FREE}}                the not-a-team-kill rule
//	  {{PROFILE_WINDOW_MINE}}      the profile window's ranked matches (the mine CTE)
//	  {{TRADE_OPPS}}               the player's trade-opportunity join (match_trade_opps)
//	  {{ROUND_CLASS_ROUNDS_JOIN}}  the join of a round side class to its round
//	expandConstMacros (metric_constants.go)
//	  {{CONST:NAME}}               a named threshold from metricConstants
//	  {{WEAPON_KEY_VALUES}}        the display-name to weapons-key pairs (models.WeaponDataKeys), as a VALUES list
var (
	dimSumMacro       = regexp.MustCompile(`\{\{DIM_SUM:(\w+)\}\}`)
	dimRatioMacro     = regexp.MustCompile(`\{\{DIM_RATIO:(\w+):(\w+)\}\}`)
	roundLabelMacro   = regexp.MustCompile(`\{\{ROUND_LABEL_COUNT:(\w+)\}\}`)
	sideClassMacro    = regexp.MustCompile(`\{\{SIDE_CLASS_COUNT:(\w+)\}\}`)
	humanGuardMacro   = regexp.MustCompile(`\{\{HUMAN:([\w.]+)(?::([\w.]+))?\}\}`)
	clutchStatMacro   = regexp.MustCompile(`\{\{CLUTCH_STAT:([^{}]+)\}\}`)
	matchRoundsMacro  = regexp.MustCompile(`\{\{MATCH_ROUNDS:(\w+)\}\}`)
	subjectRatioMacro = regexp.MustCompile(`\{\{SUBJECT_RATIO:(\w+):(\w+)\}\}`)
	rollupHumanClose  = regexp.MustCompile(`\{\{ROLLUP_HUMAN_CLOSE:([\w.:]+)\}\}`)
	liveEventMacro    = regexp.MustCompile(`\{\{LIVE_EVENT:(\w+):(\w+)\}\}`)
	readyCondMacro    = regexp.MustCompile(`\{\{READY_COND:(\w+)\}\}`)
	fakeKillMacro     = regexp.MustCompile(`\{\{FAKE_KILL\}\}`)
	notWorldMacro     = regexp.MustCompile(`\{\{NOT_WORLD:([\w.]+)\}\}`)
	topPerMatchMacro  = regexp.MustCompile(`\{\{TOP_PER_MATCH:(\w+)\}\}`)
	topPerMatchClose  = regexp.MustCompile(`\{\{TOP_PER_MATCH_CLOSE\}\}`)
	foldPivotMacro    = regexp.MustCompile(`\{\{FOLD_PIVOT:(\w+)\}\}`)
	roundFoldPivot    = regexp.MustCompile(`\{\{ROUND_FOLD_PIVOT:(\w+)\}\}`)
)

// roundLabelTemplate is the per-player count of counted rounds with one label
// (round_classifications.label), in the rollup. ”LABEL” is the label's value.
const roundLabelTemplate = "{{ROLLUP_OPEN}}player_round_stats.match_id AS mid, player_round_stats.steam_id AS grp, SUM(CASE WHEN (round_classifications.label = ''LABEL'') THEN 1 ELSE 0 END) AS v FROM player_round_stats LEFT JOIN round_classifications ON player_round_stats.match_id = round_classifications.match_id AND player_round_stats.round = round_classifications.round WHERE player_round_stats.match_id = :match_id AND ({{HUMAN:player_round_stats.steam_id}}) {{ROLLUP_CLOSE}}"

// sideClassTemplate is the per-player count of side rounds with one class
// (round_side_classes.class), in the rollup. ”LABEL” is the class's value.
const sideClassTemplate = "{{ROLLUP_OPEN}}round_player_sides.match_id AS mid, round_player_sides.steam_id AS grp, SUM(CASE WHEN (round_side_classes.class = ''LABEL'') THEN 1 ELSE 0 END) AS v FROM round_player_sides LEFT JOIN round_side_classes ON round_player_sides.match_id = round_side_classes.match_id AND round_player_sides.round = round_side_classes.round AND round_player_sides.side = round_side_classes.side WHERE round_player_sides.match_id = :match_id AND ({{HUMAN:round_player_sides.steam_id}}) {{ROLLUP_CLOSE}}"

// expandCountTemplate fills a count template for one value. The template is
// seed text already, so the value is written as an escaped literal.
func expandCountTemplate(tmpl, value string) string {
	t := strings.ReplaceAll(tmpl, "''LABEL''", "''"+value+"''")
	return spliceFragments(t)
}

// teamFreeText is the counted-kill and counted-damage rule that a kill or damage
// row is not a team kill (the attacker and victim are not on the same side).
const teamFreeText = "NOT (COALESCE(a_side, '''') <> '''' AND a_side = v_side)"

// profileWindowMineText is the mine CTE of the profile window: the player's matches under the
// window's map and side filters, ranked newest first. It is the text the profile delta rows
// state (rows whose CTE is written on one line, with the entry columns). Only ready matches
// count (readyMatchCond), so the window, its baseline and their deltas pool exactly the
// matches map_matches counts — a match that left the ready pool disappears from them until it
// finishes. It is written for a seed's own quoting context, hence sqlLiteral.
var profileWindowMineText = "mine AS ( SELECT ps.match_id AS match_id, ps.won AS won, ps.entry_kills AS entry_kills, ps.entry_deaths AS entry_deaths, ROW_NUMBER() OVER ( ORDER BY (m.patch_version = 0) DESC, m.patch_version DESC, m.extracted_at DESC, m.id DESC ) AS rn FROM player_stats ps JOIN matches m ON m.id = ps.match_id WHERE ps.steam_id = :steam_id AND " + sqlLiteral(readyMatchCond) + " AND (:map = ''all'' OR m.map = :map) AND (:side = ''all'' OR ps.side = :side) )"

// tradeOppsJoinText is the player's trade-opportunity row, joined to its player-stats row.
const tradeOppsJoinText = "LEFT JOIN match_trade_opps mto ON mto.match_id = ps.match_id AND mto.steam_id = ps.steam_id"

// roundClassRoundsJoinText joins a round_side_classes row to its round.
const roundClassRoundsJoinText = "LEFT JOIN rounds ON round_side_classes.match_id = rounds.match_id AND round_side_classes.round = rounds.number"

// teamRoundUtilMacro expands `{{TEAM_ROUND_UTIL:agg}}`: the whole statement of a team-by-round
// utility metric. agg is the aggregate of one thrower's utility_events row (ue) over the grenades
// the team threw in the round, humans only. The statement is driven by the side classes, so every
// counted (team, round) has a row, 0 included: a missing row means no data. subject = the team's
// final side, dim = the round.
var teamRoundUtilMacro = regexp.MustCompile(`\{\{TEAM_ROUND_UTIL:([^{}]+)\}\}`)

// teamRoundUtilText is the TEAM_ROUND_UTIL statement for one aggregate (see teamRoundUtilMacro).
func teamRoundUtilText(agg string) string {
	return "WITH tu AS (SELECT rps.round AS round, rsc.team AS team, " + agg + " AS v FROM utility_events AS ue " +
		"JOIN round_player_sides AS rps ON rps.match_id = ue.match_id AND rps.round = ue.round AND rps.steam_id = ue.thrower " +
		sideClassJoinText("rsc", "rps") + " " +
		"WHERE ue.match_id = :match_id AND rsc.team <> '''' AND {{HUMAN:ue.thrower}} GROUP BY rps.round, rsc.team) " +
		"SELECT rsc.team AS subject_key, CAST(rsc.round AS TEXT) AS dim, COALESCE(tu.v, 0) AS value " +
		"FROM round_side_classes AS rsc LEFT JOIN tu ON tu.round = rsc.round AND tu.team = rsc.team " +
		"WHERE rsc.match_id = :match_id AND rsc.team <> ''''"
}

// expandRowMacros applies the dim, count and human-guard macros to a seed text.
func expandRowMacros(seed string) string {
	seed = strings.ReplaceAll(seed, "{{TEAM_FREE}}", teamFreeText)
	seed = strings.ReplaceAll(seed, "{{PROFILE_WINDOW_MINE}}", profileWindowMineText)
	// {{READY_COND:alias}} is readyMatchCond written for a seed's own quoting
	// context: this pass' output is un-doubled once with the statement's own
	// text, so the predicate's quotes go in doubled (sqlLiteral).
	seed = expandMacro(seed, readyCondMacro, func(g []string) string {
		return g[1] + "." + sqlLiteral(readyMatchCond)
	})
	seed = strings.ReplaceAll(seed, "{{PROFILE_WINDOW_SET}}", profileWindowSetText)
	seed = strings.ReplaceAll(seed, "{{PROFILE_BASELINE_SET}}", profileBaselineSetText)
	seed = strings.ReplaceAll(seed, "{{PROFILE_WINDOW_LIMIT}}", profileWindowLimitText)
	seed = expandMacro(seed, notSameSideMacro, func(g []string) string {
		return notSameSideText(g[1], g[2])
	})
	seed = expandMacro(seed, teamFreeAliasMacro, func(g []string) string {
		return teamFreeAliasText(g[1])
	})
	seed = expandMacro(seed, teamClassWinMacro, func(g []string) string {
		return teamClassWinText(g[1])
	})
	seed = expandMacro(seed, zScoreMacro, func(g []string) string {
		return zScoreText(g[1])
	})
	seed = expandMacro(seed, dimRateZeroFillMacro, func(g []string) string {
		return dimRateZeroFillText(g[1], g[2])
	})
	seed = expandMacro(seed, buyRankMacro, func(g []string) string {
		return buyRankText(g[1])
	})
	seed = strings.ReplaceAll(seed, "{{TRADE_OPPS}}", tradeOppsJoinText)
	seed = strings.ReplaceAll(seed, "{{ROUND_CLASS_ROUNDS_JOIN}}", roundClassRoundsJoinText)
	seed = expandMacro(seed, dimSumMacro, func(g []string) string {
		return dimSumText(g[1])
	})
	seed = expandMacro(seed, dimRatioMacro, func(g []string) string {
		return dimRatioText(g[1], g[2])
	})
	seed = expandMacro(seed, roundLabelMacro, func(g []string) string {
		return expandCountTemplate(roundLabelTemplate, g[1])
	})
	seed = expandMacro(seed, sideClassMacro, func(g []string) string {
		return expandCountTemplate(sideClassTemplate, g[1])
	})
	seed = expandMacro(seed, fakeKillMacro, func(g []string) string {
		return "(e.victim <> '''' AND e.attacker = e.victim AND e.weapon = ''" + models.WorldWeapon + "'' AND dc.attacker IS NOT NULL) AS fake"
	})
	// {{NOT_WORLD:col}} — the World pseudo-weapon exclusion every
	// weapon-partitioned statistic carries (models.WorldWeapon is the one
	// spelling): a statistic never yields World as a weapon dim, while
	// event surfaces keep their World rows (they record what happened).
	seed = expandMacro(seed, notWorldMacro, func(g []string) string {
		return g[1] + " <> ''" + models.WorldWeapon + "''"
	})
	seed = expandMacro(seed, topPerMatchMacro, func(g []string) string {
		return "SELECT '''' AS subject_key, '''' AS dim, v AS value, idkey AS idkey FROM (SELECT mid, grp, idkey, v FROM (SELECT match_id AS mid, match_id AS grp, steam_id AS idkey, " + g[1] + " AS v, ROW_NUMBER() OVER (PARTITION BY match_id ORDER BY " + g[1] + " DESC, steam_id ASC) AS rn FROM ("
	})
	seed = expandMacro(seed, topPerMatchClose, func(g []string) string {
		return ") WHERE rn = 1 ORDER BY mid, grp) WHERE mid = :match_id"
	})
	seed = expandMacro(seed, liveEventMacro, func(g []string) string {
		return g[1] + ".kind = ''" + g[2] + "'' AND " + g[1] + ".post_match = 0"
	})
	seed = expandMacro(seed, foldPivotMacro, func(g []string) string {
		return "SELECT match_id, steam_id, SUM(CASE WHEN f = ''" + g[1] + "'' THEN n END) AS " + g[1] + " FROM fold GROUP BY match_id, steam_id"
	})
	seed = expandMacro(seed, roundFoldPivot, func(g []string) string {
		return "SELECT match_id, round, steam_id, SUM(CASE WHEN f = ''" + g[1] + "'' THEN n END) AS " + g[1] + " FROM fold GROUP BY match_id, round, steam_id"
	})
	seed = expandMacro(seed, subjectRatioMacro, func(g []string) string {
		return "SELECT k.subject_key AS subject_key, '''' AS dim, " + ratioExpr("k.value", "d.value") + " AS value FROM " + metricSeedRef(g[1]) + " k JOIN " + metricSeedRef(g[2]) + " d ON d.subject_key = k.subject_key"
	})
	seed = expandMacro(seed, matchRoundsMacro, func(g []string) string {
		return "(SELECT COUNT(*) FROM rounds r WHERE r.match_id = " + g[1] + ".match_id)"
	})
	seed = expandMacro(seed, clutchStatMacro, func(g []string) string {
		return "SELECT c.steam_id AS subject_key, '''' AS dim, " + g[1] + " AS value FROM clutch c WHERE {{HUMAN:c.steam_id}} GROUP BY c.steam_id"
	})
	seed = expandMacro(seed, teamRoundUtilMacro, func(g []string) string {
		return teamRoundUtilText(g[1])
	})
	seed = expandMacro(seed, rollupHumanClose, func(g []string) string {
		return "AND ({{HUMAN:" + g[1] + "}}) " + rollupCloseSQL
	})
	return expandMacro(seed, humanGuardMacro, func(g []string) string {
		col, key := g[1], g[1]
		if g[2] != "" {
			key = g[2]
		}
		return col + " <> '''' AND NOT is_bot_key(" + key + ")"
	})
}

// dimSumText is the per-dim sum of one stored metric, as a seed literal.
func dimSumText(name string) string {
	return "SELECT :steam_id AS subject_key, dim AS dim, " + guardedSumSQL + " AS value FROM " + metricSeedRef(name) + " GROUP BY dim"
}

// dimRatioText is the per-dim ratio of two stored metrics' sums, as a seed literal.
func dimRatioText(num, den string) string {
	return "SELECT :steam_id AS subject_key, n.dim AS dim, " + ratioExpr("n.s", "d.s") + " AS value FROM (SELECT dim, SUM(value) AS s FROM " + metricSeedRef(num) + " GROUP BY dim) n JOIN (SELECT dim, SUM(value) AS s FROM " + metricSeedRef(den) + " GROUP BY dim) d ON d.dim = n.dim"
}

// expandMacro replaces each match of re in seed with render of its submatches
// (g[0] is the whole match). Every seed macro expands through it.
func expandMacro(seed string, re *regexp.Regexp, render func(g []string) string) string {
	return re.ReplaceAllStringFunc(seed, func(m string) string {
		return render(re.FindStringSubmatch(m))
	})
}

// metricSeedRef is the reference to a stored metric inside a seed literal: a
// metric('name') call, with its quotes doubled.
func metricSeedRef(name string) string {
	return "metric(''" + name + "'')"
}

// storedSumMacro expands `{{SUM_STORED:name}}`: a career sum of one stored metric,
// NULL when any matched row is NULL (see storedSumText).
var storedSumMacro = regexp.MustCompile(`\{\{SUM_STORED:(\w+)\}\}`)

// expandStoredSumMacros applies the stored-sum macro.
func expandStoredSumMacros(seed string) string {
	return expandMacro(seed, storedSumMacro, func(g []string) string {
		return storedSumText(g[1])
	})
}

// seedMacroPasses are the seed-time macro expanders, in order. Each sees the text the
// earlier ones left, so one macro may expand into another's placeholder.
var seedMacroPasses = []func(string) string{
	expandZoneMacros,
	expandProfileMacros,
	expandRatioMacros,
	expandSideJoinMacros,
	expandRowMacros,
	expandStoredSumMacros,
	expandWeaponKeyMacros,
	expandConstMacros,
}

// expandSeedMacros applies the parameterised seed macros to a schema.sql text, in
// seedMacroPasses order. The text they write is already SQL-literal-escaped (it lives
// inside a '…' seed literal), so it is applied after the plain fragments are spliced.
func expandSeedMacros(seed string) string {
	for _, pass := range seedMacroPasses {
		seed = pass(seed)
	}
	return seed
}

// ratioExpr is the ratio of two SQL values, NULL when the denominator is zero.
func ratioExpr(num, den string) string {
	return "1.0 * " + num + " / NULLIF(" + den + ", 0)"
}

// notSameSideMacro expands `{{NOT_SAME_SIDE:a:b}}`: the rule that two side-joined rows (aliases a
// and b) are not a team pair, that is, their sides are not both known and equal.
var notSameSideMacro = regexp.MustCompile(`\{\{NOT_SAME_SIDE:(\w+):(\w+)\}\}`)

// notSameSideText is the not-a-team-pair rule over the side column of two rows.
func notSameSideText(a, b string) string {
	return "NOT (COALESCE(" + a + ".side, '''') <> '''' AND " + a + ".side = " + b + ".side)"
}

// teamFreeAliasMacro expands `{{TEAM_FREE:alias}}`: teamFreeText for a row aliased alias, whose
// sides are alias.a_side (the attacker's) and alias.v_side (the victim's).
var teamFreeAliasMacro = regexp.MustCompile(`\{\{TEAM_FREE:(\w+)\}\}`)

// teamFreeAliasText is the not-a-team-kill rule for a row aliased alias.
func teamFreeAliasText(alias string) string {
	return "NOT (COALESCE(" + alias + ".a_side, '''') <> '''' AND " + alias + ".a_side = " + alias + ".v_side)"
}

// profileWindowLimitText is the profile window's row cap, as the window's SQL: every match for
// window all, else the first window matches of the newest-first ranking.
const profileWindowLimitText = "CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END"

// profileWindowSetText is the window_set CTE of the profile window: the matches inside the window.
const profileWindowSetText = "window_set AS ( SELECT match_id, won, entry_kills, entry_deaths FROM mine WHERE rn <= {{PROFILE_WINDOW_LIMIT}} )"

// profileBaselineSetText is the baseline_set CTE: the matches the window is compared with, by the
// baseline choice (all other matches, the other matches on the same map, or the window before it).
const profileBaselineSetText = "baseline_set AS ( SELECT match_id, won, entry_kills, entry_deaths FROM mine WHERE CASE :baseline WHEN ''all_other'' THEN rn > {{PROFILE_WINDOW_LIMIT}} WHEN ''same_map'' THEN rn > {{PROFILE_WINDOW_LIMIT}} WHEN ''previous'' THEN rn > CAST(:window AS INTEGER) AND rn <= 2 * CAST(:window AS INTEGER) ELSE 0 END )"

// teamClassWinMacro expands `{{TEAM_CLASS_WIN:CLASS}}`: the whole rollup statement of a team's win
// rate in the rounds it bought CLASS (round_side_classes.class), addressed per team.
var teamClassWinMacro = regexp.MustCompile(`\{\{TEAM_CLASS_WIN:(\w+)\}\}`)

// teamClassWinText is the TEAM_CLASS_WIN statement for one class. The rollup open and close are
// written as their SQL, since this pass runs after the fragments are spliced.
func teamClassWinText(class string) string {
	return sqlLiteral(rollupOpenSQL) + "round_side_classes.match_id AS mid, round_side_classes.team AS grp, " +
		"1.0*(SUM(CASE WHEN ((round_side_classes.class = ''" + class + "'') AND (rounds.winner = round_side_classes.side)) THEN 1 ELSE 0 END)) / " +
		"NULLIF((SUM(CASE WHEN (round_side_classes.class = ''" + class + "'') THEN 1 ELSE 0 END)), 0) AS v " +
		"FROM round_side_classes " + roundClassRoundsJoinText + " " +
		"WHERE round_side_classes.match_id = :match_id AND (round_side_classes.team <> '''') " + sqlLiteral(rollupCloseSQL)
}

// zScoreMacro expands `{{ZSCORE:name}}`: the z-score of a stored metric across the match's players,
// (x - mean) over the population sd, NULL when the sd is 0.
var zScoreMacro = regexp.MustCompile(`\{\{ZSCORE:(\w+)\}\}`)

// zScoreText is the ZSCORE statement of one stored metric.
func zScoreText(name string) string {
	return "WITH b AS (SELECT m.subject_key AS sid, m.value AS x FROM " + metricSeedRef(name) + " AS m " +
		"JOIN player_stats AS ps ON ps.match_id = :match_id AND ps.steam_id = m.subject_key WHERE m.value IS NOT NULL), " +
		"mu AS (SELECT AVG(x) AS m FROM b), " +
		"sd AS (SELECT SQRT(AVG((b.x - mu.m) * (b.x - mu.m))) AS s FROM b, mu) " +
		"SELECT b.sid AS subject_key, '''' AS dim, CASE WHEN sd.s > 1e-9 THEN (b.x - mu.m) / sd.s END AS value FROM b, mu, sd"
}

// dimRateZeroFillMacro expands `{{DIM_RATE_ZERO_FILL:num:den}}`: per dim, den's sum over num's sum,
// where a dim with no den counts as 0. It is the career per-map and per-side rate.
var dimRateZeroFillMacro = regexp.MustCompile(`\{\{DIM_RATE_ZERO_FILL:(\w+):(\w+)\}\}`)

// dimRateZeroFillText is the DIM_RATE_ZERO_FILL statement of two stored metrics.
func dimRateZeroFillText(num, den string) string {
	return "SELECT :steam_id AS subject_key, n.dim AS dim, 1.0 * COALESCE(k.s, 0) / n.s AS value FROM " +
		"(SELECT dim, SUM(value) AS s FROM " + metricSeedRef(num) + " GROUP BY dim) n " +
		"LEFT JOIN (SELECT dim, SUM(value) AS s FROM " + metricSeedRef(den) + " GROUP BY dim) k ON k.dim = n.dim"
}

// buyRankMacro expands `{{BUY_RANK:col}}`: the buy-class order of the class in col (pistol 0 to
// full 4); NULL for any other class.
var buyRankMacro = regexp.MustCompile(`\{\{BUY_RANK:([\w.]+)\}\}`)

// buyRankText is the BUY_RANK CASE for one class column.
func buyRankText(col string) string {
	return "CASE " + col + " WHEN ''pistol'' THEN 0 WHEN ''eco'' THEN 1 WHEN ''hero'' THEN 2 WHEN ''force'' THEN 3 WHEN ''full'' THEN 4 END"
}

// profileStyleFoldCTEsMacro expands `{{PROFILE_STYLE_FOLD_CTES}}`: the kill, damage and utility-death
// CTEs (kk, dmgu, dinv) that the profile style and utility metrics fold over the window and the
// baseline. It runs before the other seed passes, since its text holds their macros.
var profileStyleFoldCTEsMacro = regexp.MustCompile(`\{\{PROFILE_STYLE_FOLD_CTES\}\}`)

// expandProfileMacros applies the profile-level macros, before the other seed passes.
func expandProfileMacros(seed string) string {
	return profileStyleFoldCTEsMacro.ReplaceAllLiteralString(seed, profileStyleFoldCTEsText)
}

// profileStyleFoldCTEsText is the CTE text of PROFILE_STYLE_FOLD_CTES (kk, dmgu, dinv), as the
// profile style and utility metrics wrote it inline.
const profileStyleFoldCTEsText = `kk AS (SELECT e.match_id AS match_id, e.round AS round, e.tick AS tick, e.attacker AS attacker, e.victim AS victim, sa.side AS a_side, sv.side AS v_side FROM events AS e {{SIDE_JOIN:sa:e:attacker}} {{SIDE_JOIN:sv:e:victim}} WHERE e.match_id IN (SELECT match_id FROM union_set) AND {{LIVE_EVENT:e:kill}} AND e.attacker <> '''' AND e.victim <> '''' AND e.attacker <> e.victim AND {{NOT_SAME_SIDE:sa:sv}}), dmgu AS (SELECT e.match_id AS match_id, e.round AS round, e.attacker AS attacker, e.victim AS victim, e.weapon AS weapon, e.capped_dmg AS capped_dmg, e.tick AS tick FROM events AS e {{SIDE_JOIN:sa:e:attacker}} {{SIDE_JOIN:sv:e:victim}} WHERE e.match_id IN (SELECT match_id FROM union_set) AND {{LIVE_EVENT:e:damage}} AND e.attacker <> '''' AND e.attacker <> e.victim AND {{NOT_SAME_SIDE:sa:sv}}), dinv AS (SELECT match_id, round, steam_id, SUM(CASE item WHEN ''Flashbang'' THEN 200 WHEN ''Smoke Grenade'' THEN 300 WHEN ''HE Grenade'' THEN 300 WHEN ''Molotov'' THEN 400 WHEN ''Incendiary Grenade'' THEN 500 WHEN ''Decoy Grenade'' THEN 50 END) AS price FROM death_inventory WHERE match_id IN (SELECT match_id FROM union_set) AND kind = ''util'' GROUP BY match_id, round, steam_id)`

// unusedUtilFoldMacro expands `{{UNUSED_UTIL_FOLD:KEY}}`: the join of a player's death rows to the
// value of one grenade kind (KEY) they died holding, unused. The per-death total is the join's util
// column. It is expanded before the fragments are spliced, since its text holds {{KILLS_CTE}}.
var unusedUtilFoldMacro = regexp.MustCompile(`\{\{UNUSED_UTIL_FOLD:(\w+)\}\}`)

// unusedUtilItems is the death-inventory item name of each UNUSED_UTIL_FOLD key.
var unusedUtilItems = map[string]string{
	"SMOKE":      "Smoke Grenade",
	"HE":         "HE Grenade",
	"MOLOTOV":    "Molotov",
	"INCENDIARY": "Incendiary Grenade",
	"DECOY":      "Decoy Grenade",
}

// expandUnusedUtilMacros applies the unused-utility macro.
func expandUnusedUtilMacros(seed string) string {
	return expandMacro(seed, unusedUtilFoldMacro, func(g []string) string {
		item, ok := unusedUtilItems[g[1]]
		if !ok {
			return g[0]
		}
		return "LEFT JOIN (WITH {{KILLS_CTE}} SELECT k.match_id, k.victim AS steam_id, COUNT(*) AS deaths, SUM(COALESCE(u.price, 0)) AS util FROM k LEFT JOIN (SELECT match_id, round, steam_id, SUM(CASE WHEN item = ''" + item + "'' THEN {{CONST:UTIL_PRICE_" + g[1] + "}} ELSE 0 END) AS price FROM death_inventory WHERE match_id = :match_id AND kind = ''util'' GROUP BY match_id, round, steam_id) u ON u.match_id = k.match_id AND u.round = k.round AND u.steam_id = k.victim WHERE k.victim <> '''' GROUP BY k.match_id, k.victim) {{PLAYER_FOLD_JOIN}}"
	})
}
