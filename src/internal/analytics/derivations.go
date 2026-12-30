package analytics

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/ChristianWSmith/spectra/internal/encounter"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/rules"
	"github.com/ChristianWSmith/spectra/internal/store"
	"github.com/ChristianWSmith/spectra/internal/thresholds"
)

// The derivation registry: every analysis derivation ComputeContextDeferCareer writes (or
// computes in memory for a later one), with its manual Version, the tables it
// writes, its TYPED declared inputs, the thresholds registry entries it reads
// and the upstream derivations whose results it consumes.
//
// Fingerprint(name) = sha256 over: the name, the manual Version, the canonical
// VALUE of every declared input, the value of every declared threshold entry,
// and the fingerprint of every upstream derivation (sorted by name, so map
// order never matters). A derivation whose fingerprint changes is stale; the
// stamp (store.WriteDerivation) records it beside the derivation's rows.
//
// The declared inputs are checked, not trusted: derivations_test.go walks the
// analytics source from each derivation's entry functions and fails when the
// config fields or thresholds it reads differ from its declaration, or when it
// calls another derivation's entry without declaring it upstream. The golden
// output pin (integration derivation_outputs test) fails when a derivation's
// rows move without its Version bumping.
//
// A rule value is an input only through its declared name here: a change
// that no derivation declares moves no fingerprint, so it can never
// invalidate a derivation whose own inputs did not change.

// Input names: the typed declared inputs. Each names one value a derivation
// reads from Config (or the match / zone set it is computed against).
const (
	// InTradeWindow is Config.TradeWindowS (the trade window, seconds).
	InTradeWindow = "trade_window"
	// InTradeDistance is Config.TradeOppDistance (the opportunity radius, world units).
	InTradeDistance = "trade_distance"
	// InBuy is Config.Buy: the four side team thresholds and the Ready flag
	// (derived from the buy loadouts and the equipment prices at config time).
	InBuy = "buy"
	// InTickRate is the effective tick rate (Config.tr(): the match's tick rate,
	// or the default when unknown).
	InTickRate = "tick_rate"
	// InUtilPrices is the utility grenades' extracted list prices (Config.Buy.UtilityPrices:
	// equipment_prices, canonical names). Absent prices are part of the value.
	InUtilPrices = "utility_prices"
	// InWeaponSpeeds is the weapons' max run speeds (Config.WeaponSpeeds: the weapons
	// table's max_run_speed, canonical keys). A change re-fingerprints AimFacts (the
	// counter-strafe flag it stores) and AimRules through its upstream.
	InWeaponSpeeds = "weapon_speeds"
	// InFreePistolPrices is the free spawn-issued default sidearms' extracted prices
	// (Config.FreePistolPrices, canonical names). An unpriced sidearm is part of the value.
	InFreePistolPrices = "free_pistol_prices"
	// InGameSettings is the extracted CS2 game settings (Config.GameSettings: the loss bonus
	// amounts from gamemode_competitive.cfg, CS2 convar names). Absent settings are part of the value.
	InGameSettings = "game_settings"
	// InBlindFloor is Config.BlindFloorMS: the user-settable flash blind floor (ms,
	// analysis_settings blind_floor_ms). A change re-fingerprints FlashBlinds only.
	InBlindFloor = "blind_floor"
	// InAimEngageWindow is Config.AimEngageWindowMS (ms, analysis_settings aim_engage_window_ms).
	InAimEngageWindow = "aim_engage_window"
	// InAimShotCone is Config.AimShotConeDeg (degrees, aim_shot_cone_deg).
	InAimShotCone = "aim_shot_cone"
	// InAimTTKGrace is Config.AimTTKGraceMS (ms, aim_ttk_grace_ms).
	InAimTTKGrace = "aim_ttk_grace"
	// InBurstGap is Config.BurstGapMS (ms, burst_gap_ms).
	InBurstGap = "burst_gap"
	// InBurstMinShots is Config.BurstMinShots (shots, burst_min_shots).
	InBurstMinShots = "burst_min_shots"
	// InEncounterRule is the encounter build rule's canonical text (encbuild.Rule.Canonical:
	// the sampling method id and parameters, and the timeline rules). The default rule is
	// the only one wired today; a settings change (W4) moves it.
	InEncounterRule = "encounter_rule"
	// InSideSwitchRule is the side-switch rule's canonical text (rules.SideSwitchCanonical:
	// the regulation length and the switch cadence). It is a code rule, not a Config field:
	// the value is the rules package's constants, so editing the cadence moves every
	// derivation that places a side switch.
	InSideSwitchRule = "side_switch_rule"
	// InMoneyResetRule is the money-reset cadence's canonical text (rules.MoneyResetCanonical).
	InMoneyResetRule = "money_reset_rule"
	// InAliveRule is the shared alive-count rule's canonical text (aliveRuleCanonical):
	// Clutches and AliveCounts both read the one rule in alive.go.
	InAliveRule = "alive_rule"
	// InThrowSectors is the throw direction sector table's canonical text (throwSectorCanonical:
	// the sector count and names). ThrowFacts reads the table, so it is a code rule input.
	InThrowSectors = "throw_sectors"
	// InZoneLinkKinds is the plotted event kinds' canonical text (zoneLinkKindsCanonical):
	// ZoneLinks writes a linkage for exactly these kinds.
	InZoneLinkKinds = "zone_link_kinds"
	// InEncounterConstants is the encounter build's geometry constants (encounter.GeometryConstantsCanonical):
	// the hull, the eye heights and the door tolerance the build samples with.
	InEncounterConstants = "encounter_constants"
	// InTickSpeedRule is the tick-speed rule's canonical text (encounter.SpeedRuleCanonical):
	// the formula and gates EncounterBuild derives each sample's speed with from the stored
	// positions. A code rule, so codeRuleValue supplies it.
	InTickSpeedRule = "tick_speed_rule"
	// InRoundAttributionRule is the round attribution boundary rule's canonical text
	// (roundAttributionCanonical): the rows a next-round start tick claims and the rows it keeps.
	InRoundAttributionRule = "round_attribution_rule"
	// InCommAnchorRule is the talk anchor rule's canonical text (commAnchorRuleCanonical): the
	// 1 s grid point, the status mapping and the floor-aware zone resolution CommSegments applies.
	InCommAnchorRule = "comm_anchor_rule"
)

