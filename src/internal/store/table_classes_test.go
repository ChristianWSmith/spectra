package store

import (
	"reflect"
	"slices"
	"sort"
	"testing"
)

// The literal lists below are the pre-classification contents of every table
// list, copied from the files they used to live in. Each derived view must
// still equal its oracle exactly: the classification is a refactor of where
// the contents are written, never a change to them.

func sortedCopy(s []string) []string {
	out := slices.Clone(s)
	sort.Strings(out)
	return out
}

func TestTableListsDeriveTheirOldContents(t *testing.T) {
	cases := []struct {
		name string
		got  []string
		want []string
	}{
		{"analysisTables", classTablesWhere(func(c tableClass) bool { return c.RuleAxis }), []string{
			"clutches", "kill_credit", "kill_tags", "match_trade_opps", "player_round_stats",
			"round_classifications", "round_side_classes", "utility_events",
			"event_zones", "trade_kill_tags", "damage_credit", "round_alive_counts", "death_utility", "death_drops",
			"round_entries", "player_streaks",
		}},
		{"zoneSetTouchedTables", zoneSetTouchedTables, []string{
			"event_zones", "zone_sets", "zone_set_zones", "zone_set_overrides",
			"zone_set_override_zones", "map_zone_selection",
		}},
		{"zoneSetDefinitionTables", zoneSetDefinitionTables, []string{
			"zone_sets", "zone_set_zones", "zone_set_overrides",
			"zone_set_override_zones", "map_zone_selection",
		}},
		{"priceRuleTables", priceRuleTables, []string{"round_classifications", "round_side_classes", "death_utility", "death_drops", "round_loss_bonus", "round_free_pistols"}},
		{"ruleFieldTables(trade window)", ruleFieldTables(ruleTradeWindow),
			[]string{"kill_tags", "match_trade_opps", "player_round_stats", "trade_kill_tags"}},
		{"ruleFieldTables(trade distance)", ruleFieldTables(ruleTradeDistance),
			[]string{"match_trade_opps", "trade_kill_tags"}},
		{"ruleFieldTables(loadouts)", ruleFieldTables(ruleLoadouts),
			[]string{"round_classifications", "round_side_classes"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if !reflect.DeepEqual(sortedCopy(c.got), sortedCopy(c.want)) {
				t.Fatalf("got %v, want the old contents %v", sortedCopy(c.got), sortedCopy(c.want))
			}
		})
	}
}

// TestMetricReadableDerivesTheOldAllowlist holds the derived metricReadable to
// the literal map it replaced: same keys, same verdicts.
func TestMetricReadableDerivesTheOldAllowlist(t *testing.T) {
	if !reflect.DeepEqual(metricReadable, wantMetricReadable) {
		for k, v := range wantMetricReadable {
			if metricReadable[k] != v {
				t.Errorf("%s: got %v, want %v", k, metricReadable[k], v)
			}
		}
		for k := range metricReadable {
			if _, ok := wantMetricReadable[k]; !ok {
				t.Errorf("%s: classified but absent from the old allowlist", k)
			}
		}
	}
}

// TestComputeDenialsAreTheReasonedNonAxisWrites pins the write-side split the
// old analysisWriteDenials map held: the ComputeContextDeferCareer-written tables off the rule
// axis are exactly these, each with a reason.
func TestComputeDenialsAreTheReasonedNonAxisWrites(t *testing.T) {
	var got []string
	for name, c := range tableClasses {
		// kindDerived producers (the encounter tables, EncounterBuild) are
		// written at import by SaveEncounterWindows, never by ComputeContextDeferCareer, so they
		// are not ComputeContextDeferCareer writes and need no denial reason.
		if c.Kind == kindDerived {
			continue
		}
		if len(c.Producers) > 0 && !c.RuleAxis {
			got = append(got, name)
			if c.Reason == "" {
				t.Errorf("%s is a ComputeContextDeferCareer write off the rule axis with no reason", name)
			}
		}
	}
	want := []string{
		"aim_encounter_rules", "aim_encounter_shots", "aim_encounters", "aim_hits", "aim_kill_rules",
		"aim_kills", "aim_shot_rules", "aim_shots", "grenade_links", "match_trade_forced_opps",
		"matches", "player_career", "player_stats", "round_economy", "round_free_pistols", "round_loss_bonus",
		"round_player_sides", "rounds", "throw_facts", "utility_flash_blinds",
		// The round columns (RoundAttribution writes round; observed_round is the import's).
		"chat", "events", "generic_events", "sound_events",
	}
	if !reflect.DeepEqual(sortedCopy(got), sortedCopy(want)) {
		t.Fatalf("non-axis ComputeContextDeferCareer writes = %v, want %v", sortedCopy(got), sortedCopy(want))
	}
}

