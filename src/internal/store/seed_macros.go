package store

import (
	"regexp"
	"strings"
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
//	expandSetMacros (this file, before the fragments are spliced)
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
//	expandRowMacros (this file)
//	  {{DIM_SUM:name}}             per-dim sum of a stored metric (career grain)
//	  {{DIM_RATIO:num:den}}        per-dim ratio of two such sums (NULL on zero)
//	  {{ROUND_LABEL_COUNT:x}}      per-player count of counted rounds labelled x
//	  {{SIDE_CLASS_COUNT:x}}       per-player count of side rounds classed x
//	  {{FAKE_KILL}}                the fake-kill flag of a kill row
//	  {{TEAM_ROUND_UTIL:agg}}      the team-by-round statement of a utility aggregate (agg over ue)
//	  {{TOP_PER_MATCH:col}}        head of a match's top subject ranked by col
//	  {{TOP_PER_MATCH_CLOSE}}      tail of that top-per-match statement
//	  {{LIVE_EVENT:alias:kind}}    a live (non-post-match) event of one kind
//	  {{FOLD_PIVOT:x}}             per-player pivot of one fold column
//	  {{ROUND_FOLD_PIVOT:x}}       per-round pivot of one fold column
//	  {{SUBJECT_RATIO:num:den}}    per-subject ratio of two stored metrics
//	  {{MATCH_ROUNDS:alias}}       the rounds count of a match alias
//	  {{CLUTCH_STAT:agg}}          a clutch aggregate, humans only
//	  {{ROLLUP_HUMAN_CLOSE:col}}   rollup close with a humans-only guard on col
//	  {{HUMAN:col[:key]}}          humans-only guard of a steam id column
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
	fakeKillMacro     = regexp.MustCompile(`\{\{FAKE_KILL\}\}`)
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
// state (rows whose CTE is written on one line, with the entry columns).
const profileWindowMineText = `mine AS ( SELECT ps.match_id AS match_id, ps.won AS won, ps.entry_kills AS entry_kills, ps.entry_deaths AS entry_deaths, ROW_NUMBER() OVER ( ORDER BY (m.patch_version = 0) DESC, m.patch_version DESC, m.extracted_at DESC, m.id DESC ) AS rn FROM player_stats ps JOIN matches m ON m.id = ps.match_id WHERE ps.steam_id = :steam_id AND (:map = ''all'' OR m.map = :map) AND (:side = ''all'' OR ps.side = :side) )`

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
		return "(e.victim <> '''' AND e.attacker = e.victim AND e.weapon = ''World'' AND dc.attacker IS NOT NULL) AS fake"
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