// codeRuleValue is the canonical text of a declared input whose value is a code rule's
// (the rules package's constants, the alive rule, the throw sector table, the plotted kinds,
// the encounter geometry constants), not a Config field: the registry test walks Config
// reads, so these inputs are exempt from that walk. ok is false for every other input.
func codeRuleValue(name string) (value string, ok bool) {
	switch name {
	case InSideSwitchRule:
		return rules.SideSwitchCanonical(), true
	case InMoneyResetRule:
		return rules.MoneyResetCanonical(), true
	case InAliveRule:
		return aliveRuleCanonical(), true
	case InThrowSectors:
		return throwSectorCanonical(), true
	case InZoneLinkKinds:
		return zoneLinkKindsCanonical(), true
	case InEncounterConstants:
		return encounter.GeometryConstantsCanonical(), true
	case InTickSpeedRule:
		return encounter.SpeedRuleCanonical(), true
	case InRoundAttributionRule:
		return roundAttributionCanonical(), true
	case InCommAnchorRule:
		return commAnchorRuleCanonical(), true
	}
	return "", false
}

// Derivation is one registry entry.
type Derivation struct {
	// Name is the producer name table_classes.go's Producers use.
	Name string
	// Version is the manual code version: bump it when the derivation's output
	// changes for the same inputs (the golden output pin enforces it).
	Version int
	// Tables are the tables the derivation writes, in the one transaction its
	// stamp is written in. Empty = an in-memory derivation (consumed by others,
	// never stamped).
	Tables []string
	// Inputs are the declared typed inputs (In* constants).
	Inputs []string
	// Thresholds are the internal/thresholds registry entry names read.
	Thresholds []string
	// Upstream are the derivations whose results this one consumes.
	Upstream []string
	// Entry are the analytics functions that compute this derivation (the
	// source the registry test walks from).
	Entry []string
	// Rollup marks a derivation that is not per-match (a cross-match rollup or
	// the legacy rule stamp): it has no per-match stamp.
	Rollup bool
}

