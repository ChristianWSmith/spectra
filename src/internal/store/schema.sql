-- Baseline schema: the complete schema of a fresh Spectra database,
-- applied in full by store.applySchema on every Open. Every statement is
-- idempotent (CREATE ... IF NOT EXISTS, seed INSERT OR IGNORE), so a
-- database that already has this schema takes the same path and comes
-- out identical to a fresh one — there is no version tracking.
--
-- Core tables: 1:1 with internal/models structs. All child tables FK to
-- matches(id) ON DELETE CASCADE.

CREATE TABLE IF NOT EXISTS matches (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	path TEXT NOT NULL DEFAULT '',
	sha256 TEXT NOT NULL UNIQUE,
	size INTEGER NOT NULL DEFAULT 0,
	map TEXT NOT NULL DEFAULT '',
	patch_version INTEGER NOT NULL DEFAULT 0,
	tick_rate REAL NOT NULL DEFAULT 0,
	duration_ticks INTEGER NOT NULL DEFAULT 0,
	playback_time_s REAL NOT NULL DEFAULT 0,
	frames INTEGER NOT NULL DEFAULT 0,
	server_name TEXT NOT NULL DEFAULT '',
	client_name TEXT NOT NULL DEFAULT '',
	game_dir TEXT NOT NULL DEFAULT '',
	net_proto TEXT NOT NULL DEFAULT '',
	is_pov INTEGER NOT NULL DEFAULT 0,
	real_rounds INTEGER NOT NULL DEFAULT 0,
	score_ct INTEGER NOT NULL DEFAULT 0,
	score_t INTEGER NOT NULL DEFAULT 0,
	half_ct INTEGER NOT NULL DEFAULT 0,
	half_t INTEGER NOT NULL DEFAULT 0,
	side_switches INTEGER NOT NULL DEFAULT 0,
	entity_classes INTEGER NOT NULL DEFAULT 0,
	end_entity_count INTEGER NOT NULL DEFAULT 0,
	parser_version TEXT NOT NULL DEFAULT '',
	extracted_at DATETIME,
	imported_at DATETIME,
	parse_ms INTEGER NOT NULL DEFAULT 0,
	warnings_count INTEGER NOT NULL DEFAULT 0,
	status TEXT NOT NULL DEFAULT 'queued',
	error TEXT NOT NULL DEFAULT '',
	-- Position sidecar mirror (tactical replay): the sidecar's sample
	-- rate and frame count (0 = no sidecar stored). position_encoding is the
	-- quantization scheme the sidecar was written with (for provenance, read
	-- from here so views never open the sidecar).
	sample_rate INTEGER NOT NULL DEFAULT 0,
	position_frames INTEGER NOT NULL DEFAULT 0,
	position_encoding TEXT NOT NULL DEFAULT '',
	-- Match header mirror: svc_EncryptedData count seen during the parse.
	enc_messages INTEGER NOT NULL DEFAULT 0,
	-- Analytics provenance: the analysis_config.rule_version the match's
	-- derived rows (round_classifications / player_round_stats /
	-- kill_tags / utility_events + player_stats.trade_kills) were last
	-- computed under. Written ONLY at the end of a successful
	-- analytics.Compute (store.SetMatchRuleVersion — the one writer);
	-- 0 = never analyzed / unknown (rule_version starts at 1 — 2 since
	-- the 2026-11-18 enemy-damage bump of store.DefaultConfig — so 0 is
	-- never a real version). The behind read (store.MatchListFilter.Behind)
	-- compares it against the live rule version. SaveExtracted never
	-- touches it (matchOwnedElsewhere): a reprocess keeps its old stamp
	-- until its analyze stage re-stamps it.
	analyzed_rule_version INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS teams (
	match_id INTEGER NOT NULL REFERENCES matches(id) ON DELETE CASCADE,
	side TEXT NOT NULL,
	name TEXT NOT NULL DEFAULT '',
	flag TEXT NOT NULL DEFAULT '',
	score INTEGER NOT NULL DEFAULT 0,
	money_spent INTEGER NOT NULL DEFAULT 0,
	equip_total INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (match_id, side)
);

CREATE TABLE IF NOT EXISTS players (
	match_id INTEGER NOT NULL REFERENCES matches(id) ON DELETE CASCADE,
	steam_id TEXT NOT NULL,
	name TEXT NOT NULL DEFAULT '',
	is_bot INTEGER NOT NULL DEFAULT 0,
	side TEXT NOT NULL DEFAULT '',
	clan_tag TEXT NOT NULL DEFAULT '',
	crosshair_code TEXT NOT NULL DEFAULT '',
	rank INTEGER NOT NULL DEFAULT 0,
	rank_type INTEGER NOT NULL DEFAULT 0,
	wins INTEGER NOT NULL DEFAULT 0,
	ping INTEGER NOT NULL DEFAULT 0,
	final_alive INTEGER NOT NULL DEFAULT 0,
	final_state_present INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (match_id, steam_id)
);

CREATE TABLE IF NOT EXISTS player_stats (
	match_id INTEGER NOT NULL REFERENCES matches(id) ON DELETE CASCADE,
	steam_id TEXT NOT NULL,
	side TEXT NOT NULL DEFAULT '',
	name TEXT NOT NULL DEFAULT '',
	mvps INTEGER NOT NULL DEFAULT 0,
	score INTEGER NOT NULL DEFAULT 0,
	entry_kills INTEGER NOT NULL DEFAULT 0,
	entry_deaths INTEGER NOT NULL DEFAULT 0,
	-- opening_kills/opening_deaths were RETIRED 2026-11-18: extract
	-- incremented them in the same first-blood branch as entry_kills/
	-- entry_deaths (identical stored columns — pinned equal on the
	-- golden demo), so entry_* is the single attribution and the twins
	-- had zero readers. Baseline-only schema: this drop rides the
	-- owner's owed wipe + re-import (make deep-clean CONFIRM=1) —
	-- there is no migration path by design (AGENTS.md no-versioning).
	trade_kills INTEGER NOT NULL DEFAULT 0,
	best_streak INTEGER NOT NULL DEFAULT 0,
	-- Row stamps (metrics expansion §5, 2026-11-17): team is the
	-- player's TEAM key — the sideparity teamKeyAt vocabulary (the
	-- team's FINAL side; '' when the side is unknown, so an unknown row
	-- never joins a team-subject grouping), won the 0/1 match result
	-- stamped from models.WinFor over the stored score (tie or unknown
	-- side is not a win — the career rollup's SQL twin agrees), and map
	-- the match's map from the match row (denormalized for the
	-- map-partitioned metrics). All three are written WITH the row at
	-- ingest (store.SaveExtracted): they are match facts, not
	-- analysis-rule derived, so a rules bump never rewrites them.
	team TEXT NOT NULL DEFAULT '',
	won INTEGER NOT NULL DEFAULT 0,
	map TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (match_id, steam_id)
);

-- One row per COUNTED round. Knife/warmup/post-match rounds are discarded
-- at ingest (extract.agg.roundStart never stores them), so number is the
-- dense counted-round index 1..N and no warmup/pregame flag exists.
CREATE TABLE IF NOT EXISTS rounds (
	match_id INTEGER NOT NULL REFERENCES matches(id) ON DELETE CASCADE,
	number INTEGER NOT NULL,
	winner TEXT NOT NULL DEFAULT '',
	reason TEXT NOT NULL DEFAULT '',
	start_tick INTEGER NOT NULL DEFAULT 0,
	end_tick INTEGER NOT NULL DEFAULT 0,
	mvp TEXT NOT NULL DEFAULT '',
	mvp_reason TEXT NOT NULL DEFAULT '',
	equip_ct INTEGER NOT NULL DEFAULT 0,
	equip_t INTEGER NOT NULL DEFAULT 0,
	bomb_site TEXT NOT NULL DEFAULT '',
	freeze_end_tick INTEGER NOT NULL DEFAULT 0,
	first_kill_steam TEXT NOT NULL DEFAULT '',
	first_death_steam TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (match_id, number)
);

-- Per-round freeze-end side samples: side is a per-round fact (teams
-- switch at halftime), so the final roster snapshot alone is unreliable
-- (3/10 players on the golden demo). The extractor writes one row per
-- player per round. `team` (metrics expansion §5) stamps the TEAM behind
-- that round's side through the sideparity teamKeyAt formula
-- (rules.TeamKeyAt — the team's final side; '' for an unknown side,
-- excluded from team-subject grouping rather than guessed); a round row
-- itself would carry BOTH teams and is never stamped.
CREATE TABLE IF NOT EXISTS round_player_sides (
	match_id INTEGER NOT NULL REFERENCES matches(id) ON DELETE CASCADE,
	round INTEGER NOT NULL,
	steam_id TEXT NOT NULL,
	side TEXT NOT NULL,
	team TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (match_id, round, steam_id)
);

-- Round-end per-player economy samples (ingest-owned, SaveExtracted's
-- only writer — same family as round_player_sides): the money behind
-- player_round_stats' money columns. money_start = m_iStartAccount (the
-- game's own snapshot of the account at round start, before buys — it
-- absorbs the pistol/OT money resets); equip = m_unRoundStartEquipmentValue
-- (carried gear before freeze-time buys, free spawn pistol included);
-- spent = m_iCashSpentThisRound (the game's per-round spend counter read
-- at RoundEnd, after mp_buytime has closed). Sampled only for players
-- connected at RoundEnd; a player-round without a row keeps
-- player_round_stats' absence-as-zero default.
CREATE TABLE IF NOT EXISTS round_player_money (
	match_id INTEGER NOT NULL REFERENCES matches(id) ON DELETE CASCADE,
	round INTEGER NOT NULL,
	steam_id TEXT NOT NULL,
	money_start INTEGER NOT NULL DEFAULT 0,
	equip INTEGER NOT NULL DEFAULT 0,
	spent INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (match_id, round, steam_id)
);

-- death_inventory: the full inventory each victim held at the kill tick,
-- one row per item (kind primary|secondary|util|knife_or_other|kit; the
-- kit row is not inventory). Slot is the inventory index (kit after it);
-- mag/reserve are 0 for non-guns. Keyed by (match_id, round, steam_id, slot):
-- a player dies at most once per round, so (match_id, round, steam_id) is the
-- death and slot is the item index within it (one row per item per victim per
-- round). The key's leading (match_id, round) serves the per-round reads.
CREATE TABLE IF NOT EXISTS death_inventory (
	match_id INTEGER NOT NULL REFERENCES matches(id) ON DELETE CASCADE,
	tick INTEGER NOT NULL,
	round INTEGER NOT NULL,
	steam_id TEXT NOT NULL,
	slot INTEGER NOT NULL,
	kind TEXT NOT NULL,
	item TEXT NOT NULL,
	mag INTEGER NOT NULL DEFAULT 0,
	reserve INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (match_id, round, steam_id, slot)
);

-- Named map zones (DESIGN 4.9, Q18): the env_cs_place entities of a map,
-- read from the map pack at import. One row per zone entity; a zone name may
-- repeat, so zone_id (the entity's index in the lump) keys the entity. Replaced
-- per map on every import of that map. x, y, z is the origin (the label
-- point); cx, cy, cz is the hull centroid in world space, or the origin when
-- the zone has no hull. Membership is decided at query time in the metric's
-- SQL: among the zones whose hull (map_zone_planes) contains the point, the
-- one whose centroid is nearest; else the zone whose centroid is nearest.
-- death_positions: where every living player stood at each counted death
-- tick, and where the victim fell (the trade-opportunity input). Written at
-- import (store.SaveExtracted from the extractor's kill handler) for the
-- death tick ONLY, never every tick. One row per ALIVE player at that tick
-- plus one row for the victim (alive = 0, x/y/z = the death position). x/y/z
-- are NULL when the source had no position for that player. A player with no
-- row at a tick was dead then (or not in the round). Rows of two deaths in the
-- same tick collapse onto one (match_id, tick, steam_id) key.
CREATE TABLE IF NOT EXISTS death_positions (
	match_id INTEGER NOT NULL REFERENCES matches(id) ON DELETE CASCADE,
	round INTEGER NOT NULL,
	tick INTEGER NOT NULL,
	steam_id TEXT NOT NULL,
	x REAL,
	y REAL,
	z REAL,
	alive INTEGER NOT NULL DEFAULT 1,
	PRIMARY KEY (match_id, tick, steam_id)
);

CREATE TABLE IF NOT EXISTS map_zones (
	map TEXT NOT NULL,
	zone_id INTEGER NOT NULL DEFAULT 0,
	place TEXT NOT NULL,
	label TEXT NOT NULL,
	x REAL NOT NULL,
	y REAL NOT NULL,
	z REAL NOT NULL,
	cx REAL NOT NULL,
	cy REAL NOT NULL,
	cz REAL NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_map_zones_map ON map_zones (map);

-- Weapon facts (DESIGN 4.8, counter-strafing): one row per firearm from the CS2 install's
-- weapons.json, written at import (library.Options.WeaponStats). Facts only, from the game
-- files; no rows until the CS2 data has been read, so the counter-strafing rate is NULL.
-- weapon_key is the weapons.json key (weapon_ak47); models.WeaponDataKeys maps the display
-- names that events.weapon holds to it.
CREATE TABLE IF NOT EXISTS weapons (
	weapon_key TEXT PRIMARY KEY,
	max_run_speed REAL NOT NULL,
	move_inaccuracy REAL NOT NULL
);

-- The convex hull of each zone in world space: one row per outward plane,
-- nx*x + ny*y + nz*z <= d for every plane of the zone means the point is in
-- the zone. Zones with no rows have no volume.
CREATE TABLE IF NOT EXISTS map_zone_planes (
	map TEXT NOT NULL,
	zone_id INTEGER NOT NULL,
	plane INTEGER NOT NULL,
	nx REAL NOT NULL,
	ny REAL NOT NULL,
	nz REAL NOT NULL,
	d REAL NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_map_zone_planes_zone ON map_zone_planes (map, zone_id);

CREATE TABLE IF NOT EXISTS round_economy (
	match_id INTEGER NOT NULL REFERENCES matches(id) ON DELETE CASCADE,
	round INTEGER NOT NULL,
	side TEXT NOT NULL,
	equip_value INTEGER NOT NULL DEFAULT 0,
	money_sampled_sum INTEGER NOT NULL DEFAULT 0,
	money_samples INTEGER NOT NULL DEFAULT 0,
	spent INTEGER NOT NULL DEFAULT 0,
	-- Held free spawn-issued default-pistol value at this freeze end
	-- ($200 each — granted, not bought; they count inside equipment
	-- value, so net worth includes them — CS2.md "Free spawn-issued
	-- default pistol").
	free_pistol_value INTEGER NOT NULL DEFAULT 0,
	-- `team` (metrics expansion §5): the TEAM behind this round's side
	-- through the sideparity teamKeyAt formula (rules.TeamKeyAt — the
	-- team's final side; '' for an unknown side), stamped with the row
	-- at ingest (store.SaveExtracted — ingest-owned column). The
	-- Economy view's per-team rollups are the same key client-side.
	team TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (match_id, round, side)
);

CREATE TABLE IF NOT EXISTS events (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	match_id INTEGER NOT NULL REFERENCES matches(id) ON DELETE CASCADE,
	seq INTEGER NOT NULL,
	tick INTEGER NOT NULL DEFAULT 0,
	round INTEGER NOT NULL DEFAULT 0,
	kind TEXT NOT NULL DEFAULT '',
	attacker TEXT NOT NULL DEFAULT '',
	victim TEXT NOT NULL DEFAULT '',
	assister TEXT NOT NULL DEFAULT '',
	weapon TEXT NOT NULL DEFAULT '',
	headshot INTEGER NOT NULL DEFAULT 0,
	wallbang INTEGER NOT NULL DEFAULT 0,
	noscope INTEGER NOT NULL DEFAULT 0,
	through_smoke INTEGER NOT NULL DEFAULT 0,
	attacker_blind INTEGER NOT NULL DEFAULT 0,
	-- post_match: the row fell outside the real period (after the last counted
	-- round ended, or in the post-match tail). Stamped at ingest from the same
	-- gate the extractor used for its folds (Q1); the fold seeds exclude it.
	post_match INTEGER NOT NULL DEFAULT 0,
	-- player_death's `attackerinair`: the attacker was midair. Derived
	-- from the paired raw payload at extract time (demoinfocs' typed Kill
	-- has no MidAir field) — no migration: a stale dev DB lacks the
	-- column and must be re-imported. A stored game fact;
	-- the in-air flag on encounter_window_samples is a separate derived feature
	-- and does not replace it.
	attacker_inair INTEGER NOT NULL DEFAULT 0,
	assisted_flash INTEGER NOT NULL DEFAULT 0,
	distance REAL NOT NULL DEFAULT 0,
	hitgroup TEXT NOT NULL DEFAULT '',
	dmg INTEGER NOT NULL DEFAULT 0,
	-- capped_dmg (owner ruling 2026-11-17 "fix the metric until they
	-- match"; M7 weapon-damage gate escalation, 2026-11-18): the
	-- HP-capped damage credit of THIS hit — the value extract.agg.hurt
	-- feeds player_stats.weaponDmg — with post-match (non-real) hits
	-- stamped 0. The cap replays per victim in event order
	-- (extract.agg.capDamage), so a query-time SUM(events.dmg) can
	-- never reproduce it (round 5 of the golden demo: 206 raw dmg on
	-- one victim, fold credits <=100); the fact is row-local at ingest.
	-- The enemy gate stays OFF this column: the tick join (player_ticks
	-- sides) and the actor columns carry it (the weapon_damage seed
	-- spells all three).
	-- No migration: the baseline only CREATEs — a stale dev DB lacks
	-- the column and must be re-imported (wipe + re-import).
	capped_dmg INTEGER NOT NULL DEFAULT 0,
	site TEXT NOT NULL DEFAULT '',
	detail_json TEXT NOT NULL DEFAULT '',
	raw_json TEXT NOT NULL DEFAULT '',
	-- World positions: pos_* is the victim/hit position the source event
	-- exposes (NULL when the source had none); apos_* is the attacker
	-- position on typed events — the kills heatmap plots where the
	-- KILLER was while pos_* keeps the victim side.
	pos_x REAL,
	pos_y REAL,
	pos_z REAL,
	apos_x REAL,
	apos_y REAL,
	apos_z REAL,
	UNIQUE (match_id, seq)
);

CREATE TABLE IF NOT EXISTS generic_events (
	match_id INTEGER NOT NULL REFERENCES matches(id) ON DELETE CASCADE,
	name TEXT NOT NULL DEFAULT '',
	tick INTEGER NOT NULL DEFAULT 0,
	round INTEGER NOT NULL DEFAULT 0,
	payload_json TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS chat (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	match_id INTEGER NOT NULL REFERENCES matches(id) ON DELETE CASCADE,
	tick INTEGER NOT NULL DEFAULT 0,
	round INTEGER NOT NULL DEFAULT 0,
	steam_id TEXT NOT NULL DEFAULT '',
	name TEXT NOT NULL DEFAULT '',
	text TEXT NOT NULL DEFAULT '',
	kind TEXT NOT NULL DEFAULT '',
	-- Chat channel: 'all' ([ALL]) | 'team' (speaker's side [T]/[CT]) |
	-- '' for system rows / unknown — the channel signal demoinfocs
	-- discards from events.ChatMessage but keeps on SayText2.MsgName.
	channel TEXT NOT NULL DEFAULT '',
	-- Decryption provenance: v1 always writes decrypted=0 — the
	-- extractor cannot distinguish demoinfocs-decrypted rows from
	-- plaintext ones (decryption dispatches inner messages as ordinary
	-- chat events); presence.key_found + matches.enc_messages carry the
	-- honest state.
	decrypted INTEGER NOT NULL DEFAULT 0,
	key_source TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS warnings (
	match_id INTEGER NOT NULL REFERENCES matches(id) ON DELETE CASCADE,
	seq INTEGER NOT NULL,
	message TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (match_id, seq)
);

CREATE TABLE IF NOT EXISTS jobs (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	kind TEXT NOT NULL DEFAULT '',
	path TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'queued',
	progress REAL NOT NULL DEFAULT 0,
	stage TEXT NOT NULL DEFAULT 'queued',
	error TEXT NOT NULL DEFAULT '',
	created_at DATETIME NOT NULL,
	started_at DATETIME,
	finished_at DATETIME,
	match_id INTEGER NOT NULL DEFAULT 0
);

CREATE INDEX IF NOT EXISTS idx_events_match_round ON events(match_id, round);
CREATE INDEX IF NOT EXISTS idx_events_match_kind ON events(match_id, kind);
CREATE INDEX IF NOT EXISTS idx_events_match_attacker ON events(match_id, attacker);
CREATE INDEX IF NOT EXISTS idx_events_match_victim ON events(match_id, victim);
CREATE INDEX IF NOT EXISTS idx_events_match_kind_tick ON events(match_id, kind, tick);
CREATE INDEX IF NOT EXISTS idx_generic_events_match_name ON generic_events(match_id, name);
CREATE INDEX IF NOT EXISTS idx_chat_match_tick ON chat(match_id, tick);

-- Player sound events: footsteps/lands/jumps/fall damage read from
-- CMsgSosStartSoundEvent at import (extract.sos.go) — one row per
-- ATTRIBUTED player sound; a source entity that resolves to no participant
-- never lands here (identity is never guessed). The SOS NAME carries the
-- surface data (kind/material/team_prefix/sos_name are copied from it at
-- extract time), so no material/VPK join exists — imports work without CS2
-- installed. steam_id is the participant join key (a bot keeps its
-- synthetic 0xFF-prefixed key: this is an event-shaped read, bots are not
-- dropped here — readers that want humans-only route through HumanOnly).
CREATE TABLE IF NOT EXISTS sound_events (
	match_id INTEGER NOT NULL REFERENCES matches(id) ON DELETE CASCADE,
	tick INTEGER NOT NULL DEFAULT 0,
	round INTEGER NOT NULL DEFAULT 0,
	steam_id TEXT NOT NULL DEFAULT '',
	kind TEXT NOT NULL DEFAULT '',
	material TEXT NOT NULL DEFAULT '',
	team_prefix TEXT NOT NULL DEFAULT '',
	sos_name TEXT NOT NULL DEFAULT ''
);
-- The one access path: GetSoundEvents is always match-scoped and
-- tick-ordered (inclusive window), and the presence count is the same
-- match-bounded scan. Deliberately NO (match_id, kind) twin — every reader
-- of this table is match-bounded, so a second index would only duplicate
-- match_id's leading column without a distinct query to serve.
CREATE INDEX IF NOT EXISTS idx_sound_events_match_tick ON sound_events(match_id, tick);

-- Deep match analytics: derived per-match rows, cross-match career
-- rollups, saved filter presets and the single-row rules config.
-- Deviations from plan §3 are noted per table; every child table FKs to
-- matches(id) ON DELETE CASCADE so delete/reprocess stay one-pass.

CREATE TABLE IF NOT EXISTS round_classifications (
	match_id INTEGER NOT NULL REFERENCES matches(id) ON DELETE CASCADE,
	round INTEGER NOT NULL,
	label TEXT NOT NULL DEFAULT '',
	confidence REAL NOT NULL DEFAULT 0,
	rule_version INTEGER NOT NULL DEFAULT 0,
	explanation TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (match_id, round)
);

-- Per-side buy classes: the eco thresholds' (analysis_config.eco_full_buy
-- / eco_force) analysis-rule OUTPUT for ONE side of one counted round —
-- the per-side chips and their why tooltips (Economy tab + match report).
-- Owner ruling 2026-11-12 ("all-stored rule", AGENTS.md "Analysis-rule
-- derived values"): analytics.Compute derives them from the run's config
-- at analyze time (store.ReplaceRoundSideClasses — the ONE writer) and
-- every read (store.GetEconomy) fetches the stored row; the retired
-- read-time fill (analytics.EconomyRows, which re-classified with the
-- CURRENT config on every read) survives only as the reference oracle in
-- internal/analytics' eco equivalence test.
--
-- Keys mirror round_economy's (match_id, round, side) — the same per-round
-- per-side grain the classification reads its equip from; round_classifications
-- stays THE round-level classification home (its label feeds the round
-- chips) and this table is its side-scoped extension, written in the SAME
-- Compute pass. A match analyzed before this table existed has NO rows:
-- the Economy view renders the honest "unknown" chip (its classChip
-- fallback) and the force-buy summary counts 0 until a rules save bumps
-- rule_version → the match goes behind → RecomputeAll, or a reprocess
-- re-analyzes it. There is no backfill and no ensure/ALTER path
-- (pre-release policy: stale local data is wiped + re-imported, never
-- migrated). A NEW TABLE reaches every existing DB at Open; adding these
-- as columns on round_classifications would NOT (the baseline only
-- CREATEs), which is why the shape is a table.
-- `team` (metrics expansion §5) is stamped in the SAME Compute pass
-- through the sideparity teamKeyAt formula (rules.TeamKeyAt — the team's
-- final side; '' for an unknown side): this row is side-grained, so it
-- names one team, unlike the round-grain classification above it.
CREATE TABLE IF NOT EXISTS round_side_classes (
	match_id INTEGER NOT NULL REFERENCES matches(id) ON DELETE CASCADE,
	round INTEGER NOT NULL,
	side TEXT NOT NULL,
	class TEXT NOT NULL DEFAULT '',
	why TEXT NOT NULL DEFAULT '',
	team TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (match_id, round, side)
);

CREATE TABLE IF NOT EXISTS player_round_stats (
	match_id INTEGER NOT NULL REFERENCES matches(id) ON DELETE CASCADE,
	round INTEGER NOT NULL,
	steam_id TEXT NOT NULL,
	name TEXT NOT NULL DEFAULT '',
	traded INTEGER NOT NULL DEFAULT 0,
	kast INTEGER NOT NULL DEFAULT 0,
	money_start INTEGER NOT NULL DEFAULT 0,
	equip INTEGER NOT NULL DEFAULT 0,
	spent INTEGER NOT NULL DEFAULT 0,
	rule_version INTEGER NOT NULL DEFAULT 0,
	-- `side` (metrics expansion §3.2, 2026-11-17): the player's freeze-
	-- end side sample for THIS round (round_player_sides' exact value,
	-- stamped with the row by analytics.PlayerRounds — '' when the round
	-- has no sample). This is the side carrier the plan's side partition
	-- assumes for player_round_stats; without it no per-round stat (KAST,
	-- damage, kills) could be partitioned by side (§6.5).
	side TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (match_id, round, steam_id)
);
CREATE INDEX IF NOT EXISTS idx_player_round_stats_player ON player_round_stats(match_id, steam_id);

-- Trade counts per player per match, written by analytics.Compute
-- (store.ReplaceTradeOpps — one tx per match) under the match's rule version.
-- Every rules-derived value is STORED at analyze time (AGENTS.md
-- "Analysis-rule derived values"). Defined ABOVE the Tier-1 index block so
-- its steam_id-leading index can live there (library-wide convention).
--
-- The trade window is analysis_config.trade_window_s; the opportunity radius
-- is analysis_config.trade_opp_distance (1000 world units, inclusive). A
-- TRADE OPPORTUNITY is a teammate death (an enemy kill in a counted round)
-- for which the player was alive at the death tick (death_positions) and
-- within the radius of the victim's death position. One opportunity per
-- teammate death.
--
--   opps         opportunities (above).
--   attempts     opportunities in which the player damaged the killer
--                (enemy 'damage' event by the player on the killer) within
--                the trade window after the death tick.
--   traded       the player's own deaths answered by a teammate killing the
--                killer within the window (the 'traded' kill_tags rows where
--                the player is the victim). Numerator of Traded-death rate.
--   mate_deaths  the player's deaths (kills with the player as victim) in
--                counted rounds at which at least one teammate was alive
--                (death_positions). Denominator of Traded-death rate.
--
-- The trade KILL count is not stored here: a kill by an opportunity within
-- the window is counted into player_stats.trade_kills (analytics.Compute).
--
-- HUMANS ONLY (is_bot = 0): bots are not stored. SPARSE: a player with all
-- four counts at 0 writes no row — reads treat "no row" as 0.
-- A trade_opp_distance or trade_window_s change bumps rule_version
-- (SetConfig) → the match is behind → RecomputeAll rewrites these rows.
-- Pre-release policy: a DB that lacks this shape is wiped + re-imported,
-- never migrated.
CREATE TABLE IF NOT EXISTS match_trade_opps (
	match_id INTEGER NOT NULL REFERENCES matches(id) ON DELETE CASCADE,
	steam_id TEXT NOT NULL,
	opps INTEGER NOT NULL DEFAULT 0,
	attempts INTEGER NOT NULL DEFAULT 0,
	traded INTEGER NOT NULL DEFAULT 0,
	mate_deaths INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (match_id, steam_id)
);

-- Stored metric VALUES (owner rulings 2026-11-13): every saved metric is
-- stored and never calculated for a saved read; a metric is always ONE
-- number addressed to a subject —
--   match scope   → one value for this subject in this match (match_id > 0)
--   profile scope → one value for this subject's career      (match_id = 0)
-- subject_key carries the subject: a player's SteamID64 (humans only — the
-- statement already applied store.HumanOnly), a team key ('ct'/'t' — the
-- sideparity teamKeyAt vocabulary), or '' for a match subject (and for the
-- career bucket, which is always player-subject). APP-LEVEL INVARIANT (no
-- schema CHECK — pre-release no-ALTER policy): a match- or team-subject
-- metric's rows always carry match_id > 0 — match_id = 0 is the career
-- bucket alone, pinned by store.InsertMetricValues' guard. dim is the
-- partition key ('' = unpartitioned; side/map/weapon arrive with the
-- partition phases) and value_key the identity slot (the identity
-- metric's value — the winner's key — '': every number-valued row). Both
-- default '' today: no writer partitions or addresses an identity yet.
-- NO HISTORY: rows exist only for the CURRENT generation; outdated rows
-- (either stamp behind) are DELETED by the compute pass, never retained.
-- Stamps are INTERNAL-ONLY: the canonical read serves only rows where both
-- stamps are live; no app surface renders a stamp. A group the statement
-- did not produce has NO row. subject_key has no FK —
-- a career key does not FK to the per-match roster (player_career
-- precedent, schema.sql:566-584). Reaching this table's shape on an
-- existing DB is the wipe's job (pre-release: wipe + re-import, never
-- ALTER).
CREATE TABLE IF NOT EXISTS metric_values (
	metric_id       INTEGER NOT NULL REFERENCES metrics(id) ON DELETE CASCADE,
	match_id        INTEGER NOT NULL DEFAULT 0,   -- 0 = the profile (career) grain
	subject_key     TEXT    NOT NULL DEFAULT '',  -- player SteamID64 | team key ('ct'/'t') | '' (match subject)
	dim             TEXT    NOT NULL DEFAULT '',  -- partition key ('' = unpartitioned)
	value           REAL,                         -- NULL = the statement had no data; shown as a dash, never 0
	value_key       TEXT    NOT NULL DEFAULT '',  -- identity value (identity metrics only; '' otherwise)
	metric_version  INTEGER NOT NULL DEFAULT 0,   -- metrics.version these values were computed under (0 = never stamped = behind)
	rule_version    INTEGER NOT NULL DEFAULT 0,   -- analysis rule generation that fed them (provenance + rules-axis staleness)
	computed_at     DATETIME,
	-- Raw-SQL scope tags: the reserved binds a
	-- run was supplied. '' and 0 for the unbound (library-wide) run and for
	-- every sugar row. A run replaces the rows carrying its own tags.
	scope_steam_id  TEXT    NOT NULL DEFAULT '',
	scope_round     INTEGER NOT NULL DEFAULT 0,
	-- Live-scope tags (LAZY-METRICS-PLAN phase 4): the window, map, side and
	-- baseline a profile statement was run under. '' when the statement uses
	-- none of those binds, so every other row keeps '' in all four.
	-- scope_window is 'all' or a decimal N; scope_map is 'all' or a map name;
	-- scope_side is 'all', 't' or 'ct'; scope_baseline is all_other, previous,
	-- same_map or none.
	scope_window    TEXT    NOT NULL DEFAULT '',
	scope_map       TEXT    NOT NULL DEFAULT '',
	scope_side      TEXT    NOT NULL DEFAULT '',
	scope_baseline  TEXT    NOT NULL DEFAULT '',
	-- Raw-SQL result columns other than subject_key, dim and value, as one
	-- JSON object. Opaque to the engine. '' for every sugar row.
	row_json        TEXT    NOT NULL DEFAULT '',
	PRIMARY KEY (metric_id, match_id, subject_key, dim, scope_steam_id, scope_round, scope_window, scope_map, scope_side, scope_baseline),
	CHECK (match_id >= 0)
);

-- Raw-SQL run records: one row per (metric, scope) run
-- that completed, stamped with the versions it ran under. A run that returned
-- zero rows leaves no metric_values row, so this table is what proves the
-- scope was computed. Keyed like metric_values' raw scope tags; cleared with
-- the same match/career rules (childTables, RebuildCareer) and with the
-- metric's own rows (ClearMetricValues).
CREATE TABLE IF NOT EXISTS metric_runs (
	metric_id      INTEGER NOT NULL REFERENCES metrics(id) ON DELETE CASCADE,
	match_id       INTEGER NOT NULL DEFAULT 0,
	scope_steam_id TEXT    NOT NULL DEFAULT '',
	scope_round    INTEGER NOT NULL DEFAULT 0,
	scope_window   TEXT    NOT NULL DEFAULT '',
	scope_map      TEXT    NOT NULL DEFAULT '',
	scope_side     TEXT    NOT NULL DEFAULT '',
	scope_baseline TEXT    NOT NULL DEFAULT '',
	metric_version INTEGER NOT NULL DEFAULT 0,
	rule_version   INTEGER NOT NULL DEFAULT 0,
	computed_at    DATETIME,
	PRIMARY KEY (metric_id, match_id, scope_steam_id, scope_round, scope_window, scope_map, scope_side, scope_baseline)
);

-- Metric→metric dependencies (owner ruling 6): extracted from expr at save
-- (the metric('name') ref) and stored by the referenced metric's UNIQUE
-- name — the name IS the expression's identity; ids churn on plugin replace
-- (ReplacePluginMetrics deletes + re-inserts), names do not. Re-derived
-- wholesale from the CURRENT expression on every save — no edge ever points
-- at a superseded expression (no-history model). dep_name has deliberately
-- NO FK: a system-removed upstream (plugin disable) must leave the edge so
-- the pass resolves-or-fails it honestly (missing upstream ⇒ dependent rows
-- absent — never 0). metric_id FKs CASCADE. Deleting a REFERENCED metric is
-- blocked at the API, never by the DB (plugin replace must not block).
CREATE TABLE IF NOT EXISTS metric_deps (
	metric_id INTEGER NOT NULL REFERENCES metrics(id) ON DELETE CASCADE,
	dep_name  TEXT    NOT NULL,
	PRIMARY KEY (metric_id, dep_name)
);

-- Per-tick player state: one row per (match, tick, present participant) at
-- the state-change grain. A row is written only when a participant's round,
-- side, alive or hp changes (the first observation of a participant is
-- always written). "No row" therefore means "no change in these fields",
-- never "absent": the alive count and the clutch survivor read the roster
-- (round_player_sides, kills, disconnects), not row presence.
--
-- Position, movement and weapon are NOT here. They are dense per-tick facts
-- and live on encounter_window_samples (see below). Raw positions and the
-- full sparse state stream stay in the per-match sidecar (internal/sidecar).
--
-- Population: the per-frame state population (every playing participant,
-- dead included, through the takeover routing), restricted to COUNTED rounds:
-- frames before the first counted round's start tick and frames while a
-- discarded (knife/warmup/post-match) round is current are never written.
-- steam_id is the accumulator key (a bot keeps its synthetic 0xFF key).
-- round is the stored (counted, 1..N) round number at that frame. hp is 0
-- when dead (a sample, not an inference).
--
-- Lifecycle: the rows STREAM in during the parse (store.TickWriter, in
-- chunked transactions of at most tickChunkRows rows so no single
-- transaction holds the writer long), so the table is deliberately NOT a
-- childTables entry — SaveExtracted runs after the parse and would erase
-- the freshly streamed rows. A reprocess wipes the match's rows when its
-- writer is created, every import failure path deletes them with the
-- half-written sidecar, and DeleteMatchData clears them through
-- streamedChildTables (the FK cascade is the backstop).
CREATE TABLE IF NOT EXISTS player_ticks (
	match_id INTEGER NOT NULL REFERENCES matches(id) ON DELETE CASCADE,
	tick     INTEGER NOT NULL,
	steam_id TEXT    NOT NULL,
	round    INTEGER NOT NULL DEFAULT 0,
	side     TEXT    NOT NULL DEFAULT '',
	alive    INTEGER NOT NULL DEFAULT 1,
	hp       INTEGER NOT NULL DEFAULT 100,
	PRIMARY KEY (match_id, tick, steam_id)
);

-- Tier 1 index pass (library-wide reads). Placed here because every table
-- they target now exists (the baseline script runs top-to-bottom).
--
-- The original three steam_id-leading indexes kill correlated full-table
-- scans on library-wide `WHERE steam_id = ?` reads: RebuildCareer's
-- per-group name subquery (player_stats p2, analytics.go) and
-- ListPlayers' HumanOnlyBySteamID bot check (players). Those are
-- O(library)-per-import and quadratic over a bulk import — measured 16-34 s
-- per RebuildCareer at 1,000 matches / 500-1,000 distinct players without
-- them (linear in the distinct-player count: minutes per import at
-- realistic overlap). Each index is a leading-column mirror of the
-- match_id-first primary key.
--
-- idx_events_kind_match turns library-wide `kind='kill'` scans into an
-- index seek. Its original consumer, CountPlayerTradeOpportunities'
-- per-row NOT EXISTS over every kill ever recorded, retired with the
-- query-time trade-opportunity derivation (2026-11-12 — the count is
-- now stored in match_trade_opps); the index stays for the other
-- library-wide kind-filtered reads (the builtin metric expressions).
--
-- idx_match_trade_opps_steam was the profile's stored trade-
-- opportunity denominator: one `SUM(opps) WHERE steam_id = ?` seek per
-- profile open. That reader (store.CountPlayerTradeOpportunities) left
-- with the profile Trade rate card's metric conversion, and the
-- metric expressions join match_trade_opps through its (match_id,
-- steam_id) primary key instead. The index STAYS: dropping it is DDL,
-- which the pre-release no-DDL rule forbids — it remains the
-- leading-column mirror of the match_id-first primary key above, ready
-- for the next library-wide steam_id read.
--
-- The jobs indexes cover the pending-job lookups (FindPendingJobByPath /
-- FindPendingJobByMatch — path/match_id + non-terminal status, newest
-- first). jobs grows append-forever and these run per listed demo file /
-- per reprocess, so they must not degrade into table scans as history
-- accumulates.
CREATE INDEX IF NOT EXISTS idx_players_steam ON players(steam_id);
CREATE INDEX IF NOT EXISTS idx_player_stats_steam ON player_stats(steam_id, match_id);
CREATE INDEX IF NOT EXISTS idx_player_round_stats_steam ON player_round_stats(steam_id, match_id);
CREATE INDEX IF NOT EXISTS idx_events_kind_match ON events(kind, match_id);
CREATE INDEX IF NOT EXISTS idx_jobs_path ON jobs(path);
CREATE INDEX IF NOT EXISTS idx_jobs_match ON jobs(match_id);
-- Stored metric values: match-leading serves the scoreboard/appendix read
-- AND the childTables per-match clear; the subject-leading member serves
-- the career read (subject_key equality at match_id = 0) and the series
-- read (subject_key equality with match_id > 0) — the same
-- subject_key-leading convention as player_career's consumers, now keyed
-- by the generalized subject (a team key is not a steamid); both members
-- carry the new key columns (subject_key/dim — the metric_values PK) so a
-- key-shaped probe stays an index seek as subjects and partitions land.
-- dep_name-leading serves the delete-block/dependents lookup. The PK's
-- metric_id prefix already serves per-metric invalidation deletes and the
-- sweep's per-metric outdated-row removal.
CREATE INDEX IF NOT EXISTS idx_metric_values_match ON metric_values(match_id, metric_id, subject_key, dim);
CREATE INDEX IF NOT EXISTS idx_metric_values_subject ON metric_values(subject_key, match_id, metric_id, dim);
CREATE INDEX IF NOT EXISTS idx_metric_deps_dep ON metric_deps(dep_name);
CREATE INDEX IF NOT EXISTS idx_match_trade_opps_steam ON match_trade_opps(steam_id, match_id);
-- idx_player_ticks_steam serves the library-wide per-player reads of the
-- tick table (one player's frames in one match, or across the library):
-- the match_id-first primary key cannot seek on steam_id, and a scan of
-- a ~1.3M-row-per-match table is the cost this block exists to avoid
-- Same leading-column mirror of the match_id-first key as the
-- other steam_id members.
CREATE INDEX IF NOT EXISTS idx_player_ticks_steam ON player_ticks(steam_id, match_id);

CREATE TABLE IF NOT EXISTS kill_tags (
	match_id INTEGER NOT NULL REFERENCES matches(id) ON DELETE CASCADE,
	seq INTEGER NOT NULL,
	tick INTEGER NOT NULL DEFAULT 0,
	round INTEGER NOT NULL DEFAULT 0,
	kind TEXT NOT NULL DEFAULT '',
	a_steam TEXT NOT NULL DEFAULT '',
	a_name TEXT NOT NULL DEFAULT '',
	b_steam TEXT NOT NULL DEFAULT '',
	b_name TEXT NOT NULL DEFAULT '',
	distance REAL NOT NULL DEFAULT 0,
	won_by TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (match_id, seq)
);
CREATE INDEX IF NOT EXISTS idx_kill_tags_match_kind ON kill_tags(match_id, kind);
CREATE INDEX IF NOT EXISTS idx_kill_tags_player ON kill_tags(match_id, a_steam);

-- Utility rows: one row per grenade DETONATION paired with its throw.
-- Throw-side facts are throw-based (throw_tick + throw_x/throw_y — 0/NULL
-- when no throw paired, never an interpolated throw time); det_x/det_y
-- stay the honest detonation position (stored, no longer displayed).
-- Baseline only (pre-first-release): a column added here cannot reach an
-- existing database, since the baseline only ever CREATEs — the answer
-- is wipe + re-import (make deep-clean CONFIRM=1), never an ALTER path.
CREATE TABLE IF NOT EXISTS utility_events (
	match_id INTEGER NOT NULL REFERENCES matches(id) ON DELETE CASCADE,
	seq INTEGER NOT NULL,
	tick INTEGER NOT NULL DEFAULT 0,
	throw_tick INTEGER NOT NULL DEFAULT 0,
	round INTEGER NOT NULL DEFAULT 0,
	thrower TEXT NOT NULL DEFAULT '',
	thrower_name TEXT NOT NULL DEFAULT '',
	kind TEXT NOT NULL DEFAULT '',
	throw_x REAL,
	throw_y REAL,
	det_x REAL,
	det_y REAL,
	damage INTEGER NOT NULL DEFAULT 0,
	flash_ms INTEGER NOT NULL DEFAULT 0,
	affected TEXT NOT NULL DEFAULT '',
	site TEXT NOT NULL DEFAULT '',
	trajectory_ref TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (match_id, seq)
);
CREATE INDEX IF NOT EXISTS idx_utility_events_player ON utility_events(match_id, thrower);

-- Cross-match career rollup: NOT per-match (no match_id, no FK) — rebuilt
-- in full from player_stats ⋈ matches; raw counts only (identity, name,
-- match and win counts — every derived career number is a stored metric
-- row). steam_id (the SteamID64 string) is the stable identity key (plan
-- M1 identity notes).
CREATE TABLE IF NOT EXISTS player_career (
	steam_id TEXT PRIMARY KEY,
	name TEXT NOT NULL DEFAULT '',
	matches INTEGER NOT NULL DEFAULT 0,
	wins INTEGER NOT NULL DEFAULT 0,
	updated_at DATETIME NOT NULL
);

CREATE TABLE IF NOT EXISTS saved_filters (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL,
	scope TEXT NOT NULL DEFAULT '',
	filter_json TEXT NOT NULL DEFAULT '',
	created_at DATETIME NOT NULL,
	UNIQUE (name, scope)
);

-- Single-row rules config (plan M3 §3): id is pinned to 1 by CHECK; the
-- Go GetConfig seeds DefaultConfig on first use (trade 5s / full 20000 /
-- force 10000 / trade-opp 1000u — the 2026-11-18 bump of
-- store.DefaultConfig.RuleVersion 1 → 2: the enemy-damage folds in
-- analytics.rounds.go / analytics.utility.go (owner ruling
-- 2026-11-17) changed stored analysis outputs).
-- The DEFAULTs MIRROR store.DefaultConfig — the Go seed is the ONE
-- canonical source (GetConfig's explicit INSERT writes every column, so
-- these are never read in practice; the eco pair used to disagree here
-- at 4000/2000 — a dead value that made the file contradict the seed).
-- The mirror is pinned by TestAnalysisConfigDDLDefaultsMatchGoSeed, so
-- the two can never silently drift apart again.
CREATE TABLE IF NOT EXISTS analysis_config (
	id INTEGER PRIMARY KEY CHECK (id = 1),
	trade_window_s REAL NOT NULL DEFAULT 5.0,
	eco_full_buy INTEGER NOT NULL DEFAULT 20000,
	eco_force INTEGER NOT NULL DEFAULT 10000,
	trade_opp_distance INTEGER NOT NULL DEFAULT 1000,
	rule_version INTEGER NOT NULL DEFAULT 2
);

-- Communications: the voice presence header + encrypted-chat provenance.
-- The voice CHUNK index is deliberately NOT here: it is one fixed-record
-- <steamid>.idx per player beside its Opus payloads in the match's sidecar
-- (<matchDir>/voice, internal/sidecar) — voice is ~77% of a match's rows,
-- and the index belongs with the audio it addresses. Every voice table FKs
-- to matches(id) ON DELETE CASCADE so delete/reprocess stay one-pass (they
-- join childTables).
--
-- Deliberate deviation from plan §3: there is no voice_players table —
-- per-player summaries are read-time derivations over the sidecar index.

CREATE TABLE IF NOT EXISTS voice_presence (
	match_id INTEGER PRIMARY KEY REFERENCES matches(id) ON DELETE CASCADE,
	chunk_count INTEGER NOT NULL DEFAULT 0,
	player_count INTEGER NOT NULL DEFAULT 0,
	caster_count INTEGER NOT NULL DEFAULT 0,
	key_found INTEGER NOT NULL DEFAULT 0,
	out_sample_rate INTEGER NOT NULL DEFAULT 16000
);

-- Custom metric engine + read-only SQL console (plan §2.1–2.2).
--
-- Coordination contract: the `metrics` table column list below is FIXED —
-- internal/store/platform_store.go embeds the identical DDL as its
-- defensive ensureMetricsTable fallback and writes plugin rows into it
-- (ON CONFLICT(name) DO UPDATE). Keep both copies byte-compatible.
-- short_name is optional user-entered display text (DEFAULT ''): it is
-- read ONLY where a metric column header is width-constrained — the
-- display criterion there is short_name || title || name (today exactly
-- one site: Match's scoreboard metric header), title || name everywhere
-- else.
--
-- Builtins (origin='builtin') are seeded below; the exact count is in HANDOFF.md section 5 —
-- trade_rate (owner ruling) plus the dogfooding set (design §3.0: 8
-- match / 9 profile scopes) — trade_rate + adr, entry_rate, hs_pct,
-- kast, kd, trade_rate_deaths + kda (match; kda is w13d's scoreboard
-- KDA conversion from a Go calculation, and its row sits at the end of
-- the INSERT below) and the nine career_* rows (profile, inert until
-- their surface switches) — plus the 42-row inferred set: 38
-- match-scope restatements (27 single-source rows over
-- the per-match player stats, rounds, duels, clutches, grenades and
-- drops; 10 over the stored round/side buy classifications; 1
-- victim-side duel count) and 4 profile-scope rows (career_clutches +
-- the three opening-duel rows) — plus the M3 combat-damage addendum
-- (dmg_no_kill + kill_conversion, plan §7 M3; 2026-11-17 re-pin of the
-- FIFTY-NINE count and the scope split it sanctions: the plan's §8
-- seed list names both rows as numeric match seeds) — plus the Option
-- A count addendum (22 rows: 16 match raw player_stats count rows + 6
-- profile rows — owner Option A extension, 2026-11-17, an owner
-- amendment the plan's §8 does not list) — plus the subject-axis
-- addendum (4 rows with an explicit subject in their own INSERT: 3
-- match-scope — lost_equip (match subject) + team_force_win_rate and
-- team_lost_equip (team subjects) — and 1 profile win_pct; plan §8
-- (M8/M4 rows), 2026-11-17 — the M8/M4 rows the grammar expresses;
-- pistol_hold and avg_equip_gap were reported NOT expressible in the
-- grammar at that point (no next-round window, no per-row subtraction)
-- and are no longer reported — they land in the grammar addendum
-- below) — plus the identity addendum (5
-- match rows with an explicit subject AND the identity format: the M1
-- top-card seeds top_fragger/best_adr/most_util/entry_opens/most_mvps
-- over argmax — plan §8 (M1 identity row), 2026-11-17) — plus the
-- grammar addendum (2 rows with an explicit subject in their own
-- INSERT: pistol_hold + avg_equip_gap, plan §8 (M8 rows), 2026-11-17 —
-- the two M8 rows Phase 4 deferred as inexpressible, now over the
-- next() round window and the diff() row difference — internal/metrics
-- doc.go). Scope split:
-- 76 match / 33 profile (2026-11-17: +2 match M3, then +16 match +6
-- profile Option A, then +3 match +1 profile subject-axis, then +5
-- match identity, then +10 profile partition, then +3 profile weapon;
-- 2026-11-18: +1 profile weapon-damage flip, then +2 match
-- view-aggregate relocation rows — the ME8 audit's force-card counts).
-- The profile rows land here with the match rows: one owner for one
-- statement, zero visible effect (nothing reads them until their
-- surface converts). These rows are how the set reaches a database
-- seeded before them: the INSERT OR IGNORE below ADDS missing rows at
-- every Open and never rewrites a stored one (pre-release policy: no
-- migrations, no versioned contracts — stale seed text stays as
-- written until the row is wiped).
-- internal/metrics' fixture test locks each row's name/expr/scope/
-- format/short_name/denominator/doc/count and proves every expression
-- compiles and returns the hand-computed seed values under the join
-- grammar (internal/metrics/doc.go).

-- No scope, subject or partition column (ruling 51): a
-- metric's scope is derived from its binds (metrics.RawScopeOf), and
-- partitioning is the statement's dim column. format carries no
-- SQL CHECK: its vocabulary is the app-level contract
-- (metricservice.metricFormats — which gains 'identity', the key-valued
-- format, beside this readiness change).
-- held: 1 = the user cancelled this metric's stored run. Background sweeps
-- skip a held metric and its dependents; only saving the metric clears the
-- hold (metric_hold_store.go). Compute state, not definition.
CREATE TABLE IF NOT EXISTS metrics (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT UNIQUE NOT NULL,
	title TEXT NOT NULL DEFAULT '',
	short_name TEXT NOT NULL DEFAULT '',
	expr TEXT NOT NULL,
	-- The expanded form of expr: the plain SQL that runs. expr keeps the macro form
	-- (what the editor shows); ExpandMetricMacros writes this at every save.
	run_expr TEXT NOT NULL DEFAULT '',
	format TEXT NOT NULL DEFAULT '',
	doc TEXT NOT NULL DEFAULT '',
	origin TEXT NOT NULL DEFAULT 'user',
	plugin_id TEXT NOT NULL DEFAULT '',
	-- The physical tables the metric's compiled statement reads, comma-
	-- joined and sorted, derived by the save
	-- gate. '' means not derived (builtins until their port; plugin rows
	-- after an upsert until the next gate pass).
	touched TEXT NOT NULL DEFAULT '',
	version INTEGER NOT NULL DEFAULT 1,
	created_at DATETIME,
	held INTEGER NOT NULL DEFAULT 0,
	-- 0 = disabled: the row, its values and edges stay, but nothing computes it (SetMetricEnabled).
	enabled INTEGER NOT NULL DEFAULT 1
);

-- Console run history: appended after every Run (success or error), capped
-- at the 100 newest by AppendQueryHistory. `row_count` (not `rows`, a
-- SQLite keyword) carries the returned-row count.
CREATE TABLE IF NOT EXISTS query_history (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	sql TEXT NOT NULL,
	ms INTEGER NOT NULL DEFAULT 0,
	row_count INTEGER NOT NULL DEFAULT 0,
	ok INTEGER NOT NULL DEFAULT 0,
	ran_at DATETIME NOT NULL
);

CREATE TABLE IF NOT EXISTS saved_queries (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL UNIQUE,
	description TEXT NOT NULL DEFAULT '',
	sql TEXT NOT NULL,
	created_at DATETIME NOT NULL
);

-- User report templates — the Reports Builder's authored documents.
-- Document-shaped like saved_queries above (one row = one document: a
-- unique identity + the payload + a timestamp), NOT the metrics origin
-- partition: this table holds ONE origin's rows (every insert writes
-- origin = 'user'), so it needs no origin rank, no plugin_id and no
-- version counter — `origin` exists so ListReportTemplates can attribute
-- EVERY template (builtin / user / plugin) through one field, which is
-- where attribution rides (platformservice.go reportTplFromPlugin).
--
-- `id` is the template's IDENTITY as a slug, not a row number: it must
-- satisfy the plugin manifest's slug contract ^[a-z0-9-]{2,40}$
-- (internal/plugin/manifest.go slugRe) so a saved template is
-- bundle-able by a later wave without re-shaping its id — the service
-- slugifies the title on create and de-dupes against every id already
-- in play (platformservice.go SaveReportTemplate). scope/format carry
-- the same CHECK vocabulary the plugin manifest validates, so a stored
-- row can never hold a value the renderer's switch rejects.
--
-- One baseline, no versioning (AGENTS "Version nothing until the first
-- release"): this table is part of THE schema.sql applied on every Open
-- — there is no schema_version and no upgrade path; a schema-reach
-- problem is resolved by wipe + re-import, never by an ALTER.
CREATE TABLE IF NOT EXISTS report_templates (
	id TEXT PRIMARY KEY,
	title TEXT NOT NULL,
	scope TEXT NOT NULL CHECK (scope IN ('match', 'player', 'round')),
	format TEXT NOT NULL CHECK (format IN ('md', 'html')),
	body TEXT NOT NULL,
	origin TEXT NOT NULL DEFAULT 'user',
	created_at DATETIME NOT NULL,
	updated_at DATETIME NOT NULL
);

-- User components and builtin components (origin 'builtin': the names of the shipped
-- panels, seeded below), and the surfaces they are placed on. `components.name` is what a
-- placement and a `spectra.Child` reference; a placement's `component` carries NO foreign key,
-- so a name that resolves to nothing is reported by the reader, never refused by the DDL.
-- Absence means the builtin: a surface with no placement rows renders its
-- builtin. One baseline, no versioning.
CREATE TABLE IF NOT EXISTS components (
	id INTEGER PRIMARY KEY,
	name TEXT NOT NULL UNIQUE,
	source TEXT NOT NULL,
	origin TEXT NOT NULL DEFAULT 'user',
	-- The plugin that supplied a plugin component (origin 'plugin'); '' for every other origin.
	plugin_id TEXT NOT NULL DEFAULT '',
	created_at DATETIME NOT NULL,
	updated_at DATETIME NOT NULL
);

-- component_refs: what a user component references, as the frontend parsed it from its Svelte
-- AST (kind 'component': a spectra.Child name; kind 'metric': a spectra.metric name). Keyed by
-- referrer NAME (the component's current name, rewritten by its rename); no foreign key, so a
-- rename or delete of the target is checked here, never refused by the DDL.
CREATE TABLE IF NOT EXISTS component_refs (
	referrer TEXT NOT NULL,
	kind     TEXT NOT NULL CHECK (kind IN ('component', 'metric')),
	target   TEXT NOT NULL,
	PRIMARY KEY (referrer, kind, target)
);
CREATE INDEX IF NOT EXISTS idx_component_refs_target ON component_refs(kind, target);

-- The builtin components, seeded by name: their names are permanent (composed by name, so
-- never renamed), and the UNIQUE constraint refuses a user component of the same name. Their
-- source is the shipped code (builtin_overrides edits it), so the row carries none.
INSERT OR IGNORE INTO components (name, source, origin, created_at, updated_at) VALUES ('profile', '', 'builtin', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP);
INSERT OR IGNORE INTO components (name, source, origin, created_at, updated_at) VALUES ('profile-career', '', 'builtin', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP);
INSERT OR IGNORE INTO components (name, source, origin, created_at, updated_at) VALUES ('profile-trend', '', 'builtin', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP);
INSERT OR IGNORE INTO components (name, source, origin, created_at, updated_at) VALUES ('profile-sides', '', 'builtin', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP);
INSERT OR IGNORE INTO components (name, source, origin, created_at, updated_at) VALUES ('profile-maps', '', 'builtin', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP);
INSERT OR IGNORE INTO components (name, source, origin, created_at, updated_at) VALUES ('profile-teammates', '', 'builtin', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP);
INSERT OR IGNORE INTO components (name, source, origin, created_at, updated_at) VALUES ('profile-opponents', '', 'builtin', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP);
INSERT OR IGNORE INTO components (name, source, origin, created_at, updated_at) VALUES ('profile-records', '', 'builtin', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP);
INSERT OR IGNORE INTO components (name, source, origin, created_at, updated_at) VALUES ('profile-positioning', '', 'builtin', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP);
INSERT OR IGNORE INTO components (name, source, origin, created_at, updated_at) VALUES ('profile-weapons', '', 'builtin', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP);
INSERT OR IGNORE INTO components (name, source, origin, created_at, updated_at) VALUES ('profile-history', '', 'builtin', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP);
INSERT OR IGNORE INTO components (name, source, origin, created_at, updated_at) VALUES ('profile-aim', '', 'builtin', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP);
INSERT OR IGNORE INTO components (name, source, origin, created_at, updated_at) VALUES ('profile-openings', '', 'builtin', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP);
INSERT OR IGNORE INTO components (name, source, origin, created_at, updated_at) VALUES ('profile-clutches', '', 'builtin', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP);
INSERT OR IGNORE INTO components (name, source, origin, created_at, updated_at) VALUES ('profile-utility', '', 'builtin', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP);
INSERT OR IGNORE INTO components (name, source, origin, created_at, updated_at) VALUES ('profile-trades', '', 'builtin', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP);
INSERT OR IGNORE INTO components (name, source, origin, created_at, updated_at) VALUES ('profile-economy', '', 'builtin', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP);
INSERT OR IGNORE INTO components (name, source, origin, created_at, updated_at) VALUES ('match-reports', '', 'builtin', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP);
INSERT OR IGNORE INTO components (name, source, origin, created_at, updated_at) VALUES ('match', '', 'builtin', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP);
INSERT OR IGNORE INTO components (name, source, origin, created_at, updated_at) VALUES ('match-heatmap', '', 'builtin', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP);
INSERT OR IGNORE INTO components (name, source, origin, created_at, updated_at) VALUES ('match-combat-kill-tags', '', 'builtin', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP);
INSERT OR IGNORE INTO components (name, source, origin, created_at, updated_at) VALUES ('match-combat-clutches', '', 'builtin', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP);
INSERT OR IGNORE INTO components (name, source, origin, created_at, updated_at) VALUES ('match-trades', '', 'builtin', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP);
INSERT OR IGNORE INTO components (name, source, origin, created_at, updated_at) VALUES ('match-duels', '', 'builtin', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP);
INSERT OR IGNORE INTO components (name, source, origin, created_at, updated_at) VALUES ('match-aim', '', 'builtin', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP);
-- The round-events grid panel (DESIGN 4.15), on the Rounds tab: a new panel id, beside the match-* rows.
INSERT OR IGNORE INTO components (name, source, origin, created_at, updated_at) VALUES ('match-round-grid', '', 'builtin', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP);
INSERT OR IGNORE INTO components (name, source, origin, created_at, updated_at) VALUES ('match-economy', '', 'builtin', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP);
INSERT OR IGNORE INTO components (name, source, origin, created_at, updated_at) VALUES ('match-economy-curve', '', 'builtin', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP);
INSERT OR IGNORE INTO components (name, source, origin, created_at, updated_at) VALUES ('match-economy-cards', '', 'builtin', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP);
INSERT OR IGNORE INTO components (name, source, origin, created_at, updated_at) VALUES ('match-economy-rounds', '', 'builtin', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP);
INSERT OR IGNORE INTO components (name, source, origin, created_at, updated_at) VALUES ('match-utility', '', 'builtin', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP);
INSERT OR IGNORE INTO components (name, source, origin, created_at, updated_at) VALUES ('match-utility-summary', '', 'builtin', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP);
INSERT OR IGNORE INTO components (name, source, origin, created_at, updated_at) VALUES ('match-utility-log', '', 'builtin', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP);
INSERT OR IGNORE INTO components (name, source, origin, created_at, updated_at) VALUES ('match-utility-damage', '', 'builtin', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP);
INSERT OR IGNORE INTO components (name, source, origin, created_at, updated_at) VALUES ('match-utility-blind', '', 'builtin', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP);
INSERT OR IGNORE INTO components (name, source, origin, created_at, updated_at) VALUES ('match-overview', '', 'builtin', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP);
INSERT OR IGNORE INTO components (name, source, origin, created_at, updated_at) VALUES ('match-rosters', '', 'builtin', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP);
INSERT OR IGNORE INTO components (name, source, origin, created_at, updated_at) VALUES ('match-scoreboard', '', 'builtin', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP);
INSERT OR IGNORE INTO components (name, source, origin, created_at, updated_at) VALUES ('match-rounds', '', 'builtin', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP);

CREATE TABLE IF NOT EXISTS layout_placements (
	surface TEXT NOT NULL,
	position INTEGER NOT NULL,
	component TEXT NOT NULL,
	props TEXT NOT NULL DEFAULT '{}',
	hidden INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (surface, position)
);

-- The in-place edits of builtins (owner rulings 43 and 44): one row per
-- builtin the user has edited. The key is namespaced by kind so the three
-- kinds never collide: `builtin-…` is a builtin component (its source), `report:<id>`
-- a builtin report template (its body), and `metric:<name>` a builtin metric
-- (its expr). The row overrides the shipped text wherever that builtin is used;
-- restore to default deletes the row. `shipped` holds a metric's shipped SQL
-- (its metrics.expr is overwritten by the edit, so restore reads it back here);
-- empty for the other kinds, whose shipped text is embedded in the app.
-- One baseline, no versioning.
CREATE TABLE IF NOT EXISTS builtin_overrides (
	id TEXT PRIMARY KEY,
	source TEXT NOT NULL,
	shipped TEXT NOT NULL DEFAULT '',
	created_at DATETIME NOT NULL,
	updated_at DATETIME NOT NULL
);

-- THE builtins, seeded (see header): exactly one hundred and nine —
-- trade_rate
-- (the original owner ruling), the dogfooding set (seven more match-
-- scope rows and nine profile-scope rows), the inferred set (42
-- rows: 38 match / 4 profile), the M3 combat-damage addendum (2
-- match rows, dmg_no_kill + kill_conversion — plan §7 M3/§8, the
-- 2026-11-17 count re-pin), the Option A count addendum (22 rows:
-- 16 match raw-count rows + 6 profile rows — owner Option A
-- extension, 2026-11-17) and the subject-axis addendum (4 rows —
-- plan §8 (M8/M4 rows), 2026-11-17: lost_equip + win_pct restate the
-- Economy/profile cards' Formula titles, the two team rows are the
-- per-team halves of the same Economy cards; each with the
-- interpretation recorded in its doc). The identity addendum (5
-- match rows in their own INSERT below — plan §8 (M1 identity row),
-- 2026-11-17) carries format=identity, the first seeded rows whose
-- value is a KEY, the partition addendum (10 rows in their own
-- INSERT below — plan §8 (M5/M6 rows), 2026-11-17: the Sides and
-- Maps tables' stored twins, every row partition='side' or 'map') and
-- the weapon addendum (3 rows — plan §8 (M7 row), 2026-11-17:
-- kills/headshots matched the fold EXACTLY over the golden demo and
-- shipped; the damage column's structural gap escalated, then FLIPPED
-- 2026-11-18 — the capped_dmg ingest stamp closed Δ4509 (HP-cap 4330 +
-- known-side team 164 + post-match 15), the M7 gate pinned equality and
-- the column migrated — 72 match + 33 profile across the whole set) and
-- the grammar addendum (2 rows in their own
-- INSERT below — plan §8 (M8 rows), 2026-11-17: pistol_hold +
-- avg_equip_gap, the two M8 rows the Phase 4 grammar finding deferred
-- as inexpressible, over the next() round window and the diff() row
-- difference) and the view-aggregate relocation addendum (2 rows in
-- their own INSERT below — ME8 exception audit, 2026-11-18:
-- team_force_wins + team_force_rounds, the force card's per-team count
-- pairs the view still computed — the view-aggregate rule's third
-- clause, cited in that block) — 76 match + 33 profile across the
-- whole set). The eighth
-- match-scope dogfooding row (kda, w13d's
-- scoreboard KDA conversion) sits at the END of the first INSERT — row
-- order here is presentation only (ListMetrics orders builtins by
-- name), so its position changes nothing but the numbering.
-- INSERT OR IGNORE keyed on the UNIQUE name: re-applying the baseline
-- on every Open must not duplicate or reset a row — it is also the one
-- path by which rows 17…59 reach a database seeded before them.
-- short_name is written explicitly: header labels ONLY — the
-- dogfooding set's scoreboard/Combat labels and, among the inferred
-- set, the nine width-constrained scoreboard columns (A, Open K, Open
-- D, Streak, 2K, 3K, 4K, 5K, Trade); every other row ships empty ('' —
-- its header falls back to title; display criterion
-- short_name || title || name — Match's scoreboard metric header).
-- Every short_name is at most SIX characters — the same cap
-- SaveMetric enforces on user input (metricservice.go).
-- version is omitted (DEFAULT 1) on every row.
-- Every builtin expr is RAW SQL: one
-- read-only SELECT returning subject_key, dim and value. Match-scope rows
-- bind :match_id (one run per ready match, so the stored rows are per
-- match); profile rows run library-wide (match_id 0). The bot predicate
-- (store.HumanOnlyBySteamID's SQL form) is in every statement. A NULL value
-- means no data and shows as a dash (ruling 23). dmg_no_kill, kill_conversion
-- and match_weapon_damage read round_player_sides (S09), and shots reads
-- player_ticks and is checked the same way: it is checked at the owner's
-- wipe gate, not before it (ruling 24).
INSERT OR IGNORE INTO metrics (name, title, short_name, expr, format, doc, origin, created_at) VALUES
('match_trade_rate', 'Trade success %', '',
 'SELECT ps.steam_id AS subject_key, '''' AS dim, 1.0*ps.trade_kills / mto.opps AS value FROM player_stats ps LEFT JOIN match_trade_opps mto ON mto.match_id = ps.match_id AND mto.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}',
 'percent',
 'Formula: sum(trade_kills) / sum(match_trade_opps.opps) — trade kills ÷ trade opportunities, addressed per player over the joined sources. ',
 'builtin', CURRENT_TIMESTAMP),
('match_trade_attempt_rate', 'Trade attempt %', '',
 'SELECT ps.steam_id AS subject_key, '''' AS dim, 1.0*COALESCE(mto.attempts, 0) / mto.opps AS value FROM player_stats ps LEFT JOIN match_trade_opps mto ON mto.match_id = ps.match_id AND mto.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}',
 'percent',
 'Formula: sum(match_trade_opps.attempts) / sum(match_trade_opps.opps) — trade attempts ÷ trade opportunities, addressed per player.',
 'builtin', CURRENT_TIMESTAMP),
('match_trade_attempts', 'Trade attempts', '',
 'SELECT ps.steam_id AS subject_key, '''' AS dim, COALESCE(mto.attempts, 0) AS value FROM player_stats ps LEFT JOIN match_trade_opps mto ON mto.match_id = ps.match_id AND mto.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}',
 'int',
 'Formula: sum(match_trade_opps.attempts) — trade opportunities in which the player damaged the killer inside the trade window, addressed per player (no partition).',
 'builtin', CURRENT_TIMESTAMP),
('match_traded_deaths', 'Traded deaths', '',
 'SELECT ps.steam_id AS subject_key, '''' AS dim, COALESCE(mto.traded, 0) AS value FROM player_stats ps LEFT JOIN match_trade_opps mto ON mto.match_id = ps.match_id AND mto.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}',
 'int',
 'Formula: sum(match_trade_opps.traded) — the player''s deaths avenged by a teammate killing the killer inside the trade window, addressed per player (no partition).',
 'builtin', CURRENT_TIMESTAMP),
-- match-scope dogfooding set (D1/D4/D5/D6/D7/D8): the four converted
-- scoreboard columns plus the Combat Entry%/Trade% pair — recompute
-- from the raw stored inputs, never a query-time calculation.
-- ADR, Entry% and career_adr carry the `rounds` DENOMINATOR (owner
-- ruling 2026-11-16): CS2 per-round statistics divide by the match's
-- rounds, never by the rounds the player personally played (100 damage
-- in 1 of 24 rounds is ADR ≈ 4.2), and career ADR is the POOLED
-- micro-average Σ damage ÷ Σ rounds of those matches — never an
-- unweighted mean of per-match ADRs (that older ruling is superseded).
-- The engine supplies the divisor from the denominator column: match
-- scope counts the match's rounds, profile scope the subject's
-- player_round_stats rows (human roster × every counted round — bots
-- carry no per-round rows, 2026-11-17).
('match_adr', 'ADR', 'ADR',
 'SELECT ps.steam_id AS subject_key, '''' AS dim, 1.0*COALESCE(f.total_damage, 0) / NULLIF({{MATCH_ROUNDS:ps}}, 0) AS value FROM player_stats ps LEFT JOIN (WITH {{DAMAGE_CTE}}, fold AS (SELECT match_id, attacker AS steam_id, ''total_damage'' AS f, SUM(capped_dmg) AS n FROM edmg GROUP BY match_id, attacker) {{FOLD_PIVOT:total_damage}}) {{PLAYER_FOLD_JOIN}} WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}',
 'float1',
 'Formula: sum(total_damage) / the match''s counted rounds (denominator: rounds) — enemy damage per round of the match, addressed per player — never the rounds that player personally played.',
 'builtin', CURRENT_TIMESTAMP),
('match_entry_rate', 'Entry%', 'Entry%',
 'SELECT player_stats.steam_id AS subject_key, '''' AS dim, 1.0*player_stats.entry_kills / NULLIF((SELECT COUNT(*) FROM rounds WHERE match_id = player_stats.match_id), 0) AS value FROM player_stats WHERE player_stats.match_id = :match_id AND {{HUMAN:player_stats.steam_id}}',
 'percent',
 'Formula: sum(entry_kills) / the match''s rounds (denominator: rounds) — entry (first-blood) kills ÷ the match''s rounds, addressed per player — a percent; at most one first blood per round.',
 'builtin', CURRENT_TIMESTAMP),
('match_hs_pct', 'HS%', 'HS%',
 'WITH {{KILLS_CTE}},
{{KILLS_EK}},
agg AS (
SELECT attacker AS steam_id, COUNT(*) AS n, SUM(headshot) AS hs FROM ek GROUP BY attacker
)
SELECT p.steam_id AS subject_key, '''' AS dim, CASE WHEN agg.n > 0 THEN 1.0 * agg.hs / agg.n END AS value
FROM players p
LEFT JOIN agg ON agg.steam_id = p.steam_id
WHERE p.match_id = :match_id AND {{HUMAN:p.steam_id}}
ORDER BY p.steam_id',
 'percent',
 'Formula: headshot kills ÷ kills, addressed per player — a share (the percent format shows it as a percent), a dash when the player has no kills (no pool), never 0.',
 'builtin', CURRENT_TIMESTAMP),
('match_kast', 'KAST%', 'KAST%',
 'SELECT grp AS subject_key, '''' AS dim, v AS value FROM (SELECT match_id AS mid, steam_id AS grp, AVG(kast) AS v FROM player_round_stats WHERE player_round_stats.match_id = :match_id AND ({{HUMAN:steam_id:player_round_stats.steam_id}}) GROUP BY mid, grp ORDER BY mid, grp) WHERE mid = :match_id',
 'percent',
 'Formula: avg(kast) — the share of the player''s recorded rounds with a K, A, T or S, addressed per player — a percent (the scoreboard''s KAST%).',
 'builtin', CURRENT_TIMESTAMP),
('match_kd', 'K/D', 'K/D',
 'SELECT ps.steam_id AS subject_key, '''' AS dim, 1.0*COALESCE(f.kills, 0) / MAX(COALESCE(f.deaths, 0), 1) AS value FROM player_stats ps LEFT JOIN (WITH {{KILLS_CTE}}, {{KILLS_EK}} SELECT match_id, steam_id, SUM(CASE WHEN f = ''kills'' THEN n END) AS kills, SUM(CASE WHEN f = ''deaths'' THEN n END) AS deaths FROM (SELECT match_id, attacker AS steam_id, ''kills'' AS f, COUNT(*) AS n FROM ek GROUP BY match_id, attacker UNION ALL SELECT match_id, victim AS steam_id, ''deaths'' AS f, COUNT(*) AS n FROM k WHERE victim <> '''' GROUP BY match_id, victim) GROUP BY match_id, steam_id) {{PLAYER_FOLD_JOIN}} WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}',
 'float2',
 'Formula: sum(kills) / max(sum(deaths), 1) — kills per death, addressed per player; the denominator is floored at one, so a deathless player shows the kill count.',
 'builtin', CURRENT_TIMESTAMP),
('match_trade_rate_deaths', 'Traded-death %', 'Trade%',
 'SELECT ps.steam_id AS subject_key, '''' AS dim, 1.0*COALESCE(mto.traded, 0) / NULLIF(mto.mate_deaths, 0) AS value FROM player_stats ps LEFT JOIN match_trade_opps mto ON mto.match_id = ps.match_id AND mto.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}',
 'percent',
 'Formula: sum(match_trade_opps.traded) / sum(match_trade_opps.mate_deaths) — the player''s deaths avenged by a teammate ÷ the player''s deaths with at least one teammate alive, addressed per player. NULL with no such deaths. No favorable direction.',
 'builtin', CURRENT_TIMESTAMP),
-- profile-scope dogfooding set (D2/D3/D5/D6/D9/D10/D11/D12): inert
-- until their surface converts — nothing reads a profile-scope seed yet.
('career_adr', 'ADR', 'ADR', '{{CAREER_HEAD}}{{RATIO_STORED:match_total_damage:match_rounds}} AS value {{EXISTS_STORED:match_total_damage}}', 'float1', 'Formula: sum(total_damage) / sum(rounds recorded) — enemy damage per round pooled over the player''s career, addressed per player — pooled, never a mean of per-match ADRs.', 'builtin', CURRENT_TIMESTAMP),
('career_adr_sigma', 'ADR σ', 'ADR σ',
 '{{CAREER_HEAD}}(SELECT CASE WHEN COUNT(value) >= 2 THEN SQRT(MAX(AVG(value * value) - AVG(value) * AVG(value), 0)) END FROM metric(''match_adr'')) AS value',
 'float1',
 'Formula: stddev(adr) — the population standard deviation (σ) of the player''s per-match ADR over their career, over the matches with an ADR value; NULL with fewer than two, addressed per player.',
 'builtin', CURRENT_TIMESTAMP),
('career_adr_spread_share', 'ADR spread', 'ADR spread',
 '{{CAREER_HEAD}}(SELECT CASE WHEN COUNT(value) >= 2 AND AVG(value) <> 0 THEN SQRT(MAX(AVG(value * value) - AVG(value) * AVG(value), 0)) / ABS(AVG(value)) END FROM metric(''match_adr'')) AS value',
 'percent',
 'Formula: stddev(adr) / |avg(adr)| — the ADR spread as a share of the career mean, over matches with an ADR value. NULL when the mean is 0 or fewer than two, addressed per player.',
 'builtin', CURRENT_TIMESTAMP),
('career_avg_enemies_flashed', 'Avg enemies flashed', 'Flash',
 '{{CAREER_HEAD}}(SELECT CASE WHEN COUNT(*) = COUNT(value) THEN AVG(value) END FROM metric(''match_enemies_flashed'')) AS value',
 'float1',
 'Formula: avg(enemies_flashed) — the player''s mean enemies-flashed count per match over their career, addressed per player.',
 'builtin', CURRENT_TIMESTAMP),
('career_avg_util_damage', 'Avg util damage', 'Util',
 '{{CAREER_HEAD}}(SELECT CASE WHEN COUNT(*) = COUNT(value) THEN AVG(value) END FROM metric(''match_utility_weapon_damage'')) AS value',
 'float1',
 'Formula: avg(utility_damage) — the player''s mean utility damage per match over their career, addressed per player.',
 'builtin', CURRENT_TIMESTAMP),
('career_clutch_win_rate', 'Clutch win %', 'CW%', '{{CAREER_HEAD}}{{RATIO_STORED:match_clutch_wins:match_clutches}} AS value {{EXISTS_STORED:match_clutches}}', 'percent', 'Formula: sum(clutches won) / sum(clutches) — the share of the player''s career clutches won (shown as a percent), addressed per player — the profile''s win share.', 'builtin', CURRENT_TIMESTAMP),
('career_hs_pct', 'HS%', 'HS%',
 '{{CAREER_HEAD}}{{RATIO_STORED:match_headshots:match_kills}} AS value',
 'percent',
 'Formula: sum(headshots) / sum(kills) — headshots as a share of the player''s career kills, addressed per player — pooled career totals, a percent.',
 'builtin', CURRENT_TIMESTAMP),
('career_kast', 'KAST%', 'KAST%', '{{CAREER_HEAD}}{{RATIO_STORED:match_kast_flags:match_rounds}} AS value {{EXISTS_STORED:match_rounds}}', 'percent', 'Formula: sum(kast flags) / sum(rounds recorded) — the mean KAST flag over every stored round of the player''s career, addressed per player — a percent.', 'builtin', CURRENT_TIMESTAMP),
('career_kd', 'K/D', 'K/D',
 '{{CAREER_HEAD}}{{RATIO_STORED_FLOOR:match_kills:match_deaths}} AS value',
 'float2',
 'Formula: sum(kills) / max(sum(deaths), 1) — kills per death pooled over the player''s career, addressed per player; the denominator is floored at one.',
 'builtin', CURRENT_TIMESTAMP),
('career_trade_rate', 'Trade %', 'Trade%', '{{CAREER_HEAD}}{{RATIO_STORED:match_trade_kills:match_trade_opps}} AS value {{EXISTS_STORED:match_trade_kills}}', 'percent', 'Formula: sum(trade_kills) / sum(trade opportunities) — trade kills ÷ trade opportunities over the career, addressed per player — a ratio; may top 100%.', 'builtin', CURRENT_TIMESTAMP),
('career_trade_opps', 'Trade opportunities', '', '{{CAREER_HEAD}}{{SUM_STORED:match_trade_opps}} AS value {{EXISTS_STORED:match_trade_opps}}', 'int', 'Formula: sum(match_trade_opps.opps) — career trade opportunities, addressed per player.', 'builtin', CURRENT_TIMESTAMP),
('career_trade_kills', 'Trade kills', '', '{{CAREER_HEAD}}{{SUM_STORED:match_trade_kills}} AS value {{EXISTS_STORED:match_trade_kills}}', 'int', 'Formula: sum(trade_kills) — career kills that avenged a teammate inside the trade window, addressed per player.', 'builtin', CURRENT_TIMESTAMP),
('career_trade_attempt_rate', 'Trade attempt %', '', '{{CAREER_HEAD}}{{RATIO_STORED:match_trade_attempts:match_trade_opps}} AS value {{EXISTS_STORED:match_trade_attempts}}', 'percent', 'Formula: sum(match_trade_opps.attempts) / sum(match_trade_opps.opps) — career trade attempts over trade opportunities, addressed per player.', 'builtin', CURRENT_TIMESTAMP),
('career_traded_deaths', 'Traded deaths', '', '{{CAREER_HEAD}}{{SUM_STORED:match_traded_deaths}} AS value {{EXISTS_STORED:match_traded_deaths}}', 'int', 'Formula: sum(match_trade_opps.traded) — career deaths avenged by a teammate inside the trade window, addressed per player.', 'builtin', CURRENT_TIMESTAMP),
('career_trade_rate_deaths', 'Traded-death %', '', '{{CAREER_HEAD}}{{RATIO_STORED:match_traded_deaths:match_trade_mate_deaths}} AS value {{EXISTS_STORED:match_traded_deaths}}', 'percent', 'Formula: sum(traded deaths) / sum(match_trade_mate_deaths) — career deaths avenged by a teammate over career deaths with at least one teammate alive, addressed per player. NULL with no such deaths. No favorable direction.', 'builtin', CURRENT_TIMESTAMP),
-- ---- inferred set, match scope (27 rows): per-match restatements of
-- the stored player, round, duel, clutch, grenade and drop facts — one
-- metric, one number; every row LIST they count stays source data.
('match_assists', 'Assists', 'A',
 'SELECT ps.steam_id AS subject_key, '''' AS dim, COALESCE(f.assists, 0) AS value FROM player_stats ps LEFT JOIN (WITH {{KILLS_CTE}}, {{KILLS_AK}} SELECT match_id, assister AS steam_id, COUNT(*) AS assists FROM ak WHERE assisted_flash = 0 GROUP BY match_id, assister) {{PLAYER_FOLD_JOIN}} WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}',
 'int',
 'Formula: sum(assists) — cross-team assists this player earned (not flash assists), addressed per player — the scoreboard''s A column.',
 'builtin', CURRENT_TIMESTAMP),
('match_flash_assists', 'Flash assists', '', 'WITH {{FLASH_PAIR_CTE}}, kk AS (SELECT e.round AS round, e.tick AS tick, e.attacker AS attacker, e.victim AS victim, sa.side AS a_side FROM events AS e {{SIDE_JOIN:sa:e:attacker}} {{SIDE_JOIN:sv:e:victim}} WHERE e.match_id = :match_id AND {{LIVE_EVENT:e:kill}} AND e.attacker <> '''' AND e.victim <> '''' AND e.attacker <> e.victim AND NOT (COALESCE(sa.side, '''') <> '''' AND sa.side = sv.side)), fa AS (SELECT steam_id, COUNT(*) AS n FROM (SELECT DISTINCT fb.thrower AS steam_id, kk.tick AS tick, kk.victim AS victim FROM fb JOIN kk ON kk.round = fb.round AND kk.victim = fb.victim AND kk.attacker <> fb.thrower AND kk.a_side = fb.t_side AND kk.tick >= fb.btick AND kk.tick <= fb.dend WHERE COALESCE(fb.t_side, '''') <> '''' AND NOT (COALESCE(fb.a_side, '''') <> '''' AND fb.a_side = fb.v_side) AND fb.victim <> '''' AND fb.victim <> fb.thrower) GROUP BY steam_id) SELECT ps.steam_id AS subject_key, '''' AS dim, COALESCE(fa.n, 0) AS value FROM player_stats ps LEFT JOIN fa ON fa.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}', 'int', 'Formula: count of kills by a teammate of the player of an enemy the player''s flash blinded, the kill within 5 s of detonation and after the blind — credited to the flasher, each kill once per flasher. Not the game''s assisted-flash flag. addressed per player.', 'builtin', CURRENT_TIMESTAMP),
('match_enemies_flashed', 'Enemies flashed', '',
 'SELECT ps.steam_id AS subject_key, '''' AS dim, COALESCE(f.enemies_flashed, 0) AS value FROM player_stats ps LEFT JOIN (WITH {{BLIND_CTE}},
fold AS (
    SELECT match_id, attacker AS steam_id, ''enemies_flashed'' AS f, COUNT(*) AS n FROM bl WHERE attacker <> '''' AND attacker <> victim AND NOT (COALESCE(a_side, '''') <> '''' AND a_side = v_side) GROUP BY match_id, attacker
  )
  SELECT match_id, steam_id, SUM(CASE WHEN f = ''enemies_flashed'' THEN n END) AS enemies_flashed FROM fold GROUP BY match_id, steam_id) f ON f.match_id = ps.match_id AND f.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}',
 'int',
 'Formula: sum(enemies_flashed) — enemies blinded by this player''s flashes (each counted once), addressed per player — the Enemies flashed count in the expanded player row.',
 'builtin', CURRENT_TIMESTAMP),
('match_entry_kills', 'Opening kills', 'Open K',
 'SELECT ps.steam_id AS subject_key, '''' AS dim, ps.entry_kills AS value FROM player_stats ps WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}',
 'int',
 'Formula: sum(entry_kills) — round-opening first-blood kills, addressed per player — the scoreboard''s Open K column (same recording as opening kills).',
 'builtin', CURRENT_TIMESTAMP),
('match_entry_deaths', 'Opening deaths', 'Open D',
 'SELECT ps.steam_id AS subject_key, '''' AS dim, ps.entry_deaths AS value FROM player_stats ps WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}',
 'int',
 'Formula: sum(entry_deaths) — round-opening first-blood victims, addressed per player — the scoreboard''s Open D column, beside Open K.',
 'builtin', CURRENT_TIMESTAMP),
('match_entry_plus_minus', 'Opening plus-minus', 'Open +/-',
 'SELECT ps.steam_id AS subject_key, '''' AS dim, ps.entry_kills - ps.entry_deaths AS value FROM player_stats ps WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}',
 'int',
 'Formula: sum(entry_kills) minus sum(entry_deaths) — opening kills minus opening deaths, addressed per player (no partition) — the scoreboard''s Open +/- column, beside Open D.',
 'builtin', CURRENT_TIMESTAMP),
('match_best_streak', 'Best streak', 'Streak',
 'SELECT player_stats.steam_id AS subject_key, '''' AS dim, player_stats.best_streak AS value FROM player_stats WHERE player_stats.match_id = :match_id AND {{HUMAN:player_stats.steam_id}}',
 'int',
 'Formula: max(best_streak) — the longest kill streak the player reached, addressed per player — the scoreboard''s Streak column.',
 'builtin', CURRENT_TIMESTAMP),
('match_two_k', '2K', '2K',
 'SELECT ps.steam_id AS subject_key, '''' AS dim, COALESCE(f.two_k, 0) AS value FROM player_stats ps LEFT JOIN (WITH {{KILLS_CTE}},
{{KILLS_EK}},
{{KILLS_EKR}},
fold AS (
    SELECT match_id, attacker AS steam_id, ''two_k'' AS f, SUM(CASE WHEN c = 2 THEN 1 ELSE 0 END) AS n FROM ekr GROUP BY match_id, attacker
  )
  SELECT match_id, steam_id, SUM(CASE WHEN f = ''two_k'' THEN n END) AS two_k FROM fold GROUP BY match_id, steam_id) f ON f.match_id = ps.match_id AND f.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}',
 'int',
 'Formula: sum(two_k) — rounds with exactly 2 kills (one tier each), addressed per player — the scoreboard''s 2K column.',
 'builtin', CURRENT_TIMESTAMP),
('match_three_k', '3K', '3K',
 'SELECT ps.steam_id AS subject_key, '''' AS dim, COALESCE(f.three_k, 0) AS value FROM player_stats ps LEFT JOIN (WITH {{KILLS_CTE}},
{{KILLS_EK}},
{{KILLS_EKR}},
fold AS (
    SELECT match_id, attacker AS steam_id, ''three_k'' AS f, SUM(CASE WHEN c = 3 THEN 1 ELSE 0 END) AS n FROM ekr GROUP BY match_id, attacker
  )
  SELECT match_id, steam_id, SUM(CASE WHEN f = ''three_k'' THEN n END) AS three_k FROM fold GROUP BY match_id, steam_id) f ON f.match_id = ps.match_id AND f.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}',
 'int',
 'Formula: sum(three_k) — rounds with exactly 3 kills (one tier each), addressed per player — the scoreboard''s 3K column.',
 'builtin', CURRENT_TIMESTAMP),
('match_four_k', '4K', '4K',
 'SELECT ps.steam_id AS subject_key, '''' AS dim, COALESCE(f.four_k, 0) AS value FROM player_stats ps LEFT JOIN (WITH {{KILLS_CTE}},
{{KILLS_EK}},
{{KILLS_EKR}},
fold AS (
    SELECT match_id, attacker AS steam_id, ''four_k'' AS f, SUM(CASE WHEN c = 4 THEN 1 ELSE 0 END) AS n FROM ekr GROUP BY match_id, attacker
  )
  SELECT match_id, steam_id, SUM(CASE WHEN f = ''four_k'' THEN n END) AS four_k FROM fold GROUP BY match_id, steam_id) f ON f.match_id = ps.match_id AND f.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}',
 'int',
 'Formula: sum(four_k) — rounds with exactly 4 kills (one tier each), addressed per player — the scoreboard''s 4K column.',
 'builtin', CURRENT_TIMESTAMP),
('match_five_k', '5K', '5K',
 'SELECT ps.steam_id AS subject_key, '''' AS dim, COALESCE(f.five_k, 0) AS value FROM player_stats ps LEFT JOIN (WITH {{KILLS_CTE}},
{{KILLS_EK}},
{{KILLS_EKR}},
fold AS (
    SELECT match_id, attacker AS steam_id, ''five_k'' AS f, SUM(CASE WHEN c >= 5 THEN 1 ELSE 0 END) AS n FROM ekr GROUP BY match_id, attacker
  )
  SELECT match_id, steam_id, SUM(CASE WHEN f = ''five_k'' THEN n END) AS five_k FROM fold GROUP BY match_id, steam_id) f ON f.match_id = ps.match_id AND f.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}',
 'int',
 'Formula: sum(five_k) — rounds with exactly 5 kills (a five-kill round counts only here), addressed per player — the scoreboard''s 5K column.',
 'builtin', CURRENT_TIMESTAMP),
('match_rounds_with_assist', 'Assist rounds', '',
 'SELECT prs.steam_id AS subject_key, '''' AS dim, SUM(CASE WHEN COALESCE(f.assists, 0) > 0 THEN 1 ELSE 0 END) AS value FROM player_round_stats prs LEFT JOIN (WITH {{KILLS_CTE}}, {{KILLS_AK}} SELECT match_id, round, assister AS steam_id, COUNT(*) AS assists FROM ak WHERE assisted_flash = 0 GROUP BY match_id, round, assister) {{PLAYER_ROUND_FOLD_JOIN}} WHERE prs.match_id = :match_id AND {{HUMAN:prs.steam_id}} GROUP BY prs.steam_id',
 'int',
 'Formula: count(player_round_stats rows WHERE assists > 0) — the player''s rounds with ≥1 assist: the KAST A component as a count of rounds, addressed per player.',
 'builtin', CURRENT_TIMESTAMP),
('match_trade_kills', 'Trade kills', 'Trade',
 'SELECT ps.steam_id AS subject_key, '''' AS dim, ps.trade_kills AS value FROM player_stats ps WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}',
 'int',
 'Formula: sum(trade_kills) — kills of the killer of a teammate''s death inside the trade window by a player who was a trade opportunity for that death, addressed per player — the Trade column and Trade success rate''s numerator.',
 'builtin', CURRENT_TIMESTAMP),
('match_clutches', 'Clutches', '',
 '{{CLUTCH_CTE}} SELECT c.steam_id AS subject_key, '''' AS dim, COUNT(*) AS value FROM clutch c WHERE {{HUMAN:c.steam_id:c.steam_id}} GROUP BY c.steam_id',
 'int',
 'Formula: count(clutches) — the 1vN attempts recorded for this player in the match, addressed per player — the count; the clutch list stays a match detail.',
 'builtin', CURRENT_TIMESTAMP),
('match_clutch_avg_size', 'Avg clutch size', '',
 '{{CLUTCH_CTE}} SELECT c.steam_id AS subject_key, '''' AS dim, AVG(c.size) AS value FROM clutch c WHERE {{HUMAN:c.steam_id:c.steam_id}} GROUP BY c.steam_id',
 'float1',
 'Formula: avg(clutches.size) — the mean size (the N of the 1vN) of the player''s clutches, addressed per player.',
 'builtin', CURRENT_TIMESTAMP),
('match_clutch_avg_hp', 'Avg clutch HP', '',
 '{{CLUTCH_CTE}} SELECT c.steam_id AS subject_key, '''' AS dim, AVG(c.hp_left) AS value FROM clutch c WHERE {{HUMAN:c.steam_id:c.steam_id}} GROUP BY c.steam_id',
 'float1',
 'Formula: avg(clutches.hp_left) — the mean hit points the player ended their clutches with (0 = died alone), addressed per player.',
 'builtin', CURRENT_TIMESTAMP),
('match_clutch_avg_equip', 'Avg clutch equip', '',
 '{{CLUTCH_CTE}} SELECT c.steam_id AS subject_key, '''' AS dim, AVG(c.equip) AS value FROM clutch c WHERE {{HUMAN:c.steam_id:c.steam_id}} GROUP BY c.steam_id',
 'currency',
 'Formula: avg(clutches.equip) — the mean equipment value the player held in their clutches, in whole dollars, addressed per player.',
 'builtin', CURRENT_TIMESTAMP),
-- Clutch size, HP and equip totals per match: the numerators of the career clutch averages (the
-- career mean is sum over matches / sum of clutches, a weighted mean, never a mean of match means).
('match_clutch_size_sum', 'Clutch size total', '',
 '{{CLUTCH_CTE}} SELECT c.steam_id AS subject_key, '''' AS dim, SUM(c.size) AS value FROM clutch c WHERE {{HUMAN:c.steam_id:c.steam_id}} GROUP BY c.steam_id',
 'int',
 'Formula: sum(clutches.size) — the sizes of this player''s clutches in this match added together, addressed per player — the numerator of the career Avg clutch size.',
 'builtin', CURRENT_TIMESTAMP),
('match_clutch_hp_sum', 'Clutch HP total', '',
 '{{CLUTCH_CTE}} SELECT c.steam_id AS subject_key, '''' AS dim, SUM(c.hp_left) AS value FROM clutch c WHERE {{HUMAN:c.steam_id:c.steam_id}} GROUP BY c.steam_id',
 'int',
 'Formula: sum(clutches.hp_left) — the hit points this player ended their clutches in this match with, added together, addressed per player — the numerator of the career Avg clutch HP.',
 'builtin', CURRENT_TIMESTAMP),
('match_clutch_equip_sum', 'Clutch equip total', '',
 '{{CLUTCH_CTE}} SELECT c.steam_id AS subject_key, '''' AS dim, SUM(c.equip) AS value FROM clutch c WHERE {{HUMAN:c.steam_id:c.steam_id}} GROUP BY c.steam_id',
 'int',
 'Formula: sum(clutches.equip) — the equipment value this player held in their clutches in this match, in whole dollars, added together, addressed per player — the numerator of the career Avg clutch equip.',
 'builtin', CURRENT_TIMESTAMP),
('match_util_nades', 'Nades thrown', '',
 'SELECT grp AS subject_key, '''' AS dim, v AS value FROM (SELECT match_id AS mid, thrower AS grp, COUNT(*) AS v FROM utility_events WHERE utility_events.match_id = :match_id AND ({{HUMAN:thrower:utility_events.thrower}}) GROUP BY mid, grp ORDER BY mid, grp) WHERE mid = :match_id',
 'int',
 'Formula: count(utility_events) — grenade detonations credited to this player''s throws (one per detonation), addressed per player — the per-throw list stays a replay detail.',
 'builtin', CURRENT_TIMESTAMP),
('match_util_dmg', 'Util damage (paired)', '',
 'SELECT grp AS subject_key, '''' AS dim, v AS value FROM (SELECT match_id AS mid, thrower AS grp, SUM(damage) AS v FROM utility_events WHERE utility_events.match_id = :match_id AND ({{HUMAN:thrower:utility_events.thrower}}) GROUP BY mid, grp ORDER BY mid, grp) WHERE mid = :match_id',
 'int',
 'Formula: sum(utility_events.damage) — damage this player''s grenades dealt inside their burn window, addressed per player — hits outside a grenade''s window don''t count.',
 'builtin', CURRENT_TIMESTAMP),
('match_util_flash_ms', 'Blind time (ms)', '',
 'SELECT grp AS subject_key, '''' AS dim, v AS value FROM (SELECT match_id AS mid, thrower AS grp, SUM(flash_ms) AS v FROM utility_events WHERE utility_events.match_id = :match_id AND ({{HUMAN:thrower:utility_events.thrower}}) GROUP BY mid, grp ORDER BY mid, grp) WHERE mid = :match_id',
 'int',
 'Formula: sum(utility_events.flash_ms) — the total blind time this player''s flashes applied, addressed per player — whole milliseconds (no time format yet).',
 'builtin', CURRENT_TIMESTAMP),
('match_weapon_drops', 'Weapon drops', '',
 'SELECT grp AS subject_key, '''' AS dim, v AS value FROM (SELECT match_id AS mid, attacker AS grp, SUM(CASE WHEN (kind = ''weapon_drop'') THEN 1 ELSE 0 END) AS v FROM events WHERE events.match_id = :match_id AND ({{HUMAN:attacker:events.attacker}}) GROUP BY mid, grp ORDER BY mid, grp) WHERE mid = :match_id',
 'int',
 'Formula: count(events rows WHERE kind = ''weapon_drop'') — weapon drops recorded at this player''s deaths, addressed per player — the per-drop list stays a replay detail.',
 'builtin', CURRENT_TIMESTAMP),
-- ---- inferred set, profile scope (1 row).
('career_clutches', 'Clutches', '', '{{CAREER_HEAD}}{{SUM_STORED:match_clutches}} AS value {{EXISTS_STORED:match_clutches}}', 'int', 'Formula: sum(clutches) — the player''s career 1vN clutch count, addressed per player — the profile''s Clutches number; the list stays a match detail.', 'builtin', CURRENT_TIMESTAMP),
-- Career clutch averages (profile scope): pooled over every clutch of the career, weighted by clutch
-- count. NULL with no clutches.
('career_clutch_avg_size', 'Avg clutch size', '', '{{CAREER_HEAD}}{{RATIO_STORED:match_clutch_size_sum:match_clutches}} AS value {{EXISTS_STORED:match_clutches}}', 'float1', 'Formula: sum(clutches.size) / sum(clutches) — the mean size of the player''s career clutches, pooled over every clutch (weighted by clutch count, not a mean of per-match means), addressed per player. NULL with no clutches.', 'builtin', CURRENT_TIMESTAMP),
('career_clutch_avg_hp', 'Avg clutch HP', '', '{{CAREER_HEAD}}{{RATIO_STORED:match_clutch_hp_sum:match_clutches}} AS value {{EXISTS_STORED:match_clutches}}', 'float1', 'Formula: sum(clutches.hp_left) / sum(clutches) — the mean hit points the player ended their career clutches with (0 = died alone), pooled over every clutch, addressed per player. NULL with no clutches.', 'builtin', CURRENT_TIMESTAMP),
('career_clutch_avg_equip', 'Avg clutch equip', '', '{{CAREER_HEAD}}{{RATIO_STORED:match_clutch_equip_sum:match_clutches}} AS value {{EXISTS_STORED:match_clutches}}', 'currency', 'Formula: sum(clutches.equip) / sum(clutches) — the mean equipment value the player held in their career clutches, in whole dollars, pooled over every clutch, addressed per player. NULL with no clutches.', 'builtin', CURRENT_TIMESTAMP),
-- ---- inferred set, T2 (10 rows): counts over the stored analysis-rule
-- outputs — a round label and a per-side buy class are round-grain
-- text, so a metric counts them per player and never renders them.
-- ---- addendum: the victim-side duel count (1 row) — the kill_tags
-- table read through its curated victim-side source (whitelist.go
-- kill_tags_victim).
('match_untraded_deaths', 'Untraded deaths', '',
 'SELECT grp AS subject_key, '''' AS dim, v AS value FROM (SELECT match_id AS mid, b_steam AS grp, SUM(CASE WHEN (kind = ''untraded'') THEN 1 ELSE 0 END) AS v FROM kill_tags AS kill_tags_victim WHERE kill_tags_victim.match_id = :match_id AND ({{HUMAN:b_steam:kill_tags_victim.b_steam}}) GROUP BY mid, grp ORDER BY mid, grp) WHERE mid = :match_id',
 'int',
 'Formula: count(kill_tags rows WHERE kind = ''untraded'') — deaths of this player nobody answered inside the window, addressed per player — the Combat tab''s Untraded deaths column.',
 'builtin', CURRENT_TIMESTAMP),
-- ---- addendum: the opening-duel trio (3 rows, profile scope) — the
-- additive sum(a + b) chain is what the duel total needs.
('career_opening_rate', 'Opening kill tags', '', '{{CAREER_HEAD}}1.0 * {{SUM_STORED:match_entry_kills}} / NULLIF({{SUM_STORED:match_entry_kills}} + {{SUM_STORED:match_entry_deaths}}, 0) AS value {{EXISTS_STORED:match_entry_kills}}', 'percent', 'Formula: sum(entry_kills) / sum(entry_kills + entry_deaths) — career opening kill tags won, shown as a percent, addressed per player (the Opening kill tags card).', 'builtin', CURRENT_TIMESTAMP),
('career_openings', 'Openings', '', '{{CAREER_HEAD}}{{SUM_STORED:match_entry_kills}} + {{SUM_STORED:match_entry_deaths}} AS value {{EXISTS_STORED:match_entry_kills}}', 'int', 'Formula: sum(entry_kills + entry_deaths) — the player''s career opening kill tags: the opening kill plus the first-blood deaths it produced, addressed per player.', 'builtin', CURRENT_TIMESTAMP),
('career_opener_wins', 'Opener wins', '', '{{CAREER_HEAD}}{{SUM_STORED:match_entry_kills}} AS value {{EXISTS_STORED:match_entry_kills}}', 'int', 'Formula: sum(entry_kills) — opening kills across the player''s career, addressed per player — the wins half of the Opening kill tags percentage.', 'builtin', CURRENT_TIMESTAMP),
('career_opening_attempt_pct', 'Opening attempts %', '', '{{CAREER_HEAD}}{{RATIO_STORED:match_opening_attempts:match_rounds}} AS value {{EXISTS_STORED:match_rounds}}', 'percent', 'Formula: sum(opening attempts) / sum(rounds recorded) — career opening engagements as a percent of rounds recorded, addressed per player.', 'builtin', CURRENT_TIMESTAMP),
('career_opening_death_rate', 'Opening deaths per round', '', '{{CAREER_HEAD}}{{RATIO_STORED:match_opening_deaths:match_rounds}} AS value {{EXISTS_STORED:match_rounds}}', 'percent', 'Formula: sum(opening deaths) / sum(rounds recorded) — career opening deaths per round, addressed per player — a percent.', 'builtin', CURRENT_TIMESTAMP),
('career_traded_opening_death_rate', 'Traded opening death %', '', '{{CAREER_HEAD}}{{RATIO_STORED:match_traded_opening_deaths:match_opening_deaths}} AS value {{EXISTS_STORED:match_opening_deaths}}', 'percent', 'Formula: sum(traded opening deaths) / sum(opening deaths) — career opening deaths answered inside the trade window, addressed per player — a percent, NULL with no opening deaths.', 'builtin', CURRENT_TIMESTAMP),
-- ---- addendum: the M3 combat-damage conversions (2 rows, match
-- scope, 2026-11-17 — plan §7 M3 / §8): Damage-no-kill and Kill
-- conversion % left the retired store.GetCombatStats SQL for the
-- EXISTS construct (plan §6.2/D7 — same-tick, same-attacker, same-
-- victim kill detection spelled in the expression). Scale:
-- kill_conversion is a percent in the engine's
-- 0..1 convention (the retired read-DTO carried 0..100); the
-- equivalence test pins value × 100 == the retired number.
-- Enemy gate (owner ruling 2026-11-17): both rows filter
-- same_side = 0, the ingest stamp's permissive enemy rule (both
-- sides known and equal → same-side, else enemy) — the same
-- predicate as player_stats.total_damage. Same-side damage leaves
-- BOTH halves of kill_conversion (numerator and denominator); an
-- unknown side stamps 0 and still counts, in parity.
('match_dmg_no_kill', 'Damage no kill', '',
 'SELECT grp AS subject_key, '''' AS dim, v AS value FROM (SELECT events.match_id AS mid, events.attacker AS grp, SUM(CASE WHEN ((events.kind = ''damage'' AND events.post_match = 0) AND (NOT EXISTS (SELECT 1 FROM events AS x0 WHERE x0.match_id = events.match_id AND x0.kind = ''kill'' AND x0.post_match = 0 AND x0.tick = events.tick AND x0.attacker = events.attacker AND x0.victim = events.victim)) AND (NOT (COALESCE(pa.side, '''') <> '''' AND COALESCE(pa.side, '''') = COALESCE(pv.side, '''')))) THEN events.dmg END) AS v FROM events LEFT JOIN round_player_sides AS pa ON pa.match_id = events.match_id AND pa.round = events.round AND pa.steam_id = events.attacker LEFT JOIN round_player_sides AS pv ON pv.match_id = events.match_id AND pv.round = events.round AND pv.steam_id = events.victim WHERE events.match_id = :match_id AND ({{HUMAN:events.attacker:events.attacker}}) GROUP BY mid, grp ORDER BY mid, grp) WHERE mid = :match_id',
 'int',
 'Formula: sum(events.dmg over enemy damage events WHERE no same-tick, same-actor kill exists) — damage that did not convert into a kill, addressed per player.',
 'builtin', CURRENT_TIMESTAMP),
('match_kill_conversion', 'Kill conversion %', '',
 'SELECT grp AS subject_key, '''' AS dim, v AS value FROM (SELECT events.match_id AS mid, events.attacker AS grp, 1.0*(SUM(CASE WHEN ((events.kind = ''damage'' AND events.post_match = 0) AND EXISTS (SELECT 1 FROM events AS x0 WHERE x0.match_id = events.match_id AND x0.kind = ''kill'' AND x0.post_match = 0 AND x0.tick = events.tick AND x0.attacker = events.attacker AND x0.victim = events.victim) AND (NOT (COALESCE(pa.side, '''') <> '''' AND COALESCE(pa.side, '''') = COALESCE(pv.side, '''')))) THEN events.dmg END)) / NULLIF((SUM(CASE WHEN ((events.kind = ''damage'' AND events.post_match = 0) AND (NOT (COALESCE(pa.side, '''') <> '''' AND COALESCE(pa.side, '''') = COALESCE(pv.side, '''')))) THEN events.dmg END)), 0) AS v FROM events LEFT JOIN round_player_sides AS pa ON pa.match_id = events.match_id AND pa.round = events.round AND pa.steam_id = events.attacker LEFT JOIN round_player_sides AS pv ON pv.match_id = events.match_id AND pv.round = events.round AND pv.steam_id = events.victim WHERE events.match_id = :match_id AND ({{HUMAN:events.attacker:events.attacker}}) GROUP BY mid, grp ORDER BY mid, grp) WHERE mid = :match_id',
 'percent',
 'Formula: sum(events.dmg with a same-tick, same-actor kill) / sum(events.dmg), both over enemy damage — the share of this player''s damage that converts into kills, addressed per player — a percent.',
 'builtin', CURRENT_TIMESTAMP),
-- ---- addendum: the Option A count addendum (22 rows — owner Option
-- A extension, 2026-11-17: the metrics system IS the gameplay-
-- statistics layer, so every raw gameplay-stat column that is sum-
-- expressible converts to a count seed; exclusions are the stated
-- (a)–(e) kinds — identity columns, JSON blobs, existing canonical
-- seeds, plan-owned wins, derived formulas). 16 match rows over the
-- raw player_stats columns (the scoreboard's K/D/MVPs/DMG/Util
-- columns among them) + 6 profile rows: the career twins of the
-- scoreboard five and the career match count. score stays UNSEEDED
-- (game-internal composite — its sum has no honest reading); the
-- opening_kills/opening_deaths twins were retired WITH their columns
-- (2026-11-18) — extract incremented them in the same first-blood
-- branch as entry_kills/entry_deaths, so the entry seeds are
-- canonical. All int, no denominator: the rounds
-- denominator machinery owns ADR/Entry%, never a raw count.
('match_kills', 'Kills', 'K',
 'SELECT ps.steam_id AS subject_key, '''' AS dim, COALESCE(f.kills, 0) AS value FROM player_stats ps LEFT JOIN (WITH {{KILLS_CTE}}, {{KILLS_EK}} SELECT match_id, attacker AS steam_id, COUNT(*) AS kills FROM ek GROUP BY match_id, attacker) {{PLAYER_FOLD_JOIN}} WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}',
 'int',
 'Formula: sum(kills) — kills this player earned, addressed per player — the scoreboard''s K column.',
 'builtin', CURRENT_TIMESTAMP),
('match_deaths', 'Deaths', 'D',
 'SELECT ps.steam_id AS subject_key, '''' AS dim, COALESCE(f.deaths, 0) AS value FROM player_stats ps LEFT JOIN (WITH {{KILLS_CTE}} SELECT match_id, victim AS steam_id, COUNT(*) AS deaths FROM k WHERE victim <> '''' GROUP BY match_id, victim) {{PLAYER_FOLD_JOIN}} WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}',
 'int',
 'Formula: sum(deaths) — deaths this player suffered, addressed per player — the scoreboard''s D column.',
 'builtin', CURRENT_TIMESTAMP),
('match_mvps', 'MVPs', 'MVPs',
 'SELECT player_stats.steam_id AS subject_key, '''' AS dim, player_stats.mvps AS value FROM player_stats WHERE player_stats.match_id = :match_id AND {{HUMAN:player_stats.steam_id}}',
 'int',
 'Formula: sum(mvps) — rounds this player was awarded MVP, addressed per player — the scoreboard''s MVPs column.',
 'builtin', CURRENT_TIMESTAMP),
('match_total_damage', 'Damage', 'DMG',
 'SELECT ps.steam_id AS subject_key, '''' AS dim, COALESCE(f.total_damage, 0) AS value FROM player_stats ps LEFT JOIN (WITH {{DAMAGE_CTE}},
fold AS (
    SELECT match_id, attacker AS steam_id, ''total_damage'' AS f, SUM(capped_dmg) AS n FROM edmg GROUP BY match_id, attacker
  )
  SELECT match_id, steam_id, SUM(CASE WHEN f = ''total_damage'' THEN n END) AS total_damage FROM fold GROUP BY match_id, steam_id) f ON f.match_id = ps.match_id AND f.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}',
 'int',
 'Formula: sum(total_damage) — damage this player dealt, addressed per player — the scoreboard''s DMG column (ADR divides the same total by rounds).',
 'builtin', CURRENT_TIMESTAMP),
('match_utility_weapon_damage', 'Utility damage', 'Util',
 'SELECT ps.steam_id AS subject_key, '''' AS dim, COALESCE(f.utility_damage, 0) AS value FROM player_stats ps LEFT JOIN (WITH {{DAMAGE_CTE}},
fold AS (
    SELECT match_id, attacker AS steam_id, ''utility_damage'' AS f, SUM(CASE WHEN weapon IN ({{UTILITY_WEAPONS}}) THEN capped_dmg ELSE 0 END) AS n FROM edmg GROUP BY match_id, attacker
  )
  SELECT match_id, steam_id, SUM(CASE WHEN f = ''utility_damage'' THEN n END) AS utility_damage FROM fold GROUP BY match_id, steam_id) f ON f.match_id = ps.match_id AND f.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}',
 'int',
 'Formula: sum(utility_damage) — the scoreboard''s raw Util total, addressed per player — all utility damage this player dealt (Util damage (paired) counts only in-window grenade hits).',
 'builtin', CURRENT_TIMESTAMP),
('match_headshots', 'Headshots', '',
 'SELECT ps.steam_id AS subject_key, '''' AS dim, COALESCE(f.headshots, 0) AS value FROM player_stats ps LEFT JOIN (WITH {{KILLS_CTE}}, {{KILLS_EK}} SELECT match_id, attacker AS steam_id, SUM(headshot) AS headshots FROM ek GROUP BY match_id, attacker) {{PLAYER_FOLD_JOIN}} WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}',
 'int',
 'Formula: sum(headshots) — kills that landed as headshots, addressed per player — the raw count behind HS%.',
 'builtin', CURRENT_TIMESTAMP),
('match_teamkills', 'Team kills', '',
 'SELECT ps.steam_id AS subject_key, '''' AS dim, COALESCE(f.teamkills, 0) AS value FROM player_stats ps LEFT JOIN (WITH {{KILLS_CTE}},
{{KILLS_EK}},
fold AS (
    SELECT match_id, attacker AS steam_id, ''kills'' AS f, COUNT(*) AS n FROM ek GROUP BY match_id, attacker
    UNION ALL SELECT match_id, attacker AS steam_id, ''teamkills'' AS f, COUNT(*) AS n FROM k WHERE attacker <> '''' AND attacker <> victim AND COALESCE(a_side, '''') <> '''' AND a_side = v_side GROUP BY match_id, attacker
  )
  SELECT match_id, steam_id, SUM(CASE WHEN f = ''kills'' THEN n END) AS kills, SUM(CASE WHEN f = ''teamkills'' THEN n END) AS teamkills FROM fold GROUP BY match_id, steam_id) f ON f.match_id = ps.match_id AND f.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}',
 'int',
 'Formula: sum(teamkills) — teammates this player killed, addressed per player — the raw team-kill count.',
 'builtin', CURRENT_TIMESTAMP),
('match_damage_taken', 'Damage taken', '',
 'SELECT ps.steam_id AS subject_key, '''' AS dim, COALESCE(f.damage_taken, 0) AS value FROM player_stats ps LEFT JOIN (WITH {{DAMAGE_CTE}},
fold AS (
    SELECT match_id, victim AS steam_id, ''damage_taken'' AS f, SUM(CASE WHEN json_valid(detail_json) THEN CAST(json_extract(detail_json, ''$.damageTaken'') AS INTEGER) END) AS n FROM dmg WHERE victim <> '''' GROUP BY match_id, victim
  )
  SELECT match_id, steam_id, SUM(CASE WHEN f = ''damage_taken'' THEN n END) AS damage_taken FROM fold GROUP BY match_id, steam_id) f ON f.match_id = ps.match_id AND f.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}',
 'int',
 'Formula: sum(damage_taken) — damage this player absorbed, addressed per player — the taken-damage total.',
 'builtin', CURRENT_TIMESTAMP),
('match_shots', 'Shots', '',
 'SELECT ps.steam_id AS subject_key, '''' AS dim, COALESCE(f.shots, 0) AS value FROM player_stats ps LEFT JOIN (WITH fold AS (
    SELECT match_id, attacker AS steam_id, ''shots'' AS f, COUNT(*) AS n FROM events e WHERE e.match_id = :match_id AND e.kind = ''weapon_fire'' AND e.post_match = 0 GROUP BY match_id, attacker
  )
  SELECT match_id, steam_id, SUM(CASE WHEN f = ''shots'' THEN n END) AS shots FROM fold GROUP BY match_id, steam_id) f ON f.match_id = ps.match_id AND f.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}',
 'int',
 'Formula: sum(shots) — shots this player fired, addressed per player — the raw shot count (accuracy is a derived ratio, not this row).',
 'builtin', CURRENT_TIMESTAMP),
('match_hits', 'Hits', '',
 'SELECT ps.steam_id AS subject_key, '''' AS dim, COALESCE(f.hits, 0) AS value FROM player_stats ps LEFT JOIN (WITH {{DAMAGE_CTE}},
fold AS (
    SELECT match_id, attacker AS steam_id, ''hits'' AS f, COUNT(*) AS n FROM edmg GROUP BY match_id, attacker
  )
  SELECT match_id, steam_id, SUM(CASE WHEN f = ''hits'' THEN n END) AS hits FROM fold GROUP BY match_id, steam_id) f ON f.match_id = ps.match_id AND f.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}',
 'int',
 'Formula: sum(hits) — shots that connected, addressed per player — the raw hit count.',
 'builtin', CURRENT_TIMESTAMP),
('match_rounds_played', 'Rounds played', '',
 'SELECT ps.steam_id AS subject_key, '''' AS dim, COALESCE(f.rounds_played, 0) AS value FROM player_stats ps LEFT JOIN (WITH fold AS (
    SELECT match_id, steam_id, ''rounds_played'' AS f, COUNT(*) AS n FROM round_player_sides WHERE match_id = :match_id GROUP BY match_id, steam_id
  )
  SELECT match_id, steam_id, SUM(CASE WHEN f = ''rounds_played'' THEN n END) AS rounds_played FROM fold GROUP BY match_id, steam_id) f ON f.match_id = ps.match_id AND f.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}',
 'int',
 'Formula: sum(rounds_played) — rounds this player appeared in, addressed per player — their own rounds, never the match''s (ADR divides by the match''s).',
 'builtin', CURRENT_TIMESTAMP),
('match_flashed_times', 'Times flashed', '',
 'SELECT ps.steam_id AS subject_key, '''' AS dim, COALESCE(f.flashed_times, 0) AS value FROM player_stats ps LEFT JOIN (WITH {{BLIND_CTE}},
fold AS (
    SELECT match_id, victim AS steam_id, ''flashed_times'' AS f, COUNT(*) AS n FROM bl WHERE victim <> '''' GROUP BY match_id, victim
  )
  SELECT match_id, steam_id, SUM(CASE WHEN f = ''flashed_times'' THEN n END) AS flashed_times FROM fold GROUP BY match_id, steam_id) f ON f.match_id = ps.match_id AND f.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}',
 'int',
 'Formula: sum(flashed_times) — times this player was blinded, addressed per player — the raw blind count.',
 'builtin', CURRENT_TIMESTAMP),
('match_bomb_plants', 'Bomb plants', '',
 'SELECT ps.steam_id AS subject_key, '''' AS dim, COALESCE(f.bomb_plants, 0) AS value FROM player_stats ps LEFT JOIN (WITH fold AS (
    SELECT match_id, attacker AS steam_id, ''bomb_plants'' AS f, COUNT(*) AS n FROM events e WHERE e.match_id = :match_id AND e.kind = ''bomb_plant'' AND e.post_match = 0 GROUP BY match_id, attacker
  )
  SELECT match_id, steam_id, SUM(CASE WHEN f = ''bomb_plants'' THEN n END) AS bomb_plants FROM fold GROUP BY match_id, steam_id) f ON f.match_id = ps.match_id AND f.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}',
 'int',
 'Formula: sum(bomb_plants) — bombs this player planted, addressed per player — the raw plant count.',
 'builtin', CURRENT_TIMESTAMP),
('match_bomb_defuses', 'Bomb defuses', '',
 'SELECT ps.steam_id AS subject_key, '''' AS dim, COALESCE(f.bomb_defuses, 0) AS value FROM player_stats ps LEFT JOIN (WITH fold AS (
    SELECT match_id, attacker AS steam_id, ''bomb_defuses'' AS f, COUNT(*) AS n FROM events e WHERE e.match_id = :match_id AND e.kind = ''bomb_defuse'' AND e.post_match = 0 GROUP BY match_id, attacker
  )
  SELECT match_id, steam_id, SUM(CASE WHEN f = ''bomb_defuses'' THEN n END) AS bomb_defuses FROM fold GROUP BY match_id, steam_id) f ON f.match_id = ps.match_id AND f.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}',
 'int',
 'Formula: sum(bomb_defuses) — bombs this player defused, addressed per player — the raw defuse count.',
 'builtin', CURRENT_TIMESTAMP),
('match_money_spent_total', 'Money spent', '',
 'SELECT ps.steam_id AS subject_key, '''' AS dim, COALESCE(f.money_spent_total, 0) AS value FROM player_stats ps LEFT JOIN (WITH fold AS (
    SELECT match_id, steam_id, ''money_spent_total'' AS f, SUM(spent) AS n FROM round_player_money WHERE match_id = :match_id GROUP BY match_id, steam_id
  )
  SELECT match_id, steam_id, SUM(CASE WHEN f = ''money_spent_total'' THEN n END) AS money_spent_total FROM fold GROUP BY match_id, steam_id) f ON f.match_id = ps.match_id AND f.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}',
 'int',
 'Formula: sum(money_spent_total) — money this player spent, addressed per player — whole dollars over the match.',
 'builtin', CURRENT_TIMESTAMP),
('career_kills', 'Kills', '',
 '{{CAREER_HEAD}}{{SUM_STORED:match_kills}} AS value',
 'int',
 'Formula: sum(kills) over the library — kills across the player''s career, addressed per player — the history row''s K column summed.',
 'builtin', CURRENT_TIMESTAMP),
('career_deaths', 'Deaths', '',
 '{{CAREER_HEAD}}{{SUM_STORED:match_deaths}} AS value',
 'int',
 'Formula: sum(deaths) over the library — deaths across the player''s career, addressed per player — the history row''s D column summed.',
 'builtin', CURRENT_TIMESTAMP),
('career_assists', 'Assists', '',
 '{{CAREER_HEAD}}{{SUM_STORED:match_assists}} AS value',
 'int',
 'Formula: sum(assists) over the library — cross-team assists across the player''s career, addressed per player — the history row''s A column summed.',
 'builtin', CURRENT_TIMESTAMP),
('career_total_damage', 'Damage', '',
 '{{CAREER_HEAD}}{{SUM_STORED:match_total_damage}} AS value',
 'int',
 'Formula: sum(total_damage) over the library — damage dealt across the player''s career, addressed per player — the DMG column summed (career ADR divides it).',
 'builtin', CURRENT_TIMESTAMP),
('career_matches', 'Matches played', '', '{{CAREER_HEAD}}(SELECT COUNT(*) FROM metric(''match_won'')) AS value {{EXISTS_STORED:match_won}}', 'int', 'Formula: count(matches) — matches this player appears in, addressed per player — the profile''s Matches card as a pinnable metric.', 'builtin', CURRENT_TIMESTAMP),
-- ---- addendum: the KDA conversion (w13d, 1 row, match scope) — the
-- scoreboard's KDA column left the Go calculation for the metric
-- system (adoption means migration: GetScoreboard's kda alias and the
-- Go report's KDA cell died with it). The scalar max() value form
-- (w13e) spells the floored denominator the old Go spelling used, so
-- the number the scoreboard showed is the number the metric stores —
-- a deathless subject divides by 1, never NULL.
('match_kda', 'KDA', 'KDA',
 'SELECT ps.steam_id AS subject_key, '''' AS dim, 1.0*(COALESCE(f.kills, 0) + COALESCE(f.assists, 0)) / NULLIF(MAX(COALESCE(f.deaths, 0), 1), 0) AS value FROM player_stats ps LEFT JOIN (WITH {{KILLS_CTE}}, {{KILLS_EK}}, {{KILLS_AK}} SELECT match_id, steam_id, SUM(CASE WHEN f = ''kills'' THEN n END) AS kills, SUM(CASE WHEN f = ''deaths'' THEN n END) AS deaths, SUM(CASE WHEN f = ''assists'' THEN n END) AS assists FROM (SELECT match_id, attacker AS steam_id, ''kills'' AS f, COUNT(*) AS n FROM ek GROUP BY match_id, attacker UNION ALL SELECT match_id, victim AS steam_id, ''deaths'' AS f, COUNT(*) AS n FROM k WHERE victim <> '''' GROUP BY match_id, victim UNION ALL SELECT match_id, assister AS steam_id, ''assists'' AS f, COUNT(*) AS n FROM ak WHERE assisted_flash = 0 GROUP BY match_id, assister) GROUP BY match_id, steam_id) {{PLAYER_FOLD_JOIN}} WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}',
 'float2',
 'Formula: sum(kills + assists) / max(sum(deaths), 1) — kills plus assists per death, addressed per player — a deathless subject divides by 1, like the scoreboard.',
 'builtin', CURRENT_TIMESTAMP);

-- Subject-axis addendum (metrics expansion §8 M8/M4 rows,
-- 2026-11-17): FOUR builtins whose addressing is WRITTEN explicitly —
-- the INSERT above predates the subject column's writers and keeps the
-- player default for its rows, so the non-player rows ride this second
-- statement (same INSERT OR IGNORE add-on path, keyed on the UNIQUE
-- name). Equivalence with the characterization-pinned cards:
-- lost_equip / team_force_win_rate / team_lost_equip restate the
-- Economy view's lost-equip total, per-team force rate and per-team
-- lost-equip halves (Formula titles in lib/strings/economy.js; the
-- card numbers are pinned by the economy tables DOM tests) — the seed
-- reads round_economy.equip_value, which extract.agg writes from the
-- SAME freezeEnd capture as rounds.equip_ct/equip_t the cards render
-- (internal/extract/agg.go freezeEnd); win_pct restates the profile
-- Win% card (100 * Wins / Matches over the stored won stamp —
-- profileservice.go, pinned by TestWinPctCharacterization). Every doc
-- is Formula-first and states subject + partition (AGENTS tier-2 doc
-- rule; no doc hard-codes a count).
INSERT OR IGNORE INTO metrics (name, title, short_name, expr, format, doc, origin, created_at) VALUES
('match_lost_equip', 'Lost equipment', '',
 '{{ROLLUP_MATCH_OPEN}}round_economy.match_id AS mid, round_economy.match_id AS grp, SUM(CASE WHEN (((rounds.winner != '''') AND (round_economy.side != rounds.winner)) AND (round_economy.team != '''')) THEN round_economy.equip_value END) AS v FROM round_economy LEFT JOIN rounds ON round_economy.match_id = rounds.match_id AND round_economy.round = rounds.number WHERE round_economy.match_id = :match_id {{ROLLUP_CLOSE}}',
 'currency',
 'Formula: sum(round_economy.equip_value) of the losing side over decided, team-known rounds — freeze-end money lost, addressed per match (no partition), over the joined sources — a total.',
 'builtin', CURRENT_TIMESTAMP),
('team_force_win_rate', 'Force win %', '',
 '{{ROLLUP_OPEN}}round_side_classes.match_id AS mid, round_side_classes.team AS grp, 1.0*(SUM(CASE WHEN ((round_side_classes.class = ''force'') AND (rounds.winner = round_side_classes.side)) THEN 1 ELSE 0 END)) / NULLIF((SUM(CASE WHEN (round_side_classes.class = ''force'') THEN 1 ELSE 0 END)), 0) AS v FROM round_side_classes LEFT JOIN rounds ON round_side_classes.match_id = rounds.match_id AND round_side_classes.round = rounds.number WHERE round_side_classes.match_id = :match_id AND (round_side_classes.team <> '''') {{ROLLUP_CLOSE}}',
 'percent',
 'Formula: force-buy rounds won ÷ that team''s own force-buy rounds — per-team force win rate, addressed per team (no partition), over the joined sources — a percent.',
 'builtin', CURRENT_TIMESTAMP),
('team_pistol_win_rate', 'Pistol win %', '',
 '{{ROLLUP_OPEN}}round_side_classes.match_id AS mid, round_side_classes.team AS grp, 1.0*(SUM(CASE WHEN ((round_side_classes.class = ''pistol'') AND (rounds.winner = round_side_classes.side)) THEN 1 ELSE 0 END)) / NULLIF((SUM(CASE WHEN (round_side_classes.class = ''pistol'') THEN 1 ELSE 0 END)), 0) AS v FROM round_side_classes LEFT JOIN rounds ON round_side_classes.match_id = rounds.match_id AND round_side_classes.round = rounds.number WHERE round_side_classes.match_id = :match_id AND (round_side_classes.team <> '''') {{ROLLUP_CLOSE}}',
 'percent',
 'Formula: pistol-buy rounds won ÷ that team''s own pistol-buy rounds — per-team pistol win rate, addressed per team (no partition), over the joined sources — a percent.',
 'builtin', CURRENT_TIMESTAMP),
('team_eco_win_rate', 'Eco win %', '',
 '{{ROLLUP_OPEN}}round_side_classes.match_id AS mid, round_side_classes.team AS grp, 1.0*(SUM(CASE WHEN ((round_side_classes.class = ''eco'') AND (rounds.winner = round_side_classes.side)) THEN 1 ELSE 0 END)) / NULLIF((SUM(CASE WHEN (round_side_classes.class = ''eco'') THEN 1 ELSE 0 END)), 0) AS v FROM round_side_classes LEFT JOIN rounds ON round_side_classes.match_id = rounds.match_id AND round_side_classes.round = rounds.number WHERE round_side_classes.match_id = :match_id AND (round_side_classes.team <> '''') {{ROLLUP_CLOSE}}',
 'percent',
 'Formula: eco-buy rounds won ÷ that team''s own eco-buy rounds — per-team eco win rate, addressed per team (no partition), over the joined sources — a percent.',
 'builtin', CURRENT_TIMESTAMP),
('team_full_win_rate', 'Full buy win %', '',
 '{{ROLLUP_OPEN}}round_side_classes.match_id AS mid, round_side_classes.team AS grp, 1.0*(SUM(CASE WHEN ((round_side_classes.class = ''full'') AND (rounds.winner = round_side_classes.side)) THEN 1 ELSE 0 END)) / NULLIF((SUM(CASE WHEN (round_side_classes.class = ''full'') THEN 1 ELSE 0 END)), 0) AS v FROM round_side_classes LEFT JOIN rounds ON round_side_classes.match_id = rounds.match_id AND round_side_classes.round = rounds.number WHERE round_side_classes.match_id = :match_id AND (round_side_classes.team <> '''') {{ROLLUP_CLOSE}}',
 'percent',
 'Formula: full-buy rounds won ÷ that team''s own full-buy rounds — per-team full buy win rate, addressed per team (no partition), over the joined sources — a percent.',
 'builtin', CURRENT_TIMESTAMP),
('team_buy_class_win_rate', 'Buy class win %', '',
 'WITH pc AS (SELECT rsc.team AS team, rsc.class AS cls, CASE WHEN rd.winner = rsc.side THEN 1 ELSE 0 END AS won, re.equip_value AS equip FROM round_side_classes AS rsc JOIN rounds AS rd ON rd.match_id = rsc.match_id AND rd.number = rsc.round LEFT JOIN round_economy AS re ON re.match_id = rsc.match_id AND re.round = rsc.round AND re.side = rsc.side WHERE rsc.match_id = :match_id AND rsc.side <> '''' AND rsc.class <> '''' AND rsc.team <> '''' AND rd.winner <> '''') SELECT pc.team AS subject_key, pc.cls AS dim, 1.0 * SUM(pc.won) / COUNT(*) AS value FROM pc GROUP BY pc.team, pc.cls',
 'percent',
 'Formula: rounds won ÷ rounds played in each buy class by that team, dim = class, addressed per team, over the joined sources — a percent.',
 'builtin', CURRENT_TIMESTAMP),
('team_buy_class_rounds', 'Rounds by buy class', '',
 'WITH pc AS (SELECT rsc.team AS team, rsc.class AS cls, CASE WHEN rd.winner = rsc.side THEN 1 ELSE 0 END AS won, re.equip_value AS equip FROM round_side_classes AS rsc JOIN rounds AS rd ON rd.match_id = rsc.match_id AND rd.number = rsc.round LEFT JOIN round_economy AS re ON re.match_id = rsc.match_id AND re.round = rsc.round AND re.side = rsc.side WHERE rsc.match_id = :match_id AND rsc.side <> '''' AND rsc.class <> '''' AND rsc.team <> '''' AND rd.winner <> '''') SELECT pc.team AS subject_key, pc.cls AS dim, COUNT(*) AS value FROM pc GROUP BY pc.team, pc.cls',
 'int',
 'Formula: count(rounds with a recorded winner) that team played in each buy class, dim = class, addressed per team, over the joined sources — a count.',
 'builtin', CURRENT_TIMESTAMP),
('team_buy_class_avg_equip', 'Average equipment by buy class', '',
 'WITH pc AS (SELECT rsc.team AS team, rsc.class AS cls, CASE WHEN rd.winner = rsc.side THEN 1 ELSE 0 END AS won, re.equip_value AS equip FROM round_side_classes AS rsc JOIN rounds AS rd ON rd.match_id = rsc.match_id AND rd.number = rsc.round LEFT JOIN round_economy AS re ON re.match_id = rsc.match_id AND re.round = rsc.round AND re.side = rsc.side WHERE rsc.match_id = :match_id AND rsc.side <> '''' AND rsc.class <> '''' AND rsc.team <> '''' AND rd.winner <> '''') SELECT pc.team AS subject_key, pc.cls AS dim, AVG(pc.equip) AS value FROM pc GROUP BY pc.team, pc.cls',
 'currency',
 'Formula: mean round_economy equipment of that team''s side in each buy class, dim = class, addressed per team, over the joined sources — NULL with none.',
 'builtin', CURRENT_TIMESTAMP),
('career_win_pct', 'Win %', '', '{{CAREER_HEAD}}1.0 * {{SUM_STORED:match_won}} / NULLIF((SELECT COUNT(*) FROM metric(''match_won'')), 0) AS value {{EXISTS_STORED:match_won}}', 'percent', 'Formula: sum(won) / count(matches) — match wins ÷ matches played over a career, addressed per player (no partition) — a percent; ties count as no wins.', 'builtin', CURRENT_TIMESTAMP);

-- The profile window as a metric (LAZY-METRICS-PLAN phase 4, step 2): the same
-- statement as profileLiveWindowSQL (metrics/profile_live.go), keyed by
-- :steam_id, :window, :map and :side. Its rows carry those binds as scope tags,
-- so each window is its own unit. Never swept: it computes on read.
INSERT OR IGNORE INTO metrics (name, title, short_name, expr, format, doc, origin, created_at) VALUES
('profile_window_winrate', 'Profile window matches and win rate', '',
 'WITH mine AS (SELECT ps.match_id AS match_id, ps.won AS won, ROW_NUMBER() OVER (ORDER BY (m.patch_version = 0) DESC, m.patch_version DESC, m.extracted_at DESC, m.id DESC) AS rn FROM player_stats ps JOIN matches m ON m.id = ps.match_id WHERE ps.steam_id = :steam_id AND (:map = ''all'' OR m.map = :map) AND (:side = ''all'' OR ps.side = :side)) SELECT :steam_id AS subject_key, ''matches'' AS dim, 1.0 * COUNT(*) AS value FROM mine WHERE rn <= CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END UNION ALL SELECT :steam_id, ''win_rate'', 1.0 * SUM(won) / NULLIF(COUNT(*), 0) FROM mine WHERE rn <= CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END',
 'percent', 'The selected profile window: dim matches is the player''s recent matches in the window (after map and side filters); dim win_rate is their win fraction (NULL if none). Ranking: profileLiveWindowSQL.', 'builtin', CURRENT_TIMESTAMP);

-- The profile window's match set and the profile baseline as metrics (LAZY-
-- METRICS-PLAN phase 4, steps 3 and 4). profile_window_matches is the statement
-- of profileLiveMatchesSQL: one row per match of the window, dim = match id.
-- profile_baseline_winrate is profileLiveBaselineSQL: dim matches and win_rate
-- of the baseline set for :baseline (all_other, previous, same_map; 'none'
-- selects nothing and is not read). Both are keyed by :steam_id, :window,
-- :map and :side (the baseline metric also by :baseline), and each unit is a
-- scope of its own. Never swept: they compute on read.
INSERT OR IGNORE INTO metrics (name, title, short_name, expr, format, doc, origin, created_at) VALUES
('profile_window_matches', 'Profile window match ids', '',
 'WITH mine AS (SELECT ps.match_id AS match_id, ps.won AS won, ROW_NUMBER() OVER (ORDER BY (m.patch_version = 0) DESC, m.patch_version DESC, m.extracted_at DESC, m.id DESC) AS rn FROM player_stats ps JOIN matches m ON m.id = ps.match_id WHERE ps.steam_id = :steam_id AND (:map = ''all'' OR m.map = :map) AND (:side = ''all'' OR ps.side = :side)) SELECT :steam_id AS subject_key, CAST(match_id AS TEXT) AS dim, 1.0 AS value FROM mine WHERE rn <= CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END',
 'int', 'The selected profile window''s matches: one row per match, dim is the match id (most recent in the window, after the map and side filters). Ranking: profileLiveRanked.', 'builtin', CURRENT_TIMESTAMP),
('profile_baseline_winrate', 'Profile baseline matches and win rate', '',
 'WITH mine AS (SELECT ps.match_id AS match_id, ps.won AS won, ROW_NUMBER() OVER (ORDER BY (m.patch_version = 0) DESC, m.patch_version DESC, m.extracted_at DESC, m.id DESC) AS rn FROM player_stats ps JOIN matches m ON m.id = ps.match_id WHERE ps.steam_id = :steam_id AND (:map = ''all'' OR m.map = :map) AND (:side = ''all'' OR ps.side = :side)), base AS (SELECT won FROM mine WHERE CASE :baseline WHEN ''all_other'' THEN rn > CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END WHEN ''same_map'' THEN rn > CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END WHEN ''previous'' THEN rn > CAST(:window AS INTEGER) AND rn <= 2 * CAST(:window AS INTEGER) ELSE 0 END) SELECT :steam_id AS subject_key, ''matches'' AS dim, 1.0 * COUNT(*) AS value FROM base UNION ALL SELECT :steam_id, ''win_rate'', 1.0 * SUM(won) / NULLIF(COUNT(*), 0) FROM base',
 'percent', 'Profile baseline for :baseline: dim matches is its count, dim win_rate its win fraction (NULL if none). all_other and same_map lie outside the window; previous is the equal-length window before it.', 'builtin', CURRENT_TIMESTAMP);

-- The profile's baseline delta cells as metrics (LAZY-METRICS-PLAN phase 4,
-- steps 5 and 6). Each is the statement of the live cell it names in
-- profile_live.go, unchanged, under a new name (the live cells' names are the
-- stored career_* builtins). All five live binds: :steam_id, :window, :map,
-- :side, :baseline. Never swept: they compute on read.
INSERT OR IGNORE INTO metrics (name, title, short_name, expr, format, doc, origin, created_at) VALUES
('profile_winrate_delta', 'Profile win rate delta vs baseline', '',
 'WITH mine AS ( SELECT ps.match_id AS match_id, ps.won AS won, ps.entry_kills AS entry_kills, ps.entry_deaths AS entry_deaths, ROW_NUMBER() OVER ( ORDER BY (m.patch_version = 0) DESC, m.patch_version DESC, m.extracted_at DESC, m.id DESC ) AS rn FROM player_stats ps JOIN matches m ON m.id = ps.match_id WHERE ps.steam_id = :steam_id AND (:map = ''all'' OR m.map = :map) AND (:side = ''all'' OR ps.side = :side) ), window_set AS ( SELECT won FROM mine WHERE rn <= CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END ), baseline_set AS ( SELECT won FROM mine WHERE CASE :baseline WHEN ''all_other'' THEN rn > CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END WHEN ''same_map'' THEN rn > CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END WHEN ''previous'' THEN rn > CAST(:window AS INTEGER) AND rn <= 2 * CAST(:window AS INTEGER) ELSE 0 END ) SELECT :steam_id AS subject_key, '''' AS dim, (SELECT 1.0 * SUM(won) / NULLIF(COUNT(*), 0) FROM window_set) - (SELECT 1.0 * SUM(won) / NULLIF(COUNT(*), 0) FROM baseline_set) AS value',
 'percent', 'Window win rate minus baseline win rate for :baseline (all_other, previous, same_map), over profile_window_winrate''s matches. One row; NULL when a set has no matches. Live scope: computes on read.', 'builtin', CURRENT_TIMESTAMP),
('profile_winrate_notable', 'Profile win rate notable difference', '',
 'WITH mine AS ( SELECT ps.match_id AS match_id, ps.won AS won, ps.entry_kills AS entry_kills, ps.entry_deaths AS entry_deaths, ROW_NUMBER() OVER ( ORDER BY (m.patch_version = 0) DESC, m.patch_version DESC, m.extracted_at DESC, m.id DESC ) AS rn FROM player_stats ps JOIN matches m ON m.id = ps.match_id WHERE ps.steam_id = :steam_id AND (:map = ''all'' OR m.map = :map) AND (:side = ''all'' OR ps.side = :side) ), window_set AS ( SELECT won FROM mine WHERE rn <= CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END ), baseline_set AS ( SELECT won FROM mine WHERE CASE :baseline WHEN ''all_other'' THEN rn > CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END WHEN ''same_map'' THEN rn > CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END WHEN ''previous'' THEN rn > CAST(:window AS INTEGER) AND rn <= 2 * CAST(:window AS INTEGER) ELSE 0 END ), base AS (SELECT AVG(won) AS m FROM baseline_set), base_sd AS (SELECT SQRT(AVG((b.won - base.m) * (b.won - base.m))) AS s FROM baseline_set b, base) SELECT :steam_id AS subject_key, '''' AS dim, CASE WHEN (SELECT COUNT(*) FROM window_set) > 0 AND (SELECT COUNT(*) FROM baseline_set) > 0 AND (SELECT s FROM base_sd) > 1e-9 THEN CASE WHEN ABS(1.0 * (SELECT SUM(won) FROM window_set) / (SELECT COUNT(*) FROM window_set) - (SELECT m FROM base)) >= (SELECT s FROM base_sd) - 1e-9 THEN 1.0 ELSE 0.0 END END AS value',
 'int', '1 when the window-minus-baseline win rate difference is at least one baseline sd of per-match wins, else 0; NULL when a set is empty or sd is 0. One row. Live scope: computes on read.', 'builtin', CURRENT_TIMESTAMP),
('profile_kast_delta', 'Profile KAST delta vs baseline', '',
 'WITH mine AS ( SELECT ps.match_id AS match_id, ps.won AS won, ps.entry_kills AS entry_kills, ps.entry_deaths AS entry_deaths, ROW_NUMBER() OVER ( ORDER BY (m.patch_version = 0) DESC, m.patch_version DESC, m.extracted_at DESC, m.id DESC ) AS rn FROM player_stats ps JOIN matches m ON m.id = ps.match_id WHERE ps.steam_id = :steam_id AND (:map = ''all'' OR m.map = :map) AND (:side = ''all'' OR ps.side = :side) ), window_set AS ( SELECT match_id, won, entry_kills, entry_deaths FROM mine WHERE rn <= CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END ), baseline_set AS ( SELECT match_id, won, entry_kills, entry_deaths FROM mine WHERE CASE :baseline WHEN ''all_other'' THEN rn > CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END WHEN ''same_map'' THEN rn > CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END WHEN ''previous'' THEN rn > CAST(:window AS INTEGER) AND rn <= 2 * CAST(:window AS INTEGER) ELSE 0 END ) SELECT :steam_id AS subject_key, '''' AS dim, (SELECT 1.0 * SUM(r.kast) / NULLIF(COUNT(*), 0) FROM player_round_stats r JOIN window_set w ON w.match_id = r.match_id WHERE r.steam_id = :steam_id) - (SELECT 1.0 * SUM(r.kast) / NULLIF(COUNT(*), 0) FROM player_round_stats r JOIN baseline_set b ON b.match_id = r.match_id WHERE r.steam_id = :steam_id) AS value',
 'percent', 'Window KAST rate minus baseline KAST rate for :baseline, pooled over the rounds of each set (SUM(kast) / COUNT(rounds)). One row; NULL when a set has no rounds. Live scope: computes on read.', 'builtin', CURRENT_TIMESTAMP),
('profile_opening_delta', 'Profile opening success delta vs baseline', '',
 'WITH mine AS ( SELECT ps.match_id AS match_id, ps.won AS won, ps.entry_kills AS entry_kills, ps.entry_deaths AS entry_deaths, ROW_NUMBER() OVER ( ORDER BY (m.patch_version = 0) DESC, m.patch_version DESC, m.extracted_at DESC, m.id DESC ) AS rn FROM player_stats ps JOIN matches m ON m.id = ps.match_id WHERE ps.steam_id = :steam_id AND (:map = ''all'' OR m.map = :map) AND (:side = ''all'' OR ps.side = :side) ), window_set AS ( SELECT match_id, won, entry_kills, entry_deaths FROM mine WHERE rn <= CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END ), baseline_set AS ( SELECT match_id, won, entry_kills, entry_deaths FROM mine WHERE CASE :baseline WHEN ''all_other'' THEN rn > CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END WHEN ''same_map'' THEN rn > CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END WHEN ''previous'' THEN rn > CAST(:window AS INTEGER) AND rn <= 2 * CAST(:window AS INTEGER) ELSE 0 END ) SELECT :steam_id AS subject_key, '''' AS dim, (SELECT 1.0 * SUM(entry_kills) / NULLIF(SUM(entry_kills) + SUM(entry_deaths), 0) FROM window_set) - (SELECT 1.0 * SUM(entry_kills) / NULLIF(SUM(entry_kills) + SUM(entry_deaths), 0) FROM baseline_set) AS value',
 'percent', 'Window opening success rate minus baseline for :baseline, pooled over matches (SUM(entry_kills) / SUM(entry_kills + entry_deaths)). One row; NULL with no opening tags. Live scope: computes on read.', 'builtin', CURRENT_TIMESTAMP);

-- The P3 style and P7 utility baseline delta cells as metrics (LAZY-METRICS-PLAN
-- phase 4, steps 7 and 8). Each is the window-minus-baseline statement of the
-- live cell it names in profile_style_live.go or profile_utility_live.go,
-- unchanged, under a new name (the live cells' names are the stored career_*
-- builtins). All five live binds: :steam_id, :window, :map, :side, :baseline.
-- Never swept: they compute on read.
INSERT OR IGNORE INTO metrics (name, title, short_name, expr, format, doc, origin, created_at) VALUES
('profile_style_assist_share', 'Profile assist share delta vs baseline', '',
 'WITH mine AS ( SELECT ps.match_id AS match_id, ps.won AS won, ps.entry_kills AS entry_kills, ps.entry_deaths AS entry_deaths, ROW_NUMBER() OVER ( ORDER BY (m.patch_version = 0) DESC, m.patch_version DESC, m.extracted_at DESC, m.id DESC ) AS rn FROM player_stats ps JOIN matches m ON m.id = ps.match_id WHERE ps.steam_id = :steam_id AND (:map = ''all'' OR m.map = :map) AND (:side = ''all'' OR ps.side = :side) ), window_set AS ( SELECT match_id, won, entry_kills, entry_deaths FROM mine WHERE rn <= CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END ), baseline_set AS ( SELECT match_id, won, entry_kills, entry_deaths FROM mine WHERE CASE :baseline WHEN ''all_other'' THEN rn > CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END WHEN ''same_map'' THEN rn > CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END WHEN ''previous'' THEN rn > CAST(:window AS INTEGER) AND rn <= 2 * CAST(:window AS INTEGER) ELSE 0 END ), union_set AS (SELECT match_id FROM window_set UNION SELECT match_id FROM baseline_set), k AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.assister, e.weapon, e.headshot, e.assisted_flash, (e.victim <> '''' AND e.attacker = e.victim AND e.weapon = ''World'' AND dc.attacker IS NOT NULL) AS fake, sa.side AS a_side, sv.side AS v_side, ss.side AS s_side FROM events e LEFT JOIN (SELECT DISTINCT match_id, attacker, tick FROM events WHERE match_id IN (SELECT match_id FROM union_set) AND kind = ''player_disconnect'') dc ON dc.match_id = e.match_id AND dc.attacker = e.victim AND dc.tick = e.tick LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim LEFT JOIN round_player_sides ss ON ss.match_id = e.match_id AND ss.round = e.round AND ss.steam_id = e.assister WHERE e.match_id IN (SELECT match_id FROM union_set) AND e.kind = ''kill'' AND e.post_match = 0), ek AS (SELECT * FROM k WHERE attacker <> '''' AND attacker <> victim AND NOT (COALESCE(a_side, '''') <> '''' AND a_side = v_side)), ak AS (SELECT * FROM k WHERE assister <> '''' AND assister <> victim AND attacker <> '''' AND attacker <> victim AND fake = 0 AND NOT (COALESCE(a_side, '''') <> '''' AND a_side = v_side) AND NOT (COALESCE(s_side, '''') <> '''' AND s_side = v_side)), spk AS (SELECT match_id, attacker AS steam_id, COUNT(*) AS n FROM ek GROUP BY match_id, attacker), spa AS (SELECT match_id, assister AS steam_id, COUNT(*) AS n FROM ak WHERE assisted_flash = 0 GROUP BY match_id, assister), dmg AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.weapon, e.capped_dmg, e.detail_json, sa.side AS a_side, sv.side AS v_side FROM events e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id IN (SELECT match_id FROM union_set) AND e.kind = ''damage'' AND e.post_match = 0), edmg AS (SELECT * FROM dmg WHERE attacker <> '''' AND attacker <> victim AND NOT (COALESCE(a_side, '''') <> '''' AND a_side = v_side)), spd AS (SELECT match_id, attacker AS steam_id, SUM(capped_dmg) AS n FROM edmg GROUP BY match_id, attacker), fl AS (SELECT u.match_id AS match_id, u.round AS round, u.seq AS fseq, u.thrower AS thrower, st.side AS t_side, u.tick AS dtick, u.tick + 5000 * COALESCE(NULLIF(m.tick_rate, 0), 64) / 1000.0 AS dend FROM utility_events AS u JOIN matches AS m ON m.id = u.match_id LEFT JOIN round_player_sides AS st ON st.match_id = u.match_id AND st.round = u.round AND st.steam_id = u.thrower WHERE u.match_id IN (SELECT match_id FROM union_set) AND u.kind = ''flash''), bn AS (SELECT e.match_id AS match_id, e.round AS round, e.tick AS tick, e.attacker AS attacker, e.victim AS victim, CASE WHEN json_valid(e.detail_json) THEN COALESCE(CAST(json_extract(e.detail_json, ''$.flashDurationMs'') AS INTEGER), 0) ELSE 0 END AS dur, sa.side AS a_side, sv.side AS v_side FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id IN (SELECT match_id FROM union_set) AND e.kind = ''blind'' AND e.post_match = 0), fb AS (SELECT fl.fseq AS fseq, fl.match_id AS match_id, fl.round AS round, fl.thrower AS thrower, fl.t_side AS t_side, fl.dend AS dend, bn.victim AS victim, bn.tick AS btick, bn.dur AS dur, CASE WHEN bn.dur >= 300 THEN 1 ELSE 0 END AS floor_ok, 4870 AS cap_ms, bn.a_side AS a_side, bn.v_side AS v_side FROM fl JOIN bn ON bn.match_id = fl.match_id AND bn.round = fl.round AND bn.attacker = fl.thrower AND bn.tick >= fl.dtick AND bn.tick <= fl.dend), kk AS (SELECT e.match_id AS match_id, e.round AS round, e.tick AS tick, e.attacker AS attacker, e.victim AS victim, sa.side AS a_side, sv.side AS v_side FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id IN (SELECT match_id FROM union_set) AND e.kind = ''kill'' AND e.post_match = 0 AND e.attacker <> '''' AND e.victim <> '''' AND e.attacker <> e.victim AND NOT (COALESCE(sa.side, '''') <> '''' AND sa.side = sv.side)), dmgu AS (SELECT e.match_id AS match_id, e.round AS round, e.attacker AS attacker, e.victim AS victim, e.weapon AS weapon, e.capped_dmg AS capped_dmg, e.tick AS tick FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id IN (SELECT match_id FROM union_set) AND e.kind = ''damage'' AND e.post_match = 0 AND e.attacker <> '''' AND e.attacker <> e.victim AND NOT (COALESCE(sa.side, '''') <> '''' AND sa.side = sv.side)), dinv AS (SELECT match_id, round, steam_id, SUM(CASE item WHEN ''Flashbang'' THEN 200 WHEN ''Smoke Grenade'' THEN 300 WHEN ''HE Grenade'' THEN 300 WHEN ''Molotov'' THEN 400 WHEN ''Incendiary Grenade'' THEN 500 WHEN ''Decoy Grenade'' THEN 50 END) AS price FROM death_inventory WHERE match_id IN (SELECT match_id FROM union_set) AND kind = ''util'' GROUP BY match_id, round, steam_id) SELECT :steam_id AS subject_key, '''' AS dim, (SELECT 1.0 * (SELECT COALESCE(SUM(x.n), 0) FROM spa x JOIN window_set s ON s.match_id = x.match_id WHERE x.steam_id = :steam_id) / NULLIF((SELECT COALESCE(SUM(COALESCE(x.n, 0)), 0) FROM player_stats me JOIN window_set s ON s.match_id = me.match_id JOIN player_stats t ON t.match_id = me.match_id AND t.team = me.team AND me.team <> '''' LEFT JOIN spa x ON x.match_id = t.match_id AND x.steam_id = t.steam_id WHERE me.steam_id = :steam_id), 0)) - (SELECT 1.0 * (SELECT COALESCE(SUM(x.n), 0) FROM spa x JOIN baseline_set s ON s.match_id = x.match_id WHERE x.steam_id = :steam_id) / NULLIF((SELECT COALESCE(SUM(COALESCE(x.n, 0)), 0) FROM player_stats me JOIN baseline_set s ON s.match_id = me.match_id JOIN player_stats t ON t.match_id = me.match_id AND t.team = me.team AND me.team <> '''' LEFT JOIN spa x ON x.match_id = t.match_id AND x.steam_id = t.steam_id WHERE me.steam_id = :steam_id), 0)) AS value',
 'percent', 'The window assist share minus the baseline value for :baseline: the subject assists over the team assists of the set. One row, dim empty; NULL when the team assists are 0.', 'builtin', CURRENT_TIMESTAMP),
('profile_utility_blind_kills', 'Profile blind kills delta vs baseline', '',
 'WITH mine AS ( SELECT ps.match_id AS match_id, ps.won AS won, ps.entry_kills AS entry_kills, ps.entry_deaths AS entry_deaths, ROW_NUMBER() OVER ( ORDER BY (m.patch_version = 0) DESC, m.patch_version DESC, m.extracted_at DESC, m.id DESC ) AS rn FROM player_stats ps JOIN matches m ON m.id = ps.match_id WHERE ps.steam_id = :steam_id AND (:map = ''all'' OR m.map = :map) AND (:side = ''all'' OR ps.side = :side) ), window_set AS ( SELECT match_id, won, entry_kills, entry_deaths FROM mine WHERE rn <= CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END ), baseline_set AS ( SELECT match_id, won, entry_kills, entry_deaths FROM mine WHERE CASE :baseline WHEN ''all_other'' THEN rn > CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END WHEN ''same_map'' THEN rn > CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END WHEN ''previous'' THEN rn > CAST(:window AS INTEGER) AND rn <= 2 * CAST(:window AS INTEGER) ELSE 0 END ), union_set AS (SELECT match_id FROM window_set UNION SELECT match_id FROM baseline_set), k AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.assister, e.weapon, e.headshot, e.assisted_flash, (e.victim <> '''' AND e.attacker = e.victim AND e.weapon = ''World'' AND dc.attacker IS NOT NULL) AS fake, sa.side AS a_side, sv.side AS v_side, ss.side AS s_side FROM events e LEFT JOIN (SELECT DISTINCT match_id, attacker, tick FROM events WHERE match_id IN (SELECT match_id FROM union_set) AND kind = ''player_disconnect'') dc ON dc.match_id = e.match_id AND dc.attacker = e.victim AND dc.tick = e.tick LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim LEFT JOIN round_player_sides ss ON ss.match_id = e.match_id AND ss.round = e.round AND ss.steam_id = e.assister WHERE e.match_id IN (SELECT match_id FROM union_set) AND e.kind = ''kill'' AND e.post_match = 0), ek AS (SELECT * FROM k WHERE attacker <> '''' AND attacker <> victim AND NOT (COALESCE(a_side, '''') <> '''' AND a_side = v_side)), fl AS (SELECT u.match_id AS match_id, u.round AS round, u.seq AS fseq, u.thrower AS thrower, st.side AS t_side, u.tick AS dtick, u.tick + 5000 * COALESCE(NULLIF(m.tick_rate, 0), 64) / 1000.0 AS dend FROM utility_events AS u JOIN matches AS m ON m.id = u.match_id LEFT JOIN round_player_sides AS st ON st.match_id = u.match_id AND st.round = u.round AND st.steam_id = u.thrower WHERE u.match_id IN (SELECT match_id FROM union_set) AND u.kind = ''flash''), bn AS (SELECT e.match_id AS match_id, e.round AS round, e.tick AS tick, e.attacker AS attacker, e.victim AS victim, CASE WHEN json_valid(e.detail_json) THEN COALESCE(CAST(json_extract(e.detail_json, ''$.flashDurationMs'') AS INTEGER), 0) ELSE 0 END AS dur, sa.side AS a_side, sv.side AS v_side FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id IN (SELECT match_id FROM union_set) AND e.kind = ''blind'' AND e.post_match = 0), fb AS (SELECT fl.fseq AS fseq, fl.match_id AS match_id, fl.round AS round, fl.thrower AS thrower, fl.t_side AS t_side, fl.dend AS dend, bn.victim AS victim, bn.tick AS btick, bn.dur AS dur, CASE WHEN bn.dur >= 300 THEN 1 ELSE 0 END AS floor_ok, 4870 AS cap_ms, bn.a_side AS a_side, bn.v_side AS v_side FROM fl JOIN bn ON bn.match_id = fl.match_id AND bn.round = fl.round AND bn.attacker = fl.thrower AND bn.tick >= fl.dtick AND bn.tick <= fl.dend), kk AS (SELECT e.match_id AS match_id, e.round AS round, e.tick AS tick, e.attacker AS attacker, e.victim AS victim, sa.side AS a_side, sv.side AS v_side FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id IN (SELECT match_id FROM union_set) AND e.kind = ''kill'' AND e.post_match = 0 AND e.attacker <> '''' AND e.victim <> '''' AND e.attacker <> e.victim AND NOT (COALESCE(sa.side, '''') <> '''' AND sa.side = sv.side)), dmgu AS (SELECT e.match_id AS match_id, e.round AS round, e.attacker AS attacker, e.victim AS victim, e.weapon AS weapon, e.capped_dmg AS capped_dmg, e.tick AS tick FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id IN (SELECT match_id FROM union_set) AND e.kind = ''damage'' AND e.post_match = 0 AND e.attacker <> '''' AND e.attacker <> e.victim AND NOT (COALESCE(sa.side, '''') <> '''' AND sa.side = sv.side)), dinv AS (SELECT match_id, round, steam_id, SUM(CASE item WHEN ''Flashbang'' THEN 200 WHEN ''Smoke Grenade'' THEN 300 WHEN ''HE Grenade'' THEN 300 WHEN ''Molotov'' THEN 400 WHEN ''Incendiary Grenade'' THEN 500 WHEN ''Decoy Grenade'' THEN 50 END) AS price FROM death_inventory WHERE match_id IN (SELECT match_id FROM union_set) AND kind = ''util'' GROUP BY match_id, round, steam_id) SELECT :steam_id AS subject_key, '''' AS dim, (SELECT CASE WHEN (SELECT COUNT(*) FROM window_set) = 0 THEN NULL ELSE (SELECT COUNT(*) FROM (SELECT DISTINCT fb.match_id, kk.tick, kk.victim FROM fb JOIN kk ON kk.match_id = fb.match_id AND kk.round = fb.round AND kk.attacker = fb.thrower AND kk.victim = fb.victim AND kk.tick >= fb.btick AND kk.tick <= fb.dend JOIN window_set s ON s.match_id = fb.match_id WHERE fb.thrower = :steam_id AND NOT (COALESCE(fb.a_side, '''') <> '''' AND fb.a_side = fb.v_side) AND fb.victim <> '''' AND fb.victim <> fb.thrower)) END) - (SELECT CASE WHEN (SELECT COUNT(*) FROM baseline_set) = 0 THEN NULL ELSE (SELECT COUNT(*) FROM (SELECT DISTINCT fb.match_id, kk.tick, kk.victim FROM fb JOIN kk ON kk.match_id = fb.match_id AND kk.round = fb.round AND kk.attacker = fb.thrower AND kk.victim = fb.victim AND kk.tick >= fb.btick AND kk.tick <= fb.dend JOIN baseline_set s ON s.match_id = fb.match_id WHERE fb.thrower = :steam_id AND NOT (COALESCE(fb.a_side, '''') <> '''' AND fb.a_side = fb.v_side) AND fb.victim <> '''' AND fb.victim <> fb.thrower)) END) AS value',
 'int', 'The window blind kills minus the baseline count for :baseline. One row, dim empty; NULL when the set has no matches.', 'builtin', CURRENT_TIMESTAMP),
('profile_style_damage_share', 'Profile damage share delta vs baseline', '',
 'WITH mine AS ( SELECT ps.match_id AS match_id, ps.won AS won, ps.entry_kills AS entry_kills, ps.entry_deaths AS entry_deaths, ROW_NUMBER() OVER ( ORDER BY (m.patch_version = 0) DESC, m.patch_version DESC, m.extracted_at DESC, m.id DESC ) AS rn FROM player_stats ps JOIN matches m ON m.id = ps.match_id WHERE ps.steam_id = :steam_id AND (:map = ''all'' OR m.map = :map) AND (:side = ''all'' OR ps.side = :side) ), window_set AS ( SELECT match_id, won, entry_kills, entry_deaths FROM mine WHERE rn <= CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END ), baseline_set AS ( SELECT match_id, won, entry_kills, entry_deaths FROM mine WHERE CASE :baseline WHEN ''all_other'' THEN rn > CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END WHEN ''same_map'' THEN rn > CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END WHEN ''previous'' THEN rn > CAST(:window AS INTEGER) AND rn <= 2 * CAST(:window AS INTEGER) ELSE 0 END ), union_set AS (SELECT match_id FROM window_set UNION SELECT match_id FROM baseline_set), k AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.assister, e.weapon, e.headshot, e.assisted_flash, (e.victim <> '''' AND e.attacker = e.victim AND e.weapon = ''World'' AND dc.attacker IS NOT NULL) AS fake, sa.side AS a_side, sv.side AS v_side, ss.side AS s_side FROM events e LEFT JOIN (SELECT DISTINCT match_id, attacker, tick FROM events WHERE match_id IN (SELECT match_id FROM union_set) AND kind = ''player_disconnect'') dc ON dc.match_id = e.match_id AND dc.attacker = e.victim AND dc.tick = e.tick LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim LEFT JOIN round_player_sides ss ON ss.match_id = e.match_id AND ss.round = e.round AND ss.steam_id = e.assister WHERE e.match_id IN (SELECT match_id FROM union_set) AND e.kind = ''kill'' AND e.post_match = 0), ek AS (SELECT * FROM k WHERE attacker <> '''' AND attacker <> victim AND NOT (COALESCE(a_side, '''') <> '''' AND a_side = v_side)), ak AS (SELECT * FROM k WHERE assister <> '''' AND assister <> victim AND attacker <> '''' AND attacker <> victim AND fake = 0 AND NOT (COALESCE(a_side, '''') <> '''' AND a_side = v_side) AND NOT (COALESCE(s_side, '''') <> '''' AND s_side = v_side)), spk AS (SELECT match_id, attacker AS steam_id, COUNT(*) AS n FROM ek GROUP BY match_id, attacker), spa AS (SELECT match_id, assister AS steam_id, COUNT(*) AS n FROM ak WHERE assisted_flash = 0 GROUP BY match_id, assister), dmg AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.weapon, e.capped_dmg, e.detail_json, sa.side AS a_side, sv.side AS v_side FROM events e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id IN (SELECT match_id FROM union_set) AND e.kind = ''damage'' AND e.post_match = 0), edmg AS (SELECT * FROM dmg WHERE attacker <> '''' AND attacker <> victim AND NOT (COALESCE(a_side, '''') <> '''' AND a_side = v_side)), spd AS (SELECT match_id, attacker AS steam_id, SUM(capped_dmg) AS n FROM edmg GROUP BY match_id, attacker), fl AS (SELECT u.match_id AS match_id, u.round AS round, u.seq AS fseq, u.thrower AS thrower, st.side AS t_side, u.tick AS dtick, u.tick + 5000 * COALESCE(NULLIF(m.tick_rate, 0), 64) / 1000.0 AS dend FROM utility_events AS u JOIN matches AS m ON m.id = u.match_id LEFT JOIN round_player_sides AS st ON st.match_id = u.match_id AND st.round = u.round AND st.steam_id = u.thrower WHERE u.match_id IN (SELECT match_id FROM union_set) AND u.kind = ''flash''), bn AS (SELECT e.match_id AS match_id, e.round AS round, e.tick AS tick, e.attacker AS attacker, e.victim AS victim, CASE WHEN json_valid(e.detail_json) THEN COALESCE(CAST(json_extract(e.detail_json, ''$.flashDurationMs'') AS INTEGER), 0) ELSE 0 END AS dur, sa.side AS a_side, sv.side AS v_side FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id IN (SELECT match_id FROM union_set) AND e.kind = ''blind'' AND e.post_match = 0), fb AS (SELECT fl.fseq AS fseq, fl.match_id AS match_id, fl.round AS round, fl.thrower AS thrower, fl.t_side AS t_side, fl.dend AS dend, bn.victim AS victim, bn.tick AS btick, bn.dur AS dur, CASE WHEN bn.dur >= 300 THEN 1 ELSE 0 END AS floor_ok, 4870 AS cap_ms, bn.a_side AS a_side, bn.v_side AS v_side FROM fl JOIN bn ON bn.match_id = fl.match_id AND bn.round = fl.round AND bn.attacker = fl.thrower AND bn.tick >= fl.dtick AND bn.tick <= fl.dend), kk AS (SELECT e.match_id AS match_id, e.round AS round, e.tick AS tick, e.attacker AS attacker, e.victim AS victim, sa.side AS a_side, sv.side AS v_side FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id IN (SELECT match_id FROM union_set) AND e.kind = ''kill'' AND e.post_match = 0 AND e.attacker <> '''' AND e.victim <> '''' AND e.attacker <> e.victim AND NOT (COALESCE(sa.side, '''') <> '''' AND sa.side = sv.side)), dmgu AS (SELECT e.match_id AS match_id, e.round AS round, e.attacker AS attacker, e.victim AS victim, e.weapon AS weapon, e.capped_dmg AS capped_dmg, e.tick AS tick FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id IN (SELECT match_id FROM union_set) AND e.kind = ''damage'' AND e.post_match = 0 AND e.attacker <> '''' AND e.attacker <> e.victim AND NOT (COALESCE(sa.side, '''') <> '''' AND sa.side = sv.side)), dinv AS (SELECT match_id, round, steam_id, SUM(CASE item WHEN ''Flashbang'' THEN 200 WHEN ''Smoke Grenade'' THEN 300 WHEN ''HE Grenade'' THEN 300 WHEN ''Molotov'' THEN 400 WHEN ''Incendiary Grenade'' THEN 500 WHEN ''Decoy Grenade'' THEN 50 END) AS price FROM death_inventory WHERE match_id IN (SELECT match_id FROM union_set) AND kind = ''util'' GROUP BY match_id, round, steam_id) SELECT :steam_id AS subject_key, '''' AS dim, (SELECT 1.0 * (SELECT COALESCE(SUM(x.n), 0) FROM spd x JOIN window_set s ON s.match_id = x.match_id WHERE x.steam_id = :steam_id) / NULLIF((SELECT COALESCE(SUM(COALESCE(x.n, 0)), 0) FROM player_stats me JOIN window_set s ON s.match_id = me.match_id JOIN player_stats t ON t.match_id = me.match_id AND t.team = me.team AND me.team <> '''' LEFT JOIN spd x ON x.match_id = t.match_id AND x.steam_id = t.steam_id WHERE me.steam_id = :steam_id), 0)) - (SELECT 1.0 * (SELECT COALESCE(SUM(x.n), 0) FROM spd x JOIN baseline_set s ON s.match_id = x.match_id WHERE x.steam_id = :steam_id) / NULLIF((SELECT COALESCE(SUM(COALESCE(x.n, 0)), 0) FROM player_stats me JOIN baseline_set s ON s.match_id = me.match_id JOIN player_stats t ON t.match_id = me.match_id AND t.team = me.team AND me.team <> '''' LEFT JOIN spd x ON x.match_id = t.match_id AND x.steam_id = t.steam_id WHERE me.steam_id = :steam_id), 0)) AS value',
 'percent', 'The window damage share minus the baseline value for :baseline: the subject damage over the team damage of the set. One row, dim empty; NULL when the team damage is 0.', 'builtin', CURRENT_TIMESTAMP),
('profile_utility_enemies_blinded_per_flash', 'Profile enemies blinded per flash delta vs baseline', '',
 'WITH mine AS ( SELECT ps.match_id AS match_id, ps.won AS won, ps.entry_kills AS entry_kills, ps.entry_deaths AS entry_deaths, ROW_NUMBER() OVER ( ORDER BY (m.patch_version = 0) DESC, m.patch_version DESC, m.extracted_at DESC, m.id DESC ) AS rn FROM player_stats ps JOIN matches m ON m.id = ps.match_id WHERE ps.steam_id = :steam_id AND (:map = ''all'' OR m.map = :map) AND (:side = ''all'' OR ps.side = :side) ), window_set AS ( SELECT match_id, won, entry_kills, entry_deaths FROM mine WHERE rn <= CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END ), baseline_set AS ( SELECT match_id, won, entry_kills, entry_deaths FROM mine WHERE CASE :baseline WHEN ''all_other'' THEN rn > CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END WHEN ''same_map'' THEN rn > CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END WHEN ''previous'' THEN rn > CAST(:window AS INTEGER) AND rn <= 2 * CAST(:window AS INTEGER) ELSE 0 END ), union_set AS (SELECT match_id FROM window_set UNION SELECT match_id FROM baseline_set), k AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.assister, e.weapon, e.headshot, e.assisted_flash, (e.victim <> '''' AND e.attacker = e.victim AND e.weapon = ''World'' AND dc.attacker IS NOT NULL) AS fake, sa.side AS a_side, sv.side AS v_side, ss.side AS s_side FROM events e LEFT JOIN (SELECT DISTINCT match_id, attacker, tick FROM events WHERE match_id IN (SELECT match_id FROM union_set) AND kind = ''player_disconnect'') dc ON dc.match_id = e.match_id AND dc.attacker = e.victim AND dc.tick = e.tick LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim LEFT JOIN round_player_sides ss ON ss.match_id = e.match_id AND ss.round = e.round AND ss.steam_id = e.assister WHERE e.match_id IN (SELECT match_id FROM union_set) AND e.kind = ''kill'' AND e.post_match = 0), ek AS (SELECT * FROM k WHERE attacker <> '''' AND attacker <> victim AND NOT (COALESCE(a_side, '''') <> '''' AND a_side = v_side)), fl AS (SELECT u.match_id AS match_id, u.round AS round, u.seq AS fseq, u.thrower AS thrower, st.side AS t_side, u.tick AS dtick, u.tick + 5000 * COALESCE(NULLIF(m.tick_rate, 0), 64) / 1000.0 AS dend FROM utility_events AS u JOIN matches AS m ON m.id = u.match_id LEFT JOIN round_player_sides AS st ON st.match_id = u.match_id AND st.round = u.round AND st.steam_id = u.thrower WHERE u.match_id IN (SELECT match_id FROM union_set) AND u.kind = ''flash''), bn AS (SELECT e.match_id AS match_id, e.round AS round, e.tick AS tick, e.attacker AS attacker, e.victim AS victim, CASE WHEN json_valid(e.detail_json) THEN COALESCE(CAST(json_extract(e.detail_json, ''$.flashDurationMs'') AS INTEGER), 0) ELSE 0 END AS dur, sa.side AS a_side, sv.side AS v_side FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id IN (SELECT match_id FROM union_set) AND e.kind = ''blind'' AND e.post_match = 0), fb AS (SELECT fl.fseq AS fseq, fl.match_id AS match_id, fl.round AS round, fl.thrower AS thrower, fl.t_side AS t_side, fl.dend AS dend, bn.victim AS victim, bn.tick AS btick, bn.dur AS dur, CASE WHEN bn.dur >= 300 THEN 1 ELSE 0 END AS floor_ok, 4870 AS cap_ms, bn.a_side AS a_side, bn.v_side AS v_side FROM fl JOIN bn ON bn.match_id = fl.match_id AND bn.round = fl.round AND bn.attacker = fl.thrower AND bn.tick >= fl.dtick AND bn.tick <= fl.dend), kk AS (SELECT e.match_id AS match_id, e.round AS round, e.tick AS tick, e.attacker AS attacker, e.victim AS victim, sa.side AS a_side, sv.side AS v_side FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id IN (SELECT match_id FROM union_set) AND e.kind = ''kill'' AND e.post_match = 0 AND e.attacker <> '''' AND e.victim <> '''' AND e.attacker <> e.victim AND NOT (COALESCE(sa.side, '''') <> '''' AND sa.side = sv.side)), dmgu AS (SELECT e.match_id AS match_id, e.round AS round, e.attacker AS attacker, e.victim AS victim, e.weapon AS weapon, e.capped_dmg AS capped_dmg, e.tick AS tick FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id IN (SELECT match_id FROM union_set) AND e.kind = ''damage'' AND e.post_match = 0 AND e.attacker <> '''' AND e.attacker <> e.victim AND NOT (COALESCE(sa.side, '''') <> '''' AND sa.side = sv.side)), dinv AS (SELECT match_id, round, steam_id, SUM(CASE item WHEN ''Flashbang'' THEN 200 WHEN ''Smoke Grenade'' THEN 300 WHEN ''HE Grenade'' THEN 300 WHEN ''Molotov'' THEN 400 WHEN ''Incendiary Grenade'' THEN 500 WHEN ''Decoy Grenade'' THEN 50 END) AS price FROM death_inventory WHERE match_id IN (SELECT match_id FROM union_set) AND kind = ''util'' GROUP BY match_id, round, steam_id) SELECT :steam_id AS subject_key, '''' AS dim, (SELECT 1.0 * (SELECT COUNT(*) FROM (SELECT DISTINCT fb.match_id, fb.victim, fb.btick FROM fb JOIN window_set s ON s.match_id = fb.match_id WHERE fb.thrower = :steam_id AND NOT (COALESCE(fb.a_side, '''') <> '''' AND fb.a_side = fb.v_side) AND fb.victim <> '''' AND fb.victim <> fb.thrower AND fb.floor_ok = 1)) / NULLIF((SELECT COUNT(*) FROM utility_events u JOIN window_set s ON s.match_id = u.match_id WHERE u.kind = ''flash'' AND u.thrower = :steam_id), 0)) - (SELECT 1.0 * (SELECT COUNT(*) FROM (SELECT DISTINCT fb.match_id, fb.victim, fb.btick FROM fb JOIN baseline_set s ON s.match_id = fb.match_id WHERE fb.thrower = :steam_id AND NOT (COALESCE(fb.a_side, '''') <> '''' AND fb.a_side = fb.v_side) AND fb.victim <> '''' AND fb.victim <> fb.thrower AND fb.floor_ok = 1)) / NULLIF((SELECT COUNT(*) FROM utility_events u JOIN baseline_set s ON s.match_id = u.match_id WHERE u.kind = ''flash'' AND u.thrower = :steam_id), 0)) AS value',
 'float2', 'The window enemies blinded per flash minus the baseline value for :baseline. One row, dim empty; NULL when a set has no flashes.', 'builtin', CURRENT_TIMESTAMP),
('profile_utility_enemy_blind_time_per_flash', 'Profile enemy blind time per flash delta vs baseline', '',
 'WITH mine AS ( SELECT ps.match_id AS match_id, ps.won AS won, ps.entry_kills AS entry_kills, ps.entry_deaths AS entry_deaths, ROW_NUMBER() OVER ( ORDER BY (m.patch_version = 0) DESC, m.patch_version DESC, m.extracted_at DESC, m.id DESC ) AS rn FROM player_stats ps JOIN matches m ON m.id = ps.match_id WHERE ps.steam_id = :steam_id AND (:map = ''all'' OR m.map = :map) AND (:side = ''all'' OR ps.side = :side) ), window_set AS ( SELECT match_id, won, entry_kills, entry_deaths FROM mine WHERE rn <= CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END ), baseline_set AS ( SELECT match_id, won, entry_kills, entry_deaths FROM mine WHERE CASE :baseline WHEN ''all_other'' THEN rn > CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END WHEN ''same_map'' THEN rn > CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END WHEN ''previous'' THEN rn > CAST(:window AS INTEGER) AND rn <= 2 * CAST(:window AS INTEGER) ELSE 0 END ), union_set AS (SELECT match_id FROM window_set UNION SELECT match_id FROM baseline_set), k AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.assister, e.weapon, e.headshot, e.assisted_flash, (e.victim <> '''' AND e.attacker = e.victim AND e.weapon = ''World'' AND dc.attacker IS NOT NULL) AS fake, sa.side AS a_side, sv.side AS v_side, ss.side AS s_side FROM events e LEFT JOIN (SELECT DISTINCT match_id, attacker, tick FROM events WHERE match_id IN (SELECT match_id FROM union_set) AND kind = ''player_disconnect'') dc ON dc.match_id = e.match_id AND dc.attacker = e.victim AND dc.tick = e.tick LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim LEFT JOIN round_player_sides ss ON ss.match_id = e.match_id AND ss.round = e.round AND ss.steam_id = e.assister WHERE e.match_id IN (SELECT match_id FROM union_set) AND e.kind = ''kill'' AND e.post_match = 0), ek AS (SELECT * FROM k WHERE attacker <> '''' AND attacker <> victim AND NOT (COALESCE(a_side, '''') <> '''' AND a_side = v_side)), fl AS (SELECT u.match_id AS match_id, u.round AS round, u.seq AS fseq, u.thrower AS thrower, st.side AS t_side, u.tick AS dtick, u.tick + 5000 * COALESCE(NULLIF(m.tick_rate, 0), 64) / 1000.0 AS dend FROM utility_events AS u JOIN matches AS m ON m.id = u.match_id LEFT JOIN round_player_sides AS st ON st.match_id = u.match_id AND st.round = u.round AND st.steam_id = u.thrower WHERE u.match_id IN (SELECT match_id FROM union_set) AND u.kind = ''flash''), bn AS (SELECT e.match_id AS match_id, e.round AS round, e.tick AS tick, e.attacker AS attacker, e.victim AS victim, CASE WHEN json_valid(e.detail_json) THEN COALESCE(CAST(json_extract(e.detail_json, ''$.flashDurationMs'') AS INTEGER), 0) ELSE 0 END AS dur, sa.side AS a_side, sv.side AS v_side FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id IN (SELECT match_id FROM union_set) AND e.kind = ''blind'' AND e.post_match = 0), fb AS (SELECT fl.fseq AS fseq, fl.match_id AS match_id, fl.round AS round, fl.thrower AS thrower, fl.t_side AS t_side, fl.dend AS dend, bn.victim AS victim, bn.tick AS btick, bn.dur AS dur, CASE WHEN bn.dur >= 300 THEN 1 ELSE 0 END AS floor_ok, 4870 AS cap_ms, bn.a_side AS a_side, bn.v_side AS v_side FROM fl JOIN bn ON bn.match_id = fl.match_id AND bn.round = fl.round AND bn.attacker = fl.thrower AND bn.tick >= fl.dtick AND bn.tick <= fl.dend), kk AS (SELECT e.match_id AS match_id, e.round AS round, e.tick AS tick, e.attacker AS attacker, e.victim AS victim, sa.side AS a_side, sv.side AS v_side FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id IN (SELECT match_id FROM union_set) AND e.kind = ''kill'' AND e.post_match = 0 AND e.attacker <> '''' AND e.victim <> '''' AND e.attacker <> e.victim AND NOT (COALESCE(sa.side, '''') <> '''' AND sa.side = sv.side)), dmgu AS (SELECT e.match_id AS match_id, e.round AS round, e.attacker AS attacker, e.victim AS victim, e.weapon AS weapon, e.capped_dmg AS capped_dmg, e.tick AS tick FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id IN (SELECT match_id FROM union_set) AND e.kind = ''damage'' AND e.post_match = 0 AND e.attacker <> '''' AND e.attacker <> e.victim AND NOT (COALESCE(sa.side, '''') <> '''' AND sa.side = sv.side)), dinv AS (SELECT match_id, round, steam_id, SUM(CASE item WHEN ''Flashbang'' THEN 200 WHEN ''Smoke Grenade'' THEN 300 WHEN ''HE Grenade'' THEN 300 WHEN ''Molotov'' THEN 400 WHEN ''Incendiary Grenade'' THEN 500 WHEN ''Decoy Grenade'' THEN 50 END) AS price FROM death_inventory WHERE match_id IN (SELECT match_id FROM union_set) AND kind = ''util'' GROUP BY match_id, round, steam_id) SELECT :steam_id AS subject_key, '''' AS dim, (SELECT 1.0 * (SELECT COALESCE(SUM(b.d), 0) FROM (SELECT CASE WHEN SUM(fb.dur) > MAX(fb.cap_ms) THEN MAX(fb.cap_ms) ELSE SUM(fb.dur) END AS d FROM fb JOIN window_set s ON s.match_id = fb.match_id WHERE fb.thrower = :steam_id AND NOT (COALESCE(fb.a_side, '''') <> '''' AND fb.a_side = fb.v_side) AND fb.victim <> '''' AND fb.victim <> fb.thrower GROUP BY fb.match_id, fb.fseq, fb.victim) b) / 1000.0 / NULLIF((SELECT COUNT(*) FROM utility_events u JOIN window_set s ON s.match_id = u.match_id WHERE u.kind = ''flash'' AND u.thrower = :steam_id), 0)) - (SELECT 1.0 * (SELECT COALESCE(SUM(b.d), 0) FROM (SELECT CASE WHEN SUM(fb.dur) > MAX(fb.cap_ms) THEN MAX(fb.cap_ms) ELSE SUM(fb.dur) END AS d FROM fb JOIN baseline_set s ON s.match_id = fb.match_id WHERE fb.thrower = :steam_id AND NOT (COALESCE(fb.a_side, '''') <> '''' AND fb.a_side = fb.v_side) AND fb.victim <> '''' AND fb.victim <> fb.thrower GROUP BY fb.match_id, fb.fseq, fb.victim) b) / 1000.0 / NULLIF((SELECT COUNT(*) FROM utility_events u JOIN baseline_set s ON s.match_id = u.match_id WHERE u.kind = ''flash'' AND u.thrower = :steam_id), 0)) AS value',
 'float2', 'The window enemy blind time per flash (seconds) minus the baseline value for :baseline. One row, dim empty; NULL when a set has no flashes.', 'builtin', CURRENT_TIMESTAMP),
('profile_utility_flash_assists', 'Profile flash assists delta vs baseline', '',
 'WITH mine AS ( SELECT ps.match_id AS match_id, ps.won AS won, ps.entry_kills AS entry_kills, ps.entry_deaths AS entry_deaths, ROW_NUMBER() OVER ( ORDER BY (m.patch_version = 0) DESC, m.patch_version DESC, m.extracted_at DESC, m.id DESC ) AS rn FROM player_stats ps JOIN matches m ON m.id = ps.match_id WHERE ps.steam_id = :steam_id AND (:map = ''all'' OR m.map = :map) AND (:side = ''all'' OR ps.side = :side) ), window_set AS ( SELECT match_id, won, entry_kills, entry_deaths FROM mine WHERE rn <= CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END ), baseline_set AS ( SELECT match_id, won, entry_kills, entry_deaths FROM mine WHERE CASE :baseline WHEN ''all_other'' THEN rn > CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END WHEN ''same_map'' THEN rn > CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END WHEN ''previous'' THEN rn > CAST(:window AS INTEGER) AND rn <= 2 * CAST(:window AS INTEGER) ELSE 0 END ), union_set AS (SELECT match_id FROM window_set UNION SELECT match_id FROM baseline_set), k AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.assister, e.weapon, e.headshot, e.assisted_flash, (e.victim <> '''' AND e.attacker = e.victim AND e.weapon = ''World'' AND dc.attacker IS NOT NULL) AS fake, sa.side AS a_side, sv.side AS v_side, ss.side AS s_side FROM events e LEFT JOIN (SELECT DISTINCT match_id, attacker, tick FROM events WHERE match_id IN (SELECT match_id FROM union_set) AND kind = ''player_disconnect'') dc ON dc.match_id = e.match_id AND dc.attacker = e.victim AND dc.tick = e.tick LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim LEFT JOIN round_player_sides ss ON ss.match_id = e.match_id AND ss.round = e.round AND ss.steam_id = e.assister WHERE e.match_id IN (SELECT match_id FROM union_set) AND e.kind = ''kill'' AND e.post_match = 0), ek AS (SELECT * FROM k WHERE attacker <> '''' AND attacker <> victim AND NOT (COALESCE(a_side, '''') <> '''' AND a_side = v_side)), fl AS (SELECT u.match_id AS match_id, u.round AS round, u.seq AS fseq, u.thrower AS thrower, st.side AS t_side, u.tick AS dtick, u.tick + 5000 * COALESCE(NULLIF(m.tick_rate, 0), 64) / 1000.0 AS dend FROM utility_events AS u JOIN matches AS m ON m.id = u.match_id LEFT JOIN round_player_sides AS st ON st.match_id = u.match_id AND st.round = u.round AND st.steam_id = u.thrower WHERE u.match_id IN (SELECT match_id FROM union_set) AND u.kind = ''flash''), bn AS (SELECT e.match_id AS match_id, e.round AS round, e.tick AS tick, e.attacker AS attacker, e.victim AS victim, CASE WHEN json_valid(e.detail_json) THEN COALESCE(CAST(json_extract(e.detail_json, ''$.flashDurationMs'') AS INTEGER), 0) ELSE 0 END AS dur, sa.side AS a_side, sv.side AS v_side FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id IN (SELECT match_id FROM union_set) AND e.kind = ''blind'' AND e.post_match = 0), fb AS (SELECT fl.fseq AS fseq, fl.match_id AS match_id, fl.round AS round, fl.thrower AS thrower, fl.t_side AS t_side, fl.dend AS dend, bn.victim AS victim, bn.tick AS btick, bn.dur AS dur, CASE WHEN bn.dur >= 300 THEN 1 ELSE 0 END AS floor_ok, 4870 AS cap_ms, bn.a_side AS a_side, bn.v_side AS v_side FROM fl JOIN bn ON bn.match_id = fl.match_id AND bn.round = fl.round AND bn.attacker = fl.thrower AND bn.tick >= fl.dtick AND bn.tick <= fl.dend), kk AS (SELECT e.match_id AS match_id, e.round AS round, e.tick AS tick, e.attacker AS attacker, e.victim AS victim, sa.side AS a_side, sv.side AS v_side FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id IN (SELECT match_id FROM union_set) AND e.kind = ''kill'' AND e.post_match = 0 AND e.attacker <> '''' AND e.victim <> '''' AND e.attacker <> e.victim AND NOT (COALESCE(sa.side, '''') <> '''' AND sa.side = sv.side)), dmgu AS (SELECT e.match_id AS match_id, e.round AS round, e.attacker AS attacker, e.victim AS victim, e.weapon AS weapon, e.capped_dmg AS capped_dmg, e.tick AS tick FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id IN (SELECT match_id FROM union_set) AND e.kind = ''damage'' AND e.post_match = 0 AND e.attacker <> '''' AND e.attacker <> e.victim AND NOT (COALESCE(sa.side, '''') <> '''' AND sa.side = sv.side)), dinv AS (SELECT match_id, round, steam_id, SUM(CASE item WHEN ''Flashbang'' THEN 200 WHEN ''Smoke Grenade'' THEN 300 WHEN ''HE Grenade'' THEN 300 WHEN ''Molotov'' THEN 400 WHEN ''Incendiary Grenade'' THEN 500 WHEN ''Decoy Grenade'' THEN 50 END) AS price FROM death_inventory WHERE match_id IN (SELECT match_id FROM union_set) AND kind = ''util'' GROUP BY match_id, round, steam_id) SELECT :steam_id AS subject_key, '''' AS dim, (SELECT CASE WHEN (SELECT COUNT(*) FROM window_set) = 0 THEN NULL ELSE (SELECT COUNT(*) FROM (SELECT DISTINCT fb.match_id, kk.tick, kk.victim FROM fb JOIN kk ON kk.match_id = fb.match_id AND kk.round = fb.round AND kk.victim = fb.victim AND kk.attacker <> fb.thrower AND kk.a_side = fb.t_side AND kk.tick >= fb.btick AND kk.tick <= fb.dend JOIN window_set s ON s.match_id = fb.match_id WHERE fb.thrower = :steam_id AND COALESCE(fb.t_side, '''') <> '''' AND NOT (COALESCE(fb.a_side, '''') <> '''' AND fb.a_side = fb.v_side) AND fb.victim <> '''' AND fb.victim <> fb.thrower)) END) - (SELECT CASE WHEN (SELECT COUNT(*) FROM baseline_set) = 0 THEN NULL ELSE (SELECT COUNT(*) FROM (SELECT DISTINCT fb.match_id, kk.tick, kk.victim FROM fb JOIN kk ON kk.match_id = fb.match_id AND kk.round = fb.round AND kk.victim = fb.victim AND kk.attacker <> fb.thrower AND kk.a_side = fb.t_side AND kk.tick >= fb.btick AND kk.tick <= fb.dend JOIN baseline_set s ON s.match_id = fb.match_id WHERE fb.thrower = :steam_id AND COALESCE(fb.t_side, '''') <> '''' AND NOT (COALESCE(fb.a_side, '''') <> '''' AND fb.a_side = fb.v_side) AND fb.victim <> '''' AND fb.victim <> fb.thrower)) END) AS value',
 'int', 'The window flash assists minus the baseline count for :baseline. One row, dim empty; NULL when the set has no matches.', 'builtin', CURRENT_TIMESTAMP),
('profile_utility_flash_success_rate', 'Profile flash success rate delta vs baseline', '',
 'WITH mine AS ( SELECT ps.match_id AS match_id, ps.won AS won, ps.entry_kills AS entry_kills, ps.entry_deaths AS entry_deaths, ROW_NUMBER() OVER ( ORDER BY (m.patch_version = 0) DESC, m.patch_version DESC, m.extracted_at DESC, m.id DESC ) AS rn FROM player_stats ps JOIN matches m ON m.id = ps.match_id WHERE ps.steam_id = :steam_id AND (:map = ''all'' OR m.map = :map) AND (:side = ''all'' OR ps.side = :side) ), window_set AS ( SELECT match_id, won, entry_kills, entry_deaths FROM mine WHERE rn <= CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END ), baseline_set AS ( SELECT match_id, won, entry_kills, entry_deaths FROM mine WHERE CASE :baseline WHEN ''all_other'' THEN rn > CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END WHEN ''same_map'' THEN rn > CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END WHEN ''previous'' THEN rn > CAST(:window AS INTEGER) AND rn <= 2 * CAST(:window AS INTEGER) ELSE 0 END ), union_set AS (SELECT match_id FROM window_set UNION SELECT match_id FROM baseline_set), k AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.assister, e.weapon, e.headshot, e.assisted_flash, (e.victim <> '''' AND e.attacker = e.victim AND e.weapon = ''World'' AND dc.attacker IS NOT NULL) AS fake, sa.side AS a_side, sv.side AS v_side, ss.side AS s_side FROM events e LEFT JOIN (SELECT DISTINCT match_id, attacker, tick FROM events WHERE match_id IN (SELECT match_id FROM union_set) AND kind = ''player_disconnect'') dc ON dc.match_id = e.match_id AND dc.attacker = e.victim AND dc.tick = e.tick LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim LEFT JOIN round_player_sides ss ON ss.match_id = e.match_id AND ss.round = e.round AND ss.steam_id = e.assister WHERE e.match_id IN (SELECT match_id FROM union_set) AND e.kind = ''kill'' AND e.post_match = 0), ek AS (SELECT * FROM k WHERE attacker <> '''' AND attacker <> victim AND NOT (COALESCE(a_side, '''') <> '''' AND a_side = v_side)), fl AS (SELECT u.match_id AS match_id, u.round AS round, u.seq AS fseq, u.thrower AS thrower, st.side AS t_side, u.tick AS dtick, u.tick + 5000 * COALESCE(NULLIF(m.tick_rate, 0), 64) / 1000.0 AS dend FROM utility_events AS u JOIN matches AS m ON m.id = u.match_id LEFT JOIN round_player_sides AS st ON st.match_id = u.match_id AND st.round = u.round AND st.steam_id = u.thrower WHERE u.match_id IN (SELECT match_id FROM union_set) AND u.kind = ''flash''), bn AS (SELECT e.match_id AS match_id, e.round AS round, e.tick AS tick, e.attacker AS attacker, e.victim AS victim, CASE WHEN json_valid(e.detail_json) THEN COALESCE(CAST(json_extract(e.detail_json, ''$.flashDurationMs'') AS INTEGER), 0) ELSE 0 END AS dur, sa.side AS a_side, sv.side AS v_side FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id IN (SELECT match_id FROM union_set) AND e.kind = ''blind'' AND e.post_match = 0), fb AS (SELECT fl.fseq AS fseq, fl.match_id AS match_id, fl.round AS round, fl.thrower AS thrower, fl.t_side AS t_side, fl.dend AS dend, bn.victim AS victim, bn.tick AS btick, bn.dur AS dur, CASE WHEN bn.dur >= 300 THEN 1 ELSE 0 END AS floor_ok, 4870 AS cap_ms, bn.a_side AS a_side, bn.v_side AS v_side FROM fl JOIN bn ON bn.match_id = fl.match_id AND bn.round = fl.round AND bn.attacker = fl.thrower AND bn.tick >= fl.dtick AND bn.tick <= fl.dend), kk AS (SELECT e.match_id AS match_id, e.round AS round, e.tick AS tick, e.attacker AS attacker, e.victim AS victim, sa.side AS a_side, sv.side AS v_side FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id IN (SELECT match_id FROM union_set) AND e.kind = ''kill'' AND e.post_match = 0 AND e.attacker <> '''' AND e.victim <> '''' AND e.attacker <> e.victim AND NOT (COALESCE(sa.side, '''') <> '''' AND sa.side = sv.side)), dmgu AS (SELECT e.match_id AS match_id, e.round AS round, e.attacker AS attacker, e.victim AS victim, e.weapon AS weapon, e.capped_dmg AS capped_dmg, e.tick AS tick FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id IN (SELECT match_id FROM union_set) AND e.kind = ''damage'' AND e.post_match = 0 AND e.attacker <> '''' AND e.attacker <> e.victim AND NOT (COALESCE(sa.side, '''') <> '''' AND sa.side = sv.side)), dinv AS (SELECT match_id, round, steam_id, SUM(CASE item WHEN ''Flashbang'' THEN 200 WHEN ''Smoke Grenade'' THEN 300 WHEN ''HE Grenade'' THEN 300 WHEN ''Molotov'' THEN 400 WHEN ''Incendiary Grenade'' THEN 500 WHEN ''Decoy Grenade'' THEN 50 END) AS price FROM death_inventory WHERE match_id IN (SELECT match_id FROM union_set) AND kind = ''util'' GROUP BY match_id, round, steam_id) SELECT :steam_id AS subject_key, '''' AS dim, (SELECT 1.0 * (SELECT COUNT(*) FROM (SELECT DISTINCT fb.match_id, fb.fseq FROM fb JOIN window_set s ON s.match_id = fb.match_id WHERE fb.thrower = :steam_id AND NOT (COALESCE(fb.a_side, '''') <> '''' AND fb.a_side = fb.v_side) AND fb.victim <> '''' AND fb.victim <> fb.thrower AND fb.floor_ok = 1)) / NULLIF((SELECT COUNT(*) FROM utility_events u JOIN window_set s ON s.match_id = u.match_id WHERE u.kind = ''flash'' AND u.thrower = :steam_id), 0)) - (SELECT 1.0 * (SELECT COUNT(*) FROM (SELECT DISTINCT fb.match_id, fb.fseq FROM fb JOIN baseline_set s ON s.match_id = fb.match_id WHERE fb.thrower = :steam_id AND NOT (COALESCE(fb.a_side, '''') <> '''' AND fb.a_side = fb.v_side) AND fb.victim <> '''' AND fb.victim <> fb.thrower AND fb.floor_ok = 1)) / NULLIF((SELECT COUNT(*) FROM utility_events u JOIN baseline_set s ON s.match_id = u.match_id WHERE u.kind = ''flash'' AND u.thrower = :steam_id), 0)) AS value',
 'percent', 'The window flash success rate minus the baseline value for :baseline: flashes that blinded an enemy for 0.3 s or more over the flashes thrown. One row, dim empty; NULL when a set has no flashes.', 'builtin', CURRENT_TIMESTAMP),
('profile_utility_he_damage_per_he', 'Profile HE damage per HE delta vs baseline', '',
 'WITH mine AS ( SELECT ps.match_id AS match_id, ps.won AS won, ps.entry_kills AS entry_kills, ps.entry_deaths AS entry_deaths, ROW_NUMBER() OVER ( ORDER BY (m.patch_version = 0) DESC, m.patch_version DESC, m.extracted_at DESC, m.id DESC ) AS rn FROM player_stats ps JOIN matches m ON m.id = ps.match_id WHERE ps.steam_id = :steam_id AND (:map = ''all'' OR m.map = :map) AND (:side = ''all'' OR ps.side = :side) ), window_set AS ( SELECT match_id, won, entry_kills, entry_deaths FROM mine WHERE rn <= CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END ), baseline_set AS ( SELECT match_id, won, entry_kills, entry_deaths FROM mine WHERE CASE :baseline WHEN ''all_other'' THEN rn > CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END WHEN ''same_map'' THEN rn > CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END WHEN ''previous'' THEN rn > CAST(:window AS INTEGER) AND rn <= 2 * CAST(:window AS INTEGER) ELSE 0 END ), union_set AS (SELECT match_id FROM window_set UNION SELECT match_id FROM baseline_set), k AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.assister, e.weapon, e.headshot, e.assisted_flash, (e.victim <> '''' AND e.attacker = e.victim AND e.weapon = ''World'' AND dc.attacker IS NOT NULL) AS fake, sa.side AS a_side, sv.side AS v_side, ss.side AS s_side FROM events e LEFT JOIN (SELECT DISTINCT match_id, attacker, tick FROM events WHERE match_id IN (SELECT match_id FROM union_set) AND kind = ''player_disconnect'') dc ON dc.match_id = e.match_id AND dc.attacker = e.victim AND dc.tick = e.tick LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim LEFT JOIN round_player_sides ss ON ss.match_id = e.match_id AND ss.round = e.round AND ss.steam_id = e.assister WHERE e.match_id IN (SELECT match_id FROM union_set) AND e.kind = ''kill'' AND e.post_match = 0), ek AS (SELECT * FROM k WHERE attacker <> '''' AND attacker <> victim AND NOT (COALESCE(a_side, '''') <> '''' AND a_side = v_side)), fl AS (SELECT u.match_id AS match_id, u.round AS round, u.seq AS fseq, u.thrower AS thrower, st.side AS t_side, u.tick AS dtick, u.tick + 5000 * COALESCE(NULLIF(m.tick_rate, 0), 64) / 1000.0 AS dend FROM utility_events AS u JOIN matches AS m ON m.id = u.match_id LEFT JOIN round_player_sides AS st ON st.match_id = u.match_id AND st.round = u.round AND st.steam_id = u.thrower WHERE u.match_id IN (SELECT match_id FROM union_set) AND u.kind = ''flash''), bn AS (SELECT e.match_id AS match_id, e.round AS round, e.tick AS tick, e.attacker AS attacker, e.victim AS victim, CASE WHEN json_valid(e.detail_json) THEN COALESCE(CAST(json_extract(e.detail_json, ''$.flashDurationMs'') AS INTEGER), 0) ELSE 0 END AS dur, sa.side AS a_side, sv.side AS v_side FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id IN (SELECT match_id FROM union_set) AND e.kind = ''blind'' AND e.post_match = 0), fb AS (SELECT fl.fseq AS fseq, fl.match_id AS match_id, fl.round AS round, fl.thrower AS thrower, fl.t_side AS t_side, fl.dend AS dend, bn.victim AS victim, bn.tick AS btick, bn.dur AS dur, CASE WHEN bn.dur >= 300 THEN 1 ELSE 0 END AS floor_ok, 4870 AS cap_ms, bn.a_side AS a_side, bn.v_side AS v_side FROM fl JOIN bn ON bn.match_id = fl.match_id AND bn.round = fl.round AND bn.attacker = fl.thrower AND bn.tick >= fl.dtick AND bn.tick <= fl.dend), kk AS (SELECT e.match_id AS match_id, e.round AS round, e.tick AS tick, e.attacker AS attacker, e.victim AS victim, sa.side AS a_side, sv.side AS v_side FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id IN (SELECT match_id FROM union_set) AND e.kind = ''kill'' AND e.post_match = 0 AND e.attacker <> '''' AND e.victim <> '''' AND e.attacker <> e.victim AND NOT (COALESCE(sa.side, '''') <> '''' AND sa.side = sv.side)), dmgu AS (SELECT e.match_id AS match_id, e.round AS round, e.attacker AS attacker, e.victim AS victim, e.weapon AS weapon, e.capped_dmg AS capped_dmg, e.tick AS tick FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id IN (SELECT match_id FROM union_set) AND e.kind = ''damage'' AND e.post_match = 0 AND e.attacker <> '''' AND e.attacker <> e.victim AND NOT (COALESCE(sa.side, '''') <> '''' AND sa.side = sv.side)), dinv AS (SELECT match_id, round, steam_id, SUM(CASE item WHEN ''Flashbang'' THEN 200 WHEN ''Smoke Grenade'' THEN 300 WHEN ''HE Grenade'' THEN 300 WHEN ''Molotov'' THEN 400 WHEN ''Incendiary Grenade'' THEN 500 WHEN ''Decoy Grenade'' THEN 50 END) AS price FROM death_inventory WHERE match_id IN (SELECT match_id FROM union_set) AND kind = ''util'' GROUP BY match_id, round, steam_id) SELECT :steam_id AS subject_key, '''' AS dim, (SELECT 1.0 * (SELECT COALESCE(SUM(ue.damage), 0) FROM utility_events ue JOIN window_set s ON s.match_id = ue.match_id WHERE ue.kind = ''he'' AND ue.thrower = :steam_id) / NULLIF((SELECT COUNT(*) FROM utility_events ue JOIN window_set s ON s.match_id = ue.match_id WHERE ue.kind = ''he'' AND ue.thrower = :steam_id), 0)) - (SELECT 1.0 * (SELECT COALESCE(SUM(ue.damage), 0) FROM utility_events ue JOIN baseline_set s ON s.match_id = ue.match_id WHERE ue.kind = ''he'' AND ue.thrower = :steam_id) / NULLIF((SELECT COUNT(*) FROM utility_events ue JOIN baseline_set s ON s.match_id = ue.match_id WHERE ue.kind = ''he'' AND ue.thrower = :steam_id), 0)) AS value',
 'float1', 'The window HE damage per HE grenade minus the baseline value for :baseline. One row, dim empty; NULL when a set has no HE detonations.', 'builtin', CURRENT_TIMESTAMP),
('profile_style_kill_after_death_share', 'Profile kill after death share delta vs baseline', '',
 'WITH mine AS ( SELECT ps.match_id AS match_id, ps.won AS won, ps.entry_kills AS entry_kills, ps.entry_deaths AS entry_deaths, ROW_NUMBER() OVER ( ORDER BY (m.patch_version = 0) DESC, m.patch_version DESC, m.extracted_at DESC, m.id DESC ) AS rn FROM player_stats ps JOIN matches m ON m.id = ps.match_id WHERE ps.steam_id = :steam_id AND (:map = ''all'' OR m.map = :map) AND (:side = ''all'' OR ps.side = :side) ), window_set AS ( SELECT match_id, won, entry_kills, entry_deaths FROM mine WHERE rn <= CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END ), baseline_set AS ( SELECT match_id, won, entry_kills, entry_deaths FROM mine WHERE CASE :baseline WHEN ''all_other'' THEN rn > CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END WHEN ''same_map'' THEN rn > CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END WHEN ''previous'' THEN rn > CAST(:window AS INTEGER) AND rn <= 2 * CAST(:window AS INTEGER) ELSE 0 END ), union_set AS (SELECT match_id FROM window_set UNION SELECT match_id FROM baseline_set), k AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.assister, e.weapon, e.headshot, e.assisted_flash, (e.victim <> '''' AND e.attacker = e.victim AND e.weapon = ''World'' AND dc.attacker IS NOT NULL) AS fake, sa.side AS a_side, sv.side AS v_side, ss.side AS s_side FROM events e LEFT JOIN (SELECT DISTINCT match_id, attacker, tick FROM events WHERE match_id IN (SELECT match_id FROM union_set) AND kind = ''player_disconnect'') dc ON dc.match_id = e.match_id AND dc.attacker = e.victim AND dc.tick = e.tick LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim LEFT JOIN round_player_sides ss ON ss.match_id = e.match_id AND ss.round = e.round AND ss.steam_id = e.assister WHERE e.match_id IN (SELECT match_id FROM union_set) AND e.kind = ''kill'' AND e.post_match = 0), ek AS (SELECT * FROM k WHERE attacker <> '''' AND attacker <> victim AND NOT (COALESCE(a_side, '''') <> '''' AND a_side = v_side)), ak AS (SELECT * FROM k WHERE assister <> '''' AND assister <> victim AND attacker <> '''' AND attacker <> victim AND fake = 0 AND NOT (COALESCE(a_side, '''') <> '''' AND a_side = v_side) AND NOT (COALESCE(s_side, '''') <> '''' AND s_side = v_side)), spk AS (SELECT match_id, attacker AS steam_id, COUNT(*) AS n FROM ek GROUP BY match_id, attacker), spa AS (SELECT match_id, assister AS steam_id, COUNT(*) AS n FROM ak WHERE assisted_flash = 0 GROUP BY match_id, assister), dmg AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.weapon, e.capped_dmg, e.detail_json, sa.side AS a_side, sv.side AS v_side FROM events e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id IN (SELECT match_id FROM union_set) AND e.kind = ''damage'' AND e.post_match = 0), edmg AS (SELECT * FROM dmg WHERE attacker <> '''' AND attacker <> victim AND NOT (COALESCE(a_side, '''') <> '''' AND a_side = v_side)), spd AS (SELECT match_id, attacker AS steam_id, SUM(capped_dmg) AS n FROM edmg GROUP BY match_id, attacker), fl AS (SELECT u.match_id AS match_id, u.round AS round, u.seq AS fseq, u.thrower AS thrower, st.side AS t_side, u.tick AS dtick, u.tick + 5000 * COALESCE(NULLIF(m.tick_rate, 0), 64) / 1000.0 AS dend FROM utility_events AS u JOIN matches AS m ON m.id = u.match_id LEFT JOIN round_player_sides AS st ON st.match_id = u.match_id AND st.round = u.round AND st.steam_id = u.thrower WHERE u.match_id IN (SELECT match_id FROM union_set) AND u.kind = ''flash''), bn AS (SELECT e.match_id AS match_id, e.round AS round, e.tick AS tick, e.attacker AS attacker, e.victim AS victim, CASE WHEN json_valid(e.detail_json) THEN COALESCE(CAST(json_extract(e.detail_json, ''$.flashDurationMs'') AS INTEGER), 0) ELSE 0 END AS dur, sa.side AS a_side, sv.side AS v_side FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id IN (SELECT match_id FROM union_set) AND e.kind = ''blind'' AND e.post_match = 0), fb AS (SELECT fl.fseq AS fseq, fl.match_id AS match_id, fl.round AS round, fl.thrower AS thrower, fl.t_side AS t_side, fl.dend AS dend, bn.victim AS victim, bn.tick AS btick, bn.dur AS dur, CASE WHEN bn.dur >= 300 THEN 1 ELSE 0 END AS floor_ok, 4870 AS cap_ms, bn.a_side AS a_side, bn.v_side AS v_side FROM fl JOIN bn ON bn.match_id = fl.match_id AND bn.round = fl.round AND bn.attacker = fl.thrower AND bn.tick >= fl.dtick AND bn.tick <= fl.dend), kk AS (SELECT e.match_id AS match_id, e.round AS round, e.tick AS tick, e.attacker AS attacker, e.victim AS victim, sa.side AS a_side, sv.side AS v_side FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id IN (SELECT match_id FROM union_set) AND e.kind = ''kill'' AND e.post_match = 0 AND e.attacker <> '''' AND e.victim <> '''' AND e.attacker <> e.victim AND NOT (COALESCE(sa.side, '''') <> '''' AND sa.side = sv.side)), dmgu AS (SELECT e.match_id AS match_id, e.round AS round, e.attacker AS attacker, e.victim AS victim, e.weapon AS weapon, e.capped_dmg AS capped_dmg, e.tick AS tick FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id IN (SELECT match_id FROM union_set) AND e.kind = ''damage'' AND e.post_match = 0 AND e.attacker <> '''' AND e.attacker <> e.victim AND NOT (COALESCE(sa.side, '''') <> '''' AND sa.side = sv.side)), dinv AS (SELECT match_id, round, steam_id, SUM(CASE item WHEN ''Flashbang'' THEN 200 WHEN ''Smoke Grenade'' THEN 300 WHEN ''HE Grenade'' THEN 300 WHEN ''Molotov'' THEN 400 WHEN ''Incendiary Grenade'' THEN 500 WHEN ''Decoy Grenade'' THEN 50 END) AS price FROM death_inventory WHERE match_id IN (SELECT match_id FROM union_set) AND kind = ''util'' GROUP BY match_id, round, steam_id) SELECT :steam_id AS subject_key, '''' AS dim, (SELECT 1.0 * (SELECT COALESCE(SUM(ps.trade_kills), 0) FROM player_stats ps JOIN window_set s ON s.match_id = ps.match_id WHERE ps.steam_id = :steam_id) / NULLIF((SELECT COALESCE(SUM(x.n), 0) FROM spk x JOIN window_set s ON s.match_id = x.match_id WHERE x.steam_id = :steam_id), 0)) - (SELECT 1.0 * (SELECT COALESCE(SUM(ps.trade_kills), 0) FROM player_stats ps JOIN baseline_set s ON s.match_id = ps.match_id WHERE ps.steam_id = :steam_id) / NULLIF((SELECT COALESCE(SUM(x.n), 0) FROM spk x JOIN baseline_set s ON s.match_id = x.match_id WHERE x.steam_id = :steam_id), 0)) AS value',
 'percent', 'The window kill-after-death share minus the baseline value for :baseline: trade kills over the subject kills of the set. One row, dim empty; NULL when a set has no kills.', 'builtin', CURRENT_TIMESTAMP),
('profile_style_opening_attempt_pct', 'Profile opening attempt rate delta vs baseline', '',
 'WITH mine AS ( SELECT ps.match_id AS match_id, ps.won AS won, ps.entry_kills AS entry_kills, ps.entry_deaths AS entry_deaths, ROW_NUMBER() OVER ( ORDER BY (m.patch_version = 0) DESC, m.patch_version DESC, m.extracted_at DESC, m.id DESC ) AS rn FROM player_stats ps JOIN matches m ON m.id = ps.match_id WHERE ps.steam_id = :steam_id AND (:map = ''all'' OR m.map = :map) AND (:side = ''all'' OR ps.side = :side) ), window_set AS ( SELECT match_id, won, entry_kills, entry_deaths FROM mine WHERE rn <= CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END ), baseline_set AS ( SELECT match_id, won, entry_kills, entry_deaths FROM mine WHERE CASE :baseline WHEN ''all_other'' THEN rn > CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END WHEN ''same_map'' THEN rn > CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END WHEN ''previous'' THEN rn > CAST(:window AS INTEGER) AND rn <= 2 * CAST(:window AS INTEGER) ELSE 0 END ), union_set AS (SELECT match_id FROM window_set UNION SELECT match_id FROM baseline_set), k AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.assister, e.weapon, e.headshot, e.assisted_flash, (e.victim <> '''' AND e.attacker = e.victim AND e.weapon = ''World'' AND dc.attacker IS NOT NULL) AS fake, sa.side AS a_side, sv.side AS v_side, ss.side AS s_side FROM events e LEFT JOIN (SELECT DISTINCT match_id, attacker, tick FROM events WHERE match_id IN (SELECT match_id FROM union_set) AND kind = ''player_disconnect'') dc ON dc.match_id = e.match_id AND dc.attacker = e.victim AND dc.tick = e.tick LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim LEFT JOIN round_player_sides ss ON ss.match_id = e.match_id AND ss.round = e.round AND ss.steam_id = e.assister WHERE e.match_id IN (SELECT match_id FROM union_set) AND e.kind = ''kill'' AND e.post_match = 0), ek AS (SELECT * FROM k WHERE attacker <> '''' AND attacker <> victim AND NOT (COALESCE(a_side, '''') <> '''' AND a_side = v_side)), ak AS (SELECT * FROM k WHERE assister <> '''' AND assister <> victim AND attacker <> '''' AND attacker <> victim AND fake = 0 AND NOT (COALESCE(a_side, '''') <> '''' AND a_side = v_side) AND NOT (COALESCE(s_side, '''') <> '''' AND s_side = v_side)), spk AS (SELECT match_id, attacker AS steam_id, COUNT(*) AS n FROM ek GROUP BY match_id, attacker), spa AS (SELECT match_id, assister AS steam_id, COUNT(*) AS n FROM ak WHERE assisted_flash = 0 GROUP BY match_id, assister), dmg AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.weapon, e.capped_dmg, e.detail_json, sa.side AS a_side, sv.side AS v_side FROM events e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id IN (SELECT match_id FROM union_set) AND e.kind = ''damage'' AND e.post_match = 0), edmg AS (SELECT * FROM dmg WHERE attacker <> '''' AND attacker <> victim AND NOT (COALESCE(a_side, '''') <> '''' AND a_side = v_side)), spd AS (SELECT match_id, attacker AS steam_id, SUM(capped_dmg) AS n FROM edmg GROUP BY match_id, attacker), fl AS (SELECT u.match_id AS match_id, u.round AS round, u.seq AS fseq, u.thrower AS thrower, st.side AS t_side, u.tick AS dtick, u.tick + 5000 * COALESCE(NULLIF(m.tick_rate, 0), 64) / 1000.0 AS dend FROM utility_events AS u JOIN matches AS m ON m.id = u.match_id LEFT JOIN round_player_sides AS st ON st.match_id = u.match_id AND st.round = u.round AND st.steam_id = u.thrower WHERE u.match_id IN (SELECT match_id FROM union_set) AND u.kind = ''flash''), bn AS (SELECT e.match_id AS match_id, e.round AS round, e.tick AS tick, e.attacker AS attacker, e.victim AS victim, CASE WHEN json_valid(e.detail_json) THEN COALESCE(CAST(json_extract(e.detail_json, ''$.flashDurationMs'') AS INTEGER), 0) ELSE 0 END AS dur, sa.side AS a_side, sv.side AS v_side FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id IN (SELECT match_id FROM union_set) AND e.kind = ''blind'' AND e.post_match = 0), fb AS (SELECT fl.fseq AS fseq, fl.match_id AS match_id, fl.round AS round, fl.thrower AS thrower, fl.t_side AS t_side, fl.dend AS dend, bn.victim AS victim, bn.tick AS btick, bn.dur AS dur, CASE WHEN bn.dur >= 300 THEN 1 ELSE 0 END AS floor_ok, 4870 AS cap_ms, bn.a_side AS a_side, bn.v_side AS v_side FROM fl JOIN bn ON bn.match_id = fl.match_id AND bn.round = fl.round AND bn.attacker = fl.thrower AND bn.tick >= fl.dtick AND bn.tick <= fl.dend), kk AS (SELECT e.match_id AS match_id, e.round AS round, e.tick AS tick, e.attacker AS attacker, e.victim AS victim, sa.side AS a_side, sv.side AS v_side FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id IN (SELECT match_id FROM union_set) AND e.kind = ''kill'' AND e.post_match = 0 AND e.attacker <> '''' AND e.victim <> '''' AND e.attacker <> e.victim AND NOT (COALESCE(sa.side, '''') <> '''' AND sa.side = sv.side)), dmgu AS (SELECT e.match_id AS match_id, e.round AS round, e.attacker AS attacker, e.victim AS victim, e.weapon AS weapon, e.capped_dmg AS capped_dmg, e.tick AS tick FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id IN (SELECT match_id FROM union_set) AND e.kind = ''damage'' AND e.post_match = 0 AND e.attacker <> '''' AND e.attacker <> e.victim AND NOT (COALESCE(sa.side, '''') <> '''' AND sa.side = sv.side)), dinv AS (SELECT match_id, round, steam_id, SUM(CASE item WHEN ''Flashbang'' THEN 200 WHEN ''Smoke Grenade'' THEN 300 WHEN ''HE Grenade'' THEN 300 WHEN ''Molotov'' THEN 400 WHEN ''Incendiary Grenade'' THEN 500 WHEN ''Decoy Grenade'' THEN 50 END) AS price FROM death_inventory WHERE match_id IN (SELECT match_id FROM union_set) AND kind = ''util'' GROUP BY match_id, round, steam_id) SELECT :steam_id AS subject_key, '''' AS dim, (SELECT 1.0 * (SELECT COUNT(*) FROM kill_tags kt JOIN window_set s ON s.match_id = kt.match_id WHERE kt.kind = ''opening'' AND kt.a_steam <> '''' AND kt.b_steam <> '''' AND (kt.a_steam = :steam_id OR kt.b_steam = :steam_id)) / NULLIF((SELECT COUNT(*) FROM player_round_stats r JOIN window_set s ON s.match_id = r.match_id WHERE r.steam_id = :steam_id), 0)) - (SELECT 1.0 * (SELECT COUNT(*) FROM kill_tags kt JOIN baseline_set s ON s.match_id = kt.match_id WHERE kt.kind = ''opening'' AND kt.a_steam <> '''' AND kt.b_steam <> '''' AND (kt.a_steam = :steam_id OR kt.b_steam = :steam_id)) / NULLIF((SELECT COUNT(*) FROM player_round_stats r JOIN baseline_set s ON s.match_id = r.match_id WHERE r.steam_id = :steam_id), 0)) AS value',
 'percent', 'The window opening attempts per round minus the baseline value for :baseline, over the rounds of the set. One row, dim empty; NULL when a set has no rounds.', 'builtin', CURRENT_TIMESTAMP),
('profile_utility_self_flashes', 'Profile self-flashes delta vs baseline', '',
 'WITH mine AS ( SELECT ps.match_id AS match_id, ps.won AS won, ps.entry_kills AS entry_kills, ps.entry_deaths AS entry_deaths, ROW_NUMBER() OVER ( ORDER BY (m.patch_version = 0) DESC, m.patch_version DESC, m.extracted_at DESC, m.id DESC ) AS rn FROM player_stats ps JOIN matches m ON m.id = ps.match_id WHERE ps.steam_id = :steam_id AND (:map = ''all'' OR m.map = :map) AND (:side = ''all'' OR ps.side = :side) ), window_set AS ( SELECT match_id, won, entry_kills, entry_deaths FROM mine WHERE rn <= CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END ), baseline_set AS ( SELECT match_id, won, entry_kills, entry_deaths FROM mine WHERE CASE :baseline WHEN ''all_other'' THEN rn > CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END WHEN ''same_map'' THEN rn > CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END WHEN ''previous'' THEN rn > CAST(:window AS INTEGER) AND rn <= 2 * CAST(:window AS INTEGER) ELSE 0 END ), union_set AS (SELECT match_id FROM window_set UNION SELECT match_id FROM baseline_set), k AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.assister, e.weapon, e.headshot, e.assisted_flash, (e.victim <> '''' AND e.attacker = e.victim AND e.weapon = ''World'' AND dc.attacker IS NOT NULL) AS fake, sa.side AS a_side, sv.side AS v_side, ss.side AS s_side FROM events e LEFT JOIN (SELECT DISTINCT match_id, attacker, tick FROM events WHERE match_id IN (SELECT match_id FROM union_set) AND kind = ''player_disconnect'') dc ON dc.match_id = e.match_id AND dc.attacker = e.victim AND dc.tick = e.tick LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim LEFT JOIN round_player_sides ss ON ss.match_id = e.match_id AND ss.round = e.round AND ss.steam_id = e.assister WHERE e.match_id IN (SELECT match_id FROM union_set) AND e.kind = ''kill'' AND e.post_match = 0), ek AS (SELECT * FROM k WHERE attacker <> '''' AND attacker <> victim AND NOT (COALESCE(a_side, '''') <> '''' AND a_side = v_side)), fl AS (SELECT u.match_id AS match_id, u.round AS round, u.seq AS fseq, u.thrower AS thrower, st.side AS t_side, u.tick AS dtick, u.tick + 5000 * COALESCE(NULLIF(m.tick_rate, 0), 64) / 1000.0 AS dend FROM utility_events AS u JOIN matches AS m ON m.id = u.match_id LEFT JOIN round_player_sides AS st ON st.match_id = u.match_id AND st.round = u.round AND st.steam_id = u.thrower WHERE u.match_id IN (SELECT match_id FROM union_set) AND u.kind = ''flash''), bn AS (SELECT e.match_id AS match_id, e.round AS round, e.tick AS tick, e.attacker AS attacker, e.victim AS victim, CASE WHEN json_valid(e.detail_json) THEN COALESCE(CAST(json_extract(e.detail_json, ''$.flashDurationMs'') AS INTEGER), 0) ELSE 0 END AS dur, sa.side AS a_side, sv.side AS v_side FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id IN (SELECT match_id FROM union_set) AND e.kind = ''blind'' AND e.post_match = 0), fb AS (SELECT fl.fseq AS fseq, fl.match_id AS match_id, fl.round AS round, fl.thrower AS thrower, fl.t_side AS t_side, fl.dend AS dend, bn.victim AS victim, bn.tick AS btick, bn.dur AS dur, CASE WHEN bn.dur >= 300 THEN 1 ELSE 0 END AS floor_ok, 4870 AS cap_ms, bn.a_side AS a_side, bn.v_side AS v_side FROM fl JOIN bn ON bn.match_id = fl.match_id AND bn.round = fl.round AND bn.attacker = fl.thrower AND bn.tick >= fl.dtick AND bn.tick <= fl.dend), kk AS (SELECT e.match_id AS match_id, e.round AS round, e.tick AS tick, e.attacker AS attacker, e.victim AS victim, sa.side AS a_side, sv.side AS v_side FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id IN (SELECT match_id FROM union_set) AND e.kind = ''kill'' AND e.post_match = 0 AND e.attacker <> '''' AND e.victim <> '''' AND e.attacker <> e.victim AND NOT (COALESCE(sa.side, '''') <> '''' AND sa.side = sv.side)), dmgu AS (SELECT e.match_id AS match_id, e.round AS round, e.attacker AS attacker, e.victim AS victim, e.weapon AS weapon, e.capped_dmg AS capped_dmg, e.tick AS tick FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id IN (SELECT match_id FROM union_set) AND e.kind = ''damage'' AND e.post_match = 0 AND e.attacker <> '''' AND e.attacker <> e.victim AND NOT (COALESCE(sa.side, '''') <> '''' AND sa.side = sv.side)), dinv AS (SELECT match_id, round, steam_id, SUM(CASE item WHEN ''Flashbang'' THEN 200 WHEN ''Smoke Grenade'' THEN 300 WHEN ''HE Grenade'' THEN 300 WHEN ''Molotov'' THEN 400 WHEN ''Incendiary Grenade'' THEN 500 WHEN ''Decoy Grenade'' THEN 50 END) AS price FROM death_inventory WHERE match_id IN (SELECT match_id FROM union_set) AND kind = ''util'' GROUP BY match_id, round, steam_id) SELECT :steam_id AS subject_key, '''' AS dim, (SELECT CASE WHEN (SELECT COUNT(*) FROM window_set) = 0 THEN NULL ELSE (SELECT COUNT(*) FROM (SELECT DISTINCT fb.match_id, fb.btick FROM fb JOIN window_set s ON s.match_id = fb.match_id WHERE fb.thrower = :steam_id AND fb.victim = fb.thrower)) END) - (SELECT CASE WHEN (SELECT COUNT(*) FROM baseline_set) = 0 THEN NULL ELSE (SELECT COUNT(*) FROM (SELECT DISTINCT fb.match_id, fb.btick FROM fb JOIN baseline_set s ON s.match_id = fb.match_id WHERE fb.thrower = :steam_id AND fb.victim = fb.thrower)) END) AS value',
 'int', 'The window self-flashes minus the baseline count for :baseline. One row, dim empty; NULL when the set has no matches.', 'builtin', CURRENT_TIMESTAMP),
('profile_style_trade_involvement_per_round', 'Profile trade involvement per round delta vs baseline', '',
 'WITH mine AS ( SELECT ps.match_id AS match_id, ps.won AS won, ps.entry_kills AS entry_kills, ps.entry_deaths AS entry_deaths, ROW_NUMBER() OVER ( ORDER BY (m.patch_version = 0) DESC, m.patch_version DESC, m.extracted_at DESC, m.id DESC ) AS rn FROM player_stats ps JOIN matches m ON m.id = ps.match_id WHERE ps.steam_id = :steam_id AND (:map = ''all'' OR m.map = :map) AND (:side = ''all'' OR ps.side = :side) ), window_set AS ( SELECT match_id, won, entry_kills, entry_deaths FROM mine WHERE rn <= CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END ), baseline_set AS ( SELECT match_id, won, entry_kills, entry_deaths FROM mine WHERE CASE :baseline WHEN ''all_other'' THEN rn > CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END WHEN ''same_map'' THEN rn > CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END WHEN ''previous'' THEN rn > CAST(:window AS INTEGER) AND rn <= 2 * CAST(:window AS INTEGER) ELSE 0 END ), union_set AS (SELECT match_id FROM window_set UNION SELECT match_id FROM baseline_set), k AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.assister, e.weapon, e.headshot, e.assisted_flash, (e.victim <> '''' AND e.attacker = e.victim AND e.weapon = ''World'' AND dc.attacker IS NOT NULL) AS fake, sa.side AS a_side, sv.side AS v_side, ss.side AS s_side FROM events e LEFT JOIN (SELECT DISTINCT match_id, attacker, tick FROM events WHERE match_id IN (SELECT match_id FROM union_set) AND kind = ''player_disconnect'') dc ON dc.match_id = e.match_id AND dc.attacker = e.victim AND dc.tick = e.tick LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim LEFT JOIN round_player_sides ss ON ss.match_id = e.match_id AND ss.round = e.round AND ss.steam_id = e.assister WHERE e.match_id IN (SELECT match_id FROM union_set) AND e.kind = ''kill'' AND e.post_match = 0), ek AS (SELECT * FROM k WHERE attacker <> '''' AND attacker <> victim AND NOT (COALESCE(a_side, '''') <> '''' AND a_side = v_side)), ak AS (SELECT * FROM k WHERE assister <> '''' AND assister <> victim AND attacker <> '''' AND attacker <> victim AND fake = 0 AND NOT (COALESCE(a_side, '''') <> '''' AND a_side = v_side) AND NOT (COALESCE(s_side, '''') <> '''' AND s_side = v_side)), spk AS (SELECT match_id, attacker AS steam_id, COUNT(*) AS n FROM ek GROUP BY match_id, attacker), spa AS (SELECT match_id, assister AS steam_id, COUNT(*) AS n FROM ak WHERE assisted_flash = 0 GROUP BY match_id, assister), dmg AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.weapon, e.capped_dmg, e.detail_json, sa.side AS a_side, sv.side AS v_side FROM events e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id IN (SELECT match_id FROM union_set) AND e.kind = ''damage'' AND e.post_match = 0), edmg AS (SELECT * FROM dmg WHERE attacker <> '''' AND attacker <> victim AND NOT (COALESCE(a_side, '''') <> '''' AND a_side = v_side)), spd AS (SELECT match_id, attacker AS steam_id, SUM(capped_dmg) AS n FROM edmg GROUP BY match_id, attacker), fl AS (SELECT u.match_id AS match_id, u.round AS round, u.seq AS fseq, u.thrower AS thrower, st.side AS t_side, u.tick AS dtick, u.tick + 5000 * COALESCE(NULLIF(m.tick_rate, 0), 64) / 1000.0 AS dend FROM utility_events AS u JOIN matches AS m ON m.id = u.match_id LEFT JOIN round_player_sides AS st ON st.match_id = u.match_id AND st.round = u.round AND st.steam_id = u.thrower WHERE u.match_id IN (SELECT match_id FROM union_set) AND u.kind = ''flash''), bn AS (SELECT e.match_id AS match_id, e.round AS round, e.tick AS tick, e.attacker AS attacker, e.victim AS victim, CASE WHEN json_valid(e.detail_json) THEN COALESCE(CAST(json_extract(e.detail_json, ''$.flashDurationMs'') AS INTEGER), 0) ELSE 0 END AS dur, sa.side AS a_side, sv.side AS v_side FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id IN (SELECT match_id FROM union_set) AND e.kind = ''blind'' AND e.post_match = 0), fb AS (SELECT fl.fseq AS fseq, fl.match_id AS match_id, fl.round AS round, fl.thrower AS thrower, fl.t_side AS t_side, fl.dend AS dend, bn.victim AS victim, bn.tick AS btick, bn.dur AS dur, CASE WHEN bn.dur >= 300 THEN 1 ELSE 0 END AS floor_ok, 4870 AS cap_ms, bn.a_side AS a_side, bn.v_side AS v_side FROM fl JOIN bn ON bn.match_id = fl.match_id AND bn.round = fl.round AND bn.attacker = fl.thrower AND bn.tick >= fl.dtick AND bn.tick <= fl.dend), kk AS (SELECT e.match_id AS match_id, e.round AS round, e.tick AS tick, e.attacker AS attacker, e.victim AS victim, sa.side AS a_side, sv.side AS v_side FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id IN (SELECT match_id FROM union_set) AND e.kind = ''kill'' AND e.post_match = 0 AND e.attacker <> '''' AND e.victim <> '''' AND e.attacker <> e.victim AND NOT (COALESCE(sa.side, '''') <> '''' AND sa.side = sv.side)), dmgu AS (SELECT e.match_id AS match_id, e.round AS round, e.attacker AS attacker, e.victim AS victim, e.weapon AS weapon, e.capped_dmg AS capped_dmg, e.tick AS tick FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id IN (SELECT match_id FROM union_set) AND e.kind = ''damage'' AND e.post_match = 0 AND e.attacker <> '''' AND e.attacker <> e.victim AND NOT (COALESCE(sa.side, '''') <> '''' AND sa.side = sv.side)), dinv AS (SELECT match_id, round, steam_id, SUM(CASE item WHEN ''Flashbang'' THEN 200 WHEN ''Smoke Grenade'' THEN 300 WHEN ''HE Grenade'' THEN 300 WHEN ''Molotov'' THEN 400 WHEN ''Incendiary Grenade'' THEN 500 WHEN ''Decoy Grenade'' THEN 50 END) AS price FROM death_inventory WHERE match_id IN (SELECT match_id FROM union_set) AND kind = ''util'' GROUP BY match_id, round, steam_id) SELECT :steam_id AS subject_key, '''' AS dim, (SELECT 1.0 * ((SELECT COALESCE(SUM(ps.trade_kills), 0) FROM player_stats ps JOIN window_set s ON s.match_id = ps.match_id WHERE ps.steam_id = :steam_id) + (SELECT COALESCE(SUM(COALESCE(mto.traded, 0)), 0) FROM player_stats ps JOIN window_set s ON s.match_id = ps.match_id LEFT JOIN match_trade_opps mto ON mto.match_id = ps.match_id AND mto.steam_id = ps.steam_id WHERE ps.steam_id = :steam_id)) / NULLIF((SELECT COUNT(*) FROM player_round_stats r JOIN window_set s ON s.match_id = r.match_id WHERE r.steam_id = :steam_id), 0)) - (SELECT 1.0 * ((SELECT COALESCE(SUM(ps.trade_kills), 0) FROM player_stats ps JOIN baseline_set s ON s.match_id = ps.match_id WHERE ps.steam_id = :steam_id) + (SELECT COALESCE(SUM(COALESCE(mto.traded, 0)), 0) FROM player_stats ps JOIN baseline_set s ON s.match_id = ps.match_id LEFT JOIN match_trade_opps mto ON mto.match_id = ps.match_id AND mto.steam_id = ps.steam_id WHERE ps.steam_id = :steam_id)) / NULLIF((SELECT COUNT(*) FROM player_round_stats r JOIN baseline_set s ON s.match_id = r.match_id WHERE r.steam_id = :steam_id), 0)) AS value',
 'float2', 'The window trade involvement per round minus the baseline value for :baseline: (trade kills + traded deaths) over the rounds of the set. One row, dim empty; NULL when a set has no rounds.', 'builtin', CURRENT_TIMESTAMP),
('profile_utility_unused_utility_per_round', 'Profile unused utility per round delta vs baseline', '',
 'WITH mine AS ( SELECT ps.match_id AS match_id, ps.won AS won, ps.entry_kills AS entry_kills, ps.entry_deaths AS entry_deaths, ROW_NUMBER() OVER ( ORDER BY (m.patch_version = 0) DESC, m.patch_version DESC, m.extracted_at DESC, m.id DESC ) AS rn FROM player_stats ps JOIN matches m ON m.id = ps.match_id WHERE ps.steam_id = :steam_id AND (:map = ''all'' OR m.map = :map) AND (:side = ''all'' OR ps.side = :side) ), window_set AS ( SELECT match_id, won, entry_kills, entry_deaths FROM mine WHERE rn <= CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END ), baseline_set AS ( SELECT match_id, won, entry_kills, entry_deaths FROM mine WHERE CASE :baseline WHEN ''all_other'' THEN rn > CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END WHEN ''same_map'' THEN rn > CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END WHEN ''previous'' THEN rn > CAST(:window AS INTEGER) AND rn <= 2 * CAST(:window AS INTEGER) ELSE 0 END ), union_set AS (SELECT match_id FROM window_set UNION SELECT match_id FROM baseline_set), k AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.assister, e.weapon, e.headshot, e.assisted_flash, (e.victim <> '''' AND e.attacker = e.victim AND e.weapon = ''World'' AND dc.attacker IS NOT NULL) AS fake, sa.side AS a_side, sv.side AS v_side, ss.side AS s_side FROM events e LEFT JOIN (SELECT DISTINCT match_id, attacker, tick FROM events WHERE match_id IN (SELECT match_id FROM union_set) AND kind = ''player_disconnect'') dc ON dc.match_id = e.match_id AND dc.attacker = e.victim AND dc.tick = e.tick LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim LEFT JOIN round_player_sides ss ON ss.match_id = e.match_id AND ss.round = e.round AND ss.steam_id = e.assister WHERE e.match_id IN (SELECT match_id FROM union_set) AND e.kind = ''kill'' AND e.post_match = 0), ek AS (SELECT * FROM k WHERE attacker <> '''' AND attacker <> victim AND NOT (COALESCE(a_side, '''') <> '''' AND a_side = v_side)), fl AS (SELECT u.match_id AS match_id, u.round AS round, u.seq AS fseq, u.thrower AS thrower, st.side AS t_side, u.tick AS dtick, u.tick + 5000 * COALESCE(NULLIF(m.tick_rate, 0), 64) / 1000.0 AS dend FROM utility_events AS u JOIN matches AS m ON m.id = u.match_id LEFT JOIN round_player_sides AS st ON st.match_id = u.match_id AND st.round = u.round AND st.steam_id = u.thrower WHERE u.match_id IN (SELECT match_id FROM union_set) AND u.kind = ''flash''), bn AS (SELECT e.match_id AS match_id, e.round AS round, e.tick AS tick, e.attacker AS attacker, e.victim AS victim, CASE WHEN json_valid(e.detail_json) THEN COALESCE(CAST(json_extract(e.detail_json, ''$.flashDurationMs'') AS INTEGER), 0) ELSE 0 END AS dur, sa.side AS a_side, sv.side AS v_side FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id IN (SELECT match_id FROM union_set) AND e.kind = ''blind'' AND e.post_match = 0), fb AS (SELECT fl.fseq AS fseq, fl.match_id AS match_id, fl.round AS round, fl.thrower AS thrower, fl.t_side AS t_side, fl.dend AS dend, bn.victim AS victim, bn.tick AS btick, bn.dur AS dur, CASE WHEN bn.dur >= 300 THEN 1 ELSE 0 END AS floor_ok, 4870 AS cap_ms, bn.a_side AS a_side, bn.v_side AS v_side FROM fl JOIN bn ON bn.match_id = fl.match_id AND bn.round = fl.round AND bn.attacker = fl.thrower AND bn.tick >= fl.dtick AND bn.tick <= fl.dend), kk AS (SELECT e.match_id AS match_id, e.round AS round, e.tick AS tick, e.attacker AS attacker, e.victim AS victim, sa.side AS a_side, sv.side AS v_side FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id IN (SELECT match_id FROM union_set) AND e.kind = ''kill'' AND e.post_match = 0 AND e.attacker <> '''' AND e.victim <> '''' AND e.attacker <> e.victim AND NOT (COALESCE(sa.side, '''') <> '''' AND sa.side = sv.side)), dmgu AS (SELECT e.match_id AS match_id, e.round AS round, e.attacker AS attacker, e.victim AS victim, e.weapon AS weapon, e.capped_dmg AS capped_dmg, e.tick AS tick FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id IN (SELECT match_id FROM union_set) AND e.kind = ''damage'' AND e.post_match = 0 AND e.attacker <> '''' AND e.attacker <> e.victim AND NOT (COALESCE(sa.side, '''') <> '''' AND sa.side = sv.side)), dinv AS (SELECT match_id, round, steam_id, SUM(CASE item WHEN ''Flashbang'' THEN 200 WHEN ''Smoke Grenade'' THEN 300 WHEN ''HE Grenade'' THEN 300 WHEN ''Molotov'' THEN 400 WHEN ''Incendiary Grenade'' THEN 500 WHEN ''Decoy Grenade'' THEN 50 END) AS price FROM death_inventory WHERE match_id IN (SELECT match_id FROM union_set) AND kind = ''util'' GROUP BY match_id, round, steam_id) SELECT :steam_id AS subject_key, '''' AS dim, (SELECT 1.0 * (SELECT COALESCE(SUM(COALESCE(dp.price, 0)), 0) FROM k JOIN window_set s ON s.match_id = k.match_id LEFT JOIN dinv dp ON dp.match_id = k.match_id AND dp.round = k.round AND dp.steam_id = k.victim WHERE k.victim = :steam_id) / NULLIF((SELECT COUNT(*) FROM player_round_stats r JOIN window_set s ON s.match_id = r.match_id WHERE r.steam_id = :steam_id), 0)) - (SELECT 1.0 * (SELECT COALESCE(SUM(COALESCE(dp.price, 0)), 0) FROM k JOIN baseline_set s ON s.match_id = k.match_id LEFT JOIN dinv dp ON dp.match_id = k.match_id AND dp.round = k.round AND dp.steam_id = k.victim WHERE k.victim = :steam_id) / NULLIF((SELECT COUNT(*) FROM player_round_stats r JOIN baseline_set s ON s.match_id = r.match_id WHERE r.steam_id = :steam_id), 0)) AS value',
 'currency', 'The window unused utility value at death per round minus the baseline value for :baseline. One row, dim empty; NULL when a set has no rounds.', 'builtin', CURRENT_TIMESTAMP),
('profile_utility_utility_damage_per_round', 'Profile utility damage per round delta vs baseline', '',
 'WITH mine AS ( SELECT ps.match_id AS match_id, ps.won AS won, ps.entry_kills AS entry_kills, ps.entry_deaths AS entry_deaths, ROW_NUMBER() OVER ( ORDER BY (m.patch_version = 0) DESC, m.patch_version DESC, m.extracted_at DESC, m.id DESC ) AS rn FROM player_stats ps JOIN matches m ON m.id = ps.match_id WHERE ps.steam_id = :steam_id AND (:map = ''all'' OR m.map = :map) AND (:side = ''all'' OR ps.side = :side) ), window_set AS ( SELECT match_id, won, entry_kills, entry_deaths FROM mine WHERE rn <= CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END ), baseline_set AS ( SELECT match_id, won, entry_kills, entry_deaths FROM mine WHERE CASE :baseline WHEN ''all_other'' THEN rn > CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END WHEN ''same_map'' THEN rn > CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END WHEN ''previous'' THEN rn > CAST(:window AS INTEGER) AND rn <= 2 * CAST(:window AS INTEGER) ELSE 0 END ), union_set AS (SELECT match_id FROM window_set UNION SELECT match_id FROM baseline_set), k AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.assister, e.weapon, e.headshot, e.assisted_flash, (e.victim <> '''' AND e.attacker = e.victim AND e.weapon = ''World'' AND dc.attacker IS NOT NULL) AS fake, sa.side AS a_side, sv.side AS v_side, ss.side AS s_side FROM events e LEFT JOIN (SELECT DISTINCT match_id, attacker, tick FROM events WHERE match_id IN (SELECT match_id FROM union_set) AND kind = ''player_disconnect'') dc ON dc.match_id = e.match_id AND dc.attacker = e.victim AND dc.tick = e.tick LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim LEFT JOIN round_player_sides ss ON ss.match_id = e.match_id AND ss.round = e.round AND ss.steam_id = e.assister WHERE e.match_id IN (SELECT match_id FROM union_set) AND e.kind = ''kill'' AND e.post_match = 0), ek AS (SELECT * FROM k WHERE attacker <> '''' AND attacker <> victim AND NOT (COALESCE(a_side, '''') <> '''' AND a_side = v_side)), fl AS (SELECT u.match_id AS match_id, u.round AS round, u.seq AS fseq, u.thrower AS thrower, st.side AS t_side, u.tick AS dtick, u.tick + 5000 * COALESCE(NULLIF(m.tick_rate, 0), 64) / 1000.0 AS dend FROM utility_events AS u JOIN matches AS m ON m.id = u.match_id LEFT JOIN round_player_sides AS st ON st.match_id = u.match_id AND st.round = u.round AND st.steam_id = u.thrower WHERE u.match_id IN (SELECT match_id FROM union_set) AND u.kind = ''flash''), bn AS (SELECT e.match_id AS match_id, e.round AS round, e.tick AS tick, e.attacker AS attacker, e.victim AS victim, CASE WHEN json_valid(e.detail_json) THEN COALESCE(CAST(json_extract(e.detail_json, ''$.flashDurationMs'') AS INTEGER), 0) ELSE 0 END AS dur, sa.side AS a_side, sv.side AS v_side FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id IN (SELECT match_id FROM union_set) AND e.kind = ''blind'' AND e.post_match = 0), fb AS (SELECT fl.fseq AS fseq, fl.match_id AS match_id, fl.round AS round, fl.thrower AS thrower, fl.t_side AS t_side, fl.dend AS dend, bn.victim AS victim, bn.tick AS btick, bn.dur AS dur, CASE WHEN bn.dur >= 300 THEN 1 ELSE 0 END AS floor_ok, 4870 AS cap_ms, bn.a_side AS a_side, bn.v_side AS v_side FROM fl JOIN bn ON bn.match_id = fl.match_id AND bn.round = fl.round AND bn.attacker = fl.thrower AND bn.tick >= fl.dtick AND bn.tick <= fl.dend), kk AS (SELECT e.match_id AS match_id, e.round AS round, e.tick AS tick, e.attacker AS attacker, e.victim AS victim, sa.side AS a_side, sv.side AS v_side FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id IN (SELECT match_id FROM union_set) AND e.kind = ''kill'' AND e.post_match = 0 AND e.attacker <> '''' AND e.victim <> '''' AND e.attacker <> e.victim AND NOT (COALESCE(sa.side, '''') <> '''' AND sa.side = sv.side)), dmgu AS (SELECT e.match_id AS match_id, e.round AS round, e.attacker AS attacker, e.victim AS victim, e.weapon AS weapon, e.capped_dmg AS capped_dmg, e.tick AS tick FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id IN (SELECT match_id FROM union_set) AND e.kind = ''damage'' AND e.post_match = 0 AND e.attacker <> '''' AND e.attacker <> e.victim AND NOT (COALESCE(sa.side, '''') <> '''' AND sa.side = sv.side)), dinv AS (SELECT match_id, round, steam_id, SUM(CASE item WHEN ''Flashbang'' THEN 200 WHEN ''Smoke Grenade'' THEN 300 WHEN ''HE Grenade'' THEN 300 WHEN ''Molotov'' THEN 400 WHEN ''Incendiary Grenade'' THEN 500 WHEN ''Decoy Grenade'' THEN 50 END) AS price FROM death_inventory WHERE match_id IN (SELECT match_id FROM union_set) AND kind = ''util'' GROUP BY match_id, round, steam_id) SELECT :steam_id AS subject_key, '''' AS dim, (SELECT 1.0 * ((SELECT COALESCE(SUM(ue.damage), 0) FROM utility_events ue JOIN window_set s ON s.match_id = ue.match_id WHERE ue.kind IN (''he'', ''molotov'') AND ue.thrower = :steam_id) + (SELECT COALESCE(SUM(d.capped_dmg), 0) FROM utility_events ue JOIN window_set s ON s.match_id = ue.match_id JOIN dmgu d ON d.match_id = ue.match_id AND d.round = ue.round AND d.attacker = ue.thrower AND d.tick >= ue.throw_tick AND d.tick < ue.tick AND ue.throw_tick > 0 WHERE ue.thrower = :steam_id AND ((ue.kind = ''he'' AND d.weapon = ''HE Grenade'') OR (ue.kind = ''molotov'' AND d.weapon IN (''Molotov'', ''Incendiary Grenade'')) OR (ue.kind = ''flash'' AND d.weapon = ''Flashbang'') OR (ue.kind = ''smoke'' AND d.weapon = ''Smoke Grenade'') OR (ue.kind = ''decoy'' AND d.weapon = ''Decoy Grenade'')))) / NULLIF((SELECT COUNT(*) FROM player_round_stats r JOIN window_set s ON s.match_id = r.match_id WHERE r.steam_id = :steam_id), 0)) - (SELECT 1.0 * ((SELECT COALESCE(SUM(ue.damage), 0) FROM utility_events ue JOIN baseline_set s ON s.match_id = ue.match_id WHERE ue.kind IN (''he'', ''molotov'') AND ue.thrower = :steam_id) + (SELECT COALESCE(SUM(d.capped_dmg), 0) FROM utility_events ue JOIN baseline_set s ON s.match_id = ue.match_id JOIN dmgu d ON d.match_id = ue.match_id AND d.round = ue.round AND d.attacker = ue.thrower AND d.tick >= ue.throw_tick AND d.tick < ue.tick AND ue.throw_tick > 0 WHERE ue.thrower = :steam_id AND ((ue.kind = ''he'' AND d.weapon = ''HE Grenade'') OR (ue.kind = ''molotov'' AND d.weapon IN (''Molotov'', ''Incendiary Grenade'')) OR (ue.kind = ''flash'' AND d.weapon = ''Flashbang'') OR (ue.kind = ''smoke'' AND d.weapon = ''Smoke Grenade'') OR (ue.kind = ''decoy'' AND d.weapon = ''Decoy Grenade'')))) / NULLIF((SELECT COUNT(*) FROM player_round_stats r JOIN baseline_set s ON s.match_id = r.match_id WHERE r.steam_id = :steam_id), 0)) AS value',
 'float1', 'The window utility damage per round minus the baseline value for :baseline. One row, dim empty; NULL when a set has no rounds.', 'builtin', CURRENT_TIMESTAMP),
('profile_style_utility_enabled_kill_share', 'Profile utility enabled kill share delta vs baseline', '',
 'WITH mine AS ( SELECT ps.match_id AS match_id, ps.won AS won, ps.entry_kills AS entry_kills, ps.entry_deaths AS entry_deaths, ROW_NUMBER() OVER ( ORDER BY (m.patch_version = 0) DESC, m.patch_version DESC, m.extracted_at DESC, m.id DESC ) AS rn FROM player_stats ps JOIN matches m ON m.id = ps.match_id WHERE ps.steam_id = :steam_id AND (:map = ''all'' OR m.map = :map) AND (:side = ''all'' OR ps.side = :side) ), window_set AS ( SELECT match_id, won, entry_kills, entry_deaths FROM mine WHERE rn <= CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END ), baseline_set AS ( SELECT match_id, won, entry_kills, entry_deaths FROM mine WHERE CASE :baseline WHEN ''all_other'' THEN rn > CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END WHEN ''same_map'' THEN rn > CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END WHEN ''previous'' THEN rn > CAST(:window AS INTEGER) AND rn <= 2 * CAST(:window AS INTEGER) ELSE 0 END ), union_set AS (SELECT match_id FROM window_set UNION SELECT match_id FROM baseline_set), k AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.assister, e.weapon, e.headshot, e.assisted_flash, (e.victim <> '''' AND e.attacker = e.victim AND e.weapon = ''World'' AND dc.attacker IS NOT NULL) AS fake, sa.side AS a_side, sv.side AS v_side, ss.side AS s_side FROM events e LEFT JOIN (SELECT DISTINCT match_id, attacker, tick FROM events WHERE match_id IN (SELECT match_id FROM union_set) AND kind = ''player_disconnect'') dc ON dc.match_id = e.match_id AND dc.attacker = e.victim AND dc.tick = e.tick LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim LEFT JOIN round_player_sides ss ON ss.match_id = e.match_id AND ss.round = e.round AND ss.steam_id = e.assister WHERE e.match_id IN (SELECT match_id FROM union_set) AND e.kind = ''kill'' AND e.post_match = 0), ek AS (SELECT * FROM k WHERE attacker <> '''' AND attacker <> victim AND NOT (COALESCE(a_side, '''') <> '''' AND a_side = v_side)), ak AS (SELECT * FROM k WHERE assister <> '''' AND assister <> victim AND attacker <> '''' AND attacker <> victim AND fake = 0 AND NOT (COALESCE(a_side, '''') <> '''' AND a_side = v_side) AND NOT (COALESCE(s_side, '''') <> '''' AND s_side = v_side)), spk AS (SELECT match_id, attacker AS steam_id, COUNT(*) AS n FROM ek GROUP BY match_id, attacker), spa AS (SELECT match_id, assister AS steam_id, COUNT(*) AS n FROM ak WHERE assisted_flash = 0 GROUP BY match_id, assister), dmg AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.weapon, e.capped_dmg, e.detail_json, sa.side AS a_side, sv.side AS v_side FROM events e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id IN (SELECT match_id FROM union_set) AND e.kind = ''damage'' AND e.post_match = 0), edmg AS (SELECT * FROM dmg WHERE attacker <> '''' AND attacker <> victim AND NOT (COALESCE(a_side, '''') <> '''' AND a_side = v_side)), spd AS (SELECT match_id, attacker AS steam_id, SUM(capped_dmg) AS n FROM edmg GROUP BY match_id, attacker), fl AS (SELECT u.match_id AS match_id, u.round AS round, u.seq AS fseq, u.thrower AS thrower, st.side AS t_side, u.tick AS dtick, u.tick + 5000 * COALESCE(NULLIF(m.tick_rate, 0), 64) / 1000.0 AS dend FROM utility_events AS u JOIN matches AS m ON m.id = u.match_id LEFT JOIN round_player_sides AS st ON st.match_id = u.match_id AND st.round = u.round AND st.steam_id = u.thrower WHERE u.match_id IN (SELECT match_id FROM union_set) AND u.kind = ''flash''), bn AS (SELECT e.match_id AS match_id, e.round AS round, e.tick AS tick, e.attacker AS attacker, e.victim AS victim, CASE WHEN json_valid(e.detail_json) THEN COALESCE(CAST(json_extract(e.detail_json, ''$.flashDurationMs'') AS INTEGER), 0) ELSE 0 END AS dur, sa.side AS a_side, sv.side AS v_side FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id IN (SELECT match_id FROM union_set) AND e.kind = ''blind'' AND e.post_match = 0), fb AS (SELECT fl.fseq AS fseq, fl.match_id AS match_id, fl.round AS round, fl.thrower AS thrower, fl.t_side AS t_side, fl.dend AS dend, bn.victim AS victim, bn.tick AS btick, bn.dur AS dur, CASE WHEN bn.dur >= 300 THEN 1 ELSE 0 END AS floor_ok, 4870 AS cap_ms, bn.a_side AS a_side, bn.v_side AS v_side FROM fl JOIN bn ON bn.match_id = fl.match_id AND bn.round = fl.round AND bn.attacker = fl.thrower AND bn.tick >= fl.dtick AND bn.tick <= fl.dend), kk AS (SELECT e.match_id AS match_id, e.round AS round, e.tick AS tick, e.attacker AS attacker, e.victim AS victim, sa.side AS a_side, sv.side AS v_side FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id IN (SELECT match_id FROM union_set) AND e.kind = ''kill'' AND e.post_match = 0 AND e.attacker <> '''' AND e.victim <> '''' AND e.attacker <> e.victim AND NOT (COALESCE(sa.side, '''') <> '''' AND sa.side = sv.side)), dmgu AS (SELECT e.match_id AS match_id, e.round AS round, e.attacker AS attacker, e.victim AS victim, e.weapon AS weapon, e.capped_dmg AS capped_dmg, e.tick AS tick FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id IN (SELECT match_id FROM union_set) AND e.kind = ''damage'' AND e.post_match = 0 AND e.attacker <> '''' AND e.attacker <> e.victim AND NOT (COALESCE(sa.side, '''') <> '''' AND sa.side = sv.side)), dinv AS (SELECT match_id, round, steam_id, SUM(CASE item WHEN ''Flashbang'' THEN 200 WHEN ''Smoke Grenade'' THEN 300 WHEN ''HE Grenade'' THEN 300 WHEN ''Molotov'' THEN 400 WHEN ''Incendiary Grenade'' THEN 500 WHEN ''Decoy Grenade'' THEN 50 END) AS price FROM death_inventory WHERE match_id IN (SELECT match_id FROM union_set) AND kind = ''util'' GROUP BY match_id, round, steam_id) SELECT :steam_id AS subject_key, '''' AS dim, (SELECT 1.0 * ((SELECT COUNT(*) FROM (SELECT DISTINCT fb.match_id, kk.tick, kk.victim FROM fb JOIN kk ON kk.match_id = fb.match_id AND kk.round = fb.round AND kk.victim = fb.victim AND kk.attacker <> fb.thrower AND kk.a_side = fb.t_side AND kk.tick >= fb.btick AND kk.tick <= fb.dend JOIN window_set s ON s.match_id = fb.match_id WHERE fb.thrower = :steam_id AND COALESCE(fb.t_side, '''') <> '''' AND NOT (COALESCE(fb.a_side, '''') <> '''' AND fb.a_side = fb.v_side) AND fb.victim <> '''' AND fb.victim <> fb.thrower)) + (SELECT COUNT(*) FROM (SELECT DISTINCT fb.match_id, kk.tick, kk.victim FROM fb JOIN kk ON kk.match_id = fb.match_id AND kk.round = fb.round AND kk.attacker = fb.thrower AND kk.victim = fb.victim AND kk.tick >= fb.btick AND kk.tick <= fb.dend JOIN window_set s ON s.match_id = fb.match_id WHERE fb.thrower = :steam_id AND NOT (COALESCE(fb.a_side, '''') <> '''' AND fb.a_side = fb.v_side) AND fb.victim <> '''' AND fb.victim <> fb.thrower))) / NULLIF((SELECT COALESCE(SUM(COALESCE(x.n, 0)), 0) FROM player_stats me JOIN window_set s ON s.match_id = me.match_id JOIN player_stats t ON t.match_id = me.match_id AND t.team = me.team AND me.team <> '''' LEFT JOIN spk x ON x.match_id = t.match_id AND x.steam_id = t.steam_id WHERE me.steam_id = :steam_id), 0)) - (SELECT 1.0 * ((SELECT COUNT(*) FROM (SELECT DISTINCT fb.match_id, kk.tick, kk.victim FROM fb JOIN kk ON kk.match_id = fb.match_id AND kk.round = fb.round AND kk.victim = fb.victim AND kk.attacker <> fb.thrower AND kk.a_side = fb.t_side AND kk.tick >= fb.btick AND kk.tick <= fb.dend JOIN baseline_set s ON s.match_id = fb.match_id WHERE fb.thrower = :steam_id AND COALESCE(fb.t_side, '''') <> '''' AND NOT (COALESCE(fb.a_side, '''') <> '''' AND fb.a_side = fb.v_side) AND fb.victim <> '''' AND fb.victim <> fb.thrower)) + (SELECT COUNT(*) FROM (SELECT DISTINCT fb.match_id, kk.tick, kk.victim FROM fb JOIN kk ON kk.match_id = fb.match_id AND kk.round = fb.round AND kk.attacker = fb.thrower AND kk.victim = fb.victim AND kk.tick >= fb.btick AND kk.tick <= fb.dend JOIN baseline_set s ON s.match_id = fb.match_id WHERE fb.thrower = :steam_id AND NOT (COALESCE(fb.a_side, '''') <> '''' AND fb.a_side = fb.v_side) AND fb.victim <> '''' AND fb.victim <> fb.thrower))) / NULLIF((SELECT COALESCE(SUM(COALESCE(x.n, 0)), 0) FROM player_stats me JOIN baseline_set s ON s.match_id = me.match_id JOIN player_stats t ON t.match_id = me.match_id AND t.team = me.team AND me.team <> '''' LEFT JOIN spk x ON x.match_id = t.match_id AND x.steam_id = t.steam_id WHERE me.steam_id = :steam_id), 0)) AS value',
 'percent', 'The window utility-enabled kill share minus the baseline value for :baseline: (flash assists + blind kills) over the team kills of the set. One row, dim empty; NULL when a set has no team kills.', 'builtin', CURRENT_TIMESTAMP);

-- The P1 set-form cells as metrics (LAZY-METRICS-PLAN phase 4, step 9): the
-- window-minus-baseline statement of each cell, the same SQL the live path
-- ran before its removal, under a new name (the career_* builtins are the
-- window-free values). All five live binds. Never swept: they compute on read.
INSERT OR IGNORE INTO metrics (name, title, short_name, expr, format, doc, origin, created_at) VALUES
('profile_kpr_delta', 'Profile kills per round delta vs baseline', '',
 'WITH mine AS (
	SELECT ps.match_id AS match_id, ps.won AS won,
		ps.entry_kills AS entry_kills, ps.entry_deaths AS entry_deaths,
		ROW_NUMBER() OVER (
			ORDER BY (m.patch_version = 0) DESC, m.patch_version DESC,
				m.extracted_at DESC, m.id DESC
		) AS rn
	FROM player_stats ps
	JOIN matches m ON m.id = ps.match_id
	WHERE ps.steam_id = :steam_id
		AND (:map = ''all'' OR m.map = :map)
		AND (:side = ''all'' OR ps.side = :side)
),
window_set AS (
	SELECT match_id, won, entry_kills, entry_deaths FROM mine
	WHERE rn <= CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END
),
baseline_set AS (
	SELECT match_id, won, entry_kills, entry_deaths FROM mine
	WHERE CASE :baseline
		WHEN ''all_other'' THEN rn > CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END
		WHEN ''same_map'' THEN rn > CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END
		WHEN ''previous'' THEN rn > CAST(:window AS INTEGER) AND rn <= 2 * CAST(:window AS INTEGER)
		ELSE 0 END
),
union_set AS (SELECT match_id FROM window_set UNION SELECT match_id FROM baseline_set),
k AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.assister, e.weapon, e.headshot, e.assisted_flash, (e.victim <> '''' AND e.attacker = e.victim AND e.weapon = ''World'' AND dc.attacker IS NOT NULL) AS fake, sa.side AS a_side, sv.side AS v_side, ss.side AS s_side FROM events e LEFT JOIN (SELECT DISTINCT match_id, attacker, tick FROM events WHERE match_id IN (SELECT match_id FROM union_set) AND kind = ''player_disconnect'') dc ON dc.match_id = e.match_id AND dc.attacker = e.victim AND dc.tick = e.tick LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim LEFT JOIN round_player_sides ss ON ss.match_id = e.match_id AND ss.round = e.round AND ss.steam_id = e.assister WHERE e.match_id IN (SELECT match_id FROM union_set) AND e.kind = ''kill'' AND e.post_match = 0), ek AS (SELECT * FROM k WHERE attacker <> '''' AND attacker <> victim AND NOT (COALESCE(a_side, '''') <> '''' AND a_side = v_side))
SELECT :steam_id AS subject_key, '''' AS dim,
	(SELECT 1.0 * (SELECT COUNT(*) FROM ek r JOIN window_set s ON s.match_id = r.match_id WHERE r.attacker = :steam_id) / NULLIF((SELECT COUNT(*) FROM player_round_stats r JOIN window_set s ON s.match_id = r.match_id WHERE r.steam_id = :steam_id), 0))
	- (SELECT 1.0 * (SELECT COUNT(*) FROM ek r JOIN baseline_set s ON s.match_id = r.match_id WHERE r.attacker = :steam_id) / NULLIF((SELECT COUNT(*) FROM player_round_stats r JOIN baseline_set s ON s.match_id = r.match_id WHERE r.steam_id = :steam_id), 0)) AS value',
 'float2', 'The window kills per round minus the baseline''s for :baseline, pooled over the rounds of each set. One row; NULL when a set has no rounds. Computes on read.', 'builtin', CURRENT_TIMESTAMP),
('profile_dpr_delta', 'Profile deaths per round delta vs baseline', '',
 'WITH mine AS (
	SELECT ps.match_id AS match_id, ps.won AS won,
		ps.entry_kills AS entry_kills, ps.entry_deaths AS entry_deaths,
		ROW_NUMBER() OVER (
			ORDER BY (m.patch_version = 0) DESC, m.patch_version DESC,
				m.extracted_at DESC, m.id DESC
		) AS rn
	FROM player_stats ps
	JOIN matches m ON m.id = ps.match_id
	WHERE ps.steam_id = :steam_id
		AND (:map = ''all'' OR m.map = :map)
		AND (:side = ''all'' OR ps.side = :side)
),
window_set AS (
	SELECT match_id, won, entry_kills, entry_deaths FROM mine
	WHERE rn <= CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END
),
baseline_set AS (
	SELECT match_id, won, entry_kills, entry_deaths FROM mine
	WHERE CASE :baseline
		WHEN ''all_other'' THEN rn > CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END
		WHEN ''same_map'' THEN rn > CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END
		WHEN ''previous'' THEN rn > CAST(:window AS INTEGER) AND rn <= 2 * CAST(:window AS INTEGER)
		ELSE 0 END
),
union_set AS (SELECT match_id FROM window_set UNION SELECT match_id FROM baseline_set),
k AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.assister, e.weapon, e.headshot, e.assisted_flash, (e.victim <> '''' AND e.attacker = e.victim AND e.weapon = ''World'' AND dc.attacker IS NOT NULL) AS fake, sa.side AS a_side, sv.side AS v_side, ss.side AS s_side FROM events e LEFT JOIN (SELECT DISTINCT match_id, attacker, tick FROM events WHERE match_id IN (SELECT match_id FROM union_set) AND kind = ''player_disconnect'') dc ON dc.match_id = e.match_id AND dc.attacker = e.victim AND dc.tick = e.tick LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim LEFT JOIN round_player_sides ss ON ss.match_id = e.match_id AND ss.round = e.round AND ss.steam_id = e.assister WHERE e.match_id IN (SELECT match_id FROM union_set) AND e.kind = ''kill'' AND e.post_match = 0), ek AS (SELECT * FROM k WHERE attacker <> '''' AND attacker <> victim AND NOT (COALESCE(a_side, '''') <> '''' AND a_side = v_side))
SELECT :steam_id AS subject_key, '''' AS dim,
	(SELECT 1.0 * (SELECT COUNT(*) FROM k r JOIN window_set s ON s.match_id = r.match_id WHERE r.victim = :steam_id) / NULLIF((SELECT COUNT(*) FROM player_round_stats r JOIN window_set s ON s.match_id = r.match_id WHERE r.steam_id = :steam_id), 0))
	- (SELECT 1.0 * (SELECT COUNT(*) FROM k r JOIN baseline_set s ON s.match_id = r.match_id WHERE r.victim = :steam_id) / NULLIF((SELECT COUNT(*) FROM player_round_stats r JOIN baseline_set s ON s.match_id = r.match_id WHERE r.steam_id = :steam_id), 0)) AS value',
 'float2', 'The window deaths per round minus the baseline''s for :baseline, pooled over the rounds of each set. One row; NULL when a set has no rounds. Computes on read.', 'builtin', CURRENT_TIMESTAMP),
('profile_kd_delta', 'Profile kill/death delta vs baseline', '',
 'WITH mine AS (
	SELECT ps.match_id AS match_id, ps.won AS won,
		ps.entry_kills AS entry_kills, ps.entry_deaths AS entry_deaths,
		ROW_NUMBER() OVER (
			ORDER BY (m.patch_version = 0) DESC, m.patch_version DESC,
				m.extracted_at DESC, m.id DESC
		) AS rn
	FROM player_stats ps
	JOIN matches m ON m.id = ps.match_id
	WHERE ps.steam_id = :steam_id
		AND (:map = ''all'' OR m.map = :map)
		AND (:side = ''all'' OR ps.side = :side)
),
window_set AS (
	SELECT match_id, won, entry_kills, entry_deaths FROM mine
	WHERE rn <= CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END
),
baseline_set AS (
	SELECT match_id, won, entry_kills, entry_deaths FROM mine
	WHERE CASE :baseline
		WHEN ''all_other'' THEN rn > CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END
		WHEN ''same_map'' THEN rn > CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END
		WHEN ''previous'' THEN rn > CAST(:window AS INTEGER) AND rn <= 2 * CAST(:window AS INTEGER)
		ELSE 0 END
),
union_set AS (SELECT match_id FROM window_set UNION SELECT match_id FROM baseline_set),
k AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.assister, e.weapon, e.headshot, e.assisted_flash, (e.victim <> '''' AND e.attacker = e.victim AND e.weapon = ''World'' AND dc.attacker IS NOT NULL) AS fake, sa.side AS a_side, sv.side AS v_side, ss.side AS s_side FROM events e LEFT JOIN (SELECT DISTINCT match_id, attacker, tick FROM events WHERE match_id IN (SELECT match_id FROM union_set) AND kind = ''player_disconnect'') dc ON dc.match_id = e.match_id AND dc.attacker = e.victim AND dc.tick = e.tick LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim LEFT JOIN round_player_sides ss ON ss.match_id = e.match_id AND ss.round = e.round AND ss.steam_id = e.assister WHERE e.match_id IN (SELECT match_id FROM union_set) AND e.kind = ''kill'' AND e.post_match = 0), ek AS (SELECT * FROM k WHERE attacker <> '''' AND attacker <> victim AND NOT (COALESCE(a_side, '''') <> '''' AND a_side = v_side))
SELECT :steam_id AS subject_key, '''' AS dim,
	(SELECT CASE WHEN (SELECT COUNT(*) FROM window_set) = 0 THEN NULL ELSE 1.0 * (SELECT COUNT(*) FROM ek r JOIN window_set s ON s.match_id = r.match_id WHERE r.attacker = :steam_id) / MAX((SELECT COUNT(*) FROM k r JOIN window_set s ON s.match_id = r.match_id WHERE r.victim = :steam_id), 1) END)
	- (SELECT CASE WHEN (SELECT COUNT(*) FROM baseline_set) = 0 THEN NULL ELSE 1.0 * (SELECT COUNT(*) FROM ek r JOIN baseline_set s ON s.match_id = r.match_id WHERE r.attacker = :steam_id) / MAX((SELECT COUNT(*) FROM k r JOIN baseline_set s ON s.match_id = r.match_id WHERE r.victim = :steam_id), 1) END) AS value',
 'float2', 'The window kill/death ratio minus the baseline''s for :baseline: kills over max(deaths, 1), pooled over each set. One row; NULL when a set has no matches. Computes on read.', 'builtin', CURRENT_TIMESTAMP),
('profile_adr_delta', 'Profile ADR delta vs baseline', '',
 'WITH mine AS (
	SELECT ps.match_id AS match_id, ps.won AS won,
		ps.entry_kills AS entry_kills, ps.entry_deaths AS entry_deaths,
		ROW_NUMBER() OVER (
			ORDER BY (m.patch_version = 0) DESC, m.patch_version DESC,
				m.extracted_at DESC, m.id DESC
		) AS rn
	FROM player_stats ps
	JOIN matches m ON m.id = ps.match_id
	WHERE ps.steam_id = :steam_id
		AND (:map = ''all'' OR m.map = :map)
		AND (:side = ''all'' OR ps.side = :side)
),
window_set AS (
	SELECT match_id, won, entry_kills, entry_deaths FROM mine
	WHERE rn <= CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END
),
baseline_set AS (
	SELECT match_id, won, entry_kills, entry_deaths FROM mine
	WHERE CASE :baseline
		WHEN ''all_other'' THEN rn > CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END
		WHEN ''same_map'' THEN rn > CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END
		WHEN ''previous'' THEN rn > CAST(:window AS INTEGER) AND rn <= 2 * CAST(:window AS INTEGER)
		ELSE 0 END
),
union_set AS (SELECT match_id FROM window_set UNION SELECT match_id FROM baseline_set),
dmg AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.weapon, e.capped_dmg, e.detail_json, sa.side AS a_side, sv.side AS v_side FROM events e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id IN (SELECT match_id FROM union_set) AND e.kind = ''damage'' AND e.post_match = 0), edmg AS (SELECT * FROM dmg WHERE attacker <> '''' AND attacker <> victim AND NOT (COALESCE(a_side, '''') <> '''' AND a_side = v_side))
SELECT :steam_id AS subject_key, '''' AS dim,
	(SELECT 1.0 * (SELECT COALESCE(SUM(r.capped_dmg), 0) FROM edmg r JOIN window_set s ON s.match_id = r.match_id WHERE r.attacker = :steam_id) / NULLIF((SELECT COUNT(*) FROM player_round_stats r JOIN window_set s ON s.match_id = r.match_id WHERE r.steam_id = :steam_id), 0))
	- (SELECT 1.0 * (SELECT COALESCE(SUM(r.capped_dmg), 0) FROM edmg r JOIN baseline_set s ON s.match_id = r.match_id WHERE r.attacker = :steam_id) / NULLIF((SELECT COUNT(*) FROM player_round_stats r JOIN baseline_set s ON s.match_id = r.match_id WHERE r.steam_id = :steam_id), 0)) AS value',
 'float1', 'The window average damage per round minus the baseline''s for :baseline, pooled over the rounds of each set. One row; NULL when a set has no rounds. Computes on read.', 'builtin', CURRENT_TIMESTAMP),
('profile_clutch_win_delta', 'Profile clutch win rate delta vs baseline', '',
 'WITH mine AS (
	SELECT ps.match_id AS match_id, ps.won AS won,
		ps.entry_kills AS entry_kills, ps.entry_deaths AS entry_deaths,
		ROW_NUMBER() OVER (
			ORDER BY (m.patch_version = 0) DESC, m.patch_version DESC,
				m.extracted_at DESC, m.id DESC
		) AS rn
	FROM player_stats ps
	JOIN matches m ON m.id = ps.match_id
	WHERE ps.steam_id = :steam_id
		AND (:map = ''all'' OR m.map = :map)
		AND (:side = ''all'' OR ps.side = :side)
),
window_set AS (
	SELECT match_id, won, entry_kills, entry_deaths FROM mine
	WHERE rn <= CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END
),
baseline_set AS (
	SELECT match_id, won, entry_kills, entry_deaths FROM mine
	WHERE CASE :baseline
		WHEN ''all_other'' THEN rn > CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END
		WHEN ''same_map'' THEN rn > CASE WHEN :window = ''all'' THEN 2147483647 ELSE CAST(:window AS INTEGER) END
		WHEN ''previous'' THEN rn > CAST(:window AS INTEGER) AND rn <= 2 * CAST(:window AS INTEGER)
		ELSE 0 END
),
union_set AS (SELECT match_id FROM window_set UNION SELECT match_id FROM baseline_set),
kt AS (SELECT DISTINCT match_id, round, tick FROM events WHERE match_id IN (SELECT match_id FROM union_set) AND kind = ''kill'' AND victim <> ''''),
sd AS (SELECT ''ct'' AS side UNION ALL SELECT ''t''),
alv AS (SELECT kt.match_id AS match_id, kt.round AS round, kt.tick AS tick, rs.side AS side, rs.steam_id AS steam_id FROM kt JOIN round_player_sides rs ON rs.match_id = kt.match_id AND rs.round = kt.round LEFT JOIN rounds ro ON ro.match_id = kt.match_id AND ro.number = kt.round WHERE NOT EXISTS (SELECT 1 FROM events k WHERE k.match_id = kt.match_id AND k.round = kt.round AND k.kind = ''kill'' AND k.victim = rs.steam_id AND k.tick <= kt.tick) AND NOT EXISTS (SELECT 1 FROM events dc WHERE dc.match_id = kt.match_id AND dc.kind = ''player_disconnect'' AND dc.attacker = rs.steam_id AND dc.tick >= ro.start_tick AND dc.tick <= kt.tick)),
cnt AS (SELECT kt.match_id AS match_id, kt.round AS round, kt.tick AS tick, sd.side AS side, (SELECT COUNT(*) FROM alv WHERE alv.match_id = kt.match_id AND alv.round = kt.round AND alv.tick = kt.tick AND alv.side = sd.side) AS n FROM kt CROSS JOIN sd),
cand AS (SELECT a.match_id AS match_id, a.round AS round, a.tick AS tick, a.side AS side, b.n AS opp, (SELECT al.steam_id FROM alv al WHERE al.match_id = a.match_id AND al.round = a.round AND al.tick = a.tick AND al.side = a.side) AS solo FROM cnt a JOIN cnt b ON b.match_id = a.match_id AND b.round = a.round AND b.tick = a.tick AND b.side <> a.side WHERE a.n = 1 AND b.n >= 1),
starts AS (SELECT match_id, round, solo, side, MIN(tick) AS start_tick, opp AS size FROM cand GROUP BY match_id, round, solo, side),
deaths AS (SELECT match_id, round, victim AS solo, MIN(tick) AS dtick FROM events WHERE match_id IN (SELECT match_id FROM union_set) AND kind = ''kill'' AND victim <> '''' GROUP BY match_id, round, victim),
wont AS (SELECT s.match_id AS match_id, s.round AS round, s.solo AS solo, MIN(z.tick) AS wtick FROM starts s JOIN cnt z ON z.match_id = s.match_id AND z.round = s.round AND z.side <> s.side AND z.n = 0 AND z.tick > s.start_tick GROUP BY s.match_id, s.round, s.solo),
ended AS (SELECT s.match_id AS match_id, s.round AS round, s.solo AS solo, s.side AS side, s.start_tick AS start_tick, s.size AS size, CASE WHEN d.dtick IS NOT NULL AND (w.wtick IS NULL OR d.dtick <= w.wtick) THEN ''lost'' WHEN w.wtick IS NOT NULL THEN ''won'' ELSE ''round'' END AS how, CASE WHEN d.dtick IS NOT NULL AND (w.wtick IS NULL OR d.dtick <= w.wtick) THEN d.dtick WHEN w.wtick IS NOT NULL THEN w.wtick ELSE r.end_tick END AS end_tick, r.winner AS winner, r.equip_ct AS equip_ct, r.equip_t AS equip_t FROM starts s LEFT JOIN deaths d ON d.match_id = s.match_id AND d.round = s.round AND d.solo = s.solo LEFT JOIN wont w ON w.match_id = s.match_id AND w.round = s.round AND w.solo = s.solo JOIN rounds r ON r.match_id = s.match_id AND r.number = s.round),
clutch AS (SELECT e.match_id AS match_id, e.round AS round, e.solo AS steam_id, e.side AS side, e.start_tick AS start_tick, e.end_tick AS end_tick, e.size AS size, e.how AS how, CASE WHEN e.how = ''won'' THEN 1 WHEN e.how = ''lost'' THEN 0 WHEN e.winner = e.side THEN 1 ELSE 0 END AS won, CASE WHEN e.side = ''ct'' THEN e.equip_ct ELSE e.equip_t END AS equip, CASE WHEN e.how = ''lost'' THEN 0 WHEN EXISTS (SELECT 1 FROM events hv WHERE hv.match_id = e.match_id AND hv.round = e.round AND hv.kind = ''damage'' AND hv.victim = e.solo AND hv.tick <= e.end_tick AND json_extract(hv.detail_json, ''$.health'') IS NOT NULL) THEN MIN(100, MAX(1, (SELECT pt.hp FROM player_ticks pt WHERE pt.match_id = e.match_id AND pt.round = e.round AND pt.steam_id = e.solo AND pt.tick <= e.end_tick ORDER BY pt.tick DESC LIMIT 1))) ELSE MIN(100, MAX(1, 100 - COALESCE((SELECT SUM(dh.dmg) FROM events dh WHERE dh.match_id = e.match_id AND dh.round = e.round AND dh.kind = ''damage'' AND dh.victim = e.solo AND dh.tick > e.start_tick AND dh.tick <= e.end_tick), 0))) END AS hp_left, (SELECT CASE WHEN bs.p >= 0 THEN CASE WHEN bs.en < 0 THEN ''planted'' ELSE ''none'' END WHEN bs.dr >= 0 AND bs.dr > bs.pu THEN ''dropped'' ELSE ''carried'' END FROM (SELECT COALESCE(MAX(CASE WHEN kind = ''bomb_plant'' THEN tick END), -1) AS p, COALESCE(MAX(CASE WHEN kind IN (''bomb_explode'', ''bomb_defuse'') THEN tick END), -1) AS en, COALESCE(MAX(CASE WHEN kind = ''bomb_drop'' THEN tick END), -1) AS dr, COALESCE(MAX(CASE WHEN kind = ''bomb_pickup'' THEN tick END), -1) AS pu FROM events WHERE match_id = e.match_id AND round = e.round AND kind IN (''bomb_plant'', ''bomb_explode'', ''bomb_defuse'', ''bomb_drop'', ''bomb_pickup'') AND tick <= e.start_tick) bs) AS bomb_state, (SELECT CASE WHEN COUNT(*) = 0 THEN ''null'' ELSE ''['' || group_concat(k.tick, '','') || '']'' END FROM (SELECT ev.tick AS tick FROM events ev WHERE ev.match_id = e.match_id AND ev.round = e.round AND ev.kind = ''kill'' AND ev.attacker = e.solo AND ev.victim <> '''' AND ev.tick > e.start_tick AND (ev.tick < e.end_tick OR (e.how <> ''lost'' AND ev.tick <= e.end_tick)) ORDER BY ev.tick) k) AS kill_ticks, (SELECT p.name FROM players p WHERE p.match_id = e.match_id AND p.steam_id = e.solo LIMIT 1) AS name FROM ended e)
SELECT :steam_id AS subject_key, '''' AS dim,
	(SELECT 1.0 * (SELECT COALESCE(SUM(r.won), 0) FROM clutch r JOIN window_set s ON s.match_id = r.match_id WHERE r.steam_id = :steam_id) / NULLIF((SELECT COUNT(*) FROM clutch r JOIN window_set s ON s.match_id = r.match_id WHERE r.steam_id = :steam_id), 0))
	- (SELECT 1.0 * (SELECT COALESCE(SUM(r.won), 0) FROM clutch r JOIN baseline_set s ON s.match_id = r.match_id WHERE r.steam_id = :steam_id) / NULLIF((SELECT COUNT(*) FROM clutch r JOIN baseline_set s ON s.match_id = r.match_id WHERE r.steam_id = :steam_id), 0)) AS value',
 'percent', 'The window clutch win rate minus the baseline''s for :baseline, pooled over the clutches of each set. One row; NULL when a set has no clutches. Computes on read.', 'builtin', CURRENT_TIMESTAMP);

-- Identity addendum (metrics expansion §6.4/§8 M1 identity row,
-- 2026-11-17): FIVE match-subject builtins whose value is a KEY — the
-- M1 Overview top-cards' stored twins (top_fragger / best_adr /
-- most_util / entry_opens / most_mvps), each argmax over the M1 stat
-- on the player_stats lead (§7 M1's expression list). Same INSERT OR
-- IGNORE add-on path as the subject-axis block above (keyed on the
-- UNIQUE name), addressing written explicitly: subject=match,
-- format=identity, no partition, no denominator (an identity's N is
-- the pool it chose from — §3.3, stated in every doc below). Every
-- doc is Formula-first, states subject + partition + the value's semantics
-- and stays inside the tier-2 doc limit (AGENTS doc rule; no doc
-- hard-codes a count).
INSERT OR IGNORE INTO metrics (name, title, short_name, expr, format, doc, origin, created_at) VALUES
('match_top_fragger', 'Top fragger', '',
 '{{TOP_PER_MATCH:kills}}{{PLAYER_STATS_COLS}} COALESCE(f.kills, 0) AS kills
  FROM player_stats ps
  LEFT JOIN (WITH {{KILLS_CTE}},
{{KILLS_EK}},
fold AS (
    SELECT match_id, attacker AS steam_id, ''kills'' AS f, COUNT(*) AS n FROM ek GROUP BY match_id, attacker
  )
  {{FOLD_PIVOT:kills}}) {{PLAYER_FOLD_JOIN}}
  WHERE ps.match_id = :match_id) player_stats WHERE player_stats.match_id = :match_id AND ({{HUMAN:player_stats.steam_id}}){{TOP_PER_MATCH_CLOSE}}',
 'identity',
 'Formula: argmax(kills) — the player with the most kills in the match, addressed per match (no partition) — an empty pool shows a dash.',
 'builtin', CURRENT_TIMESTAMP);

-- Partition addendum (metrics expansion §8 M5/M6 rows, 2026-11-17):
-- TEN profile-scope builtins whose addressing is WRITTEN explicitly —
-- five side-partitioned (the Sides table's stored twins) and five
-- map-partitioned (the Maps table's stored twins) — same INSERT OR
-- IGNORE add-on path as the subject-axis and identity blocks above
-- (keyed on the UNIQUE name). Equivalence with the retired reads
-- (oracle-only now, internal/metrics side/map equivalence tests):
-- side_* restate store.GetPlayerSideSplits' per-side rounds, round
-- win rate, pooled side ADR, KAST% and floored K/D over the same
-- player_round_stats rows; map_* restate the Maps card's fold
-- (matches/wins over the won stamp) and store.GetPlayerMapADR's
-- pooled micro-average (Σ damage ÷ the map's counted rounds — the
-- `rounds` denominator, dim-scoped by emitDenom). The fifth map row
-- (map_kd) and map_win_pct complete the ratio twins of the table's
-- own columns; every doc is Formula-first, states subject + partition
-- and stays inside the tier-2 doc limit (AGENTS doc rule; no doc
-- hard-codes a count).
INSERT OR IGNORE INTO metrics (name, title, short_name, expr, format, doc, origin, created_at) VALUES
('career_side_rounds', 'Rounds', '', '{{DIM_SUM:match_side_rounds}}', 'int', 'Formula: count(rounds) — rounds played on that side across the career, addressed per player, partitioned by side.', 'builtin', CURRENT_TIMESTAMP),
('career_side_win_pct', 'Round win %', '', '{{DIM_RATIO:match_side_won:match_side_rounds}}', 'percent', 'Formula: sum(won) / count() — rounds won on that side ÷ rounds played on it, addressed per player, partitioned by side — a percent.', 'builtin', CURRENT_TIMESTAMP),
('career_side_adr', 'ADR', '', '{{DIM_RATIO:match_side_dmg:match_side_rounds}}', 'float1', 'Formula: sum(capped_dmg) / count() — capped damage dealt on that side ÷ rounds played on it, addressed per player, partitioned by side — damage per round.', 'builtin', CURRENT_TIMESTAMP),
('career_side_plus_minus', 'Plus-minus by side', '', '{{DIM_SUM:match_side_plus_minus}}',
 'int',
 'Formula: sum(kills minus deaths) partitioned by side — career kills minus deaths on each side, addressed per player, dim = the side (ct or t).', 'builtin', CURRENT_TIMESTAMP),
('career_side_kast', 'KAST%', '', '{{DIM_RATIO:match_side_kast:match_side_rounds}}', 'percent', 'Formula: sum(kast) / count() — share of that side''s rounds with a K, A, T or S, addressed per player, partitioned by side — a percent.', 'builtin', CURRENT_TIMESTAMP),
('career_side_kd', 'K/D', '', 'SELECT :steam_id AS subject_key, k.dim AS dim, 1.0 * k.s / NULLIF(MAX(d.s, 1), 0) AS value FROM (SELECT dim, SUM(value) AS s FROM metric(''match_side_kills'') GROUP BY dim) k JOIN (SELECT dim, SUM(value) AS s FROM metric(''match_side_deaths'') GROUP BY dim) d ON d.dim = k.dim', 'float2', 'Formula: sum(kills) / max(sum(deaths), 1) — kills per death on that side, addressed per player, partitioned by side — a deathless side divides by 1.', 'builtin', CURRENT_TIMESTAMP),
('career_map_matches', 'Matches', '', 'SELECT :steam_id AS subject_key, dim AS dim, COUNT(*) AS value FROM metric(''match_map_won'') GROUP BY dim', 'int', 'Formula: count(matches) — matches played on that map across the career, addressed per player, partitioned by map.', 'builtin', CURRENT_TIMESTAMP),
('career_map_win_pct', 'Win %', '', 'SELECT :steam_id AS subject_key, dim AS dim, 1.0 * SUM(value) / NULLIF(COUNT(*), 0) AS value FROM metric(''match_map_won'') GROUP BY dim', 'percent', 'Formula: sum(won) / count() — matches won ÷ played on that map, addressed per player, partitioned by map — a percent; ties count as no wins.', 'builtin', CURRENT_TIMESTAMP),
('career_map_adr', 'ADR', '', '{{DIM_RATIO:match_map_damage:match_map_rounds}}', 'float1', 'Formula: sum(total_damage) / sum(rounds recorded) on that map — pooled damage per round, addressed per player, partitioned by map — never a mean of per-match ADRs.', 'builtin', CURRENT_TIMESTAMP),
('career_map_kd', 'K/D', '', 'SELECT :steam_id AS subject_key, n.dim AS dim, 1.0 * n.s / MAX(d.s, 1) AS value FROM (SELECT dim, SUM(value) AS s FROM metric(''match_map_kills'') GROUP BY dim) n JOIN (SELECT dim, SUM(value) AS s FROM metric(''match_map_deaths'') GROUP BY dim) d ON d.dim = n.dim', 'float2', 'Formula: sum(kills) / max(sum(deaths), 1) — kills per death on that map, addressed per player, partitioned by map; the denominator is floored at one.', 'builtin', CURRENT_TIMESTAMP);

-- Weapon addendum (metrics expansion §8 M7 row, 2026-11-17; damage
-- column flipped in 2026-11-18): THREE profile-scope weapon-partitioned
-- builtins — the M7 gate (internal/integration/profile_weapons_gate_test.go)
-- proved kills/headshots EXACTLY equal to the retired JSON fold over the
-- golden demo (every human × weapon) and shipped them then; the damage
-- column diverged (candidate 21626 vs fold 17117, Δ4509 = HP-cap 4330 +
-- known-side team 164 + post-match 15 — owner ruling 2026-11-17 "fix the
-- metric until they match") until the capped_dmg ingest stamp closed all
-- three gates (2026-11-18: the cap replay + post-match real gate stamped
-- row-local at ingest, the enemy gate on same_side), the gate flipped to
-- pinned equality and the column migrated with it. The expr spells the
-- fold's enemy predicate: subject addressing carries attacker <> '',
-- `attacker != victim` the actor gate, `same_side = 0` the permissive
-- side gate; the value is the stamped capped_dmg, never raw events.dmg.
-- Same INSERT OR IGNORE add-on path; Formula-first docs, subject +
-- partition stated, tier-2 length (AGENTS doc rule). N-claim fix
-- (2026-11-18, Phase 7 doc sweep): the two COUNT seeds' docs used to
-- say "N = the kill events counted", but N is the GROUP row count —
-- that weapon's ALL-kind event rows (doc.go "N is the sample size
-- behind the value (group row count)"), so both docs now say the event
-- rows recorded for the weapon. Doc strings only — no expr, no value,
-- seed count unchanged.
INSERT OR IGNORE INTO metrics (name, title, short_name, expr, format, doc, origin, created_at) VALUES
('career_weapon_kills', 'Weapon kills', '', '{{DIM_SUM:match_weapon_kills}}', 'int', 'Formula: sum(kills) — enemy kills with that weapon across the career, addressed per player, partitioned by weapon.', 'builtin', CURRENT_TIMESTAMP),
('career_weapon_damage', 'Weapon damage', '', 'SELECT :steam_id AS subject_key, dim AS dim, SUM(value) AS value FROM metric(''match_weapon_damage'') GROUP BY dim', 'int', 'Formula: sum(capped_dmg) — HP-capped enemy damage with that weapon across the career, addressed per player, partitioned by weapon; NULL where no such damage exists.', 'builtin', CURRENT_TIMESTAMP),
('career_zone_kills', 'Zone kills', '', 'WITH ev AS (SELECT e.id AS id, e.apos_x AS x, e.apos_y AS y, e.apos_z AS z, m.map AS map FROM events AS e JOIN matches AS m ON m.id = e.match_id WHERE e.kind = ''kill'' AND e.attacker = :steam_id), placed AS (SELECT ev.id AS id, CASE WHEN NOT EXISTS (SELECT 1 FROM map_zones AS z WHERE z.map = ev.map) THEN ''Whole map'' ELSE COALESCE((SELECT z.label FROM map_zones AS z WHERE z.map = ev.map AND EXISTS (SELECT 1 FROM map_zone_planes AS p WHERE p.map = z.map AND p.zone_id = z.zone_id) AND NOT EXISTS (SELECT 1 FROM map_zone_planes AS p WHERE p.map = z.map AND p.zone_id = z.zone_id AND p.nx * ev.x + p.ny * ev.y + p.nz * ev.z > p.d) ORDER BY (z.cx - ev.x) * (z.cx - ev.x) + (z.cy - ev.y) * (z.cy - ev.y) + (z.cz - ev.z) * (z.cz - ev.z), z.zone_id LIMIT 1), (SELECT z.label FROM map_zones AS z WHERE z.map = ev.map ORDER BY (z.cx - ev.x) * (z.cx - ev.x) + (z.cy - ev.y) * (z.cy - ev.y) + (z.cz - ev.z) * (z.cz - ev.z), z.zone_id LIMIT 1)) END AS zone FROM ev WHERE ev.x IS NOT NULL) SELECT :steam_id AS subject_key, ev.map || ''|'' || COALESCE(placed.zone, ''unplaced'') AS dim, COUNT(*) AS value FROM ev LEFT JOIN placed ON placed.id = ev.id GROUP BY dim', 'int', 'Formula: kills by the player, placed by the killer''s position (hull, else nearest centre); no zones on the map: ''Whole map''; no position: ''unplaced''; addressed per player, partitioned by map|zone.', 'builtin', CURRENT_TIMESTAMP),
('career_zone_deaths', 'Zone deaths', '', 'WITH ev AS (SELECT e.id AS id, e.pos_x AS x, e.pos_y AS y, e.pos_z AS z, m.map AS map FROM events AS e JOIN matches AS m ON m.id = e.match_id WHERE e.kind = ''kill'' AND e.victim = :steam_id), placed AS (SELECT ev.id AS id, CASE WHEN NOT EXISTS (SELECT 1 FROM map_zones AS z WHERE z.map = ev.map) THEN ''Whole map'' ELSE COALESCE((SELECT z.label FROM map_zones AS z WHERE z.map = ev.map AND EXISTS (SELECT 1 FROM map_zone_planes AS p WHERE p.map = z.map AND p.zone_id = z.zone_id) AND NOT EXISTS (SELECT 1 FROM map_zone_planes AS p WHERE p.map = z.map AND p.zone_id = z.zone_id AND p.nx * ev.x + p.ny * ev.y + p.nz * ev.z > p.d) ORDER BY (z.cx - ev.x) * (z.cx - ev.x) + (z.cy - ev.y) * (z.cy - ev.y) + (z.cz - ev.z) * (z.cz - ev.z), z.zone_id LIMIT 1), (SELECT z.label FROM map_zones AS z WHERE z.map = ev.map ORDER BY (z.cx - ev.x) * (z.cx - ev.x) + (z.cy - ev.y) * (z.cy - ev.y) + (z.cz - ev.z) * (z.cz - ev.z), z.zone_id LIMIT 1)) END AS zone FROM ev WHERE ev.x IS NOT NULL) SELECT :steam_id AS subject_key, ev.map || ''|'' || COALESCE(placed.zone, ''unplaced'') AS dim, COUNT(*) AS value FROM ev LEFT JOIN placed ON placed.id = ev.id GROUP BY dim', 'int', 'Formula: deaths of the player, placed by the victim''s position (hull, else nearest centre); no zones on the map: ''Whole map''; no position: ''unplaced''; addressed per player, partitioned by map|zone.', 'builtin', CURRENT_TIMESTAMP),
('career_zone_kd', 'Zone K/D', '', 'WITH k AS (SELECT dim, SUM(value) AS value FROM metric(''career_zone_kills'') GROUP BY dim), d AS (SELECT dim, SUM(value) AS value FROM metric(''career_zone_deaths'') GROUP BY dim), dims AS (SELECT dim FROM k UNION SELECT dim FROM d) SELECT :steam_id AS subject_key, dims.dim AS dim, CASE WHEN COALESCE(k.value, 0) = 0 AND COALESCE(d.value, 0) = 0 THEN NULL ELSE 1.0 * COALESCE(k.value, 0) / MAX(COALESCE(d.value, 0), 1) END AS value FROM dims LEFT JOIN k ON k.dim = dims.dim LEFT JOIN d ON d.dim = dims.dim', 'float2', 'Formula: sum(zone kills) / max(sum(zone deaths), 1) — kills per death in that zone pooled over the career, addressed per player, partitioned by map and zone (dim = map|zone).', 'builtin', CURRENT_TIMESTAMP),
('career_zone_share', 'Zone share of events', '', 'WITH k AS (SELECT dim, SUM(value) AS value FROM metric(''career_zone_kills'') GROUP BY dim), d AS (SELECT dim, SUM(value) AS value FROM metric(''career_zone_deaths'') GROUP BY dim), dims AS (SELECT dim FROM k UNION SELECT dim FROM d), tot AS (SELECT SUM(value) AS t FROM (SELECT value FROM k UNION ALL SELECT value FROM d)) SELECT :steam_id AS subject_key, dims.dim AS dim, CASE WHEN tot.t > 0 THEN 1.0 * (COALESCE(k.value, 0) + COALESCE(d.value, 0)) / tot.t END AS value FROM dims LEFT JOIN k ON k.dim = dims.dim LEFT JOIN d ON d.dim = dims.dim CROSS JOIN tot', 'percent', 'Formula: (zone kills + zone deaths) / (all kills + deaths) across the career — the zone share of the player events, addressed per player, partitioned by map|zone — a percent.', 'builtin', CURRENT_TIMESTAMP),
('career_weapon_headshots', 'Weapon headshots', '', '{{DIM_SUM:match_weapon_headshots}}', 'int', 'Formula: sum(headshot kills) — enemy headshot kills with that weapon across the career, addressed per player, partitioned by weapon.', 'builtin', CURRENT_TIMESTAMP),
('career_weapon_shots', 'Weapon shots', '', '{{DIM_SUM:match_weapon_shots}}',
 'int',
 'Formula: sum(shots) — weapon fire with that weapon across the career, grenade throws excluded, addressed per player, partitioned by weapon.', 'builtin', CURRENT_TIMESTAMP),
('career_weapon_hits', 'Weapon hits', '', '{{DIM_SUM:match_weapon_hits}}',
 'int',
 'Formula: sum(hits) — counted hits with that weapon across the career, utility and team damage excluded, addressed per player, partitioned by weapon.', 'builtin', CURRENT_TIMESTAMP),
('career_weapon_accuracy', 'Weapon accuracy', '', 'WITH s AS (SELECT dim, SUM(value) AS value FROM metric(''match_weapon_shots'') GROUP BY dim), h AS (SELECT dim, SUM(value) AS value FROM metric(''match_weapon_hits'') GROUP BY dim) SELECT :steam_id AS subject_key, s.dim AS dim, CASE WHEN s.value > 0 THEN 1.0 * COALESCE(h.value, 0) / s.value END AS value FROM s LEFT JOIN h ON h.dim = s.dim',
 'percent',
 'Formula: sum(hits) / sum(shots) — the share of career shots with that weapon that hit, NULL when shots = 0, addressed per player, partitioned by weapon — a percent.', 'builtin', CURRENT_TIMESTAMP),
('career_weapon_hs_pct', 'Weapon headshot %', '', 'WITH k AS (SELECT dim, SUM(value) AS value FROM metric(''match_weapon_kills'') GROUP BY dim), hs AS (SELECT dim, SUM(value) AS value FROM metric(''match_weapon_headshots'') GROUP BY dim) SELECT :steam_id AS subject_key, k.dim AS dim, CASE WHEN k.value > 0 THEN 1.0 * COALESCE(hs.value, 0) / k.value END AS value FROM k LEFT JOIN hs ON hs.dim = k.dim',
 'percent',
 'Formula: sum(headshot kills) / sum(kills) — the share of career kills with that weapon that were headshots, NULL when kills = 0, addressed per player, partitioned by weapon — a percent.', 'builtin', CURRENT_TIMESTAMP),
('career_weapon_hit_location', 'Weapon hit locations', '', 'WITH hw AS (SELECT e.weapon AS weapon, e.hitgroup AS hitgroup FROM events AS e {{SIDE_JOIN:sa:e:attacker}} {{SIDE_JOIN:sv:e:victim}} WHERE e.attacker = :steam_id AND e.attacker <> '''' AND e.kind = ''damage'' AND e.post_match = 0 AND e.victim <> '''' AND e.attacker <> e.victim AND e.weapon NOT IN ({{UTILITY_WEAPONS}}) AND NOT (COALESCE(sa.side, '''') <> '''' AND sa.side = sv.side)), wg AS (SELECT weapon, hitgroup, COUNT(*) AS n FROM hw GROUP BY weapon, hitgroup) SELECT :steam_id AS subject_key, weapon || '' · '' || hitgroup AS dim, 1.0 * n / SUM(n) OVER (PARTITION BY weapon) AS value FROM wg', 'percent', 'Formula: counted weapon hits landing in each hit group ÷ counted weapon hits with that weapon, addressed per player — a share per (weapon, hit group); NULL with no hits.', 'builtin', CURRENT_TIMESTAMP);

-- Teammate and matchup metrics (DESIGN.md 4.11 and 4.12, owner rulings 2026-11-28).
-- Profile scope: subject = the player (:steam_id); the partner or opponent SteamID64
-- is the partition key (dim). Round-level: "with" and "without" are rounds, not matches.
-- Bots are excluded as partners and opponents. Values are NULL only where the denominator is zero.
INSERT OR IGNORE INTO metrics (name, title, short_name, expr, format, doc, origin, created_at) VALUES
('career_teammate_win_with', 'Round win % with a teammate', '', 'WITH pr AS (SELECT me.match_id AS mid, me.round AS rnd, me.side AS side, CASE WHEN r.winner = me.side THEN 1 ELSE 0 END AS won FROM round_player_sides AS me JOIN rounds AS r ON r.match_id = me.match_id AND r.number = me.round WHERE me.steam_id = :steam_id AND me.side <> '''' AND r.winner <> ''''), tot AS (SELECT COUNT(*) AS n, COALESCE(SUM(pr.won), 0) AS w FROM pr), wt AS (SELECT o.steam_id AS partner, COUNT(*) AS n, SUM(pr.won) AS w FROM pr JOIN round_player_sides AS o ON o.match_id = pr.mid AND o.round = pr.rnd AND o.side = pr.side AND o.steam_id <> :steam_id JOIN players AS pl ON pl.match_id = o.match_id AND pl.steam_id = o.steam_id AND pl.is_bot = 0 GROUP BY o.steam_id) SELECT :steam_id AS subject_key, wt.partner AS dim, 1.0 * wt.w / wt.n AS value FROM wt CROSS JOIN tot', 'percent', 'Formula: rounds won ÷ rounds played, with the partner on the player''s side. addressed per player, by partner (humans only).', 'builtin', CURRENT_TIMESTAMP),
('career_teammate_win_without', 'Round win % without a teammate', '', 'WITH pr AS (SELECT me.match_id AS mid, me.round AS rnd, me.side AS side, CASE WHEN r.winner = me.side THEN 1 ELSE 0 END AS won FROM round_player_sides AS me JOIN rounds AS r ON r.match_id = me.match_id AND r.number = me.round WHERE me.steam_id = :steam_id AND me.side <> '''' AND r.winner <> ''''), tot AS (SELECT COUNT(*) AS n, COALESCE(SUM(pr.won), 0) AS w FROM pr), wt AS (SELECT o.steam_id AS partner, COUNT(*) AS n, SUM(pr.won) AS w FROM pr JOIN round_player_sides AS o ON o.match_id = pr.mid AND o.round = pr.rnd AND o.side = pr.side AND o.steam_id <> :steam_id JOIN players AS pl ON pl.match_id = o.match_id AND pl.steam_id = o.steam_id AND pl.is_bot = 0 GROUP BY o.steam_id) SELECT :steam_id AS subject_key, wt.partner AS dim, 1.0 * (tot.w - wt.w) / (tot.n - wt.n) AS value FROM wt CROSS JOIN tot', 'percent', 'Formula: rounds won ÷ rounds played, without the partner on the player''s side (round-level). addressed per player, by partner (humans only).', 'builtin', CURRENT_TIMESTAMP),
('career_teammate_matches', 'Matches together with a teammate', '', 'WITH pr AS (SELECT DISTINCT me.match_id AS mid, me.round AS rnd, me.side AS side FROM round_player_sides AS me WHERE me.steam_id = :steam_id AND me.side <> ''''), wt AS (SELECT o.steam_id AS partner, COUNT(DISTINCT pr.mid) AS n FROM pr JOIN round_player_sides AS o ON o.match_id = pr.mid AND o.round = pr.rnd AND o.side = pr.side AND o.steam_id <> :steam_id JOIN players AS pl ON pl.match_id = o.match_id AND pl.steam_id = o.steam_id AND pl.is_bot = 0 GROUP BY o.steam_id) SELECT :steam_id AS subject_key, wt.partner AS dim, wt.n AS value FROM wt', 'int', 'Formula: matches in which the player and the partner shared a side in at least one round, counted once per match. addressed per player, by partner (humans only).', 'builtin', CURRENT_TIMESTAMP),
('career_opponent_win_with', 'Round win % against an opponent', '', 'WITH pr AS (SELECT me.match_id AS mid, me.round AS rnd, me.side AS side, CASE WHEN r.winner = me.side THEN 1 ELSE 0 END AS won FROM round_player_sides AS me JOIN rounds AS r ON r.match_id = me.match_id AND r.number = me.round WHERE me.steam_id = :steam_id AND me.side <> '''' AND r.winner <> ''''), tot AS (SELECT COUNT(*) AS n, COALESCE(SUM(pr.won), 0) AS w FROM pr), wt AS (SELECT o.steam_id AS opp, COUNT(*) AS n, SUM(pr.won) AS w FROM pr JOIN round_player_sides AS o ON o.match_id = pr.mid AND o.round = pr.rnd AND o.side <> '''' AND o.side <> pr.side AND o.steam_id <> :steam_id JOIN players AS pl ON pl.match_id = o.match_id AND pl.steam_id = o.steam_id AND pl.is_bot = 0 GROUP BY o.steam_id) SELECT :steam_id AS subject_key, wt.opp AS dim, 1.0 * wt.w / wt.n AS value FROM wt CROSS JOIN tot', 'percent', 'Formula: rounds won ÷ rounds played, with the opponent on the other side. addressed per player, by opponent (humans only).', 'builtin', CURRENT_TIMESTAMP),
('career_opponent_win_without', 'Round win % without an opponent', '', 'WITH pr AS (SELECT me.match_id AS mid, me.round AS rnd, me.side AS side, CASE WHEN r.winner = me.side THEN 1 ELSE 0 END AS won FROM round_player_sides AS me JOIN rounds AS r ON r.match_id = me.match_id AND r.number = me.round WHERE me.steam_id = :steam_id AND me.side <> '''' AND r.winner <> ''''), tot AS (SELECT COUNT(*) AS n, COALESCE(SUM(pr.won), 0) AS w FROM pr), wt AS (SELECT o.steam_id AS opp, COUNT(*) AS n, SUM(pr.won) AS w FROM pr JOIN round_player_sides AS o ON o.match_id = pr.mid AND o.round = pr.rnd AND o.side <> '''' AND o.side <> pr.side AND o.steam_id <> :steam_id JOIN players AS pl ON pl.match_id = o.match_id AND pl.steam_id = o.steam_id AND pl.is_bot = 0 GROUP BY o.steam_id) SELECT :steam_id AS subject_key, wt.opp AS dim, 1.0 * (tot.w - wt.w) / (tot.n - wt.n) AS value FROM wt CROSS JOIN tot', 'percent', 'Formula: rounds won ÷ rounds played, without the opponent on the other side (round-level). addressed per player, by opponent (humans only).', 'builtin', CURRENT_TIMESTAMP),
('career_matchup_kills', 'Kills of opponent', '', 'WITH ek AS (SELECT e.match_id AS match_id, e.round AS round, e.attacker AS attacker, e.victim AS victim, sa.side AS a_side, sv.side AS v_side FROM events AS e LEFT JOIN round_player_sides AS sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides AS sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.kind = ''kill'' AND e.post_match = 0 AND e.attacker <> '''' AND e.victim <> '''' AND e.attacker <> e.victim) SELECT :steam_id AS subject_key, ek.victim AS dim, COUNT(*) AS value FROM ek WHERE ek.attacker = :steam_id AND ek.a_side <> '''' AND ek.v_side <> '''' AND ek.a_side <> ek.v_side AND EXISTS (SELECT 1 FROM players AS pl WHERE pl.match_id = ek.match_id AND pl.steam_id = ek.victim AND pl.is_bot = 0) GROUP BY ek.victim', 'int', 'Formula: counted kills by the player on one opponent in rounds where they were on opposing sides. addressed per player, partitioned by opponent (human opponents only).', 'builtin', CURRENT_TIMESTAMP),
('career_matchup_deaths', 'Deaths to opponent', '', 'WITH ek AS (SELECT e.match_id AS match_id, e.round AS round, e.attacker AS attacker, e.victim AS victim, sa.side AS a_side, sv.side AS v_side FROM events AS e LEFT JOIN round_player_sides AS sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides AS sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.kind = ''kill'' AND e.post_match = 0 AND e.attacker <> '''' AND e.victim <> '''' AND e.attacker <> e.victim) SELECT :steam_id AS subject_key, ek.attacker AS dim, COUNT(*) AS value FROM ek WHERE ek.victim = :steam_id AND ek.a_side <> '''' AND ek.v_side <> '''' AND ek.a_side <> ek.v_side AND EXISTS (SELECT 1 FROM players AS pl WHERE pl.match_id = ek.match_id AND pl.steam_id = ek.attacker AND pl.is_bot = 0) GROUP BY ek.attacker', 'int', 'Formula: counted deaths to one opponent in rounds where they were on opposing sides. addressed per player, partitioned by opponent (human opponents only).', 'builtin', CURRENT_TIMESTAMP),
('career_matchup_kd', 'Matchup K/D', '', 'WITH ek AS (SELECT e.match_id AS match_id, e.round AS round, e.attacker AS attacker, e.victim AS victim, sa.side AS a_side, sv.side AS v_side FROM events AS e LEFT JOIN round_player_sides AS sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides AS sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.kind = ''kill'' AND e.post_match = 0 AND e.attacker <> '''' AND e.victim <> '''' AND e.attacker <> e.victim), mt AS (SELECT o.steam_id AS opp, me.match_id AS mid, me.round AS rnd FROM round_player_sides AS me JOIN round_player_sides AS o ON o.match_id = me.match_id AND o.round = me.round AND o.side <> '''' AND o.side <> me.side AND o.steam_id <> :steam_id JOIN players AS pl ON pl.match_id = o.match_id AND pl.steam_id = o.steam_id AND pl.is_bot = 0 WHERE me.steam_id = :steam_id AND me.side <> ''''), ms AS (SELECT opp, COUNT(DISTINCT mid) AS matches, COUNT(*) AS rounds FROM mt GROUP BY opp), kc AS (SELECT ek.victim AS opp, COUNT(*) AS n FROM ek WHERE ek.attacker = :steam_id AND ek.a_side <> '''' AND ek.v_side <> '''' AND ek.a_side <> ek.v_side GROUP BY ek.victim), dc AS (SELECT ek.attacker AS opp, COUNT(*) AS n FROM ek WHERE ek.victim = :steam_id AND ek.a_side <> '''' AND ek.v_side <> '''' AND ek.a_side <> ek.v_side GROUP BY ek.attacker) SELECT :steam_id AS subject_key, ms.opp AS dim, 1.0 * COALESCE(kc.n, 0) / MAX(COALESCE(dc.n, 0), 1) AS value FROM ms LEFT JOIN kc ON kc.opp = ms.opp LEFT JOIN dc ON dc.opp = ms.opp', 'float2', 'Formula: kills of opponent ÷ deaths to opponent; deaths floored at one. addressed per player, partitioned by opponent.', 'builtin', CURRENT_TIMESTAMP),
('career_matchup_matches', 'Matches against opponent', '', 'WITH mt AS (SELECT o.steam_id AS opp, me.match_id AS mid FROM round_player_sides AS me JOIN round_player_sides AS o ON o.match_id = me.match_id AND o.round = me.round AND o.side <> '''' AND o.side <> me.side AND o.steam_id <> :steam_id JOIN players AS pl ON pl.match_id = o.match_id AND pl.steam_id = o.steam_id AND pl.is_bot = 0 WHERE me.steam_id = :steam_id AND me.side <> '''') SELECT :steam_id AS subject_key, opp AS dim, COUNT(DISTINCT mid) AS value FROM mt GROUP BY opp', 'int', 'Formula: distinct matches in which the player and the opponent were on opposing sides in at least one round. addressed per player, partitioned by opponent (human opponents only).', 'builtin', CURRENT_TIMESTAMP);
-- Clutch metrics by size and the team clutch win rate (DESIGN.md 4.5, owner rulings 2026-11-28).
-- Match-scope inputs read the clutch CTE (one row per clutch, with size and won); the profile
-- rows sum them through metric('...'). The rate is NULL only where a set has no clutches.
-- A team is the same players across halves: a clutch belongs to the team key
-- of the side its player stood on in that round (round_player_sides -> round_side_classes.team,
-- the final-side key of rules.TeamKeyAt), so the key follows the players through the swap.
INSERT OR IGNORE INTO metrics (name, title, short_name, expr, format, doc, origin, created_at) VALUES
('match_clutch_situations_by_size', 'Clutch situations by size', '', '{{CLUTCH_CTE}} SELECT c.steam_id AS subject_key, CAST(c.size AS TEXT) AS dim, COUNT(*) AS value FROM clutch c WHERE {{HUMAN:c.steam_id:c.steam_id}} GROUP BY c.steam_id, c.size', 'int', 'Formula: count(clutches) — this player''s 1vN clutch situations in this match, addressed per player, partitioned by size (1 to 5) — the per-match input of the career clutch win rate by size.', 'builtin', CURRENT_TIMESTAMP),
('match_clutch_wins_by_size', 'Clutches won by size', '', '{{CLUTCH_CTE}} SELECT c.steam_id AS subject_key, CAST(c.size AS TEXT) AS dim, SUM(c.won) AS value FROM clutch c WHERE {{HUMAN:c.steam_id:c.steam_id}} GROUP BY c.steam_id, c.size', 'int', 'Formula: sum(clutches.won) — this player''s won 1vN clutch situations in this match, addressed per player, partitioned by size (1 to 5) — the numerator of the career clutch win rate by size.', 'builtin', CURRENT_TIMESTAMP),
('team_clutch_win_rate', 'Team clutch win %', '', '{{CLUTCH_CTE}} {{ROLLUP_OPEN}}rps.match_id AS mid, rsc.team AS grp, 1.0 * SUM(c.won) / COUNT(*) AS v FROM clutch AS c JOIN round_player_sides AS rps ON rps.match_id = :match_id AND rps.round = c.round AND rps.steam_id = c.steam_id JOIN round_side_classes AS rsc ON rsc.match_id = rps.match_id AND rsc.round = rps.round AND rsc.side = rps.side WHERE rsc.team <> '''' {{ROLLUP_CLOSE}}', 'percent', 'Formula: clutches won ÷ clutch situations, per team (same players across halves). addressed per team, no partition. A percent.', 'builtin', CURRENT_TIMESTAMP),
('match_clutch_losses_by_size', 'Clutches lost by size', '', '{{CLUTCH_CTE}} SELECT c.steam_id AS subject_key, CAST(c.size AS TEXT) AS dim, SUM(CASE WHEN c.won = 0 THEN 1 ELSE 0 END) AS value FROM clutch c WHERE {{HUMAN:c.steam_id:c.steam_id}} GROUP BY c.steam_id, c.size', 'int', 'Formula: count(clutches not won) — this player 1vN clutches lost in this match, addressed per player, partitioned by size (1 to 5) — the per-match input of the career clutch losses by size.', 'builtin', CURRENT_TIMESTAMP),
('career_clutch_situations_by_size', 'Clutch situations by size', '', 'SELECT :steam_id AS subject_key, dim AS dim, SUM(value) AS value FROM metric(''match_clutch_situations_by_size'') GROUP BY dim', 'int', 'Formula: sum(clutch situations by size) — the player''s career 1vN situations, addressed per player, partitioned by size (1 to 5) — a count.', 'builtin', CURRENT_TIMESTAMP),
('career_clutch_losses_by_size', 'Clutches lost by size', '', 'SELECT :steam_id AS subject_key, dim AS dim, SUM(value) AS value FROM metric(''match_clutch_losses_by_size'') GROUP BY dim', 'int', 'Formula: sum(clutches lost by size) — the career 1vN clutches not won, addressed per player, partitioned by size (1 to 5) — a count.', 'builtin', CURRENT_TIMESTAMP),
('career_clutch_win_rate_by_size', 'Clutch win % by size', '', 'WITH s AS (SELECT dim AS dim, SUM(value) AS n FROM metric(''match_clutch_situations_by_size'') GROUP BY dim), w AS (SELECT dim AS dim, SUM(value) AS won FROM metric(''match_clutch_wins_by_size'') GROUP BY dim) SELECT :steam_id AS subject_key, s.dim AS dim, 1.0 * COALESCE(w.won, 0) / s.n AS value FROM s LEFT JOIN w ON w.dim = s.dim', 'percent', 'Formula: career clutches won ÷ clutch situations, per size (1 to 5). addressed per player. A percent.', 'builtin', CURRENT_TIMESTAMP);
-- Opening metrics (DESIGN.md 4.3, owner rulings 2026-11-28). Match scope; the
-- subject is the player. An opening engagement is the round's first kill, the
-- kill_tags row of kind 'opening' (a_steam = opening killer, b_steam = opening
-- victim). The success rate is NULL with no attempts.
-- The most-killed opponent and best weapon are partitioned rows that
-- carry only the tied leaders (a tie shows every tied opponent or weapon).
INSERT OR IGNORE INTO metrics (name, title, short_name, expr, format, doc, origin, created_at) VALUES
('match_opening_attempts', 'Opening attempts', '', 'WITH op AS (SELECT a_steam AS killer, b_steam AS victim FROM kill_tags WHERE kill_tags.match_id = :match_id AND kind = ''opening'' AND a_steam <> '''' AND b_steam <> '''') SELECT ps.steam_id AS subject_key, '''' AS dim, (SELECT COUNT(*) FROM op WHERE op.killer = ps.steam_id OR op.victim = ps.steam_id) AS value FROM player_stats ps WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}', 'int', 'Formula: rounds where the player is the opening killer or the opening victim, addressed per player. A round with no kill is not an attempt.', 'builtin', CURRENT_TIMESTAMP),
('match_opening_attempt_pct', 'Opening attempt %', '', 'WITH op AS (SELECT a_steam AS killer, b_steam AS victim FROM kill_tags WHERE kill_tags.match_id = :match_id AND kind = ''opening'' AND a_steam <> '''' AND b_steam <> '''') SELECT ps.steam_id AS subject_key, '''' AS dim, 1.0 * (SELECT COUNT(*) FROM op WHERE op.killer = ps.steam_id OR op.victim = ps.steam_id) / NULLIF((SELECT COUNT(*) FROM rounds WHERE rounds.match_id = :match_id), 0) AS value FROM player_stats ps WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}', 'percent', 'Formula: opening attempts ÷ rounds in the match — how often the player was in an opening engagement, addressed per player — a percent.', 'builtin', CURRENT_TIMESTAMP),
('match_opening_success_rate', 'Opening success %', '', 'WITH op AS (SELECT a_steam AS killer, b_steam AS victim FROM kill_tags WHERE kill_tags.match_id = :match_id AND kind = ''opening'' AND a_steam <> '''' AND b_steam <> '''') , att AS (SELECT ps.steam_id AS sid, (SELECT COUNT(*) FROM op WHERE op.killer = ps.steam_id OR op.victim = ps.steam_id) AS n, (SELECT COUNT(*) FROM op WHERE op.killer = ps.steam_id) AS w FROM player_stats ps WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}) SELECT sid AS subject_key, '''' AS dim, 1.0 * w / n AS value FROM att', 'percent', 'Formula: opening kills ÷ opening attempts — how often the player wins their openings, addressed per player.', 'builtin', CURRENT_TIMESTAMP),
('match_opening_death_rate', 'Opening death %', '', 'WITH op AS (SELECT a_steam AS killer, b_steam AS victim FROM kill_tags WHERE kill_tags.match_id = :match_id AND kind = ''opening'' AND a_steam <> '''' AND b_steam <> '''') , att AS (SELECT ps.steam_id AS sid, (SELECT COUNT(*) FROM op WHERE op.killer = ps.steam_id OR op.victim = ps.steam_id) AS n, (SELECT COUNT(*) FROM op WHERE op.victim = ps.steam_id) AS d FROM player_stats ps WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}) SELECT sid AS subject_key, '''' AS dim, CASE WHEN n > 0 THEN 1.0 * d / n END AS value FROM att', 'percent', 'Formula: opening deaths ÷ opening attempts — how often the player loses their openings, addressed per player; NULL with no attempts.', 'builtin', CURRENT_TIMESTAMP),
('match_opening_deaths', 'Opening deaths in match', '', 'WITH op AS (SELECT a_steam AS killer, b_steam AS victim FROM kill_tags WHERE kill_tags.match_id = :match_id AND kind = ''opening'' AND a_steam <> '''' AND b_steam <> '''') SELECT ps.steam_id AS subject_key, '''' AS dim, (SELECT COUNT(*) FROM op WHERE op.victim = ps.steam_id) AS value FROM player_stats ps WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}', 'int', 'Formula: count(kill_tags of kind opening) where the player is the victim — this player opening deaths in this match, addressed per player — the per-match input of the career opening death rate.', 'builtin', CURRENT_TIMESTAMP),
('match_traded_opening_deaths', 'Traded opening deaths in match', '', 'WITH tod AS (SELECT o.b_steam AS victim FROM kill_tags o JOIN kill_tags t ON t.match_id = o.match_id AND t.round = o.round AND t.tick = o.tick AND t.a_steam = o.a_steam AND t.b_steam = o.b_steam AND t.kind = ''traded'' WHERE o.match_id = :match_id AND o.kind = ''opening'' AND o.a_steam <> '''' AND o.b_steam <> '''') SELECT ps.steam_id AS subject_key, '''' AS dim, (SELECT COUNT(*) FROM tod WHERE tod.victim = ps.steam_id) AS value FROM player_stats ps WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}', 'int', 'Formula: count(opening kill tags with a traded kill tag) where the player is the victim — this player answered opening deaths in this match, addressed per player.', 'builtin', CURRENT_TIMESTAMP),
('match_opening_most_killed', 'Most-killed opponent in openings', '', 'WITH op AS (SELECT a_steam AS killer, b_steam AS victim FROM kill_tags WHERE kill_tags.match_id = :match_id AND kind = ''opening'' AND a_steam <> '''' AND b_steam <> '''') , oc AS (SELECT killer, victim AS opp, COUNT(*) AS n FROM op GROUP BY killer, victim), top AS (SELECT killer, MAX(n) AS m FROM oc GROUP BY killer) SELECT oc.killer AS subject_key, oc.opp AS dim, oc.n AS value FROM oc JOIN top ON top.killer = oc.killer AND oc.n = top.m WHERE {{HUMAN:oc.killer}}', 'int', 'Formula: count(opening kills) by victim — the opponent the player most often opened against successfully, addressed per player, partitioned by opponent; only the tied leaders get a row.', 'builtin', CURRENT_TIMESTAMP),
('match_opening_best_weapon', 'Best weapon in openings', '', 'WITH ok AS (SELECT k.seq AS seq, k.a_steam AS killer, e.weapon AS weapon FROM kill_tags AS k JOIN events AS e ON e.match_id = k.match_id AND e.tick = k.tick AND e.attacker = k.a_steam AND e.victim = k.b_steam AND e.kind = ''kill'' WHERE k.match_id = :match_id AND k.kind = ''opening'' AND k.a_steam <> '''' AND k.b_steam <> ''''), wc AS (SELECT killer, weapon, COUNT(DISTINCT seq) AS n FROM ok WHERE weapon <> '''' GROUP BY killer, weapon), top AS (SELECT killer, MAX(n) AS m FROM wc GROUP BY killer) SELECT wc.killer AS subject_key, wc.weapon AS dim, wc.n AS value FROM wc JOIN top ON top.killer = wc.killer AND wc.n = top.m WHERE {{HUMAN:wc.killer}}', 'int', 'Formula: count(opening kills) by weapon — the weapon the player most often won openings with, addressed per player, partitioned by weapon; only the tied leaders get a row.', 'builtin', CURRENT_TIMESTAMP);

-- Duels and opening split (DESIGN.md 6.8 Match duels, 5.8 openings by side). Match scope
-- except career_opening_attempts_by_side (profile scope, subject = the player). The side is
-- the round_player_sides side the player was on in the opening round.
INSERT OR IGNORE INTO metrics (name, title, short_name, expr, format, doc, origin, created_at) VALUES
('match_pair_share', 'Share of deaths by killer', '', 'SELECT m.subject_key AS subject_key, m.dim AS dim, CASE WHEN d.value > 0 THEN 1.0 * m.value / d.value END AS value FROM metric(''match_killed_by_matrix'') AS m JOIN metric(''match_deaths'') AS d ON d.subject_key = m.subject_key JOIN player_stats AS ps ON ps.match_id = :match_id AND ps.steam_id = m.subject_key', 'percent', 'Formula: kills by killer on this player ÷ deaths this player suffered in this match — the share of those deaths from that killer, addressed per player, partitioned by killer; NULL with no deaths.', 'builtin', CURRENT_TIMESTAMP),
('match_opening_traded_death_rate', 'Traded opening death % in match', '', 'SELECT t.subject_key AS subject_key, '''' AS dim, CASE WHEN d.value > 0 THEN 1.0 * t.value / d.value END AS value FROM metric(''match_traded_opening_deaths'') AS t JOIN metric(''match_opening_deaths'') AS d ON d.subject_key = t.subject_key JOIN player_stats AS ps ON ps.match_id = :match_id AND ps.steam_id = t.subject_key', 'percent', 'Formula: traded opening deaths ÷ opening deaths in this match — the share of this player opening deaths that were traded, addressed per player; NULL with no opening deaths.', 'builtin', CURRENT_TIMESTAMP),
('match_most_died_to_opening', 'Most-died-to opponent in openings', '', 'WITH op AS (SELECT a_steam AS killer, b_steam AS victim FROM kill_tags WHERE kill_tags.match_id = :match_id AND kind = ''opening'' AND a_steam <> '''' AND b_steam <> '''') , oc AS (SELECT victim, killer AS opp, COUNT(*) AS n FROM op GROUP BY victim, killer), top AS (SELECT victim, MAX(n) AS m FROM oc GROUP BY victim) SELECT oc.victim AS subject_key, oc.opp AS dim, oc.n AS value FROM oc JOIN top ON top.victim = oc.victim AND oc.n = top.m WHERE {{HUMAN:oc.victim}}', 'int', 'Formula: count(opening deaths) by killer — the opponent who most often won an opening against this player in this match, addressed per player, partitioned by killer; only the tied leaders get a row.', 'builtin', CURRENT_TIMESTAMP),
('match_opening_attempts_by_side', 'Opening attempts by side in match', '', 'WITH op AS (SELECT round, a_steam AS killer, b_steam AS victim FROM kill_tags WHERE kill_tags.match_id = :match_id AND kind = ''opening'' AND a_steam <> '''' AND b_steam <> '''') SELECT ps.steam_id AS subject_key, rps.side AS dim, COUNT(*) AS value FROM player_stats ps JOIN round_player_sides rps ON rps.match_id = ps.match_id AND rps.steam_id = ps.steam_id JOIN op ON op.round = rps.round AND (op.killer = ps.steam_id OR op.victim = ps.steam_id) WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}} GROUP BY ps.steam_id, rps.side', 'int', 'Formula: rounds where the player is the opening killer or victim, partitioned by the side the player was on — opening attempts in this match, addressed per player, dim = the side (ct or t).', 'builtin', CURRENT_TIMESTAMP),
('match_opening_deaths_by_side', 'Opening deaths by side in match', '', 'WITH op AS (SELECT round, a_steam AS killer, b_steam AS victim FROM kill_tags WHERE kill_tags.match_id = :match_id AND kind = ''opening'' AND a_steam <> '''' AND b_steam <> '''') SELECT ps.steam_id AS subject_key, rps.side AS dim, COUNT(*) AS value FROM player_stats ps JOIN round_player_sides rps ON rps.match_id = ps.match_id AND rps.steam_id = ps.steam_id JOIN op ON op.round = rps.round AND op.victim = ps.steam_id WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}} GROUP BY ps.steam_id, rps.side', 'int', 'Formula: opening deaths partitioned by the side the player was on — this player opening deaths in this match, addressed per player, dim = the side (ct or t).', 'builtin', CURRENT_TIMESTAMP),
('career_opening_attempts_by_side', 'Career opening attempts by side', '', 'SELECT :steam_id AS subject_key, a.dim AS dim, SUM(a.value) AS value FROM metric(''match_opening_attempts_by_side'') AS a GROUP BY a.dim', 'int', 'Formula: sum(opening attempts) partitioned by side — career opening engagements on each side, addressed per player, dim = the side (ct or t).', 'builtin', CURRENT_TIMESTAMP),
('career_opening_deaths_by_side', 'Career opening deaths by side', '', 'SELECT :steam_id AS subject_key, d.dim AS dim, SUM(d.value) AS value FROM metric(''match_opening_deaths_by_side'') AS d GROUP BY d.dim', 'int', 'Formula: sum(opening deaths) partitioned by side — career opening deaths on each side, addressed per player, dim = the side (ct or t).', 'builtin', CURRENT_TIMESTAMP);

-- Utility metrics (DESIGN.md 4.7, owner rulings 2026-11-28): the flash rows link
-- each blind to its detonation (flashPairCTE); the denominator is detonated flashes.
INSERT OR IGNORE INTO metrics (name, title, short_name, expr, format, doc, origin, created_at) VALUES
('match_flashes_thrown', 'Flashes thrown', '', 'SELECT ps.steam_id AS subject_key, '''' AS dim, COALESCE(f.n, 0) AS value FROM player_stats ps LEFT JOIN (SELECT thrower AS steam_id, COUNT(*) AS n FROM utility_events WHERE match_id = :match_id AND kind = ''flash'' GROUP BY thrower) f ON f.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}', 'int', 'Formula: count(utility_events) of kind flash — flash detonations thrown by the player; denominator of flash rows. addressed per player.', 'builtin', CURRENT_TIMESTAMP),
('match_flash_success_rate', 'Flash success %', '', 'WITH {{FLASH_PAIR_CTE}}, ft AS (SELECT thrower AS steam_id, COUNT(*) AS n FROM fl GROUP BY thrower), sc AS (SELECT thrower AS steam_id, COUNT(DISTINCT fseq) AS n FROM fb WHERE NOT (COALESCE(a_side, '''') <> '''' AND a_side = v_side) AND victim <> '''' AND victim <> thrower AND floor_ok = 1 GROUP BY thrower) SELECT ps.steam_id AS subject_key, '''' AS dim, 1.0 * COALESCE(sc.n, 0) / ft.n AS value FROM player_stats ps LEFT JOIN ft ON ft.steam_id = ps.steam_id LEFT JOIN sc ON sc.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}', 'percent', 'Formula: flashes that blinded an enemy for 0.3 s or more ÷ flashes thrown. addressed per player.', 'builtin', CURRENT_TIMESTAMP),
('match_enemies_blinded_per_flash', 'Enemies blinded per flash', '', 'WITH {{FLASH_PAIR_CTE}}, ft AS (SELECT thrower AS steam_id, COUNT(*) AS n FROM fl GROUP BY thrower), eb AS (SELECT steam_id, COUNT(*) AS n FROM (SELECT DISTINCT thrower AS steam_id, victim, btick FROM fb WHERE NOT (COALESCE(a_side, '''') <> '''' AND a_side = v_side) AND victim <> '''' AND victim <> thrower AND floor_ok = 1) GROUP BY steam_id) SELECT ps.steam_id AS subject_key, '''' AS dim, 1.0 * COALESCE(eb.n, 0) / NULLIF(ft.n, 0) AS value FROM player_stats ps LEFT JOIN ft ON ft.steam_id = ps.steam_id LEFT JOIN eb ON eb.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}', 'float2', 'Formula: enemy blinds of 0.3 s or more ÷ flashes thrown. addressed per player.', 'builtin', CURRENT_TIMESTAMP),
('match_enemy_blind_time_per_flash', 'Enemy blind time per flash', '', 'WITH {{FLASH_PAIR_CTE}}, ft AS (SELECT thrower AS steam_id, COUNT(*) AS n FROM fl GROUP BY thrower), bt AS (SELECT steam_id, SUM(d) AS ms FROM (SELECT thrower AS steam_id, CASE WHEN SUM(dur) > MAX(cap_ms) THEN MAX(cap_ms) ELSE SUM(dur) END AS d FROM fb WHERE NOT (COALESCE(a_side, '''') <> '''' AND a_side = v_side) AND victim <> '''' AND victim <> thrower GROUP BY thrower, fseq, victim) GROUP BY steam_id) SELECT ps.steam_id AS subject_key, '''' AS dim, 1.0 * COALESCE(bt.ms, 0) / 1000.0 / NULLIF(ft.n, 0) AS value FROM player_stats ps LEFT JOIN ft ON ft.steam_id = ps.steam_id LEFT JOIN bt ON bt.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}', 'float2', 'Formula: sum over flashes and enemies of the blind time per enemy per flash (durations summed, then capped at 4.87 s) in seconds ÷ flashes thrown. No 0.3 s floor on time. addressed per player.', 'builtin', CURRENT_TIMESTAMP),
('match_blind_kills', 'Blind kills', '', 'WITH {{FLASH_PAIR_CTE}}, kk AS (SELECT e.round AS round, e.tick AS tick, e.attacker AS attacker, e.victim AS victim, sa.side AS a_side FROM events AS e {{SIDE_JOIN:sa:e:attacker}} {{SIDE_JOIN:sv:e:victim}} WHERE e.match_id = :match_id AND {{LIVE_EVENT:e:kill}} AND e.attacker <> '''' AND e.victim <> '''' AND e.attacker <> e.victim AND NOT (COALESCE(sa.side, '''') <> '''' AND sa.side = sv.side)), bk AS (SELECT steam_id, COUNT(*) AS n FROM (SELECT DISTINCT fb.thrower AS steam_id, kk.tick AS tick, kk.victim AS victim FROM fb JOIN kk ON kk.round = fb.round AND kk.attacker = fb.thrower AND kk.victim = fb.victim AND kk.tick >= fb.btick AND kk.tick <= fb.dend WHERE NOT (COALESCE(fb.a_side, '''') <> '''' AND fb.a_side = fb.v_side) AND fb.victim <> '''' AND fb.victim <> fb.thrower) GROUP BY steam_id) SELECT ps.steam_id AS subject_key, '''' AS dim, COALESCE(bk.n, 0) AS value FROM player_stats ps LEFT JOIN bk ON bk.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}', 'int', 'Formula: count of kills by the player of an enemy blinded by the player''s flash, the kill within 5 s of detonation and after the blind — each kill counted once. addressed per player.', 'builtin', CURRENT_TIMESTAMP),
('team_flashes', 'Team flashes', '', 'WITH {{FLASH_PAIR_CTE}}, tb AS (SELECT DISTINCT thrower AS steam_id, victim, btick, dur FROM fb WHERE victim <> '''' AND victim <> thrower AND COALESCE(a_side, '''') <> '''' AND a_side = v_side AND floor_ok = 1), tf AS (SELECT steam_id, COUNT(*) AS n FROM tb GROUP BY steam_id) SELECT ps.steam_id AS subject_key, '''' AS dim, COALESCE(tf.n, 0) AS value FROM player_stats ps LEFT JOIN tf ON tf.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}', 'int', 'Formula: teammate blinds of 0.3 s or more caused by the player''s flashes; lower is better. addressed per player.', 'builtin', CURRENT_TIMESTAMP),
('team_flash_time', 'Team flash time (ms)', '', 'WITH {{FLASH_PAIR_CTE}}, tt AS (SELECT steam_id, SUM(d) AS ms FROM (SELECT thrower AS steam_id, CASE WHEN SUM(dur) > MAX(cap_ms) THEN MAX(cap_ms) ELSE SUM(dur) END AS d FROM fb WHERE victim <> '''' AND victim <> thrower AND COALESCE(a_side, '''') <> '''' AND a_side = v_side GROUP BY thrower, fseq, victim) GROUP BY steam_id) SELECT ps.steam_id AS subject_key, '''' AS dim, COALESCE(tt.ms, 0) AS value FROM player_stats ps LEFT JOIN tt ON tt.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}', 'int', 'Formula: sum of teammate blind time caused by the player''s flashes, per teammate per flash capped at 4.87 s, whole milliseconds. No 0.3 s floor. Cost metric (lower is better). addressed per player.', 'builtin', CURRENT_TIMESTAMP),
('match_self_flashes', 'Self-flashes', '', 'WITH {{FLASH_PAIR_CTE}}, sb AS (SELECT steam_id, COUNT(*) AS n FROM (SELECT DISTINCT thrower AS steam_id, btick FROM fb WHERE victim = thrower) GROUP BY steam_id) SELECT ps.steam_id AS subject_key, '''' AS dim, COALESCE(sb.n, 0) AS value FROM player_stats ps LEFT JOIN sb ON sb.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}', 'int', 'Formula: count of blinds the player''s own flashes applied to themselves, each blind once (no duration floor). Cost metric (lower is better). addressed per player.', 'builtin', CURRENT_TIMESTAMP),
('match_he_damage_per_he', 'HE damage per HE', '', 'WITH ht AS (SELECT thrower AS steam_id, COUNT(*) AS n, SUM(damage) AS dmg FROM utility_events WHERE match_id = :match_id AND kind = ''he'' GROUP BY thrower) SELECT ps.steam_id AS subject_key, '''' AS dim, 1.0 * ht.dmg / ht.n AS value FROM player_stats ps LEFT JOIN ht ON ht.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}', 'float1', 'Formula: damage to enemies from the player''s HE ÷ HE detonations. addressed per player.', 'builtin', CURRENT_TIMESTAMP),
('match_utility_damage_per_round', 'Utility damage per round', '', 'WITH enr AS (SELECT ue.thrower AS steam_id, SUM(d.capped_dmg) AS dmg FROM utility_events AS ue JOIN events AS d ON d.match_id = ue.match_id AND d.round = ue.round AND d.kind = ''damage'' AND d.post_match = 0 AND d.attacker = ue.thrower AND d.attacker <> d.victim AND d.tick >= ue.throw_tick AND d.tick < ue.tick AND ue.throw_tick > 0 {{SIDE_JOIN:sa:d:attacker}} {{SIDE_JOIN:sv:d:victim}} WHERE ue.match_id = :match_id AND NOT (COALESCE(sa.side, '''') <> '''' AND sa.side = sv.side) AND ((ue.kind = ''he'' AND d.weapon = ''HE Grenade'') OR (ue.kind = ''molotov'' AND d.weapon IN (''Molotov'', ''Incendiary Grenade'')) OR (ue.kind = ''flash'' AND d.weapon = ''Flashbang'') OR (ue.kind = ''smoke'' AND d.weapon = ''Smoke Grenade'') OR (ue.kind = ''decoy'' AND d.weapon = ''Decoy Grenade'')) GROUP BY ue.thrower), pst AS (SELECT thrower AS steam_id, SUM(damage) AS dmg FROM utility_events WHERE match_id = :match_id AND kind IN (''he'', ''molotov'') GROUP BY thrower), rp AS (SELECT steam_id, COUNT(*) AS n FROM round_player_sides WHERE match_id = :match_id GROUP BY steam_id) SELECT ps.steam_id AS subject_key, '''' AS dim, CASE WHEN COALESCE(rp.n, 0) > 0 THEN 1.0 * (COALESCE(pst.dmg, 0) + COALESCE(enr.dmg, 0)) / rp.n END AS value FROM player_stats ps LEFT JOIN rp ON rp.steam_id = ps.steam_id LEFT JOIN pst ON pst.steam_id = ps.steam_id LEFT JOIN enr ON enr.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}', 'float1', 'Formula: HE, molotov and incendiary damage to enemies, plus en-route hits, ÷ rounds played. addressed per player.', 'builtin', CURRENT_TIMESTAMP);

-- Unused utility value at death (DESIGN.md 4.7, owner rulings 2026-11-28): the list
-- prices of the six utility items a victim still held at each counted death, over the
-- counted deaths (the deaths seed's k fold, disconnect deaths included). Only the six
-- utility kinds are priced; the prices are the game-file m_nPrice values (metric_constants.go).
INSERT OR IGNORE INTO metrics (name, title, short_name, expr, format, doc, origin, created_at) VALUES
('match_smokes_thrown', 'Smokes thrown', '',
 'SELECT ps.steam_id AS subject_key, '''' AS dim, COALESCE(f.n, 0) AS value FROM player_stats ps LEFT JOIN (SELECT thrower AS steam_id, COUNT(*) AS n FROM utility_events WHERE match_id = :match_id AND kind = ''smoke'' GROUP BY thrower) f ON f.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}',
 'int',
 'Formula: count(utility_events) of kind smoke — smoke detonations thrown by the player. addressed per player.',
 'builtin', CURRENT_TIMESTAMP),
('match_he_thrown', 'HE thrown', '',
 'SELECT ps.steam_id AS subject_key, '''' AS dim, COALESCE(f.n, 0) AS value FROM player_stats ps LEFT JOIN (SELECT thrower AS steam_id, COUNT(*) AS n FROM utility_events WHERE match_id = :match_id AND kind = ''he'' GROUP BY thrower) f ON f.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}',
 'int',
 'Formula: count(utility_events) of kind he — HE detonations thrown by the player. addressed per player.',
 'builtin', CURRENT_TIMESTAMP),
('match_molotovs_thrown', 'Molotovs and incendiaries thrown', '',
 'SELECT ps.steam_id AS subject_key, '''' AS dim, COALESCE(f.n, 0) AS value FROM player_stats ps LEFT JOIN (SELECT thrower AS steam_id, COUNT(*) AS n FROM utility_events WHERE match_id = :match_id AND kind = ''molotov'' GROUP BY thrower) f ON f.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}',
 'int',
 'Formula: count(utility_events) of kind molotov — molotov and incendiary detonations thrown by the player (one stored kind). addressed per player.',
 'builtin', CURRENT_TIMESTAMP),
('match_decoys_thrown', 'Decoys thrown', '',
 'SELECT ps.steam_id AS subject_key, '''' AS dim, COALESCE(f.n, 0) AS value FROM player_stats ps LEFT JOIN (SELECT thrower AS steam_id, COUNT(*) AS n FROM utility_events WHERE match_id = :match_id AND kind = ''decoy'' GROUP BY thrower) f ON f.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}',
 'int',
 'Formula: count(utility_events) of kind decoy — decoy detonations thrown by the player. addressed per player.',
 'builtin', CURRENT_TIMESTAMP),
('match_unused_smoke_at_death', 'Unused smoke value at death', '',
 'SELECT ps.steam_id AS subject_key, '''' AS dim, 1.0*COALESCE(f.util, 0) / NULLIF(COALESCE(f.deaths, 0), 0) AS value FROM player_stats ps LEFT JOIN (WITH {{KILLS_CTE}} SELECT k.match_id, k.victim AS steam_id, COUNT(*) AS deaths, SUM(COALESCE(u.price, 0)) AS util FROM k LEFT JOIN (SELECT match_id, round, steam_id, SUM(CASE WHEN item = ''Smoke Grenade'' THEN {{CONST:UTIL_PRICE_SMOKE}} ELSE 0 END) AS price FROM death_inventory WHERE match_id = :match_id AND kind = ''util'' GROUP BY match_id, round, steam_id) u ON u.match_id = k.match_id AND u.round = k.round AND u.steam_id = k.victim WHERE k.victim <> '''' GROUP BY k.match_id, k.victim) {{PLAYER_FOLD_JOIN}} WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}',
 'currency',
 'Formula: list price of Smoke Grenade held at each death ÷ deaths; NULL with no deaths; lower is better. addressed per player.',
 'builtin', CURRENT_TIMESTAMP),
('match_unused_he_at_death', 'Unused HE value at death', '',
 'SELECT ps.steam_id AS subject_key, '''' AS dim, 1.0*COALESCE(f.util, 0) / NULLIF(COALESCE(f.deaths, 0), 0) AS value FROM player_stats ps LEFT JOIN (WITH {{KILLS_CTE}} SELECT k.match_id, k.victim AS steam_id, COUNT(*) AS deaths, SUM(COALESCE(u.price, 0)) AS util FROM k LEFT JOIN (SELECT match_id, round, steam_id, SUM(CASE WHEN item = ''HE Grenade'' THEN {{CONST:UTIL_PRICE_HE}} ELSE 0 END) AS price FROM death_inventory WHERE match_id = :match_id AND kind = ''util'' GROUP BY match_id, round, steam_id) u ON u.match_id = k.match_id AND u.round = k.round AND u.steam_id = k.victim WHERE k.victim <> '''' GROUP BY k.match_id, k.victim) {{PLAYER_FOLD_JOIN}} WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}',
 'currency',
 'Formula: list price of HE Grenade held at each death ÷ deaths; NULL with no deaths; lower is better. addressed per player.',
 'builtin', CURRENT_TIMESTAMP),
('match_unused_molotov_at_death', 'Unused molotov value at death', '',
 'SELECT ps.steam_id AS subject_key, '''' AS dim, 1.0*COALESCE(f.util, 0) / NULLIF(COALESCE(f.deaths, 0), 0) AS value FROM player_stats ps LEFT JOIN (WITH {{KILLS_CTE}} SELECT k.match_id, k.victim AS steam_id, COUNT(*) AS deaths, SUM(COALESCE(u.price, 0)) AS util FROM k LEFT JOIN (SELECT match_id, round, steam_id, SUM(CASE WHEN item = ''Molotov'' THEN {{CONST:UTIL_PRICE_MOLOTOV}} ELSE 0 END) AS price FROM death_inventory WHERE match_id = :match_id AND kind = ''util'' GROUP BY match_id, round, steam_id) u ON u.match_id = k.match_id AND u.round = k.round AND u.steam_id = k.victim WHERE k.victim <> '''' GROUP BY k.match_id, k.victim) {{PLAYER_FOLD_JOIN}} WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}',
 'currency',
 'Formula: list price of Molotov held at each death ÷ deaths; NULL with no deaths; lower is better. addressed per player.',
 'builtin', CURRENT_TIMESTAMP),
('match_unused_incendiary_at_death', 'Unused incendiary value at death', '',
 'SELECT ps.steam_id AS subject_key, '''' AS dim, 1.0*COALESCE(f.util, 0) / NULLIF(COALESCE(f.deaths, 0), 0) AS value FROM player_stats ps LEFT JOIN (WITH {{KILLS_CTE}} SELECT k.match_id, k.victim AS steam_id, COUNT(*) AS deaths, SUM(COALESCE(u.price, 0)) AS util FROM k LEFT JOIN (SELECT match_id, round, steam_id, SUM(CASE WHEN item = ''Incendiary Grenade'' THEN {{CONST:UTIL_PRICE_INCENDIARY}} ELSE 0 END) AS price FROM death_inventory WHERE match_id = :match_id AND kind = ''util'' GROUP BY match_id, round, steam_id) u ON u.match_id = k.match_id AND u.round = k.round AND u.steam_id = k.victim WHERE k.victim <> '''' GROUP BY k.match_id, k.victim) {{PLAYER_FOLD_JOIN}} WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}',
 'currency',
 'Formula: list price of Incendiary Grenade held at each death ÷ deaths; NULL with no deaths; lower is better. addressed per player.',
 'builtin', CURRENT_TIMESTAMP),
('match_unused_decoy_at_death', 'Unused decoy value at death', '',
 'SELECT ps.steam_id AS subject_key, '''' AS dim, 1.0*COALESCE(f.util, 0) / NULLIF(COALESCE(f.deaths, 0), 0) AS value FROM player_stats ps LEFT JOIN (WITH {{KILLS_CTE}} SELECT k.match_id, k.victim AS steam_id, COUNT(*) AS deaths, SUM(COALESCE(u.price, 0)) AS util FROM k LEFT JOIN (SELECT match_id, round, steam_id, SUM(CASE WHEN item = ''Decoy Grenade'' THEN {{CONST:UTIL_PRICE_DECOY}} ELSE 0 END) AS price FROM death_inventory WHERE match_id = :match_id AND kind = ''util'' GROUP BY match_id, round, steam_id) u ON u.match_id = k.match_id AND u.round = k.round AND u.steam_id = k.victim WHERE k.victim <> '''' GROUP BY k.match_id, k.victim) {{PLAYER_FOLD_JOIN}} WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}',
 'currency',
 'Formula: list price of Decoy Grenade held at each death ÷ deaths; NULL with no deaths; lower is better. addressed per player.',
 'builtin', CURRENT_TIMESTAMP),
('match_unused_utility_at_death', 'Unused utility value at death', '',
 'SELECT ps.steam_id AS subject_key, '''' AS dim, 1.0*COALESCE(f.util, 0) / NULLIF(COALESCE(f.deaths, 0), 0) AS value FROM player_stats ps LEFT JOIN (WITH {{KILLS_CTE}} SELECT k.match_id, k.victim AS steam_id, COUNT(*) AS deaths, SUM(COALESCE(u.price, 0)) AS util FROM k LEFT JOIN (SELECT match_id, round, steam_id, SUM(CASE item WHEN ''Flashbang'' THEN {{CONST:UTIL_PRICE_FLASH}} WHEN ''Smoke Grenade'' THEN {{CONST:UTIL_PRICE_SMOKE}} WHEN ''HE Grenade'' THEN {{CONST:UTIL_PRICE_HE}} WHEN ''Molotov'' THEN {{CONST:UTIL_PRICE_MOLOTOV}} WHEN ''Incendiary Grenade'' THEN {{CONST:UTIL_PRICE_INCENDIARY}} WHEN ''Decoy Grenade'' THEN {{CONST:UTIL_PRICE_DECOY}} END) AS price FROM death_inventory WHERE match_id = :match_id AND kind = ''util'' GROUP BY match_id, round, steam_id) u ON u.match_id = k.match_id AND u.round = k.round AND u.steam_id = k.victim WHERE k.victim <> '''' GROUP BY k.match_id, k.victim) {{PLAYER_FOLD_JOIN}} WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}',
 'currency',
 'Formula: list prices of utility held at each death ÷ deaths; NULL with no deaths; lower is better. addressed per player.',
 'builtin', CURRENT_TIMESTAMP);

-- Profile utility career metrics (P7 Utility panel, DESIGN.md 5.11; 2026-11-29). The
-- match inputs are the per-match numerators the career ratios pool: each copies the
-- counting of the match metric it feeds (flash_success_rate, enemies_blinded_per_flash,
-- enemy_blind_time_per_flash, he_damage_per_he, utility_damage_per_round,
-- unused_utility_at_death). The career rows are sums of the stored counts over the
-- player's matches; ratios divide by the matching stored denominator (NULL on zero).
INSERT OR IGNORE INTO metrics (name, title, short_name, expr, format, doc, origin, created_at) VALUES
('match_flash_successes', 'Flashes that blinded an enemy', '',
 'WITH {{FLASH_PAIR_CTE}}, sc AS (SELECT thrower AS steam_id, COUNT(DISTINCT fseq) AS n FROM fb WHERE NOT (COALESCE(a_side, '''') <> '''' AND a_side = v_side) AND victim <> '''' AND victim <> thrower AND floor_ok = 1 GROUP BY thrower) SELECT ps.steam_id AS subject_key, '''' AS dim, COALESCE(sc.n, 0) AS value FROM player_stats ps LEFT JOIN sc ON sc.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}',
 'int',
 'Formula: count(flashes) that blinded an enemy for 0.3 s or more — this player flashes that succeeded in this match, addressed per player — the per-match input of the career flash success rate.',
 'builtin', CURRENT_TIMESTAMP),
('match_enemies_blinded', 'Enemies blinded by flashes', '',
 'WITH {{FLASH_PAIR_CTE}}, eb AS (SELECT steam_id, COUNT(*) AS n FROM (SELECT DISTINCT thrower AS steam_id, victim, btick FROM fb WHERE NOT (COALESCE(a_side, '''') <> '''' AND a_side = v_side) AND victim <> '''' AND victim <> thrower AND floor_ok = 1) GROUP BY steam_id) SELECT ps.steam_id AS subject_key, '''' AS dim, COALESCE(eb.n, 0) AS value FROM player_stats ps LEFT JOIN eb ON eb.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}',
 'int',
 'Formula: count(distinct enemy blinds of 0.3 s or more) by this player flashes in this match, addressed per player — the per-match input of the career enemies blinded per flash.',
 'builtin', CURRENT_TIMESTAMP),
('match_enemy_blind_ms', 'Enemy blind time (ms)', '',
 'WITH {{FLASH_PAIR_CTE}}, bt AS (SELECT steam_id, SUM(d) AS ms FROM (SELECT thrower AS steam_id, CASE WHEN SUM(dur) > MAX(cap_ms) THEN MAX(cap_ms) ELSE SUM(dur) END AS d FROM fb WHERE NOT (COALESCE(a_side, '''') <> '''' AND a_side = v_side) AND victim <> '''' AND victim <> thrower GROUP BY thrower, fseq, victim) GROUP BY steam_id) SELECT ps.steam_id AS subject_key, '''' AS dim, COALESCE(bt.ms, 0) AS value FROM player_stats ps LEFT JOIN bt ON bt.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}',
 'int',
 'Formula: sum(blind time per enemy per flash, capped at 4.87 s) in whole ms — this player blind time in this match, addressed per player — the input of the career enemy blind time per flash.',
 'builtin', CURRENT_TIMESTAMP),
('match_he_damage', 'HE damage', '',
 'SELECT ps.steam_id AS subject_key, '''' AS dim, COALESCE(ht.dmg, 0) AS value FROM player_stats ps LEFT JOIN (SELECT thrower AS steam_id, SUM(damage) AS dmg FROM utility_events WHERE match_id = :match_id AND kind = ''he'' GROUP BY thrower) ht ON ht.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}',
 'int',
 'Formula: sum(utility_events.damage) of kind he — damage to enemies from this player HE detonations in this match, addressed per player — the numerator of the career HE damage per HE.',
 'builtin', CURRENT_TIMESTAMP),
('match_utility_damage', 'Utility damage (HE, molotov and en-route)', '',
 'WITH enr AS (SELECT ue.thrower AS steam_id, SUM(d.capped_dmg) AS dmg FROM utility_events AS ue JOIN events AS d ON d.match_id = ue.match_id AND d.round = ue.round AND d.kind = ''damage'' AND d.post_match = 0 AND d.attacker = ue.thrower AND d.attacker <> d.victim AND d.tick >= ue.throw_tick AND d.tick < ue.tick AND ue.throw_tick > 0 {{SIDE_JOIN:sa:d:attacker}} {{SIDE_JOIN:sv:d:victim}} WHERE ue.match_id = :match_id AND NOT (COALESCE(sa.side, '''') <> '''' AND sa.side = sv.side) AND ((ue.kind = ''he'' AND d.weapon = ''HE Grenade'') OR (ue.kind = ''molotov'' AND d.weapon IN (''Molotov'', ''Incendiary Grenade'')) OR (ue.kind = ''flash'' AND d.weapon = ''Flashbang'') OR (ue.kind = ''smoke'' AND d.weapon = ''Smoke Grenade'') OR (ue.kind = ''decoy'' AND d.weapon = ''Decoy Grenade'')) GROUP BY ue.thrower), pst AS (SELECT thrower AS steam_id, SUM(damage) AS dmg FROM utility_events WHERE match_id = :match_id AND kind IN (''he'', ''molotov'') GROUP BY thrower) SELECT ps.steam_id AS subject_key, '''' AS dim, COALESCE(pst.dmg, 0) + COALESCE(enr.dmg, 0) AS value FROM player_stats ps LEFT JOIN pst ON pst.steam_id = ps.steam_id LEFT JOIN enr ON enr.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}',
 'int',
 'Formula: HE, molotov and incendiary damage plus en-route hits — this player utility damage in this match, addressed per player — the numerator of the career utility damage per round.',
 'builtin', CURRENT_TIMESTAMP),
('match_unused_utility_value', 'Unused utility value at deaths', '',
 'SELECT ps.steam_id AS subject_key, '''' AS dim, COALESCE(f.util, 0) AS value FROM player_stats ps LEFT JOIN (WITH {{KILLS_CTE}} SELECT k.match_id, k.victim AS steam_id, SUM(COALESCE(u.price, 0)) AS util FROM k LEFT JOIN (SELECT match_id, round, steam_id, SUM(CASE item WHEN ''Flashbang'' THEN {{CONST:UTIL_PRICE_FLASH}} WHEN ''Smoke Grenade'' THEN {{CONST:UTIL_PRICE_SMOKE}} WHEN ''HE Grenade'' THEN {{CONST:UTIL_PRICE_HE}} WHEN ''Molotov'' THEN {{CONST:UTIL_PRICE_MOLOTOV}} WHEN ''Incendiary Grenade'' THEN {{CONST:UTIL_PRICE_INCENDIARY}} WHEN ''Decoy Grenade'' THEN {{CONST:UTIL_PRICE_DECOY}} END) AS price FROM death_inventory WHERE match_id = :match_id AND kind = ''util'' GROUP BY match_id, round, steam_id) u ON u.match_id = k.match_id AND u.round = k.round AND u.steam_id = k.victim WHERE k.victim <> '''' GROUP BY k.match_id, k.victim) {{PLAYER_FOLD_JOIN}} WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}',
 'currency',
 'Formula: sum of the list prices of utility held at each counted death, addressed per player — the numerator of the career unused utility per round.',
 'builtin', CURRENT_TIMESTAMP),
('match_unused_smoke_total', 'Unused smoke value (total)', '',
 'SELECT ps.steam_id AS subject_key, '''' AS dim, COALESCE(f.util, 0) AS value FROM player_stats ps LEFT JOIN (WITH {{KILLS_CTE}} SELECT k.match_id, k.victim AS steam_id, COUNT(*) AS deaths, SUM(COALESCE(u.price, 0)) AS util FROM k LEFT JOIN (SELECT match_id, round, steam_id, SUM(CASE WHEN item = ''Smoke Grenade'' THEN {{CONST:UTIL_PRICE_SMOKE}} ELSE 0 END) AS price FROM death_inventory WHERE match_id = :match_id AND kind = ''util'' GROUP BY match_id, round, steam_id) u ON u.match_id = k.match_id AND u.round = k.round AND u.steam_id = k.victim WHERE k.victim <> '''' GROUP BY k.match_id, k.victim) {{PLAYER_FOLD_JOIN}} WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}',
 'currency',
 'Formula: sum of the list price of Smoke Grenade held at each counted death across the match (a total, not an average); 0 with no deaths; lower is better. addressed per player.',
 'builtin', CURRENT_TIMESTAMP),
('match_unused_he_total', 'Unused HE value (total)', '',
 'SELECT ps.steam_id AS subject_key, '''' AS dim, COALESCE(f.util, 0) AS value FROM player_stats ps LEFT JOIN (WITH {{KILLS_CTE}} SELECT k.match_id, k.victim AS steam_id, COUNT(*) AS deaths, SUM(COALESCE(u.price, 0)) AS util FROM k LEFT JOIN (SELECT match_id, round, steam_id, SUM(CASE WHEN item = ''HE Grenade'' THEN {{CONST:UTIL_PRICE_HE}} ELSE 0 END) AS price FROM death_inventory WHERE match_id = :match_id AND kind = ''util'' GROUP BY match_id, round, steam_id) u ON u.match_id = k.match_id AND u.round = k.round AND u.steam_id = k.victim WHERE k.victim <> '''' GROUP BY k.match_id, k.victim) {{PLAYER_FOLD_JOIN}} WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}',
 'currency',
 'Formula: sum of the list price of HE Grenade held at each counted death across the match (a total, not an average); 0 with no deaths; lower is better. addressed per player.',
 'builtin', CURRENT_TIMESTAMP),
('match_unused_molotov_total', 'Unused molotov value (total)', '',
 'SELECT ps.steam_id AS subject_key, '''' AS dim, COALESCE(f.util, 0) AS value FROM player_stats ps LEFT JOIN (WITH {{KILLS_CTE}} SELECT k.match_id, k.victim AS steam_id, COUNT(*) AS deaths, SUM(COALESCE(u.price, 0)) AS util FROM k LEFT JOIN (SELECT match_id, round, steam_id, SUM(CASE WHEN item = ''Molotov'' THEN {{CONST:UTIL_PRICE_MOLOTOV}} ELSE 0 END) AS price FROM death_inventory WHERE match_id = :match_id AND kind = ''util'' GROUP BY match_id, round, steam_id) u ON u.match_id = k.match_id AND u.round = k.round AND u.steam_id = k.victim WHERE k.victim <> '''' GROUP BY k.match_id, k.victim) {{PLAYER_FOLD_JOIN}} WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}',
 'currency',
 'Formula: sum of the list price of Molotov held at each counted death across the match (a total, not an average); 0 with no deaths; lower is better. addressed per player.',
 'builtin', CURRENT_TIMESTAMP),
('match_unused_incendiary_total', 'Unused incendiary value (total)', '',
 'SELECT ps.steam_id AS subject_key, '''' AS dim, COALESCE(f.util, 0) AS value FROM player_stats ps LEFT JOIN (WITH {{KILLS_CTE}} SELECT k.match_id, k.victim AS steam_id, COUNT(*) AS deaths, SUM(COALESCE(u.price, 0)) AS util FROM k LEFT JOIN (SELECT match_id, round, steam_id, SUM(CASE WHEN item = ''Incendiary Grenade'' THEN {{CONST:UTIL_PRICE_INCENDIARY}} ELSE 0 END) AS price FROM death_inventory WHERE match_id = :match_id AND kind = ''util'' GROUP BY match_id, round, steam_id) u ON u.match_id = k.match_id AND u.round = k.round AND u.steam_id = k.victim WHERE k.victim <> '''' GROUP BY k.match_id, k.victim) {{PLAYER_FOLD_JOIN}} WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}',
 'currency',
 'Formula: sum of the list price of Incendiary Grenade held at each counted death across the match (a total, not an average); 0 with no deaths; lower is better. addressed per player.',
 'builtin', CURRENT_TIMESTAMP),
('match_unused_decoy_total', 'Unused decoy value (total)', '',
 'SELECT ps.steam_id AS subject_key, '''' AS dim, COALESCE(f.util, 0) AS value FROM player_stats ps LEFT JOIN (WITH {{KILLS_CTE}} SELECT k.match_id, k.victim AS steam_id, COUNT(*) AS deaths, SUM(COALESCE(u.price, 0)) AS util FROM k LEFT JOIN (SELECT match_id, round, steam_id, SUM(CASE WHEN item = ''Decoy Grenade'' THEN {{CONST:UTIL_PRICE_DECOY}} ELSE 0 END) AS price FROM death_inventory WHERE match_id = :match_id AND kind = ''util'' GROUP BY match_id, round, steam_id) u ON u.match_id = k.match_id AND u.round = k.round AND u.steam_id = k.victim WHERE k.victim <> '''' GROUP BY k.match_id, k.victim) {{PLAYER_FOLD_JOIN}} WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}',
 'currency',
 'Formula: sum of the list price of Decoy Grenade held at each counted death across the match (a total, not an average); 0 with no deaths; lower is better. addressed per player.',
 'builtin', CURRENT_TIMESTAMP),
('match_unused_utility_total', 'Unused utility value (total)', '',
 'SELECT ps.steam_id AS subject_key, '''' AS dim, COALESCE(f.util, 0) AS value FROM player_stats ps LEFT JOIN (WITH {{KILLS_CTE}} SELECT k.match_id, k.victim AS steam_id, COUNT(*) AS deaths, SUM(COALESCE(u.price, 0)) AS util FROM k LEFT JOIN (SELECT match_id, round, steam_id, SUM(CASE item WHEN ''Flashbang'' THEN {{CONST:UTIL_PRICE_FLASH}} WHEN ''Smoke Grenade'' THEN {{CONST:UTIL_PRICE_SMOKE}} WHEN ''HE Grenade'' THEN {{CONST:UTIL_PRICE_HE}} WHEN ''Molotov'' THEN {{CONST:UTIL_PRICE_MOLOTOV}} WHEN ''Incendiary Grenade'' THEN {{CONST:UTIL_PRICE_INCENDIARY}} WHEN ''Decoy Grenade'' THEN {{CONST:UTIL_PRICE_DECOY}} END) AS price FROM death_inventory WHERE match_id = :match_id AND kind = ''util'' GROUP BY match_id, round, steam_id) u ON u.match_id = k.match_id AND u.round = k.round AND u.steam_id = k.victim WHERE k.victim <> '''' GROUP BY k.match_id, k.victim) {{PLAYER_FOLD_JOIN}} WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}',
 'currency',
 'Formula: sum of the list prices of utility held at each counted death across the match (a total, not an average); 0 with no deaths; lower is better. addressed per player.',
 'builtin', CURRENT_TIMESTAMP);
INSERT OR IGNORE INTO metrics (name, title, short_name, expr, format, doc, origin, created_at) VALUES
('career_flash_success_rate', 'Flash success %', '', '{{CAREER_HEAD}}{{RATIO_STORED:match_flash_successes:match_flashes_thrown}} AS value {{EXISTS_STORED:match_flashes_thrown}}', 'percent', 'Formula: sum(flashes that blinded an enemy) / sum(flashes thrown) — the share of the career flashes that blinded an enemy for 0.3 s or more, addressed per player.', 'builtin', CURRENT_TIMESTAMP),
('career_enemies_blinded_per_flash', 'Enemies blinded per flash', '', '{{CAREER_HEAD}}{{RATIO_STORED:match_enemies_blinded:match_flashes_thrown}} AS value {{EXISTS_STORED:match_flashes_thrown}}', 'float2', 'Formula: sum(enemies blinded) / sum(flashes thrown) — career enemy blinds of 0.3 s or more per flash thrown, addressed per player.', 'builtin', CURRENT_TIMESTAMP),
('career_enemy_blind_time_per_flash', 'Enemy blind time per flash', '', '{{CAREER_HEAD}}{{RATIO_STORED:match_enemy_blind_ms:match_flashes_thrown}} / 1000.0 AS value {{EXISTS_STORED:match_flashes_thrown}}', 'float2', 'Formula: sum(enemy blind time in ms) / 1000 / sum(flashes thrown) — career enemy blind seconds per flash thrown, addressed per player. No 0.3 s floor on time; capped at 4.87 s per enemy per flash.', 'builtin', CURRENT_TIMESTAMP),
('career_team_flash_rate', 'Team flash rate', '', '{{CAREER_HEAD}}{{RATIO_STORED:team_flashes:match_flashes_thrown}} AS value {{EXISTS_STORED:match_flashes_thrown}}', 'float2', 'Formula: sum(team flashes) / sum(flashes thrown) — career teammate blinds of 0.3 s or more from the player''s flashes, per flash thrown; addressed per player. Lower is better; NULL with none thrown.', 'builtin', CURRENT_TIMESTAMP),
('career_blind_kills', 'Blind kills', '', '{{CAREER_HEAD}}{{SUM_STORED:match_blind_kills}} AS value {{EXISTS_STORED:match_blind_kills}}', 'int', 'Formula: sum(blind kills) — career kills of enemies blinded by the flashes of the player, addressed per player.', 'builtin', CURRENT_TIMESTAMP),
('career_flash_assists', 'Flash assists', '', '{{CAREER_HEAD}}{{SUM_STORED:match_flash_assists}} AS value {{EXISTS_STORED:match_flash_assists}}', 'int', 'Formula: sum(flash assists) — career teammate kills of enemies blinded by the flashes of the player, addressed per player.', 'builtin', CURRENT_TIMESTAMP),
('career_avg_flash_assists', 'Average flash assists', '', '{{CAREER_HEAD}}1.0 * {{SUM_STORED:match_flash_assists}} / NULLIF((SELECT COUNT(*) FROM metric(''match_won'')), 0) AS value {{EXISTS_STORED:match_flash_assists}}', 'float1', 'Formula: sum(flash assists) / count(matches) — career flash assists ÷ matches played, addressed per player (no partition) — the per-match average of career_flash_assists.', 'builtin', CURRENT_TIMESTAMP),
('career_self_flashes', 'Self-flashes', '', '{{CAREER_HEAD}}{{SUM_STORED:match_self_flashes}} AS value {{EXISTS_STORED:match_self_flashes}}', 'int', 'Formula: sum(self-flashes) — career blinds the flashes of the player applied to the player, addressed per player. Cost metric (lower is better).', 'builtin', CURRENT_TIMESTAMP),
('career_he_damage_per_he', 'HE damage per HE', '', '{{CAREER_HEAD}}{{RATIO_STORED:match_he_damage:match_he_thrown}} AS value {{EXISTS_STORED:match_he_thrown}}', 'float1', 'Formula: sum(HE damage) / sum(HE thrown) — career damage to enemies per HE detonation, addressed per player.', 'builtin', CURRENT_TIMESTAMP),
('career_utility_damage_per_round', 'Utility damage per round', '', '{{CAREER_HEAD}}{{RATIO_STORED:match_utility_damage:match_rounds}} AS value {{EXISTS_STORED:match_rounds}}', 'float1', 'Formula: sum(utility damage) / sum(rounds recorded) — career HE, molotov and incendiary damage plus en-route hits per round, addressed per player.', 'builtin', CURRENT_TIMESTAMP),
('career_unused_utility_value_per_death', 'Unused utility per death', '', '{{CAREER_HEAD}}{{RATIO_STORED:match_unused_utility_value:match_deaths}} AS value {{EXISTS_STORED:match_unused_utility_value}}',
 'currency',
 'Formula: sum(list value of utility held at deaths) / sum(deaths) — career unused utility per death, addressed per player; lower is better.', 'builtin', CURRENT_TIMESTAMP),
('career_unused_utility_per_round', 'Unused utility per round', '', '{{CAREER_HEAD}}{{RATIO_STORED:match_unused_utility_value:match_rounds}} AS value {{EXISTS_STORED:match_rounds}}', 'currency', 'Formula: sum(list value of utility held at deaths) / sum(rounds recorded) — career unused utility per round, addressed per player; lower is better.', 'builtin', CURRENT_TIMESTAMP),
('career_flashes_thrown', 'Flashes thrown', '', '{{CAREER_HEAD}}{{SUM_STORED:match_flashes_thrown}} AS value {{EXISTS_STORED:match_flashes_thrown}}', 'int', 'Formula: sum(flashes thrown) — career flash detonations thrown by the player, addressed per player.', 'builtin', CURRENT_TIMESTAMP),
('career_smokes_thrown', 'Smokes thrown', '', '{{CAREER_HEAD}}{{SUM_STORED:match_smokes_thrown}} AS value {{EXISTS_STORED:match_smokes_thrown}}', 'int', 'Formula: sum(smokes thrown) — career smoke detonations thrown by the player, addressed per player.', 'builtin', CURRENT_TIMESTAMP),
('career_he_thrown', 'HE thrown', '', '{{CAREER_HEAD}}{{SUM_STORED:match_he_thrown}} AS value {{EXISTS_STORED:match_he_thrown}}', 'int', 'Formula: sum(HE thrown) — career HE detonations thrown by the player, addressed per player.', 'builtin', CURRENT_TIMESTAMP),
('career_molotovs_thrown', 'Molotovs and incendiaries thrown', '', '{{CAREER_HEAD}}{{SUM_STORED:match_molotovs_thrown}} AS value {{EXISTS_STORED:match_molotovs_thrown}}', 'int', 'Formula: sum(molotovs thrown) — career molotov and incendiary detonations thrown by the player, addressed per player.', 'builtin', CURRENT_TIMESTAMP),
('career_decoys_thrown', 'Decoys thrown', '', '{{CAREER_HEAD}}{{SUM_STORED:match_decoys_thrown}} AS value {{EXISTS_STORED:match_decoys_thrown}}', 'int', 'Formula: sum(decoys thrown) — career decoy detonations thrown by the player, addressed per player.', 'builtin', CURRENT_TIMESTAMP);

-- View-aggregate relocation addendum (ME8 exception audit, 2026-11-18):
-- TWO team-subject count builtins — the force card's per-team won /
-- total pairs, the last piece of that card's numbers still computed in
-- the view (the view-aggregate rule's third clause: a value derivable
-- from a stored metric relocates; a pooled ratio seed deliberately does
-- NOT exist here — a zero denominator stores 0, which cannot
-- carry the card's "no force buys" dash, so the honest stored form of
-- the card is its counts). Same INSERT OR IGNORE add-on path (keyed on
-- the UNIQUE name), addressing written explicitly: subject=team,
-- scope=match, no partition, no denominator (a count IS the value).
-- Equivalence with the characterization-pinned Economy card: the
-- sub-line's won/rounds pairs — exact equality to the retired view
-- computation pinned in internal/metrics' econ equivalence test. Every
-- doc is Formula-first, states subject + partition and stays inside the
-- tier-2 doc limit (AGENTS doc rule; no doc hard-codes a count).
INSERT OR IGNORE INTO metrics (name, title, short_name, expr, format, doc, origin, created_at) VALUES
('team_force_wins', 'Force rounds won', '',
 '{{ROLLUP_OPEN}}round_side_classes.match_id AS mid, round_side_classes.team AS grp, SUM(CASE WHEN ((round_side_classes.class = ''force'') AND (rounds.winner = round_side_classes.side)) THEN 1 ELSE 0 END) AS v FROM round_side_classes LEFT JOIN rounds ON round_side_classes.match_id = rounds.match_id AND round_side_classes.round = rounds.number WHERE round_side_classes.match_id = :match_id AND (round_side_classes.team <> '''') {{ROLLUP_CLOSE}}',
 'int',
 'Formula: count(round_side_classes rows joined to rounds WHERE class = force AND winner = side) — force rounds that team won, addressed per team (no partition), over the joined sources.',
 'builtin', CURRENT_TIMESTAMP),
('team_force_rounds', 'Force rounds', '',
 '{{ROLLUP_OPEN}}match_id AS mid, team AS grp, SUM(CASE WHEN (class = ''force'') THEN 1 ELSE 0 END) AS v FROM round_side_classes WHERE round_side_classes.match_id = :match_id AND (team <> '''') {{ROLLUP_CLOSE}}',
 'int',
 'Formula: count(round_side_classes rows WHERE class = force) — that team''s own force-buy rounds, addressed per team (no partition).',
 'builtin', CURRENT_TIMESTAMP);

-- Stage 1 of the Match Summary (DESIGN.md 6.4 M2, owner ruling: no data-confidence
-- gates, so every row shows its value whenever its denominator is above zero). Team
-- rows key on round_side_classes.team (the same players across halves); player rows
-- reuse the kills, deaths and assists counting of the kills, deaths and assists seeds.
INSERT OR IGNORE INTO metrics (name, title, short_name, expr, format, doc, origin, created_at) VALUES
('team_pistol_won', 'Team pistol rounds won', '',
 '{{ROLLUP_OPEN}}round_side_classes.match_id AS mid, round_side_classes.team AS grp, SUM(CASE WHEN ((round_side_classes.class = ''pistol'') AND (rounds.winner = round_side_classes.side)) THEN 1 ELSE 0 END) AS v FROM round_side_classes LEFT JOIN rounds ON round_side_classes.match_id = rounds.match_id AND round_side_classes.round = rounds.number WHERE round_side_classes.match_id = :match_id AND (round_side_classes.team <> '''') {{ROLLUP_CLOSE}}',
 'int',
 'Formula: count(round_side_classes rows joined to rounds WHERE class = pistol AND winner = side) — pistol rounds that team won, addressed per team (no partition), over the joined sources.',
 'builtin', CURRENT_TIMESTAMP),
('team_eco_force_win_rate', 'Team eco and force win %', '',
 '{{ROLLUP_OPEN}}round_side_classes.match_id AS mid, round_side_classes.team AS grp, 1.0*(SUM(CASE WHEN ((round_side_classes.class IN (''eco'', ''force'')) AND (rounds.winner = round_side_classes.side)) THEN 1 ELSE 0 END)) / NULLIF((SUM(CASE WHEN (round_side_classes.class IN (''eco'', ''force'')) THEN 1 ELSE 0 END)), 0) AS v FROM round_side_classes LEFT JOIN rounds ON round_side_classes.match_id = rounds.match_id AND round_side_classes.round = rounds.number WHERE round_side_classes.match_id = :match_id AND (round_side_classes.team <> '''') {{ROLLUP_CLOSE}}',
 'percent',
 'Formula: rounds won on eco or force sides ÷ rounds played on them, addressed per team (no partition), over the joined sources — a percent; the force-only rate is team_force_win_rate.',
 'builtin', CURRENT_TIMESTAMP),
('team_clutch_wins', 'Team clutches won', '',
 '{{CLUTCH_CTE}} {{ROLLUP_OPEN}}rps.match_id AS mid, rsc.team AS grp, SUM(c.won) AS v FROM clutch AS c JOIN round_player_sides AS rps ON rps.match_id = :match_id AND rps.round = c.round AND rps.steam_id = c.steam_id JOIN round_side_classes AS rsc ON rsc.match_id = rps.match_id AND rsc.round = rps.round AND rsc.side = rps.side WHERE rsc.team <> '''' {{ROLLUP_CLOSE}}',
 'int',
 'Formula: sum(clutches.won) over the team players 1vN situations, addressed per team (no partition), over the joined sources — the numerator of team_clutch_win_rate.',
 'builtin', CURRENT_TIMESTAMP),
('team_clutch_situations', 'Team clutch situations', '',
 '{{CLUTCH_CTE}} {{ROLLUP_OPEN}}rps.match_id AS mid, rsc.team AS grp, COUNT(*) AS v FROM clutch AS c JOIN round_player_sides AS rps ON rps.match_id = :match_id AND rps.round = c.round AND rps.steam_id = c.steam_id JOIN round_side_classes AS rsc ON rsc.match_id = rps.match_id AND rsc.round = rps.round AND rsc.side = rps.side WHERE rsc.team <> '''' {{ROLLUP_CLOSE}}',
 'int',
 'Formula: count(clutches) over the team players 1vN situations, addressed per team (no partition), over the joined sources — the denominator of team_clutch_win_rate.',
 'builtin', CURRENT_TIMESTAMP),
('team_bomb_plants', 'Team bomb plants', '',
 '{{ROLLUP_OPEN}}rsc.match_id AS mid, rsc.team AS grp, SUM((SELECT COUNT(*) FROM events AS e JOIN round_player_sides AS rps ON rps.match_id = e.match_id AND rps.round = e.round AND rps.steam_id = e.attacker WHERE e.match_id = rsc.match_id AND e.round = rsc.round AND e.kind = ''bomb_plant'' AND e.post_match = 0 AND rps.side = rsc.side)) AS v FROM round_side_classes AS rsc WHERE rsc.match_id = :match_id AND (rsc.team <> '''') {{ROLLUP_CLOSE}}',
 'int',
 'Formula: count(events WHERE kind = bomb_plant, attacker on that side) — bombs that team planted, addressed per team (no partition), over the joined sources.',
 'builtin', CURRENT_TIMESTAMP),
('team_bomb_defuses', 'Team bomb defuses', '',
 '{{ROLLUP_OPEN}}rsc.match_id AS mid, rsc.team AS grp, SUM((SELECT COUNT(*) FROM events AS e JOIN round_player_sides AS rps ON rps.match_id = e.match_id AND rps.round = e.round AND rps.steam_id = e.attacker WHERE e.match_id = rsc.match_id AND e.round = rsc.round AND e.kind = ''bomb_defuse'' AND e.post_match = 0 AND rps.side = rsc.side)) AS v FROM round_side_classes AS rsc WHERE rsc.match_id = :match_id AND (rsc.team <> '''') {{ROLLUP_CLOSE}}',
 'int',
 'Formula: count(events WHERE kind = bomb_defuse, attacker on that side) — bombs that team defused, addressed per team (no partition), over the joined sources.',
 'builtin', CURRENT_TIMESTAMP),
('match_plus_minus', 'Plus-minus', '',
 'SELECT ps.steam_id AS subject_key, '''' AS dim, COALESCE(k.n, 0) - COALESCE(d.n, 0) AS value FROM player_stats ps LEFT JOIN (WITH {{KILLS_CTE}}, {{KILLS_EK}} SELECT match_id, attacker AS steam_id, COUNT(*) AS n FROM ek GROUP BY match_id, attacker) k ON k.match_id = ps.match_id AND k.steam_id = ps.steam_id LEFT JOIN (WITH {{KILLS_CTE}} SELECT match_id, victim AS steam_id, COUNT(*) AS n FROM k WHERE victim <> '''' GROUP BY match_id, victim) d ON d.match_id = ps.match_id AND d.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}',
 'int',
 'Formula: sum(kills) minus sum(deaths) — kills this player earned minus deaths this player suffered in the match, addressed per player (no partition), over the joined sources.',
 'builtin', CURRENT_TIMESTAMP),
('match_kpr', 'Match kills per round', '',
 'SELECT ps.steam_id AS subject_key, '''' AS dim, 1.0 * COALESCE(k.n, 0) / NULLIF(r.n, 0) AS value FROM player_stats ps LEFT JOIN (WITH {{KILLS_CTE}}, {{KILLS_EK}} SELECT match_id, attacker AS steam_id, COUNT(*) AS n FROM ek GROUP BY match_id, attacker) k ON k.match_id = ps.match_id AND k.steam_id = ps.steam_id LEFT JOIN (SELECT match_id, steam_id, COUNT(*) AS n FROM round_player_sides WHERE match_id = :match_id GROUP BY match_id, steam_id) r ON r.match_id = ps.match_id AND r.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}',
 'float2',
 'Formula: sum(kills) ÷ count(rounds played) in the match, addressed per player (no partition), over the joined sources — kills per round, NULL when the player has no rounds.',
 'builtin', CURRENT_TIMESTAMP),
('match_dpr', 'Match deaths per round', '',
 'SELECT ps.steam_id AS subject_key, '''' AS dim, 1.0 * COALESCE(d.n, 0) / NULLIF(r.n, 0) AS value FROM player_stats ps LEFT JOIN (WITH {{KILLS_CTE}} SELECT match_id, victim AS steam_id, COUNT(*) AS n FROM k WHERE victim <> '''' GROUP BY match_id, victim) d ON d.match_id = ps.match_id AND d.steam_id = ps.steam_id LEFT JOIN (SELECT match_id, steam_id, COUNT(*) AS n FROM round_player_sides WHERE match_id = :match_id GROUP BY match_id, steam_id) r ON r.match_id = ps.match_id AND r.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}',
 'float2',
 'Formula: sum(deaths) ÷ count(rounds played) in the match, addressed per player (no partition), over the joined sources — deaths per round, NULL when the player has no rounds.',
 'builtin', CURRENT_TIMESTAMP),
('match_apr', 'Match assists per round', '',
 'SELECT ps.steam_id AS subject_key, '''' AS dim, 1.0 * COALESCE(a.n, 0) / NULLIF(r.n, 0) AS value FROM player_stats ps LEFT JOIN (WITH {{KILLS_CTE}}, {{KILLS_AK}} SELECT match_id, assister AS steam_id, COUNT(*) AS n FROM ak WHERE assisted_flash = 0 GROUP BY match_id, assister) a ON a.match_id = ps.match_id AND a.steam_id = ps.steam_id LEFT JOIN (SELECT match_id, steam_id, COUNT(*) AS n FROM round_player_sides WHERE match_id = :match_id GROUP BY match_id, steam_id) r ON r.match_id = ps.match_id AND r.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}',
 'float2',
 'Formula: sum(assists) ÷ count(rounds played) in the match, addressed per player (no partition), over the joined sources — cross-team assists per round, NULL when the player has no rounds.',
 'builtin', CURRENT_TIMESTAMP);

-- Stage 2 of the Match Summary (DESIGN.md 6.4 M2): the six team metrics stage 1
-- skipped, and the favourable-signed player z-scores of the three top-player cards.
-- Team rows key on round_side_classes.team through the pt CTE (each player's team,
-- from the round sides). z-scores read the base metric with metric(), joined to the
-- match's player rows so the statement binds :match_id.
INSERT OR IGNORE INTO metrics (name, title, short_name, expr, format, doc, origin, created_at) VALUES
('team_opening_kills', 'Team opening kills', '', 'WITH op AS (SELECT a_steam AS killer, b_steam AS victim FROM kill_tags WHERE kill_tags.match_id = :match_id AND kind = ''opening'' AND a_steam <> '''' AND b_steam <> ''''), pt AS (SELECT DISTINCT rps.match_id AS match_id, rps.steam_id AS steam_id, rsc.team AS team FROM round_player_sides AS rps JOIN round_side_classes AS rsc ON rsc.match_id = rps.match_id AND rsc.round = rps.round AND rsc.side = rps.side WHERE rps.match_id = :match_id AND rsc.team <> '''' AND {{HUMAN:rps.steam_id}}) {{ROLLUP_OPEN}}pt.match_id AS mid, pt.team AS grp, SUM((SELECT COUNT(*) FROM op WHERE op.killer = pt.steam_id)) AS v FROM pt {{ROLLUP_CLOSE}}', 'int', 'Formula: count(kill_tags rows WHERE kind = opening) by the opening killer, summed over the team players, addressed per team (no partition), over the joined sources.', 'builtin', CURRENT_TIMESTAMP),
('team_opening_success_rate', 'Team opening success %', '', 'WITH op AS (SELECT a_steam AS killer, b_steam AS victim FROM kill_tags WHERE kill_tags.match_id = :match_id AND kind = ''opening'' AND a_steam <> '''' AND b_steam <> ''''), pt AS (SELECT DISTINCT rps.match_id AS match_id, rps.steam_id AS steam_id, rsc.team AS team FROM round_player_sides AS rps JOIN round_side_classes AS rsc ON rsc.match_id = rps.match_id AND rsc.round = rps.round AND rsc.side = rps.side WHERE rps.match_id = :match_id AND rsc.team <> '''' AND {{HUMAN:rps.steam_id}}) {{ROLLUP_OPEN}}pt.match_id AS mid, pt.team AS grp, 1.0 * SUM((SELECT COUNT(*) FROM op WHERE op.killer = pt.steam_id)) / NULLIF(SUM((SELECT COUNT(*) FROM op WHERE op.killer = pt.steam_id OR op.victim = pt.steam_id)), 0) AS v FROM pt {{ROLLUP_CLOSE}}', 'percent', 'Formula: team opening kills ÷ team opening attempts, summed over the team players (the opening_success_rate counting), addressed per team (no partition), over the joined sources.', 'builtin', CURRENT_TIMESTAMP),
('team_trade_rate', 'Team trade success %', '', 'WITH pt AS (SELECT DISTINCT rps.match_id AS match_id, rps.steam_id AS steam_id, rsc.team AS team FROM round_player_sides AS rps JOIN round_side_classes AS rsc ON rsc.match_id = rps.match_id AND rsc.round = rps.round AND rsc.side = rps.side WHERE rps.match_id = :match_id AND rsc.team <> '''' AND {{HUMAN:rps.steam_id}}) {{ROLLUP_OPEN}}pt.match_id AS mid, pt.team AS grp, 1.0 * SUM(ps.trade_kills) / NULLIF(SUM(mto.opps), 0) AS v FROM pt JOIN player_stats AS ps ON ps.match_id = pt.match_id AND ps.steam_id = pt.steam_id LEFT JOIN match_trade_opps AS mto ON mto.match_id = ps.match_id AND mto.steam_id = ps.steam_id {{ROLLUP_CLOSE}}', 'percent', 'Formula: sum(trade_kills) ÷ sum(match_trade_opps.opps) over the team players (the trade_rate counting), addressed per team (no partition), over the joined sources.', 'builtin', CURRENT_TIMESTAMP),
('team_utility_damage_per_round', 'Team utility damage per round', '', 'WITH enr AS (SELECT ue.thrower AS steam_id, SUM(d.capped_dmg) AS dmg FROM utility_events AS ue JOIN events AS d ON d.match_id = ue.match_id AND d.round = ue.round AND d.kind = ''damage'' AND d.post_match = 0 AND d.attacker = ue.thrower AND d.attacker <> d.victim AND d.tick >= ue.throw_tick AND d.tick < ue.tick AND ue.throw_tick > 0 {{SIDE_JOIN:sa:d:attacker}} {{SIDE_JOIN:sv:d:victim}} WHERE ue.match_id = :match_id AND NOT (COALESCE(sa.side, '''') <> '''' AND sa.side = sv.side) AND ((ue.kind = ''he'' AND d.weapon = ''HE Grenade'') OR (ue.kind = ''molotov'' AND d.weapon IN (''Molotov'', ''Incendiary Grenade'')) OR (ue.kind = ''flash'' AND d.weapon = ''Flashbang'') OR (ue.kind = ''smoke'' AND d.weapon = ''Smoke Grenade'') OR (ue.kind = ''decoy'' AND d.weapon = ''Decoy Grenade'')) GROUP BY ue.thrower), pst AS (SELECT thrower AS steam_id, SUM(damage) AS dmg FROM utility_events WHERE match_id = :match_id AND kind IN (''he'', ''molotov'') GROUP BY thrower), rp AS (SELECT steam_id, COUNT(*) AS n FROM round_player_sides WHERE match_id = :match_id GROUP BY steam_id), pt AS (SELECT DISTINCT rps.match_id AS match_id, rps.steam_id AS steam_id, rsc.team AS team FROM round_player_sides AS rps JOIN round_side_classes AS rsc ON rsc.match_id = rps.match_id AND rsc.round = rps.round AND rsc.side = rps.side WHERE rps.match_id = :match_id AND rsc.team <> '''' AND {{HUMAN:rps.steam_id}}) {{ROLLUP_OPEN}}pt.match_id AS mid, pt.team AS grp, 1.0 * SUM(COALESCE(pst.dmg, 0) + COALESCE(enr.dmg, 0)) / NULLIF(MAX((SELECT COUNT(DISTINCT rp.round) FROM round_player_sides AS rp JOIN pt AS p2 ON p2.steam_id = rp.steam_id AND p2.match_id = rp.match_id WHERE rp.match_id = pt.match_id AND p2.team = pt.team)), 0) AS v FROM pt LEFT JOIN pst ON pst.steam_id = pt.steam_id LEFT JOIN enr ON enr.steam_id = pt.steam_id {{ROLLUP_CLOSE}}', 'float1', 'Formula: sum(utility damage) of the team players ÷ rounds the team played (the utility_damage_per_round counting), addressed per team (no partition), over the joined sources.', 'builtin', CURRENT_TIMESTAMP),
('team_smokes_thrown', 'Team smokes thrown', '',
 'WITH pt AS (SELECT DISTINCT rps.match_id AS match_id, rps.steam_id AS steam_id, rsc.team AS team FROM round_player_sides AS rps JOIN round_side_classes AS rsc ON rsc.match_id = rps.match_id AND rsc.round = rps.round AND rsc.side = rps.side WHERE rps.match_id = :match_id AND rsc.team <> '''' AND {{HUMAN:rps.steam_id}}), th AS (SELECT thrower AS steam_id, COUNT(*) AS n FROM utility_events WHERE match_id = :match_id AND kind = ''smoke'' GROUP BY thrower) {{ROLLUP_OPEN}}pt.match_id AS mid, pt.team AS grp, SUM(COALESCE(th.n, 0)) AS v FROM pt LEFT JOIN th ON th.steam_id = pt.steam_id {{ROLLUP_CLOSE}}',
 'int',
 'Formula: sum(count of utility_events of kind smoke) over the team players (the smokes_thrown counting), addressed per team (no partition), over the joined sources.',
 'builtin', CURRENT_TIMESTAMP),
('team_he_thrown', 'Team HE thrown', '',
 'WITH pt AS (SELECT DISTINCT rps.match_id AS match_id, rps.steam_id AS steam_id, rsc.team AS team FROM round_player_sides AS rps JOIN round_side_classes AS rsc ON rsc.match_id = rps.match_id AND rsc.round = rps.round AND rsc.side = rps.side WHERE rps.match_id = :match_id AND rsc.team <> '''' AND {{HUMAN:rps.steam_id}}), th AS (SELECT thrower AS steam_id, COUNT(*) AS n FROM utility_events WHERE match_id = :match_id AND kind = ''he'' GROUP BY thrower) {{ROLLUP_OPEN}}pt.match_id AS mid, pt.team AS grp, SUM(COALESCE(th.n, 0)) AS v FROM pt LEFT JOIN th ON th.steam_id = pt.steam_id {{ROLLUP_CLOSE}}',
 'int',
 'Formula: sum(count of utility_events of kind he) over the team players (the he_thrown counting), addressed per team (no partition), over the joined sources.',
 'builtin', CURRENT_TIMESTAMP),
('team_molotovs_thrown', 'Team molotovs and incendiaries thrown', '',
 'WITH pt AS (SELECT DISTINCT rps.match_id AS match_id, rps.steam_id AS steam_id, rsc.team AS team FROM round_player_sides AS rps JOIN round_side_classes AS rsc ON rsc.match_id = rps.match_id AND rsc.round = rps.round AND rsc.side = rps.side WHERE rps.match_id = :match_id AND rsc.team <> '''' AND {{HUMAN:rps.steam_id}}), th AS (SELECT thrower AS steam_id, COUNT(*) AS n FROM utility_events WHERE match_id = :match_id AND kind = ''molotov'' GROUP BY thrower) {{ROLLUP_OPEN}}pt.match_id AS mid, pt.team AS grp, SUM(COALESCE(th.n, 0)) AS v FROM pt LEFT JOIN th ON th.steam_id = pt.steam_id {{ROLLUP_CLOSE}}',
 'int',
 'Formula: sum(count of utility_events of kind molotov) over the team players (the molotovs_thrown counting), addressed per team (no partition), over the joined sources.',
 'builtin', CURRENT_TIMESTAMP),
('team_decoys_thrown', 'Team decoys thrown', '',
 'WITH pt AS (SELECT DISTINCT rps.match_id AS match_id, rps.steam_id AS steam_id, rsc.team AS team FROM round_player_sides AS rps JOIN round_side_classes AS rsc ON rsc.match_id = rps.match_id AND rsc.round = rps.round AND rsc.side = rps.side WHERE rps.match_id = :match_id AND rsc.team <> '''' AND {{HUMAN:rps.steam_id}}), th AS (SELECT thrower AS steam_id, COUNT(*) AS n FROM utility_events WHERE match_id = :match_id AND kind = ''decoy'' GROUP BY thrower) {{ROLLUP_OPEN}}pt.match_id AS mid, pt.team AS grp, SUM(COALESCE(th.n, 0)) AS v FROM pt LEFT JOIN th ON th.steam_id = pt.steam_id {{ROLLUP_CLOSE}}',
 'int',
 'Formula: sum(count of utility_events of kind decoy) over the team players (the decoys_thrown counting), addressed per team (no partition), over the joined sources.',
 'builtin', CURRENT_TIMESTAMP),
('team_util_nades', 'Team grenades thrown', '',
 'WITH pt AS (SELECT DISTINCT rps.match_id AS match_id, rps.steam_id AS steam_id, rsc.team AS team FROM round_player_sides AS rps JOIN round_side_classes AS rsc ON rsc.match_id = rps.match_id AND rsc.round = rps.round AND rsc.side = rps.side WHERE rps.match_id = :match_id AND rsc.team <> '''' AND {{HUMAN:rps.steam_id}}), th AS (SELECT thrower AS steam_id, COUNT(*) AS n FROM utility_events WHERE match_id = :match_id GROUP BY thrower) {{ROLLUP_OPEN}}pt.match_id AS mid, pt.team AS grp, SUM(COALESCE(th.n, 0)) AS v FROM pt LEFT JOIN th ON th.steam_id = pt.steam_id {{ROLLUP_CLOSE}}',
 'int',
 'Formula: sum(count of utility_events, every kind — flashes included) over the team players (the match_util_nades counting), addressed per team (no partition), over the joined sources.',
 'builtin', CURRENT_TIMESTAMP),
('team_flash_assists', 'Team flash assists', '', 'WITH {{FLASH_PAIR_CTE}}, kk AS (SELECT e.round AS round, e.tick AS tick, e.attacker AS attacker, e.victim AS victim, sa.side AS a_side FROM events AS e {{SIDE_JOIN:sa:e:attacker}} {{SIDE_JOIN:sv:e:victim}} WHERE e.match_id = :match_id AND {{LIVE_EVENT:e:kill}} AND e.attacker <> '''' AND e.victim <> '''' AND e.attacker <> e.victim AND NOT (COALESCE(sa.side, '''') <> '''' AND sa.side = sv.side)), fa AS (SELECT steam_id, COUNT(*) AS n FROM (SELECT DISTINCT fb.thrower AS steam_id, kk.tick AS tick, kk.victim AS victim FROM fb JOIN kk ON kk.round = fb.round AND kk.victim = fb.victim AND kk.attacker <> fb.thrower AND kk.a_side = fb.t_side AND kk.tick >= fb.btick AND kk.tick <= fb.dend WHERE COALESCE(fb.t_side, '''') <> '''' AND NOT (COALESCE(fb.a_side, '''') <> '''' AND fb.a_side = fb.v_side) AND fb.victim <> '''' AND fb.victim <> fb.thrower) GROUP BY steam_id), pt AS (SELECT DISTINCT rps.match_id AS match_id, rps.steam_id AS steam_id, rsc.team AS team FROM round_player_sides AS rps JOIN round_side_classes AS rsc ON rsc.match_id = rps.match_id AND rsc.round = rps.round AND rsc.side = rps.side WHERE rps.match_id = :match_id AND rsc.team <> '''' AND {{HUMAN:rps.steam_id}}) {{ROLLUP_OPEN}}pt.match_id AS mid, pt.team AS grp, SUM(COALESCE(fa.n, 0)) AS v FROM pt LEFT JOIN fa ON fa.steam_id = pt.steam_id {{ROLLUP_CLOSE}}', 'int', 'Formula: sum(flash_assists) over the team players (the flash_assists counting), addressed per team (no partition), over the joined sources.', 'builtin', CURRENT_TIMESTAMP),
('match_team_kills', 'Team kills in match', '', 'WITH kv AS (SELECT m.subject_key AS steam_id, m.value AS v FROM metric(''match_kills'') AS m JOIN player_stats AS p ON p.match_id = :match_id AND p.steam_id = m.subject_key) SELECT ps.steam_id AS subject_key, '''' AS dim, SUM(kv.v) AS value FROM player_stats AS ps LEFT JOIN player_stats AS t ON t.match_id = ps.match_id AND t.team = ps.team AND ps.team <> '''' LEFT JOIN kv ON kv.steam_id = t.steam_id WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}} GROUP BY ps.steam_id', 'int', 'Formula: sum(kills) over every player on the same team key in the match, the player included, addressed per player (no partition).', 'builtin', CURRENT_TIMESTAMP),
('match_team_damage', 'Team damage in match', '', 'WITH kv AS (SELECT m.subject_key AS steam_id, m.value AS v FROM metric(''match_total_damage'') AS m JOIN player_stats AS p ON p.match_id = :match_id AND p.steam_id = m.subject_key) SELECT ps.steam_id AS subject_key, '''' AS dim, SUM(kv.v) AS value FROM player_stats AS ps LEFT JOIN player_stats AS t ON t.match_id = ps.match_id AND t.team = ps.team AND ps.team <> '''' LEFT JOIN kv ON kv.steam_id = t.steam_id WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}} GROUP BY ps.steam_id', 'int', 'Formula: sum(total_damage) over every player on the same team key in the match, the player included, addressed per player (no partition).', 'builtin', CURRENT_TIMESTAMP),
('match_team_assists', 'Team assists in match', '', 'WITH kv AS (SELECT m.subject_key AS steam_id, m.value AS v FROM metric(''match_assists'') AS m JOIN player_stats AS p ON p.match_id = :match_id AND p.steam_id = m.subject_key) SELECT ps.steam_id AS subject_key, '''' AS dim, SUM(kv.v) AS value FROM player_stats AS ps LEFT JOIN player_stats AS t ON t.match_id = ps.match_id AND t.team = ps.team AND ps.team <> '''' LEFT JOIN kv ON kv.steam_id = t.steam_id WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}} GROUP BY ps.steam_id', 'int', 'Formula: sum(assists) over every player on the same team key in the match, the player included, addressed per player (no partition).', 'builtin', CURRENT_TIMESTAMP),
('match_kpr_z', 'Match KPR z-score', '', 'WITH b AS (SELECT m.subject_key AS sid, m.value AS x FROM metric(''match_kpr'') AS m JOIN player_stats AS ps ON ps.match_id = :match_id AND ps.steam_id = m.subject_key WHERE m.value IS NOT NULL), mu AS (SELECT AVG(x) AS m FROM b), sd AS (SELECT SQRT(AVG((b.x - mu.m) * (b.x - mu.m))) AS s FROM b, mu) SELECT b.sid AS subject_key, '''' AS dim, CASE WHEN sd.s > 1e-9 THEN (b.x - mu.m) / sd.s END AS value FROM b, mu, sd', 'float2', 'Formula: (x - mean) ÷ population sd over the match''s players with a kills per round value; NULL when sd is 0. addressed per player (no partition), over the joined sources.', 'builtin', CURRENT_TIMESTAMP),
('match_dpr_fz', 'Match DPR favourable z-score', '', 'WITH b AS (SELECT m.subject_key AS sid, m.value AS x FROM metric(''match_dpr'') AS m JOIN player_stats AS ps ON ps.match_id = :match_id AND ps.steam_id = m.subject_key WHERE m.value IS NOT NULL), mu AS (SELECT AVG(x) AS m FROM b), sd AS (SELECT SQRT(AVG((b.x - mu.m) * (b.x - mu.m))) AS s FROM b, mu) SELECT b.sid AS subject_key, '''' AS dim, CASE WHEN sd.s > 1e-9 THEN (mu.m - b.x) / sd.s END AS value FROM b, mu, sd', 'float2', 'Formula: (mean - x) ÷ population sd over the match''s players, so low deaths per round is high; NULL when sd is 0. addressed per player (no partition), over the joined sources.', 'builtin', CURRENT_TIMESTAMP),
('match_apr_z', 'Match APR z-score', '', 'WITH b AS (SELECT m.subject_key AS sid, m.value AS x FROM metric(''match_apr'') AS m JOIN player_stats AS ps ON ps.match_id = :match_id AND ps.steam_id = m.subject_key WHERE m.value IS NOT NULL), mu AS (SELECT AVG(x) AS m FROM b), sd AS (SELECT SQRT(AVG((b.x - mu.m) * (b.x - mu.m))) AS s FROM b, mu) SELECT b.sid AS subject_key, '''' AS dim, CASE WHEN sd.s > 1e-9 THEN (b.x - mu.m) / sd.s END AS value FROM b, mu, sd', 'float2', 'Formula: (x - mean) ÷ population sd over the match''s players with a assists per round value; NULL when sd is 0. addressed per player (no partition), over the joined sources.', 'builtin', CURRENT_TIMESTAMP),
('match_adr_z', 'Match ADR z-score', '', 'WITH b AS (SELECT m.subject_key AS sid, m.value AS x FROM metric(''match_adr'') AS m JOIN player_stats AS ps ON ps.match_id = :match_id AND ps.steam_id = m.subject_key WHERE m.value IS NOT NULL), mu AS (SELECT AVG(x) AS m FROM b), sd AS (SELECT SQRT(AVG((b.x - mu.m) * (b.x - mu.m))) AS s FROM b, mu) SELECT b.sid AS subject_key, '''' AS dim, CASE WHEN sd.s > 1e-9 THEN (b.x - mu.m) / sd.s END AS value FROM b, mu, sd', 'float2', 'Formula: (x - mean) ÷ population sd over the match''s players with a ADR value; NULL when sd is 0. addressed per player (no partition), over the joined sources.', 'builtin', CURRENT_TIMESTAMP),
('match_kast_z', 'Match KAST z-score', '', 'WITH b AS (SELECT m.subject_key AS sid, m.value AS x FROM metric(''match_kast'') AS m JOIN player_stats AS ps ON ps.match_id = :match_id AND ps.steam_id = m.subject_key WHERE m.value IS NOT NULL), mu AS (SELECT AVG(x) AS m FROM b), sd AS (SELECT SQRT(AVG((b.x - mu.m) * (b.x - mu.m))) AS s FROM b, mu) SELECT b.sid AS subject_key, '''' AS dim, CASE WHEN sd.s > 1e-9 THEN (b.x - mu.m) / sd.s END AS value FROM b, mu, sd', 'float2', 'Formula: (x - mean) ÷ population sd over the match''s players with a KAST% value; NULL when sd is 0. addressed per player (no partition), over the joined sources.', 'builtin', CURRENT_TIMESTAMP),
('match_opening_success_z', 'Match opening success z-score', '', 'WITH b AS (SELECT m.subject_key AS sid, m.value AS x FROM metric(''match_opening_success_rate'') AS m JOIN player_stats AS ps ON ps.match_id = :match_id AND ps.steam_id = m.subject_key WHERE m.value IS NOT NULL), mu AS (SELECT AVG(x) AS m FROM b), sd AS (SELECT SQRT(AVG((b.x - mu.m) * (b.x - mu.m))) AS s FROM b, mu) SELECT b.sid AS subject_key, '''' AS dim, CASE WHEN sd.s > 1e-9 THEN (b.x - mu.m) / sd.s END AS value FROM b, mu, sd', 'float2', 'Formula: (x - mean) ÷ population sd over the match''s players with a opening success rate value; NULL when sd is 0. addressed per player (no partition), over the joined sources.', 'builtin', CURRENT_TIMESTAMP),
('match_trade_rate_z', 'Match trade success z-score', '', 'WITH b AS (SELECT m.subject_key AS sid, m.value AS x FROM metric(''match_trade_rate'') AS m JOIN player_stats AS ps ON ps.match_id = :match_id AND ps.steam_id = m.subject_key WHERE m.value IS NOT NULL), mu AS (SELECT AVG(x) AS m FROM b), sd AS (SELECT SQRT(AVG((b.x - mu.m) * (b.x - mu.m))) AS s FROM b, mu) SELECT b.sid AS subject_key, '''' AS dim, CASE WHEN sd.s > 1e-9 THEN (b.x - mu.m) / sd.s END AS value FROM b, mu, sd', 'float2', 'Formula: (x - mean) ÷ population sd over the match''s players with a trade success rate value; NULL when sd is 0. addressed per player (no partition), over the joined sources.', 'builtin', CURRENT_TIMESTAMP),
('match_clutch_wins_z', 'Match clutch wins z-score', '', 'WITH b AS (SELECT m.subject_key AS sid, m.value AS x FROM metric(''match_clutch_wins'') AS m JOIN player_stats AS ps ON ps.match_id = :match_id AND ps.steam_id = m.subject_key WHERE m.value IS NOT NULL), mu AS (SELECT AVG(x) AS m FROM b), sd AS (SELECT SQRT(AVG((b.x - mu.m) * (b.x - mu.m))) AS s FROM b, mu) SELECT b.sid AS subject_key, '''' AS dim, CASE WHEN sd.s > 1e-9 THEN (b.x - mu.m) / sd.s END AS value FROM b, mu, sd', 'float2', 'Formula: (x - mean) ÷ population sd over the match''s players with a clutches won value; NULL when sd is 0. addressed per player (no partition), over the joined sources.', 'builtin', CURRENT_TIMESTAMP);

-- Raw-SQL fold metrics: one raw
-- statement per fold column that the snapshot stores. Each statement
-- returns subject_key, dim and value; NULL is no data (ruling 23).
-- Humans only (ruling Q10), match grain binds :match_id and round grain
-- binds :match_id and :round. Entry kills, entry deaths, best streak and
-- the first kill/death columns are detectors (item 21) and are not here.
-- The two capped-damage folds and money_spent_total differ from the snapshot
-- by ruling (Q3, Q7); shots is verified at the wipe (ruling 24).
INSERT OR IGNORE INTO metrics (name, title, short_name, expr, format, doc, origin, created_at) VALUES
('match_raw_rounds_played', 'Rounds played (raw SQL)', '',
 'WITH agg AS (
SELECT steam_id AS steam_id, COUNT(*) AS n FROM round_player_sides WHERE match_id = :match_id GROUP BY steam_id
)
SELECT p.steam_id AS subject_key, '''' AS dim, COALESCE(agg.n, 0) AS value
FROM players p
LEFT JOIN agg ON agg.steam_id = p.steam_id
WHERE p.match_id = :match_id AND {{HUMAN:p.steam_id}}
ORDER BY p.steam_id',
 'int',
 'Formula: count(round_player_sides rows) — rounds this player appears in, addressed per player — a count.',
 'builtin', CURRENT_TIMESTAMP),
('match_kills_by_weapon', 'Kills by weapon (raw SQL)', '',
 'WITH {{KILLS_CTE}},
{{KILLS_EK}}
SELECT ek.attacker AS subject_key, ek.weapon AS dim, COUNT(*) AS value
FROM ek
WHERE ek.attacker IN (SELECT steam_id FROM players WHERE match_id = :match_id AND is_bot = 0)
GROUP BY ek.attacker, ek.weapon
ORDER BY ek.attacker, ek.weapon',
 'int',
 'Formula: count(enemy kill events by attacker and weapon) — one row per weapon the player killed with, dim = weapon, addressed per player — a count per weapon.',
 'builtin', CURRENT_TIMESTAMP),
('raw_round_kills', 'Round kills (raw SQL)', '',
 'WITH {{KILLS_ROUND}},
{{KILLS_EK}},
agg AS (
SELECT round, attacker AS steam_id, COUNT(*) AS n FROM ek WHERE round = :round GROUP BY round, steam_id
)
SELECT prs.steam_id AS subject_key, '''' AS dim, COALESCE(agg.n, 0) AS value
FROM player_round_stats prs
{{PLAYER_ROUND_ROSTER_JOIN}}
LEFT JOIN agg ON agg.round = prs.round AND agg.steam_id = prs.steam_id
WHERE prs.match_id = :match_id AND prs.round = :round
ORDER BY prs.steam_id',
 'int',
 'Formula: count(enemy kill events by attacker in the round) — kills this player earned in one round, addressed per player per round — a count.',
 'builtin', CURRENT_TIMESTAMP),
('raw_round_assists', 'Round assists (raw SQL)', '',
 'WITH {{KILLS_ROUND}},
rak AS (
  SELECT * FROM k WHERE assister <> '''' AND assister <> victim AND assisted_flash = 0 AND fake = 0
    AND NOT (COALESCE(s_side,'''') <> '''' AND s_side = v_side)
),
agg AS (
SELECT round, assister AS steam_id, COUNT(*) AS n FROM rak WHERE round = :round GROUP BY round, steam_id
)
SELECT prs.steam_id AS subject_key, '''' AS dim, COALESCE(agg.n, 0) AS value
FROM player_round_stats prs
{{PLAYER_ROUND_ROSTER_JOIN}}
LEFT JOIN agg ON agg.round = prs.round AND agg.steam_id = prs.steam_id
WHERE prs.match_id = :match_id AND prs.round = :round
ORDER BY prs.steam_id',
 'int',
 'Formula: count(cross-side, non-flash assists by assister in the round) — assists this player earned in one round, addressed per player per round — a count.',
 'builtin', CURRENT_TIMESTAMP),
('raw_round_deaths', 'Round deaths (raw SQL)', '',
 'WITH {{KILLS_ROUND}},
dk AS (
  SELECT * FROM k WHERE victim <> ''''
),
agg AS (
SELECT round, victim AS steam_id, COUNT(*) AS n FROM dk WHERE round = :round GROUP BY round, steam_id
)
SELECT prs.steam_id AS subject_key, '''' AS dim, COALESCE(agg.n, 0) AS value
FROM player_round_stats prs
{{PLAYER_ROUND_ROSTER_JOIN}}
LEFT JOIN agg ON agg.round = prs.round AND agg.steam_id = prs.steam_id
WHERE prs.match_id = :match_id AND prs.round = :round
ORDER BY prs.steam_id',
 'int',
 'Formula: count(kill events by victim in the round, a disconnect self-kill included: a leaver''s death) — deaths this player suffered in one round, addressed per player per round — a count.',
 'builtin', CURRENT_TIMESTAMP),
('raw_round_survived', 'Round survived (raw SQL)', '',
 'WITH {{KILLS_ROUND}},
dk AS (
  SELECT * FROM k WHERE victim <> ''''
),
agg AS (
SELECT round, victim AS steam_id, COUNT(*) AS n FROM dk WHERE round = :round GROUP BY round, steam_id
)
SELECT prs.steam_id AS subject_key, '''' AS dim, CASE WHEN COALESCE(agg.n, 0) = 0 THEN 1 ELSE 0 END AS value
FROM player_round_stats prs
{{PLAYER_ROUND_ROSTER_JOIN}}
LEFT JOIN agg ON agg.round = prs.round AND agg.steam_id = prs.steam_id
WHERE prs.match_id = :match_id AND prs.round = :round
ORDER BY prs.steam_id',
 'int',
 'Formula: 1 when the player has no death in the round, else 0 — addressed per player per round — a flag.',
 'builtin', CURRENT_TIMESTAMP),
('raw_round_dmg', 'Round damage (raw SQL)', '',
 'WITH {{DAMAGE_ROUND_CTE}},
agg AS (
SELECT round, attacker AS steam_id, SUM(capped_dmg) AS n FROM edmg_r WHERE round = :round GROUP BY round, steam_id
)
SELECT prs.steam_id AS subject_key, '''' AS dim, COALESCE(agg.n, 0) AS value
FROM player_round_stats prs
{{PLAYER_ROUND_ROSTER_JOIN}}
LEFT JOIN agg ON agg.round = prs.round AND agg.steam_id = prs.steam_id
WHERE prs.match_id = :match_id AND prs.round = :round
ORDER BY prs.steam_id',
 'int',
 'Formula: sum(capped damage) over enemy damage events by attacker in the round — damage this player dealt in one round, addressed per player per round — the HP-capped basis.',
 'builtin', CURRENT_TIMESTAMP),
('raw_round_util_dmg', 'Round utility damage (raw SQL)', '',
 'WITH {{DAMAGE_ROUND_CTE}},
agg AS (
SELECT round, attacker AS steam_id, SUM(CASE WHEN weapon IN (''HE Grenade'',''Flashbang'',''Smoke Grenade'',''Molotov'',''Incendiary Grenade'',''Decoy Grenade'') THEN capped_dmg ELSE 0 END) AS n FROM edmg_r WHERE round = :round GROUP BY round, steam_id
)
SELECT prs.steam_id AS subject_key, '''' AS dim, COALESCE(agg.n, 0) AS value
FROM player_round_stats prs
{{PLAYER_ROUND_ROSTER_JOIN}}
LEFT JOIN agg ON agg.round = prs.round AND agg.steam_id = prs.steam_id
WHERE prs.match_id = :match_id AND prs.round = :round
ORDER BY prs.steam_id',
 'int',
 'Formula: sum(capped damage) over the six utility weapons by attacker in the round — addressed per player per round — the HP-capped basis.',
 'builtin', CURRENT_TIMESTAMP),
('raw_round_won', 'Round won (raw SQL)', '',
 'SELECT prs.steam_id AS subject_key, '''' AS dim,
       CASE WHEN rps.side <> '''' AND rps.side = ro.winner AND ro.winner <> '''' THEN 1 ELSE 0 END AS value
FROM ({{PLAYER_ROUND_COLS}} CASE WHEN prs.side <> '''' AND prs.side = (SELECT r.winner FROM rounds r WHERE r.match_id = prs.match_id AND r.number = prs.round) THEN 1 ELSE 0 END AS won
  FROM player_round_stats prs
  LEFT JOIN (SELECT NULL AS match_id, NULL AS round, NULL AS steam_id WHERE 0) {{PLAYER_ROUND_FOLD_JOIN}}
  WHERE prs.match_id = :match_id) prs
{{PLAYER_ROUND_ROSTER_JOIN}}
{{SIDE_JOIN:rps:prs:steam_id}}
LEFT JOIN rounds ro ON ro.match_id = prs.match_id AND ro.number = prs.round
WHERE prs.match_id = :match_id AND prs.round = :round
ORDER BY prs.steam_id',
 'int',
 'Formula: 1 when the player''s side is the round''s winner, else 0 — addressed per player per round — a flag; ties and unknown sides count as no win.',
 'builtin', CURRENT_TIMESTAMP);

-- XvY (alive-count family, reads the clutch CTE's cnt step) and the clutch builtin. Both are raw round-grain statements over player_ticks
-- (binds :match_id and :round). The clutch statement is the retired detector's
-- definition re-expressed as SQL; it reproduces the stored clutches rows of the detector
-- (183 of 183, every field, on the snapshot via a player_ticks proxy). The six clutch metrics
-- below compute the same logic over every round through the clutch CTE that clutch_sql.go splices in.
INSERT OR IGNORE INTO metrics (name, title, short_name, expr, format, doc, origin, created_at) VALUES
('raw_round_xvy', 'XvY (raw SQL)', '',
 '{{CLUTCH_CTE}} SELECT cnt.side AS subject_key, CAST(cnt.tick AS TEXT) AS dim, cnt.n AS value FROM cnt WHERE cnt.match_id = :match_id AND cnt.round = :round ORDER BY cnt.tick, cnt.side',
 'int',
 'Formula: roster (round_player_sides) players per side alive at each kill tick, minus those killed by that tick or disconnected since round start.',
 'builtin', CURRENT_TIMESTAMP),
('raw_round_clutch', 'Clutch (raw SQL)', '',
 'WITH kt AS (SELECT DISTINCT tick FROM events WHERE match_id = :match_id AND round = :round AND kind = ''kill'' AND victim <> ''''), {{SIDE_DOMAIN}}, alv AS (SELECT kt.tick AS tick, rs.side AS side, rs.steam_id AS steam_id FROM kt CROSS JOIN round_player_sides rs LEFT JOIN rounds ro ON ro.match_id = :match_id AND ro.number = :round WHERE rs.match_id = :match_id AND rs.round = :round AND NOT EXISTS (SELECT 1 FROM events k WHERE k.match_id = :match_id AND k.round = :round AND k.kind = ''kill'' AND k.victim = rs.steam_id AND k.tick <= kt.tick) AND NOT EXISTS (SELECT 1 FROM events dc WHERE dc.match_id = :match_id AND dc.kind = ''player_disconnect'' AND dc.attacker = rs.steam_id AND dc.tick >= ro.start_tick AND dc.tick <= kt.tick)), cnt AS (SELECT kt.tick AS tick, sd.side AS side, (SELECT COUNT(*) FROM alv WHERE alv.tick = kt.tick AND alv.side = sd.side) AS n FROM kt CROSS JOIN sd), cand AS (SELECT a.tick AS tick, a.side AS side, b.n AS opp, (SELECT al.steam_id FROM alv al WHERE al.tick = a.tick AND al.side = a.side) AS solo FROM cnt a JOIN cnt b ON b.tick = a.tick AND b.side <> a.side WHERE a.n = 1 AND b.n >= 1), starts AS (SELECT solo, side, MIN(tick) AS start_tick, opp AS size FROM cand GROUP BY solo, side), deaths AS (SELECT victim AS solo, MIN(tick) AS dtick FROM events WHERE match_id = :match_id AND round = :round AND kind = ''kill'' AND victim <> '''' GROUP BY victim), wont AS (SELECT s.solo AS solo, MIN(z.tick) AS wtick FROM starts s JOIN cnt z ON z.side <> s.side AND z.n = 0 AND z.tick > s.start_tick GROUP BY s.solo), ended AS (SELECT s.solo AS solo, s.side AS side, s.start_tick AS start_tick, s.size AS size, CASE WHEN d.dtick IS NOT NULL AND (w.wtick IS NULL OR d.dtick <= w.wtick) THEN ''lost'' WHEN w.wtick IS NOT NULL THEN ''won'' ELSE ''round'' END AS how, CASE WHEN d.dtick IS NOT NULL AND (w.wtick IS NULL OR d.dtick <= w.wtick) THEN d.dtick WHEN w.wtick IS NOT NULL THEN w.wtick ELSE r.end_tick END AS end_tick, r.winner AS winner, r.equip_ct AS equip_ct, r.equip_t AS equip_t FROM starts s LEFT JOIN deaths d ON d.solo = s.solo LEFT JOIN wont w ON w.solo = s.solo JOIN rounds r ON r.match_id = :match_id AND r.number = :round), clutch AS (SELECT e.solo AS steam_id, e.side AS side, e.start_tick AS start_tick, e.end_tick AS end_tick, e.size AS size, e.how AS how, CASE WHEN e.how = ''won'' THEN 1 WHEN e.how = ''lost'' THEN 0 WHEN e.winner = e.side THEN 1 ELSE 0 END AS won, CASE WHEN e.side = ''ct'' THEN e.equip_ct ELSE e.equip_t END AS equip FROM ended e) SELECT c.steam_id AS subject_key, '''' AS dim, c.size AS value, :round AS round, c.size AS size, c.start_tick AS start_tick, c.end_tick AS end_tick, c.won AS won, CASE WHEN c.how = ''lost'' THEN 0 WHEN EXISTS (SELECT 1 FROM events hv WHERE hv.match_id = :match_id AND hv.round = :round AND hv.kind = ''damage'' AND hv.victim = c.steam_id AND hv.tick <= c.end_tick AND json_extract(hv.detail_json, ''$.health'') IS NOT NULL) THEN MIN(100, MAX(1, (SELECT pt.hp FROM player_ticks pt WHERE pt.match_id = :match_id AND pt.round = :round AND pt.steam_id = c.steam_id AND pt.tick <= c.end_tick ORDER BY pt.tick DESC LIMIT 1))) ELSE MIN(100, MAX(1, 100 - COALESCE((SELECT SUM(dh.dmg) FROM events dh WHERE dh.match_id = :match_id AND dh.round = :round AND dh.kind = ''damage'' AND dh.victim = c.steam_id AND dh.tick > c.start_tick AND (c.how = ''round'' OR dh.tick <= c.end_tick)), 0))) END AS hp_left, (SELECT CASE WHEN bs.p >= 0 THEN CASE WHEN bs.en < 0 THEN ''planted'' ELSE ''none'' END WHEN bs.dr >= 0 AND bs.dr > bs.pu THEN ''dropped'' ELSE ''carried'' END FROM (SELECT COALESCE(MAX(CASE WHEN kind = ''bomb_plant'' THEN tick END), -1) AS p, COALESCE(MAX(CASE WHEN kind IN (''bomb_explode'', ''bomb_defuse'') THEN tick END), -1) AS en, COALESCE(MAX(CASE WHEN kind = ''bomb_drop'' THEN tick END), -1) AS dr, COALESCE(MAX(CASE WHEN kind = ''bomb_pickup'' THEN tick END), -1) AS pu FROM events WHERE match_id = :match_id AND round = :round AND kind IN (''bomb_plant'', ''bomb_explode'', ''bomb_defuse'', ''bomb_drop'', ''bomb_pickup'') AND tick <= c.start_tick) bs) AS bomb_state, c.equip AS equip, (SELECT CASE WHEN COUNT(*) = 0 THEN ''null'' ELSE ''['' || group_concat(k.tick, '','') || '']'' END FROM (SELECT ev.tick AS tick FROM events ev WHERE ev.match_id = :match_id AND ev.round = :round AND ev.kind = ''kill'' AND ev.attacker = c.steam_id AND ev.victim <> '''' AND ev.tick > c.start_tick AND (ev.tick < c.end_tick OR (c.how <> ''lost'' AND ev.tick <= c.end_tick)) ORDER BY ev.tick) k) AS kill_ticks, (SELECT p.name FROM players p WHERE p.match_id = :match_id AND p.steam_id = c.steam_id LIMIT 1) AS name, c.start_tick AS replay_anchor FROM clutch c ORDER BY c.start_tick',
 'int',
 'Formula: one row per 1vN clutch: the sole alive player on a side with an opponent alive, ending at their death, the last opponent''s death or round end — value = opponents alive at start (N).',
 'builtin', CURRENT_TIMESTAMP);

-- Round-grain statistics as metrics. Each statement binds :match_id and :round (ruling 20) and
-- returns the reserved columns subject_key, dim and value (ruling 22). An
-- absent value is NULL, shown as a dash, never a fabricated zero (ruling 23).
-- They are the M19, M22, M30, M31, M36 and M37 round-grain series of the
-- Economy, Utility, RoundDetail and CompareRounds views.
INSERT OR IGNORE INTO metrics (name, title, short_name, expr, format, doc, origin, created_at) VALUES
('raw_round_econ_series', 'Round economy series (raw SQL)', '',
 'WITH {{SIDE_DOMAIN}}
SELECT sd.side AS subject_key, ''equip'' AS dim, re.equip_value AS value
FROM sd LEFT JOIN round_economy re ON re.match_id = :match_id AND re.round = :round AND re.side = sd.side
UNION ALL
SELECT sd.side AS subject_key, ''networth'' AS dim, re.equip_value + re.money_sampled_sum AS value
FROM sd LEFT JOIN round_economy re ON re.match_id = :match_id AND re.round = :round AND re.side = sd.side
ORDER BY subject_key, dim',
 'currency',
 'Formula: per side per round, equip = round_economy.equip_value; networth = equip_value + money_sampled_sum. Dash when the side has no round_economy row.',
 'builtin', CURRENT_TIMESTAMP),
('raw_round_side_deaths', 'Round deaths by side (raw SQL)', '',
 'WITH {{SIDE_DOMAIN}},
pr AS (
  SELECT rps.side AS side, prs.deaths AS deaths
  FROM ({{PLAYER_ROUND_COLS}} COALESCE(f.deaths, 0) AS deaths
  FROM player_round_stats prs
  LEFT JOIN (WITH {{KILLS_CTE}},
{{KILLS_EK}},
fold AS (
    SELECT match_id, round, victim AS steam_id, ''deaths'' AS f, COUNT(*) AS n FROM k WHERE victim <> '''' GROUP BY match_id, round, victim
  )
  {{ROUND_FOLD_PIVOT:deaths}}) {{PLAYER_ROUND_FOLD_JOIN}}
  WHERE prs.match_id = :match_id) prs
  JOIN round_player_sides rps ON rps.match_id = prs.match_id AND rps.round = prs.round AND rps.steam_id = prs.steam_id
  {{PLAYER_ROUND_ROSTER_JOIN}}
  WHERE prs.match_id = :match_id AND prs.round = :round
)
SELECT sd.side AS subject_key, '''' AS dim, (SELECT SUM(pr.deaths) FROM pr WHERE pr.side = sd.side) AS value
FROM sd ORDER BY sd.side',
 'int',
 'Formula: sum(deaths) over human players sampled on the side in the round. Dash when no human of that side is sampled; 0 is a real zero.',
 'builtin', CURRENT_TIMESTAMP),
('raw_round_side_util_dmg', 'Round utility damage by side (raw SQL)', '',
 'WITH {{SIDE_DOMAIN}},
rp AS (
  SELECT rps.side AS side, rps.steam_id AS steam_id
  FROM round_player_sides rps

  WHERE rps.match_id = :match_id AND rps.round = :round AND {{HUMAN:rps.steam_id}}
),
ud AS (
  SELECT rp.side AS side, SUM(ue.damage) AS v
  FROM utility_events ue JOIN rp ON rp.steam_id = ue.thrower
  WHERE ue.match_id = :match_id AND ue.round = :round
  GROUP BY rp.side
)
SELECT sd.side AS subject_key, '''' AS dim,
  CASE WHEN EXISTS (SELECT 1 FROM rp WHERE rp.side = sd.side) THEN COALESCE((SELECT ud.v FROM ud WHERE ud.side = sd.side), 0) END AS value
FROM sd ORDER BY sd.side',
 'int',
 'Formula: sum(utility_events.damage) by the thrower''s round side, human throwers only. Dash when no human of that side is sampled; 0 when it threw nothing.',
 'builtin', CURRENT_TIMESTAMP),
('raw_round_side_blind_ms', 'Round blind time by side (raw SQL)', '',
 'WITH {{SIDE_DOMAIN}},
rp AS (
  SELECT rps.side AS side, rps.steam_id AS steam_id
  FROM round_player_sides rps

  WHERE rps.match_id = :match_id AND rps.round = :round AND {{HUMAN:rps.steam_id}}
),
ud AS (
  SELECT rp.side AS side, SUM(ue.flash_ms) AS v
  FROM utility_events ue JOIN rp ON rp.steam_id = ue.thrower
  WHERE ue.match_id = :match_id AND ue.round = :round
  GROUP BY rp.side
)
SELECT sd.side AS subject_key, '''' AS dim,
  CASE WHEN EXISTS (SELECT 1 FROM rp WHERE rp.side = sd.side) THEN COALESCE((SELECT ud.v FROM ud WHERE ud.side = sd.side), 0) END AS value
FROM sd ORDER BY sd.side',
 'int',
 'Formula: sum(utility_events.flash_ms) by the thrower''s round side, human throwers, whole ms. Not enemy-gated. Dash when no human of that side is sampled.',
 'builtin', CURRENT_TIMESTAMP),
('raw_round_side_money_mean', 'Round money mean by side (raw SQL)', '',
 'WITH {{SIDE_DOMAIN}}
SELECT sd.side AS subject_key, '''' AS dim,
  CASE WHEN re.money_samples > 0 THEN CAST(re.money_sampled_sum AS REAL) / re.money_samples END AS value
FROM sd LEFT JOIN round_economy re ON re.match_id = :match_id AND re.round = :round AND re.side = sd.side
ORDER BY sd.side',
 'currency',
 'Formula: money_sampled_sum / money_samples per side per round, the mean sampled money per player. Dash when the side has no money samples.',
 'builtin', CURRENT_TIMESTAMP),
('raw_round_score_through', 'Round score through round (raw SQL)', '',
 'SELECT ''ct'' AS subject_key, '''' AS dim, COUNT(*) AS value FROM rounds WHERE match_id = :match_id AND number >= 1 AND number <= :round AND winner = ''ct''
UNION ALL
SELECT ''t'' AS subject_key, '''' AS dim, COUNT(*) AS value FROM rounds WHERE match_id = :match_id AND number >= 1 AND number <= :round AND winner = ''t''',
 'int',
 'Formula: count(counted rounds 1..round with winner = side) — the side''s cumulative round wins through this round, one row per side per round; ties and unknown winners count for neither.',
 'builtin', CURRENT_TIMESTAMP),
('raw_round_kills_total', 'Round kills total (raw SQL)', '',
 'SELECT '''' AS subject_key, '''' AS dim, COUNT(*) AS value FROM events WHERE match_id = :match_id AND round = :round AND kind = ''kill''',
 'int',
 'Formula: count(events WHERE kind = ''kill'') in the round — every kill the round lists, one row per round, match-wide (no subject) — a count.',
 'builtin', CURRENT_TIMESTAMP),
('raw_round_util_summary', 'Round utility summary (raw SQL)', '',
 'WITH rd AS (SELECT 1 AS present FROM rounds WHERE match_id = :match_id AND number = :round),
u AS (
  SELECT COUNT(*) AS nades, COALESCE(SUM(ue.damage), 0) AS dmg, COALESCE(SUM(ue.flash_ms), 0) AS flash
  FROM utility_events ue
  WHERE ue.match_id = :match_id AND ue.round = :round AND ue.thrower <> ''''
    AND NOT is_bot_key(ue.thrower)
)
SELECT '''' AS subject_key, ''nades'' AS dim, CASE WHEN EXISTS (SELECT 1 FROM rd) THEN u.nades END AS value FROM u
UNION ALL
SELECT '''' AS subject_key, ''dmg'' AS dim, CASE WHEN EXISTS (SELECT 1 FROM rd) THEN u.dmg END AS value FROM u
UNION ALL
SELECT '''' AS subject_key, ''flash'' AS dim, CASE WHEN EXISTS (SELECT 1 FROM rd) THEN u.flash END AS value FROM u
ORDER BY dim',
 'int',
 'Formula: per round, nades = count of utility_events, dmg = sum of damage, flash = sum of flash_ms, human throwers only. Dash when the round is absent.',
 'builtin', CURRENT_TIMESTAMP),
-- Round-grain deaths for the Economy view.
-- Enumerates player_round_stats, the analyzer's own per-round record
-- (one row per counted human × round, carrying that round's side sample),
-- so a player with no death in the round is a real 0, never absent. The
-- death rule is the analyzer's (analytics/rounds.go): every kill whose
-- victim is set (a disconnect self-kill of a leaver is a death too). dim is the side
-- the player was sampled on that round ('' when the round has no sample).
('raw_round_player_round_deaths', 'Deaths per round by side (raw SQL)', '',
 'WITH k AS (
  SELECT e.victim, e.attacker, e.weapon, e.tick,
         {{FAKE_KILL}}
  FROM events e
  {{DISCONNECT_JOIN}}
  WHERE e.match_id = :match_id AND e.round = :round AND {{LIVE_EVENT:e:kill}}
),
dk AS (
  SELECT victim AS steam_id, COUNT(*) AS n FROM k WHERE victim <> '''' GROUP BY victim
)
SELECT prs.steam_id AS subject_key, prs.side AS dim, COALESCE(dk.n, 0) AS value
FROM player_round_stats prs
{{PLAYER_ROUND_ROSTER_JOIN}}
LEFT JOIN dk ON dk.steam_id = prs.steam_id
WHERE prs.match_id = :match_id AND prs.round = :round
ORDER BY prs.steam_id',
 'int',
 'Formula: count(kill events whose victim is the player, in the round, a disconnect self-kill included: a leaver''s death) — deaths this player suffered in one round, addressed per player and keyed by the side they were sampled on (dim = ct or t; a round with no side sample is dim ''). A count; 0 is a real zero.',
 'builtin', CURRENT_TIMESTAMP);

-- Advanced platform: declarative plugin registry (plan M5 §2.7 v1). One
-- row per installed plugin; invalid/missing bundles keep their row with
-- error set (ListPlugins never silently drops).
--
-- Plugin metrics live in the `metrics` table above (origin='plugin',
-- plugin_id=<this id>) — this section only owns the registry.
-- enable=1 ⇔ the plugin's metric rows are present.

CREATE TABLE IF NOT EXISTS plugins (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL DEFAULT '',
	version TEXT NOT NULL DEFAULT '',
	path TEXT NOT NULL DEFAULT '',
	hash TEXT NOT NULL DEFAULT '',
	enabled INTEGER NOT NULL DEFAULT 1,
	error TEXT NOT NULL DEFAULT '',
	installed_at DATETIME
);

-- Per-match inputs of the per-player profile metrics. Match scope, one row per player per dim: the career metric
-- sums these through metric('...') (ratio of sums, never a mean of per-match
-- values). dim convention: the raw split value as the career row carries it
-- (ps.map = the map name, prs.side = ct/t/'', events.weapon = the weapon name).
INSERT OR IGNORE INTO metrics (name, title, short_name, expr, format, doc, origin, created_at) VALUES
('match_won', 'Match won', '', 'SELECT ps.steam_id AS subject_key, '''' AS dim, ps.won AS value FROM player_stats ps WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}', 'int', 'Formula: won — 1 when the player won this match, 0 otherwise, addressed per player (no partition) — the per-match input of Win % and Matches.', 'builtin', CURRENT_TIMESTAMP),
('match_trade_opps', 'Trade opportunities', '', 'SELECT ps.steam_id AS subject_key, '''' AS dim, COALESCE(mto.opps, 0) AS value FROM player_stats ps LEFT JOIN match_trade_opps mto ON mto.match_id = ps.match_id AND mto.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}', 'int', 'Formula: match_trade_opps.opps — trade opportunities this player had in this match, addressed per player (no partition); a player with no row counts 0.', 'builtin', CURRENT_TIMESTAMP),
('match_trade_mate_deaths', 'Trade mate deaths', '', 'SELECT ps.steam_id AS subject_key, '''' AS dim, COALESCE(mto.mate_deaths, 0) AS value FROM player_stats ps LEFT JOIN match_trade_opps mto ON mto.match_id = ps.match_id AND mto.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}', 'int', 'Formula: sum(match_trade_opps.mate_deaths) — the player''s deaths with a teammate still alive, addressed per player (no partition); the traded-death rate''s denominator. No row counts 0.', 'builtin', CURRENT_TIMESTAMP),
('match_clutch_wins', 'Clutches won', '', '{{CLUTCH_CTE}} {{CLUTCH_STAT:SUM(c.won)}}', 'int', 'Formula: sum(clutches.won) — clutches this player won in this match, addressed per player (no partition) — the numerator of the career Clutch win %.', 'builtin', CURRENT_TIMESTAMP),
('match_clutch_win_rate', 'Clutch win % in match', '', '{{CLUTCH_CTE}} SELECT c.steam_id AS subject_key, '''' AS dim, 1.0 * SUM(c.won) / NULLIF(COUNT(*), 0) AS value FROM clutch c WHERE {{HUMAN:c.steam_id:c.steam_id}} GROUP BY c.steam_id', 'percent', 'Formula: clutches won ÷ clutch situations — the share of clutch situations this player won in this match, NULL with none, addressed per player (no partition). A percent.', 'builtin', CURRENT_TIMESTAMP),
('match_kast_flags', 'KAST flags', '', 'SELECT r.steam_id AS subject_key, '''' AS dim, SUM(r.kast) AS value FROM player_round_stats r WHERE r.match_id = :match_id AND {{HUMAN:r.steam_id}} GROUP BY r.steam_id', 'int', 'Formula: sum(player_round_stats.kast) — rounds with a K, A, T or S this player had in this match, addressed per player (no partition) — the numerator of career KAST%.', 'builtin', CURRENT_TIMESTAMP),
('match_rounds', 'Rounds recorded', '', 'SELECT r.steam_id AS subject_key, '''' AS dim, COUNT(*) AS value FROM player_round_stats r WHERE r.match_id = :match_id AND {{HUMAN:r.steam_id}} GROUP BY r.steam_id', 'int', 'Formula: count(player_round_stats) — rounds this player has a stored round row for in this match, addressed per player (no partition) — the denominator of career ADR and KAST%.', 'builtin', CURRENT_TIMESTAMP),
('match_map_won', 'Match won by map', '', 'SELECT ps.steam_id AS subject_key, ps.map AS dim, ps.won AS value FROM player_stats ps WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}', 'int', 'Formula: won, partitioned by map — 1 when the player won this match on that map, 0 otherwise, addressed per player, dim = the map name (player_stats.map). Input of the career map splits.', 'builtin', CURRENT_TIMESTAMP),
('match_map_rounds', 'Rounds by map', '', 'SELECT ps.steam_id AS subject_key, ps.map AS dim, (SELECT COUNT(*) FROM player_round_stats d WHERE d.match_id = ps.match_id AND d.steam_id = ps.steam_id) AS value FROM player_stats ps WHERE ps.match_id = :match_id AND {{HUMAN:ps.steam_id}}', 'int', 'Formula: count(player_round_stats) partitioned by map — stored round rows this player has in this match, addressed per player, dim = the map name. Denominator of career map ADR.', 'builtin', CURRENT_TIMESTAMP),
('match_map_damage', 'Damage by map', '', 'SELECT m.subject_key AS subject_key, ps.map AS dim, m.value AS value FROM metric(''match_total_damage'') m JOIN player_stats ps ON ps.match_id = :match_id AND ps.steam_id = m.subject_key WHERE {{HUMAN:ps.steam_id}}', 'int', 'Formula: total_damage (read through metric) partitioned by map, dim = the map name — this match''s damage, addressed per player. Numerator of career map ADR.', 'builtin', CURRENT_TIMESTAMP),
('match_map_kills', 'Kills by map', '', 'SELECT m.subject_key AS subject_key, ps.map AS dim, m.value AS value FROM metric(''match_kills'') m JOIN player_stats ps ON ps.match_id = :match_id AND ps.steam_id = m.subject_key WHERE {{HUMAN:ps.steam_id}}', 'int', 'Formula: kills (read through metric) partitioned by map, dim = the map name — this match''s kills, addressed per player. Numerator of career map K/D.', 'builtin', CURRENT_TIMESTAMP),
('match_map_deaths', 'Deaths by map', '', 'SELECT m.subject_key AS subject_key, ps.map AS dim, m.value AS value FROM metric(''match_deaths'') m JOIN player_stats ps ON ps.match_id = :match_id AND ps.steam_id = m.subject_key WHERE {{HUMAN:ps.steam_id}}', 'int', 'Formula: deaths (read through metric) partitioned by map, dim = the map name — this match''s deaths, addressed per player. Denominator of career map K/D.', 'builtin', CURRENT_TIMESTAMP),
('match_side_rounds', 'Rounds by side', '', 'SELECT r.steam_id AS subject_key, r.side AS dim, COUNT(*) AS value FROM player_round_stats r WHERE r.match_id = :match_id AND {{HUMAN:r.steam_id}} GROUP BY r.steam_id, r.side', 'int', 'Formula: count(player_round_stats) partitioned by side — rounds this player played on that side in this match, addressed per player, dim = the side (ct, t or empty).', 'builtin', CURRENT_TIMESTAMP),
('match_side_won', 'Rounds won by side', '', 'SELECT r.steam_id AS subject_key, r.side AS dim, SUM(CASE WHEN r.side <> '''' AND r.side = rd.winner THEN 1 ELSE 0 END) AS value FROM player_round_stats r LEFT JOIN rounds rd ON rd.match_id = r.match_id AND rd.number = r.round WHERE r.match_id = :match_id AND {{HUMAN:r.steam_id}} GROUP BY r.steam_id, r.side', 'int', 'Formula: sum(won) partitioned by side — rounds this player won on that side in this match (side = the round winner), addressed per player, dim = the side.', 'builtin', CURRENT_TIMESTAMP),
('match_side_kast', 'KAST flags by side', '', 'SELECT r.steam_id AS subject_key, r.side AS dim, SUM(r.kast) AS value FROM player_round_stats r WHERE r.match_id = :match_id AND {{HUMAN:r.steam_id}} GROUP BY r.steam_id, r.side', 'int', 'Formula: sum(kast) partitioned by side — KAST rounds this player had on that side in this match, addressed per player, dim = the side.', 'builtin', CURRENT_TIMESTAMP),
('match_side_kills', 'Kills by side', '', 'WITH {{KILLS_CTE}} SELECT r.steam_id AS subject_key, r.side AS dim, SUM(COALESCE(f.n, 0)) AS value FROM player_round_stats r LEFT JOIN (SELECT round, attacker AS steam_id, COUNT(*) AS n FROM k WHERE attacker <> '''' AND attacker <> victim AND {{TEAM_FREE}} GROUP BY round, attacker) f ON f.round = r.round AND f.steam_id = r.steam_id WHERE r.match_id = :match_id AND {{HUMAN:r.steam_id}} GROUP BY r.steam_id, r.side', 'int', 'Formula: sum(kills) partitioned by side — enemy kills this player made in the rounds they played on that side in this match, addressed per player, dim = the side (the side-kill rule of side K/D).', 'builtin', CURRENT_TIMESTAMP),
('match_side_deaths', 'Deaths by side', '', 'WITH {{KILLS_CTE}} SELECT r.steam_id AS subject_key, r.side AS dim, SUM(COALESCE(f.n, 0)) AS value FROM player_round_stats r LEFT JOIN (SELECT round, victim AS steam_id, COUNT(*) AS n FROM k WHERE victim <> '''' GROUP BY round, victim) f ON f.round = r.round AND f.steam_id = r.steam_id WHERE r.match_id = :match_id AND {{HUMAN:r.steam_id}} GROUP BY r.steam_id, r.side', 'int', 'Formula: sum(deaths) partitioned by side — deaths this player had in the rounds they played on that side in this match, addressed per player, dim = the side.', 'builtin', CURRENT_TIMESTAMP),
('match_trade_involvement_per_round', 'Trade involvement per round in match', '', 'SELECT t.subject_key AS subject_key, '''' AS dim, CASE WHEN r.value > 0 THEN 1.0 * (t.value + d.value) / r.value END AS value FROM metric(''match_trade_kills'') AS t JOIN metric(''match_traded_deaths'') AS d ON d.subject_key = t.subject_key JOIN metric(''match_rounds'') AS r ON r.subject_key = t.subject_key JOIN player_stats AS ps ON ps.match_id = :match_id AND ps.steam_id = t.subject_key',
 'float2',
 'Formula: (trade kills + traded deaths) / rounds recorded in this match, addressed per player, no partition; NULL with no rounds.', 'builtin', CURRENT_TIMESTAMP),
('match_side_plus_minus', 'Plus-minus by side', '',
 'WITH {{KILLS_CTE}}, kd AS (SELECT round, attacker AS steam_id, 1 AS s FROM k WHERE attacker <> '''' AND attacker <> victim AND {{TEAM_FREE}} UNION ALL SELECT round, victim AS steam_id, -1 AS s FROM k WHERE victim <> '''') SELECT r.steam_id AS subject_key, r.side AS dim, SUM(COALESCE(f.s, 0)) AS value FROM player_round_stats r LEFT JOIN (SELECT round, steam_id, SUM(s) AS s FROM kd GROUP BY round, steam_id) f ON f.round = r.round AND f.steam_id = r.steam_id WHERE r.match_id = :match_id AND {{HUMAN:r.steam_id}} GROUP BY r.steam_id, r.side',
 'int',
 'Kills minus deaths in the rounds addressed per player on each side (dim = side).',
 'builtin', CURRENT_TIMESTAMP),
('match_side_dmg', 'Capped damage by side', '', 'WITH edmg AS (SELECT e.round, e.attacker, e.capped_dmg, sa.side AS a_side, sv.side AS v_side FROM events e {{SIDE_JOIN:sa:e:attacker}} {{SIDE_JOIN:sv:e:victim}} WHERE e.match_id = :match_id AND {{LIVE_EVENT:e:damage}} AND e.attacker <> '''' AND e.attacker <> e.victim AND NOT (COALESCE(sa.side, '''') <> '''' AND sa.side = sv.side)), f AS (SELECT round, attacker AS steam_id, SUM(capped_dmg) AS n FROM edmg GROUP BY round, attacker) SELECT r.steam_id AS subject_key, r.side AS dim, SUM(COALESCE(f.n, 0)) AS value FROM player_round_stats r LEFT JOIN f ON f.round = r.round AND f.steam_id = r.steam_id WHERE r.match_id = :match_id AND {{HUMAN:r.steam_id}} GROUP BY r.steam_id, r.side', 'int', 'Formula: sum(events.capped_dmg) partitioned by side — HP-capped enemy damage this player dealt on that side in this match, addressed per player, dim = the side.', 'builtin', CURRENT_TIMESTAMP),
('match_weapon_kills', 'Kills by weapon', '', 'SELECT events.attacker AS subject_key, events.weapon AS dim, SUM(CASE WHEN (({{LIVE_EVENT:events:kill}}) AND (events.attacker != events.victim)) THEN 1 ELSE 0 END) AS value FROM events WHERE events.match_id = :match_id AND {{HUMAN:events.attacker}} GROUP BY events.attacker, events.weapon', 'int', 'Formula: count(events) of enemy kills partitioned by weapon — this match''s kills with that weapon, addressed per player, dim = the weapon name.', 'builtin', CURRENT_TIMESTAMP),
('match_weapon_headshots', 'Headshot kills by weapon', '', 'SELECT events.attacker AS subject_key, events.weapon AS dim, SUM(CASE WHEN ((({{LIVE_EVENT:events:kill}}) AND (events.attacker != events.victim)) AND (events.headshot = 1)) THEN 1 ELSE 0 END) AS value FROM events WHERE events.match_id = :match_id AND {{HUMAN:events.attacker}} GROUP BY events.attacker, events.weapon', 'int', 'Formula: count(events) of enemy headshot kills partitioned by weapon — this match''s headshot kills with that weapon, addressed per player, dim = the weapon name.', 'builtin', CURRENT_TIMESTAMP),
('match_weapon_damage', 'Damage by weapon', '', 'SELECT events.attacker AS subject_key, events.weapon AS dim, SUM(CASE WHEN (({{LIVE_EVENT:events:damage}}) AND (events.attacker != events.victim) AND (NOT (COALESCE(pa.side, '''') <> '''' AND COALESCE(pa.side, '''') = COALESCE(pv.side, '''')))) THEN events.capped_dmg END) AS value FROM events LEFT JOIN round_player_sides AS pa ON pa.match_id = events.match_id AND pa.round = events.round AND pa.steam_id = events.attacker LEFT JOIN round_player_sides AS pv ON pv.match_id = events.match_id AND pv.round = events.round AND pv.steam_id = events.victim WHERE events.match_id = :match_id AND {{HUMAN:events.attacker}} GROUP BY events.attacker, events.weapon', 'int', 'Formula: sum(events.capped_dmg) over enemy damage partitioned by weapon — this match''s HP-capped damage with that weapon, addressed per player, dim = the weapon name; NULL if none.', 'builtin', CURRENT_TIMESTAMP),
('match_weapon_shots', 'Shots by weapon', '',
 'SELECT events.attacker AS subject_key, events.weapon AS dim, COUNT(*) AS value FROM events WHERE events.match_id = :match_id AND events.kind = ''weapon_fire'' AND events.post_match = 0 AND events.weapon NOT IN ({{UTILITY_WEAPONS}}) AND {{HUMAN:events.attacker}} GROUP BY events.attacker, events.weapon',
 'int',
 'Formula: count(events) of weapon fire, grenade throws excluded, partitioned by weapon. Shots with that weapon in this match, addressed per player, dim = the weapon name.', 'builtin', CURRENT_TIMESTAMP),
('match_weapon_hits', 'Hits by weapon', '',
 'WITH {{AIM_HITS_CTE_MATCH}} SELECT hx.sh AS subject_key, hx.weapon AS dim, COUNT(*) AS value FROM hx WHERE {{HUMAN:hx.sh}} GROUP BY hx.sh, hx.weapon',
 'int',
 'Formula: count of shots with at least one counted hit (utility and team damage excluded; a multi-pellet shot counts once), partitioned by weapon, addressed per player. dim = the weapon name.', 'builtin', CURRENT_TIMESTAMP),
('match_weapon_accuracy', 'Accuracy by weapon', '',
 'WITH s AS (SELECT subject_key, dim, value FROM metric(''match_weapon_shots'')), h AS (SELECT subject_key, dim, value FROM metric(''match_weapon_hits'')) SELECT s.subject_key AS subject_key, s.dim AS dim, CASE WHEN s.value > 0 THEN 1.0 * COALESCE(h.value, 0) / s.value END AS value FROM s LEFT JOIN h ON h.subject_key = s.subject_key AND h.dim = s.dim WHERE :match_id > 0',
 'percent',
 'Formula: hits / shots, NULL when shots = 0. Hits with that weapon over shots with it in this match, addressed per player, dim = the weapon name.', 'builtin', CURRENT_TIMESTAMP),
('match_weapon_head_accuracy', 'Head accuracy by weapon', '',
 'WITH {{AIM_HITS_CTE_MATCH}} SELECT hx.sh AS subject_key, hx.weapon AS dim, 1.0 * SUM(hx.head) / COUNT(*) AS value FROM hx WHERE {{HUMAN:hx.sh}} GROUP BY hx.sh, hx.weapon',
 'percent',
 'Formula: shots with a counted hit to the head / shots with a counted hit, with that weapon, NULL with none. Shot-level as match head accuracy; addressed per player, dim = the weapon name.', 'builtin', CURRENT_TIMESTAMP),
('match_weapon_hs_pct', 'Headshot % by weapon', '',
 'WITH k AS (SELECT subject_key, dim, value FROM metric(''match_weapon_kills'')), hs AS (SELECT subject_key, dim, value FROM metric(''match_weapon_headshots'')) SELECT k.subject_key AS subject_key, k.dim AS dim, CASE WHEN k.value > 0 THEN 1.0 * COALESCE(hs.value, 0) / k.value END AS value FROM k LEFT JOIN hs ON hs.subject_key = k.subject_key AND hs.dim = k.dim WHERE :match_id > 0',
 'percent',
 'Formula: headshot kills / kills, NULL when kills = 0. Share of the kills this player made with that weapon in this match that were headshots, addressed per player, dim = the weapon name.', 'builtin', CURRENT_TIMESTAMP),
('match_weapon_dpr', 'Damage per round by weapon', '',
 'WITH r AS (SELECT subject_key, value FROM metric(''match_rounds_played'')), d AS (SELECT subject_key, dim, value FROM metric(''match_weapon_damage'')) SELECT d.subject_key AS subject_key, d.dim AS dim, CASE WHEN r.value > 0 THEN 1.0 * d.value / r.value END AS value FROM d JOIN r ON r.subject_key = d.subject_key WHERE :match_id > 0',
 'float1',
 'Formula: damage / rounds played, NULL when rounds = 0. HP-capped damage with that weapon per round the player played in this match, addressed per player, dim = the weapon name.', 'builtin', CURRENT_TIMESTAMP),
('match_kill_matrix', 'Kill matrix', '',
 'WITH {{KILLS_CTE}}, {{KILLS_EK}} SELECT ek.attacker AS subject_key, ek.victim AS dim, COUNT(*) AS value FROM ek WHERE {{HUMAN:ek.attacker}} GROUP BY ek.attacker, ek.victim',
 'int',
 'Formula: count(events) of counted kills, partitioned by victim. Kills this player made on each victim in this match, addressed per player, dim = the victim steam id.', 'builtin', CURRENT_TIMESTAMP),
('match_killed_by_matrix', 'Killed-by matrix', '',
 'WITH {{KILLS_CTE}}, {{KILLS_EK}} SELECT ek.victim AS subject_key, ek.attacker AS dim, COUNT(*) AS value FROM ek WHERE {{HUMAN:ek.victim}} GROUP BY ek.victim, ek.attacker',
 'int',
 'Formula: count(events) of counted kills, partitioned by killer. Deaths this player took to each killer in this match, addressed per player, dim = the killer steam id.', 'builtin', CURRENT_TIMESTAMP);

-- DESIGN.md 4.1 per-round rates (kills, deaths and assists per round over the rounds the
-- player was on a team: match_rounds, match_map_rounds, match_side_rounds) and DESIGN.md 4.6
-- buy-class win rates (round_side_classes joined per round and side). Each rate returns NULL
-- only where its denominator is zero.
-- match_map_assists and match_side_assists are the numerators of the map and side APR.
INSERT OR IGNORE INTO metrics (name, title, short_name, expr, format, doc, origin, created_at) VALUES
('match_map_assists', 'Assists by map', '', 'SELECT m.subject_key AS subject_key, ps.map AS dim, m.value AS value FROM metric(''match_assists'') m JOIN player_stats ps ON ps.match_id = :match_id AND ps.steam_id = m.subject_key WHERE {{HUMAN:ps.steam_id}}', 'int', 'Formula: assists (read through metric) partitioned by map, dim = the map name — this match''s assists, addressed per player. Numerator of map APR.', 'builtin', CURRENT_TIMESTAMP),
('match_side_assists', 'Assists by side', '', 'WITH {{KILLS_CTE}}, {{KILLS_AK}} SELECT r.steam_id AS subject_key, r.side AS dim, SUM(COALESCE(f.n, 0)) AS value FROM player_round_stats r LEFT JOIN (SELECT round, assister AS steam_id, COUNT(*) AS n FROM ak WHERE assisted_flash = 0 GROUP BY round, assister) f ON f.round = r.round AND f.steam_id = r.steam_id WHERE r.match_id = :match_id AND {{HUMAN:r.steam_id}} GROUP BY r.steam_id, r.side', 'int', 'Formula: sum(assists) partitioned by side — assists this player earned in the rounds they played on that side in this match, addressed per player, dim = the side. Numerator of side APR.', 'builtin', CURRENT_TIMESTAMP),
('career_kpr', 'Kills per round', 'KPR', '{{CAREER_HEAD}}{{RATIO_STORED:match_kills:match_rounds}} AS value {{EXISTS_STORED:match_rounds}}', 'float2', 'Formula: sum(kills) / sum(rounds recorded) — kills per round pooled over the player''s career, addressed per player.', 'builtin', CURRENT_TIMESTAMP),
('career_dpr', 'Deaths per round', 'DPR', '{{CAREER_HEAD}}{{RATIO_STORED:match_deaths:match_rounds}} AS value {{EXISTS_STORED:match_rounds}}', 'float2', 'Formula: sum(deaths) / sum(rounds recorded) — deaths per round pooled over the player''s career, addressed per player.', 'builtin', CURRENT_TIMESTAMP),
('career_apr', 'Assists per round', 'APR', '{{CAREER_HEAD}}{{RATIO_STORED:match_assists:match_rounds}} AS value {{EXISTS_STORED:match_rounds}}', 'float2', 'Formula: sum(assists) / sum(rounds recorded) — assists per round pooled over the career, addressed per player; assists are the scoreboard A (flash assists not counted).', 'builtin', CURRENT_TIMESTAMP),
('career_trade_involvement_per_round', 'Trade involvement per round', '', '{{CAREER_HEAD}}1.0 * ({{SUM_STORED:match_trade_kills}} + {{SUM_STORED:match_traded_deaths}}) / NULLIF({{SUM_STORED:match_rounds}}, 0) AS value {{EXISTS_STORED:match_rounds}}', 'float2', 'Formula: sum(trade kills + traded deaths) / sum(rounds recorded) — career trade kills and traded deaths per round, addressed per player.', 'builtin', CURRENT_TIMESTAMP),
('career_kill_after_death_share', 'Trade-kill share', '', '{{CAREER_HEAD}}{{RATIO_STORED:match_trade_kills:match_kills}} AS value {{EXISTS_STORED:match_trade_kills}}', 'percent', 'Formula: sum(trade kills) / sum(kills) — the trade-kill share of career kills, addressed per player — a percent.', 'builtin', CURRENT_TIMESTAMP),
('career_utility_enabled_kill_share', 'Utility-enabled kill share', '', '{{CAREER_HEAD}}1.0 * ({{SUM_STORED:match_flash_assists}} + {{SUM_STORED:match_blind_kills}}) / NULLIF({{SUM_STORED:match_team_kills}}, 0) AS value {{EXISTS_STORED:match_team_kills}}', 'percent', 'Formula: sum(flash assists + blind kills) / sum(team kills) — the share of team kills a flash enabled, addressed per player — a percent.', 'builtin', CURRENT_TIMESTAMP),
('career_damage_share', 'Damage share', '', '{{CAREER_HEAD}}{{RATIO_STORED:match_total_damage:match_team_damage}} AS value {{EXISTS_STORED:match_total_damage}}', 'percent', 'Formula: sum(total_damage) / sum(team damage) — the share of team damage to enemies dealt by this player, addressed per player — a percent.', 'builtin', CURRENT_TIMESTAMP),
('career_assist_share', 'Assist share', '', '{{CAREER_HEAD}}{{RATIO_STORED:match_assists:match_team_assists}} AS value {{EXISTS_STORED:match_assists}}', 'percent', 'Formula: sum(assists) / sum(team assists) — the share of team assists earned by this player, addressed per player — a percent.', 'builtin', CURRENT_TIMESTAMP),
('career_map_kpr', 'Kills per round', '', 'SELECT :steam_id AS subject_key, n.dim AS dim, 1.0 * COALESCE(k.s, 0) / n.s AS value FROM (SELECT dim, SUM(value) AS s FROM metric(''match_map_rounds'') GROUP BY dim) n LEFT JOIN (SELECT dim, SUM(value) AS s FROM metric(''match_map_kills'') GROUP BY dim) k ON k.dim = n.dim', 'float2', 'Formula: sum(kills) / sum(rounds recorded) on that map — kills per round, addressed per player, partitioned by map.', 'builtin', CURRENT_TIMESTAMP),
('career_map_dpr', 'Deaths per round', '', 'SELECT :steam_id AS subject_key, n.dim AS dim, 1.0 * COALESCE(k.s, 0) / n.s AS value FROM (SELECT dim, SUM(value) AS s FROM metric(''match_map_rounds'') GROUP BY dim) n LEFT JOIN (SELECT dim, SUM(value) AS s FROM metric(''match_map_deaths'') GROUP BY dim) k ON k.dim = n.dim', 'float2', 'Formula: sum(deaths) / sum(rounds recorded) on that map — deaths per round, addressed per player, partitioned by map.', 'builtin', CURRENT_TIMESTAMP),
('career_map_apr', 'Assists per round', '', 'SELECT :steam_id AS subject_key, n.dim AS dim, 1.0 * COALESCE(k.s, 0) / n.s AS value FROM (SELECT dim, SUM(value) AS s FROM metric(''match_map_rounds'') GROUP BY dim) n LEFT JOIN (SELECT dim, SUM(value) AS s FROM metric(''match_map_assists'') GROUP BY dim) k ON k.dim = n.dim', 'float2', 'Formula: sum(assists) / sum(rounds recorded) on that map — assists per round, addressed per player, partitioned by map.', 'builtin', CURRENT_TIMESTAMP),
('career_side_kpr', 'Kills per round', '', 'SELECT :steam_id AS subject_key, n.dim AS dim, 1.0 * COALESCE(k.s, 0) / n.s AS value FROM (SELECT dim, SUM(value) AS s FROM metric(''match_side_rounds'') GROUP BY dim) n LEFT JOIN (SELECT dim, SUM(value) AS s FROM metric(''match_side_kills'') GROUP BY dim) k ON k.dim = n.dim', 'float2', 'Formula: sum(kills) / sum(rounds recorded) on that side — kills per round, addressed per player, partitioned by side.', 'builtin', CURRENT_TIMESTAMP),
('career_side_dpr', 'Deaths per round', '', 'SELECT :steam_id AS subject_key, n.dim AS dim, 1.0 * COALESCE(k.s, 0) / n.s AS value FROM (SELECT dim, SUM(value) AS s FROM metric(''match_side_rounds'') GROUP BY dim) n LEFT JOIN (SELECT dim, SUM(value) AS s FROM metric(''match_side_deaths'') GROUP BY dim) k ON k.dim = n.dim', 'float2', 'Formula: sum(deaths) / sum(rounds recorded) on that side — deaths per round, addressed per player, partitioned by side.', 'builtin', CURRENT_TIMESTAMP),
('career_side_apr', 'Assists per round', '', 'SELECT :steam_id AS subject_key, n.dim AS dim, 1.0 * COALESCE(k.s, 0) / n.s AS value FROM (SELECT dim, SUM(value) AS s FROM metric(''match_side_rounds'') GROUP BY dim) n LEFT JOIN (SELECT dim, SUM(value) AS s FROM metric(''match_side_assists'') GROUP BY dim) k ON k.dim = n.dim', 'float2', 'Formula: sum(assists) / sum(rounds recorded) on that side — assists per round, addressed per player, partitioned by side.', 'builtin', CURRENT_TIMESTAMP),
('career_buy_class_win_rate', 'Round win % by buy class', '', 'WITH {{BUY_CLASS_ROUNDS}} SELECT :steam_id AS subject_key, pr.cls AS dim, 1.0 * SUM(pr.won) / COUNT(*) AS value FROM pr GROUP BY pr.cls', 'percent', 'Formula: rounds won ÷ rounds played, per buy class (round_side_classes). addressed per player, partitioned by buy class.', 'builtin', CURRENT_TIMESTAMP),
('career_eco_force_win_rate', 'Eco and force win %', '', 'WITH {{BUY_CLASS_ROUNDS}} SELECT :steam_id AS subject_key, '''' AS dim, 1.0 * SUM(pr.won) / COUNT(*) AS value FROM pr WHERE pr.cls IN (''eco'', ''force'')', 'percent', 'Formula: rounds won ÷ rounds played on an eco or force side, addressed per player — the combined outcome of low-investment rounds.', 'builtin', CURRENT_TIMESTAMP),
('career_buy_class_rounds', 'Rounds by buy class', '', 'WITH {{BUY_CLASS_ROUNDS}} SELECT :steam_id AS subject_key, pr.cls AS dim, COUNT(*) AS value FROM pr GROUP BY pr.cls', 'int', 'Formula: count of rounds played, per buy class (round_side_classes), with a recorded winner. addressed per player, partitioned by buy class.', 'builtin', CURRENT_TIMESTAMP),
('career_buy_class_avg_equip', 'Average equipment by buy class', '', 'WITH pr AS (SELECT rsc.class AS cls, re.equip_value AS equip FROM round_player_sides AS me JOIN rounds AS rd ON rd.match_id = me.match_id AND rd.number = me.round JOIN round_side_classes AS rsc ON rsc.match_id = me.match_id AND rsc.round = me.round AND rsc.side = me.side LEFT JOIN round_economy AS re ON re.match_id = me.match_id AND re.round = me.round AND re.side = me.side WHERE me.steam_id = :steam_id AND me.side <> '''' AND rd.winner <> '''' AND rsc.class <> '''') SELECT :steam_id AS subject_key, pr.cls AS dim, AVG(pr.equip) AS value FROM pr GROUP BY pr.cls', 'currency', 'Formula: avg(round_economy.equip_value) over those rounds, per buy class. addressed per player, partitioned by buy class.', 'builtin', CURRENT_TIMESTAMP);

-- Match-scope zone counts, zone K/D and zone share (DESIGN.md 6.11, M9 positioning view).
-- Same placement and counting rules as the profile zone_kills and zone_deaths seeds
-- (the placed CTE is shared text); match scope binds :match_id and addresses each player.
INSERT OR IGNORE INTO metrics (name, title, short_name, expr, format, doc, origin, created_at) VALUES
('match_zone_kills', 'Zone kills in match', '', 'WITH ev AS (SELECT e.id AS id, e.attacker AS who, e.apos_x AS x, e.apos_y AS y, e.apos_z AS z, m.map AS map FROM events AS e JOIN matches AS m ON m.id = e.match_id WHERE e.kind = ''kill'' AND e.match_id = :match_id AND {{HUMAN:e.attacker}}), placed AS (SELECT ev.id AS id, CASE WHEN NOT EXISTS (SELECT 1 FROM map_zones AS z WHERE z.map = ev.map) THEN ''Whole map'' ELSE COALESCE((SELECT z.label FROM map_zones AS z WHERE z.map = ev.map AND EXISTS (SELECT 1 FROM map_zone_planes AS p WHERE p.map = z.map AND p.zone_id = z.zone_id) AND NOT EXISTS (SELECT 1 FROM map_zone_planes AS p WHERE p.map = z.map AND p.zone_id = z.zone_id AND p.nx * ev.x + p.ny * ev.y + p.nz * ev.z > p.d) ORDER BY (z.cx - ev.x) * (z.cx - ev.x) + (z.cy - ev.y) * (z.cy - ev.y) + (z.cz - ev.z) * (z.cz - ev.z), z.zone_id LIMIT 1), (SELECT z.label FROM map_zones AS z WHERE z.map = ev.map ORDER BY (z.cx - ev.x) * (z.cx - ev.x) + (z.cy - ev.y) * (z.cy - ev.y) + (z.cz - ev.z) * (z.cz - ev.z), z.zone_id LIMIT 1)) END AS zone FROM ev WHERE ev.x IS NOT NULL) SELECT ev.who AS subject_key, COALESCE(placed.zone, ''unplaced'') AS dim, COUNT(*) AS value FROM ev LEFT JOIN placed ON placed.id = ev.id GROUP BY ev.who, dim', 'int', 'Formula: kills by the player in this match, placed by the killer position in the nearest hull, else nearest centre; no position is unplaced; addressed per player, partitioned by zone.', 'builtin', CURRENT_TIMESTAMP),
('match_zone_deaths', 'Zone deaths in match', '', 'WITH ev AS (SELECT e.id AS id, e.victim AS who, e.pos_x AS x, e.pos_y AS y, e.pos_z AS z, m.map AS map FROM events AS e JOIN matches AS m ON m.id = e.match_id WHERE e.kind = ''kill'' AND e.match_id = :match_id AND {{HUMAN:e.victim}}), placed AS (SELECT ev.id AS id, CASE WHEN NOT EXISTS (SELECT 1 FROM map_zones AS z WHERE z.map = ev.map) THEN ''Whole map'' ELSE COALESCE((SELECT z.label FROM map_zones AS z WHERE z.map = ev.map AND EXISTS (SELECT 1 FROM map_zone_planes AS p WHERE p.map = z.map AND p.zone_id = z.zone_id) AND NOT EXISTS (SELECT 1 FROM map_zone_planes AS p WHERE p.map = z.map AND p.zone_id = z.zone_id AND p.nx * ev.x + p.ny * ev.y + p.nz * ev.z > p.d) ORDER BY (z.cx - ev.x) * (z.cx - ev.x) + (z.cy - ev.y) * (z.cy - ev.y) + (z.cz - ev.z) * (z.cz - ev.z), z.zone_id LIMIT 1), (SELECT z.label FROM map_zones AS z WHERE z.map = ev.map ORDER BY (z.cx - ev.x) * (z.cx - ev.x) + (z.cy - ev.y) * (z.cy - ev.y) + (z.cz - ev.z) * (z.cz - ev.z), z.zone_id LIMIT 1)) END AS zone FROM ev WHERE ev.x IS NOT NULL) SELECT ev.who AS subject_key, COALESCE(placed.zone, ''unplaced'') AS dim, COUNT(*) AS value FROM ev LEFT JOIN placed ON placed.id = ev.id GROUP BY ev.who, dim', 'int', 'Formula: deaths of the player in this match, placed by the victim position in the nearest hull, else nearest centre; no position is unplaced; addressed per player, partitioned by zone.', 'builtin', CURRENT_TIMESTAMP),
('match_zone_kd', 'Zone K/D in match', '', 'WITH k AS (SELECT subject_key, dim, value FROM metric(''match_zone_kills'')), d AS (SELECT subject_key, dim, value FROM metric(''match_zone_deaths'')), dims AS (SELECT subject_key, dim FROM k UNION SELECT subject_key, dim FROM d) SELECT dims.subject_key AS subject_key, dims.dim AS dim, CASE WHEN COALESCE(k.value, 0) = 0 AND COALESCE(d.value, 0) = 0 THEN NULL ELSE 1.0 * COALESCE(k.value, 0) / MAX(COALESCE(d.value, 0), 1) END AS value FROM dims LEFT JOIN k ON k.subject_key = dims.subject_key AND k.dim = dims.dim LEFT JOIN d ON d.subject_key = dims.subject_key AND d.dim = dims.dim WHERE :match_id > 0', 'float2', 'Formula: zone kills / max(zone deaths, 1) in this match, kills per death in that zone with the death floor of one; NULL with no kills and no deaths; addressed per player, partitioned by zone.', 'builtin', CURRENT_TIMESTAMP),
('match_zone_share', 'Zone share of events in match', '', 'WITH k AS (SELECT subject_key, dim, value FROM metric(''match_zone_kills'')), d AS (SELECT subject_key, dim, value FROM metric(''match_zone_deaths'')), dims AS (SELECT subject_key, dim FROM k UNION SELECT subject_key, dim FROM d), tot AS (SELECT subject_key, SUM(value) AS t FROM (SELECT subject_key, value FROM k UNION ALL SELECT subject_key, value FROM d) GROUP BY subject_key) SELECT dims.subject_key AS subject_key, dims.dim AS dim, CASE WHEN tot.t > 0 THEN 1.0 * (COALESCE(k.value, 0) + COALESCE(d.value, 0)) / tot.t END AS value FROM dims LEFT JOIN k ON k.subject_key = dims.subject_key AND k.dim = dims.dim LEFT JOIN d ON d.subject_key = dims.subject_key AND d.dim = dims.dim LEFT JOIN tot ON tot.subject_key = dims.subject_key WHERE :match_id > 0', 'percent', 'Formula: (zone kills + zone deaths) / (all kills + deaths of the player in this match) — the zone share of the player events; NULL with none; addressed per player, partitioned by zone.', 'builtin', CURRENT_TIMESTAMP);
-- Records (DESIGN.md 5.17, owner rulings 2026-11-28). Profile scope: subject = the player
-- (:steam_id), one value per player, ALL TIME (not windowed). Each per-match record is the
-- MAX of a stored match row through metric('...'). match_kd is the match-scope K/D
-- for the record; no deaths floors the
-- denominator at one (owner ruling 2026-11-28). The streak orders matches by patch (unknown patch last), then
-- import time (COALESCE(extracted_at, imported_at)), then id. Never a played-at time.
INSERT OR IGNORE INTO metrics (name, title, short_name, expr, format, doc, origin, created_at) VALUES
('career_record_most_kills', 'Most kills in a match', '', '{{CAREER_HEAD}}(SELECT MAX(value) FROM metric(''match_kills'')) AS value',
 'int',
 'Formula: max(kills) over matches — the most kills the player got in one match, all time, addressed per player (no partition); NULL with no matches.',
 'builtin', CURRENT_TIMESTAMP),
('career_record_highest_kd', 'Highest K/D in a match', '', '{{CAREER_HEAD}}(SELECT MAX(value) FROM metric(''match_kd'')) AS value',
 'float2',
 'Formula: max(K/D) over matches — all time, addressed per player (no partition); NULL when no match qualifies.',
 'builtin', CURRENT_TIMESTAMP),
('career_record_most_clutch_wins', 'Most clutch wins in a match', '', '{{CAREER_HEAD}}(SELECT MAX(value) FROM metric(''match_clutch_wins'')) AS value',
 'int',
 'Formula: max(clutches won) over matches — the most 1vN clutches the player won in one match, all time, addressed per player (no partition); NULL with no matches.',
 'builtin', CURRENT_TIMESTAMP),
('career_record_longest_win_streak', 'Longest win streak', '', 'WITH ord AS (SELECT ps.won AS won, ROW_NUMBER() OVER (ORDER BY (mt.patch_version = 0), mt.patch_version, COALESCE(mt.extracted_at, mt.imported_at), mt.id) AS rn FROM player_stats ps JOIN matches mt ON mt.id = ps.match_id WHERE ps.steam_id = :steam_id), grp AS (SELECT won, rn - ROW_NUMBER() OVER (PARTITION BY won ORDER BY rn) AS g FROM ord), st AS (SELECT COUNT(*) AS n FROM grp WHERE won = 1 GROUP BY g) SELECT :steam_id AS subject_key, '''' AS dim, (SELECT MAX(n) FROM st) AS value',
 'int',
 'Formula: longest run of consecutive won matches — all time, matches ordered by patch (unknown patch last), then import time, then id; addressed per player (no partition); NULL with no wins.',
 'builtin', CURRENT_TIMESTAMP),
('career_record_opening_success', 'Highest opening success in a match', '', 'WITH op AS (SELECT match_id AS mid, a_steam AS killer, b_steam AS victim FROM kill_tags WHERE kind = ''opening'' AND a_steam <> '''' AND b_steam <> ''''), pm AS (SELECT (SELECT COUNT(*) FROM op WHERE op.mid = ps.match_id AND (op.killer = ps.steam_id OR op.victim = ps.steam_id)) AS n, (SELECT COUNT(*) FROM op WHERE op.mid = ps.match_id AND op.killer = ps.steam_id) AS w FROM player_stats ps WHERE ps.steam_id = :steam_id) SELECT :steam_id AS subject_key, '''' AS dim, (SELECT MAX(1.0 * w / n) FROM pm) AS value',
 'percent',
 'Formula: max(opening kills ÷ opening attempts) over matches; all time, addressed per player (no partition); NULL when no match qualifies.',
 'builtin', CURRENT_TIMESTAMP),
-- Record match companions (P13, 2026-11-29): one per record, read beside it. value = the match id of
-- the match that sets the record (the streak: the last match of the best run). The match's import
-- date is read from the match row by the view (getMatch), not from this metric. Ties go to the
-- earliest match in the record order (patch, unknown last, then import time, then id).
('career_record_most_kills_match', 'Match: most kills', '', 'WITH w AS (SELECT m.match_id AS mid FROM metric(''match_kills'') AS m JOIN matches mt ON mt.id = m.match_id WHERE m.value IS NOT NULL ORDER BY m.value DESC, (mt.patch_version = 0), mt.patch_version, COALESCE(mt.extracted_at, mt.imported_at), mt.id LIMIT 1) SELECT :steam_id AS subject_key, '''' AS dim, (SELECT mid FROM w) AS value',
 'int',
 'Formula: the match id of the match that sets record_most_kills, ties to the earliest match (patch, then import, then id); all time, addressed per player (no partition).',
 'builtin', CURRENT_TIMESTAMP),
('career_record_highest_kd_match', 'Match: highest K/D', '', 'WITH w AS (SELECT m.match_id AS mid FROM metric(''match_kd'') AS m JOIN matches mt ON mt.id = m.match_id WHERE m.value IS NOT NULL ORDER BY m.value DESC, (mt.patch_version = 0), mt.patch_version, COALESCE(mt.extracted_at, mt.imported_at), mt.id LIMIT 1) SELECT :steam_id AS subject_key, '''' AS dim, (SELECT mid FROM w) AS value',
 'int',
 'Formula: the match id of the match that sets record_highest_kd, ties to the earliest match (patch, then import, then id); all time, addressed per player (no partition).',
 'builtin', CURRENT_TIMESTAMP),
('career_record_most_clutch_wins_match', 'Match: most clutch wins', '', 'WITH w AS (SELECT m.match_id AS mid FROM metric(''match_clutch_wins'') AS m JOIN matches mt ON mt.id = m.match_id WHERE m.value IS NOT NULL ORDER BY m.value DESC, (mt.patch_version = 0), mt.patch_version, COALESCE(mt.extracted_at, mt.imported_at), mt.id LIMIT 1) SELECT :steam_id AS subject_key, '''' AS dim, (SELECT mid FROM w) AS value',
 'int',
 'Formula: the match id of the match that sets record_most_clutch_wins, ties to the earliest match (patch, then import, then id); all time, addressed per player (no partition).',
 'builtin', CURRENT_TIMESTAMP),
('career_record_longest_win_streak_match', 'Match: longest win streak', '', 'WITH ord AS (SELECT ps.won AS won, mt.id AS mid, ROW_NUMBER() OVER (ORDER BY (mt.patch_version = 0), mt.patch_version, COALESCE(mt.extracted_at, mt.imported_at), mt.id) AS rn FROM player_stats ps JOIN matches mt ON mt.id = ps.match_id WHERE ps.steam_id = :steam_id), grp AS (SELECT won, mid, rn, rn - ROW_NUMBER() OVER (PARTITION BY won ORDER BY rn) AS g FROM ord), st AS (SELECT g, COUNT(*) AS n, MAX(rn) AS endrn FROM grp WHERE won = 1 GROUP BY g), w AS (SELECT grp.mid AS mid FROM st JOIN grp ON grp.rn = st.endrn ORDER BY st.n DESC, st.endrn LIMIT 1) SELECT :steam_id AS subject_key, '''' AS dim, (SELECT mid FROM w) AS value',
 'int',
 'Formula: the match id of the last match of the longest win streak (earliest run on ties); all time, addressed per player (no partition).',
 'builtin', CURRENT_TIMESTAMP),
('career_record_opening_success_match', 'Match: highest opening success', '', 'WITH op AS (SELECT match_id AS mid, a_steam AS killer, b_steam AS victim FROM kill_tags WHERE kind = ''opening'' AND a_steam <> '''' AND b_steam <> ''''), pm AS (SELECT ps.match_id AS mid, (SELECT COUNT(*) FROM op WHERE op.mid = ps.match_id AND (op.killer = ps.steam_id OR op.victim = ps.steam_id)) AS n, (SELECT COUNT(*) FROM op WHERE op.mid = ps.match_id AND op.killer = ps.steam_id) AS w FROM player_stats ps WHERE ps.steam_id = :steam_id), w AS (SELECT pm.mid AS mid FROM pm JOIN matches mt ON mt.id = pm.mid WHERE pm.n > 0 ORDER BY 1.0 * pm.w / pm.n DESC, (mt.patch_version = 0), mt.patch_version, COALESCE(mt.extracted_at, mt.imported_at), mt.id LIMIT 1) SELECT :steam_id AS subject_key, '''' AS dim, (SELECT mid FROM w) AS value',
 'int',
 'Formula: the match id of the match that sets record_opening_success, ties to the earliest match (patch, then import, then id); all time, addressed per player (no partition).',
 'builtin', CURRENT_TIMESTAMP);

-- Mean over the last 20 matches (profile scope, owner ruling 2026-11-28): one row per sparkline metric
-- (the eight the Profile P1 sparklines draw), the mean of the player's last 20 per-match values. Ranking is
-- the reverse of GetPlayerMetricSeries (unknown patch first, then known patches descending, then
-- extracted_at descending, then match id descending). NULL values and matches with no extracted_at are
-- not ranked, so the mean covers the same points the sparkline draws. The 20 is a literal here; the window
-- is SPARK_N in CareerPanel.svelte. AVG ignores NULL, and a metric with no ranked value gets no row.
INSERT OR IGNORE INTO metrics (name, title, short_name, expr, format, doc, origin, created_at) VALUES
('career_profile_window_mean_20', 'Mean over last 20 matches', '', 'WITH r AS (SELECT ''match_kpr'' AS name, subject_key, value, match_id, patch_version, extracted_at FROM metric(''match_kpr'') UNION ALL SELECT ''match_dpr'' AS name, subject_key, value, match_id, patch_version, extracted_at FROM metric(''match_dpr'') UNION ALL SELECT ''match_kd'' AS name, subject_key, value, match_id, patch_version, extracted_at FROM metric(''match_kd'') UNION ALL SELECT ''match_adr'' AS name, subject_key, value, match_id, patch_version, extracted_at FROM metric(''match_adr'') UNION ALL SELECT ''match_won'' AS name, subject_key, value, match_id, patch_version, extracted_at FROM metric(''match_won'') UNION ALL SELECT ''match_kast'' AS name, subject_key, value, match_id, patch_version, extracted_at FROM metric(''match_kast'') UNION ALL SELECT ''match_opening_success_rate'' AS name, subject_key, value, match_id, patch_version, extracted_at FROM metric(''match_opening_success_rate'') UNION ALL SELECT ''match_clutch_win_rate'' AS name, subject_key, value, match_id, patch_version, extracted_at FROM metric(''match_clutch_win_rate'')), ranked AS (SELECT name, value, ROW_NUMBER() OVER (PARTITION BY name ORDER BY (patch_version = 0) DESC, patch_version DESC, extracted_at DESC, match_id DESC) AS rn FROM r WHERE subject_key = :steam_id AND match_id > 0 AND value IS NOT NULL AND extracted_at IS NOT NULL) SELECT :steam_id AS subject_key, name AS dim, AVG(value) AS value FROM ranked WHERE rn <= 20 GROUP BY name',
 'float2',
 'Formula: mean of the last 20 per-match values of each sparkline metric, in patch order (newest first) - the Profile sparkline mean line, addressed per player, partitioned by metric name.',
 'builtin', CURRENT_TIMESTAMP);

-- Round-events grid (DESIGN.md 4.15, owner rulings 2026-11-28). Match scope: one row per present
-- player per round (dim = the round number), value = capped damage dealt to enemies, row_json carries
-- kills, assists (cross-side, not flash-credited, as raw_round_assists) and deaths (the leaver's
-- disconnect self-kill counted). One extra row, subject '' dim 'max', holds the match's peak capped
-- damage: the shading scale. A player absent from a round has no player_round_stats row and emits
-- nothing (the grid shows a dash).
INSERT OR IGNORE INTO metrics (name, title, short_name, expr, format, doc, origin, created_at) VALUES
('match_round_events_grid', 'Round events grid', '', 'WITH {{KILLS_CTE}}, {{KILLS_EK}}, {{DAMAGE_CTE}}, kl AS (SELECT round, attacker AS steam_id, COUNT(*) AS n FROM ek GROUP BY round, attacker), ra AS (SELECT round, assister AS steam_id, COUNT(*) AS n FROM k WHERE assister <> '''' AND assister <> victim AND assisted_flash = 0 AND fake = 0 AND NOT (COALESCE(s_side, '''') <> '''' AND s_side = v_side) GROUP BY round, assister), de AS (SELECT round, victim AS steam_id, COUNT(*) AS n FROM k WHERE victim <> '''' GROUP BY round, victim), dm AS (SELECT round, attacker AS steam_id, SUM(capped_dmg) AS n FROM edmg GROUP BY round, attacker), grid AS (SELECT prs.round AS round, prs.steam_id AS steam_id, COALESCE(dm.n, 0) AS dmg, COALESCE(kl.n, 0) AS kills, COALESCE(ra.n, 0) AS assists, COALESCE(de.n, 0) AS deaths FROM player_round_stats prs {{PLAYER_ROUND_ROSTER_JOIN}} LEFT JOIN dm ON dm.round = prs.round AND dm.steam_id = prs.steam_id LEFT JOIN kl ON kl.round = prs.round AND kl.steam_id = prs.steam_id LEFT JOIN ra ON ra.round = prs.round AND ra.steam_id = prs.steam_id LEFT JOIN de ON de.round = prs.round AND de.steam_id = prs.steam_id WHERE prs.match_id = :match_id) SELECT steam_id AS subject_key, CAST(round AS TEXT) AS dim, dmg AS value, kills, assists, deaths FROM grid UNION ALL SELECT '''' AS subject_key, ''max'' AS dim, MAX(dmg) AS value, NULL AS kills, NULL AS assists, NULL AS deaths FROM grid',
 'int',
 'Formula: capped damage per round (value); kills, assists, deaths in row_json; dim = round; absent rounds no row; dim max = match peak. addressed per player.',
 'builtin', CURRENT_TIMESTAMP);

-- Match-scope round and buy-class shapes (DESIGN.md 6.6 Match round flow, 6.7 economy view;
-- owner rulings 2026-11-29: every summarising number is a metric, the view aggregates nothing).
-- match_round_score: subject = the side key, dim = round, running total of the side's counted
-- round wins (the raw_round_score_through rule, as a window over the rounds table).
-- match_round_kill_diff: subject = player, dim = round, running kills less deaths (the
-- round_events_grid counting rules, as a window over the grid rows).
-- team_buy_class_*: subject = team, dim = class. The rounds are the side-class rule
-- (round_side_classes joined to rounds, with a recorded winner); the rounds count, the win
-- rate and the average equipment (round_economy) share one fold per team and class.
INSERT OR IGNORE INTO metrics (name, title, short_name, expr, format, doc, origin, created_at) VALUES
('match_round_score', 'Round score by round', '', 'WITH sd AS (SELECT ''ct'' AS side UNION ALL SELECT ''t'') SELECT sd.side AS subject_key, CAST(rd.number AS TEXT) AS dim, SUM(CASE WHEN rd.winner = sd.side THEN 1 ELSE 0 END) OVER (PARTITION BY sd.side ORDER BY rd.number) AS value FROM sd CROSS JOIN rounds AS rd WHERE rd.match_id = :match_id AND rd.number >= 1', 'int', 'Formula: running sum of counted round wins by side through each round, sum(winner = side) over rounds 1 up to the round, addressed per match, dim = round, subject = side.', 'builtin', CURRENT_TIMESTAMP),
('match_round_kill_diff', 'Kill difference by round', '', 'WITH {{KILLS_CTE}}, {{KILLS_EK}}, kl AS (SELECT round, attacker AS steam_id, COUNT(*) AS n FROM ek GROUP BY round, attacker), de AS (SELECT round, victim AS steam_id, COUNT(*) AS n FROM k WHERE victim <> '''' GROUP BY round, victim), kd AS (SELECT prs.round AS round, prs.steam_id AS steam_id, COALESCE(kl.n, 0) - COALESCE(de.n, 0) AS diff FROM player_round_stats prs {{PLAYER_ROUND_ROSTER_JOIN}} LEFT JOIN kl ON kl.round = prs.round AND kl.steam_id = prs.steam_id LEFT JOIN de ON de.round = prs.round AND de.steam_id = prs.steam_id WHERE prs.match_id = :match_id) SELECT steam_id AS subject_key, CAST(round AS TEXT) AS dim, SUM(diff) OVER (PARTITION BY steam_id ORDER BY round) AS value FROM kd', 'int', 'Formula: running sum of kills less deaths through each round, addressed per player, dim = round. Kills and deaths follow round_events_grid.', 'builtin', CURRENT_TIMESTAMP);


-- Counter-strafing rate (DESIGN.md 4.8). A shot counts as fired while nearly stopped when its
-- horizontal speed is below COUNTER_STRAFE_FRACTION of its weapon's max run speed (the weapons
-- table, per owner ruling 2026-11-28). The denominator is the shots that have a sampled speed
-- and a weapon threshold; shots with no speed (no encounter window covers the tick) are excluded.
-- Fraction, NULL with no judged shots or no weapons rows.
INSERT OR IGNORE INTO metrics (name, title, short_name, expr, format, doc, origin, created_at) VALUES
('match_counter_strafe_rate', 'Match counter-strafing %', '',
 'WITH wk(display, weapon_key) AS (VALUES {{WEAPON_KEY_VALUES}}), ev AS (SELECT e.id AS id, e.match_id AS match_id, e.round AS round, e.tick AS tick, e.weapon AS weapon, e.attacker AS steam_id FROM events AS e WHERE e.kind = ''weapon_fire'' AND e.match_id = :match_id AND e.post_match = 0), spd AS (SELECT ev.id AS id, ev.steam_id AS steam_id, ev.weapon AS weapon, MAX(CASE WHEN w.p1 = ev.steam_id THEN s.p1_speed ELSE s.p2_speed END) AS speed FROM ev JOIN encounter_windows AS w ON w.match_id = ev.match_id AND w.round = ev.round AND (w.p1 = ev.steam_id OR w.p2 = ev.steam_id) JOIN encounter_window_samples AS s ON s.window_id = w.id AND s.tick = ev.tick GROUP BY ev.id, ev.steam_id, ev.weapon), judged AS (SELECT spd.steam_id AS steam_id, spd.speed AS speed, wp.max_run_speed * {{CONST:COUNTER_STRAFE_FRACTION}} AS threshold FROM spd JOIN wk ON wk.display = spd.weapon JOIN weapons AS wp ON wp.weapon_key = wk.weapon_key WHERE spd.speed IS NOT NULL) SELECT judged.steam_id AS subject_key, '''' AS dim, 1.0 * SUM(CASE WHEN judged.speed < judged.threshold THEN 1 ELSE 0 END) / COUNT(*) AS value FROM judged WHERE {{HUMAN:judged.steam_id}} GROUP BY judged.steam_id',
 'percent',
 'Formula: shots fired below the counter-strafe threshold ÷ shots fired with a sampled speed and a known weapon, in this match — addressed per player, over the joined sources.',
 'builtin', CURRENT_TIMESTAMP),
('career_counter_strafe_rate', 'Counter-strafing %', '', 'WITH wk(display, weapon_key) AS (VALUES {{WEAPON_KEY_VALUES}}), ev AS (SELECT e.id AS id, e.match_id AS match_id, e.round AS round, e.tick AS tick, e.weapon AS weapon FROM events AS e WHERE e.kind = ''weapon_fire'' AND e.attacker = :steam_id AND e.post_match = 0), spd AS (SELECT ev.id AS id, ev.weapon AS weapon, MAX(CASE WHEN w.p1 = :steam_id THEN s.p1_speed ELSE s.p2_speed END) AS speed FROM ev JOIN encounter_windows AS w ON w.match_id = ev.match_id AND w.round = ev.round AND (w.p1 = :steam_id OR w.p2 = :steam_id) JOIN encounter_window_samples AS s ON s.window_id = w.id AND s.tick = ev.tick GROUP BY ev.id, ev.weapon), judged AS (SELECT spd.speed AS speed, wp.max_run_speed * {{CONST:COUNTER_STRAFE_FRACTION}} AS threshold FROM spd JOIN wk ON wk.display = spd.weapon JOIN weapons AS wp ON wp.weapon_key = wk.weapon_key WHERE spd.speed IS NOT NULL) SELECT :steam_id AS subject_key, '''' AS dim, 1.0 * SUM(CASE WHEN judged.speed < judged.threshold THEN 1 ELSE 0 END) / COUNT(*) AS value FROM judged', 'percent', 'Formula: shots fired while horizontal speed is below 0.34 × the weapon''s max run speed ÷ shots fired with a sampled speed and a known weapon. addressed per player.', 'builtin', CURRENT_TIMESTAMP);

-- Aim and engagements (DESIGN.md 4.8), profile scope: subject = the player (:steam_id),
-- all time, one value per player. The encounter is the shot-seeded window (owner ruling
-- 2026-11-28). Crosshair rows use the stored pitch and yaw (sign and units not yet verified
-- against a real demo). Counter-strafing is a separate metric and is not here.
INSERT OR IGNORE INTO metrics (name, title, short_name, expr, format, doc, origin, created_at) VALUES
('career_aim_engagements', 'Engagements', '', 'SELECT :steam_id AS subject_key, '''' AS dim, (SELECT COUNT(*) FROM encounters AS e JOIN matches AS m ON m.id = e.match_id WHERE e.shooter = :steam_id AND e.shooter <> '''' AND {{AIM_ENGAGED}}) AS value',
 'int',
 'Formula: count(encounters where the player damaged the enemy or fired within 2 s of the sighting). addressed per player (profile); the sightings denominator.',
 'builtin', CURRENT_TIMESTAMP),
('career_aim_ttd_ms', 'Time to damage', '', 'WITH t AS (SELECT e.start_tick AS st, COALESCE(NULLIF(m.tick_rate, 0), {{CONST:UTIL_DEFAULT_TICK_RATE}}) AS rate, (SELECT MIN(d.tick) FROM events AS d WHERE d.match_id = e.match_id AND d.round = e.round AND d.kind = ''damage'' AND d.post_match = 0 AND d.attacker = e.shooter AND d.victim = e.enemy AND d.tick >= e.start_tick AND d.tick <= e.end_tick) AS ft FROM encounters AS e JOIN matches AS m ON m.id = e.match_id WHERE e.shooter = :steam_id AND e.shooter <> '''' AND {{AIM_ENGAGED}}) SELECT :steam_id AS subject_key, '''' AS dim, AVG(1000.0 * (ft - st) / rate) AS value FROM t WHERE ft IS NOT NULL',
 'int',
 'Formula: mean(first damage tick − sighting tick, in ms) over the player''s encounters with damage on that enemy, up to the encounter end tick. addressed per player (profile). NULL with none.',
 'builtin', CURRENT_TIMESTAMP),
('career_aim_ttk_ms', 'Time to kill', '', 'WITH k AS (SELECT e.match_id AS mid, e.round AS rnd, e.victim AS victim, e.tick AS kt, m.tick_rate AS tr FROM events AS e JOIN matches AS m ON m.id = e.match_id {{SIDE_JOIN:sa:e:attacker}} {{SIDE_JOIN:sv:e:victim}} WHERE e.attacker = :steam_id AND e.attacker <> '''' AND e.kind = ''kill'' AND e.post_match = 0 AND e.victim <> '''' AND e.attacker <> e.victim AND NOT (COALESCE(sa.side, '''') <> '''' AND sa.side = sv.side)), t AS (SELECT k.mid AS mid, k.rnd AS rnd, k.victim AS victim, k.kt AS kt, COALESCE(NULLIF(k.tr, 0), {{CONST:UTIL_DEFAULT_TICK_RATE}}) AS rate, (SELECT MIN(d.tick) FROM events AS d WHERE d.match_id = k.mid AND d.round = k.rnd AND d.kind = ''damage'' AND d.post_match = 0 AND d.attacker = :steam_id AND d.victim = k.victim AND d.tick < k.kt) AS ft FROM k), c AS (SELECT t.kt AS kt, t.rate AS rate, t.ft AS ft FROM t WHERE t.ft IS NOT NULL AND EXISTS (SELECT 1 FROM encounters AS en WHERE en.match_id = t.mid AND en.round = t.rnd AND en.shooter = :steam_id AND en.enemy = t.victim AND en.start_tick <= t.ft AND en.end_tick + {{CONST:AIM_TTK_KILL_GRACE_MS}} * t.rate / 1000.0 >= t.kt)) SELECT :steam_id AS subject_key, '''' AS dim, AVG(1000.0 * (kt - ft) / rate) AS value FROM c',
 'int',
 'Formula: mean(kill tick − first damage tick, in ms) over the player''s non-team kills of enemies it damaged earlier in one encounter window; one-hit kills excluded. addressed per player (profile).',
 'builtin', CURRENT_TIMESTAMP),
('career_aim_ttd_ms_by_weapon', 'Time to damage by weapon', '', 'WITH t AS (SELECT e.shooter AS sh, e.start_tick AS st, COALESCE(NULLIF(m.tick_rate, 0), {{CONST:UTIL_DEFAULT_TICK_RATE}}) AS rate, (SELECT MIN(d.tick) FROM events AS d WHERE d.match_id = e.match_id AND d.round = e.round AND d.kind = ''damage'' AND d.post_match = 0 AND d.attacker = e.shooter AND d.victim = e.enemy AND d.tick >= e.start_tick AND d.tick <= e.end_tick) AS ft, (SELECT d.weapon FROM events AS d WHERE d.match_id = e.match_id AND d.round = e.round AND d.kind = ''damage'' AND d.post_match = 0 AND d.attacker = e.shooter AND d.victim = e.enemy AND d.tick >= e.start_tick AND d.tick <= e.end_tick ORDER BY d.tick, d.seq LIMIT 1) AS fw FROM encounters AS e JOIN matches AS m ON m.id = e.match_id WHERE e.shooter = :steam_id AND e.shooter <> '''' AND {{AIM_ENGAGED}}) SELECT :steam_id AS subject_key, fw AS dim, AVG(1000.0 * (ft - st) / rate) AS value FROM t WHERE ft IS NOT NULL GROUP BY fw',
 'int',
 'Formula: mean(first damage tick minus sighting tick, in ms) over the encounters up to the encounter end tick, partitioned by the first damaging weapon, addressed per player, dim = the weapon name.', 'builtin', CURRENT_TIMESTAMP),
('career_aim_ttk_ms_by_weapon', 'Time to kill by weapon', '', 'WITH k AS (SELECT e.attacker AS sh, e.match_id AS mid, e.round AS rnd, e.victim AS victim, e.tick AS kt, e.weapon AS wp, m.tick_rate AS tr FROM events AS e JOIN matches AS m ON m.id = e.match_id {{SIDE_JOIN:sa:e:attacker}} {{SIDE_JOIN:sv:e:victim}} WHERE e.attacker = :steam_id AND e.attacker <> '''' AND e.kind = ''kill'' AND e.post_match = 0 AND e.victim <> '''' AND e.attacker <> e.victim AND NOT (COALESCE(sa.side, '''') <> '''' AND sa.side = sv.side)), t AS (SELECT k.sh AS sh, k.mid AS mid, k.rnd AS rnd, k.victim AS victim, k.kt AS kt, k.wp AS wp, COALESCE(NULLIF(k.tr, 0), {{CONST:UTIL_DEFAULT_TICK_RATE}}) AS rate, (SELECT MIN(d.tick) FROM events AS d WHERE d.match_id = k.mid AND d.round = k.rnd AND d.kind = ''damage'' AND d.post_match = 0 AND d.attacker = k.sh AND d.victim = k.victim AND d.tick < k.kt) AS ft FROM k), c AS (SELECT t.sh AS sh, t.wp AS wp, t.kt AS kt, t.rate AS rate, t.ft AS ft FROM t WHERE t.ft IS NOT NULL AND EXISTS (SELECT 1 FROM encounters AS en WHERE en.match_id = t.mid AND en.round = t.rnd AND en.shooter = t.sh AND en.enemy = t.victim AND en.start_tick <= t.ft AND en.end_tick + {{CONST:AIM_TTK_KILL_GRACE_MS}} * t.rate / 1000.0 >= t.kt)) SELECT :steam_id AS subject_key, wp AS dim, AVG(1000.0 * (kt - ft) / rate) AS value FROM c GROUP BY wp',
 'int',
 'Formula: mean(kill tick minus first damage tick, in ms) over non-team kills of enemies damaged earlier in the encounter window, partitioned by weapon, addressed per player, dim = the weapon name.', 'builtin', CURRENT_TIMESTAMP),
('career_aim_ttfs_ms', 'Time to first shot', '', 'WITH fs AS (SELECT e.id AS eid, e.start_tick AS st, COALESCE(NULLIF(m.tick_rate, 0), {{CONST:UTIL_DEFAULT_TICK_RATE}}) AS rate, MIN(f.tick) AS ft FROM encounters AS e JOIN matches AS m ON m.id = e.match_id JOIN encounter_windows AS w ON w.id = e.window_id JOIN events AS f ON f.match_id = e.match_id AND f.round = e.round AND f.kind = ''weapon_fire'' AND f.post_match = 0 AND f.attacker = e.shooter AND f.weapon NOT IN ({{UTILITY_WEAPONS}}) AND f.tick >= e.start_tick AND f.tick <= e.start_tick + {{CONST:AIM_ENGAGE_WINDOW_MS}} * COALESCE(NULLIF(m.tick_rate, 0), {{CONST:UTIL_DEFAULT_TICK_RATE}}) / 1000.0 JOIN encounter_window_samples AS s ON s.window_id = e.window_id AND s.tick = f.tick WHERE e.shooter = :steam_id AND e.shooter <> '''' AND {{AIM_ANGLE}} <= {{CONST:AIM_SHOT_CONE_DEG}} GROUP BY e.id, e.start_tick, m.tick_rate) SELECT :steam_id AS subject_key, '''' AS dim, AVG(1000.0 * (ft - st) / rate) AS value FROM fs',
 'int',
 'Formula: mean(first qualifying shot tick − sighting tick, in ms) over engagements with one; a shot qualifies within 2 s of sighting if view is within 10° of the head. addressed per player (profile).',
 'builtin', CURRENT_TIMESTAMP),
('career_aim_crosshair_median_deg', 'Crosshair placement (median)', '', 'WITH {{AIM_CROSSHAIR_CTE}}, r AS (SELECT a, ROW_NUMBER() OVER (ORDER BY a) AS rn, COUNT(*) OVER () AS tot FROM ca WHERE a IS NOT NULL) SELECT :steam_id AS subject_key, '''' AS dim, AVG(a) AS value FROM r WHERE rn IN ((tot + 1) / 2, (tot + 2) / 2)',
 'float1',
 'Formula: median angle in degrees between the player''s view and the vector to the enemy''s head, at each sighting tick. addressed per player (profile). Sign and units unverified against a demo.',
 'builtin', CURRENT_TIMESTAMP),
('career_aim_crosshair_spread_deg', 'Crosshair placement (spread)', '', 'WITH {{AIM_CROSSHAIR_CTE}}, r AS (SELECT a, ROW_NUMBER() OVER (ORDER BY a) AS rn, COUNT(*) OVER () AS tot FROM ca WHERE a IS NOT NULL), q AS (SELECT (SELECT a FROM r WHERE rn = (25 * n + 99) / 100) AS q1, (SELECT a FROM r WHERE rn = (75 * n + 99) / 100) AS q3 FROM (SELECT MAX(tot) AS n FROM r)) SELECT :steam_id AS subject_key, '''' AS dim, q3 - q1 AS value FROM q',
 'float1',
 'Formula: interquartile range (75th minus 25th nearest-rank percentile, degrees) of the crosshair placement angles. addressed per player (profile). Sign and units unverified against a demo.',
 'builtin', CURRENT_TIMESTAMP),
('career_aim_accuracy', 'Accuracy', '', 'WITH {{AIM_HITS_CTE}}, {{AIM_SHOTS_CTE}}, h AS (SELECT COUNT(*) AS n FROM hx), s AS (SELECT COUNT(*) AS n FROM sx) SELECT :steam_id AS subject_key, '''' AS dim, CASE WHEN (SELECT n FROM s) > 0 THEN 1.0 * (SELECT n FROM h) / (SELECT n FROM s) END AS value',
 'percent',
 'Formula: count(counted weapon hits) ÷ count(weapon shots fired), grenade throws excluded. addressed per player (profile). NULL with no shots. Multi-hit shots can exceed 100%.',
 'builtin', CURRENT_TIMESTAMP),
('career_aim_head_accuracy', 'Head accuracy', '', 'WITH {{AIM_HITS_CTE}}, h AS (SELECT COUNT(*) AS n, SUM(hx.head) AS hs FROM hx) SELECT :steam_id AS subject_key, '''' AS dim, CASE WHEN n > 0 THEN 1.0 * hs / n END AS value FROM h',
 'percent',
 'Formula: count(headshot hits) ÷ count(counted weapon hits) — the headshot share of hits, addressed per player (profile). NULL with no hits. Distinct from the Head share of kills in 4.2.',
 'builtin', CURRENT_TIMESTAMP),
('career_aim_spray_accuracy', 'Spray accuracy', '', 'WITH {{AIM_HITS_CTE}}, {{AIM_SHOTS_CTE}}, {{AIM_BURST_CTES}}, hb AS (SELECT COUNT(*) AS n FROM hx JOIN sb ON sb.match_id = hx.match_id AND sb.tick = hx.tick), nb AS (SELECT COUNT(*) AS n FROM sb) SELECT :steam_id AS subject_key, '''' AS dim, 1.0 * (SELECT n FROM hb) / (SELECT n FROM nb) AS value',
 'percent',
 'Formula: hits on burst shots ÷ burst shots. A burst is 4+ consecutive shots in a round, each under 1 s after the last. Shown only with 30+ burst shots, else NULL. addressed per player (profile).',
 'builtin', CURRENT_TIMESTAMP);

-- Aim and engagements, match scope (DESIGN.md 6.13, M11): subject = the player, one row per
-- player of the match. The counting rules are the profile rows' above (the match CTEs are the
-- same rules with the match, not the player, as the scope: see aim_sql.go). No rifle or pistol
-- split: no metric seed carries a weapon class rule (counter-strafing reads the weapons table).
INSERT OR IGNORE INTO metrics (name, title, short_name, expr, format, doc, origin, created_at) VALUES
('match_aim_engagements', 'Match engagements', '', 'SELECT e.shooter AS subject_key, '''' AS dim, COUNT(*) AS value FROM encounters AS e JOIN matches AS m ON m.id = e.match_id WHERE e.match_id = :match_id AND e.shooter <> '''' AND {{HUMAN:e.shooter}} AND {{AIM_ENGAGED}} GROUP BY e.shooter',
 'int',
 'Formula: count(encounters in this match where the player damaged the enemy or fired within 2 s of the sighting). addressed per player (no partition).',
 'builtin', CURRENT_TIMESTAMP),
('match_aim_ttd_ms', 'Match time to damage', '', 'WITH t AS (SELECT e.shooter AS sh, e.start_tick AS st, COALESCE(NULLIF(m.tick_rate, 0), {{CONST:UTIL_DEFAULT_TICK_RATE}}) AS rate, (SELECT MIN(d.tick) FROM events AS d WHERE d.match_id = e.match_id AND d.round = e.round AND d.kind = ''damage'' AND d.post_match = 0 AND d.attacker = e.shooter AND d.victim = e.enemy AND d.tick >= e.start_tick AND d.tick <= e.end_tick) AS ft FROM encounters AS e JOIN matches AS m ON m.id = e.match_id WHERE e.match_id = :match_id AND e.shooter <> '''' AND {{HUMAN:e.shooter}} AND {{AIM_ENGAGED}}) SELECT sh AS subject_key, '''' AS dim, AVG(1000.0 * (ft - st) / rate) AS value FROM t WHERE ft IS NOT NULL GROUP BY sh',
 'int',
 'Formula: mean(first damage tick minus sighting tick, in ms) over the match''s encounters where the player damaged the enemy, up to encounter end. addressed per player (no partition). NULL with none.',
 'builtin', CURRENT_TIMESTAMP),
('match_aim_ttk_ms', 'Match time to kill', '', 'WITH k AS (SELECT e.attacker AS sh, e.match_id AS mid, e.round AS rnd, e.victim AS victim, e.tick AS kt, m.tick_rate AS tr FROM events AS e JOIN matches AS m ON m.id = e.match_id {{SIDE_JOIN:sa:e:attacker}} {{SIDE_JOIN:sv:e:victim}} WHERE e.match_id = :match_id AND e.attacker <> '''' AND {{HUMAN:e.attacker}} AND e.kind = ''kill'' AND e.post_match = 0 AND e.victim <> '''' AND e.attacker <> e.victim AND NOT (COALESCE(sa.side, '''') <> '''' AND sa.side = sv.side)), t AS (SELECT k.sh AS sh, k.mid AS mid, k.rnd AS rnd, k.victim AS victim, k.kt AS kt, COALESCE(NULLIF(k.tr, 0), {{CONST:UTIL_DEFAULT_TICK_RATE}}) AS rate, (SELECT MIN(d.tick) FROM events AS d WHERE d.match_id = k.mid AND d.round = k.rnd AND d.kind = ''damage'' AND d.post_match = 0 AND d.attacker = k.sh AND d.victim = k.victim AND d.tick < k.kt) AS ft FROM k), c AS (SELECT t.sh AS sh, t.kt AS kt, t.rate AS rate, t.ft AS ft FROM t WHERE t.ft IS NOT NULL AND EXISTS (SELECT 1 FROM encounters AS en WHERE en.match_id = t.mid AND en.round = t.rnd AND en.shooter = t.sh AND en.enemy = t.victim AND en.start_tick <= t.ft AND en.end_tick + {{CONST:AIM_TTK_KILL_GRACE_MS}} * t.rate / 1000.0 >= t.kt)) SELECT sh AS subject_key, '''' AS dim, AVG(1000.0 * (kt - ft) / rate) AS value FROM c GROUP BY sh',
 'int',
 'Formula: mean(kill tick minus first damage tick, in ms) over the player''s non-team kills in this match of enemies it damaged earlier, in one encounter window. addressed per player (no partition).',
 'builtin', CURRENT_TIMESTAMP),
('match_aim_ttd_ms_by_weapon', 'Match time to damage by weapon', '', 'WITH t AS (SELECT e.shooter AS sh, e.start_tick AS st, COALESCE(NULLIF(m.tick_rate, 0), {{CONST:UTIL_DEFAULT_TICK_RATE}}) AS rate, (SELECT MIN(d.tick) FROM events AS d WHERE d.match_id = e.match_id AND d.round = e.round AND d.kind = ''damage'' AND d.post_match = 0 AND d.attacker = e.shooter AND d.victim = e.enemy AND d.tick >= e.start_tick AND d.tick <= e.end_tick) AS ft, (SELECT d.weapon FROM events AS d WHERE d.match_id = e.match_id AND d.round = e.round AND d.kind = ''damage'' AND d.post_match = 0 AND d.attacker = e.shooter AND d.victim = e.enemy AND d.tick >= e.start_tick AND d.tick <= e.end_tick ORDER BY d.tick, d.seq LIMIT 1) AS fw FROM encounters AS e JOIN matches AS m ON m.id = e.match_id WHERE e.match_id = :match_id AND e.shooter <> '''' AND {{HUMAN:e.shooter}} AND {{AIM_ENGAGED}}) SELECT sh AS subject_key, fw AS dim, AVG(1000.0 * (ft - st) / rate) AS value FROM t WHERE ft IS NOT NULL GROUP BY sh, fw',
 'int',
 'Formula: mean(first damage tick minus sighting tick, in ms) over the encounters in this match, partitioned by the weapon of that first damage. addressed per player, dim = the weapon name.',
 'builtin', CURRENT_TIMESTAMP),
('match_aim_ttk_ms_by_weapon', 'Match time to kill by weapon', '', 'WITH k AS (SELECT e.attacker AS sh, e.match_id AS mid, e.round AS rnd, e.victim AS victim, e.tick AS kt, e.weapon AS wp, m.tick_rate AS tr FROM events AS e JOIN matches AS m ON m.id = e.match_id {{SIDE_JOIN:sa:e:attacker}} {{SIDE_JOIN:sv:e:victim}} WHERE e.match_id = :match_id AND e.attacker <> '''' AND {{HUMAN:e.attacker}} AND e.kind = ''kill'' AND e.post_match = 0 AND e.victim <> '''' AND e.attacker <> e.victim AND NOT (COALESCE(sa.side, '''') <> '''' AND sa.side = sv.side)), t AS (SELECT k.sh AS sh, k.mid AS mid, k.rnd AS rnd, k.victim AS victim, k.kt AS kt, k.wp AS wp, COALESCE(NULLIF(k.tr, 0), {{CONST:UTIL_DEFAULT_TICK_RATE}}) AS rate, (SELECT MIN(d.tick) FROM events AS d WHERE d.match_id = k.mid AND d.round = k.rnd AND d.kind = ''damage'' AND d.post_match = 0 AND d.attacker = k.sh AND d.victim = k.victim AND d.tick < k.kt) AS ft FROM k), c AS (SELECT t.sh AS sh, t.wp AS wp, t.kt AS kt, t.rate AS rate, t.ft AS ft FROM t WHERE t.ft IS NOT NULL AND EXISTS (SELECT 1 FROM encounters AS en WHERE en.match_id = t.mid AND en.round = t.rnd AND en.shooter = t.sh AND en.enemy = t.victim AND en.start_tick <= t.ft AND en.end_tick + {{CONST:AIM_TTK_KILL_GRACE_MS}} * t.rate / 1000.0 >= t.kt)) SELECT sh AS subject_key, wp AS dim, AVG(1000.0 * (kt - ft) / rate) AS value FROM c GROUP BY sh, wp',
 'int',
 'Formula: mean(kill tick minus first damage tick, in ms) over the kills this player made of enemies it had damaged earlier, partitioned by the kill weapon. addressed per player, dim = the weapon name.',
 'builtin', CURRENT_TIMESTAMP),
('match_aim_ttfs_ms', 'Match time to first shot', '', 'WITH fs AS (SELECT e.id AS eid, e.shooter AS sh, e.start_tick AS st, COALESCE(NULLIF(m.tick_rate, 0), {{CONST:UTIL_DEFAULT_TICK_RATE}}) AS rate, MIN(f.tick) AS ft FROM encounters AS e JOIN matches AS m ON m.id = e.match_id JOIN encounter_windows AS w ON w.id = e.window_id JOIN events AS f ON f.match_id = e.match_id AND f.round = e.round AND f.kind = ''weapon_fire'' AND f.post_match = 0 AND f.attacker = e.shooter AND f.weapon NOT IN ({{UTILITY_WEAPONS}}) AND f.tick >= e.start_tick AND f.tick <= e.start_tick + {{CONST:AIM_ENGAGE_WINDOW_MS}} * COALESCE(NULLIF(m.tick_rate, 0), {{CONST:UTIL_DEFAULT_TICK_RATE}}) / 1000.0 JOIN encounter_window_samples AS s ON s.window_id = e.window_id AND s.tick = f.tick WHERE e.match_id = :match_id AND e.shooter <> '''' AND {{HUMAN:e.shooter}} AND {{AIM_ANGLE}} <= {{CONST:AIM_SHOT_CONE_DEG}} GROUP BY e.id, e.shooter, e.start_tick, m.tick_rate) SELECT sh AS subject_key, '''' AS dim, AVG(1000.0 * (ft - st) / rate) AS value FROM fs GROUP BY sh',
 'int',
 'Formula: mean(first qualifying shot tick minus sighting tick, in ms) per engagement in this match; a qualifying shot is within 2 s and 10 degrees of the head. addressed per player (no partition).',
 'builtin', CURRENT_TIMESTAMP),
('match_aim_crosshair_median_deg', 'Match crosshair placement (median)', '', 'WITH {{AIM_CROSSHAIR_CTE_MATCH}}, r AS (SELECT sh, a, ROW_NUMBER() OVER (PARTITION BY sh ORDER BY a) AS rn, COUNT(*) OVER (PARTITION BY sh) AS tot FROM ca WHERE a IS NOT NULL) SELECT sh AS subject_key, '''' AS dim, AVG(a) AS value FROM r WHERE rn IN ((tot + 1) / 2, (tot + 2) / 2) AND {{HUMAN:r.sh}} GROUP BY sh',
 'float1',
 'Formula: median degrees between the player view and the enemy head at each sighting tick in this match. addressed per player (no partition). Units unverified against a demo.',
 'builtin', CURRENT_TIMESTAMP),
('match_aim_accuracy', 'Match accuracy', '', 'WITH {{AIM_HITS_CTE_MATCH}}, {{AIM_SHOTS_CTE_MATCH}}, h AS (SELECT sh, COUNT(*) AS n FROM hx GROUP BY sh), s AS (SELECT sh, COUNT(*) AS n FROM sx GROUP BY sh) SELECT s.sh AS subject_key, '''' AS dim, CASE WHEN s.n > 0 THEN 1.0 * COALESCE(h.n, 0) / s.n END AS value FROM s LEFT JOIN h ON h.sh = s.sh WHERE {{HUMAN:s.sh}}',
 'percent',
 'Formula: count(counted weapon hits) divided by count(weapon shots fired) in this match, grenade throws excluded. addressed per player (no partition). NULL with no shots.',
 'builtin', CURRENT_TIMESTAMP),
('match_aim_head_accuracy', 'Match head accuracy', '', 'WITH {{AIM_HITS_CTE_MATCH}}, h AS (SELECT sh, COUNT(*) AS n, SUM(hx.head) AS hs FROM hx GROUP BY sh) SELECT sh AS subject_key, '''' AS dim, CASE WHEN n > 0 THEN 1.0 * hs / n END AS value FROM h WHERE {{HUMAN:h.sh}}',
 'percent',
 'Formula: count(headshot hits) divided by count(counted weapon hits) in this match, the headshot share of hits. addressed per player (no partition). NULL with no hits.',
 'builtin', CURRENT_TIMESTAMP),
('match_aim_spray_accuracy', 'Match spray accuracy', '', 'WITH {{AIM_HITS_CTE_MATCH}}, {{AIM_SHOTS_CTE_MATCH}}, {{AIM_BURST_CTES_MATCH}}, hb AS (SELECT hx.sh AS sh, COUNT(*) AS n FROM hx JOIN sb ON sb.sh = hx.sh AND sb.match_id = hx.match_id AND sb.tick = hx.tick GROUP BY hx.sh), nb AS (SELECT sh, COUNT(*) AS n FROM sb GROUP BY sh) SELECT nb.sh AS subject_key, '''' AS dim, 1.0 * COALESCE(hb.n, 0) / nb.n AS value FROM nb LEFT JOIN hb ON hb.sh = nb.sh WHERE {{HUMAN:nb.sh}}',
 'percent',
 'Formula: hits on burst shots divided by burst shots in this match. A burst is 4 or more consecutive shots in a round, each under 1 s after the last. addressed per player (no partition).',
 'builtin', CURRENT_TIMESTAMP);

-- Spotted accuracy (CR3-081, owner definition): hits over shots, restricted to the shooter's
-- encounter windows. A hit or a shot counts when an encounter of the same shooter, match and round
-- covers its tick (EXISTS, so overlapping encounters do not double count). Scoped by shooter, not
-- by enemy. The head variant counts headshot hits over the same shot denominator.
INSERT OR IGNORE INTO metrics (name, title, short_name, expr, format, doc, origin, created_at) VALUES
('career_aim_spotted_accuracy', 'Spotted accuracy', '', 'WITH {{AIM_SPOTTED_HITS_CTE}}, {{AIM_SPOTTED_SHOTS_CTE}}, h AS (SELECT COUNT(*) AS n FROM sph), s AS (SELECT COUNT(*) AS n FROM sps) SELECT :steam_id AS subject_key, '''' AS dim, CASE WHEN (SELECT n FROM s) > 0 THEN 1.0 * (SELECT n FROM h) / (SELECT n FROM s) END AS value',
 'percent',
 'Formula: count(counted weapon hits in an encounter window) ÷ count(weapon shots fired in an encounter window), grenade throws excluded. addressed per player (profile). NULL with no spotted shots.',
 'builtin', CURRENT_TIMESTAMP),
('career_aim_spotted_head_accuracy', 'Spotted head accuracy', '', 'WITH {{AIM_SPOTTED_HITS_CTE}}, {{AIM_SPOTTED_SHOTS_CTE}}, h AS (SELECT SUM(sph.head) AS hs FROM sph), s AS (SELECT COUNT(*) AS n FROM sps) SELECT :steam_id AS subject_key, '''' AS dim, CASE WHEN (SELECT n FROM s) > 0 THEN 1.0 * COALESCE((SELECT hs FROM h), 0) / (SELECT n FROM s) END AS value',
 'percent',
 'Formula: count(headshot hits inside an encounter window) ÷ count(weapon shots fired inside an encounter window), grenade throws excluded. addressed per player (profile). NULL with no spotted shots.',
 'builtin', CURRENT_TIMESTAMP);

-- Spotted accuracy and spotted head accuracy, match scope: the profile rows above per player
-- of the match (no partition). HUMANS ONLY through the subject guard.
INSERT OR IGNORE INTO metrics (name, title, short_name, expr, format, doc, origin, created_at) VALUES
('match_aim_spotted_accuracy', 'Match spotted accuracy', '', 'WITH {{AIM_SPOTTED_HITS_CTE_MATCH}}, {{AIM_SPOTTED_SHOTS_CTE_MATCH}}, h AS (SELECT sh, COUNT(*) AS n FROM sph GROUP BY sh), s AS (SELECT sh, COUNT(*) AS n FROM sps GROUP BY sh) SELECT s.sh AS subject_key, '''' AS dim, CASE WHEN s.n > 0 THEN 1.0 * COALESCE(h.n, 0) / s.n END AS value FROM s LEFT JOIN h ON h.sh = s.sh WHERE {{HUMAN:s.sh}}',
 'percent',
 'Formula: count(counted weapon hits in encounter windows) ÷ count(weapon shots fired in encounter windows) in this match, grenades excluded. addressed per player (no partition). NULL with none.',
 'builtin', CURRENT_TIMESTAMP),
('match_aim_spotted_head_accuracy', 'Match spotted head accuracy', '', 'WITH {{AIM_SPOTTED_HITS_CTE_MATCH}}, {{AIM_SPOTTED_SHOTS_CTE_MATCH}}, h AS (SELECT sh, SUM(sph.head) AS hs FROM sph GROUP BY sh), s AS (SELECT sh, COUNT(*) AS n FROM sps GROUP BY sh) SELECT s.sh AS subject_key, '''' AS dim, CASE WHEN s.n > 0 THEN 1.0 * COALESCE(h.hs, 0) / s.n END AS value FROM s LEFT JOIN h ON h.sh = s.sh WHERE {{HUMAN:s.sh}}',
 'percent',
 'Formula: count(headshot hits in encounter windows) ÷ count(weapon shots fired in encounter windows) in this match, grenades excluded. addressed per player (no partition). NULL with none.',
 'builtin', CURRENT_TIMESTAMP);

-- Encounter windows: the high-fidelity span for one pair of players in one round
-- (internal/encounter.BuildWindows). encounter_window_samples holds one row per tick
-- in the window with both players present; the samples belong to the window, not to
-- an encounter. enemy_eye is the canonical aim point (the opponent's head); the
-- body midpoint is the midpoint of the enemy's eye and world position.
CREATE TABLE IF NOT EXISTS encounter_windows (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	match_id INTEGER NOT NULL REFERENCES matches(id) ON DELETE CASCADE,
	round INTEGER NOT NULL,
	p1 TEXT NOT NULL,
	p2 TEXT NOT NULL,
	start_tick INTEGER NOT NULL,
	end_tick INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_encounter_windows_match ON encounter_windows(match_id);

CREATE TABLE IF NOT EXISTS encounter_window_samples (
	window_id INTEGER NOT NULL REFERENCES encounter_windows(id) ON DELETE CASCADE,
	match_id INTEGER NOT NULL REFERENCES matches(id) ON DELETE CASCADE,
	tick INTEGER NOT NULL,
	p1_eye_x REAL NOT NULL, p1_eye_y REAL NOT NULL, p1_eye_z REAL NOT NULL,
	p1_world_x REAL NOT NULL, p1_world_y REAL NOT NULL, p1_world_z REAL NOT NULL,
	p2_eye_x REAL NOT NULL, p2_eye_y REAL NOT NULL, p2_eye_z REAL NOT NULL,
	p2_world_x REAL NOT NULL, p2_world_y REAL NOT NULL, p2_world_z REAL NOT NULL,
	p1_in_air INTEGER NOT NULL DEFAULT 0, p1_speed REAL, p1_weapon TEXT,
	p2_in_air INTEGER NOT NULL DEFAULT 0, p2_speed REAL, p2_weapon TEXT,
	p1_pitch REAL NOT NULL DEFAULT 0, p2_pitch REAL NOT NULL DEFAULT 0,
	-- Yaw in degrees, stored beside pitch (DESIGN 4.8 crosshair placement needs the
	-- full view direction). Sign and units are not yet verified against a real demo.
	p1_yaw REAL NOT NULL DEFAULT 0, p2_yaw REAL NOT NULL DEFAULT 0,
	PRIMARY KEY (window_id, tick)
);
CREATE INDEX IF NOT EXISTS idx_encounter_window_samples_match ON encounter_window_samples(match_id);

-- One row per encounter (one side of a window). window_id is the window whose
-- samples this encounter reads.
CREATE TABLE IF NOT EXISTS encounters (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	match_id INTEGER NOT NULL REFERENCES matches(id) ON DELETE CASCADE,
	window_id INTEGER NOT NULL REFERENCES encounter_windows(id) ON DELETE CASCADE,
	round INTEGER NOT NULL,
	shooter TEXT NOT NULL,
	enemy TEXT NOT NULL,
	start_tick INTEGER NOT NULL,
	end_tick INTEGER NOT NULL,
	seed_tick INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_encounters_match ON encounters(match_id);

-- One row per player (SteamID64) whose profile picture was last requested
-- (internal/avatars). requested_at is Unix seconds of the attempt, recorded
-- on failure too, so a failing profile is not re-requested within 24 hours.
-- status is "ok" (a picture was stored) or "failed" (the attempt failed).
CREATE TABLE IF NOT EXISTS player_avatars (
	steam_id TEXT PRIMARY KEY,
	requested_at INTEGER NOT NULL,
	status TEXT NOT NULL DEFAULT ''
);
