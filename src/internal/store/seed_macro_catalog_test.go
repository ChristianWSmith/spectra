package store

import (
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// seedMacroNamePattern finds a macro NAME in seed_macros.go's source: the
// regexp definitions, the ReplaceAll literals, the template text and the
// catalogue comment all spell a macro as {{NAME…, so one scan covers them.
var seedMacroNamePattern = regexp.MustCompile(`\{\{([A-Z][A-Z0-9_]*)`)

// seedMacroNamesInSource is every macro name seed_macros.go defines or
// references, sorted. It is read from the file (not a hand list) so a macro
// added there fails this pin until it is classified below.
func seedMacroNamesInSource(t *testing.T) []string {
	t.Helper()
	b, err := os.ReadFile("seed_macros.go")
	if err != nil {
		t.Fatalf("read seed_macros.go: %v", err)
	}
	seen := map[string]bool{}
	for _, m := range seedMacroNamePattern.FindAllStringSubmatch(string(b), -1) {
		seen[m[1]] = true
	}
	if len(seen) == 0 {
		t.Fatal("no macro names found in seed_macros.go — the scan is broken")
	}
	out := make([]string, 0, len(seen))
	for n := range seen {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// seedMacroExact is the catalogue's exact-expansion half: each macro of
// seed_macros.go expanded here must equal its expectation byte for byte —
// an independent second spelling of what the expander has to produce, so a
// re-rendered expansion is caught where it is written rather than where a
// metric happens to read it. Expectations are plain run-form SQL (the
// expansion's own output is un-doubled by ExpandMetricMacros).
var seedMacroExact = []struct {
	name  string
	macro string
	raw   string
}{
	{"EXISTS_STORED", "{{EXISTS_STORED:match_kills}}", "WHERE EXISTS (SELECT 1 FROM metric('match_kills'))"},
	{"FAKE_KILL", "{{FAKE_KILL}}", "(e.victim <> '' AND e.attacker = e.victim AND e.weapon = 'World' AND dc.attacker IS NOT NULL) AS fake"},
	{"HUMAN", "{{HUMAN:ps.steam_id}}", "ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)"},
	{"MATCH_ROUNDS", "{{MATCH_ROUNDS:m}}", "(SELECT COUNT(*) FROM rounds r WHERE r.match_id = m.match_id)"},
	{"READY_COND", "{{READY_COND:m}}", "m.status = 'ready'"},
	{"ROUND_CLASS_ROUNDS_JOIN", "{{ROUND_CLASS_ROUNDS_JOIN}}", "LEFT JOIN rounds ON round_side_classes.match_id = rounds.match_id AND round_side_classes.round = rounds.number"},
	{"TRADE_OPPS", "{{TRADE_OPPS}}", "LEFT JOIN match_trade_opps mto ON mto.match_id = ps.match_id AND mto.steam_id = ps.steam_id"},
	{"SUM_STORED", "{{SUM_STORED:match_kills}}", "(SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_kills'))"},
	{"RATIO_STORED", "{{RATIO_STORED:match_kills:match_deaths}}", "1.0 * (SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_kills')) / NULLIF((SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_deaths')), 0)"},
	{"DIM_SUM", "{{DIM_SUM:career_kills}}", "SELECT :steam_id AS subject_key, dim AS dim, CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END AS value FROM metric('career_kills') GROUP BY dim"},
	{"DIM_RATIO", "{{DIM_RATIO:career_kills:career_deaths}}", "SELECT :steam_id AS subject_key, n.dim AS dim, 1.0 * n.s / NULLIF(d.s, 0) AS value FROM (SELECT dim, SUM(value) AS s FROM metric('career_kills') GROUP BY dim) n JOIN (SELECT dim, SUM(value) AS s FROM metric('career_deaths') GROUP BY dim) d ON d.dim = n.dim"},
	{"SUBJECT_RATIO", "{{SUBJECT_RATIO:match_kills:match_deaths}}", "SELECT k.subject_key AS subject_key, '' AS dim, 1.0 * k.value / NULLIF(d.value, 0) AS value FROM metric('match_kills') k JOIN metric('match_deaths') d ON d.subject_key = k.subject_key"},
	{"ROLLUP_HUMAN_CLOSE", "{{ROLLUP_HUMAN_CLOSE:ps.steam_id}}", "AND (ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)) GROUP BY mid, grp ORDER BY mid, grp) WHERE mid = :match_id"},
	{"ROUND_FOLD_PIVOT", "{{ROUND_FOLD_PIVOT:kills}}", "SELECT match_id, round, steam_id, SUM(CASE WHEN f = 'kills' THEN n END) AS kills FROM fold GROUP BY match_id, round, steam_id"},
	{"ROUND_LABEL_COUNT", "{{ROUND_LABEL_COUNT:entry}}", "SELECT grp AS subject_key, '' AS dim, v AS value FROM (SELECT player_round_stats.match_id AS mid, player_round_stats.steam_id AS grp, SUM(CASE WHEN (round_classifications.label = 'entry') THEN 1 ELSE 0 END) AS v FROM player_round_stats LEFT JOIN round_classifications ON player_round_stats.match_id = round_classifications.match_id AND player_round_stats.round = round_classifications.round WHERE player_round_stats.match_id = :match_id AND (player_round_stats.steam_id <> '' AND NOT is_bot_key(player_round_stats.steam_id)) GROUP BY mid, grp ORDER BY mid, grp) WHERE mid = :match_id"},
	{"SIDE_CLASS_COUNT", "{{SIDE_CLASS_COUNT:full}}", "SELECT grp AS subject_key, '' AS dim, v AS value FROM (SELECT round_player_sides.match_id AS mid, round_player_sides.steam_id AS grp, SUM(CASE WHEN (round_side_classes.class = 'full') THEN 1 ELSE 0 END) AS v FROM round_player_sides LEFT JOIN round_side_classes ON round_player_sides.match_id = round_side_classes.match_id AND round_player_sides.round = round_side_classes.round AND round_player_sides.side = round_side_classes.side WHERE round_player_sides.match_id = :match_id AND (round_player_sides.steam_id <> '' AND NOT is_bot_key(round_player_sides.steam_id)) GROUP BY mid, grp ORDER BY mid, grp) WHERE mid = :match_id"},
	{"TOP_PER_MATCH", "{{TOP_PER_MATCH:entry_kills}}", "SELECT '' AS subject_key, '' AS dim, v AS value, idkey AS idkey FROM (SELECT mid, grp, idkey, v FROM (SELECT match_id AS mid, match_id AS grp, steam_id AS idkey, entry_kills AS v, ROW_NUMBER() OVER (PARTITION BY match_id ORDER BY entry_kills DESC, steam_id ASC) AS rn FROM ("},
	{"TOP_PER_MATCH_CLOSE", "{{TOP_PER_MATCH_CLOSE}}", ") WHERE rn = 1 ORDER BY mid, grp) WHERE mid = :match_id"},
	{"PROFILE_WINDOW_MINE", "{{PROFILE_WINDOW_MINE}}", "mine AS ( SELECT ps.match_id AS match_id, ps.won AS won, ps.entry_kills AS entry_kills, ps.entry_deaths AS entry_deaths, ROW_NUMBER() OVER ( ORDER BY (m.patch_version = 0) DESC, m.patch_version DESC, m.extracted_at DESC, m.id DESC ) AS rn FROM player_stats ps JOIN matches m ON m.id = ps.match_id WHERE ps.steam_id = :steam_id AND status = 'ready' AND (:map = 'all' OR m.map = :map) AND (:side = 'all' OR ps.side = :side) )"},
	{"KILLS_CTE", "{{KILLS_CTE}}", "k AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.assister, e.weapon, e.headshot, e.assisted_flash, (e.victim <> '' AND e.attacker = e.victim AND e.weapon = 'World' AND dc.attacker IS NOT NULL) AS fake, sa.side AS a_side, sv.side AS v_side, ss.side AS s_side FROM events e LEFT JOIN (SELECT DISTINCT match_id, attacker, tick FROM events WHERE match_id = :match_id AND kind = 'player_disconnect') dc ON dc.match_id = e.match_id AND dc.attacker = e.victim AND dc.tick = e.tick LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim LEFT JOIN round_player_sides ss ON ss.match_id = e.match_id AND ss.round = e.round AND ss.steam_id = e.assister WHERE e.match_id = :match_id AND e.kind = 'kill' AND e.post_match = 0)"},
	{"KD_FOLD", "{{KD_FOLD}}", ", dims AS (SELECT subject_key, dim FROM k UNION SELECT subject_key, dim FROM d) SELECT dims.subject_key AS subject_key, dims.dim AS dim, CASE WHEN COALESCE(k.value, 0) = 0 AND COALESCE(d.value, 0) = 0 THEN NULL ELSE 1.0 * COALESCE(k.value, 0) / MAX(COALESCE(d.value, 0), 1) END AS value FROM dims LEFT JOIN k ON k.subject_key = dims.subject_key AND k.dim = dims.dim LEFT JOIN d ON d.subject_key = dims.subject_key AND d.dim = dims.dim"},
}

// seedMacroPinnedElsewhere is the half of the catalogue another macro test
// already expands EXACTLY (the file named here holds a got == want over the
// macro). The scan below re-checks that the macro is really spelled in that
// file, so a renamed or deleted test cannot silently retire the pin.
var seedMacroPinnedElsewhere = map[string]string{
	"BUY_RANK":             "metric_macros_profile_test.go",
	"CLUTCH_STAT":          "metric_macro_batch3_test.go",
	"CONST":                "metric_constants_test.go",
	"FOLD_PIVOT":           "metric_macro_batch3_test.go",
	"LIVE_EVENT":           "metric_macro_batch1_test.go",
	"NOT_SAME_SIDE":        "metric_macros_profile_test.go",
	"PLAYER_FOLD_JOIN":     "metric_macro_batch1_test.go",
	"PROFILE_WINDOW_LIMIT": "metric_macros_profile_test.go",
	"ROLLUP_CLOSE":         "metric_macro_batch3_test.go",
	"ROLLUP_OPEN":          "metric_macro_batch3_test.go",
	"SIDE_CLASS_JOIN":      "metric_macro_batch4_test.go",
	"SIDE_JOIN":            "metric_macro_batch1_test.go",
	"TEAM_FREE":            "metric_macro_batch1_test.go",
}

// seedMacroNotExactYet is the honest residual: macros of seed_macros.go
// whose expansion no test pins byte for byte (they are expanded somewhere —
// a builtin's run form, a contains-assertion — but nothing compares the
// text). Each entry says why it is not spelled here: the expansion is a
// builder's whole body (the clutch and alive CTEs are kilobytes of SQL
// generated from their templates), a data list (the weapon key pairs), or a
// kind table's generated body (the zone counts). Promote an entry to
// seedMacroExact when its text can be hand-written and reviewed; adding a
// macro to this map is a deliberate act, never a default.
var seedMacroNotExactYet = map[string]string{
	"ALIVE_SET":               "expands to the alive-body builder's whole kilobyte-scale CTE text",
	"CLUTCH_SET":              "expands to the clutch-body builder's whole multi-kilobyte CTE text",
	"DAMAGE_SET":              "expands to the counted-damage builder's whole CTE pair",
	"DIM_RATE_ZERO_FILL":      "expands to the per-dim rate builder's whole statement",
	"FLASH_SET":               "expands to the flash-pair builder's whole CTE text",
	"KILLS_SET":               "expands to the counted-kill builder's whole CTE text over a set",
	"MAP_DIM_SUM":             "expands to the map-pool builder's whole statement",
	"PROFILE_BASELINE_SET":    "expands to the baseline-set builder's whole statement",
	"PROFILE_STYLE_FOLD_CTES": "expands to three whole CTE bodies (kill, damage, inventory)",
	"PROFILE_WINDOW_SET":      "expands to the window-set builder's whole statement",
	"TEAM_CLASS_WIN":          "expands to a whole rollup statement built from the shared fragments",
	"TEAM_ROUND_UTIL":         "expands to a whole team-by-round statement built from the shared fragments",
	"UNUSED_UTIL_FOLD":        "expands to a whole join built from the kill CTE, a price constant and a fold join",
	"WEAPON_KEY_VALUES":       "expands to the full display-name/weapon-key VALUES list of models.WeaponDataKeys",
	"ZSCORE":                  "expands to a whole z-score statement over three CTEs",
	"ZONE_COUNT":              "expands to a whole per-zone statement generated from the zone kind table",
	"ZONE_TOTAL":              "expands to a whole per-zone statement generated from the zone kind table",
}

// TestEverySeedMacroOfTheSeedFileIsPinned pins the macro catalogue of
// seed_macros.go three ways: the exact expansions above really expand to
// their expectation; every name the source spells is classified exactly
// once (pinned here, pinned exactly in another macro test, or an explicitly
// reasoned residual); and no name is classified twice. A macro added to
// seed_macros.go fails until it is classified, and a name claimed to be
// pinned elsewhere must still be spelled in the file named.
func TestEverySeedMacroOfTheSeedFileIsPinned(t *testing.T) {
	names := seedMacroNamesInSource(t)

	classified := map[string]string{}
	mark := func(name, where string) {
		if prev, dup := classified[name]; dup {
			t.Errorf("macro %s is classified twice (%s and %s)", name, prev, where)
			return
		}
		classified[name] = where
	}
	for _, e := range seedMacroExact {
		mark(e.name, "seedMacroExact")
	}
	for name, file := range seedMacroPinnedElsewhere {
		mark(name, "seedMacroPinnedElsewhere")
		b, err := os.ReadFile(file)
		if err != nil {
			t.Errorf("macro %s claims an exact pin in %s: %v", name, file, err)
			continue
		}
		if !strings.Contains(string(b), "{{"+name) {
			t.Errorf("macro %s claims an exact pin in %s, but no {{%s… appears there", name, file, name)
		}
	}
	for name := range seedMacroNotExactYet {
		mark(name, "seedMacroNotExactYet")
	}

	for _, name := range names {
		if _, ok := classified[name]; !ok {
			t.Errorf("macro %s is spelled in seed_macros.go but classified nowhere — add it to seedMacroExact, seedMacroPinnedElsewhere or seedMacroNotExactYet (with a reason)", name)
		}
	}
	for name := range classified {
		found := false
		for _, n := range names {
			if n == name {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("classification names macro %s, which seed_macros.go does not spell", name)
		}
	}
	if len(names) != len(seedMacroExact)+len(seedMacroPinnedElsewhere)+len(seedMacroNotExactYet) {
		t.Errorf("source spells %d macros, classifications hold %d entries", len(names),
			len(seedMacroExact)+len(seedMacroPinnedElsewhere)+len(seedMacroNotExactYet))
	}

	for _, e := range seedMacroExact {
		got, err := ExpandMetricMacros(e.macro)
		if err != nil {
			t.Errorf("expand %s: %v", e.macro, err)
			continue
		}
		if got != e.raw {
			at := 0
			for at < len(got) && at < len(e.raw) && got[at] == e.raw[at] {
				at++
			}
			t.Errorf("macro %s diverges at byte %d\ngot:  %s\nwant: %s", e.name, at, macroWindow(got, at), macroWindow(e.raw, at))
		}
	}
}

// window is ±60 bytes around an offset, for a failure a reader can act on
// without dumping a whole statement.
func macroWindow(s string, at int) string {
	const half = 60
	lo, hi := at-half, at+half
	if lo < 0 {
		lo = 0
	}
	if hi > len(s) {
		hi = len(s)
	}
	return "…" + s[lo:hi] + "…"
}