// Derivations is THE registry, in registry order: the canonical listing and
// the progress order (it gives computeStampedNames its members, and ComputeContextDeferCareer
// reports its progress against that count). It is neither topological nor
// literally the order ComputeContextDeferCareer stamps them (compute.go stamps in the order its
// reads allow — Classify is stamped second although it is registered here past
// TradeOpps and DeathDrops, TradeOpps after PlayerRounds and KillTags).
// Upstreams are DECLARED explicitly on each entry: the fingerprint recursion
// is memoised (fingerprintOf), so a declaration may name an upstream that is
// listed later in this registry — three today: FlashPairs and Utility declare
// GrenadeLinks, and AimFacts declares EncounterBuild.
var Derivations = []Derivation{
	// RoundAttribution moves each event, generic event, chat line and sound event to its attributed
	// round (analytics.AttributedRound over the observed round the import stored and the rounds' start
	// ticks). It runs FIRST: every derivation that reads a round consumes its rows. Its one rule input
	// is the boundary rule's text.
	{Name: "RoundAttribution", Version: 2, Tables: []string{"events", "generic_events", "chat", "sound_events"},
		Inputs: []string{InRoundAttributionRule}, Entry: []string{"attributeRoundRows"}},
	// TeamSides is the side-switch rule's one application (analytics.TeamSides): every team
	// key (rounds.winner_team, matches.winner_team, player_stats.team and won, round_economy.team,
	// round_player_sides.team) and the switch indexes Classify places its pistol rounds with.
	// It reads the stored sides and scores only, so the switch rule is its one input.
	{Name: "TeamSides", Version: 3,
		Tables: []string{"matches", "rounds", "player_stats", "round_economy", "round_player_sides"},
		Inputs: []string{InSideSwitchRule, InMoneyResetRule}, Entry: []string{"TeamSides"}},
	// LossBonus and FreePistols read the stored facts only (the counted rounds,
	// LossBonus and FreePistols read the stored facts only (the counted rounds, the round sides and
	// the freeze-end loadouts). LossBonus's amounts are the extracted game settings and its starting
	// count is the match's mp_starting_losses (a match fact, not an input here); FreePistols values the
	// sidearms at the extracted prices.
	{Name: "LossBonus", Version: 3, Tables: []string{"round_loss_bonus"},
		Inputs: []string{InGameSettings}, Thresholds: []string{"LOSS_BONUS_MAX"},
		Entry: []string{"LossBonus", "lossBonusFor"}},
	{Name: "FreePistols", Version: 3, Tables: []string{"round_free_pistols"},
		Inputs: []string{InFreePistolPrices}, Entry: []string{"FreePistols", "freePistolsFor"}},
	{Name: "KillCredit", Version: 3, Tables: []string{"kill_credit"},
		Upstream: []string{"RoundAttribution"}, Entry: []string{"KillCredit"}},
	{Name: "DamageCredit", Version: 4, Tables: []string{"damage_credit"},
		Upstream: []string{"RoundAttribution", "KillCredit"}, Entry: []string{"DamageCredit"}},
	// EntryStreaks is the first-kill, entry and streak rule (round_entries,
	// player_streaks). It reads the kill credit only: the counted kill decides the
	// streak and the entry, and the round's sides are inside KillCredit.
	{Name: "EntryStreaks", Version: 1, Tables: []string{"round_entries", "player_streaks"},
		Upstream: []string{"RoundAttribution", "KillCredit"}, Entry: []string{"EntryStreaks"}},
	{Name: "Clutches", Version: 1, Tables: []string{"clutches"},
		Inputs: []string{InAliveRule}, Upstream: []string{"RoundAttribution", "KillCredit"}, Entry: []string{"Clutches"}},
	{Name: "AliveCounts", Version: 3, Tables: []string{"round_alive_counts"},
		Inputs: []string{InAliveRule}, Upstream: []string{"RoundAttribution", "KillCredit"}, Entry: []string{"AliveCounts"}},
	// TradeOpps is the ONE trade predicate (the credited trade of a death, its
	// answered set). PlayerRounds (KAST "T") and KillTags (traded / untraded) read
	// that set, so it sits before them in ComputeContextDeferCareer order.
	{Name: "TradeOpps", Version: 2, Tables: []string{"match_trade_opps", "match_trade_forced_opps", "trade_kill_tags"},
		Inputs: []string{InTradeWindow, InTradeDistance, InTickRate}, Thresholds: []string{"UTIL_DEFAULT_TICK_RATE"},
		Upstream: []string{"RoundAttribution"}, Entry: []string{"tradeOppCounts"}},
	{Name: "PlayerRounds", Version: 4, Tables: []string{"player_round_stats"},
		Upstream: []string{"RoundAttribution", "KillCredit", "TradeOpps"}, Entry: []string{"PlayerRounds"}},
	{Name: "KillTags", Version: 3, Tables: []string{"kill_tags"},
		Upstream: []string{"RoundAttribution", "TradeOpps"}, Entry: []string{"KillTags"}},
	{Name: "DeathUtility", Version: 1, Tables: []string{"death_utility"},
		Inputs: []string{InUtilPrices}, Upstream: []string{"RoundAttribution", "KillCredit"}, Entry: []string{"DeathUtility"}},
	// DeathDrops is the inferred death-drop rule (the kill's stored last-held utility,
	// the death inventory, the utility prices' tiebreak). Its inputs are stored facts
	// and the price table only, so a price change re-derives it and nothing else.
	{Name: "DeathDrops", Version: 3, Tables: []string{"death_drops"},
		Inputs: []string{InUtilPrices}, Upstream: []string{"RoundAttribution"}, Entry: []string{"DeathDrops"}},
	// Classify reads each side's team and the switch indexes from TeamSides (no side-switch rule of its own).
	{Name: "Classify", Version: 4, Tables: []string{"round_classifications", "round_side_classes"},
		Inputs: []string{InBuy}, Upstream: []string{"TeamSides"}, Entry: []string{"Classify"}},
	// FlashPairs is the in-memory flash → blind pairing (no table of its own):
	// Utility consumes it, and FlashBlinds writes its rows.
	// FlashPairs and Utility share matchedThrows, which consumes GrenadeLinks.
	{Name: "FlashPairs", Version: 2, Inputs: []string{InTickRate},
		Thresholds: []string{"UTIL_FLASH_WINDOW_S", "UTIL_PAIR_WINDOW_S", "UTIL_DEFAULT_TICK_RATE"},
		Upstream:   []string{"RoundAttribution", "GrenadeLinks"}, Entry: []string{"FlashPairs"}},
	{Name: "Utility", Version: 2, Tables: []string{"utility_events"},
		Inputs:     []string{InTickRate},
		Thresholds: []string{"UTIL_BURN_WINDOW_S", "UTIL_HE_WINDOW_S", "UTIL_PAIR_WINDOW_S", "UTIL_DEFAULT_TICK_RATE"},
		Upstream:   []string{"RoundAttribution", "FlashPairs", "GrenadeLinks"}, Entry: []string{"Utility"}},
	// FlashBlinds stores the blind rule (the floor flag, the (flash, victim) blind time,
	// the kill that followed the blind): the floor is a declared Input, the kill credit an upstream.
	{Name: "FlashBlinds", Version: 6, Tables: []string{"utility_flash_blinds"},
		Inputs:   []string{InBlindFloor},
		Upstream: []string{"RoundAttribution", "FlashPairs", "Utility", "KillCredit"}, Entry: []string{"FlashBlindRows"}},
	// AimFacts writes the knob-free aim facts (store.ReplaceAimFactsTx): the shots, the
	// counted hits, the encounter sighting facts, the in-encounter shots and the kills with their
	// first damage. It reads the raw events, the encounter tables (EncounterBuild) and the kill
	// credit; its constants are the counter-strafe fraction and the default tick rate.
	{Name: "AimFacts", Version: 6,
		Tables:     []string{"aim_shots", "aim_hits", "aim_encounters", "aim_encounter_shots", "aim_kills"},
		Inputs:     []string{InWeaponSpeeds},
		Thresholds: []string{"COUNTER_STRAFE_FRACTION", "UTIL_DEFAULT_TICK_RATE"},
		Upstream:   []string{"RoundAttribution", "KillCredit", store.EncounterBuildDerivation}, Entry: []string{"AimFacts"}},
	// AimRules interprets the facts under the five aim settings (the analysis_settings rows,
	// declared Inputs): the burst membership of each shot, the engagement and first in-cone shot
	// of each encounter, and the kill grace of each kill.
	{Name: "AimRules", Version: 5,
		Tables:   []string{"aim_shot_rules", "aim_encounter_rules", "aim_kill_rules"},
		Inputs:   []string{InAimEngageWindow, InAimShotCone, InAimTTKGrace, InBurstGap, InBurstMinShots},
		Upstream: []string{"AimFacts"}, Entry: []string{"AimRules"}},
	{Name: "GrenadeLinks", Version: 3, Tables: []string{"grenade_links"},
		Inputs: []string{InTickRate}, Thresholds: []string{"UTIL_PAIR_WINDOW_S", "UTIL_DEFAULT_TICK_RATE"},
		Upstream: []string{"RoundAttribution"}, Entry: []string{"GrenadeLinks", "grenadeLinkTicks"}},
	// ThrowFacts interprets each grenade throw's raw import facts (strength bucket, direction
	// sector, speed) and pairs each throw with the thrower's last held-grenade snapshot (the
	// THROW_SNAP_MAX_TICKS window, the same grenade type). It reads the stored raw values only,
	// so no upstream.
	{Name: "ThrowFacts", Version: 4, Tables: []string{"throw_facts"},
		Inputs:     []string{InTickRate, InThrowSectors},
		Thresholds: []string{"THROW_STRENGTH_LEFT", "THROW_STRENGTH_RIGHT", "THROW_VEL_MAX_GAP_TICKS", "THROW_SNAP_MAX_TICKS", "UTIL_DEFAULT_TICK_RATE"},
		Upstream:   []string{"RoundAttribution"}, Entry: []string{"ThrowFacts"}},
	{Name: "ZoneLinks", Version: 4, Tables: []string{"event_zones"},
		Inputs: []string{InZoneLinkKinds}, Upstream: []string{"RoundAttribution", "Utility"}, Entry: []string{"ZoneLinks"}},
	// EncounterBuild is the encounter build rule (encbuild, run by EncounterBuildStep
	// from the analysis sidecar and the match's events and rounds). Its rows and its
	// stamp commit in one transaction (store.WriteDerivation). Its fingerprint reads
	// the rule (the sampling method and its parameters, the timeline rules: InEncounterRule),
	// the SMOKE_RADIUS fallback, the tick-speed rule (InTickSpeedRule) and the code's
	// encounter.BuildVersion. It runs before ComputeContextDeferCareer whenever its stamp is stale, so the rows
	// it writes are current when AimFacts reads them. It reads the match's own tick rate (a
	// match fact, not a setting) and no zone, so every rate's map carries the same value.
	{Name: store.EncounterBuildDerivation, Version: encounter.BuildVersion,
		Tables:     []string{"encounter_window_samples", "encounters", "encounter_windows"},
		Inputs:     []string{InEncounterRule, InEncounterConstants, InTickSpeedRule},
		Thresholds: []string{"SMOKE_RADIUS", "DOOR_BOUNDARY_WINDOW"},
		Upstream:   []string{"RoundAttribution"},
		// Entry is empty: the build's code lives in encbuild (outside this package's walk).
	},
	// CommSegments is the talk segment rule (internal/commseg, run by commseg.Step from the analysis
	// sidecar's voice section and the match's stored rounds). Its rows and its stamp commit in one
	// transaction (store.WriteDerivation). Its one input is the silence threshold; its stamp is the
	// fingerprint itself (no geometry hash). It runs beside EncounterBuild, not in the compute pass.
	{Name: store.CommSegmentsDerivation, Version: 1, Tables: []string{"comm_segments"},
		Inputs: []string{InCommAnchorRule}, Thresholds: []string{"VOICE_SILENCE_TICKS"}},
	// The rollups below are written by ComputeContextDeferCareer's shared body but are not
	// per-match derivations: no stamp, and their own invariants are tested
	// where they live.
	{Name: "CareerRebuild", Version: 1, Tables: []string{"player_career"}, Upstream: []string{"TeamSides"}, Rollup: true},
}

