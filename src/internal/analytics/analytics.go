// Package analytics is the M3 computation core: pure functions
// that derive the stored analytics rows — round classifications, KAST
// player-rounds, kill tags, utility pairings and the
// economy view — from extracted events/rounds plus the versioned rules
// config. Every function is unit-testable with synthetic event sets;
// Compute is the store orchestration (read → derive → replace → career
// rebuild). The combat damage conversions are NOT derived here: they
// are metric seeds — dmg_no_kill / kill_conversion over the EXISTS
// construct (plan §7 M3, 2026-11-17) —
// with ONE stored exception: the
// trade-opportunity counts (tradeopps.go) are derived here at analyze
// time, stored in match_trade_opps, and read back only as metric rows
// (`missed_trades` / `match_trade_rate` over that source).
//
// # Documented v1 limitations (heuristics need UI badges)
//
//   - Round label (round_classifications) is the buy class of the
//     LOWER-equip side of a non-pistol round (ties → CT); the per-side
//     classes (round_side_classes — ClassCT/ClassT/ClassWhy* on the
//     economy view) come from the SAME Classify pass, stored at analyze
//     time and read verbatim (owner, 2026-11-12: read-time thresholding
//     of rule outputs is forbidden — the retired read-time fill,
//     EconomyRows, survives only as the reference oracle in
//     eco_equivalence_test.go).
//   - Pistol rounds (round_classifications.label = "pistol") are round 1
//     and the first round after the first side switch, never an overtime
//     round (classify.go pistolRound; rules.RegulationRounds bounds it).
//   - Per-player money_start/equip/spent come from the extractor's
//     round-end prop samples (m_iStartAccount / m_unRoundStartEquipmentValue
//     / m_iCashSpentThisRound — round_player_money; owner ruling
//     2026-11-18 "implement the per-round money data", replacing the
//     v1 always-0 placeholder). A player-round without a sample keeps
//     the columns' absence-as-zero default (disconnected before round
//     end, or the demo carried no start-account prop).
//   - Kill tag kinds are opening|trade|traded|untraded; the entry kind is
//     deferred (player_stats.entry_kills from the extractor already covers
//     per-player entry attribution). The trade rows are the trade-kill rule
//     of tradeopps.go (one row per credited opportunity, in trade_kill_tags),
//     the one definition of a trade kill.
//   - opportunities, attempts, traded deaths and mate deaths
//     (match_trade_opps; DESIGN 4.4) are derived from the death_positions
//     the extractor stores at each death tick, gated on
//     cfg.TradeOppDistance (default 1000u, inclusive) and cfg.TradeWindowS.
//     The rule runs HERE at analyze time (tradeopps.go — AGENTS.md
//     "Analysis-rule derived values").
//
// Round eligibility: CountedRounds is the canonical filter and today an
// identity — the extractor discards knife/warmup rounds at ingest, so
// every stored round is counted play (index-based rules such as the MR12
// pistol stride therefore never see a knife round).
package analytics

import (
	"fmt"
	"sort"

	"github.com/ChristianWSmith/spectra/internal/encounter"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/thresholds"
)

