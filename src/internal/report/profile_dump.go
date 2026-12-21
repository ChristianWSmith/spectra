package report

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// The Profile dump: a Markdown copy of what the Profile view shows by default
// (owner ruling: "we're basically just copying whatever the match/profile
// views show"). Tabs are headings, sub-tabs are subheadings, each panel is a
// table or a summary line. The Reports tab and the charts are not in the dump,
// and neither are the heatmaps (Positioning). Every value is a Go read: the
// career metric rows (store.GetMetricValuesForPlayer), the match rows of a
// history match (store.GetMetricValuesForMatch), and the store reads the
// profile itself uses (GetPlayerHistory, GetProfileClutches, GetPlayerMetricSeries,
// ListPlayers, GetMetricByName, GetMatchSummary).
//
// Labels: a card or stat row takes its metric's catalog title (the same text
// the view falls back to); table headers are the view's own column names.

// careerCard is one headline card of the Overview: its value metric(s) and an
// optional sigma (the spread the view shows after σ) and sample count.
type careerCard struct {
	metrics    []string
	sigma      string
	sample     string
	sampleOne  string
	sampleMany string
}

// profileCareerCards is the Overview's career card set (CareerPanel CELLS), in
// the view's order.
var profileCareerCards = []careerCard{
	{metrics: []string{"career_kpr"}},
	{metrics: []string{"career_dpr"}},
	{metrics: []string{"career_kd"}},
	{metrics: []string{"career_adr", "career_adr_spread_share"}, sigma: "career_adr_sigma"},
	{metrics: []string{"career_win_pct"}},
	{metrics: []string{"career_kast"}},
	{metrics: []string{"career_opening_rate"}, sample: "career_openings", sampleOne: "%s opening", sampleMany: "%s openings"},
	{metrics: []string{"career_clutch_win_rate"}, sample: "career_clutches", sampleOne: "%s clutch", sampleMany: "%s clutches"},
}

// profileAimStats are the Aim panel's stat rows (AimPanel, the non-weapon
// metrics), in the view's order.
var profileAimStats = []string{
	"career_aim_accuracy",
	"career_aim_head_accuracy",
	"career_aim_spotted_accuracy",
	"career_aim_spotted_head_accuracy",
	"career_aim_spray_accuracy",
	"career_aim_ttd_ms",
	"career_aim_ttfs_ms",
	"career_aim_ttk_ms",
	"career_aim_crosshair_median_deg",
	"career_aim_crosshair_spread_deg",
	"career_counter_strafe_rate",
}

// profileWeaponSeeds are the Weapons panel's row seeds: the top rows are
// chosen by them (kills, damage) and the rates are shown.
var profileWeaponSeeds = []string{
	"career_weapon_kills",
	"career_weapon_damage",
	"career_weapon_headshots",
	"career_weapon_hs_pct",
	"career_weapon_shots",
	"career_weapon_hits",
	"career_weapon_accuracy",
}

const profileWeaponHit = "career_weapon_hit_location"

// profileWeaponTop is how many weapons the Weapons table shows (TOP in
// WeaponsPanel.svelte).
const profileWeaponTop = 8

// profileHitGroups are the body hit groups as columns, in the view's order.
var profileHitGroups = []struct{ key, label string }{
	{"Head", "Head"},
	{"Chest", "Chest"},
	{"Stomach", "Stomach"},
	{"LeftArm", "Left arm"},
	{"RightArm", "Right arm"},
	{"LeftLeg", "Left leg"},
	{"RightLeg", "Right leg"},
}

// profilePagedRows is the first page of a paged panel (PAGE in paging.svelte.js).
const profilePagedRows = 10

// profileSideOrder is the Sides panel's rows.
var profileSideOrder = []string{"ct", "t"}

// profileBuyClasses are the Economy panel's buy classes, in the view's order.
var profileBuyClasses = []struct{ dim, label string }{
	{"pistol", "Pistol"},
	{"eco", "Eco"},
	{"hero", "Hero"},
	{"force", "Force"},
	{"full", "Full buy"},
}

