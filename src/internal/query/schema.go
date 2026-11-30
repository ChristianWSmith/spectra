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
	"players":                  "per-match player roster: SteamID64, name, final side (label source for metric previews)",
	"player_stats":             "per-match scoreboard rollup per player (K/D/A, ADR, openings, trades, weapon JSON)",
	"rounds":                   "per-round outcome + timing (winner, reason, ticks, first kill, MVP) — one row per COUNTED round (knife/warmup rounds are discarded at ingest)",
	"round_player_sides":       "per-round player sides from freeze-end samples (exact side per round — halftime switches)",
	"round_player_money":       "per-round player money from round-end samples (start account, carried equipment, round spend)",
	"death_inventory":          "the full inventory each victim held at a kill (one row per item; kind primary, secondary, util, knife_or_other or kit); weapon_drop events remain the inferred drops",
	"map_zones":                "named map zones (env_cs_place entities) from the map pack: place name, display label, world origin and hull centre; zone_id keys the entity; membership is the containing hull with the nearest centre, else the nearest centre",
	"weapons":                  "firearm movement facts from the CS2 install's weapons.json: weapon_key (weapons.json key), max_run_speed and move_inaccuracy (game units); empty until the CS2 data is read",
	"map_zone_planes":          "the convex hull of each map zone in world space: one row per outward plane (nx, ny, nz, d); a point is in the zone iff nx*x + ny*y + nz*z <= d for all of its planes",
	"round_economy":            "per-round per-side equipment value + money samples + spend (spent = Σ over the side's players of the freeze-time-end delta in the cumulative cash-spent counter; buy classification input) + free spawn-issued default-pistol value held at freeze end (free_pistol_value — granted pistols count inside equipment value, so net worth includes them)",
	"events":                   "normalized game events (kill/damage/blind/bomb/…) with tick, actors, weapon flags, positions",
	"generic_events":           "raw parser events not in the normalized taxonomy (name/tick/payload JSON)",
	"chat":                     "in-game chat/user messages (with decryption provenance columns)",
	"sound_events":             "per-match player sounds (step/jump/land/fall) with tick, round, surface material and side prefix — bots included (event-shaped read)",
	"player_ticks":             "player state changes in counted rounds (side, alive, hp) — one row when a player's round, side, alive or hp changes; no row means no change; bots included",
	"encounter_window_samples": "dense per-tick samples of encounter windows: both players' eye and world positions, in-air, horizontal speed u/s and weapon (NULL speed when not derivable)",
	"encounter_windows":        "encounter windows: one row per round and player pair with overlapping shot encounters (the span both players share, P1 the lower steam id)",
	"encounters":               "encounters: who shot at whom, over which tick span, inside a window; the opening shot is recorded as its tick",
	"warnings":                 "parser warnings captured during extraction, per match, ordered",
	"jobs":                     "import job queue state (queued/running/done/failed + progress)",

	// M3 analytics (derived rows).
	"round_classifications": "per-round buy classification with rule_version + human explanation",
	"round_side_classes":    "per-round per-SIDE stored buy class + why (the eco rule's output — full|force|eco|save|pistol) — written by analytics.Compute at analyze time, read verbatim by GetEconomy",
	"player_round_stats":    "per-player per-round stats: KAST components, traded/survived, damage, spend",
	"kill_tags":             "detected kill tags (opening/trade/traded/untraded) between two players",
	"utility_events":        "grenade throws/detonations: damage, flash ms, site",
	"match_trade_opps":      "per-match stored trade counts per player (opps = trade opportunities, attempts, traded = own deaths avenged, mate_deaths = own deaths with a teammate alive) — written by analytics.Compute under the match's rule version",
	"death_positions":       "the death-tick positions: the victim (alive 0) at each death and every living participant at that tick (x, y, z NULL when unknown) — the trade-opportunity input",
	"player_career":         "cross-match career rollup per SteamID64 (rebuilt after imports)",
	"saved_filters":         "saved analytics filter presets",
	"analysis_config":       "single-row analysis rule thresholds (trade window, eco, rule version)",

	// M4 communications.
	"voice_presence": "per-match voice index summary (chunk/player/caster counts, key_found)",

	// M5 (this milestone).
	"metrics":           "custom metric definitions (origin builtin|user|plugin; declarative metric grammar)",
	"metric_values":     "stored metric VALUES: one number per saved metric per SUBJECT — keyed by subject_key (a player's SteamID64, a team key, or '' for a match subject), match grain (match_id > 0) or career grain (match_id = 0, player subject only); a group the statement did not produce has no row",
	"metric_deps":       "metric→metric dependency edges (which metrics each metric's expression references by name)",
	"metric_runs":       "raw-SQL run records: one row per completed run of a metric for one scope (match, player, round), stamped with the versions it ran under; a run with zero rows has a record and no metric_values row",
	"component_refs":    "which components and metrics each component references by name: one row per (referrer, kind, target), so a delete or rename can find its dependents",
	"saved_queries":     "named SQL console queries (unique names; each row's name is its display label and its description is the muted second line in the console list)",
	"query_history":     "SQL console run history (sql/ms/rows/ok, capped at 100 newest)",
	"report_templates":  "user report templates authored in the Reports builder (slug id, scope, format, template body)",
	"plugins":           "declarative plugin registry",
	"components":        "user components: Svelte 5 source stored by name (builtin components are code, not rows)",
	"layout_placements": "per-surface component placements (surface, position, component, props JSON, hidden); a surface with no rows renders its builtin",
	"builtin_overrides": "in-place edits of builtin components (builtin id, source); a builtin with no row renders its shipped source",
}

// columnNotes maps table → column → note.
var columnNotes = map[string]map[string]string{
	"events": {
		"kind":           "taxonomy: kill|damage|blind|bomb_*|weapon_drop|weapon_pickup|grenade_*|round_*|player_connect|player_disconnect|bot_takeover",
		"attacker":       "SteamID64 of the actor ('' = world/no actor)",
		"victim":         "SteamID64 of the affected player",
		"assisted_flash": "kill was flash-assisted (victim blinded by the assister's flash)",
		"headshot":       "0/1 kill flag",
		"pos_x":          "world position when the event carried one (NULL otherwise; sidecar has full tracks)",
		"detail_json":    "per-kind payload JSON (kill events carry the killer, victim and assister names)",
	},
	"rounds": {
		"winner": "ct|t|'' (empty = unresolved)",
		"mvp":    "SteamID64 of the round MVP",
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
		"status": "queued|parsing|ready|failed",
		"map":    "map name as extracted",
	},
	"chat": {
		"channel":   "chat channel: 'all' (renders [ALL]) | 'team' (renders the speaker's side [T]/[CT]) | '' for system messages",
		"decrypted": "chat considered decrypted (always 0 — presence.key_found and matches.enc_messages carry the real state)",
	},
	"utility_events": {
		"kind": "he|flash|smoke|molotov|incendiary|decoy",
	},
	"player_stats": {
		"trade_kills": "kills answering a teammate death inside the trade window",
	},
	"metrics": {
		"origin":     "builtin|user|plugin — the builtin origin ships seeded with the app (exactly one row: match_trade_rate)",
		"short_name": "optional user-entered short label — read ONLY at width-constrained metric column headers (short_name || title || name; title || name everywhere else)",
		"expr":       "one SELECT or WITH statement over the metric-readable tables; returns subject_key, dim and value",
	},
	"metric_values": {
		"subject_key": "the row's subject: a player's SteamID64, a team key ('ct'/'t' — the side the team finished on), or '' (match subject / career bucket)",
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
