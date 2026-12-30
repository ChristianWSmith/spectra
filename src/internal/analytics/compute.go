package analytics

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
	"github.com/ChristianWSmith/spectra/internal/zones"
)

// stampEnv is the pass state one derivation stamp runs under: the
// fingerprint map, the progress counter and the report callback. stamp
// takes it as data because a function literal cannot carry type
// parameters, and because nothing about the pass may be captured by the
// op it enqueues (plan 4.4).
type stampEnv struct {
	ctx     context.Context
	st      *store.Store
	matchID int64
	fps     map[string]string
	done    *int
	total   int
	report  func(float64)
}

// stamp writes one derivation's rows and its fingerprint stamp in ONE
// transaction (store.WriteDerivation): a stamp exists only when every row
// of that derivation committed. Progress: one unit per stamp (see the
// progress note on ComputeContextDeferCareer).
func stamp[T any](env stampEnv, name string, rows T, apply func(tx *sql.Tx, p store.StampedRows[T]) error) error {
	if err := env.ctx.Err(); err != nil {
		return err
	}
	if err := env.st.WriteDerivation(env.matchID, name, env.fps[name], rows, apply); err != nil {
		return err
	}
	*env.done++
	env.report(float64(*env.done) / float64(env.total))
	return nil
}

// classifyRows is the Classify derivation's row set: the round labels and
// the per-side classes the ONE pass produces together.
type classifyRows struct {
	classes     []Classification
	sideClasses []RoundSideClass
}

// applyClassify writes both Classify tables beside their stamp.
func applyClassify(tx *sql.Tx, p store.StampedRows[classifyRows]) error {
	if err := store.ReplaceRoundClassificationsTx(tx, p.MatchID, p.Rows.classes); err != nil {
		return err
	}
	return store.ReplaceRoundSideClassesTx(tx, p.MatchID, p.Rows.sideClasses)
}

// entryStreakRows is the EntryStreaks derivation's row set: the round's
// first kill and each player's entry kills, deaths and best streak.
type entryStreakRows struct {
	rounds  []models.RoundEntry
	players []models.PlayerStreak
}

// applyEntryStreaks writes both entry-streak tables beside their stamp.
func applyEntryStreaks(tx *sql.Tx, p store.StampedRows[entryStreakRows]) error {
	return store.ReplaceEntryStreaksTx(tx, p.MatchID, p.Rows.rounds, p.Rows.players)
}

// tradeOppRows is the TradeOpps derivation's row set: the per-player
// opportunity counts and the credited trade rows, written with the forced
// provenance beside them.
type tradeOppRows struct {
	counts map[string]store.TradeCounts
	trades []models.KillTag
}

// applyTradeOpps writes the three trade tables beside their stamp.
func applyTradeOpps(tx *sql.Tx, p store.StampedRows[tradeOppRows]) error {
	return store.ReplaceTradeOppsTx(tx, p.MatchID, p.Rows.counts, p.Rows.trades)
}

// ComputeContextDeferCareer is the per-match analytics pass without the career
// rollup: the same reads, derives, replaces and rule stamp, and no rebuild.
// The caller owns the rebuild and must (1) FenceMatchDerivations for the match
// before the rollup reads the derivations this pass wrote, then (2) queue the
// rebuild itself — the import does both behind its ready flip
// (store.SetMatchStatusAnalyzed), outside the compute lock, so the rebuild
// is queued after the flip and the streak counts the match as ready.
func ComputeContextDeferCareer(ctx context.Context, st *store.Store, matchID int64, cfg Config, progress func(fraction float64)) error {
	return compute(ctx, st, matchID, cfg, false, progress)
}