// profileRecords are the Records panel's five all-time records; each has a
// companion `_match` row naming the match it was set in.
var profileRecords = []string{
	"career_record_most_kills",
	"career_record_highest_kd",
	"career_record_most_clutch_wins",
	"career_record_longest_win_streak",
	"career_record_opening_success",
}

// profileCareerNames lists every career metric the dump reads.
func profileCareerNames() []string {
	var out []string
	for _, c := range profileCareerCards {
		out = append(out, c.metrics...)
		out = append(out, c.sample)
		if c.sigma != "" {
			out = append(out, c.sigma)
		}
	}
	out = append(out, profileAimStats...)
	out = append(out, "career_aim_ttd_ms_by_weapon", "career_aim_ttk_ms_by_weapon")
	out = append(out, "career_side_rounds", "career_side_win_pct", "career_side_adr", "career_side_apr", "career_side_kast", "career_side_kd", "career_side_kpr", "career_side_dpr")
	out = append(out, profileWeaponSeeds...)
	out = append(out, profileWeaponHit)
	out = append(out, "career_utility_damage_per_round", "career_avg_util_damage", "career_avg_enemies_flashed", "career_avg_flash_assists",
		"career_enemies_blinded_per_flash", "career_enemy_blind_time_per_flash", "career_flash_success_rate", "career_he_damage_per_he",
		"career_team_flash_rate", "career_unused_utility_per_round", "career_unused_utility_value_per_death", "career_utility_enabled_kill_share")
	out = append(out, "career_opening_attempt_pct", "career_opening_death_rate", "career_traded_opening_death_rate")
	out = append(out, "career_trade_rate", "career_trade_attempt_rate", "career_trade_involvement_per_round", "career_trade_kill_share", "career_trade_rate_deaths")
	out = append(out, "career_clutch_situations_by_size", "career_clutch_win_rate_by_size")
	out = append(out, "career_buy_class_rounds", "career_buy_class_win_rate")
	out = append(out, "career_teammate_matches", "career_teammate_match_win_with", "career_teammate_match_win_without")
	out = append(out, "career_matchup_matches", "career_matchup_kd", "career_opponent_match_win_with", "career_opponent_match_win_without")
	out = append(out, "career_map_matches", "career_map_win_pct", "career_map_adr", "career_map_kpr", "career_map_dpr", "career_map_apr", "career_map_kd")
	out = append(out, profileRecords...)
	for _, r := range profileRecords {
		out = append(out, r+"_match")
	}
	return out
}

