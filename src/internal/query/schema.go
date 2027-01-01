package query

// Schema provenance notes ("schema browser sidebar (tables,
// columns, parser schema notes)"). One line per known table; column notes
// only where the meaning is not obvious from the name. Unknown tables and
// columns keep "" (contract) — that is also the path for plugin/virtual
// tables this package has never seen.

// tableNotes maps table → one-line purpose.
var tableNotes = map[string]string{
	// M1 core library.
	"matches":                  "imported demo files: identity (sha256), parse metadata, score/outcome, sidecar position meta",
	"teams":                    "per-match team rows by side (name, flag, score, spend)",
	"team_captains":            "per-match team captains (one SteamID64 per side): the representative player team_<captain> display names resolve from when a team has no clan name",
	"players":                  "per-match player roster: SteamID64, name, final side (label source for metric previews)",
	"player_stats":             "per-match scoreboard rollup per player (K/D/A, ADR, openings, trades, weapon JSON)",
	"rounds":                   "per-round outcome + timing (winner, reason, ticks, first kill, MVP) — one row per COUNTED round (knife/warmup rounds are discarded at ingest)",
	"round_player_sides":       "per-round player sides from freeze-end samples (exact side per round — halftime switches)",
	"round_player_money":       "per-round player money from round-end samples (start account, carried equipment, round spend)",
	"death_inventory":          "the full inventory each victim held at a kill (one row per item; kind primary, secondary, util, knife_or_other or kit); the inferred drops are death_drops",
	"weapons":                  "firearm movement facts from the CS2 install's weapon data, written by extraction: weapon_key (the weapon's key, weapon_ak47), max_run_speed and move_inaccuracy (game units); empty until the CS2 data is read",
	"extraction_pending":       "at most one row: set when the last CS2 data read promoted its files but its database update failed; the CS2 data counts as incomplete until a later read succeeds",
	"map_packs":                "extracted map packs, one row per official map: the radar image's size and name, transform, bomb sites, spawns, layers and source as JSON; replaced in place by re-extraction (the zones are the map's extracted zone set)",
	"round_economy":            "per-round per-side equipment value + money samples + spend (spent = Σ over the side's players of the freeze-time-end delta in the cumulative cash-spent counter; buy classification input). The free pistol value and the loss bonus are analysis tables (round_free_pistols, round_loss_bonus)",
	"events":                   "normalized game events (kill/damage/blind/bomb/…) with tick, actors, weapon flags, positions",
	"generic_events":           "raw parser events not in the normalized taxonomy (name/tick/payload JSON)",
	"chat":                     "in-game chat/user messages (with decryption provenance columns)",
	"sound_events":             "per-match player sounds (step/jump/land/fall) with tick, round, surface material and side prefix — bots included (event-shaped read)",
	"encounter_window_samples": "dense per-tick samples of encounter windows: both players' eye and world positions, in-air, horizontal speed u/s and weapon (NULL speed when not derivable), plus the smoked flag (1 = the eye-to-eye sightline passed a live smoke at that tick)",
	"encounter_windows":        "encounter windows: one row per round and player pair with overlapping encounters (opened by a shot or by a kill; the span both players share, P1 the lower steam id)",
	"encounters":               "encounters: who shot at whom, over which tick span, inside a window; its tick is the one that opened it (the opening shot, or the kill when a kill opened it)",
	"match_voice":              "per-match voice presence, one row per match: status (present; absent; unknown = none seen, but encrypted messages arrived without a key, so voice may be hidden), voice_messages (raw messages seen), and the chunks, speakers and casters kept for analysis",
	"comm_segments":            "talk segments: one row per continuous stretch of one player's voice inside one round (round, steam_id, start_tick, end_tick, chunk_count); talk time = chunk_count × 10 ms, end_tick - start_tick also includes short pauses; positional anchor at start_tick: pos_status (sampled, dead, no_sample), anchor_x/anchor_y/anchor_z (NULL unless sampled, feet position from the analysis sidecar's 1 s grid point at or before start), anchor_zone (zone label, NULL when no zone set, no position or no zone); written by analyze (CommSegments)",
	"warnings":                 "parser warnings captured during extraction, per match, ordered",
	"jobs":                     "import job queue state (queued/running/done/failed + progress)",

	// M3 analytics (derived rows).
	"round_classifications":    "per-round buy classification with a human explanation",
	"round_side_classes":       "per-round per-SIDE stored buy class + why (the eco rule's output — full|force|eco|save|pistol) — written by analytics.ComputeContextDeferCareer at analyze time, read verbatim by GetEconomy",
	"round_loss_bonus":         "per-round per-SIDE CS2 loss-bonus level (analytics.LossBonus, the LossBonus derivation): loss_count = the side's team loss count before the round (+1 per loss, -1 per win, floor 0, cap LOSS_BONUS_MAX, start = the match's mp_starting_losses per half) and loss_bonus = the bonus that count pays on a loss (the extracted cash_team_loser_bonus + cash_team_loser_bonus_consecutive_rounds × count) — no row = not stored (NULL on read)",
	"round_free_pistols":       "per-round per-SIDE value of the free spawn-issued default pistols held at freeze-time end (analytics.FreePistols, the FreePistols derivation): the extracted price per held USP-S/P2000/Glock-18 (equipment_prices; a side with an unpriced one has no row) whose recorded original owner is not another player (picked-up pistols excluded; rebought ones count) — granted, not bought; counted inside equipment value",
	"player_round_stats":       "per-player per-round stats: KAST components, traded/survived, damage, spend",
	"damage_credit":            "the one which-damage-counts rule per live damage event (seq = events.seq): counts (the folded damage), team_damage, self_damage, converted (a credited kill of the same tick and pair); no row for post-match damage; written by analyze",
	"kill_credit":              "the one kill/death/assist credit rule per live kill (seq = events.seq): counts_as_kill, team_kill, counts_as_death, is_leaver_self_kill, assist_kind ('' | plain | flash); no row for post-match kills; written by analyze",
	"clutches":                 "the 1vN clutch situations: one row per clutcher per round and side (steam_id, side, size = opponents alive at the start, won, how 'won'|'lost'|'round', start_tick, end_tick, equip, bomb_state, kill_ticks JSON); written by analyze",
	"kill_tags":                "detected kill tags (opening/traded/untraded) between two players, written by analyze (KillTags); the opening row carries traded (answered 1|0) and weapon; the trade rows live in trade_kill_tags and read here as kind 'trade' only through GetKillTags",
	"round_entries":            "per player per round the entry picture: the first kill and first death of the round and the first-death tally, read LEFT JOIN on (match_id, steam_id) and COALESCE to 0; written by analyze (EntryStreaks)",
	"player_streaks":           "per player per match the entry and kill streaks (entry_kills, best kill streak); written by analyze (EntryStreaks) beside round_entries",
	"map_geometry_hashes":      "the content hash of each map's render and door geometry as last published; an EncounterBuild stamp carries it, so a re-exported map's matches read stale",
	"asset_extractor_versions": "the extractor version that made the stored icons and sounds, one row per family; the CS2 data screen asks for a new read when it is not the current one",
	"floor_elevations":         "the stored elevation document per map, keyed by its elevation key: the learner's build served to the replay; rebuilt only when its key changes",
	"round_alive_counts":       "alive count per side at each counting kill tick (round, tick, seq, side, alive), written by analyze (AliveCounts); the XvY metrics read it through the ALIVE macros",
	"trade_kill_tags":          "one row per trade kill: a_steam (the teammate who avenged) killed b_steam (the killer of their teammate) inside the trade window; written by analyze (TradeOpps) beside match_trade_opps",
	"utility_events":           "grenade throws/detonations: damage, flash ms, site",
	"grenade_links":            "the throw → detonation link per grenade (throw_seq, det_seq: events.seq of each side), from the projectile entity id both carry; written by analyze",
	"throw_facts":              "the interpreted facts of each grenade throw (events.seq): strength (left|middle|right), dir (the 8 sectors f..fr, relative to the view yaw), speed (horizontal u/s); NULL when the demo could not say; written by analyze from the raw values extract stores",
	"death_utility":            "the utility each victim held at each counted death: per kind the count and count × extracted list price (NULL when unpriced), and util_value the total; written by analyze (analytics.DeathUtility)",
	"death_drops":              "the inferred death drops (analytics.DeathDrops, inferred not observed): one row per item a killed player dropped, keyed by the KILL event seq and kind (gun|util|kit); mag/reserve for guns, x/y/z the victim position at the kill tick. NOT an events table: every typed-event read (GetEvents, GetEvent, GetEventDetails, GetEventKeys, the multi-match read) presents each row as a weapon_drop event after its kill (seq = the kill's seq, sub 1 gun, 2 util, 3 kit) with a negative id (-rowid); written by analyze",
	"aim_shots":                "the aim facts of each live weapon_fire (AimFacts): the shooter, round, tick, weapon, utility (a grenade throw), the match tick rate, in_encounter (a sighting covers the tick) and counter_strafed (horizontal speed below the counter-strafe fraction of the weapon's max run speed; NULL when unjudged)",
	"aim_hits":                 "the aim facts of each shot with a counted hit (AimFacts): one row per shot grouped by shooter, round, tick and weapon, with head (any hit to the head) and in_encounter",
	"aim_encounters":           "the aim facts of each stored encounter (AimFacts): the shooter, enemy, round, span, tick rate, crosshair_deg at the sighting, the first raw damage and fire ticks from the sighting, and the time-to-damage tick and weapon inside the encounter",
	"aim_encounter_shots":      "the aim facts of the live non-utility shots inside an encounter's sample span (AimFacts): each shot's tick and crosshair_deg (NULL without a sample angle)",
	"aim_kills":                "the aim facts of each credited kill (AimFacts): shooter, victim, round, kill tick, tick rate, weapon and the shooter's first damage tick on the victim before it",
	"aim_shot_rules":           "the aim rule outcome per live non-utility shot (AimRules, under the aim settings): in_burst, the shot is in a run of at least burst_min_shots shots with neighbours closer than burst_gap_ms",
	"aim_encounter_rules":      "the aim rule outcome per encounter (AimRules, under the aim settings): engaged (damage or fire at the enemy within aim_engage_window_ms of the sighting) and first_shot_in_cone_tick (the earliest in-cone shot in that window, aim_shot_cone_deg)",
	"aim_kill_rules":           "the aim rule outcome per credited kill (AimRules, under the aim settings): in_grace, an encounter of the pair covers the first damage tick and ends at most aim_ttk_grace_ms before the kill",
	"utility_pins":             "the owner's pinned grenade throws for the utility library: a snapshot of each throw (kind, thrower, map, round, zone, origin, facing, eye height) taken at pin time, deleted with its match",
	"match_content_identity":   "the match's content hash: SHA-256 of the decompressed demo stream (the same value for a .dem and its .dem.zst), written with the extract; the annotations key on it",
	"annotation_documents":     "the owner's annotation documents: one per annotator (UUID and nickname snapshot) and match content hash, with the match label at the time of writing; private notes, not match data",
	"annotation_records":       "the owner's annotation records: one per moment (tick, plain-text commentary, marks JSON) inside an annotation document; private notes that survive reprocess and deletion of the match",
	"annotation_media":         "the owner's annotation media: one row per stored picture (sha256 names the file on disk, mime and size, dimensions); the bytes are not in the database; unreferenced rows are swept after a grace period",
	"annotation_media_refs":    "which annotation record holds which picture, in what slot; removed with the record",
	"utility_flash_blinds":     "flash → blind pairs: each blind paired with its nearest same-thrower flash detonation at or before the blind's tick inside [detonation, detonation + 5 s] (flash_seq = the flash's utility_events.seq, blind_seq = events.seq of the blind, one row per blind), with the stored blind rule: counts (blind floor met), blind_ms (the flash-victim blind time, summed), and the kill inside the window (kill_seq = the thrower's kill, assist_seq = a teammate's kill on the thrower side)",
	"event_zones":              "which zone each stored event and grenade row sits in, resolved against the map's active zone set when the match was analyzed: src names the table seq points into (event = events.seq, utility = utility_events.seq), role the party (attacker/victim, throw/det); zone is NULL when it is honestly unknown",
	"match_trade_opps":         "per-match stored trade counts per player (opps = trade opportunities, attempts, traded = own deaths avenged, mate_deaths = own deaths with a teammate alive) — written by analytics.ComputeContextDeferCareer under the match's rule version",
	"death_positions":          "the death-tick positions: the victim (alive 0) at each death and every living participant at that tick (x, y, z NULL when unknown) — the trade-opportunity input",
	"player_career":            "cross-match career rollup per SteamID64 (rebuilt after imports)",
	"analysis_config":          "single-row analysis rule thresholds (trade window, trade-opp radius, rule version; buy thresholds are derived, see buy_loadouts)",
	"analysis_settings":        "user-settable analysis values keyed by name (blind_floor_ms: the flash blind floor), the rule values the derivation Inputs read; defaults from the thresholds registry",
	"buy_loadouts":             "the four buy loadout definitions (force/full × T/CT item lists) the side-specific thresholds derive from",
	"equipment_prices":         "extracted CS2 buy prices per canonical equipment item (the loadout valuation input)",
	"game_settings":            "extracted CS2 game settings, one row per convar read from gamemode_competitive.cfg (name, integer value): the loss bonus amounts cash_team_loser_bonus and cash_team_loser_bonus_consecutive_rounds",

	// M4 communications.
	"floor_spots":             "floors players have stood on, per map: one row per floor with a place on it (world position) and the match that first showed it; the replay's above and below marks come from these, and they stay when the match is deleted",
	"floor_scans":             "which extracted floor data each match was last checked against to find floor_spots: one row per match",
	"zone_sets":               "named zone sets, one map each: origin extracted (the game's zones, replaced by re-extraction), user (yours) or plugin; a set name is unique across all sets",
	"zone_set_zones":          "the zones of a zone set in position order: outline polygon, height bounds, hull planes (extracted) and centre",
	"zone_set_overrides":      "extracted zone sets the user has edited in place: one row per edited set; its zones replace the shipped ones; restore to default deletes the row",
	"zone_set_override_zones": "the zones of an edited extracted zone set in position order (the same columns as zone_set_zones)",
	"map_zone_selection":      "which zone set each map uses (\"use as my zone set\"): one row per map; no row means the map's extracted set",
	"player_avatars":          "profile-picture request log: one row per player (SteamID64) with when the picture was last requested and whether it was stored (ok) or the attempt failed",

	// M5 (this milestone).
	"metrics":           "custom metric definitions (origin builtin|user|plugin; declarative metric grammar)",
	"component_refs":    "which components and metrics each component references by name: one row per (referrer, kind, target), so a delete or rename can find its dependents",
	"saved_queries":     "named SQL console queries (unique names; each row's name is its display label and its description is the muted second line in the console list)",
	"query_history":     "SQL console run history (sql/ms/rows/ok, capped at 100 newest)",
	"report_templates":  "user report templates authored in the Reports builder (slug id, scope, format, template body)",
	"plugins":           "declarative plugin registry",
	"components":        "user components: Svelte 5 source stored by name (builtin components are code, not rows)",
	"layout_placements": "per-surface component placements (surface, position, component, props JSON, hidden); a surface with no rows renders its builtin",
	"builtin_overrides": "in-place edits of builtin components (builtin id, source); a builtin with no row renders its shipped source",
	"writeback_applied": "single row (id 1): how far the durable write-ahead journal has been applied — durable_seq is the highest journal record already in the database, batch_seq the highest op of the last committed batch; a crash replays anything above durable_seq at the next start, so these two are what make that replay exactly-once",

	// Trade provenance: the forced subset of the stored trade counts.
	"match_trade_forced_opps": "per-match FORCED trade opportunities (a teammate's window kill the position model could not credit — out of range or no death position); provenance only, the count is already inside match_trade_opps.opps",
	"match_derivation_stamps": "per-match derivation fingerprints: one row per (match, derivation) holding the input hash the derivation last wrote under (analytics/derivations.go); written beside the derivation's rows, provenance only",
	"analysis_fingerprints":   "the published live fingerprint of each analysis derivation, per tick rate: one row per (derivation, rate), written whenever the rules change; a match's stamp is fresh only while it equals the row of the match's own rate (store/derivation_freshness.go)",

	// Freeze-end per-player samples: the Hero buy-class input and the loadout
	// the Economy rounds expansion reads (the same instant, the same key).
	"round_player_freeze_equip": "per-player equipment value at freeze-time end (the per-player split of the side totals; the Hero buy-class input)",
	"round_player_freeze_gear":  "per-player loadout at freeze-time end: one row per item type held (canonical item name + quantity; original_owner = the SteamID64 the held item was issued or bought to, '' when not recorded or quantized — the free spawn-issued pistol input) — the gear breakdown behind the Economy rounds expansion",
}

