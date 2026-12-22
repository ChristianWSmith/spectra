package models

import (
	"time"

	"github.com/ChristianWSmith/spectra/internal/thresholds"
)

// M3 (Deep Match Analytics) row vocabulary. These types flow between
// internal/store (persistence), internal/analytics (pure computation) and
// the frontend services; they live here because analytics imports store
// (ComputeContextDeferCareer orchestration) so store cannot import analytics — models is the
// shared vocabulary both sides may depend on (package docs).

// The trade-kill rule's defaults (tradeopps.go): a teammate of the victim
// who kills the killer within DefaultTradeWindowS seconds of the death,
// while living within DefaultTradeOppDistance world units (inclusive) of
// the death position, is a trade kill. These are the ONE source of the
// defaults: store.DefaultConfig seeds from them and the docs refer to them.
const (
	DefaultTradeWindowS     = thresholds.TradeWindowS
	DefaultTradeOppDistance = thresholds.TradeOppDistance
)

// The accepted trade-window range in seconds (inclusive), from the threshold
// registry (the ONE written copy). The Analysis Primitives input carries the
// same bounds; SetAnalysisConfig enforces them.
const (
	MinTradeWindowS = thresholds.TradeWindowMinS
	MaxTradeWindowS = thresholds.TradeWindowMaxS
)

// AnalysisConfig is the single-row analysis_config: the
// heuristic thresholds. Every threshold here is an analysis-rule INPUT
// whose OUTPUTS are stored at analyze time — trade window →
// trade_kill_tags (the trade kills, counted per teammate) and the forced subset of match_trade_opps —
// owner, 2026-12-06), trade-opp distance → match_trade_opps — so a save
// that changes a value moves the published analysis fingerprints, the
// affected matches go behind and RecomputeAll rewrites their stored rows
// (AGENTS.md
// "Analysis-rule derived values": read-time thresholding of rule outputs
// is forbidden). Saving identical values is a no-op — see
// AnalyticsService.SetAnalysisConfig.
//
// The buy thresholds are NOT here: they are the four loadout item-lists
// (models.BuyLoadouts, persisted in buy_loadouts) DERIVED against the
// current extracted prices on every read (models/buyloadouts.go). The
// analysis_config eco_full_buy / eco_force columns are retired — nothing
// reads them; an old database keeps them as dead columns (pre-release
// policy: no ensure-column/ALTER path).
type AnalysisConfig struct {
	TradeWindowS float64 `json:"tradeWindowS"`
	// BlindFloorMS is the user-settable flash blind floor (milliseconds): a blind
	// shorter than this is not counted as blinded. Stored in analysis_settings
	// (blind_floor_ms); the cap is the game maximum and is not settable.
	BlindFloorMS float64 `json:"blindFloorMS"`
	// TradeOppDistance is the trade-opportunity radius in world units
	// (default 1000, inclusive): a living teammate of the victim within
	// this distance of the victim's death position at the death tick is a
	// trade opportunity (DESIGN 4.4). The positions are stored at extract
	// time (death_positions); this threshold is applied at ANALYZE time by
	// analytics.ComputeContextDeferCareer — the counts are stored per match in
	// match_trade_opps, so a change moves
	// the published fingerprints → the match goes behind → RecomputeAll
	// rewrites them
	// (owner, 2026-11-12: read-time thresholding of rule outputs is
	// forbidden — AGENTS.md "Analysis-rule derived values").
	TradeOppDistance int `json:"tradeOppDistance"`
	// The aim rules (analysis_settings; the AimRules derivation reads them):
	// AimEngageWindowMS is the engagement window after a sighting (ms), AimShotConeDeg
	// the shot cone (degrees), AimTTKGraceMS the kill grace after an encounter (ms),
	// BurstGapMS the largest gap inside a burst (ms) and BurstMinShots the shortest
	// burst (shots). Stored as numbers; the whole-number ones are whole in practice.
	AimEngageWindowMS float64 `json:"aimEngageWindowMS"`
	AimShotConeDeg    float64 `json:"aimShotConeDeg"`
	AimTTKGraceMS     float64 `json:"aimTTKGraceMS"`
	BurstGapMS        float64 `json:"burstGapMS"`
	BurstMinShots     float64 `json:"burstMinShots"`
	// The encounter visibility rule (analysis_settings; the EncounterBuild derivation
	// reads them): VisGridN is the visible-face grid's points per box edge (2..5),
	// VisRequired the points needed (>= 1), VisMinTicks the shortest sighting in ticks,
	// VisGapTicks the gap tolerance in ticks and VisMaxDistance the farthest pair
	// distance in world units (0 = unlimited). Zero min/gap/distance are off.
	VisGridN       int `json:"visGridN"`
	VisRequired    int `json:"visRequired"`
	VisMinTicks    int `json:"visMinTicks"`
	VisGapTicks    int `json:"visGapTicks"`
	VisMaxDistance int `json:"visMaxDistance"`
}

