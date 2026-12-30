package store

import "slices"

// tableClasses is THE classification of every schema table: one row per
// table, from which every per-purpose list in this package derives — the
// metric gate's readable allowlist (metricReadable), the freshness rule axis
// (RuleAxis), the rule-input bump maps (
// priceRuleTables), and the zone-set bump lists (zoneSetTouchedTables,
// zoneSetDefinitionTables). A list is a view of this map, never its own
// literal, so a table cannot be classified in one place and forgotten in
// another.
//
// TestMetricReadableClassifiesEverySchemaTable fails when a schema table has
// no row here, so a new table can never become readable by accident.
var tableClasses = map[string]tableClass{
	// Source facts (extract writes these; Kind is informational).
	// The round columns are analysis-owned: the import stores the round open at dispatch
	// (observed_round) and seeds round with it, and the RoundAttribution derivation
	// (analytics.AttributeRounds) rewrites round to the attributed round before any reader
	// runs. Every consumer reads round.
	"events": {Kind: kindFact, Readable: true, Producers: []string{"RoundAttribution"}, Owned: []string{"round"},
		Reason: "the import sets round to observed_round (the round open at dispatch); RoundAttribution (analytics.AttributeRounds) moves boundary rows to the next round at analyze time"},
	"rounds": {Kind: kindFact, Readable: true, Producers: []string{"TeamSides"}, Owned: []string{"winner_team", "money_reset"},
		Reason: "the side-switch rule (analytics TeamSides, store.ReplaceTeamSidesTx) fills this team key at analyze time; the import leaves it to the DEFAULT, so no import row carries a team (winner_team)"},
	"round_economy": {Kind: kindFact, Readable: true, Producers: []string{"TeamSides"}, Owned: []string{"team"},
		Reason: "the side-switch rule (analytics TeamSides, store.ReplaceTeamSidesTx) fills this team key at analyze time; the import leaves it to the DEFAULT, so no import row carries a team (team)"},
	"chat": {Kind: kindFact, Readable: true, Producers: []string{"RoundAttribution"}, Owned: []string{"round"},
		Reason: "the import sets round to observed_round; RoundAttribution (analytics.AttributeRounds) moves boundary rows to the next round at analyze time"},
	"round_player_sides": {Kind: kindFact, Readable: true, Producers: []string{"TeamSides"}, Owned: []string{"team"},
		Reason: "the side-switch rule (analytics TeamSides, store.ReplaceTeamSidesTx) fills this team key at analyze time; the import leaves it to the DEFAULT, so no import row carries a team (team)"},
	"round_player_freeze_equip": {Kind: kindFact, Readable: true},
	// The freeze-end loadout snapshot beside the values above: a fact table
	// like its siblings, so a metric may break the same instant's gear down.
	"round_player_freeze_gear": {Kind: kindFact, Readable: true},
	"round_player_money":       {Kind: kindFact, Readable: true},
	"death_inventory":          {Kind: kindFact, Readable: true},
	"death_positions":          {Kind: kindFact, Readable: true},
	"weapons":                  {Kind: kindFact, Readable: true},
	"sound_events": {Kind: kindFact, Readable: true, Producers: []string{"RoundAttribution"}, Owned: []string{"round"},
		Reason: "the import sets round to observed_round; RoundAttribution (analytics.AttributeRounds) moves boundary rows to the next round at analyze time"},
	// matches: the match header. analytics.ComputeContextDeferCareer does not write it (the
	// pass's own outputs are stamped per derivation — match_derivation_stamps),
	// so it carries no Producers; metrics that read it go behind through the
	// match-write path (markTableWriteBehind on 'matches').
	"matches": {Kind: kindFact, Readable: true, Producers: []string{"TeamSides"}, Owned: []string{"winner_team"},
		Reason: "the side-switch rule (analytics TeamSides, store.ReplaceTeamSidesTx) fills this team key at analyze time; the import leaves it to the DEFAULT, so no import row carries a team (winner_team)"},
	"players": {Kind: kindFact, Readable: true},
	// The per-match voice presence fact (status present/absent/unknown and the
	// raw counts behind it), written by SaveExtracted from the import.
	"match_voice": {Kind: kindFact, Readable: true},
	"teams":       {Kind: kindFact, Readable: true},
	// The raw payload escape hatch (owner, 2026-11-20; 03 §2).
	"generic_events": {Kind: kindFact, Readable: true, Producers: []string{"RoundAttribution"}, Owned: []string{"round"},
		Reason: "the import sets round to observed_round; RoundAttribution (analytics.AttributeRounds) moves boundary rows to the next round at analyze time"},

	// Analysis-owned tables: the rule axis (RuleAxis) and the rule-input
	// bump maps (RuleFields). Producers are the ComputeContextDeferCareer derivations that
	// write them (see analytics compute.go).
	"kill_tags": {Kind: kindAnalysis, Readable: true, RuleAxis: true,
		RuleFields: []string{ruleTradeWindow}, Producers: []string{"KillTags"}},
	// The trade kill rows (tradeOppCounts): one row per credited trade, the
	// teammate's kill of the killer. A table of its own so kill_tags has ONE
	// producer; GetKillTags reads it as kind 'trade'.
	"trade_kill_tags": {Kind: kindAnalysis, Readable: true, RuleAxis: true,
		RuleFields: []string{ruleTradeWindow, ruleTradeDistance}, Producers: []string{"TradeOpps"}},
	// The one stored kill / team-kill / death / assist credit rule (one row per
	// live kill event; analytics.KillCredit). Rule-versioned analysis output.
	"kill_credit":    {Kind: kindAnalysis, Readable: true, RuleAxis: true, Producers: []string{"KillCredit"}},
	"round_entries":  {Kind: kindAnalysis, Readable: true, RuleAxis: true, Producers: []string{"EntryStreaks"}},
	"player_streaks": {Kind: kindAnalysis, Readable: true, RuleAxis: true, Producers: []string{"EntryStreaks"}},
	// The one which-damage-counts rule (one row per live damage event;
	// analytics.DamageCredit). Rule-versioned analysis output.
	"damage_credit": {Kind: kindAnalysis, Readable: true, RuleAxis: true, Producers: []string{"DamageCredit"}},
	// The 1vN clutch situations (analytics.Clutches): derived once per match,
	// read by ClutchRows, the profile list and the clutch metrics.
	"clutches": {Kind: kindAnalysis, Readable: true, RuleAxis: true, Producers: []string{"Clutches"}},
	// The alive count per side at each counting kill tick (analytics.AliveCounts):
	// the substrate the XvY metrics read through the ALIVE macros.
	"round_alive_counts": {Kind: kindAnalysis, Readable: true, RuleAxis: true, Producers: []string{"AliveCounts"}},
	// player_stats is an ingest fact again: its trade_kills column (an
	// analysis output) is retired, the trade kills are the trade_kill_tags rows.
	"player_stats": {Kind: kindFact, Readable: true, Producers: []string{"TeamSides"}, Owned: []string{"team", "won"},
		Reason: "the side-switch rule (analytics TeamSides, store.ReplaceTeamSidesTx) fills this team key at analyze time; the import leaves it to the DEFAULT, so no import row carries a team (team, won)"},
	"player_round_stats": {Kind: kindAnalysis, Readable: true, RuleAxis: true,
		RuleFields: []string{ruleTradeWindow}, Producers: []string{"PlayerRounds"}},
	"match_trade_opps": {Kind: kindAnalysis, Readable: true, RuleAxis: true,
		RuleFields: []string{ruleTradeWindow, ruleTradeDistance}, Producers: []string{"TradeOpps"}},
	"round_classifications": {Kind: kindAnalysis, Readable: true, RuleAxis: true,
		RuleFields: []string{ruleLoadouts, rulePrices}, Producers: []string{"Classify"}},
	"round_side_classes": {Kind: kindAnalysis, Readable: true, RuleAxis: true,
		RuleFields: []string{ruleLoadouts, rulePrices}, Producers: []string{"Classify"}},
	// The CS2 loss-bonus level and the free spawn-issued pistol value per side:
	// rule-free outputs of the stored facts (their constants are thresholds
	// code constants, not analysis-rule values).
	"round_loss_bonus": {Kind: kindAnalysis, Readable: true, RuleFields: []string{rulePrices}, Producers: []string{"LossBonus"},
		Reason: "the CS2 loss-count walk runs under the extracted loss bonus amounts (game_settings, written with the prices: rulePrices) and the thresholds registry's LOSS_BONUS_MAX/START constants over the stored counted rounds and sides — no user rule value (loadouts, trade windows) reaches its rows"},
	"round_free_pistols": {Kind: kindAnalysis, Readable: true, RuleFields: []string{rulePrices}, Producers: []string{"FreePistols"},
		Reason: "the free spawn-issued pistol value prices the stored freeze-end gear at the extracted sidearm prices (equipment_prices, rulePrices) — no user rule value reaches its rows"},
	"utility_events": {Kind: kindAnalysis, Readable: true, RuleAxis: true, Producers: []string{"Utility"}},
	"event_zones": {Kind: kindAnalysis, Readable: true, RuleAxis: true, ZoneTouched: true,
		Producers: []string{"ZoneLinks"}},

	// The encounter tables (encbuild's EncounterBuild step, from the analysis
	// sidecar). Not facts: their rows are the encounter build rule's output, so
	// they are stamped by the EncounterBuild derivation (its rule text and
	// encounter.BuildVersion) in the same transaction. Not
	// analysis either: no rule value rewrites them (no RuleAxis), and ComputeContextDeferCareer
	// never writes them. A stale stamp is repaired by Reprocess, not ComputeContextDeferCareer.
	"encounters":               {Kind: kindDerived, Readable: true, Producers: []string{EncounterBuildDerivation}},
	"comm_segments":            {Kind: kindDerived, Readable: true, Producers: []string{CommSegmentsDerivation}},
	"encounter_windows":        {Kind: kindDerived, Readable: true, Producers: []string{EncounterBuildDerivation}},
	"encounter_window_samples": {Kind: kindDerived, Readable: true, Producers: []string{EncounterBuildDerivation}},

	// Analysis writes outside the rule axis: each says why it needs none.
	"utility_flash_blinds": {Kind: kindAnalysis, Readable: true, Producers: []string{"FlashBlinds"},
		Reason: "the flash → blind pairs fold the fixed 5 s flash window (analytics' utilFlashWindowS), a code constant, never a rule value, so no rule edit rewrites its rows; the read-time floor and cap are the rule-axis-free metric constants"},
	// Aim metrics (DESIGN 4.8). The knob-free analysis outputs (AimFacts) and the
	// rule outcomes interpreted with the five aim settings (AimRules). Each table
	// has ONE producer.
	"aim_shots":           {Kind: kindAnalysis, Readable: true, Producers: []string{"AimFacts"}, Reason: "the knob-free aim facts (AimFacts): the raw events, the encounter tables and the game constants (counter-strafe fraction, default tick rate) and the weapons' max run speeds (InWeaponSpeeds) only, never an aim setting, so no rule edit rewrites its rows"},
	"aim_hits":            {Kind: kindAnalysis, Readable: true, Producers: []string{"AimFacts"}, Reason: "the knob-free aim facts (AimFacts): the raw events, the encounter tables and the game constants (counter-strafe fraction, default tick rate) and the weapons' max run speeds (InWeaponSpeeds) only, never an aim setting, so no rule edit rewrites its rows"},
	"aim_encounters":      {Kind: kindAnalysis, Readable: true, Producers: []string{"AimFacts"}, Reason: "the knob-free aim facts (AimFacts): the raw events, the encounter tables and the game constants (counter-strafe fraction, default tick rate) and the weapons' max run speeds (InWeaponSpeeds) only, never an aim setting, so no rule edit rewrites its rows"},
	"aim_encounter_shots": {Kind: kindAnalysis, Readable: true, Producers: []string{"AimFacts"}, Reason: "the knob-free aim facts (AimFacts): the raw events, the encounter tables and the game constants (counter-strafe fraction, default tick rate) and the weapons' max run speeds (InWeaponSpeeds) only, never an aim setting, so no rule edit rewrites its rows"},
	"aim_kills":           {Kind: kindAnalysis, Readable: true, Producers: []string{"AimFacts"}, Reason: "the knob-free aim facts (AimFacts): the raw events, the encounter tables and the game constants (counter-strafe fraction, default tick rate) and the weapons' max run speeds (InWeaponSpeeds) only, never an aim setting, so no rule edit rewrites its rows"},
	"aim_shot_rules":      {Kind: kindAnalysis, Readable: true, Producers: []string{"AimRules"}, Reason: "the knob-dependent aim rule outcomes (AimRules): they fold the five aim analysis settings, so they move only with the AimRules fingerprint (analysis_settings), never through the rule-field bump maps"},
	"aim_encounter_rules": {Kind: kindAnalysis, Readable: true, Producers: []string{"AimRules"}, Reason: "the knob-dependent aim rule outcomes (AimRules): they fold the five aim analysis settings, so they move only with the AimRules fingerprint (analysis_settings), never through the rule-field bump maps"},
	"aim_kill_rules":      {Kind: kindAnalysis, Readable: true, Producers: []string{"AimRules"}, Reason: "the knob-dependent aim rule outcomes (AimRules): they fold the five aim analysis settings, so they move only with the AimRules fingerprint (analysis_settings), never through the rule-field bump maps"},
	"death_utility": {Kind: kindAnalysis, Readable: true, RuleAxis: true,
		RuleFields: []string{rulePrices}, Producers: []string{"DeathUtility"}},
	"death_drops": {Kind: kindAnalysis, Readable: true, RuleAxis: true,
		RuleFields: []string{rulePrices}, Producers: []string{"DeathDrops"}},
	"grenade_links": {Kind: kindAnalysis, Readable: true, Producers: []string{"GrenadeLinks"},
		Reason: "the grenade-pair links fold a fixed code window (analytics' utilPairWindowS), never a rule value, so no rule edit rewrites its rows"},
	"throw_facts": {Kind: kindAnalysis, Readable: true, Producers: []string{"ThrowFacts"},
		Reason: "the strength bucket, direction sector and speed of each grenade throw fold the fixed code constants (thresholds: the strength edges and the velocity gap) and the match's tick rate, never a rule value, so no rule edit rewrites its rows"},
	"match_trade_forced_opps": {Kind: kindAnalysis, Producers: []string{"TradeOpps"},
		Reason: "the forced-opportunity provenance of match_trade_opps.opps (already folded in): not metric-readable, so it can never appear in a touched set"},
	"match_derivation_stamps": {Kind: kindProvenance,
		Reason: "the per-(match, derivation) fingerprint each analytics derivation wrote beside its rows: provenance, not metric-readable (no metric reads a stamp)"},
	"analysis_fingerprints": {Kind: kindProvenance,
		Reason: "the live fingerprint per analysis derivation under the current rules: provenance the stamp freshness reads, not metric-readable"},
	"map_geometry_hashes": {Kind: kindProvenance,
		Reason: "the content hash of each map's render and door geometry the EncounterBuild stamp folds in: provenance the stamp freshness reads, not metric-readable"},
	"player_career": {Kind: kindAnalysis, Readable: true, Producers: []string{"CareerRebuild"},
		Reason: "the rollup of player_stats' base columns plus the stored win streak — no rule value rewrites a column it reads (the streak folds the stored won flags and the match order, never a rule value), so it carries no rule axis; metric-readable by owner ruling (2026-12-14) so career_record_longest_win_streak reads the stored rollup instead of re-running the run-length walk at read time"},

	// Map zone sets: user data a metric may aggregate over (owner ruling,
	// 2026-12-10). Every write to them is a zone-set write (ZoneTouched; the
	// definition ones also ZoneDefinition).
	"zone_sets":               {Kind: kindUser, Readable: true, ZoneTouched: true, ZoneDefinition: true},
	"zone_set_zones":          {Kind: kindUser, Readable: true, ZoneTouched: true, ZoneDefinition: true},
	"zone_set_overrides":      {Kind: kindUser, Readable: true, ZoneTouched: true, ZoneDefinition: true},
	"zone_set_override_zones": {Kind: kindUser, Readable: true, ZoneTouched: true, ZoneDefinition: true},
	"map_zone_selection":      {Kind: kindUser, Readable: true, ZoneTouched: true, ZoneDefinition: true},

	// Denied: the rule values a metric's own freshness is gated on.
	"analysis_config":   {Kind: kindRules, Reason: "a metric must not read the rule values its own freshness is gated on"},
	"buy_loadouts":      {Kind: kindRules, Reason: "a metric must not read the rule values its own freshness is gated on"},
	"equipment_prices":  {Kind: kindRules, Reason: "a metric must not read the rule values its own freshness is gated on"},
	"game_settings":     {Kind: kindRules, Reason: "a metric must not read the rule values its own freshness is gated on"},
	"analysis_settings": {Kind: kindRules, Reason: "a metric must not read the rule values its own freshness is gated on"},

	// Denied: metric bookkeeping. metric_values is reached only through
	// metric('…'), which the compiler joins under its own alias.
	"metric_values":   {Kind: kindMetric, Reason: "a stored value is reached only through metric('…'), which the compiler joins under its own alias (AnalyzeMetricSQL's refAliases)"},
	"metric_runs":     {Kind: kindMetric},
	"metric_mark_seq": {Kind: kindMetric},
	"metrics":         {Kind: kindMetric},
	"metric_deps":     {Kind: kindMetric},
	"component_refs":  {Kind: kindMetric},

	// Denied: app state, settings and the engine's own tables.
	"team_captains":          {Kind: kindApp, Reason: "ingest-written display lineage (how a clan-less match's teams get their team_<player> names), not a fact a metric aggregates over"},
	"components":             {Kind: kindApp},
	"layout_placements":      {Kind: kindApp},
	"builtin_overrides":      {Kind: kindApp},
	"warnings":               {Kind: kindApp},
	"jobs":                   {Kind: kindApp},
	"query_history":          {Kind: kindApp},
	"writeback_applied":      {Kind: kindApp, Reason: "the writer's exactly-once markers (write-back plan 3.4) — internal bookkeeping, never a metric's input"},
	"saved_queries":          {Kind: kindApp},
	"user_kinds":             {Kind: kindApp, Reason: "the owner's saved heatmap and zones kinds: definitions of how to view facts, never metric input and never child data of the match"},
	"utility_pins":           {Kind: kindApp, Reason: "the owner's pinned grenade throws (the utility library): snapshots of the match's throws, deleted with the match"},
	"match_content_identity": {Kind: kindApp, Reason: "the match's content hash (SHA-256 of the decompressed demo stream), written with the extract: the identity the annotations key on, not a metric input"},
	"annotation_documents":   {Kind: kindApp, Reason: "the owner's annotation documents (one per annotator and match content): private notes, never metric input and never child data of the match"},
	"annotation_records":     {Kind: kindApp, Reason: "the owner's annotation records (one per moment: tick, commentary, marks): private notes that survive reprocess and delete of the match"},
	"annotation_media":       {Kind: kindApp, Reason: "the owner's annotation media: one row per stored picture (sha256 names the file under the annotations directory): private notes, never bytes in SQLite, survive reprocess and delete of the match"},
	"annotation_media_refs":  {Kind: kindApp, Reason: "which note holds which picture and slot: cascades with the note, so a delete or an edit drops the refs"},
	"report_templates":       {Kind: kindApp},
	"plugins":                {Kind: kindApp},
	"player_avatars":         {Kind: kindApp, Reason: "avatar fetch bookkeeping (requested_at, status per steam_id)"},
	"floor_spots":            {Kind: kindApp, Reason: "learned floors behind the replay's elevation marks"},
	"floor_scans":            {Kind: kindApp, Reason: "learned floors behind the replay's elevation marks"},
	"floor_elevations":       {Kind: kindApp, Reason: "the stored elevation document per map (the learner's build, served by /api/elevation)"},
	"map_packs":              {Kind: kindApp, Reason: "extracted map manifests the replay and zone views read: app state from the CS2 install"},
	"extraction_pending":     {Kind: kindApp},

	// The extractor version that made the icons and sounds (the setup screen's staleness gate reads it).
	"asset_extractor_versions": {Kind: kindApp},
}