// columnNotes maps table → column → note.
var columnNotes = map[string]map[string]string{
	"events": {
		"kind":           "taxonomy: kill|damage|blind|bomb_*|weapon_pickup|grenade_*|round_*|player_connect|player_disconnect|bot_takeover (weapon_drop is NOT stored here: it is read from death_drops)",
		"seq":            "the stored order key; events ids are positive, and the read surface orders by seq, sub (sub 0 = the event, 1/2/3 = a kill's gun/util/kit drop)",
		"attacker":       "SteamID64 of the actor ('' = world/no actor)",
		"victim":         "SteamID64 of the affected player",
		"assisted_flash": "kill was flash-assisted (victim blinded by the assister's flash)",
		"headshot":       "0/1 kill flag",
		"pos_x":          "world position when the event carried one (NULL otherwise; sidecar has full tracks)",
		"detail_json":    "per-kind payload JSON (kill events carry the killer, victim and assister names)",
	},
	"rounds": {
		"winner":         "ct|t|'' (empty = unresolved)",
		"mvp":            "SteamID64 of the round MVP",
		"win_tick":       "the tick the point was scored (the win event) — NOT the round's end",
		"round_end_tick": "the round's last tick: the next round's start_tick - 1, or the match's final tick for the last round (stamped at import)",
	},
	"round_player_sides": {
		"side": "player's side in that round (ct|t) — freeze-end sample; sides switch at halftime, so this is the exact per-round truth",
	},
	"player_round_stats": {
		"traded": "victim's death was answered inside the trade window",
		"kast":   "KAST round component: kill/assist/traded-death/survived",
	},
	"kill_tags": {
		"kind":    "opening|trade|traded|untraded (a = killer, b = victim)",
		"won_by":  "side that won the kill tag (ct|t)",
		"a_steam": "SteamID64 of the acting player (killer for all kinds)",
		"b_steam": "SteamID64 of the counterpart (victim for all kinds)",
	},
	"matches": {
		"status":             "queued|parsing|ready|failed",
		"map":                "map name as extracted",
		"mp_maxrounds":       "server mp_maxrounds the demo carried (NULL = not carried: unknown, never a default)",
		"mp_starting_losses": "server mp_starting_losses the demo carried (NULL = not carried: unknown, never a default)",
	},
	"chat": {
		"channel":   "chat channel: 'all' (renders [ALL]) | 'team' (renders the speaker's side [T]/[CT]) | '' for system messages",
		"decrypted": "chat considered decrypted (always 0 — matches.enc_messages carries the real state)",
	},
	"utility_events": {
		"kind": "he|flash|smoke|molotov|incendiary|decoy",
	},
	"metrics": {
		"origin":     "builtin|user|plugin — the builtin origin ships seeded with the app (exactly one row: match_trade_rate)",
		"short_name": "optional user-entered short label — read ONLY at width-constrained metric column headers (short_name || title || name; title || name everywhere else)",
		"expr":       "one SELECT or WITH statement over the metric-readable tables; returns subject_key, dim and value",
	},
	"metric_values": {
		"subject_key": "not readable here: the console does not query stored metric values; read a metric's values with metric('name')",
		"dim":         "partition key ('' = unpartitioned)",
		"value_key":   "identity value for an identity metric (the winner's key); '' for every number-valued row",
		"match_id":    "0 = the career (profile) grain; a match or team subject always carries a real match id",
	},
}

// columnNote returns the column note ("" when unknown).
func columnNote(table, column string) string {
	if m, ok := columnNotes[table]; ok {
		return m[column]
	}
	return ""
}