// computeStampedNames is the per-match derivations ComputeContextDeferCareer stamps, in registry
// (ComputeContextDeferCareer) order: every entry that writes tables, is not a rollup, and is not
// run by its own step (EncounterBuild and CommSegments write their own stamps). compute's
// progress total is its length plus the career rebuild, so the progress
// bar's units track the registry and never a hand-kept count.
func computeStampedNames() []string {
	out := make([]string, 0, len(Derivations))
	for _, d := range Derivations {
		if len(d.Tables) == 0 || d.Rollup || d.Name == store.EncounterBuildDerivation || d.Name == store.CommSegmentsDerivation {
			continue
		}
		out = append(out, d.Name)
	}
	return out
}

// DerivationNamed returns the registry entry with the given name.
func DerivationNamed(name string) (Derivation, bool) {
	for _, d := range Derivations {
		if d.Name == name {
			return d, true
		}
	}
	return Derivation{}, false
}

// inputValue is the canonical encoding of one declared input's VALUE.
func inputValue(name string, cfg Config) (string, error) {
	if v, ok := codeRuleValue(name); ok {
		return v, nil
	}
	switch name {
	case InTradeWindow:
		return strconv.FormatFloat(cfg.TradeWindowS, 'g', -1, 64), nil
	case InTradeDistance:
		return strconv.Itoa(cfg.TradeOppDistance), nil
	case InBuy:
		b, err := json.Marshal(cfg.Buy)
		if err != nil {
			return "", fmt.Errorf("couldn't encode the buy rules: %w", err)
		}
		return string(b), nil
	case InTickRate:
		return strconv.FormatFloat(cfg.tr(), 'g', -1, 64), nil
	case InUtilPrices:
		return canonicalPrices(cfg.UtilityPrices), nil
	case InWeaponSpeeds:
		return canonicalWeaponSpeeds(cfg.WeaponSpeeds), nil
	case InFreePistolPrices:
		return canonicalPrices(cfg.FreePistolPrices), nil
	case InGameSettings:
		// Only the loss bonus amounts: the HE reach is not a LossBonus input.
		amounts := map[string]int{}
		for _, name := range models.CfgSettingKeys {
			if v, ok := cfg.GameSettings[name]; ok {
				amounts[name] = v
			}
		}
		return canonicalPrices(amounts), nil
	case InBlindFloor:
		return strconv.FormatFloat(cfg.BlindFloorMS, 'g', -1, 64), nil
	case InAimEngageWindow:
		return strconv.FormatFloat(cfg.AimEngageWindowMS, 'g', -1, 64), nil
	case InAimShotCone:
		return strconv.FormatFloat(cfg.AimShotConeDeg, 'g', -1, 64), nil
	case InAimTTKGrace:
		return strconv.FormatFloat(cfg.AimTTKGraceMS, 'g', -1, 64), nil
	case InBurstGap:
		return strconv.FormatFloat(cfg.BurstGapMS, 'g', -1, 64), nil
	case InBurstMinShots:
		return strconv.FormatFloat(cfg.BurstMinShots, 'g', -1, 64), nil
	case InEncounterRule:
		if cfg.EncounterRule != "" {
			return cfg.EncounterRule, nil
		}
		return encounter.DefaultRuleCanonical(), nil
	}
	return "", fmt.Errorf("derivation input %q has no encoding", name)
}