var wantMetricReadable = map[string]bool{
	// Source tables.
	"events":      true,
	"kill_tags":   true,
	"kill_credit": true,
	// The one which-damage-counts rule (analytics.DamageCredit), the alive
	// count per side at each counting kill (AliveCounts), the death utility
	// (DeathUtility), the inferred death drops (DeathDrops), the grenade throw facts (ThrowFacts), the CS2 loss-bonus
	// level and the free spawn-pistol value per side (LossBonus, FreePistols):
	// analysis outputs a metric reads, none of them an edit-able rule value.
	"damage_credit":             true,
	"round_entries":             true,
	"player_streaks":            true,
	"round_alive_counts":        true,
	"death_utility":             true,
	"death_drops":               true,
	"throw_facts":               true,
	"round_loss_bonus":          true,
	"round_free_pistols":        true,
	"clutches":                  true,
	"encounters":                true,
	"encounter_windows":         true,
	"encounter_window_samples":  true,
	"comm_segments":             true,
	"rounds":                    true,
	"player_stats":              true,
	"player_round_stats":        true,
	"round_economy":             true,
	"utility_events":            true,
	"utility_flash_blinds":      true,
	"aim_shots":                 true,
	"aim_hits":                  true,
	"aim_encounters":            true,
	"aim_encounter_shots":       true,
	"aim_kills":                 true,
	"aim_shot_rules":            true,
	"aim_encounter_rules":       true,
	"aim_kill_rules":            true,
	"grenade_links":             true,
	"chat":                      true,
	"match_trade_opps":          true,
	"trade_kill_tags":           true,
	"round_classifications":     true,
	"round_side_classes":        true,
	"round_player_sides":        true,
	"round_player_freeze_equip": true,
	// round_player_freeze_gear is the freeze-end loadout snapshot (the
	// kit/armor/helmet-inclusive gear list beside the values above): a
	// fact table like its sibling — readable, so a metric may break the
	// same instant's gear down; a roster read still filters bots.
	"round_player_freeze_gear": true,
	// Engine-read tables.
	"matches": true,
	"players": true,
	// The per-match voice presence fact (Phase 1 of the voice plan): a fact
	// table, readable, so a voice metric can gate on status.
	"match_voice": true,
	// The raw payload escape hatch (owner, 2026-11-20; 03 §2).
	"generic_events": true,

	// Denied. metric_values is classified denied for AUTHOR reads: a stored
	// value is reached only through metric('…'), which the compiler joins
	// under its own alias (AnalyzeMetricSQL's refAliases). generic_events
	// is the raw-payload table; the rest are fact tables
	// outside the source list, app state, the engine's own tables and
	// voice (sidecar-only).
	"metric_values":   false,
	"metric_runs":     false,
	"metric_mark_seq": false,
	"teams":           true,
	// The score line's team representatives (team_captains): ingest-written
	// display lineage — how a clan-less match's teams get their
	// `team_<player>` names — not a fact a metric aggregates over. Denied
	// like app state; flip deliberately if a metric ever groups by captain.
	"team_captains":      false,
	"round_player_money": true,
	"death_inventory":    true,
	"death_positions":    true,
	"weapons":            true,
	"sound_events":       true,
	"components":         false,
	"layout_placements":  false,
	"builtin_overrides":  false,
	"warnings":           false,
	"jobs":               false,
	"query_history":      false,
	"saved_queries":      false,
	"user_kinds":         false,
	"report_templates":   false,
	"plugins":            false,
	"analysis_config":    false,
	// The five aim analysis settings and the blind floor (analysis_settings):
	// rule values the metric freshness is gated on, denied like analysis_config.
	"analysis_settings": false,
	// The buy-threshold rule definitions and their extracted price input
	// (models.BuyLoadouts / equipment_prices): denied like
	// analysis_config — a metric must not read the rules its own
	// freshness is gated on.
	"buy_loadouts":     false,
	"equipment_prices": false,
	"game_settings":    false,
	"metrics":          false,
	"metric_deps":      false,
	"component_refs":   false,
	// The write-back journal's exactly-once markers (writeback_applied):
	// internal bookkeeping about what the writer has applied, never a
	// fact a metric reads — denied like the rest of app state.
	"writeback_applied": false,
	// The career rollup (CareerRebuild): readable by owner ruling
	// (2026-12-14), so the career win-streak record reads the stored column
	// instead of re-running the run-length walk at read time. Still no rule
	// axis — no rule value rewrites a column it reads.
	"player_career": true,
	// Forced trade opportunities — provenance of the forced subset of
	// match_trade_opps.opps (which already includes it). No metric needs
	// the split: denied like app state; flip deliberately if a breakdown
	// metric ever ships.
	"match_trade_forced_opps": false,
	"match_derivation_stamps": false,
	// The published live fingerprints the stamps are compared against: app
	// state like the stamps themselves, never a metric input.
	"analysis_fingerprints": false,
	"map_geometry_hashes":   false,
	// Avatar fetch bookkeeping (requested_at, status per steam_id): app
	// state, not a match fact.
	"player_avatars": false,
	// The zone-event linkages: which zone each stored event/grenade row sits in,
	// resolved against the map's ACTIVE zone set at analyze time (owner ruling:
	// a user aggregates over their own zones, so the linkage is a fact a metric
	// may read — unlike the engine's own tables below).
	"event_zones": true,
	// Learned floors behind the replay's elevation marks: app state.
	"floor_spots":      false,
	"floor_scans":      false,
	"floor_elevations": false,
	// The zone-set WRITE hook's per-match record of which effective zone set its
	// linkages were computed against (store zoneSetChanged): provenance of the
	// linkage, not a fact a metric reads — denied like floor_scans.
	// Map zone sets (zone_sets, zone_set_zones, zone_set_overrides, zone_set_override_zones,
	// map_zone_selection): the map's own zone definitions, not match facts — readable
	// (owner ruling, 2026-12-10): a zone set is USER data a metric must be able to
	// aggregate over ("hamstringing our users" to hide it), the same standing the
	// extracted zone data has in the zone views. A metric still cannot read the rule
	// values its own freshness is gated on (analysis_config, buy_loadouts below), and
	// every write to these tables marks the metrics that read them behind
	// (zoneSetTouchedTables).
	"zone_sets":               true,
	"zone_set_zones":          true,
	"zone_set_overrides":      true,
	"zone_set_override_zones": true,
	"map_zone_selection":      true,
	// Extracted map packs (map_packs): the manifest the replay and the zone
	// views read, app state from the CS2 install, not match facts.
	"map_packs":                false,
	"extraction_pending":       false,
	"asset_extractor_versions": false,
	// The owner's pinned grenade throws (utility library): app state kept
	// beyond their match, not a metric input — denied like the app tables above.
	"utility_pins": false,
	// The match's content hash, the owner's annotations and their pictures: identity and private
	// notes, denied like utility_pins above.
	"match_content_identity": false,
	"annotation_documents":   false,
	"annotation_records":     false,
	"annotation_media":       false,
	"annotation_media_refs":  false,
}