// buildProfileSections assembles the Profile dump's section list for one
// player from store reads. hist is the player's history (most recent first),
// already read by BuildProfileData.
func buildProfileSections(st *store.Store, steamID string, hist []models.ProfileHistoryRow) ([]Section, error) {
	m, err := readPlayerMetrics(st, steamID, profileCareerNames())
	if err != nil {
		return nil, err
	}
	names := map[string]string{}
	players, err := st.ListPlayers("")
	if err != nil {
		return nil, err
	}
	for _, p := range players {
		names[p.SteamID] = p.Name
	}
	nameOf := func(sid string) string {
		if n := names[sid]; n != "" {
			return n
		}
		return sid
	}

	var out []Section
	// Overview: the career cards, the trend sentence, the sides table.
	out = append(out, headingSec(2, "Overview"))
	out = append(out, headingSec(3, "Career"))
	out = append(out, careerCardTable(m, steamID))
	out = append(out, trendSection(st, m, steamID))
	out = append(out, sidesSection(m, steamID))

	// Aim: Encounters (the aim stats and the by-weapon table), then Weapons.
	out = append(out, headingSec(2, "Aim"))
	out = append(out, headingSec(3, "Encounters"))
	out = append(out, tableSec(0, "", []string{"Stat", "Value"}, m.statRows(steamID, profileAimStats...)))
	out = append(out, aimByWeaponSection(m, steamID))
	out = append(out, headingSec(3, "Weapons"))
	out = append(out, weaponsSection(m, steamID))

	// Utility: the cards.
	out = append(out, headingSec(2, "Utility"))
	out = append(out, tableSec(0, "", []string{"Stat", "Value"}, m.statRows(steamID,
		"career_utility_damage_per_round", "career_avg_util_damage", "career_avg_enemies_flashed", "career_avg_flash_assists",
		"career_enemies_blinded_per_flash", "career_enemy_blind_time_per_flash", "career_flash_success_rate", "career_he_damage_per_he",
		"career_team_flash_rate", "career_unused_utility_per_round", "career_unused_utility_value_per_death", "career_utility_enabled_kill_share")))

	// Combat: Openings (with the per-match table), Trades, Clutches.
	out = append(out, headingSec(2, "Combat"))
	out = append(out, headingSec(3, "Openings"))
	out = append(out, tableSec(0, "", []string{"Stat", "Value"}, m.statRows(steamID,
		"career_opening_attempt_pct", "career_opening_death_rate", "career_traded_opening_death_rate")))
	openings, err := openingsByMatch(st, steamID, hist)
	if err != nil {
		return nil, err
	}
	out = append(out, openings)
	out = append(out, headingSec(3, "Trades"))
	out = append(out, tableSec(0, "", []string{"Stat", "Value"}, m.statRows(steamID,
		"career_trade_rate", "career_trade_attempt_rate", "career_trade_involvement_per_round", "career_trade_kill_share", "career_trade_rate_deaths")))
	out = append(out, headingSec(3, "Clutches"))
	out = append(out, clutchSizeSection(m, steamID))
	clutches, err := clutchSituations(st, steamID)
	if err != nil {
		return nil, err
	}
	out = append(out, clutches)

	// Economy: the buy-class table.
	out = append(out, headingSec(2, "Economy"))
	out = append(out, buyClassSection(m, steamID))

	// Playstyle: Teammates and Opponents (the first page of each).
	out = append(out, headingSec(2, "Playstyle"))
	out = append(out, teammatesSection(m, steamID, nameOf))
	out = append(out, opponentsSection(m, steamID, nameOf))

	// Matches: History, Maps, Records.
	out = append(out, headingSec(2, "Matches"))
	histSec, err := historySection(st, steamID, hist)
	if err != nil {
		return nil, err
	}
	out = append(out, histSec)
	out = append(out, mapsSection(m, steamID))
	recs, err := recordsSection(st, m, steamID)
	if err != nil {
		return nil, err
	}
	out = append(out, recs)
	return out, nil
}

// careerCardTable is the Overview's career cards as Stat | Value | Sample rows.
func careerCardTable(m *metricSet, steamID string) Section {
	var rows [][]string
	for _, c := range profileCareerCards {
		if len(c.metrics) == 0 {
			continue
		}
		if _, ok := m.defs[c.metrics[0]]; !ok {
			continue
		}
		parts := make([]string, 0, len(c.metrics))
		for _, n := range c.metrics {
			if _, ok := m.defs[n]; !ok {
				continue
			}
			parts = append(parts, m.cell(n, steamID, ""))
		}
		value := strings.Join(parts, " · ")
		if c.sigma != "" {
			value = parts[0] + " σ " + m.cell(c.sigma, steamID, "")
			if len(parts) > 1 {
				value += " · " + strings.Join(parts[1:], " · ")
			}
		}
		sample := ""
		if c.sample != "" {
			if n, ok := m.value(c.sample, steamID, ""); ok {
				word := c.sampleMany
				if n == 1 {
					word = c.sampleOne
				}
				sample = fmt.Sprintf(word, reportCell(n, m.format(c.sample)))
			}
		}
		rows = append(rows, mdRow(m.title(c.metrics[0]), value, sample))
	}
	return tableSec(0, "", []string{"Stat", "Value", "Sample"}, rows)
}

// trendSection is the Overview's trend: the one summary sentence of the ADR
// trend over the player's matches (the view's default metric, match_adr).
func trendSection(st *store.Store, m *metricSet, steamID string) Section {
	const title = "Trend"
	def, err := st.GetMetricByName("match_adr")
	if errors.Is(err, store.ErrNotFound) {
		return textSec(3, title, "No trend data.")
	}
	if err != nil {
		return textSec(3, title, "Trend could not be read: "+err.Error())
	}
	series, err := st.GetPlayerMetricSeries(steamID, []int64{def.ID})
	if err != nil {
		return textSec(3, title, "Trend could not be read: "+err.Error())
	}
	if len(series) < 2 {
		return textSec(3, title, "Not enough matches for a trend yet.")
	}
	lo, hi := series[0].Value, series[0].Value
	for _, p := range series {
		if p.Value < lo {
			lo = p.Value
		}
		if p.Value > hi {
			hi = p.Value
		}
	}
	text := fmt.Sprintf("%s trend: %s to %s", m.title("match_adr"),
		reportCell(lo, def.Format), reportCell(hi, def.Format))
	return textSec(3, title, text)
}