// Config is the versioned rules input for the analytics pass. TickRate is
// needed to convert the seconds-based windows (trade window, utility
// pairing) into ticks — Compute fills it from the match row; a value <= 0
// means 64 (CS2's fixed simulation rate). TradeOppDistance is the
// trade-opportunity radius (world units) the stored match_trade_opps
// counts gate on — see tradeopps.go.
//
// Buy carries the four SIDE-SPECIFIC team thresholds (owner brief
// 2026-12-06), derived by store.GetAnalysisInput from the loadout
// definitions plus the current extracted prices — never a global pair.
// Buy.Ready is false when the prices are unavailable (nothing extracted
// yet): Classify then stores no round classes rather than guessing a
// threshold, and the Economy view shows its honest "unknown" chip until a
// price write moves the published fingerprints and the match re-analyzes.
type Config struct {
	TradeWindowS     float64
	Buy              models.BuyRules
	TradeOppDistance int
	TickRate         float64
	// BlindFloorMS is the flash blind floor (ms) the FlashBlinds rule stores (InBlindFloor).
	BlindFloorMS float64
	// The aim rules (AimRules reads them: InAim*, InBurst*).
	AimEngageWindowMS float64
	AimShotConeDeg    float64
	AimTTKGraceMS     float64
	BurstGapMS        float64
	BurstMinShots     float64
	// EncounterRule is the EncounterBuild rule's canonical text (encounter.RuleText of the
	// visibility settings). Empty = the default rule (encounter.DefaultRuleCanonical).
	EncounterRule string
	// UtilityPrices are the utility grenades' extracted list prices (Buy.UtilityPrices,
	// canonical names): the DeathUtility derivation's valuation input. Absent = not priced.
	UtilityPrices map[string]int
	// WeaponSpeeds are the weapons' max run speeds (Buy.WeaponSpeeds, weapon_key ->
	// units/s): the AimFacts counter-strafe judgment reads them. Absent = no threshold.
	WeaponSpeeds map[string]float64
}

// thresholds returns the team equipment thresholds one side's freeze-end
// equip is compared against — THE side selection of the buy rule (the
// round's sides are "ct" / "t"; ties, unknown sides and everything else
// never pick a threshold here).
func (c Config) thresholds(side string) (force, full int) {
	if side == "ct" {
		return c.Buy.Thresholds.ForceCT, c.Buy.Thresholds.FullCT
	}
	return c.Buy.Thresholds.ForceT, c.Buy.Thresholds.FullT
}

// playerFull returns the PER-PLAYER full-buy loadout value of one side —
// the Hero buy's threshold (owner brief 2026-12-06): one player at or
// above it (with the side's team total under force) makes the side a Hero
// buy. It is the full loadout's own one-player value, never ×5 like the
// team threshold, never independently configurable, and never scaled by
// how many players are connected.
func (c Config) playerFull(side string) int {
	if side == "ct" {
		return c.Buy.Thresholds.PlayerFullCT
	}
	return c.Buy.Thresholds.PlayerFullT
}

// DefaultTickRate is the CS2 fixed simulation rate used when Config's is
// unset.
const DefaultTickRate = thresholds.UtilDefaultTickRate

// encounterRuleOf is the EncounterBuild rule text a stored config names. A config
// with no visibility density (VisGridN 0, which the store never holds: its seeded
// defaults and SetAnalysisConfig's bounds start at 2) names the default rule, so a
// bare config literal means the defaults rather than an invalid rule.
func encounterRuleOf(c models.AnalysisConfig) string {
	if c.VisGridN == 0 {
		return ""
	}
	return encounter.RuleText(c.VisGridN, c.VisRequired, c.VisMinTicks, c.VisGapTicks, c.VisMaxDistance)
}

// ConfigFrom builds the analytics rules input from a stored config row
// (models.AnalysisConfig) — the ONE constructor shared by the import
// pipeline (library.analyze), AnalyticsService.RecomputeAnalysis and
// AnalyticsService.RecomputeAll, so a rule field can never be dropped
// from one call site. The economy READS (AnalyticsService.GetEconomy,
// report.BuildMatchData) no longer construct a Config at all: they fetch
// the classes Compute already derived under this config. tickRate <= 0
// means "not known here": Compute then fills Config.TickRate from the
// match row, and Config.tr falls back to DefaultTickRate (every current
// caller passes 0 for that reason).
func ConfigFrom(c models.AnalysisConfig, buy models.BuyRules, tickRate float64) Config {
	return Config{
		TradeWindowS:      c.TradeWindowS,
		Buy:               buy,
		TradeOppDistance:  c.TradeOppDistance,
		TickRate:          tickRate,
		BlindFloorMS:      c.BlindFloorMS,
		AimEngageWindowMS: c.AimEngageWindowMS,
		AimShotConeDeg:    c.AimShotConeDeg,
		AimTTKGraceMS:     c.AimTTKGraceMS,
		BurstGapMS:        c.BurstGapMS,
		BurstMinShots:     c.BurstMinShots,
		EncounterRule:     encounterRuleOf(c),
		UtilityPrices:     buy.UtilityPrices,
		WeaponSpeeds:      buy.WeaponSpeeds,
	}
}