// RoundInfo is one round's summary for the analytics pass (read from the
// rounds table). Number is the dense counted-round index: the extractor
// discards knife/warmup rounds at ingest, so every stored round is
// counted play (analytics.CountedRounds is a documented identity over
// this set).
type RoundInfo struct {
	Number        int    `json:"number"`
	Winner        string `json:"winner"` // "ct" | "t" | ""
	StartTick     int    `json:"startTick"`
	EndTick       int    `json:"endTick"` // the win tick, not the round's end
	FreezeEndTick int    `json:"freezeEndTick"`
	EquipCT       int    `json:"equipCT"`
	EquipT        int    `json:"equipT"`
}

// RoundEconomyView is one side's economy sample for one round (the
// round_economy read shape the classification pass consumes).
type RoundEconomyView struct {
	Round           int    `json:"round"`
	Side            string `json:"side"`
	EquipValue      int    `json:"equipValue"`
	MoneySampledSum int    `json:"moneySampledSum"`
	MoneySamples    int    `json:"moneySamples"`
}

// PlayerRef is one match participant's identity for the analytics pass.
type PlayerRef struct {
	SteamID string `json:"steamId"`
	Name    string `json:"name"`
	Side    string `json:"side"` // final side "ct" | "t" ("" unknown)
	// IsBot is players.is_bot (extract's demoinfocs Player.IsBot). The
	// analytics pass drops bots from PlayerRounds entirely (ruling
	// 2026-11-17: no per-round rows for rounds a bot never existed —
	// every consumer of player_round_stats is per-player-addressed and
	// no picker can address a bot); the flag rides along so the REPLAY
	// roster can apply the replay exception (a bot is listed only while
	// it is filling in for a disconnected human — see frontend
	// lib/replay/playercard.js presentAt) and so the drop rule has its
	// input at hand.
	IsBot bool `json:"isBot"`
}

// RoundClassification is one round_classifications row: the stored buy-class
// label and the REQUIRED human-readable explanation
// (transparent rules).
type RoundClassification struct {
	MatchID     int64   `json:"matchId"`
	Round       int     `json:"round"`
	Label       string  `json:"label"` // pistol|eco|hero|force|full (v1)
	Confidence  float64 `json:"confidence"`
	Explanation string  `json:"explanation"`
}

// RoundSideClass is one round_side_classes row: the STORED buy class of
// ONE side of one counted round, with the REQUIRED why string (transparent
// rules). Derived at analyze time from the run's config —
// analytics.Classify → store.ReplaceRoundSideClasses — and read back by
// store.GetEconomy; never re-classified at read time (AGENTS.md
// "Analysis-rule derived values": read-time thresholding of rule outputs
// is forbidden). Side is "ct" | "t". Team (metrics expansion §5) is the
// sideparity teamKeyAt key of that side in that round — the team's FINAL
// side, stamped in ComputeContextDeferCareer beside the class that owns it (” for an
// unknown side: excluded from team-subject grouping, never guessed); a
// round-grain row would carry both teams and gets no team.
type RoundSideClass struct {
	MatchID int64  `json:"matchId"`
	Round   int    `json:"round"`
	Side    string `json:"side"`
	Class   string `json:"class"` // pistol|eco|hero|force|full (v1)
	Why     string `json:"why"`
	Team    string `json:"team"` // team key: the team's final side ('ct'|'t'), '' = unknown
	// Verdict is the side's round verdict against the other side's class:
	// favorite | underdog | even, '' = unknown (either class unknown; stored NULL).
	Verdict string `json:"verdict"`
	// BuyGroup is the side's buy group for the saving-round metrics: "saving"
	// when Class is eco or force (analytics.buyGroupOf), '' otherwise.
	BuyGroup string `json:"buyGroup"`
}