// Table kinds (informational: no list filters on them).
const (
	kindFact     = "fact"
	kindAnalysis = "analysis"
	// kindDerived: written by a build rule (not ComputeContextDeferCareer), stamped
	// under a versioned fingerprint of its own (the encounter tables).
	kindDerived    = "derived"
	kindProvenance = "provenance"
	kindMetric     = "metric"
	kindRules      = "rules"
	kindApp        = "app"
	kindUser       = "user"
)

// The analysis-rule inputs a table can be a derived output of (RuleFields).
const (
	ruleTradeWindow   = "trade_window"
	ruleTradeDistance = "trade_distance"
	ruleLoadouts      = "loadouts"
	rulePrices        = "prices"
)

// tableClass is one table's row in tableClasses.
type tableClass struct {
	// Kind is what the table holds.
	Kind string
	// Readable is the metric-gate verdict: a metric statement may read it.
	Readable bool
	// Reason says why the classification is not self-evident.
	Reason string
	// RuleAxis marks the analysis-owned tables: rows analytics writes from
	// the rule values, whose freshness rides the derivation stamps.
	RuleAxis bool
	// RuleFields are the rule inputs whose edit rewrites this table's rows
	// (the rule-input bump maps, e.g. priceRuleTables).
	RuleFields []string
	// ZoneTouched: a zone-set write reaches this table (zoneSetTouchedTables).
	ZoneTouched bool
	// ZoneDefinition: a definition-only zone write reaches this table
	// (zoneSetDefinitionTables).
	ZoneDefinition bool
	// Producers name the analytics.ComputeContextDeferCareer derivations that write this table
	// (compute.go). Empty for tables ComputeContextDeferCareer does not write.
	Producers []string
	// Owned are the columns the Producers write (a fact table's derivation
	// columns, e.g. a team key). Empty means every column is derivation output.
	// The golden-output digest covers only Owned, so ingest columns (timestamps,
	// the import's own values) cannot move a derivation's pin.
	Owned []string
}