// canonicalWeaponSpeeds encodes the weapons' max run speeds as "key=speed" pairs in key
// order (the fingerprint form: a changed, added or removed weapon changes the text).
func canonicalWeaponSpeeds(speeds map[string]float64) string {
	keys := make([]string, 0, len(speeds))
	for k := range speeds {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	var b strings.Builder
	for _, k := range keys {
		fmt.Fprintf(&b, "%s=%s;", k, strconv.FormatFloat(speeds[k], 'g', -1, 64))
	}
	return b.String()
}

// canonicalPrices encodes a price table as "name=price" pairs in name order (the
// fingerprint form: a changed, added or removed price changes the text).
func canonicalPrices(prices map[string]int) string {
	names := make([]string, 0, len(prices))
	for name := range prices {
		names = append(names, name)
	}
	slices.Sort(names)
	var b strings.Builder
	for _, name := range names {
		fmt.Fprintf(&b, "%s=%d;", name, prices[name])
	}
	return b.String()
}

// thresholdValue is the canonical encoding of one thresholds registry entry.
func thresholdValue(name string) (string, error) {
	for _, e := range thresholds.All {
		if e.Name == name {
			return strconv.FormatFloat(e.Value, 'g', -1, 64), nil
		}
	}
	return "", fmt.Errorf("threshold %q is not in the thresholds registry", name)
}

// Fingerprints returns the fingerprint of every per-match derivation under
// cfg. Rollups have none. The zone set is not a fingerprint input: a zone-set
// write deletes the affected matches' ZoneLinks stamps (store zoneSetChanged). The fingerprint is the hex sha256 of a
// canonical text form (see Fingerprint).
func Fingerprints(cfg Config) (map[string]string, error) {
	out := make(map[string]string, len(Derivations))
	for _, d := range Derivations {
		if d.Rollup {
			continue
		}
		if _, err := fingerprintOf(d.Name, cfg, out); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// fingerprintOf computes (memoised in memo) one derivation's fingerprint,
// recursing into its upstreams first.
func fingerprintOf(name string, cfg Config, memo map[string]string) (string, error) {
	if fp, ok := memo[name]; ok {
		return fp, nil
	}
	d, ok := DerivationNamed(name)
	if !ok {
		return "", fmt.Errorf("derivation %q is not registered", name)
	}
	h := sha256.New()
	if _, err := fmt.Fprintf(h, "derivation %s version %d\n", d.Name, d.Version); err != nil {
		return "", err
	}
	inputs := slices.Clone(d.Inputs)
	slices.Sort(inputs)
	for _, in := range inputs {
		v, err := inputValue(in, cfg)
		if err != nil {
			return "", err
		}
		if _, err := fmt.Fprintf(h, "input %s=%s\n", in, v); err != nil {
			return "", err
		}
	}
	thr := slices.Clone(d.Thresholds)
	slices.Sort(thr)
	for _, t := range thr {
		v, err := thresholdValue(t)
		if err != nil {
			return "", err
		}
		if _, err := fmt.Fprintf(h, "threshold %s=%s\n", t, v); err != nil {
			return "", err
		}
	}
	ups := slices.Clone(d.Upstream)
	slices.Sort(ups)
	for _, u := range ups {
		fp, err := fingerprintOf(u, cfg, memo)
		if err != nil {
			return "", err
		}
		if _, err := fmt.Fprintf(h, "upstream %s=%s\n", u, fp); err != nil {
			return "", err
		}
	}
	fp := hex.EncodeToString(h.Sum(nil))
	memo[name] = fp
	return fp, nil
}

// EncounterBuildFingerprintFor is the EncounterBuild fingerprint under the rule
// text (encounter.RuleText): the published (global) fingerprint for the rule.
func EncounterBuildFingerprintFor(rule string) (string, error) {
	return fingerprintOf(store.EncounterBuildDerivation, Config{EncounterRule: rule}, map[string]string{})
}

// CommSegmentsFingerprint is the CommSegments stamp a talk segment build writes: the
// fingerprint under the live thresholds (it declares no other input).
func CommSegmentsFingerprint() (string, error) {
	return fingerprintOf(store.CommSegmentsDerivation, Config{}, map[string]string{})
}

// EncounterBuildStamp is the stamp one match's EncounterBuild build writes: the
// global fingerprint under rule, then the content hash of that match's map's
// render and door geometry (encounter.GeometryCache.ContentHash). The two are
// joined as "<fingerprint>:<geometry hash>", so the fingerprint is the first 64
// characters (stampCurrentSQL reads it there). A build under the same rule on a
// re-exported map therefore writes a different stamp and goes stale.
func EncounterBuildStamp(rule, geometryHash string) (string, error) {
	fp, err := EncounterBuildFingerprintFor(rule)
	if err != nil {
		return "", err
	}
	return fp + ":" + geometryHash, nil
}

// LiveFingerprints is the live per-derivation fingerprint map the store
// publishes (store.PublishFingerprints, SetConfig): the fingerprints of the
// rules in input, under the default tick rate (ConfigFrom with 0). It is the
// default-rate entry of LiveFingerprintsByRate's map.
func LiveFingerprints(in store.AnalysisInput) (map[string]string, error) {
	return Fingerprints(ConfigFrom(in.Config, in.Buy, 0))
}

// LiveFingerprintsByRate is the live fingerprint map for EVERY tick rate a
// publish must cover (store.FingerprintTickRates — the library's distinct
// effective rates plus the default): the default-rate entry is
// LiveFingerprints's own map, each other rate's is Fingerprints under
// ConfigFrom at that rate. One map per rate because InTickRate is a declared
// input of several derivations: their fingerprint differs per rate, and a
// match's stamp is judged against the row published for the match's own rate
// (a demo recorded at any other rate would read out-of-date forever).
func LiveFingerprintsByRate(st *store.Store, in store.AnalysisInput) (map[float64]map[string]string, error) {
	rates, err := st.FingerprintTickRates()
	if err != nil {
		return nil, err
	}
	out := make(map[float64]map[string]string, len(rates))
	for _, rate := range rates {
		if rate == DefaultTickRate {
			fps, err := LiveFingerprints(in)
			if err != nil {
				return nil, err
			}
			out[rate] = fps
			continue
		}
		fps, err := Fingerprints(ConfigFrom(in.Config, in.Buy, rate))
		if err != nil {
			return nil, err
		}
		out[rate] = fps
	}
	return out, nil
}

// PublishLiveFingerprints publishes the stored rules' live fingerprints, one
// map per tick rate the library needs (store.PublishFingerprintsByRate). The
// service calls it at startup, so an upgrade that moved a derivation's
// Version bumps the metrics it reaches, and after a write that moved the rule
// inputs outside SetConfig (an equipment price set — the extraction now
// publishes those inside its own transaction, store.ApplyExtraction).
func PublishLiveFingerprints(st *store.Store) error {
	in, err := st.GetAnalysisInput()
	if err != nil {
		return err
	}
	fps, err := LiveFingerprintsByRate(st, in)
	if err != nil {
		return err
	}
	return st.PublishFingerprintsByRate(fps)
}

// EnsureMatchRatePublished publishes the live fingerprints when the match's
// effective tick rate has no published row yet — the import path's publish
// point. Imports, a rules save and a price extraction are the only writers,
// and an import is not one of them: a library's first match at a new rate
// would otherwise be analysed under a rate with no row, and read behind until
// the next restart or rules save. A rate that is already published costs one
// probe and nothing else. A new rate's publish counts every derivation as
// changed (publishFingerprintsTx), so it bumps the analysis-touching metrics
// once; an unchanged default-rate row is not bumped.
func EnsureMatchRatePublished(st *store.Store, matchID int64) error {
	published, err := st.MatchRatePublished(matchID)
	if err != nil {
		return err
	}
	if published {
		return nil
	}
	return PublishLiveFingerprints(st)
}

// commAnchorRuleCanonical is the talk anchor rule's canonical text, the value of input
// comm_anchor_rule. internal/commseg applies this rule (Anchor, Run): a change here must
// change the text, so the CommSegments fingerprint moves and the matches are rebuilt.
func commAnchorRuleCanonical() string {
	return "grid=1s: the grid point is the largest multiple of round(match tick rate) at or before " +
		"the segment's start tick, not before its round's start; no interpolation; " +
		"status: sampled = the speaker's counted sample at the grid point has a position, " +
		"dead = alive bit off, no_sample = any other case; " +
		"zone = zones.Resolver over the map's active zone set and pack floor layers (floor-aware), " +
		"label or name, NULL when none"
}