// PlayerRoundStat is one player_round_stats row: per-player-per-round combat
// facts including the KAST decomposition. MoneyStart/Equip/Spent are the
// extractor's round-end money samples (round_player_money): the account
// at round start before buys (m_iStartAccount), the equipment carried in
// before freeze-time buys (m_unRoundStartEquipmentValue) and the round's
// spend once the buy period closed (m_iCashSpentThisRound); a
// player-round without a sample reads 0 (absence-as-zero, owner ruling
// 2026-11-18).
type PlayerRoundStat struct {
	MatchID    int64  `json:"matchId"`
	Round      int    `json:"round"`
	SteamID    string `json:"steamId"`
	Name       string `json:"name"`
	Traded     bool   `json:"traded"`
	KAST       bool   `json:"kast"`
	MoneyStart int    `json:"moneyStart"`
	Equip      int    `json:"equip"`
	Spent      int    `json:"spent"`
	// Side is the player's freeze-end side sample for this round
	// (round_player_sides' exact value; "" = no sample — never guessed).
	Side string `json:"side"`
	// KillTier is the round's multi-kill tier of this player: min(counted
	// kills, 5) at two kills or more, 0 below (the 2K..5K tiers; a five-kill
	// round and any longer one are the 5K tier).
	KillTier int `json:"killTier"`
	// Won is 1 when rounds.winner equals Side (the per-round twin of
	// player_stats.won; 0 for an unknown side or undecided round).
}

// Clutch is one 1vN clutch as store.ClutchRows computes it from the roster and events
// (a clutches row, derived by analytics.Clutches at analyze time). KillTicks is a JSON array of int ticks.
type Clutch struct {
	MatchID      int64  `json:"matchId"`
	Round        int    `json:"round"`
	Size         int    `json:"size"` // 1vN → N (opponents alive at start)
	SteamID      string `json:"steamId"`
	Name         string `json:"name"`
	StartTick    int    `json:"startTick"` // last-teammate death tick
	EndTick      int    `json:"endTick"`   // resolution tick (round end fallback)
	BombState    string `json:"bombState"` // planted|carried|dropped|none
	Equip        int    `json:"equip"`
	Won          bool   `json:"won"`
	KillTicks    string `json:"killTicks"`    // JSON array of int
	ReplayAnchor int    `json:"replayAnchor"` // = StartTick
}

// Kill tag is one kill tags row (kinds: opening|trade|traded|untraded — the
// opening kind is the round's first kill, the entry attribution; the trade kind
// is the trade-kill rule of tradeopps.go).
type KillTag struct {
	MatchID  int64   `json:"matchId"`
	Seq      int     `json:"seq"`
	Tick     int     `json:"tick"`
	Round    int     `json:"round"`
	Kind     string  `json:"kind"`
	ASteam   string  `json:"aSteam"` // all kinds: killer (a = actor)
	AName    string  `json:"aName"`
	BSteam   string  `json:"bSteam"` // victim
	BName    string  `json:"bName"`
	Distance float64 `json:"distance"`
	WonBy    string  `json:"wonBy"` // team of the killer ("ct"|"t")
	// The stored zone of the killer and of the victim (event_zones, read with
	// the tag — heatevents.go's stored-linkage precedent): "" when the kill
	// carries no linkage (no active zone set, no stored position), never a
	// resolved-at-read zone.
	KillerZone string `json:"killerZone"`
	VictimZone string `json:"victimZone"`
	// Stored on the opening row only (kill_tags.traded / kill_tags.weapon; the
	// opening metrics read them): Traded is 1 when the opening kill was answered
	// (a traded row of the same kill exists), Weapon the kill's weapon. Neither
	// is read back by GetKillTags, so the API never carries them (json "-").
	Traded bool   `json:"-"`
	Weapon string `json:"-"`
}