// sidesSection is the Sides table: CT and T, with the view's columns.
func sidesSection(m *metricSet, steamID string) Section {
	cols := []string{"career_side_rounds", "career_side_win_pct", "career_side_adr", "career_side_apr", "career_side_kast", "career_side_kd", "career_side_kpr", "career_side_dpr"}
	header := []string{"Side", "Rounds", "Round win %", "ADR", "APR", "KAST %", "K/D", "KPR", "DPR"}
	var rows [][]string
	for _, side := range profileSideOrder {
		if !m.hasDim(side, cols...) {
			continue
		}
		row := []string{strings.ToUpper(side)}
		for _, c := range cols {
			row = append(row, m.cell(c, steamID, side))
		}
		rows = append(rows, mdRow(row...))
	}
	return tableSec(3, "Sides", header, rows)
}

// aimByWeaponSection is the Encounters panel's by-weapon table: time to damage
// and time to kill per weapon.
func aimByWeaponSection(m *metricSet, steamID string) Section {
	const ttd, ttk = "career_aim_ttd_ms_by_weapon", "career_aim_ttk_ms_by_weapon"
	var rows [][]string
	for _, w := range m.weaponDims(ttd, ttk) {
		rows = append(rows, mdRow(w, m.cell(ttd, steamID, w), m.cell(ttk, steamID, w)))
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i][0] < rows[j][0] })
	return tableSec(4, "By weapon", []string{"Weapon", "Time to damage", "Time to kill"}, rows)
}

// weaponsSection is the Weapons table: the top weapons by kills, then damage,
// then name (WeaponsPanel's DEFAULT_SORT), with HS % and accuracy and the hit
// location shares.
func weaponsSection(m *metricSet, steamID string) Section {
	weapons := m.weaponDims(profileWeaponSeeds...)
	kills := func(i int) (float64, bool) { return m.value("career_weapon_kills", steamID, weapons[i]) }
	damage := func(i int) (float64, bool) { return m.value("career_weapon_damage", steamID, weapons[i]) }
	idx := rankIndexes(len(weapons), []rankKey{
		{desc: true, num: kills},
		{desc: true, num: damage},
		{str: func(i int) string { return weapons[i] }},
	})
	if len(idx) > profileWeaponTop {
		idx = idx[:profileWeaponTop]
	}
	header := []string{"Weapon", "HS %", "Accuracy %"}
	for _, g := range profileHitGroups {
		header = append(header, g.label)
	}
	var rows [][]string
	for _, i := range idx {
		w := weapons[i]
		row := []string{w, m.cell("career_weapon_hs_pct", steamID, w), m.cell("career_weapon_accuracy", steamID, w)}
		for _, g := range profileHitGroups {
			row = append(row, m.cell(profileWeaponHit, steamID, w+" · "+g.key))
		}
		rows = append(rows, mdRow(row...))
	}
	return tableSec(0, "", header, rows)
}

// buyClassSection is the Economy table: round win % and rounds per buy class.
func buyClassSection(m *metricSet, steamID string) Section {
	var rows [][]string
	for _, c := range profileBuyClasses {
		if !m.hasDim(c.dim, "career_buy_class_win_rate", "career_buy_class_rounds") {
			continue
		}
		rows = append(rows, mdRow(c.label, m.cell("career_buy_class_win_rate", steamID, c.dim), m.cell("career_buy_class_rounds", steamID, c.dim)))
	}
	return tableSec(0, "", []string{"Buy class", "Round win %", "Rounds"}, rows)
}

