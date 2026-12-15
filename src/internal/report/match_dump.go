package report

import (
	"errors"
	"fmt"
	"sort"
	"strconv"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// The Match dump: a Markdown copy of what the Match view shows by default, in
// the view's tab order (owner ruling: "we're basically just copying whatever
// the match/profile views show"). Tabs are headings, sub-tabs are subheadings,
// each panel is a table. The Positioning tab (the heatmaps), the Reports tab
// and the charts (the economy curve, the round grid) are not in the dump.
//
// Every value is a Go read: the roster (store.GetMatchRoster — SQL_ROSTER's
// NAME order; a count computed in a store query at read is a statistic, and
// counts are metrics), the scoreboard, rounds, economy, clutches, utility and
// kill tags (store.GetScoreboard, GetRounds, GetEconomy, ClutchRows,
// GetUtility, GetKillTags), and the match-grain metric rows
// (store.GetMetricValuesForMatch, one read for the whole dump).
//
// Ordering ports the view's rules: the roster in the default order (kills,
// then name — the stored match_kills metric, the same sort MatchRosters.svelte
// applies to SQL_ROSTER), the top players by the summed favourable z-scores,
// ADR as the tie-break; the scoreboard by kills, then the roster order; the
// rosters, duels, trades and aim in roster order within each team block (CT,
// T, then any player with no side).

// matchZ is one top-player card's favourable z-score and the base metric it
// shows (MatchOverview.svelte Z_METRICS).
type matchZ struct{ z, metric, format string }

var matchOverviewZ = []matchZ{
	{"match_kpr_z", "match_kpr", "float2"},
	{"match_dpr_fz", "match_dpr", "float2"},
	{"match_apr_z", "match_apr", "float2"},
	{"match_adr_z", "match_adr", "float1"},
	{"match_kast_z", "match_kast", "percent"},
	{"match_opening_success_z", "match_opening_success_rate", "percent"},
	{"match_trade_rate_z", "match_trade_rate", "percent"},
	{"match_clutch_wins_z", "match_clutch_wins", "int"},
}

// matchTopPlayers and matchFavourable are the Overview's card counts.
const (
	matchTopPlayers = 5
	matchFavourable = 2
)

// matchScoreCol is one Scoreboard column: its metric, its header and format.
type matchScoreCol struct{ metric, label, format string }

// matchScoreboardCols are the Scoreboard columns in the view's order
// (SCOREBOARD_COLUMNS in MatchScoreboard.svelte).
var matchScoreboardCols = []matchScoreCol{
	{"match_kills", "Kills", "int"},
	{"match_deaths", "Deaths", "int"},
	{"match_assists", "Assists", "int"},
	{"match_total_damage", "Damage", "int"},
	{"match_util_dmg", "Utility damage", "int"},
	{"match_adr", "ADR", "float1"},
	{"match_kast", "KAST %", "percent"},
	{"match_hs_pct", "HS %", "percent"},
	{"match_kd", "K/D", "float2"},
	{"match_kda", "KDA", "float2"},
	{"match_plus_minus", "+/-", "signed"},
	{"match_two_k", "2K", "int"},
	{"match_three_k", "3K", "int"},
	{"match_four_k", "4K", "int"},
	{"match_five_k", "5K", "int"},
	{"match_entry_rate", "Entry rate", "percent"},
	{"match_entry_kills", "Entry kills", "int"},
	{"match_entry_deaths", "Entry deaths", "int"},
	{"match_entry_plus_minus", "Entry +/-", "int"},
	{"match_trade_kills", "Trade kills", "int"},
	{"match_best_streak", "Best streak", "int"},
}

// matchTradeCols are the Trades columns (CombatTrades.svelte COLUMNS).
var matchTradeCols = []matchScoreCol{
	{"match_trade_opps", "Trade opportunities", "int"},
	{"match_trade_kills", "Trade kills", "int"},
	{"match_trade_rate", "Trade %", "percent"},
	{"match_trade_attempt_rate", "Attempt %", "percent"},
	{"match_traded_deaths", "Traded deaths", "int"},
	{"match_trade_rate_deaths", "Traded death %", "percent"},
	{"match_trade_involvement_per_round", "Involvement per round", "float2"},
}

// matchOpeningCols are the Openings columns (CombatDuels.svelte RATES).
var matchOpeningCols = []matchScoreCol{
	{"match_opening_attempt_pct", "Attempt %", "percent"},
	{"match_opening_success_rate", "Success %", "percent"},
	{"match_opening_death_rate", "Death %", "percent"},
	{"match_opening_traded_death_rate", "Traded death %", "percent"},
}

// matchAimCols are the Aim encounters columns (MatchAim.svelte COLUMNS).
var matchAimCols = []matchScoreCol{
	{"match_aim_engagements", "Engagements", "int"},
	{"match_aim_ttd_ms", "Time to damage (ms)", "int"},
	{"match_aim_ttk_ms", "Time to kill (ms)", "int"},
	{"match_aim_ttfs_ms", "Time to first shot (ms)", "int"},
	{"match_aim_crosshair_median_deg", "Crosshair (°)", "float1"},
	{"match_aim_accuracy", "Accuracy %", "percent"},
	{"match_counter_strafe_rate", "Counter-strafe %", "percent"},
	{"match_aim_spray_accuracy", "Spray accuracy %", "percent"},
	{"match_aim_spotted_accuracy", "Spotted accuracy %", "percent"},
	{"match_aim_spotted_head_accuracy", "Spotted head accuracy %", "percent"},
}

// matchWeaponCols are the Aim weapons columns (MatchAim.svelte WEAPON_COLUMNS),
// each a per-weapon row (the dim is the weapon).
var matchWeaponCols = []matchScoreCol{
	{"match_weapon_damage", "Damage", "int"},
	{"match_weapon_dpr", "Damage per round", "float1"},
	{"match_weapon_kills", "Kills", "int"},
	{"match_weapon_headshots", "Headshots", "int"},
	{"match_weapon_hs_pct", "HS %", "percent"},
	{"match_weapon_shots", "Shots", "int"},
	{"match_weapon_hits", "Hits", "int"},
	{"match_weapon_accuracy", "Accuracy %", "percent"},
	{"match_weapon_head_accuracy", "Head accuracy %", "percent"},
	{"match_aim_ttd_ms_by_weapon", "Time to damage (ms)", "int"},
	{"match_aim_ttk_ms_by_weapon", "Time to kill (ms)", "int"},
}

// matchUtilitySummary are the Utility summary rows (UtilSummary.svelte): the
// per-player metrics, grouped as the view groups them.
var matchUtilitySummary = []struct {
	group string
	cols  []matchScoreCol
}{
	{"Thrown", []matchScoreCol{
		{"match_flashes_thrown", "Flashes thrown", "int"},
		{"match_smokes_thrown", "Smokes thrown", "int"},
		{"match_he_thrown", "HE thrown", "int"},
		{"match_molotovs_thrown", "Fire thrown", "int"},
		{"match_decoys_thrown", "Decoys thrown", "int"},
		{"match_util_nades", "Grenades thrown", "int"},
	}},
	{"Effect", []matchScoreCol{
		{"match_flash_success_rate", "Flash success %", "percent"},
		{"match_enemies_blinded_per_flash", "Enemies blinded per flash", "float2"},
		{"match_enemy_blind_time_per_flash", "Blind time per flash", "float2"},
		{"match_blind_kills", "Blind kills", "int"},
		{"match_flash_assists", "Flash assists", "int"},
		{"match_he_damage_per_he", "HE damage per HE", "float1"},
		{"match_util_dmg", "Utility damage dealt", "int"},
		{"match_util_flash_ms", "Blind time (ms)", "int"},
		{"match_flashed_times", "Times flashed", "int"},
	}},
	{"Waste", []matchScoreCol{
		{"match_unused_smoke_total", "Unused smoke", "currency"},
		{"match_unused_he_total", "Unused HE", "currency"},
		{"match_unused_molotov_total", "Unused molotov", "currency"},
		{"match_unused_incendiary_total", "Unused incendiary", "currency"},
		{"match_unused_decoy_total", "Unused decoy", "currency"},
		{"match_unused_utility_total", "Unused utility", "currency"},
	}},
}

// matchTeamUtility are the team-grain utility rows (CT and T columns).
var matchTeamUtility = []matchScoreCol{
	{"team_flashes", "Teammates blinded", "int"},
	{"team_flash_time", "Teammate blind time (ms)", "int"},
}

// matchBuyClasses are the Economy buy-class rows (EconCards.svelte BUY_CARDS).
var matchBuyClasses = []struct{ dim, label string }{
	{"pistol", "Pistol"},
	{"eco", "Eco"},
	{"hero", "Hero"},
	{"force", "Force"},
	{"full", "Full buy"},
}

// matchRosterSides is the team order of every per-team block (teamBlocks).
var matchRosterSides = []string{"ct", "t", ""}

// matchReadNames is every metric the Match dump reads, once.
func matchReadNames() []string {
	var out []string
	for _, z := range matchOverviewZ {
		out = append(out, z.z, z.metric)
	}
	out = append(out, "match_overview_score", "match_overview_fav", "match_adr", "match_kills", "match_deaths", "match_assists")
	for _, c := range matchScoreboardCols {
		out = append(out, c.metric)
	}
	out = append(out, "match_round_score", "team_buy_class_win_rate")
	for _, c := range matchTradeCols {
		out = append(out, c.metric)
	}
	for _, c := range matchOpeningCols {
		out = append(out, c.metric)
	}
	out = append(out, "match_kill_matrix", "team_clutch_wins", "team_clutch_situations", "team_clutch_win_rate")
	for _, c := range matchAimCols {
		out = append(out, c.metric)
	}
	for _, c := range matchWeaponCols {
		out = append(out, c.metric)
	}
	for _, g := range matchUtilitySummary {
		for _, c := range g.cols {
			out = append(out, c.metric)
		}
	}
	for _, c := range matchTeamUtility {
		out = append(out, c.metric)
	}
	return out
}

// matchPlayer is one roster entry: identity and final side.
type matchPlayer struct {
	steam, name, side string
}

// matchBlock is one team block of a per-player table: its side, its label
// and its players in roster order.
type matchBlock struct {
	side, label string
	players     []matchPlayer
}

// orderRosterByKills sorts the roster into the view's default order (kills,
// then name): the stored match_kills metric descending, a player with no stored
// value last (sortRows' missing-value rule), the incoming name order breaking
// ties — MatchRosters.svelte does the same over SQL_ROSTER's name order with
// sortRows([{key:'match_kills', desc:true}]). A stable sort keeps that name
// order for the ties and for the value-less tail, so the rows a metric read
// cannot rank sit in name order, never in an arbitrary one.
func orderRosterByKills(players []matchPlayer, m *metricSet) {
	sort.SliceStable(players, func(i, j int) bool {
		vi, oi := m.value("match_kills", players[i].steam, "")
		vj, oj := m.value("match_kills", players[j].steam, "")
		if !oi || !oj {
			return oi && !oj // a missing value sorts last in both directions
		}
		return vi > vj
	})
}

// matchBlocks groups the roster into the team blocks CT, T, then any player with
// no side. A block with no player is left out.
func matchBlocks(roster []matchPlayer, ctName, tName string) []matchBlock {
	var out []matchBlock
	for _, side := range matchRosterSides {
		var ps []matchPlayer
		for _, p := range roster {
			if side == "" && (p.side == "ct" || p.side == "t") {
				continue
			}
			if side != "" && p.side != side {
				continue
			}
			ps = append(ps, p)
		}
		if len(ps) == 0 {
			continue
		}
		label := "Other"
		switch side {
		case "ct":
			label = ctName
		case "t":
			label = tName
		}
		out = append(out, matchBlock{side: side, label: label, players: ps})
	}
	return out
}

// teamNameOfKey is the display name of a team key ('ct' or 't') for a match.
func teamNameOfKey(key, ctName, tName string) string {
	if key == "ct" {
		return ctName
	}
	return tName
}

// buildMatchSections assembles the Match dump's section list from the store.
// rep carries the match's identity, rounds, economy, clutches and utility as
// BuildMatchData read them.
func buildMatchSections(st *store.Store, rep *MatchReport) ([]Section, error) {
	matchID := rep.Match.ID
	roster, err := st.GetMatchRoster(matchID)
	if err != nil {
		return nil, err
	}
	m, err := readMatchMetrics(st, matchID, matchReadNames())
	if err != nil {
		return nil, err
	}
	players := make([]matchPlayer, 0, len(roster))
	for _, r := range roster {
		players = append(players, matchPlayer{steam: r.SteamID, name: r.Name, side: r.Side})
	}
	// The view's default roster order (kills, then name): the stored
	// match_kills metric, descending, a player with no stored row last, the
	// roster's own name order breaking ties — the same rule MatchRosters.svelte
	// applies to SQL_ROSTER with sortRows([{key:'match_kills', desc:true}]).
	orderRosterByKills(players, m)
	nameOf := map[string]string{}
	for _, p := range players {
		nameOf[p.steam] = p.name
	}
	blocks := matchBlocks(players, rep.CTName, rep.TName)

	var out []Section
	out = append(out, overviewSections(m, players, rep)...)
	out = append(out, scoreboardSections(m, blocks, rep)...)
	kills, err := roundKillCells(st, matchID, rep.Rounds)
	if err != nil {
		return nil, err
	}
	out = append(out, roundsSection(m, kills, rep))

	// Economy: the buy-class table and the rounds table.
	out = append(out, headingSec(2, "Economy"))
	out = append(out, buyClassTable(m, rep))
	out = append(out, economyRoundsTable(rep))

	// Combat: kill tags, openings, trades, duels, clutches.
	out = append(out, headingSec(2, "Combat"))
	kt, err := killTagsTable(st, rep)
	if err != nil {
		return nil, err
	}
	out = append(out, kt)
	out = append(out, headingSec(3, "Openings"))
	out = append(out, perPlayerTable(m, blocks, matchOpeningCols, ""))
	out = append(out, headingSec(3, "Trades"))
	out = append(out, perPlayerTable(m, blocks, matchTradeCols, ""))
	out = append(out, headingSec(3, "Duels"))
	out = append(out, duelsTable(m, players, nameOf))
	out = append(out, headingSec(3, "Clutches"))
	out = append(out, clutchesTable(m, rep))

	// Utility: summary and log.
	out = append(out, headingSec(2, "Utility"))
	out = append(out, headingSec(3, "Summary"))
	out = append(out, utilitySummaryTable(m, blocks))
	out = append(out, teamUtilityTable(m, rep))
	out = append(out, headingSec(3, "Log"))
	out = append(out, utilityLogTable(rep))

	// Aim: encounters, weapons.
	out = append(out, headingSec(2, "Aim"))
	out = append(out, headingSec(3, "Encounters"))
	out = append(out, perPlayerTable(m, blocks, matchAimCols, ""))
	out = append(out, headingSec(3, "Weapons"))
	out = append(out, weaponsTable(m, blocks))
	return out, nil
}

// overviewSections is the Overview tab: the top players (cards as a table) and
// the rosters (per team, with the K, D, A and ADR columns).
func overviewSections(m *metricSet, players []matchPlayer, rep *MatchReport) []Section {
	out := []Section{headingSec(2, "Overview")}
	out = append(out, headingSec(3, "Top players"))

	// The score (match_overview_score: the sum of the stored z-scores) and the favourable stats
	// (match_overview_fav: one row per z-score above zero, dim = the z metric) are stored metrics;
	// this section only ranks and labels them.
	type cand struct {
		p     matchPlayer
		score float64
		adr   float64
		adrO  bool
	}
	var cands []cand
	for _, p := range players {
		score, ok := m.value("match_overview_score", p.steam, "")
		if !ok {
			continue
		}
		adr, adrOK := m.value("match_adr", p.steam, "")
		cands = append(cands, cand{p: p, score: score, adr: adr, adrO: adrOK})
	}
	idx := rankIndexes(len(cands), []rankKey{
		{desc: true, num: func(i int) (float64, bool) { return cands[i].score, true }},
		{desc: true, num: func(i int) (float64, bool) { return cands[i].adr, cands[i].adrO }},
	})
	var top [][]string
	for _, i := range idx {
		if len(top) >= matchTopPlayers {
			break
		}
		c := cands[i]
		// The two favourable metrics with the largest z-score (a z of zero or below is not favourable).
		type fav struct {
			z     float64
			label string
		}
		var favs []fav
		for _, z := range matchOverviewZ {
			v, ok := m.value("match_overview_fav", c.p.steam, z.z)
			if !ok {
				continue
			}
			favs = append(favs, fav{z: v, label: m.title(z.metric) + " " + m.cellAs(z.metric, c.p.steam, "", z.format)})
		}
		fi := rankIndexes(len(favs), []rankKey{{desc: true, num: func(j int) (float64, bool) { return favs[j].z, true }}})
		cells := []string{c.p.name, teamNameOfKey(c.p.side, rep.CTName, rep.TName), "", ""}
		for k := 0; k < matchFavourable && k < len(fi); k++ {
			cells[2+k] = favs[fi[k]].label
		}
		top = append(top, mdRow(cells...))
	}
	out = append(out, tableSec(0, "", []string{"Player", "Team", "Favourable", "Favourable"}, top))

	out = append(out, headingSec(3, "Rosters"))
	blocks := matchBlocks(players, rep.CTName, rep.TName)
	stat := []matchScoreCol{
		{"match_kills", "Kills", "int"},
		{"match_deaths", "Deaths", "int"},
		{"match_assists", "Assists", "int"},
		{"match_adr", "ADR", "float1"},
	}
	for _, b := range blocks {
		var rows [][]string
		for _, p := range b.players {
			row := []string{p.name}
			for _, c := range stat {
				row = append(row, m.cellAs(c.metric, p.steam, "", c.format))
			}
			rows = append(rows, mdRow(row...))
		}
		out = append(out, tableSec(4, b.label, []string{"Player", "Kills", "Deaths", "Assists", "ADR"}, rows))
	}
	return out
}

// scoreboardSections is the Scoreboard tab: one table per team block, the
// players by kills (most first), ties in roster order.
func scoreboardSections(m *metricSet, blocks []matchBlock, rep *MatchReport) []Section {
	out := []Section{headingSec(2, "Scoreboard")}
	header := []string{"Player"}
	for _, c := range matchScoreboardCols {
		header = append(header, c.label)
	}
	for _, b := range blocks {
		kills := func(i int) (float64, bool) { return m.value("match_kills", b.players[i].steam, "") }
		idx := rankIndexes(len(b.players), []rankKey{{desc: true, num: kills}})
		var rows [][]string
		for _, i := range idx {
			p := b.players[i]
			row := []string{p.name}
			for _, c := range matchScoreboardCols {
				row = append(row, m.cellAs(c.metric, p.steam, "", c.format))
			}
			rows = append(rows, mdRow(row...))
		}
		out = append(out, tableSec(3, b.label, header, rows))
	}
	return out
}

// roundKillCells is the Rounds table's Kills column: the stored
// round_counted_kills value of every COUNTED round of this match — the CREDITED
// kill count, read through the metric's own unit (one read per round, the same
// unit the tab reads), keyed by round number. A legacy pre-match row (number <
// 1) has no unit and is not read, and a round with no fresh row is absent: both
// keep the honest dash, never a fabricated 0 (Q8), and a stored 0 stays 0.
// A catalog without the definition leaves every cell at the dash (the same
// honest-empty contract reportMetricSeeds gives a missing seed).
func roundKillCells(st *store.Store, matchID int64, rounds []models.RoundRow) (map[int64]string, error) {
	def, err := st.GetMetricByName("round_counted_kills")
	if errors.Is(err, store.ErrNotFound) {
		return map[int64]string{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("couldn't resolve the round kill count: %w", err)
	}
	out := make(map[int64]string, len(rounds))
	for _, r := range rounds {
		if r.Number < 1 {
			continue // a round that never played has no metric unit
		}
		values, err := st.GetMetricValuesForRound(matchID, int64(r.Number), []int64{def.ID})
		if err != nil {
			return nil, fmt.Errorf("couldn't load the kill count of round %d: %w", r.Number, err)
		}
		for _, v := range values {
			if v.MetricID != def.ID || v.Value == nil {
				continue // NULL is no data (ruling 23): the dash, never 0
			}
			out[int64(r.Number)] = reportCell(*v.Value, def.Format)
		}
	}
	return out, nil
}

// roundsSection is the Rounds tab's table: one row per round, in round order.
// The winning team is the team that won the round (the side it won on, mapped
// through the side switches of the match), the score is the round's stored
// team scores, and the kill count is roundKillCells' stored metric value.
func roundsSection(m *metricSet, kills map[int64]string, rep *MatchReport) Section {
	var rows [][]string
	for _, r := range rep.Rounds {
		winner := reportCellDash
		if r.WinnerTeam != "" {
			winner = teamNameOfKey(r.WinnerTeam, rep.CTName, rep.TName)
		}
		mvp := orDash(r.MVPName)
		first := reportCellDash
		if r.FirstKillName != "" && r.FirstDeathName != "" {
			first = r.FirstKillName + " killed " + r.FirstDeathName
		}
		score := reportCellDash
		ct := m.cellAs("match_round_score", "ct", strconv.Itoa(r.Number), "int")
		t := m.cellAs("match_round_score", "t", strconv.Itoa(r.Number), "int")
		if ct != reportCellDash && t != reportCellDash {
			score = ct + "–" + t
		}
		rows = append(rows, mdRow(
			strconv.Itoa(r.Number), winner, orDash(r.Reason), fmtSeconds(r.DurationS), orDash(r.BombSite),
			mvp, first, cellOrDash(kills[int64(r.Number)]), score,
		))
	}
	// The score cell is team-ordered: the first number is the team that finished CT (CTName),
	// the second the team that finished T (TName), the same order as the Buy classes table.
	scoreHead := "Score (" + rep.CTName + "–" + rep.TName + ")"
	return tableSec(2, "Rounds", []string{"Round", "Winner", "Reason", "Duration", "Site", "MVP", "First blood", "Kills", scoreHead}, rows)
}

// cellOrDash is a metric cell's stored text, the view's DASH when the round has
// none (the missing row, not a zero).
func cellOrDash(s string) string {
	if s == "" {
		return reportCellDash
	}
	return s
}

// orDash is the view's DASH for an empty text cell.
func orDash(s string) string {
	if s == "" {
		return reportCellDash
	}
	return s
}

// fmtSeconds is a duration as m:ss.
func fmtSeconds(s float64) string {
	total := int(s + 0.5)
	return fmt.Sprintf("%d:%02d", total/60, total%60)
}

// buyClassTable is the Economy overview's buy-class rows: each team's stored
// round win rate in the class.
func buyClassTable(m *metricSet, rep *MatchReport) Section {
	var rows [][]string
	for _, c := range matchBuyClasses {
		if !m.hasDim(c.dim, "team_buy_class_win_rate") {
			continue
		}
		rows = append(rows, mdRow(c.label,
			m.cell("team_buy_class_win_rate", "ct", c.dim),
			m.cell("team_buy_class_win_rate", "t", c.dim)))
	}
	return tableSec(3, "Buy classes", []string{"Buy class", rep.CTName + " win %", rep.TName + " win %"}, rows)
}

// economyRoundsTable is the Economy rounds table: each round's buy classes,
// equipment and loss bonuses, with the winning team.
func economyRoundsTable(rep *MatchReport) Section {
	var rows [][]string
	for _, e := range rep.Economy {
		winner := reportCellDash
		for _, r := range rep.Rounds {
			if r.Number == e.Round {
				if r.WinnerTeam != "" {
					winner = teamNameOfKey(r.WinnerTeam, rep.CTName, rep.TName)
				}
				break
			}
		}
		rows = append(rows, mdRow(
			strconv.Itoa(e.Round), winner,
			orDash(e.ClassCT), orDash(e.ClassT),
			strconv.Itoa(e.EquipCT), strconv.Itoa(e.EquipT),
			optInt(e.LossBonusCT), optInt(e.LossBonusT),
		))
	}
	return tableSec(3, "Rounds", []string{"Round", "Winner", "CT buy", "T buy", "CT equip", "T equip", "CT loss bonus", "T loss bonus"}, rows)
}

// killTagsTable is the Combat tab's kill tags: each tagged kill with its round
// time (round-relative, m:ss), kind, killer, victim and distance.
func killTagsTable(st *store.Store, rep *MatchReport) (Section, error) {
	tags, _, err := st.GetKillTags(rep.Match.ID, "")
	if err != nil {
		return Section{}, err
	}
	starts := map[int]int{}
	for _, r := range rep.Rounds {
		starts[r.Number] = r.StartTick
	}
	var rows [][]string
	for _, t := range tags {
		clock := reportCellDash
		if rate := rep.Match.TickRate; rate > 0 {
			if start, ok := starts[t.Round]; ok && t.Tick >= start {
				clock = fmtSeconds(float64(t.Tick-start) / rate)
			}
		}
		rows = append(rows, mdRow(
			strconv.Itoa(t.Round), clock, t.Kind, orDash(t.AName), orDash(t.BName),
			strconv.FormatFloat(t.Distance, 'f', 0, 64),
		))
	}
	return tableSec(3, "Kill tags", []string{"Round", "Time", "Kind", "Killer", "Victim", "Distance"}, rows), nil
}

// perPlayerTable is one row per player, in team-block order, with the given
// metric columns (formatted as the view formats them). prefix is a leading
// column text (” for none).
func perPlayerTable(m *metricSet, blocks []matchBlock, cols []matchScoreCol, prefix string) Section {
	header := []string{"Player"}
	for _, c := range cols {
		header = append(header, c.label)
	}
	var rows [][]string
	for _, b := range blocks {
		for _, p := range b.players {
			row := []string{p.name}
			for _, c := range cols {
				row = append(row, m.cellAs(c.metric, p.steam, "", c.format))
			}
			rows = append(rows, mdRow(row...))
		}
	}
	return tableSec(0, "", header, rows)
}

// duelsTable is the Duels matrix: the kill matrix (killer by victim, the
// stored dim), with each killer's kills and each victim's deaths.
func duelsTable(m *metricSet, players []matchPlayer, nameOf map[string]string) Section {
	header := []string{`Killer \ Victim`}
	for _, v := range players {
		header = append(header, v.name)
	}
	header = append(header, "Kills")
	var rows [][]string
	for _, k := range players {
		row := []string{k.name}
		for _, v := range players {
			row = append(row, m.cellAs("match_kill_matrix", k.steam, v.steam, "int"))
		}
		row = append(row, m.cellAs("match_kills", k.steam, "", "int"))
		rows = append(rows, mdRow(row...))
	}
	foot := []string{"Deaths"}
	for _, v := range players {
		foot = append(foot, m.cellAs("match_deaths", v.steam, "", "int"))
	}
	foot = append(foot, "")
	rows = append(rows, mdRow(foot...))
	return tableSec(0, "", header, rows)
}

// clutchesTable is the Clutches table: one row per clutch situation, with its
// player, size, outcome, bomb state and equipment. The view draws no team
// totals, so the table has none.
func clutchesTable(m *metricSet, rep *MatchReport) Section {
	var rows [][]string
	for _, c := range rep.Clutches {
		outcome := "Lost"
		if c.Won {
			outcome = "Won"
		}
		rows = append(rows, mdRow(
			strconv.Itoa(c.Round), c.Name, fmt.Sprintf("1v%d", c.Size), outcome,
			orDash(c.BombState), strconv.Itoa(c.Equip),
		))
	}
	out := tableSec(0, "", []string{"Round", "Player", "Size", "Outcome", "Bomb", "Equip"}, rows)
	return out
}

// utilitySummaryTable is the Utility summary: one row per metric, one column
// per player (team-block order), as the view draws it; team-grain rows follow
// in a CT and T table.
func utilitySummaryTable(m *metricSet, blocks []matchBlock) Section {
	var header []string
	header = append(header, "Metric")
	var cols []matchPlayer
	for _, b := range blocks {
		for _, p := range b.players {
			cols = append(cols, p)
			header = append(header, p.name)
		}
	}
	var rows [][]string
	for _, g := range matchUtilitySummary {
		for _, c := range g.cols {
			row := []string{g.group + ": " + c.label}
			for _, p := range cols {
				row = append(row, m.cellAs(c.metric, p.steam, "", c.format))
			}
			rows = append(rows, mdRow(row...))
		}
	}
	return tableSec(0, "", header, rows)
}

// utilityLogTable is the Utility log: each utility event in order, with the
// throw's tick and the thrower.
func utilityLogTable(rep *MatchReport) Section {
	var rows [][]string
	for _, u := range rep.Utility {
		tick := u.EffectiveTick()
		rows = append(rows, mdRow(
			strconv.Itoa(u.Seq), strconv.Itoa(tick), orDash(u.ThrowerName), u.Kind,
			strconv.Itoa(u.Damage), strconv.Itoa(u.FlashMs), orDash(u.Site),
		))
	}
	return tableSec(0, "", []string{"Seq", "Tick", "Thrower", "Kind", "Damage", "Flash ms", "Site"}, rows)
}

// weaponsTable is the Aim weapons table: one row per player and weapon, the
// weapons in name order within each player.
func weaponsTable(m *metricSet, blocks []matchBlock) Section {
	header := []string{"Player", "Weapon"}
	var names []string
	for _, c := range matchWeaponCols {
		header = append(header, c.label)
		names = append(names, c.metric)
	}
	weapons := m.weaponDims(names...)
	var rows [][]string
	for _, b := range blocks {
		for _, p := range b.players {
			for _, w := range weapons {
				if _, ok := m.value(matchWeaponCols[0].metric, p.steam, w); !ok {
					continue
				}
				row := []string{p.name, w}
				for _, c := range matchWeaponCols {
					row = append(row, m.cellAs(c.metric, p.steam, w, c.format))
				}
				rows = append(rows, mdRow(row...))
			}
		}
	}
	return tableSec(0, "", header, rows)
}

// teamUtilityTable is the team-grain utility rows: each team's stored value,
// in the CT and T columns.
func teamUtilityTable(m *metricSet, rep *MatchReport) Section {
	var rows [][]string
	for _, c := range matchTeamUtility {
		rows = append(rows, mdRow(c.label, m.cellAs(c.metric, "ct", "", c.format), m.cellAs(c.metric, "t", "", c.format)))
	}
	return tableSec(0, "", []string{"Team metric", rep.CTName, rep.TName}, rows)
}

// optInt renders a stored nullable integer; "-" when it was never stored.
func optInt(p *int) string {
	if p == nil {
		return reportCellDash
	}
	return strconv.Itoa(*p)
}