// Assist kinds of a KillCredit row: plain = a credited assist (the
// external-scoreboard convention), flash = a flash assist, "" = no credit.
const (
	AssistPlain = "plain"
	AssistFlash = "flash"
)

// KillCredit is one kill_credit row: the credit flags of ONE live kill event,
// keyed by the event's seq. Facts (round, tick, attacker, victim, assister)
// are not duplicated: readers join events on (match_id, seq). Post-match
// kills have no row.
type KillCredit struct {
	Seq              int    `json:"seq"`
	CountsAsKill     bool   `json:"countsAsKill"`
	TeamKill         bool   `json:"teamKill"`
	CountsAsDeath    bool   `json:"countsAsDeath"`
	IsLeaverSelfKill bool   `json:"isLeaverSelfKill"`
	AssistKind       string `json:"assistKind"` // AssistPlain | AssistFlash | ""
}

// DamageCredit is one damage_credit row: the which-damage-counts flags of ONE
// live damage event, keyed by the event's seq. counts is the damage the metrics
// fold (neither self nor team); team_damage is both sides known and equal;
// self_damage is an unset attacker or attacker = victim; converted is a credited
// kill of the same tick and pair (the damage that converted to a kill).
type DamageCredit struct {
	Seq        int  `json:"seq"`
	Counts     bool `json:"counts"`
	TeamDamage bool `json:"teamDamage"`
	SelfDamage bool `json:"selfDamage"`
	Converted  bool `json:"converted"`
	// Capped is the HP-capped credit of this hit: the raw damage clamped to
	// the victim's remaining HP, replayed per round in seq order
	// (analytics.DamageCredit). It is the value the damage folds sum.
	Capped int `json:"capped"`
}

// UtilityEvent is one utility_events row: a grenade throw paired with its
// nearest same-thrower/same-kind detonation. Tick is always the
// DETONATION tick (a detonation is what emits a row); ThrowTick is the
// paired throw's own tick — 0 when no throw paired, never an interpolated
// throw time — and ThrowX/ThrowY the throw's origin (nil when unknown).
// DetX/DetY stay the honest detonation position (nil when the detonation
// recorded none); readers display the THROW position instead (the
// detonation coordinates are stored data, not the row's place cell).
// Affected is a JSON array of victim SteamID strings.
type UtilityEvent struct {
	MatchID       int64    `json:"matchId"`
	Seq           int      `json:"seq"`
	Tick          int      `json:"tick"`      // detonation tick
	ThrowTick     int      `json:"throwTick"` // paired throw's tick; 0 = unpaired
	Round         int      `json:"round"`
	Thrower       string   `json:"thrower"`
	ThrowerName   string   `json:"throwerName"`
	Kind          string   `json:"kind"` // he|flash|smoke|molotov|incendiary|decoy
	ThrowX        *float64 `json:"throwX,omitempty"`
	ThrowY        *float64 `json:"throwY,omitempty"`
	DetX          *float64 `json:"detX,omitempty"`
	DetY          *float64 `json:"detY,omitempty"`
	Damage        int      `json:"damage"`
	FlashMs       int      `json:"flashMsTotal"`
	Affected      string   `json:"affected"` // JSON array of steamIDs
	Site          string   `json:"site"`
	TrajectoryRef string   `json:"trajectoryRef"`
	// DetSeq is the detonation's events.seq the row was built from. Analytics
	// only (never stored): store.ReplaceUtility numbers Seq from the slice index.
	DetSeq int `json:"-"`
}