// clutchSizeSection is the Clutches table by situation size (1v1 .. 1v5 as the
// stored dims name them).
func clutchSizeSection(m *metricSet, steamID string) Section {
	var rows [][]string
	for _, size := range m.dims("career_clutch_situations_by_size", "career_clutch_win_rate_by_size") {
		rows = append(rows, mdRow(size, m.cell("career_clutch_situations_by_size", steamID, size), m.cell("career_clutch_win_rate_by_size", steamID, size)))
	}
	return tableSec(4, "By size", []string{"Size", "Situations", "Win %"}, rows)
}

// clutchSituations is the first page of the clutch list (GetProfileClutches,
// the most recent first as the store returns them).
func clutchSituations(st *store.Store, steamID string) (Section, error) {
	list, err := st.GetProfileClutches(steamID)
	if err != nil {
		return Section{}, err
	}
	var rows [][]string
	for i, c := range list {
		if i >= profilePagedRows {
			break
		}
		mapName := reportCellDash
		if s, err := st.GetMatchSummary(c.MatchID); err == nil && s.Map != "" {
			mapName = s.Map
		}
		outcome := "Lost"
		if c.Won {
			outcome = "Won"
		}
		rows = append(rows, mdRow(mapName, c.Date, fmtInt(c.Round), fmt.Sprintf("1v%d", c.Size), outcome))
	}
	return tableSec(4, "Situations", []string{"Map", "Date", "Round", "Size", "Outcome"}, rows), nil
}

// openingsByMatch is the Openings panel's per-match table over the first page
// of the history: each match's attempt, success and death rates.
func openingsByMatch(st *store.Store, steamID string, hist []models.ProfileHistoryRow) (Section, error) {
	var rows [][]string
	for i, h := range hist {
		if i >= profilePagedRows {
			break
		}
		mm, err := readMatchMetrics(st, h.MatchID, []string{"match_opening_attempt_pct", "match_opening_success_rate", "match_opening_death_rate"})
		if err != nil {
			return Section{}, err
		}
		rows = append(rows, mdRow(
			h.ExtractedAt.Format("2006-01-02"), h.Map,
			mm.cell("match_opening_attempt_pct", steamID, ""),
			mm.cell("match_opening_success_rate", steamID, ""),
			mm.cell("match_opening_death_rate", steamID, ""),
		))
	}
	return tableSec(4, "By match", []string{"Imported", "Map", "Attempt %", "Success %", "Death %"}, rows), nil
}

// signedCell is a difference of two rates in percentage points, signed.
func signedCell(d float64) string {
	s := reportCell(d, "percent")
	if d > 0 && !strings.HasPrefix(s, "-") {
		s = "+" + s
	}
	return s
}

// teammatesSection is the Teammates table: the first page of partners, the
// most-played first then by name (TeammatesPanel's default order). Difference
// is the match win rate with the partner minus without.
func teammatesSection(m *metricSet, steamID string, nameOf func(string) string) Section {
	const with, without, together = "career_teammate_match_win_with", "career_teammate_match_win_without", "career_teammate_matches"
	dims := m.dims(with, without, together)
	return pairTable(m, steamID, dims, pairCols{title: "Teammates", label: "Teammate", count: together, with: with, without: without}, nameOf)
}

// opponentsSection is the Opponents table: the first page of opponents, the
// most-met first then by name (OpponentsPanel's pick rule).
func opponentsSection(m *metricSet, steamID string, nameOf func(string) string) Section {
	const matches, kd, with, without = "career_matchup_matches", "career_matchup_kd", "career_opponent_match_win_with", "career_opponent_match_win_without"
	dims := m.dims(matches, kd, with, without)
	return pairTable(m, steamID, dims, pairCols{title: "Opponents", label: "Opponent", count: matches, kd: kd, with: with, without: without}, nameOf)
}

// pairCols names the columns of a partner table: the count, an optional K/D,
// and the match win rates with and without the partner.
type pairCols struct {
	title, label, count, kd, with, without string
}