// ComputeForBatch is ComputeContextDeferCareer's bulk twin: identical reads, derives,
// replaces and rule stamp, but it does NOT rebuild player_career — the
// caller rebuilds career ONCE after the whole batch instead, because a
// RebuildCareer is a full-library rollup (16-34 s per rebuild at 1,000
// matches — see the schema.sql Tier-1 index note; N per-match rebuilds
// would make a bulk re-run quadratic in library size).
//
// A caller MUST arrange that deferred final rebuild
// (AnalyticsService.RecomputeAll wires it through
// recomputeRunner.submitBatch, which runs it inside the compute slot
// after the batch's last member); skipping it leaves player_career stale
// until the next pass (an import) or a match
// delete rebuilds it. A batch member whose own pass succeeds IS stamped
// even if the batch's deferred rebuild later fails (that failure rides
// the last member's analysis-done event) — the stamp asserts the match's
// own rows, not the cross-match rollup.
func ComputeForBatch(st *store.Store, matchID int64, cfg Config) error {
	return compute(context.Background(), st, matchID, cfg, false, nil)
}

// compute runs the full analytics pass for one match: read rounds /
// economy / players / events from the store, derive the M3 rows under cfg,
// replace the per-match derived tables (one transaction each) and, when
// rebuildCareer is set, rebuild the player_career rollup (orchestration; the
// career rebuild is the cheap full-aggregate path — see store.RebuildCareer).
//
// trade_kill_tags is written here from tradeOppCounts (tradeopps.go), the ONE
// definition of a trade kill: a death is traded when a living human teammate
// of the victim, within cfg.TradeOppDistance (default 1000u) of the death
// position, killed the killer within cfg.TradeWindowS (default 5 s). Every
// consumer of a trade kill (the scoreboard Trade column, profile trade rate
// and the trade_rate builtin metric) counts those stored rows. The extractor
// writes no trade kills. match_trade_opps (the trade-opportunity
// counts, tradeopps.go) and round_side_classes (the per-side eco classes,
// classify.go) are written the same way: cfg.TradeOppDistance /
// cfg.TradeWindowS / cfg.Buy (the four side-specific team thresholds,
// derived from the loadout definitions) are applied HERE, at
// analyze time, and read back by the trade metric rows and
// store.GetEconomy respectively.
//
// DERIVATION STAMPS: every per-match derivation writes its rows and its
// fingerprint stamp in ONE transaction (store.WriteDerivation, below), so a
// finished pass leaves the match current for each derivation that committed —
// including the zero-round ones, whose writers still commit their (empty)
// rows and stamps. A FAILED pass leaves the stamps of the steps that
// committed; the path observing the failure
// then either flips the match to failed (a verdict on its data: the
// import pipeline, AnalyticsService.markAnalysisFailed) or leaves it
// ready and behind to retry (an infrastructure interruption). There is no
// final "the pass succeeded" claim: currentness is per derivation.
//
// cfg.TickRate is filled from the match row when unset/<= 0. A match with
// no extracted rounds is a no-op (not an error). Errors name the failing
// stage.
//
// ctx is the cancel point: it is checked before every write step, so a
// cancelled pass stops at a step boundary and returns ctx.Err(). Each step
// commits on its own, and each step's stamp commits with its rows, so a
// stopped pass never claims a derivation it did not write: the match stays
// behind for it (retryable).
//
// progress, when non-nil, receives a fraction in [0,1] that never decreases
// during one pass: one fraction k/(N+1) after each stamped Replace* step
// (k = 1..N, N = the unit count compute derives from the registry — see
// compute's progress note), then N/(N+1) just before the career rebuild,
// then exactly 1 once every step has committed. A failed or cancelled pass
// stops reporting at the step it stopped at (it never reaches 1). nil is
// safe: a pass with no callback simply reports nothing (the import pass
// always supplies one).
//
// compute is the shared body of ComputeContextDeferCareer and ComputeForBatch; the
// rebuildCareer flag is the ONE difference between them (see the two
// wrappers' docs).
func compute(ctx context.Context, st *store.Store, matchID int64, cfg Config, rebuildCareer bool, progress func(float64)) error {
	// The encounter windows AimFacts reads are written by the step that runs
	// before this pass (encbuild.EncounterBuildStep) as its own op. The table
	// fence waits for that op but never fails on it, so a lost windows write
	// would leave AimFacts building on the rows it never replaced and stamping
	// the result fresh (plan §4.4): fence it FIRST, before anything of this
	// pass is stamped, and stop if it was dropped.
	if err := st.FenceDerivations(ctx, matchID, store.EncounterBuildDerivation); err != nil {
		return fmt.Errorf("the encounter windows: %w", err)
	}
	// Progress: each stamped derivation is one unit of the pass (stamp reports
	// it once its rows and stamp have committed), and the career rebuild (when
	// this pass owns it) is the last unit. The unit count is derived from the
	// registry (computeStampedNames), never hand-kept, and the progress test pins
	// that the units written match it. report forwards a fraction only when a
	// callback was supplied.
	stamped := computeStampedNames()
	totalSteps := len(stamped) + 1
	done := 0
	report := func(f float64) {
		if progress != nil {
			progress(f)
		}
	}
	m, err := st.GetMatch(matchID)
	if err != nil {
		return fmt.Errorf("couldn't load the match: %w", err)
	}
	if cfg.TickRate <= 0 {
		cfg.TickRate = m.TickRate
	}
	rounds, err := st.GetRoundInfos(matchID)
	if err != nil {
		return fmt.Errorf("couldn't load the rounds: %w", err)
	}
	eco, err := st.GetRoundEconomyViews(matchID)
	if err != nil {
		return fmt.Errorf("couldn't load the economy: %w", err)
	}
	// RoundAttribution runs first: every read of events.round below (the live
	// events, the derivations' inputs) sees the attributed round. It is the
	// registry's first stamp, so it reports the pass's first unit here (the
	// stamp closure below is defined after the reads it needs).
	if err := AttributeRounds(st, matchID); err != nil {
		return fmt.Errorf("couldn't attribute the event rounds: %w", err)
	}
	// Every read of events.round below (the live events, the derivations'
	// inputs) must see the attributed rounds: the table fence waits for the
	// attribution op but never fails on it, so a lost attribution would leave
	// this pass deriving from unattributed rounds and stamping its output
	// fresh over them (plan §4.4). ErrDropped stops the pass here — no
	// derivation of this pass is stamped.
	if err := st.FenceDerivations(ctx, matchID, "RoundAttribution"); err != nil {
		return fmt.Errorf("couldn't attribute the event rounds: %w", err)
	}
	done++
	report(float64(done) / float64(totalSteps))
	events, err := loadLiveEvents(st, matchID)
	if err != nil {
		return fmt.Errorf("couldn't load the events: %w", err)
	}
	players, err := st.GetPlayerRefs(matchID)
	if err != nil {
		return fmt.Errorf("couldn't load the players: %w", err)
	}
	// EventRow → Event (the typed columns only — payloads stay in SQLite;
	// models.EventFromRow is the one conversion).
	evs := make([]models.Event, len(events))
	for i, er := range events {
		evs[i] = models.EventFromRow(er)
	}
	// Blind payloads are the ONE exception, read narrowly (kind='blind'
	// only, keyed by seq): utility_events.flash_ms needs the extractor's
	// flashDurationMs, which EventRow deliberately never carries.
	blindDetails, err := st.GetBlindFlashDetails(matchID)
	if err != nil {
		return fmt.Errorf("couldn't load the blind details: %w", err)
	}
	// Exact per-round sides from the extractor's freeze-end samples; a
	// round without stored sides produces no side-derived rows.
	sides, err := st.GetRoundPlayerSides(matchID)
	if err != nil {
		return fmt.Errorf("couldn't load the round sides: %w", err)
	}
	// Each player's final side (player_stats), the input of the side-switch derivation's
	// team and won keys.
	playerSides, err := st.GetPlayerStatSides(matchID)
	if err != nil {
		return fmt.Errorf("couldn't load the player sides: %w", err)
	}
	// Round-end per-player money samples (player_round_stats' money
	// columns) — ingest-owned rows, same absence-as-zero convention as
	// the sides above when a player-round has no sample.
	money, err := st.GetRoundPlayerMoney(matchID)
	if err != nil {
		return fmt.Errorf("couldn't load the round money: %w", err)
	}
	// Freeze-end per-player equipment values (round_player_freeze_equip) —
	// the Hero classification input. A match with no freeze-end samples
	// has no rows: every side counts zero qualifying players and no Hero
	// is ever claimed for it (evidence-first, never a guess).
	freeze, err := st.GetRoundFreezeEquip(matchID)
	if err != nil {
		return fmt.Errorf("couldn't load the freeze-end equipment: %w", err)
	}
	// Freeze-end loadouts with each held item's original owner (round_player_freeze_gear)
	// — the free spawn-issued pistol input (FreePistols).
	gear, err := st.GetRoundFreezeGear(matchID)
	if err != nil {
		return fmt.Errorf("couldn't load the freeze-end gear: %w", err)
	}

	zoneSet, _, err := st.ActiveZoneSet(m.Map)
	if err != nil {
		return fmt.Errorf("couldn't read the zone set: %w", err)
	}
	// The map pack's floor bands (layers): an event's floor decides which zones it
	// can fall into (zones.FloorBand). A map with no pack layers is one floor.
	var layers []zones.LayerBand
	if pack, ok, err := st.MapPack(m.Map); err != nil {
		return fmt.Errorf("couldn't read the map pack: %w", err)
	} else if ok {
		if layers, err = zones.ParseLayerBands(pack.Layers); err != nil {
			return fmt.Errorf("couldn't read the map pack layers: %w", err)
		}
	}
	fps, err := Fingerprints(cfg)
	if err != nil {
		return fmt.Errorf("couldn't fingerprint the derivations: %w", err)
	}

	// The side-switch derivation (TeamSides): the only place a side becomes a team. Classify
	// places its pistol rounds with the switch indexes it stores, and round_side_classes takes
	// each side's team key from it.
	reg := 0 // the match's mp_maxrounds; unknown (0) derives no switch, team or pistol cadence
	if m.MpMaxRounds != nil {
		reg = *m.MpMaxRounds
	}
	teamSides := TeamSides(rounds, eco, sides, playerSides, m.SideSwitches, m.ScoreCT, m.ScoreT, reg)
	classes, sideClasses := Classify(eco, rounds, freeze, cfg, teamSides.Flips, reg)
	for i := range sideClasses {
		sideClasses[i].Team = teamSides.SideTeam(sideClasses[i].Round, sideClasses[i].Side)
	}
	// The kill credit (kill_credit): one row per live kill event, the rule
	// PlayerRounds' kills / assists / deaths also read (killCreditOf).
	credits := KillCredit(evs, sides)
	// Trade rows: tradeOppCounts is the ONE trade-kill definition and the ONE
	// 'traded' (answered death) predicate. Its rows are the trade_kill_tags
	// table (a table of their own, so kill_tags has ONE producer, KillTags),
	// written beside match_trade_opps below. PlayerRounds and KillTags read its
	// answered set, so it runs before them.
	deathPos, err := st.GetDeathPositions(matchID)
	if err != nil {
		return fmt.Errorf("couldn't load the death positions: %w", err)
	}
	tradeCounts, trades, answered := tradeOppCounts(evs, rounds, sides, deathPos, players, cfg)
	sortKillTags(trades)
	prs := PlayerRounds(evs, rounds, players, sides, money, answered)
	engs := KillTags(evs, rounds, players, sides, answered)
	// The projectile entity rows of every grenade (the link's input): the
	// throw_tick Utility stores is the linked throw's tick.
	grenades, err := st.GrenadeEntities(matchID)
	if err != nil {
		return err
	}
	// The raw throw facts of every grenade_throw row, interpreted into the throw_facts values
	// (ThrowFacts) at the match's tick rate.
	throwRaws, err := st.ThrowRaws(matchID)
	if err != nil {
		return err
	}
	throwFacts, err := ThrowFacts(throwRaws, cfg)
	if err != nil {
		return err
	}
	// The flash → blind pairing (FlashPairs) runs first: utility_events
	// flash_ms/affected and utility_flash_blinds both read it.
	flashPairs := FlashPairs(evs, cfg, blindDetails, grenades)
	utils := Utility(evs, players, cfg, sides, flashPairs, grenades)

	// Each per-match derivation writes its rows and its fingerprint stamp in ONE
	// transaction (store.WriteDerivation): a stamp exists only when every row of
	// that derivation committed. The round-level label and the per-side classes
	// come from the ONE Classify pass above (same config, same inputs), so the
	// round chips and the Economy tab's side chips can never disagree — and
	// neither is ever re-derived at read time (AGENTS.md "Analysis-rule derived
	// values"). Progress: one unit per stamp (see compute's progress note).
	env := stampEnv{ctx: ctx, st: st, matchID: matchID, fps: fps, done: &done, total: totalSteps, report: report}
	if err := stamp(env, "TeamSides", teamSides.Rows, store.Stamped(store.ReplaceTeamSidesTx)); err != nil {
		return err
	}
	if err := stamp(env, "Classify", classifyRows{classes: classes, sideClasses: sideClasses}, store.StampedWith(applyClassify)); err != nil {
		return err
	}
	// The CS2 loss-bonus level per side (round_loss_bonus) and the held free
	// spawn-issued pistol value per side (round_free_pistols): both derived
	// here from the stored facts, never at ingest or read time.
	// The loss bonus starts each half at the match's mp_starting_losses. An
	// unknown value gets no rows: the bonus is unknown for that match, never
	// assumed from a default.
	lossRules := LossBonusThresholdRules()
	lossEco := eco
	if m.MpStartingLosses != nil {
		lossRules.Start = *m.MpStartingLosses
	} else {
		lossEco = nil
	}
	if err := stamp(env, "LossBonus", LossBonus(lossEco, rounds, sides, lossRules), store.Stamped(store.ReplaceRoundLossBonusTx)); err != nil {
		return err
	}
	if err := stamp(env, "FreePistols", FreePistols(gear, sides), store.Stamped(store.ReplaceRoundFreePistolsTx)); err != nil {
		return err
	}
	if err := stamp(env, "KillCredit", credits, store.Stamped(store.ReplaceKillCreditTx)); err != nil {
		return err
	}
	// The entry streaks (round_entries, player_streaks): the first kill, the entry
	// kills and deaths and the best streak, over the counted kills (EntryStreaks).
	entryRounds, entryPlayers := EntryStreaks(evs, credits)
	if err := stamp(env, "EntryStreaks", entryStreakRows{rounds: entryRounds, players: entryPlayers}, store.StampedWith(applyEntryStreaks)); err != nil {
		return err
	}
	// The damage credit (damage_credit): one row per live damage event, the
	// which-damage-counts rule every damage metric folds (DamageCredit reads the
	// kill credit for the converted flag).
	if err := stamp(env, "DamageCredit", DamageCredit(evs, sides, credits), store.Stamped(store.ReplaceDamageCreditTx)); err != nil {
		return err
	}
	// The utility each counted death held (death_utility): the raw death inventories,
	// valued at the extracted utility prices the rules carry (Config.Buy.UtilityPrices).
	inv, err := st.DeathInventory(matchID)
	if err != nil {
		return fmt.Errorf("couldn't load the death inventories: %w", err)
	}
	heldUtil, err := st.GetKillHeldUtil(matchID)
	if err != nil {
		return fmt.Errorf("couldn't load the kill held utility: %w", err)
	}
	if err := stamp(env, "DeathUtility", DeathUtility(cfg, CountedDeaths(evs, credits), inv), store.Stamped(store.ReplaceDeathUtilityTx)); err != nil {
		return err
	}
	// The inferred death drops (death_drops): the death-drop rule run over the
	// stored kill facts (the kill's last-held utility, its position) and the
	// death inventories, valued at the same extracted utility prices.
	if err := stamp(env, "DeathDrops", DeathDrops(cfg, evs, inv, heldUtil), store.Stamped(store.ReplaceDeathDropsTx)); err != nil {
		return err
	}
	// The 1vN clutch situations (clutches): derived from the kill credit, the
	// live events, the round sides and the rounds, the rule the clutch readers share.
	if err := stamp(env, "Clutches", Clutches(evs, credits, sides, rounds, players), store.Stamped(store.ReplaceClutchesTx)); err != nil {
		return err
	}
	// The alive count per side at each counting kill tick (round_alive_counts):
	// the same alive rule Clutches reads (alive.go), stored for the XvY metrics.
	if err := stamp(env, "AliveCounts", AliveCounts(evs, credits, sides, rounds), store.Stamped(store.ReplaceAliveCountsTx)); err != nil {
		return err
	}
	if err := stamp(env, "PlayerRounds", prs, store.Stamped(store.ReplacePlayerRoundsTx)); err != nil {
		return err
	}
	if err := stamp(env, "KillTags", engs, store.Stamped(store.ReplaceKillTagsTx)); err != nil {
		return err
	}
	// Trade counts — the ONE writer of match_trade_opps (with the forced
	// provenance beside it in match_trade_forced_opps) and of the trade kills
	// (trade_kill_tags), both from tradeOppCounts. All three tables and the
	// TradeOpps stamp commit together. The rule-axis metric reads are unchanged:
	// the writers still mark their tables behind as before.
	if err := stamp(env, "TradeOpps", tradeOppRows{counts: tradeCounts, trades: trades}, store.StampedWith(applyTradeOpps)); err != nil {
		return fmt.Errorf("couldn't save the trade opportunities: %w", err)
	}
	if err := stamp(env, "Utility", utils, store.Stamped(store.ReplaceUtilityTx)); err != nil {
		return err
	}
	if err := stamp(env, "FlashBlinds", FlashBlindRows(flashPairs, utils, evs, sides, cfg), store.Stamped(store.ReplaceFlashBlindsTx)); err != nil {
		return err
	}
	// The aim facts (knob-free) and the aim rule outcomes (the five aim settings) are two
	// derivations, each its own stamp: AimRules reads the AimFacts rows written just above.
	//
	// AimFacts' own apply reads the encounter windows (written by the step
	// before this pass) and this pass's kill credit in SQL, so both writes
	// must have landed before it runs (plan §4.4): a lost one stops the pass
	// instead of letting AimFacts build on the rows it never replaced. The
	// table fence covers RoundAttribution's events, already resolved above.
	if err := st.FenceDerivations(ctx, matchID, "KillCredit", store.EncounterBuildDerivation); err != nil {
		return fmt.Errorf("couldn't save the aim facts: %w", err)
	}
	if err := stamp(env, "AimFacts", cfg, store.Stamped(AimFacts)); err != nil {
		return err
	}
	// AimRules' statements read the AimFacts rows the stamp above wrote:
	// fence them (plan §4.4) so a lost aim-facts write stops the pass
	// instead of deriving the rules from the rows it never replaced.
	if err := st.FenceDerivations(ctx, matchID, "AimFacts"); err != nil {
		return fmt.Errorf("couldn't save the aim rules: %w", err)
	}
	if err := stamp(env, "AimRules", cfg, store.Stamped(AimRules)); err != nil {
		return err
	}
	// The throw → detonation link of every grenade (grenade_links), from the projectile entity id
	// both events carry. The heatmap list's multi-match rows read it.
	if err := stamp(env, "GrenadeLinks", GrenadeLinks(grenades, grenadeLinkTicks(cfg)), store.Stamped(store.ReplaceGrenadeLinksTx)); err != nil {
		return err
	}
	// The interpreted throw facts (throw_facts): the strength bucket, direction sector and speed.
	if err := stamp(env, "ThrowFacts", throwFacts, store.Stamped(store.ReplaceThrowFactsTx)); err != nil {
		return err
	}
	// The zone-event linkages (event_zones): the zone each stored event and
	// grenade row sits in, resolved against the map's ACTIVE zone set HERE — at
	// analyze time, never at read time. The ZoneLinks stamp is its fingerprint
	// (fps["ZoneLinks"]: the rules and the code only — the zone set is NOT a
	// fingerprint input, see analytics.Fingerprints), so a zone-set write
	// cannot move it and instead DELETES the affected matches' stamps
	// (store's zoneSetChanged / markZoneLinksBehind): those matches read
	// behind until the recompute batch re-links them. A map with no zone set still gets its rows, every zone NULL:
	// "no set yet" is a recorded fact, and the first zone set then re-links the
	// match instead of leaving it unwritten.
	if err := stamp(env, "ZoneLinks", ZoneLinks(evs, utils, zoneSet.Zones, layers), store.Stamped(store.ReplaceEventZonesTx)); err != nil {
		return err
	}
	if rebuildCareer {
		// The last stamp's fraction (N/(N+1), N the registry-derived unit
		// count) is announced before the rollup starts (the rollup is the
		// longest step, so the bar holds here until the pass ends).
		report(float64(done) / float64(totalSteps))
		steamIDs := make([]string, 0, len(players))
		for _, p := range players {
			steamIDs = append(steamIDs, p.SteamID)
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		// The rollup reads the derivations this pass wrote — player_stats.won
		// and .team are TeamSides's output, folded into the streak and the
		// counts — so every stamp of this pass must have landed before it runs
		// (plan §4.4): a lost derivation write stops the rollup instead of
		// building rows the write never replaced. ErrDropped stops the pass
		// with the career rebuild named.
		if err := FenceMatchDerivations(ctx, st, []int64{matchID}); err != nil {
			return fmt.Errorf("couldn't rebuild the career: %w", err)
		}
		if err := st.RebuildCareerFor(steamIDs); err != nil {
			return fmt.Errorf("couldn't rebuild the career: %w", err)
		}
	}
	// The stamp lands last (see the note above): only a pass that
	// reached here — every replace committed, and the career rebuild when
	// this path owns it — is finished.
	if err := ctx.Err(); err != nil {
		return err
	}
	report(1)
	return nil
}

// FenceMatchDerivations waits for the pending derivation writes of the
// given matches and returns ErrDropped when one of them was dropped
// (store.FenceDerivations, plan §4.4's chaining rule). It is the career
// rollup's chain fence — applyRebuildCareer reads the derivations it
// rolls up (player_stats.won is TeamSides's output) — and both producers
// that rebuild career after a batch of writes call it: compute before its
// own rebuild, and the recompute batch before its one final rebuild.
// A fence never fails on a dropped write by itself; this is what turns
// one into "stop, do not build on rows that never landed".
func FenceMatchDerivations(ctx context.Context, st *store.Store, matchIDs []int64) error {
	names := computeStampedNames()
	for _, id := range matchIDs {
		if err := st.FenceDerivations(ctx, id, names...); err != nil {
			return err
		}
	}
	return nil
}

// loadLiveEvents reads a match's events for an analytics pass and drops the
// post-match tail (events.post_match = 1: the rows after the last counted
// round). It is the ONE event load of the analytics package, so every
// derivation (kill credit, kill tags, trade opportunities, utility, player
// rounds, zone links) sees only live events. Errors are returned unwrapped.
func loadLiveEvents(st *store.Store, matchID int64) ([]models.EventRow, error) {
	rows, err := st.GetEvents(models.EventFilter{MatchID: matchID, Limit: store.MaxEventLimit})
	if err != nil {
		return nil, err
	}
	live := make([]models.EventRow, 0, len(rows))
	for _, r := range rows {
		if !r.PostMatch {
			live = append(live, r)
		}
	}
	return live, nil
}