// FlashBlind is one flash → blind pair (utility_flash_blinds): a blind paired
// with its nearest same-thrower flash detonation at or before the blind's tick
// whose [detonation tick, detonation tick + 5 s] window covers it — at most one
// flash per blind, never a second row for an overlapping flash. FlashSeq is the
// detonation's
// utility_events.seq once stored (analytics.FlashBlindRows maps it); BlindSeq is
// the blind's events.seq. DurMs is nil when the demo carried no duration.
type FlashBlind struct {
	FlashSeq     int
	BlindSeq     int
	Round        int
	Thrower      string
	Victim       string
	BlindTick    int
	FlashTick    int
	FlashEndTick int
	DurMs        *int
	// The blind rule FlashBlinds stores (analytics.FlashBlindRows): Counts is the
	// blind floor flag, CappedMS the capped (flash, victim) blind time, and the kill
	// that followed the blind inside the window (KillSeq nil when none).
	Counts              bool
	CappedMS            int
	KilledWhileBlind    bool
	KillSeq             *int
	AssistSeq           *int
	Killer              string
	KillerIsThrower     bool
	KillerOnThrowerSide bool
}

// EffectiveTick is the row's throw-based tick — THE display/ordering
// tick: the paired throw's own tick when one is stored (ThrowTick > 0),
// the detonation tick otherwise (the unpaired row's honest fallback — a
// known fact; a throw time that was never observed is never invented).
// The frontend twin is Utility.svelte's effTick() and the report
// template renders this method in its Tick column.
func (u UtilityEvent) EffectiveTick() int {
	if u.ThrowTick > 0 {
		return u.ThrowTick
	}
	return u.Tick
}

// EconomyRow is the raw per-round economy view (rounds ⋈ round_economy ⋈
// round_classifications ⋈ round_side_classes) with loss-bonus
// reconstruction applied. ClassCT/ClassT/ClassWhy* are the STORED per-side
// classes (round_side_classes — written by analytics.ComputeContextDeferCareer at analyze
// time and read verbatim by store.GetEconomy; "" = no stored row = an
// unanalyzed/pre-change match, never a read-time re-classification — the
// UI renders that as its honest "unknown" chip). PistolRound derives from
// the STORED round label (round_classifications.label = "pistol" — the
// round chips' own label, so the two can never disagree). Everything else
// is complete on return. Money* is the sampled freeze-end money sum;
// Spent* is the side's real per-round buy spend (round_economy.spent — Σ
// over the side's players of the delta in the cumulative money-spent
// counter between freeze-time ends; see extract.agg.freezeEnd).
// FreePistol* carries
// round_free_pistols.value — the side's held free spawn-issued
// default-pistol value at that freeze end (granted, not bought): they
// count INSIDE Equip*, so net worth = Equip* + Money* (frontend
// lib/econ.js; CS2.md "Free spawn-issued default pistol"). Per-player
// player_round_stats.spent stays 0 in v1
// (item_equip payloads carry no spend — analytics notes).
type EconomyRow struct {
	Round        int    `json:"round"`
	Winner       string `json:"winner"`
	EquipCT      int    `json:"equipCT"`
	EquipT       int    `json:"equipT"`
	MoneyCT      int    `json:"moneyCT"`
	MoneyT       int    `json:"moneyT"`
	SpentCT      int    `json:"spentCT"`
	SpentT       int    `json:"spentT"`
	FreePistolCT int    `json:"freePistolCT"`
	FreePistolT  int    `json:"freePistolT"`
	ClassCT      string `json:"classCT"`
	ClassT       string `json:"classT"`
	ClassWhyCT   string `json:"classWhyCT"`
	ClassWhyT    string `json:"classWhyT"`
	// LossBonusCT/T: the stored loss bonus (round_loss_bonus.loss_bonus); nil
	// when not stored — never 0 for unknown.
	LossBonusCT *int `json:"lossBonusCT"`
	LossBonusT  *int `json:"lossBonusT"`
	// NetWorthCT/T: the stored net worth (round_economy equip_value + money_sampled_sum, the
	// raw_round_econ_series 'networth' dim); nil when the side has no economy row.
	NetWorthCT *int `json:"netWorthCT"`
	NetWorthT  *int `json:"netWorthT"`
	// MoneyReset is the stored money-era start flag (rounds.money_reset).
	MoneyReset  bool `json:"moneyReset"`
	WonCT       bool `json:"wonCT"`
	WonT        bool `json:"wonT"`
	PistolRound bool `json:"pistolRound"`
	// Label/Explanation are the stored round-level classification
	// (round_classifications), "" when the round has no stored row.
	Label       string `json:"label"`
	Explanation string `json:"explanation"`
}