// pairTable builds a partner table (teammates or opponents): partners ordered
// by count (desc) then name, the first page only.
func pairTable(m *metricSet, steamID string, dims []string, c pairCols, nameOf func(string) string) Section {
	label := func(i int) string { return nameOf(dims[i]) }
	idx := rankIndexes(len(dims), []rankKey{
		{desc: true, num: func(i int) (float64, bool) { return m.value(c.count, steamID, dims[i]) }},
		{str: label},
	})
	header := []string{c.label, "Matches"}
	if c.kd != "" {
		header = append(header, "K/D")
	}
	header = append(header, "Match win % with", "Match win % without", "Difference")
	var rows [][]string
	for _, i := range idx {
		if len(rows) >= profilePagedRows {
			break
		}
		d := dims[i]
		row := []string{label(i), m.cell(c.count, steamID, d)}
		if c.kd != "" {
			row = append(row, m.cell(c.kd, steamID, d))
		}
		w, wok := m.value(c.with, steamID, d)
		wo, wook := m.value(c.without, steamID, d)
		diff := reportCellDash
		if wok && wook {
			diff = signedCell(w - wo)
		}
		row = append(row, m.cell(c.with, steamID, d), m.cell(c.without, steamID, d), diff)
		rows = append(rows, mdRow(row...))
	}
	return tableSec(3, c.title, header, rows)
}

// historySection is the History table: the first page of matches, the most
// recent first, with the match-scope K/D, ADR and KAST of each.
func historySection(st *store.Store, steamID string, hist []models.ProfileHistoryRow) (Section, error) {
	var rows [][]string
	for i, h := range hist {
		if i >= profilePagedRows {
			break
		}
		mm, err := readMatchMetrics(st, h.MatchID, []string{"match_kd", "match_adr", "match_kast"})
		if err != nil {
			return Section{}, err
		}
		result := reportCellDash
		if h.Win != nil {
			result = "Loss"
			if *h.Win {
				result = "Win"
			}
		}
		start := h.StartSide
		if start == "" {
			start = reportCellDash
		} else {
			start = strings.ToUpper(start)
		}
		rows = append(rows, mdRow(
			h.ExtractedAt.Format(time.DateOnly), h.Map, result,
			fmt.Sprintf("%d–%d", h.ScoreCT, h.ScoreT), start,
			mm.cell("match_kd", steamID, ""),
			mm.cell("match_adr", steamID, ""),
			mm.cell("match_kast", steamID, ""),
		))
	}
	return tableSec(3, "History", []string{"Imported", "Map", "Result", "Score", "Start", "K/D", "ADR", "KAST %"}, rows), nil
}

// mapsSection is the Maps table: the player's maps, the most played first then
// by name (MapsPanel's order).
func mapsSection(m *metricSet, steamID string) Section {
	cols := []string{"career_map_matches", "career_map_win_pct", "career_map_adr", "career_map_kpr", "career_map_dpr", "career_map_apr", "career_map_kd"}
	dims := m.dims(cols...)
	idx := rankIndexes(len(dims), []rankKey{
		{desc: true, num: func(i int) (float64, bool) { return m.value("career_map_matches", steamID, dims[i]) }},
		{str: func(i int) string { return dims[i] }},
	})
	var rows [][]string
	for _, i := range idx {
		d := dims[i]
		row := []string{d}
		for _, c := range cols {
			row = append(row, m.cell(c, steamID, d))
		}
		rows = append(rows, mdRow(row...))
	}
	return tableSec(3, "Maps", []string{"Map", "Matches", "Round win %", "ADR", "KPR", "DPR", "APR", "K/D"}, rows)
}

// recordsSection is the Records cards: each all-time record's value and the
// match it was set in (its map).
func recordsSection(st *store.Store, m *metricSet, steamID string) (Section, error) {
	var rows [][]string
	for _, r := range profileRecords {
		if _, ok := m.defs[r]; !ok {
			continue
		}
		matchCell := reportCellDash
		if id, ok := m.value(r+"_match", steamID, ""); ok && id > 0 {
			if s, err := st.GetMatchSummary(int64(id)); err == nil && s.Map != "" {
				matchCell = s.Map
			}
		}
		rows = append(rows, mdRow(m.title(r), m.cell(r, steamID, ""), matchCell))
	}
	return tableSec(3, "Records", []string{"Record", "Value", "Match"}, rows), nil
}