// classTablesWhere is the sorted list of the tables whose class keep accepts.
func classTablesWhere(keep func(tableClass) bool) []string {
	out := make([]string, 0, len(tableClasses))
	for name, c := range tableClasses {
		if keep(c) {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

// ruleFieldTables are the tables an edit to rule input field rewrites.
func ruleFieldTables(field string) []string {
	return classTablesWhere(func(c tableClass) bool { return slices.Contains(c.RuleFields, field) })
}

// metricReadable is the metric-readable allowlist, a view of tableClasses:
// every schema table mapped to readable (true) or denied (false).
var metricReadable = func() map[string]bool {
	out := make(map[string]bool, len(tableClasses))
	for name, c := range tableClasses {
		out[name] = c.Readable
	}
	return out
}()

// zoneSetTouchedTables are the tables a zone-set write reaches (store's
// zoneSetChanged — save, select, restore, copy, delete, re-extraction, a
// plugin's bundle): the linkages a zone resolves into, and the zone sets
// themselves, which metrics may read (the owner's ruling: a user aggregates
// over their own zones, in metrics they author too). A metric whose touched
// set holds one of them is bumped behind when a map's effective zone set
// changes — zone writes are not match writes, so markMatchWritesBehind never
// fires for them.
var zoneSetTouchedTables = classTablesWhere(func(c tableClass) bool { return c.ZoneTouched })

// zoneSetDefinitionTables are the DEFINITION tables of zoneSetTouchedTables:
// everything but the linkages (event_zones), the rows a write touches when
// it changes a map's zone definitions while leaving every reader's EFFECTIVE
// set unchanged (an unselected set saved or deleted, a selection cleared to
// the same fallback, a re-extraction while another set is selected).
// zoneSetChanged bumps with these on a definition-only change and with
// zoneSetTouchedTables when the effective set moved. A metric reading
// event_zones alone is untouched by a definition-only write: its linkages
// still resolve against the same effective set — that split is what keeps a
// definition write from re-linking anything.
var zoneSetDefinitionTables = classTablesWhere(func(c tableClass) bool { return c.ZoneDefinition })

// AnalysisProducers maps every table that names a producer (the analytics
// derivations ComputeContextDeferCareer writes it through) to those producer names, sorted. The
// analytics derivation registry is checked against it.
func AnalysisProducers() map[string][]string {
	out := make(map[string][]string)
	for name, c := range tableClasses {
		if len(c.Producers) > 0 {
			out[name] = slices.Clone(c.Producers)
		}
	}
	return out
}