// CareerRow is one player_career rollup — raw counts only (identity,
// matches, wins), rebuildable from player_stats ⋈ matches. Every
// derived career number (ADR, K/D, HS%, KAST%, openings, trades,
// clutches) is a stored metric row, never a column here.
type CareerRow struct {
	SteamID   string    `json:"steamId"`
	Name      string    `json:"name"`
	Matches   int       `json:"matches"`
	Wins      int       `json:"wins"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// CareerSummary is one player-picker row (ListPlayers).
type CareerSummary struct {
	SteamID  string    `json:"steamId"`
	Name     string    `json:"name"`
	Matches  int       `json:"matches"`
	LastSeen time.Time `json:"lastSeen"`
}

// ProfileHistoryRow is one match-history entry for a player profile.
// Kills, Deaths, Assists, ADR and KASTPct are the STORED match-scope metric
// values (the same `match_kills`/`match_deaths`/`match_assists`/`match_adr`/
// `match_kast` rows the profile's trend reads, never the query-time SQL
// arithmetic or the raw ps.assists select they replaced; design §3.5's D13
// for ADR/KAST, the inferred-conversion W3a swap for the K/D/A triple): nil
// means the match has no FRESH row for that metric, and the profile renders
// the honest "—" in that cell (never a fabricated 0, never a
// fallback-to-Go recomputation).
//
// Side is the player's FINAL side (player_stats.side — the side the
// end-of-demo roster shows, and the input WinFor needs: the final score
// names each side's team, so only the final side maps score → result).
// StartSide is the side the player OPENED the match on — the freeze-end
// sample of their first counted round (round_player_sides ⋈ rounds,
// lowest number — every stored round is counted); "" when the match
// carries no sample (never guessed — the profile renders it as "—").
type ProfileHistoryRow struct {
	MatchID     int64     `json:"matchId"`
	ExtractedAt time.Time `json:"extractedAt"`
	Map         string    `json:"map"`
	Win         *bool     `json:"win"` // stored match_won metric row (1 = won); nil = no fresh row (a dash)
	ScoreCT     int       `json:"scoreCT"`
	ScoreT      int       `json:"scoreT"`
	Side        string    `json:"side"`      // final side (drives Win)
	StartSide   string    `json:"startSide"` // starting side ("" = unknown)
	Kills       *int      `json:"kills"`     // stored `match_kills` metric row; nil = no fresh row
	Deaths      *int      `json:"deaths"`    // stored `match_deaths` metric row; nil = no fresh row
	Assists     *float64  `json:"assists"`   // stored `match_assists` metric row; nil = no fresh row
	ADR         *float64  `json:"adr"`       // stored `match_adr` metric row; nil = no fresh row
	KASTPct     *float64  `json:"kastPct"`   // stored `match_kast` metric row (0..100); nil = no fresh row
	KD          *float64  `json:"kd"`        // stored `match_kd` metric row (a rate); nil = no fresh row
	// CTName/TName are the row's DISPLAY names for the match cell (the score
	// line names TEAMS): the clan name the extract recorded, else
	// `team_<captain>` resolved from team_captains (store.teamDisplayName:
	// clan → captain → ""), else "" — the frontend's neutral Team 1/Team 2
	// fallback. Resolved in the history read itself, never a guess.
	CTName string `json:"ctName"`
	TName  string `json:"tName"`
}

// WinFor reports whether side won the match with the given final score —
// the ONE Go implementation of the win predicate (a tie is not a win; an
// unknown side never wins). Its SQL twin lives in store.RebuildCareer's
// career rollup (`SUM(CASE WHEN (ps.side = 'ct' AND m.score_ct > m.score_t)
// OR (ps.side = 't' AND m.score_t > m.score_ct) …`) — keep the two in sync.
func WinFor(side string, scoreCT, scoreT int) bool {
	return (side == "ct" && scoreCT > scoreT) || (side == "t" && scoreT > scoreCT)
}

// ProfileTrendPoint is one career sparkline point (GetTrend) — the
// point carries everything its tooltip renders: Patch is the demo
// header's flattened CS2 PatchVersion (0 = unknown, never "patch 0") and
// ExtractedAt is the match's IMPORT time (CS2 demos carry no played-at
// date) — the GetTrend tiebreaker inside a patch, and the honest date
// behind the tooltip's "Imported" label (self-contained: points older
// than GetPlayerHistory's 100-row window still date correctly).
type ProfileTrendPoint struct {
	MatchID     int64     `json:"matchId"`
	Seq         int       `json:"seq"` // position in GetTrend's row order (patch order), oldest = 0
	Value       float64   `json:"value"`
	Patch       int       `json:"patch"`       // flattened PatchVersion (x.y.z.w, dots removed; 0 = unknown)
	ExtractedAt time.Time `json:"extractedAt"` // import time — the within-patch tiebreaker
}

// ProfileClutch is one clutch in a player's profile situation list
// (store.GetProfileClutches): the Clutch fields plus the match's import date
// (YYYY-MM-DD, the extracted_at day) for the list's date column. Rows are in
// match order (patch, then import time, then match id), then round and start.
type ProfileClutch struct {
	MatchID   int64  `json:"matchId"`
	Date      string `json:"date"`
	Round     int    `json:"round"`
	Size      int    `json:"size"`
	SteamID   string `json:"steamId"`
	Name      string `json:"name"`
	StartTick int    `json:"startTick"`
	EndTick   int    `json:"endTick"`
	BombState string `json:"bombState"`
	Equip     int    `json:"equip"`
	Won       bool   `json:"won"`
	KillTicks string `json:"killTicks"`
}

// GrenadeEntity is one grenade event of a match as the throw → detonation link reads it:
// a throw (EventGrenadeThrow) or a detonation (EventGrenade), its event seq, tick, round,
// thrower, utility kind (UtilityWeaponKind, else the lowercased weapon name) and the
// projectile entity id its detail_json carries (-1 when it carries none).
type GrenadeEntity struct {
	Seq      int
	Kind     string
	Tick     int
	Round    int
	Attacker string
	Util     string
	Entity   int
}

// GrenadeLink pairs one throw with the detonation of the same projectile: the two events'
// seq in the match. A detonation has at most one throw.
type GrenadeLink struct {
	ThrowSeq int
	DetSeq   int
}

// DeathUtilityItems is the utility item vocabulary of a death_utility row, in
// column order (the death_inventory `item` spellings). Index i is the i-th
// kind's count and value in DeathUtility.
var DeathUtilityItems = [6]string{"Flashbang", "Smoke Grenade", "HE Grenade", "Molotov", "Incendiary Grenade", "Decoy Grenade"}

// DeathUtility is one death_utility row: the utility one victim held at one
// counted death, per kind (Counts[i] / Values[i] for DeathUtilityItems[i]).
// A Value is the count × the extracted list price; nil = a held kind the
// extracted prices do not price (absence, never $0). Total is the sum over
// the kinds, nil when any Value is nil.
type DeathUtility struct {
	Round   int
	SteamID string
	Counts  [6]int
	Values  [6]*int
	Total   *int
}

// DeathRef is one counted death: the round and the victim's steam id.
type DeathRef struct {
	Round   int
	SteamID string
}

// DeathDrop is one death_drops row: an item a dying player dropped at one kill
// (the inferred death-drop rule, analytics.DeathDrops). Seq is the KILL event's
// seq; Kind is the drop's category ("gun"|"util"|"kit"); Mag/Reserve are the
// gun's ammo at death and nil for every other kind. X/Y/Z are the victim's
// position at the kill tick (nil when unknown).
type DeathDrop struct {
	Seq     int
	Round   int
	Tick    int
	SteamID string
	Kind    string
	Item    string
	Mag     *int
	Reserve *int
	X       *float64
	Y       *float64
	Z       *float64
}

// RoundEntry is one round_entries row: the round's first kill (analytics.EntryStreaks).
// A round with no counted kill has no row.
type RoundEntry struct {
	Round      int    `json:"round"`
	FirstKill  string `json:"firstKill"`
	FirstDeath string `json:"firstDeath"`
}

// PlayerStreak is one player_streaks row: the player's entry kills and deaths and
// best kill streak over the match (analytics.EntryStreaks).
type PlayerStreak struct {
	SteamID     string `json:"steamId"`
	EntryKills  int    `json:"entryKills"`
	EntryDeaths int    `json:"entryDeaths"`
	BestStreak  int    `json:"bestStreak"`
}

// UtilityPinRow is one pinned grenade throw of the utility library (utility_pins). The snapshot
// fields are stored at pin time; Damage, FlashMs and Affected are the detonation's live values
// (utility_events), nil when the pin is not current or its match is gone (they read as dashes).
// State is one of UtilityPinCurrent, UtilityPinStale or UtilityPinMissing.
type UtilityPinRow struct {
	MatchID     int64  `json:"matchId"`
	ThrowSeq    int64  `json:"throwSeq"`
	ThrowTick   int    `json:"throwTick"`
	Thrower     string `json:"thrower"`
	ThrowerName string `json:"throwerName"`
	Kind        string `json:"kind"`
	Map         string `json:"map"`
	Round       int    `json:"round"`
	Zone        string `json:"zone"`
	// CtName and TName are the match's two team names (teams rows; "" when none was recorded),
	// ScoreCt and ScoreT its final score: the score line a library row names the match with.
	CtName   string    `json:"ctName"`
	TName    string    `json:"tName"`
	ScoreCt  int       `json:"scoreCt"`
	ScoreT   int       `json:"scoreT"`
	Pos      []float64 `json:"pos,omitempty"`
	Ang      []float64 `json:"ang,omitempty"`
	PinnedAt time.Time `json:"pinnedAt"`
	State    string    `json:"state"`
	Damage   *int      `json:"damage,omitempty"`
	FlashMs  *int      `json:"flashMs,omitempty"`
	Affected *string   `json:"affected,omitempty"`
	// DetTick is the detonation's tick (utility_events.tick) of a current pin whose throw
	// detonated; nil when the pin is stale or missing, or the throw never detonated in the match.
	DetTick *int `json:"detTick,omitempty"`
	// DetZone is the detonation's zone name (the utility event's det linkage, event_zones role det);
	// "" when the pin is not current, the match is gone, or no zone is stored.
	DetZone string `json:"detZone"`
	// DecoyDetTick is a current decoy pin's explosion tick (the utility event's tick, the blast
	// after the rest DetTick holds); nil for every other kind and when the throw never exploded.
	DecoyDetTick *int `json:"decoyDetTick,omitempty"`
	// Detail is the throw's grenade_throw detail_json ("" when the throw has no event row): the
	// throw contract the throw-state chips read (throwfacts.js parseThrow).
	Detail string `json:"detail"`
}

// The UtilityPinRow states.
const (
	UtilityPinCurrent = "current" // the throw's event still carries the pinned triple
	UtilityPinStale   = "stale"   // the throw's event changed (a reprocess): the pin is not joined
	UtilityPinMissing = "missing" // the match was deleted: the snapshot stays, the live values read as dashes
)