// Type aliases: the row vocabulary lives in internal/models (store and
// analytics must both produce/consume it without an import cycle).
type (
	RoundInfo        = models.RoundInfo
	RoundEconomyView = models.RoundEconomyView
	PlayerRef        = models.PlayerRef
	Classification   = models.RoundClassification
	RoundSideClass   = models.RoundSideClass
	PlayerRound      = models.PlayerRoundStat
	KillTag          = models.KillTag
	UtilityEvent     = models.UtilityEvent
)

// tr returns the effective tick rate for cfg.
func (c Config) tr() float64 {
	if c.TickRate <= 0 {
		return DefaultTickRate
	}
	return c.TickRate
}

// ticks converts a seconds window into ticks (rounded, ≥ 0).
func (c Config) ticks(seconds float64) int {
	t := int(seconds*c.tr() + 0.5)
	if t < 0 {
		return 0
	}
	return t
}

// sortedEvents returns events ordered by seq (defensive copy — pure
// functions never mutate their input).
func sortedEvents(events []models.Event) []models.Event {
	out := make([]models.Event, len(events))
	copy(out, events)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Seq < out[j].Seq })
	return out
}

// CountedRounds returns the rounds eligible for stats, preserving number
// order. It is today an IDENTITY over its input: the extractor discards
// knife/warmup/post-match rounds at ingest (extract.agg.roundStart — the
// rows are never stamped), so the rounds table holds only counted play.
// The function survives as THE canonical Go predicate — its callers
// iterate its result — with the extract discard as its cross-reference
// (the SQL twin `warmup = 0 AND pregame = 0` in store.GetEconomy died
// with the columns). If a non-counted round ever reaches this input
// again, this is the ONE place the filter returns.
func CountedRounds(rounds []RoundInfo) []RoundInfo {
	out := make([]RoundInfo, len(rounds))
	copy(out, rounds)
	return out
}

// resolveRoundSides returns the extractor's exact per-round freeze-end
// sides for one round, or nil when the round has no stored sample (a round
// without exact sides gets NO side-derived rows downstream — sides are
// never guessed from final sides here).
func resolveRoundSides(exact map[int]map[string]string, round int) map[string]string {
	if m, ok := exact[round]; ok && len(m) > 0 {
		return m
	}
	return nil
}

// sortedPlayerRefs orders players by SteamID for stable output.
func sortedPlayerRefs(players []PlayerRef) []PlayerRef {
	out := make([]PlayerRef, len(players))
	copy(out, players)
	sort.SliceStable(out, func(i, j int) bool { return out[i].SteamID < out[j].SteamID })
	return out
}

// nameOf builds a steamID → display-name map from the player refs.
func nameOf(players []PlayerRef) map[string]string {
	m := make(map[string]string, len(players))
	for _, p := range players {
		m[p.SteamID] = p.Name
	}
	return m
}

// sameSide reports whether two observed sides are both known and equal
// (an unknown side never matches — permissive attribution for bots /
// unassigned players).
func sameSide(a, b string) bool { return a != "" && a == b }

// buyClassAllSides classifies both sides of one round via buyClass,
// each against ITS side's thresholds (returning ctLabel, ctWhy, tLabel,
// tWhy).
func buyClassAllSides(equipCT, equipT int, players map[string][]int, cfg Config, pistol bool) (string, string, string, string) {
	ct, ctWhy := buyClass(equipCT, players["ct"], cfg, "ct", pistol)
	t, tWhy := buyClass(equipT, players["t"], cfg, "t", pistol)
	return ct, ctWhy, t, tWhy
}

// fmtExplanation builds the stored round explanation from both sides.
func fmtExplanation(ctWhy, tWhy, label string) string {
	return fmt.Sprintf("CT: %s; T: %s; round label = %s (lower-equip side, ties → CT)", ctWhy, tWhy, label)
}
