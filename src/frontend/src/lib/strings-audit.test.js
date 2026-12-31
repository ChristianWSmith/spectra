// strings-audit.test.js — the mechanical pin for the criterion in
// AGENTS.md: "user-facing text speaks the user's domain — never
// implementation language" (owner, 2026-11-14). It scans every app-rendered
// string medium and fails on implementation
// language, with the criterion's exemptions in ONE block below
// (the webstorage.test.js:1-40 pattern: rule → failing test, comment-stripped
// scan, exemptions in one const).
//
// The criterion partitions user-facing text into four classes (this test's
// own four-way reading of it):
//   class 1 — free chrome copy (markup text/attrs)  → catalog (lib/strings/)
//   class 2 — domain-keyed table values             → stay with their table; scanned
//   class 3 — content prose (glossary/seed docs/templates/docs manual)
//                                                    → CONTENT_FILES; scanned, sweep scope
//   class 4 — developer-only CLI help text and generated code (cs2find, the
//             metric-doc and devtool internals) → POWER_SURFACES / POWER_PREFIXES;
//             exempt, each entry with its kind. The SQL console is not in that
//             set: owner ruling — its copy is catalog-keyed (lib/strings/sqlconsole.js)
//             and checked like any other view.
// Check A (denylist over all five media) fails NEW violations anywhere;
// pre-existing ones sit in the dated PENDING_DENYLIST ledger and are removed
// as the sweep rewords them (a stale entry fails too — the ledger is a
// contract, webstorage's PREF_SITES liveness pin pattern).
// Check B (the class-1 ratchet) is unconditional: every non-power-surfaced
// Svelte file that carries free chrome copy must import the catalog.
// Check D (length tiers, owner 2026-11-15) is the character-budget pin:
// tier 1 ≤70 chars, tier 2 ≤200 chars over the same media, default-tight
// classification (unknown ⇒ tier 1) — its inputs, declarations and rule
// live beside HINT_KEYS below. Check E (verb-like input hints, same owner,
// same day) has its own dated block after TIER2_MAX — it reads no budgets.
//
// Check A also pins the layering-prefix rule: a `pkg: `-prefixed string in
// non-test Go is package vocabulary that reaches errText verbatim. Since
// store-B (2026-11-15) that check fires on EVERY literal of EVERY non-test
// Go file — any file, any position — with two structural carve-outs only:
// never-rendered positions (log call sites, panic arguments and strings
// predicate needles — cut in goScan, and cut from the denylist too) and
// PREFIX_EXEMPT's frozen playerJobError tokens. Its exemptions and liveness
// run through the same ledger test as DENYLIST_EXEMPT's.
//
// Run: node --test src/lib/strings-audit.test.js   (from frontend/)
import test from 'node:test';
import assert from 'node:assert/strict';
import { readdirSync, readFileSync, existsSync } from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { parse } from 'svelte/compiler';

// Repo module root (…/src/) — every path below is relative to it.
const SRC = fileURLToPath(new URL('../../../', import.meta.url));
const FE = path.join(SRC, 'frontend/src');

// ---------------------------------------------------------------------------
// Exemptions — ONE dated block. Every exemption entry carries a `kind` and a
// `why`, so the entry itself says why it is exempt. The kinds (a closed set):
//   power-surface  a developer- or power-user surface (the expression editor's
//                  example, the SQL console's keyword validator). Its copy is
//                  NOT exempt from the catalog: the console's strings live in
//                  lib/strings/sqlconsole.js and are checked like any view.
//   developer-cli  developer-only CLI help text (cs2find and its internals).
//   generated-code output a build step writes; code, not authored copy.
//   mini-label     a short field-only label — the placeholder is the field's
//                  only visible label and is not a verb-style hint.
//   passthrough    a placeholder whose text resolves at another checked site.
//   content-prose  long-form prose with its own content model: scanned and
//                  reported as sweep scope, never failing.
//   sql-code       read-only SQL text in a component query, not copy.
//   code-syntax    a drawing or date-format token (an SVG path command, an
//                  ISO 8601 designator), not copy.
//   mechanism-token a layering prefix read on purpose by a strip/classify list.
//   hint-source    NOT an exemption: a declared hint const whose text is
//                  verb-checked here (it has no placeholder attribute of its own).
// The denylist ledger (PENDING_DENYLIST) is the migration ratchet; it only
// ever shrinks.
// ---------------------------------------------------------------------------

// power-surface / developer-cli / generated-code — exempt from the copy scan
// by construction (AGENTS.md criterion bullet, "Exempt power surfaces").
const POWER_SURFACES = [
  {
    path: 'frontend/src/lib/builtins/generated/sources.js',
    kind: 'generated-code',
    why: 'the builtin panels’ Svelte source, written by the build generator — code, not authored copy',
  },
  {
    path: 'internal/metrics/doc.go',
    kind: 'power-surface',
    why: 'the metric expression grammar reference, written for the people who author expressions',
  },
  {
    path: 'internal/mappack/devtool.go',
    kind: 'developer-cli',
    why: 'cs2find internals — the developer CLI’s own text',
  },
];
const POWER_PREFIXES = [
  {
    prefix: 'cmd/cs2find/',
    kind: 'developer-cli',
    why: 'cs2find help text — a developer tool’s CLI help, not product copy',
  },
];

// content-prose — scanned (the content test below enumerates them) but never
// failing: reported as sweep scope rather than blocked. `lib/docs/` covers the
// docs manual by directory prefix (markdown.js, registry.js and the manuals/
// modules).
const CONTENT_FILES = [
  { path: 'frontend/src/lib/definitions.js', kind: 'content-prose', why: 'the glossary, the AGENTS canonical home for term definitions' },
  { prefix: 'frontend/src/lib/docs/', kind: 'content-prose', why: 'the docs manual — long-form guide prose and its content modules' },
  { path: 'internal/store/schema.sql', kind: 'content-prose', why: 'the seed `doc` column — the metric tooltip text' },
  { path: 'internal/report/templates/match.md', kind: 'content-prose', why: 'an exported match report template — a document, not chrome' },
];

// Check A ledger — pre-existing denylist hits, keyed file → exact literal
// text. Seeded 2026-11-14 with 42 entries across 11 files (30 bound-service
// entries covering 35 construction sites + 12 store/extract/seed literals),
// then drained the SAME day by Strings Stage 3 / Sweep-A: every entry was
// reworded at emit in Go and deleted here in the same commit. Empty today —
// and that is the contract: NEW strings matching the denylist fail anywhere,
// an entry that stops matching must be deleted here, and a reword must take
// its entry with it (a stale entry fails Check A-ledger below).
const PENDING_DENYLIST = {};

// Check A exemptions — denylist hits that are NOT user copy at all: their
// context is code the user never reads, so they are not sweep scope and never
// belong in the ledger. Same `file` → literal keying as PENDING_DENYLIST and
// the same liveness contract (Check A-ledger). Each entry: `kind` + `why`.
const DENYLIST_EXEMPT = {
  'updatecheck.go': [
    {
      text: 'https://proxy.golang.org',
      kind: 'module-proxy-url',
      why: 'the Go module proxy the demo-parser version lookup queries; a request URL, never rendered',
    },
  ],
  'updateparser.go': [
    {
      text: 'github.com/markus-wa/demoinfocs-golang/v6',
      kind: 'module-path',
      why: 'the parser module path the version lookup requests from the module proxy; a request key, never rendered',
    },
  ],
  'frontend/src/lib/heatkinds.js': [
    {
      text: `WITH hits AS (
  SELECT p.* FROM (
  SELECT ez.match_id AS match_id, e.round AS round, e.attacker AS subject_key,
    m.map || '|' || CAST(ez.zone_key AS TEXT) AS dim,
    CASE WHEN e.apos_x IS NOT NULL AND e.apos_y IS NOT NULL THEN e.apos_x ELSE e.pos_x END AS x,
    CASE WHEN e.apos_x IS NOT NULL AND e.apos_y IS NOT NULL THEN e.apos_y ELSE e.pos_y END AS y,
    CASE WHEN e.apos_x IS NOT NULL AND e.apos_y IS NOT NULL THEN e.apos_z ELSE e.pos_z END AS z
  FROM event_zones AS ez
  JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq
  JOIN matches AS m ON m.id = ez.match_id
  JOIN kill_credit AS kcr ON kcr.match_id = e.match_id AND kcr.seq = e.seq AND kcr.counts_as_kill = 1
  WHERE ez.match_id IN (SELECT value FROM json_each(:match_ids))
    AND ez.src = 'event'
    AND ez.role = 'attacker'
    AND ez.zone_key IS NOT NULL
    AND e.kind = 'kill'
    AND e.attacker <> ''
    AND NOT is_bot_key(e.attacker)
  ) AS p
  WHERE p.x IS NOT NULL AND p.y IS NOT NULL
  AND (:round_from IS NULL OR p.round >= :round_from)
  AND (:round_to IS NULL OR p.round <= :round_to)
  AND (:steam_id IS NULL OR p.subject_key = :steam_id)
  AND (:steam_ids IS NULL OR p.subject_key IN (SELECT value FROM json_each(:steam_ids)))
  AND (:side_rounds IS NULL OR EXISTS (SELECT 1 FROM json_each(:side_rounds) AS sr
    WHERE json_extract(sr.value, '$[0]') = p.match_id AND json_extract(sr.value, '$[1]') = p.round
      AND json_extract(sr.value, '$[2]') = p.subject_key))
  AND ((:z_min IS NULL AND :z_max IS NULL)
    OR (p.z IS NULL AND :include_unknown_z = 1)
    OR (p.z IS NOT NULL AND (:z_min IS NULL OR p.z >= :z_min) AND (:z_max IS NULL OR p.z < :z_max)))
)
SELECT h.subject_key AS subject_key, h.dim AS dim, COUNT(*) AS value FROM hits AS h GROUP BY h.subject_key, h.dim
UNION ALL
SELECT '' AS subject_key, h.dim AS dim, COUNT(*) AS value FROM hits AS h GROUP BY h.dim
-- Kills by zone. A kill counts for its killer (the attacker's linkage in event_zones, role
-- attacker) when the kill_credit rule counts it as a kill. It is placed at the killer's own
-- position when the event carries one, else at the event's position; a kill with no position is
-- not plotted. A bot killer never counts. The zone's dim is "<map>|<zone key>". Every row is one
-- player and one zone; the subject '' row is the all-players fold of the same rows. The filters
-- (round range, player, team, z band) apply to each row first.`,
      kind: 'sql-code',
      why: 'the built-in zone value statement kills (HEAT_BUILTIN_ZONE_SQL): read-only SQL a zones view reads, never rendered as copy',
    },
    {
      text: `WITH hits AS (
  SELECT p.* FROM (
  SELECT ez.match_id AS match_id, e.round AS round, e.victim AS subject_key,
    m.map || '|' || CAST(ez.zone_key AS TEXT) AS dim,
    e.pos_x AS x,
    e.pos_y AS y,
    e.pos_z AS z
  FROM event_zones AS ez
  JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq
  JOIN matches AS m ON m.id = ez.match_id
  JOIN kill_credit AS kcr ON kcr.match_id = e.match_id AND kcr.seq = e.seq AND kcr.counts_as_death = 1
  WHERE ez.match_id IN (SELECT value FROM json_each(:match_ids))
    AND ez.src = 'event'
    AND ez.role = 'victim'
    AND ez.zone_key IS NOT NULL
    AND e.kind = 'kill'
    AND e.victim <> ''
    AND NOT is_bot_key(e.victim)
  ) AS p
  WHERE p.x IS NOT NULL AND p.y IS NOT NULL
  AND (:round_from IS NULL OR p.round >= :round_from)
  AND (:round_to IS NULL OR p.round <= :round_to)
  AND (:steam_id IS NULL OR p.subject_key = :steam_id)
  AND (:steam_ids IS NULL OR p.subject_key IN (SELECT value FROM json_each(:steam_ids)))
  AND (:side_rounds IS NULL OR EXISTS (SELECT 1 FROM json_each(:side_rounds) AS sr
    WHERE json_extract(sr.value, '$[0]') = p.match_id AND json_extract(sr.value, '$[1]') = p.round
      AND json_extract(sr.value, '$[2]') = p.subject_key))
  AND ((:z_min IS NULL AND :z_max IS NULL)
    OR (p.z IS NULL AND :include_unknown_z = 1)
    OR (p.z IS NOT NULL AND (:z_min IS NULL OR p.z >= :z_min) AND (:z_max IS NULL OR p.z < :z_max)))
)
SELECT h.subject_key AS subject_key, h.dim AS dim, COUNT(*) AS value FROM hits AS h GROUP BY h.subject_key, h.dim
UNION ALL
SELECT '' AS subject_key, h.dim AS dim, COUNT(*) AS value FROM hits AS h GROUP BY h.dim
-- Deaths by zone. A death counts for its victim (the victim's linkage in event_zones, role victim)
-- when the kill_credit rule counts it as a death. It is placed at the victim's own position
-- (pos_x/pos_y/pos_z). A bot victim never counts. The subject is the victim; the subject '' row is
-- the all-players fold.`,
      kind: 'sql-code',
      why: 'the built-in zone value statement deaths (HEAT_BUILTIN_ZONE_SQL): read-only SQL a zones view reads, never rendered as copy',
    },
    {
      text: `WITH hits AS (
  SELECT p.* FROM (
  SELECT ez.match_id AS match_id, e.round AS round, e.victim AS subject_key,
    m.map || '|' || CAST(ez.zone_key AS TEXT) AS dim,
    e.pos_x AS x,
    e.pos_y AS y,
    e.pos_z AS z
  FROM event_zones AS ez
  JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq
  JOIN matches AS m ON m.id = ez.match_id
  JOIN damage_credit AS dcr ON dcr.match_id = e.match_id AND dcr.seq = e.seq AND dcr.counts = 1
  WHERE ez.match_id IN (SELECT value FROM json_each(:match_ids))
    AND ez.src = 'event'
    AND ez.role = 'victim'
    AND ez.zone_key IS NOT NULL
    AND e.kind = 'damage'
    AND e.victim <> ''
    AND NOT is_bot_key(e.victim)
  ) AS p
  WHERE p.x IS NOT NULL AND p.y IS NOT NULL
  AND (:round_from IS NULL OR p.round >= :round_from)
  AND (:round_to IS NULL OR p.round <= :round_to)
  AND (:steam_id IS NULL OR p.subject_key = :steam_id)
  AND (:steam_ids IS NULL OR p.subject_key IN (SELECT value FROM json_each(:steam_ids)))
  AND (:side_rounds IS NULL OR EXISTS (SELECT 1 FROM json_each(:side_rounds) AS sr
    WHERE json_extract(sr.value, '$[0]') = p.match_id AND json_extract(sr.value, '$[1]') = p.round
      AND json_extract(sr.value, '$[2]') = p.subject_key))
  AND ((:z_min IS NULL AND :z_max IS NULL)
    OR (p.z IS NULL AND :include_unknown_z = 1)
    OR (p.z IS NOT NULL AND (:z_min IS NULL OR p.z >= :z_min) AND (:z_max IS NULL OR p.z < :z_max)))
)
SELECT h.subject_key AS subject_key, h.dim AS dim, COUNT(*) AS value FROM hits AS h GROUP BY h.subject_key, h.dim
UNION ALL
SELECT '' AS subject_key, h.dim AS dim, COUNT(*) AS value FROM hits AS h GROUP BY h.dim
-- Damage by zone. A damage event counts for the damaged player (the victim's linkage, role victim)
-- when the damage_credit rule counts it. It is placed at the damaged player's position
-- (pos_x/pos_y/pos_z). The subject is the victim; the subject '' row is the all-players fold.`,
      kind: 'sql-code',
      why: 'the built-in zone value statement damage (HEAT_BUILTIN_ZONE_SQL): read-only SQL a zones view reads, never rendered as copy',
    },
    {
      text: `WITH hits AS (
  SELECT p.* FROM (
  SELECT ez.match_id AS match_id, e.round AS round, e.attacker AS subject_key,
    m.map || '|' || CAST(ez.zone_key AS TEXT) AS dim,
    e.pos_x AS x,
    e.pos_y AS y,
    e.pos_z AS z
  FROM event_zones AS ez
  JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq
  JOIN matches AS m ON m.id = ez.match_id
  WHERE ez.match_id IN (SELECT value FROM json_each(:match_ids))
    AND ez.src = 'event'
    AND ez.role = 'attacker'
    AND ez.zone_key IS NOT NULL
    AND e.kind = 'grenade_throw'
    AND e.attacker <> ''
    AND NOT is_bot_key(e.attacker)
    AND e.weapon IN ('HE Grenade')
  ) AS p
  WHERE p.x IS NOT NULL AND p.y IS NOT NULL
  AND (:round_from IS NULL OR p.round >= :round_from)
  AND (:round_to IS NULL OR p.round <= :round_to)
  AND (:steam_id IS NULL OR p.subject_key = :steam_id)
  AND (:steam_ids IS NULL OR p.subject_key IN (SELECT value FROM json_each(:steam_ids)))
  AND (:side_rounds IS NULL OR EXISTS (SELECT 1 FROM json_each(:side_rounds) AS sr
    WHERE json_extract(sr.value, '$[0]') = p.match_id AND json_extract(sr.value, '$[1]') = p.round
      AND json_extract(sr.value, '$[2]') = p.subject_key))
  AND ((:z_min IS NULL AND :z_max IS NULL)
    OR (p.z IS NULL AND :include_unknown_z = 1)
    OR (p.z IS NOT NULL AND (:z_min IS NULL OR p.z >= :z_min) AND (:z_max IS NULL OR p.z < :z_max)))
)
SELECT h.subject_key AS subject_key, h.dim AS dim, COUNT(*) AS value FROM hits AS h GROUP BY h.subject_key, h.dim
UNION ALL
SELECT '' AS subject_key, h.dim AS dim, COUNT(*) AS value FROM hits AS h GROUP BY h.dim
-- HE grenade thrown, by zone: the grenade throw (events kind grenade_throw) at the thrower's own
-- position, counted for the thrower's linkage (role attacker). The subject is the thrower; the
-- subject '' row is the all-players fold.`,
      kind: 'sql-code',
      why: 'the built-in zone value statement he_thrown (HEAT_BUILTIN_ZONE_SQL): read-only SQL a zones view reads, never rendered as copy',
    },
    {
      text: `WITH hits AS (
  SELECT p.* FROM (
  SELECT ez.match_id AS match_id, e.round AS round, e.attacker AS subject_key,
    m.map || '|' || CAST(ez.zone_key AS TEXT) AS dim,
    e.pos_x AS x,
    e.pos_y AS y,
    e.pos_z AS z
  FROM event_zones AS ez
  JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq
  JOIN matches AS m ON m.id = ez.match_id
  WHERE ez.match_id IN (SELECT value FROM json_each(:match_ids))
    AND ez.src = 'event'
    AND ez.role = 'attacker'
    AND ez.zone_key IS NOT NULL
    AND e.kind = 'grenade'
    AND e.attacker <> ''
    AND NOT is_bot_key(e.attacker)
    AND e.weapon IN ('HE Grenade')
  ) AS p
  WHERE p.x IS NOT NULL AND p.y IS NOT NULL
  AND (:round_from IS NULL OR p.round >= :round_from)
  AND (:round_to IS NULL OR p.round <= :round_to)
  AND (:steam_id IS NULL OR p.subject_key = :steam_id)
  AND (:steam_ids IS NULL OR p.subject_key IN (SELECT value FROM json_each(:steam_ids)))
  AND (:side_rounds IS NULL OR EXISTS (SELECT 1 FROM json_each(:side_rounds) AS sr
    WHERE json_extract(sr.value, '$[0]') = p.match_id AND json_extract(sr.value, '$[1]') = p.round
      AND json_extract(sr.value, '$[2]') = p.subject_key))
  AND ((:z_min IS NULL AND :z_max IS NULL)
    OR (p.z IS NULL AND :include_unknown_z = 1)
    OR (p.z IS NOT NULL AND (:z_min IS NULL OR p.z >= :z_min) AND (:z_max IS NULL OR p.z < :z_max)))
)
SELECT h.subject_key AS subject_key, h.dim AS dim, COUNT(*) AS value FROM hits AS h GROUP BY h.subject_key, h.dim
UNION ALL
SELECT '' AS subject_key, h.dim AS dim, COUNT(*) AS value FROM hits AS h GROUP BY h.dim
-- HE grenade detonated, by zone: the grenade event (events kind grenade) at its detonation
-- position, counted for the thrower's linkage (role attacker). The subject is the thrower; the
-- subject '' row is the all-players fold.`,
      kind: 'sql-code',
      why: 'the built-in zone value statement he_det (HEAT_BUILTIN_ZONE_SQL): read-only SQL a zones view reads, never rendered as copy',
    },
    {
      text: `WITH hits AS (
  SELECT p.* FROM (
  SELECT ez.match_id AS match_id, e.round AS round, e.attacker AS subject_key,
    m.map || '|' || CAST(ez.zone_key AS TEXT) AS dim,
    e.pos_x AS x,
    e.pos_y AS y,
    e.pos_z AS z
  FROM event_zones AS ez
  JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq
  JOIN matches AS m ON m.id = ez.match_id
  WHERE ez.match_id IN (SELECT value FROM json_each(:match_ids))
    AND ez.src = 'event'
    AND ez.role = 'attacker'
    AND ez.zone_key IS NOT NULL
    AND e.kind = 'grenade_throw'
    AND e.attacker <> ''
    AND NOT is_bot_key(e.attacker)
    AND e.weapon IN ('Flashbang')
  ) AS p
  WHERE p.x IS NOT NULL AND p.y IS NOT NULL
  AND (:round_from IS NULL OR p.round >= :round_from)
  AND (:round_to IS NULL OR p.round <= :round_to)
  AND (:steam_id IS NULL OR p.subject_key = :steam_id)
  AND (:steam_ids IS NULL OR p.subject_key IN (SELECT value FROM json_each(:steam_ids)))
  AND (:side_rounds IS NULL OR EXISTS (SELECT 1 FROM json_each(:side_rounds) AS sr
    WHERE json_extract(sr.value, '$[0]') = p.match_id AND json_extract(sr.value, '$[1]') = p.round
      AND json_extract(sr.value, '$[2]') = p.subject_key))
  AND ((:z_min IS NULL AND :z_max IS NULL)
    OR (p.z IS NULL AND :include_unknown_z = 1)
    OR (p.z IS NOT NULL AND (:z_min IS NULL OR p.z >= :z_min) AND (:z_max IS NULL OR p.z < :z_max)))
)
SELECT h.subject_key AS subject_key, h.dim AS dim, COUNT(*) AS value FROM hits AS h GROUP BY h.subject_key, h.dim
UNION ALL
SELECT '' AS subject_key, h.dim AS dim, COUNT(*) AS value FROM hits AS h GROUP BY h.dim
-- Flashbang thrown, by zone: the grenade throw (events kind grenade_throw) at the thrower's own
-- position, counted for the thrower's linkage (role attacker). The subject is the thrower; the
-- subject '' row is the all-players fold.`,
      kind: 'sql-code',
      why: 'the built-in zone value statement flash_thrown (HEAT_BUILTIN_ZONE_SQL): read-only SQL a zones view reads, never rendered as copy',
    },
    {
      text: `WITH hits AS (
  SELECT p.* FROM (
  SELECT ez.match_id AS match_id, e.round AS round, e.attacker AS subject_key,
    m.map || '|' || CAST(ez.zone_key AS TEXT) AS dim,
    e.pos_x AS x,
    e.pos_y AS y,
    e.pos_z AS z
  FROM event_zones AS ez
  JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq
  JOIN matches AS m ON m.id = ez.match_id
  WHERE ez.match_id IN (SELECT value FROM json_each(:match_ids))
    AND ez.src = 'event'
    AND ez.role = 'attacker'
    AND ez.zone_key IS NOT NULL
    AND e.kind = 'grenade'
    AND e.attacker <> ''
    AND NOT is_bot_key(e.attacker)
    AND e.weapon IN ('Flashbang')
  ) AS p
  WHERE p.x IS NOT NULL AND p.y IS NOT NULL
  AND (:round_from IS NULL OR p.round >= :round_from)
  AND (:round_to IS NULL OR p.round <= :round_to)
  AND (:steam_id IS NULL OR p.subject_key = :steam_id)
  AND (:steam_ids IS NULL OR p.subject_key IN (SELECT value FROM json_each(:steam_ids)))
  AND (:side_rounds IS NULL OR EXISTS (SELECT 1 FROM json_each(:side_rounds) AS sr
    WHERE json_extract(sr.value, '$[0]') = p.match_id AND json_extract(sr.value, '$[1]') = p.round
      AND json_extract(sr.value, '$[2]') = p.subject_key))
  AND ((:z_min IS NULL AND :z_max IS NULL)
    OR (p.z IS NULL AND :include_unknown_z = 1)
    OR (p.z IS NOT NULL AND (:z_min IS NULL OR p.z >= :z_min) AND (:z_max IS NULL OR p.z < :z_max)))
)
SELECT h.subject_key AS subject_key, h.dim AS dim, COUNT(*) AS value FROM hits AS h GROUP BY h.subject_key, h.dim
UNION ALL
SELECT '' AS subject_key, h.dim AS dim, COUNT(*) AS value FROM hits AS h GROUP BY h.dim
-- Flashbang detonated, by zone: the grenade event (events kind grenade) at its detonation
-- position, counted for the thrower's linkage (role attacker). The subject is the thrower; the
-- subject '' row is the all-players fold.`,
      kind: 'sql-code',
      why: 'the built-in zone value statement flash_det (HEAT_BUILTIN_ZONE_SQL): read-only SQL a zones view reads, never rendered as copy',
    },
    {
      text: `WITH hits AS (
  SELECT p.* FROM (
  SELECT ez.match_id AS match_id, e.round AS round, e.attacker AS subject_key,
    m.map || '|' || CAST(ez.zone_key AS TEXT) AS dim,
    e.pos_x AS x,
    e.pos_y AS y,
    e.pos_z AS z
  FROM event_zones AS ez
  JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq
  JOIN matches AS m ON m.id = ez.match_id
  WHERE ez.match_id IN (SELECT value FROM json_each(:match_ids))
    AND ez.src = 'event'
    AND ez.role = 'attacker'
    AND ez.zone_key IS NOT NULL
    AND e.kind = 'grenade_throw'
    AND e.attacker <> ''
    AND NOT is_bot_key(e.attacker)
    AND e.weapon IN ('Smoke Grenade')
  ) AS p
  WHERE p.x IS NOT NULL AND p.y IS NOT NULL
  AND (:round_from IS NULL OR p.round >= :round_from)
  AND (:round_to IS NULL OR p.round <= :round_to)
  AND (:steam_id IS NULL OR p.subject_key = :steam_id)
  AND (:steam_ids IS NULL OR p.subject_key IN (SELECT value FROM json_each(:steam_ids)))
  AND (:side_rounds IS NULL OR EXISTS (SELECT 1 FROM json_each(:side_rounds) AS sr
    WHERE json_extract(sr.value, '$[0]') = p.match_id AND json_extract(sr.value, '$[1]') = p.round
      AND json_extract(sr.value, '$[2]') = p.subject_key))
  AND ((:z_min IS NULL AND :z_max IS NULL)
    OR (p.z IS NULL AND :include_unknown_z = 1)
    OR (p.z IS NOT NULL AND (:z_min IS NULL OR p.z >= :z_min) AND (:z_max IS NULL OR p.z < :z_max)))
)
SELECT h.subject_key AS subject_key, h.dim AS dim, COUNT(*) AS value FROM hits AS h GROUP BY h.subject_key, h.dim
UNION ALL
SELECT '' AS subject_key, h.dim AS dim, COUNT(*) AS value FROM hits AS h GROUP BY h.dim
-- Smoke grenade thrown, by zone: the grenade throw (events kind grenade_throw) at the thrower's
-- own position, counted for the thrower's linkage (role attacker). The subject is the thrower; the
-- subject '' row is the all-players fold.`,
      kind: 'sql-code',
      why: 'the built-in zone value statement smoke_thrown (HEAT_BUILTIN_ZONE_SQL): read-only SQL a zones view reads, never rendered as copy',
    },
    {
      text: `WITH hits AS (
  SELECT p.* FROM (
  SELECT ez.match_id AS match_id, e.round AS round, e.attacker AS subject_key,
    m.map || '|' || CAST(ez.zone_key AS TEXT) AS dim,
    e.pos_x AS x,
    e.pos_y AS y,
    e.pos_z AS z
  FROM event_zones AS ez
  JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq
  JOIN matches AS m ON m.id = ez.match_id
  WHERE ez.match_id IN (SELECT value FROM json_each(:match_ids))
    AND ez.src = 'event'
    AND ez.role = 'attacker'
    AND ez.zone_key IS NOT NULL
    AND e.kind = 'grenade'
    AND e.attacker <> ''
    AND NOT is_bot_key(e.attacker)
    AND e.weapon IN ('Smoke Grenade')
  ) AS p
  WHERE p.x IS NOT NULL AND p.y IS NOT NULL
  AND (:round_from IS NULL OR p.round >= :round_from)
  AND (:round_to IS NULL OR p.round <= :round_to)
  AND (:steam_id IS NULL OR p.subject_key = :steam_id)
  AND (:steam_ids IS NULL OR p.subject_key IN (SELECT value FROM json_each(:steam_ids)))
  AND (:side_rounds IS NULL OR EXISTS (SELECT 1 FROM json_each(:side_rounds) AS sr
    WHERE json_extract(sr.value, '$[0]') = p.match_id AND json_extract(sr.value, '$[1]') = p.round
      AND json_extract(sr.value, '$[2]') = p.subject_key))
  AND ((:z_min IS NULL AND :z_max IS NULL)
    OR (p.z IS NULL AND :include_unknown_z = 1)
    OR (p.z IS NOT NULL AND (:z_min IS NULL OR p.z >= :z_min) AND (:z_max IS NULL OR p.z < :z_max)))
)
SELECT h.subject_key AS subject_key, h.dim AS dim, COUNT(*) AS value FROM hits AS h GROUP BY h.subject_key, h.dim
UNION ALL
SELECT '' AS subject_key, h.dim AS dim, COUNT(*) AS value FROM hits AS h GROUP BY h.dim
-- Smoke grenade detonated, by zone: the grenade event (events kind grenade) at its detonation
-- position, counted for the thrower's linkage (role attacker). The subject is the thrower; the
-- subject '' row is the all-players fold.`,
      kind: 'sql-code',
      why: 'the built-in zone value statement smoke_det (HEAT_BUILTIN_ZONE_SQL): read-only SQL a zones view reads, never rendered as copy',
    },
    {
      text: `WITH hits AS (
  SELECT p.* FROM (
  SELECT ez.match_id AS match_id, e.round AS round, e.attacker AS subject_key,
    m.map || '|' || CAST(ez.zone_key AS TEXT) AS dim,
    e.pos_x AS x,
    e.pos_y AS y,
    e.pos_z AS z
  FROM event_zones AS ez
  JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq
  JOIN matches AS m ON m.id = ez.match_id
  WHERE ez.match_id IN (SELECT value FROM json_each(:match_ids))
    AND ez.src = 'event'
    AND ez.role = 'attacker'
    AND ez.zone_key IS NOT NULL
    AND e.kind = 'grenade_throw'
    AND e.attacker <> ''
    AND NOT is_bot_key(e.attacker)
    AND e.weapon IN ('Molotov', 'Incendiary Grenade')
  ) AS p
  WHERE p.x IS NOT NULL AND p.y IS NOT NULL
  AND (:round_from IS NULL OR p.round >= :round_from)
  AND (:round_to IS NULL OR p.round <= :round_to)
  AND (:steam_id IS NULL OR p.subject_key = :steam_id)
  AND (:steam_ids IS NULL OR p.subject_key IN (SELECT value FROM json_each(:steam_ids)))
  AND (:side_rounds IS NULL OR EXISTS (SELECT 1 FROM json_each(:side_rounds) AS sr
    WHERE json_extract(sr.value, '$[0]') = p.match_id AND json_extract(sr.value, '$[1]') = p.round
      AND json_extract(sr.value, '$[2]') = p.subject_key))
  AND ((:z_min IS NULL AND :z_max IS NULL)
    OR (p.z IS NULL AND :include_unknown_z = 1)
    OR (p.z IS NOT NULL AND (:z_min IS NULL OR p.z >= :z_min) AND (:z_max IS NULL OR p.z < :z_max)))
)
SELECT h.subject_key AS subject_key, h.dim AS dim, COUNT(*) AS value FROM hits AS h GROUP BY h.subject_key, h.dim
UNION ALL
SELECT '' AS subject_key, h.dim AS dim, COUNT(*) AS value FROM hits AS h GROUP BY h.dim
-- Molotov or incendiary grenade thrown, by zone: the grenade throw (events kind grenade_throw) at
-- the thrower's own position, counted for the thrower's linkage (role attacker). The subject is
-- the thrower; the subject '' row is the all-players fold.`,
      kind: 'sql-code',
      why: 'the built-in zone value statement molotov_thrown (HEAT_BUILTIN_ZONE_SQL): read-only SQL a zones view reads, never rendered as copy',
    },
    {
      text: `WITH hits AS (
  SELECT p.* FROM (
  SELECT ez.match_id AS match_id, e.round AS round, e.attacker AS subject_key,
    m.map || '|' || CAST(ez.zone_key AS TEXT) AS dim,
    e.pos_x AS x,
    e.pos_y AS y,
    e.pos_z AS z
  FROM event_zones AS ez
  JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq
  JOIN matches AS m ON m.id = ez.match_id
  WHERE ez.match_id IN (SELECT value FROM json_each(:match_ids))
    AND ez.src = 'event'
    AND ez.role = 'attacker'
    AND ez.zone_key IS NOT NULL
    AND e.kind = 'grenade'
    AND e.attacker <> ''
    AND NOT is_bot_key(e.attacker)
    AND e.weapon IN ('Molotov', 'Incendiary Grenade')
  ) AS p
  WHERE p.x IS NOT NULL AND p.y IS NOT NULL
  AND (:round_from IS NULL OR p.round >= :round_from)
  AND (:round_to IS NULL OR p.round <= :round_to)
  AND (:steam_id IS NULL OR p.subject_key = :steam_id)
  AND (:steam_ids IS NULL OR p.subject_key IN (SELECT value FROM json_each(:steam_ids)))
  AND (:side_rounds IS NULL OR EXISTS (SELECT 1 FROM json_each(:side_rounds) AS sr
    WHERE json_extract(sr.value, '$[0]') = p.match_id AND json_extract(sr.value, '$[1]') = p.round
      AND json_extract(sr.value, '$[2]') = p.subject_key))
  AND ((:z_min IS NULL AND :z_max IS NULL)
    OR (p.z IS NULL AND :include_unknown_z = 1)
    OR (p.z IS NOT NULL AND (:z_min IS NULL OR p.z >= :z_min) AND (:z_max IS NULL OR p.z < :z_max)))
)
SELECT h.subject_key AS subject_key, h.dim AS dim, COUNT(*) AS value FROM hits AS h GROUP BY h.subject_key, h.dim
UNION ALL
SELECT '' AS subject_key, h.dim AS dim, COUNT(*) AS value FROM hits AS h GROUP BY h.dim
-- Molotov or incendiary grenade detonated, by zone: the grenade event (events kind grenade) at its
-- detonation position, counted for the thrower's linkage (role attacker). The subject is the
-- thrower; the subject '' row is the all-players fold.`,
      kind: 'sql-code',
      why: 'the built-in zone value statement molotov_det (HEAT_BUILTIN_ZONE_SQL): read-only SQL a zones view reads, never rendered as copy',
    },
    {
      text: `WITH hits AS (
  SELECT p.* FROM (
  SELECT ez.match_id AS match_id, e.round AS round, e.attacker AS subject_key,
    m.map || '|' || CAST(ez.zone_key AS TEXT) AS dim,
    e.pos_x AS x,
    e.pos_y AS y,
    e.pos_z AS z
  FROM event_zones AS ez
  JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq
  JOIN matches AS m ON m.id = ez.match_id
  WHERE ez.match_id IN (SELECT value FROM json_each(:match_ids))
    AND ez.src = 'event'
    AND ez.role = 'attacker'
    AND ez.zone_key IS NOT NULL
    AND e.kind = 'grenade_throw'
    AND e.attacker <> ''
    AND NOT is_bot_key(e.attacker)
    AND e.weapon IN ('Decoy Grenade')
  ) AS p
  WHERE p.x IS NOT NULL AND p.y IS NOT NULL
  AND (:round_from IS NULL OR p.round >= :round_from)
  AND (:round_to IS NULL OR p.round <= :round_to)
  AND (:steam_id IS NULL OR p.subject_key = :steam_id)
  AND (:steam_ids IS NULL OR p.subject_key IN (SELECT value FROM json_each(:steam_ids)))
  AND (:side_rounds IS NULL OR EXISTS (SELECT 1 FROM json_each(:side_rounds) AS sr
    WHERE json_extract(sr.value, '$[0]') = p.match_id AND json_extract(sr.value, '$[1]') = p.round
      AND json_extract(sr.value, '$[2]') = p.subject_key))
  AND ((:z_min IS NULL AND :z_max IS NULL)
    OR (p.z IS NULL AND :include_unknown_z = 1)
    OR (p.z IS NOT NULL AND (:z_min IS NULL OR p.z >= :z_min) AND (:z_max IS NULL OR p.z < :z_max)))
)
SELECT h.subject_key AS subject_key, h.dim AS dim, COUNT(*) AS value FROM hits AS h GROUP BY h.subject_key, h.dim
UNION ALL
SELECT '' AS subject_key, h.dim AS dim, COUNT(*) AS value FROM hits AS h GROUP BY h.dim
-- Decoy grenade thrown, by zone: the grenade throw (events kind grenade_throw) at the thrower's
-- own position, counted for the thrower's linkage (role attacker). The subject is the thrower; the
-- subject '' row is the all-players fold.`,
      kind: 'sql-code',
      why: 'the built-in zone value statement decoy_thrown (HEAT_BUILTIN_ZONE_SQL): read-only SQL a zones view reads, never rendered as copy',
    },
    {
      text: `WITH hits AS (
  SELECT p.* FROM (
  SELECT ez.match_id AS match_id, e.round AS round, e.attacker AS subject_key,
    m.map || '|' || CAST(ez.zone_key AS TEXT) AS dim,
    e.pos_x AS x,
    e.pos_y AS y,
    e.pos_z AS z
  FROM event_zones AS ez
  JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq
  JOIN matches AS m ON m.id = ez.match_id
  WHERE ez.match_id IN (SELECT value FROM json_each(:match_ids))
    AND ez.src = 'event'
    AND ez.role = 'attacker'
    AND ez.zone_key IS NOT NULL
    AND e.kind = 'grenade'
    AND e.attacker <> ''
    AND NOT is_bot_key(e.attacker)
    AND e.weapon IN ('Decoy Grenade')
  ) AS p
  WHERE p.x IS NOT NULL AND p.y IS NOT NULL
  AND (:round_from IS NULL OR p.round >= :round_from)
  AND (:round_to IS NULL OR p.round <= :round_to)
  AND (:steam_id IS NULL OR p.subject_key = :steam_id)
  AND (:steam_ids IS NULL OR p.subject_key IN (SELECT value FROM json_each(:steam_ids)))
  AND (:side_rounds IS NULL OR EXISTS (SELECT 1 FROM json_each(:side_rounds) AS sr
    WHERE json_extract(sr.value, '$[0]') = p.match_id AND json_extract(sr.value, '$[1]') = p.round
      AND json_extract(sr.value, '$[2]') = p.subject_key))
  AND ((:z_min IS NULL AND :z_max IS NULL)
    OR (p.z IS NULL AND :include_unknown_z = 1)
    OR (p.z IS NOT NULL AND (:z_min IS NULL OR p.z >= :z_min) AND (:z_max IS NULL OR p.z < :z_max)))
)
SELECT h.subject_key AS subject_key, h.dim AS dim, COUNT(*) AS value FROM hits AS h GROUP BY h.subject_key, h.dim
UNION ALL
SELECT '' AS subject_key, h.dim AS dim, COUNT(*) AS value FROM hits AS h GROUP BY h.dim
-- Decoy grenade detonated, by zone: the grenade event (events kind grenade) at its detonation
-- position, counted for the thrower's linkage (role attacker). The subject is the thrower; the
-- subject '' row is the all-players fold.`,
      kind: 'sql-code',
      why: 'the built-in zone value statement decoy_det (HEAT_BUILTIN_ZONE_SQL): read-only SQL a zones view reads, never rendered as copy',
    },
    {
      text: `WITH hk AS (
  SELECT p.* FROM (
  SELECT ez.match_id AS match_id, e.round AS round, e.attacker AS subject_key,
    m.map || '|' || CAST(ez.zone_key AS TEXT) AS dim,
    CASE WHEN e.apos_x IS NOT NULL AND e.apos_y IS NOT NULL THEN e.apos_x ELSE e.pos_x END AS x,
    CASE WHEN e.apos_x IS NOT NULL AND e.apos_y IS NOT NULL THEN e.apos_y ELSE e.pos_y END AS y,
    CASE WHEN e.apos_x IS NOT NULL AND e.apos_y IS NOT NULL THEN e.apos_z ELSE e.pos_z END AS z
  FROM event_zones AS ez
  JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq
  JOIN matches AS m ON m.id = ez.match_id
  JOIN kill_credit AS kcr ON kcr.match_id = e.match_id AND kcr.seq = e.seq AND kcr.counts_as_kill = 1
  WHERE ez.match_id IN (SELECT value FROM json_each(:match_ids))
    AND ez.src = 'event'
    AND ez.role = 'attacker'
    AND ez.zone_key IS NOT NULL
    AND e.kind = 'kill'
    AND e.attacker <> ''
    AND NOT is_bot_key(e.attacker)
  ) AS p
  WHERE p.x IS NOT NULL AND p.y IS NOT NULL
  AND (:round_from IS NULL OR p.round >= :round_from)
  AND (:round_to IS NULL OR p.round <= :round_to)
  AND (:steam_id IS NULL OR p.subject_key = :steam_id)
  AND (:steam_ids IS NULL OR p.subject_key IN (SELECT value FROM json_each(:steam_ids)))
  AND (:side_rounds IS NULL OR EXISTS (SELECT 1 FROM json_each(:side_rounds) AS sr
    WHERE json_extract(sr.value, '$[0]') = p.match_id AND json_extract(sr.value, '$[1]') = p.round
      AND json_extract(sr.value, '$[2]') = p.subject_key))
  AND ((:z_min IS NULL AND :z_max IS NULL)
    OR (p.z IS NULL AND :include_unknown_z = 1)
    OR (p.z IS NOT NULL AND (:z_min IS NULL OR p.z >= :z_min) AND (:z_max IS NULL OR p.z < :z_max)))
),
k AS (
SELECT h.subject_key AS subject_key, h.dim AS dim, COUNT(*) AS value FROM hk AS h GROUP BY h.subject_key, h.dim
UNION ALL
SELECT '' AS subject_key, h.dim AS dim, COUNT(*) AS value FROM hk AS h GROUP BY h.dim
),
hd AS (
  SELECT p.* FROM (
  SELECT ez.match_id AS match_id, e.round AS round, e.victim AS subject_key,
    m.map || '|' || CAST(ez.zone_key AS TEXT) AS dim,
    e.pos_x AS x,
    e.pos_y AS y,
    e.pos_z AS z
  FROM event_zones AS ez
  JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq
  JOIN matches AS m ON m.id = ez.match_id
  JOIN kill_credit AS kcr ON kcr.match_id = e.match_id AND kcr.seq = e.seq AND kcr.counts_as_death = 1
  WHERE ez.match_id IN (SELECT value FROM json_each(:match_ids))
    AND ez.src = 'event'
    AND ez.role = 'victim'
    AND ez.zone_key IS NOT NULL
    AND e.kind = 'kill'
    AND e.victim <> ''
    AND NOT is_bot_key(e.victim)
  ) AS p
  WHERE p.x IS NOT NULL AND p.y IS NOT NULL
  AND (:round_from IS NULL OR p.round >= :round_from)
  AND (:round_to IS NULL OR p.round <= :round_to)
  AND (:steam_id IS NULL OR p.subject_key = :steam_id)
  AND (:steam_ids IS NULL OR p.subject_key IN (SELECT value FROM json_each(:steam_ids)))
  AND (:side_rounds IS NULL OR EXISTS (SELECT 1 FROM json_each(:side_rounds) AS sr
    WHERE json_extract(sr.value, '$[0]') = p.match_id AND json_extract(sr.value, '$[1]') = p.round
      AND json_extract(sr.value, '$[2]') = p.subject_key))
  AND ((:z_min IS NULL AND :z_max IS NULL)
    OR (p.z IS NULL AND :include_unknown_z = 1)
    OR (p.z IS NOT NULL AND (:z_min IS NULL OR p.z >= :z_min) AND (:z_max IS NULL OR p.z < :z_max)))
),
d AS (
SELECT h.subject_key AS subject_key, h.dim AS dim, COUNT(*) AS value FROM hd AS h GROUP BY h.subject_key, h.dim
UNION ALL
SELECT '' AS subject_key, h.dim AS dim, COUNT(*) AS value FROM hd AS h GROUP BY h.dim
),
dims AS (SELECT subject_key, dim FROM k UNION SELECT subject_key, dim FROM d)
SELECT dims.subject_key AS subject_key, dims.dim AS dim,
  CASE WHEN COALESCE(k.value, 0) = 0 AND COALESCE(d.value, 0) = 0 THEN NULL
    ELSE 1.0 * COALESCE(k.value, 0) / MAX(COALESCE(d.value, 0), 1) END AS value
FROM dims
LEFT JOIN k ON k.subject_key = dims.subject_key AND k.dim = dims.dim
LEFT JOIN d ON d.subject_key = dims.subject_key AND d.dim = dims.dim
-- K/D by zone: the kills statement divided by the deaths statement, per player and zone, with a
-- death floor of one (kills / max(deaths, 1)); a pair with neither a kill nor a death is NULL. The
-- all-players row divides the all-players totals the same way.`,
      kind: 'sql-code',
      why: 'the built-in zone value statement kd (HEAT_BUILTIN_ZONE_SQL): read-only SQL a zones view reads, never rendered as copy',
    },
    {
      text: `WITH hits AS (
  SELECT p.* FROM (
  SELECT ez.match_id AS match_id, e.round AS round, e.attacker AS subject_key,
    m.map || '|' || CAST(ez.zone_key AS TEXT) AS dim,
    CASE WHEN e.apos_x IS NOT NULL AND e.apos_y IS NOT NULL THEN e.apos_x ELSE e.pos_x END AS x,
    CASE WHEN e.apos_x IS NOT NULL AND e.apos_y IS NOT NULL THEN e.apos_y ELSE e.pos_y END AS y,
    CASE WHEN e.apos_x IS NOT NULL AND e.apos_y IS NOT NULL THEN e.apos_z ELSE e.pos_z END AS z
  FROM event_zones AS ez
  JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq
  JOIN matches AS m ON m.id = ez.match_id
  WHERE ez.match_id IN (SELECT value FROM json_each(:match_ids))
    AND ez.src = 'event'
    AND ez.role = 'attacker'
    AND ez.zone_key IS NOT NULL
    AND 1 = 1
    AND e.attacker <> ''
    AND NOT is_bot_key(e.attacker)
  UNION ALL
  SELECT ez.match_id AS match_id, e.round AS round, e.victim AS subject_key,
    m.map || '|' || CAST(ez.zone_key AS TEXT) AS dim,
    e.pos_x AS x,
    e.pos_y AS y,
    e.pos_z AS z
  FROM event_zones AS ez
  JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq
  JOIN matches AS m ON m.id = ez.match_id
  WHERE ez.match_id IN (SELECT value FROM json_each(:match_ids))
    AND ez.src = 'event'
    AND ez.role = 'victim'
    AND ez.zone_key IS NOT NULL
    AND 1 = 1
    AND e.victim <> ''
    AND NOT is_bot_key(e.victim)
  ) AS p
  WHERE p.x IS NOT NULL AND p.y IS NOT NULL
  AND (:round_from IS NULL OR p.round >= :round_from)
  AND (:round_to IS NULL OR p.round <= :round_to)
  AND (:steam_id IS NULL OR p.subject_key = :steam_id)
  AND (:steam_ids IS NULL OR p.subject_key IN (SELECT value FROM json_each(:steam_ids)))
  AND (:side_rounds IS NULL OR EXISTS (SELECT 1 FROM json_each(:side_rounds) AS sr
    WHERE json_extract(sr.value, '$[0]') = p.match_id AND json_extract(sr.value, '$[1]') = p.round
      AND json_extract(sr.value, '$[2]') = p.subject_key))
  AND ((:z_min IS NULL AND :z_max IS NULL)
    OR (p.z IS NULL AND :include_unknown_z = 1)
    OR (p.z IS NOT NULL AND (:z_min IS NULL OR p.z >= :z_min) AND (:z_max IS NULL OR p.z < :z_max)))
)
SELECT h.subject_key AS subject_key, h.dim AS dim, COUNT(*) AS value FROM hits AS h GROUP BY h.subject_key, h.dim
UNION ALL
SELECT '' AS subject_key, h.dim AS dim, COUNT(*) AS value FROM hits AS h GROUP BY h.dim
-- Presence by zone: every linked event a player is party to (attacker or victim linkage), counted
-- per player and zone. Presence has no event population of its own (the raster is a sampled grid),
-- so this is the recorded-events footprint the linkages hold. The subject '' row is the all-
-- players fold.`,
      kind: 'sql-code',
      why: 'the built-in zone value statement presence (HEAT_BUILTIN_ZONE_SQL): read-only SQL a zones view reads, never rendered as copy',
    },
  ],
  'frontend/src/lib/utilitysource.svelte.js': [
    {
      text: "FROM utility_events u ",
      kind: "sql-code",
      why: "read-only SQL the Utility reads run (utilitySource), never rendered as copy",
    },
    {
      text: "LEFT JOIN event_zones tz ON tz.match_id = u.match_id AND tz.src = 'utility' AND tz.seq = u.seq AND tz.role = 'throw' ",
      kind: "sql-code",
      why: "read-only SQL the Utility reads run (utilitySource), never rendered as copy",
    },
    {
      text: "LEFT JOIN event_zones dz ON dz.match_id = u.match_id AND dz.src = 'utility' AND dz.seq = u.seq AND dz.role = 'det' ",
      kind: "sql-code",
      why: "read-only SQL the Utility reads run (utilitySource), never rendered as copy",
    },
    {
      text: "SELECT e.tick, e.attacker, e.weapon, CASE WHEN f.seq IS NULL OR NOT json_valid(e.detail_json) THEN e.detail_json ELSE json_patch(e.detail_json, json_object('strength', f.strength, 'dir', f.dir, 'speed', f.speed)) END FROM events e LEFT JOIN throw_facts f ON f.match_id = e.match_id AND f.seq = e.seq WHERE e.match_id = :match_id AND e.kind = 'grenade_throw'",
      kind: "sql-code",
      why: "read-only SQL the Utility reads run (utilitySource), never rendered as copy",
    },
  ],
  'frontend/src/lib/builtins/match/panelhelpers.js': [
    {
      text: 'SELECT side, equip_value FROM round_economy ',
      kind: 'sql-code',
      why: 'the Rounds tab’s round economy component query (read-only SQL, scoped to the round by :match_id and :round)',
    },
    {
      text: 'SELECT side, class, why FROM round_side_classes WHERE match_id = :match_id AND round = :round',
      kind: 'sql-code',
      why: 'the Rounds tab’s round side-class component query (read-only SQL, scoped to the round)',
    },
    {
      text: "LEFT JOIN event_zones az ON az.match_id = e.match_id AND az.src = 'event' AND az.seq = e.seq AND az.role = 'attacker' ",
      kind: 'sql-code',
      why: 'the Rounds tab’s round detail component query (read-only SQL): the killer-zone linkage join over the stored event_zones rows',
    },
    {
      text: "LEFT JOIN event_zones vz ON vz.match_id = e.match_id AND vz.src = 'event' AND vz.seq = e.seq AND vz.role = 'victim' ",
      kind: 'sql-code',
      why: 'the same round detail query’s victim-zone linkage join',
    },
    {
      text: 'LEFT JOIN round_entries re ON re.match_id = r.match_id AND re.round = r.number ',
      kind: 'sql-code',
      why: 'the Rounds tab’s rounds read (SQL_ROUNDS): the first-blood join over the stored round_entries rows (read-only SQL, scoped to the round by r.number)',
    },
  ],
  'internal/store/query_store.go': [
    {
      text: 'commit',
      kind: 'power-surface',
      why: 'a SQL keyword the read-only SQL console’s validator rejects (the SQLite identifier `commit`) — SQL text, not git tooling; the console’s own copy is catalog-keyed',
    },
  ],
  // The write-back plan's test-only injection seams (plan 3.7 / 5.9 / 3.10):
  // the crash-point names are SPECTRA_TEST_CRASH_POINT's values and the
  // SQLITE_* labels are what an injected COMMIT fault returns. Every hook
  // reads testing.Testing() FIRST and returns before the env var is even
  // touched, so in a shipped binary these strings are unreachable — never
  // rendered by the app or by an export. The denylist match is the word
  // "commit" (git tooling / SQL keyword), not user copy.
  'internal/writeback/crashinject.go': [
    {
      text: 'after-commit',
      kind: 'mechanism-token',
      why: 'SPECTRA_TEST_CRASH_POINT value for the post-commit stop (plan 3.7) — test-only seam, inert in a shipped binary, never app-rendered',
    },
    {
      text: 'inside-commit',
      kind: 'mechanism-token',
      why: 'SPECTRA_TEST_CRASH_POINT value for the in-commit stop (plan 5.9 scenario 3) — test-only seam, inert in a shipped binary, never app-rendered',
    },
  ],
  'internal/writeback/commitfault.go': [
    {
      text: 'SQLITE_BUSY (injected commit fault)',
      kind: 'code-syntax',
      why: 'the synthetic error an injected COMMIT fault returns (plan 3.10) — the hook is testing.Testing()-gated, so this can never reach a caller, let alone a user',
    },
    {
      text: 'SQLITE_IOERR_FSYNC (injected commit fault)',
      kind: 'code-syntax',
      why: 'same: a synthetic injected-fault label, unreachable outside tests',
    },
    {
      text: 'SQLITE_IOERR (injected commit fault)',
      kind: 'code-syntax',
      why: 'same: a synthetic injected-fault label, unreachable outside tests',
    },
  ],
};

// Check A exemptions for the PREFIX rule (same shape as DENYLIST_EXEMPT): a
// layering prefix that must stay, because the literal is not error copy the
// UI ever renders. Same liveness contract (Check A-ledger). Everything else
// with a prefix was reworded at the source (2026-11-15, store-B).
const PREFIX_EXEMPT = {
  'internal/library/library.go': [
    {
      text: 'store: ',
      kind: 'mechanism-token',
      why: "playerJobError's strip/classify token (jobErrPrefixes + the frame arms) — the import-pipeline framing mechanism itself; rewriting it is a playerJobError behavior change, fenced out of store-B. A no-op for the reworded store family.",
    },
    {
      text: 'analytics: ',
      kind: 'mechanism-token',
      why: "same strip/classify list — the analysis-failure frame arm; the compute family is reworded, so the token only ever matches nothing.",
    },
    {
      text: 'sidecar: ',
      kind: 'mechanism-token',
      why: 'same strip/classify list — the save-failure frame arm; the sidecar family is reworded, so the token only ever matches nothing.',
    },
    {
      text: 'library: ',
      kind: 'mechanism-token',
      why: 'same strip/classify list — the library token (errShuttingDown was already reworded in store-A, so it was already a no-op).',
    },
  ],
};

// ---------------------------------------------------------------------------
// Check D — length tiers (owner's three answers, 2026-11-15): tier 1 common
// locations ≤70 characters, tier 2 hints ≤200 characters, tier 3 anything
// longer must be a help affordance to the user guide (guide prose itself is
// never capped — it IS the destination).
//
// Classification rule (2026-11-15, DEFAULT-TIGHT): unclassified copy is
// tier 1 — new copy must fit 70 characters unless deliberately declared a
// hint. A catalog key is tier 2 only when (a) the markup references it from
// a `title=` attribute (a tooltip is a hint; derived mechanically below) or
// (b) it is declared in HINT_KEYS here. Wholesale tier 2 by medium, per the
// owner's rulings: seed `doc` values (measured whole — Formula included,
// what the user hovers is what counts), definitions.js strings (measured as
// exported — the derived *_DEF constants carry their "Term — " prefix, which
// is exactly the hovered text) and Go error format strings that surface
// through errText. Inline literals are tier 2 only at a `title=` position or
// via HINT_INLINE. Counts are of the static string: catalog templates keep
// their {arg} placeholders. Exempt, never measured: lib/docs/ guide prose
// (the tier-3 destination), the report templates (exported documents, not
// chrome), class-4 power surfaces (POWER_SURFACES/POWER_PREFIXES), test
// files.
// ---------------------------------------------------------------------------

// Tier-2 catalog declarations — key path → why it is a hint (mandatory,
// asserted in Check D; a declared key that leaves the catalog fails as
// stale, the PENDING_DENYLIST liveness contract). Every entry renders as a
// tooltip, footnote or in-place explanatory note, never as a label.
const HINT_KEYS = {
  // The CS2 data archive's explanations (Settings' card line, the first-start popup's fine print):
  // sentences that say what Export and Import do, the hint tier by their length.
  'settings.cs2TransferNote': 'a card explanation: what Export writes and what Import replaces',
  'common.mapPackImportHint': 'a fine-print note on the first-start popup: where the zip comes from and what Import replaces',
  // builtin panel copy (ruling 46, C5i): the Economy definitions and card
  // formulas are tooltips (a title or a card's hover text), and the Explorer
  // reference notes and the heatmap's no-rows note are footnotes — hints, not
  // labels, so they keep the longer tier.
  'economy.equipDef': 'a tooltip — the equipment-value definition the curve toggle shows on hover',
  'economy.netWorthDef': 'a tooltip — the net-worth definition the curve toggle shows on hover',
  'economy.cardPistolDoc': 'a card formula tooltip — the economy card’s definition on hover',
  'economy.cardLostDoc': 'a card formula tooltip — the economy card’s definition on hover',
  'economy.cardBuyDoc': 'a card formula tooltip — the economy card’s definition on hover',
  'economy.cardFavoriteWinDoc': 'a card formula tooltip — the economy card’s definition on hover',
  'economy.cardUnderdogWinDoc': 'a card formula tooltip — the economy card’s definition on hover',
  'economy.cardEvenWinDoc': 'a card formula tooltip — the economy card’s definition on hover',
  // the Export video popup's Output hints: the InfoPopovers beside the Bitrate and Encoder quality selects, what each choice does
  'exportVideo.bitrateHint': 'an info popover beside the Bitrate select, what the setting sets',
  'exportVideo.encoderQualityHint': 'an info popover beside the Encoder quality select, what the choice trades',
  // content notices: each line is an in-place note under the panel title, saying what the
  // unsupported content affects and whether a Spectra update or a CS2 data read clears it
  'match.contentMapUnsupported': 'an in-place note under the content panel — the effect of an unsupported map',
  'match.contentGunUnsupported': 'an in-place note under the content panel — the effect of an unsupported firearm',
  'match.contentGunMissing': 'an in-place note under the content panel — the CS2 data read that clears a firearm',
  'match.contentMapMissing': 'an in-place note under the content panel — a supported map whose data is not read',
  'match.contentMapStale': 'an in-place note under the content panel — a map pack read by an older Spectra',
  'match.contentWeaponUnknown': 'an in-place note under the content panel — a weapon the parser named no known way',
  'match.contentWeaponNoName': 'an in-place note under the content panel — a weapon the parser gave no name',
  'match.contentGrenadeUnsupported': 'an in-place note under the content panel — the effect of an unsupported grenade',
  // the start-up notice after a crash: an in-place note in the CS2 data dialog or under the app title, what happened and what to do
  'common.crashNoticeTitle': 'an in-place note under the app title or in the CS2 data dialog — what happened',
  'common.crashNoticeAdvice': 'an in-place note under the app title or in the CS2 data dialog — what to do',
  'heatmaps.noEventRows': 'an in-panel footnote explaining why a click opened no replay',
  'library.refUserCommands': 'a reference footnote under the Explorer’s message list — explains a count',
  'library.refVoiceData': 'a reference footnote under the Explorer’s message list — explains a count',
  'library.refSosSounds': 'a reference footnote under the Explorer’s message list — explains a count',
  'library.refBallistics': 'a reference footnote under the Explorer’s message list — explains a count',
  'builder.headNoteScopes': 'header note under the Builder title — where match- and profile-bound metrics show',
  'analysisrules.headNote': 'header note under the Analysis primitives title — what the zone sets and the analysis rules hold',
  'common.mapPackNotFoundIntro': 'asset-prompt explanatory copy — the paragraph guiding the no-radar decision',
  'common.mapPackNotFoundFine': 'asset-prompt explanatory copy — the offline/local-storage assurance',
  'common.mapPackFoundIntro': 'asset-prompt explanatory copy — the paragraph listing what extraction reads',
  'common.mapPackFoundFine': 'asset-prompt explanatory copy — the local-storage assurance',
  'exportVideo.mapSoftNote': 'the one note under the export resolution when the map is drawn coarser than it, with its detail',
  'common.renderHint': 'the hint under the High-res radars heading — what a render is, how long it takes and what it needs',
  'settings.highResHint': 'hint under the high-res radar setting — what on and off show, and that renders are kept',
  'library.encKeyStatus': 'in-place note pointing at the per-match key status',
  'library.importDirsNote': 'footnote under the import listing (scan depth + copy semantics)',
  'profiles.sparkFootnote': 'footnote under the match-history sparkline',
  'replay.noSidecarNote': 'in-place note explaining missing position data',
  'settings.demoCopyHint': 'hint under the demo-copies setting (what keeping a copy buys)',
  'settings.importDirsNote': 'footnote under the import-dirs list (scan depth + copy semantics)',
  'settings.defaultsEffect': 'footnote naming the default import dirs',
  'settings.copyOnImportHint': 'hint under the copy-on-import switch (on/off consequences)',
  'settings.backgroundWorkNote': 'footnote under the parallel-work setting (what shares the budget)',
  'settings.parallelWorkHint': 'hint beside the parallel-work stepper (units, default, ceiling)',
  'settings.memoryHeadroomHint': 'hint beside the memory-headroom stepper (what it holds back, MB units, default, 0 = off)',
  'settings.firstReserveHint': 'hint beside the first-job-reserve stepper (the extra free memory a map drawing needs, MB, until measured)',
  'settings.cs2AssetsNote': 'footnote under CS2 assets (where they are read from)',
  'settings.extractHint': 'hint under the asset-extraction button (what it extracts)',
  'settings.themeHint': 'hint under the theme picker (default + persistence)',
  'settings.fontSizeHint': 'hint under the font-size picker (scale + persistence)',
  'settings.colorblindHint': 'hint under the colorblind choice (which colours change, and the CSS it writes)',
  'settings.highVisHint': 'hint under the high vis choice (what the outline adds to the replay and exports)',
  'settings.appearHint': 'hint under the animation choice (what animates, what Match system follows)',
  'settings.appearHintSystemOff': 'hint under the animation choice when the OS has motion turned off',
  'settings.pluginsNoteTail': 'footnote tail for the plugin formats line',
  'settings.buildPluginNote': 'in-place note under the Build-plugin dialog title (what the dialog bundles)',
  'settings.trustModelNote': 'footnote stating the trust model (no auto-update)',
  'settings.volAnnouncerHint': 'hint under the announcer-volume slider (which lines)',
  'settings.volFootstepsHint': 'hint under the footsteps-volume slider (default state)',
  'settings.soundEffectsNote': 'footnote under sound effects (provenance + playback)',
  'analysisrules.tradeOppHint': 'hint beside the trade-opportunity distance field (what counts)',
  'analysisrules.tradeOppTitle': 'a tooltip — the trade-opportunity definition on the distance field label, shown on hover',
  'analysisrules.rangeError': 'error shown when a rule value is outside its accepted range (blocks Save)',
  'analysisrules.blindFloorHint': 'hint beside the flash blind floor field (what counts, default)',
  'analysisrules.aimEngageHint': 'hint beside the aim engagement window field (what counts as an engagement, default)',
  'analysisrules.aimConeHint': 'hint beside the aim shot cone field (which shots count toward time to first shot, default)',
  'analysisrules.aimGraceHint': 'hint beside the aim kill grace field (what kill counts inside an encounter, default)',
  'analysisrules.visRequiredHint': 'hint beside the points-required field (what counts, cap per view, default)',
  'analysisrules.visDistHint': 'hint beside the maximum distance field (what is not a sighting, 0 = unlimited, default)',
  'analysisrules.burstGapHint': 'hint beside the burst gap field (what makes neighbouring shots one burst, default)',
  'analysisrules.burstMinHint': 'hint beside the burst minimum field (the shortest burst, default)',
  'analysisrules.loadoutCardsHint': 'footnote under the four loadout threshold cards (one player vs the team of five)',
  'analysisrules.loadoutEditorIntro': 'in-place note under the loadout editor title (what the definition covers)',
};

// Tier-2 inline declarations — same contract as HINT_KEYS (why mandatory,
// prefix liveness asserted in Check D): a class-1 inline literal whose
// rendered role is a hint rather than a label. Matched by trimmed prefix so
// a reword of the body does not silently orphan the declaration.
const HINT_INLINE = [];

const TIER1_MAX = 70;
const TIER2_MAX = 200;

// ---------------------------------------------------------------------------
// Check E — input hints speak in actions (owner, 2026-11-15: "all input hints
// should be verb-like — 'Search players...' is good, while 'e.g. de_mirage'
// is bad").
//
// Scope = `placeholder=` attributes in markup: an INPUT HINT. An aria-label, a
// `title` tooltip and a select option are other media (label, tooltip,
// choice) and are deliberately not checked here.
//
// Rule: the first whitespace-separated word of the RESOLVED hint text must be
// a member of the closed VERB_ALLOWLIST below. FAIL-CLOSED — a first word
// nobody declared is a violation, never an implicit pass, so a new hint verb
// is a declared change (each entry carries its `why`).
//
// Exemptions are ONE dated HINT_* block below (never scattered whitelisting),
// each entry carrying its `kind` and a non-empty `why`, plus a liveness
// contract (an entry whose site disappeared fails Check E's declaration
// assertions, like the PENDING_DENYLIST ledger). The kinds are defined in the
// exemptions block above. HINT_NONVERB holds mini-labels, HINT_EXEMPT the
// power-surface hint, HINT_PASSTHROUGH the unresolvable placeholders; the SQL
// console's placeholders are catalog keys in HINT_NONVERB, not exempt copy.
//
// Orthogonal to Check D: this check never reads a length budget, and every
// length tier still applies to the reworded hints independently.
// ---------------------------------------------------------------------------

// Closed verb allowlist — first whitespace token only. Each entry declares WHY
// the verb belongs (mandatory, asserted in Check E-decls); unused-but-declared
// verbs are allowed (they are the vocabulary a future hint may reach for),
// stale EXEMPTIONS are not (they must match a live site).
const VERB_ALLOWLIST = {
  Search: 'the search idiom — the box finds rows the library already has (Search players…, Search metrics…, Search sections)',
  Filter: 'the facet idiom — narrows an already-listed set (Filter matches…, Filter by map...)',
  Type: 'free-text entry that is neither a path nor a value (Type a command or search…)',
  Enter: 'typed-value entry fields — paths, names and labels the user supplies (Enter a plugin path or manifest.json…)',
  Select: 'pickers asking for a choice among offered options (Select match… — MatchPicker’s own default hint)',
  Describe: 'prose fields whose content is user-authored explanation (Describe what this counts…)',
  Name: 'fields whose whole job is naming an entity (Name this saved query…)',
  Document: 'the metric Doc field, which points at the Formula: convention (Document the formula — …)',
};

// mini-label — a short field-only label whose text is not a verb-style hint
// (the owner's 2026-11-15 ruling for the endpoint markers, extended to the
// SQL console's save form). Keyed by the catalog key (the site's id).
const HINT_NONVERB = {
  'sqlconsole.namePlaceholder': {
    kind: 'mini-label',
    why: 'the placeholder is the Query name field’s only visible label (the save form has no visible label), so it is not a verb-style hint; the full name is its aria-label "Query name"',
  },
  'sqlconsole.descriptionPlaceholder': {
    kind: 'mini-label',
    why: 'the placeholder is the Query description field’s only visible label, so it is not a verb-style hint; the full name is its aria-label "Query description"',
  },
  'replay.loopStartPlaceholder': {
    kind: 'mini-label',
    why: 'endpoint marker (ruling 2026-11-15) — the placeholder is the loop-from field’s only visible label; the full name is its sr-only label "Loop start time"',
  },
  'replay.loopStopPlaceholder': {
    kind: 'mini-label',
    why: 'endpoint marker (ruling 2026-11-15) — the placeholder is the loop-to field’s only visible label; the full name is its sr-only label "Loop stop time"',
  },
};

// Keyed `<rel file>#<site id>`.
const HINT_EXEMPT = {
  'frontend/src/lib/views/Builder.svelte#const:EXAMPLE': {
    kind: 'power-surface',
    why: 'the expression editor’s EXAMPLE script — metric expression text for power users; Builder is outside POWER_SURFACES, so the exemption is declared here',
  },
};

// Keyed `<rel file>#<site id>`. The text is resolved and verb-checked at the
// site that owns it (the caller’s own placeholder, or a HINT_SOURCES const).
const HINT_PASSTHROUGH = {
  'frontend/src/lib/components/SuggestInput.svelte#expr:hint': {
    kind: 'passthrough',
    why: 'the $derived `hint` expression — resolves to the caller’s placeholder (checked at its own site) or to S.common.searchPlayersHint (checked via HINT_SOURCES)',
  },
  'frontend/src/lib/components/SourceEditor.svelte#expr:placeholder': {
    kind: 'passthrough',
    why: 'the component’s placeholder prop — passes the caller’s own hint to Monaco and the fallback textarea; resolved and verb-checked at the caller’s site (the Builder’s EXAMPLE, HINT_EXEMPT)',
  },
  'frontend/src/lib/components/TokenSelect.svelte#expr:placeholder': {
    kind: 'passthrough',
    why: 'the component’s placeholder prop — passes the caller’s own hint through to the input (resolved and verb-checked at the caller’s site, reports.metricHint = "Search stats…")',
  },
};

// hint-source — NOT an exemption: a const whose text renders as an input hint
// WITHOUT sitting on a placeholder attribute of its own, so it must still pass
// the verb rule. Keyed by file; `catalog` is the catalog key the hint is read
// from, or `name` is the same-file const the extractor resolves.
const HINT_SOURCES = {
  'frontend/src/lib/components/SuggestInput.svelte': {
    kind: 'hint-source',
    catalog: 'common.searchPlayersHint',
    why: 'the owner’s canonical hint — rendered into placeholder={hint} by SuggestInput’s player kind without a placeholder attribute of its own (the catalog key, resolved and verb-checked here)',
  },
};

// ---------------------------------------------------------------------------
// The denylist — terms that are never the user's business (implementation
// language, browser chrome), with the reason attached (AGENTS.md criterion
// bullet, "Must NOT name" — each term's `why` below states its own reason).
// Case-sensitive unless noted.
// ---------------------------------------------------------------------------
const DENYLIST = [
  { term: 'Go stats', re: /Go stats/, why: 'fixed Go stats — the owner-reported violation class' },
  { term: 'fixed Go', re: /fixed Go/, why: 'developer shorthand' },
  { term: 'golang', re: /\bgolang\b/, why: 'a programming language is never the user’s business' },
  { term: 'seed(s)', re: /\bseeds?\b/, why: 'a seeding mechanism the user does not operate' },
  { term: 'binding(s)', re: /\bbindings?\b/, why: 'generated-code plumbing' },
  { term: 'sweep(s)', re: /\bsweeps?\b/, why: 'our migration waves, not the product' },
  { term: 'worktree(s)', re: /\bworktrees?\b/, why: 'git tooling' },
  { term: 'commit(s)', re: /\bcommits?\b/, why: 'git tooling (SQL keyword contexts are ledgered below)' },
  { term: 'stub(s)', re: /\bstubs?\b/, why: 'dev scaffolding' },
  { term: 'refactor', re: /\brefactor/i, why: 'dev-process verb' },
  { term: 'backfill', re: /\bbackfill/i, why: 'dev-process verb' },
  { term: 'migration(s)', re: /\bmigrations?\b/i, why: 'dev-process noun' },
  // Browser chrome (owner, 2026-11-14): "though this project leverages
  // web technology, it is not a web app, it is a desktop app" — the
  // guide's "address bar … copied link" line was the second sighting.
  { term: 'address bar', re: /address bar/i, why: 'browser chrome — Spectra is a desktop app, not a web app' },
];

// DB table names in prose. The table set is read from schema.sql DDL at test
// time (underscored names only — bare names like `rounds`/`clutches` are the
// user’s own vocabulary and are never denied). Applies to prose media only:
// svelte markup, JS modules, catalog values, content prose and the bound
// service layer’s error strings — never to SQL/expression code.
const TABLE_TERMS = (() => {
  const ddl = readFileSync(path.join(SRC, 'internal/store/schema.sql'), 'utf8');
  return [...new Set([...ddl.matchAll(/^CREATE TABLE(?: IF NOT EXISTS)? ([a-z_]+)/gm)]
    .map((m) => m[1]).filter((n) => n.includes('_')))];
})();

// Expression/SQL context exemption (AGENTS.md criterion bullet: table names
// are denied in prose only — "expressions exempt"). A literal that IS
// expression content — starts with `Formula:` or with the expression
// grammar’s `from <table>…` shape — is exempt as a whole; prose around a
// Formula: segment inside a longer sentence is not.
const EXPRESSION_CONTEXT = /^\s*(?:Formula:|from\s+[<&])/;

// Package prefixes on Go errors that surface through errText verbatim —
// implementation artifacts the user never asked for (AGENTS.md criterion
// bullet, "Must NOT name"). Contract since store-B (2026-11-15): checked
// over EVERY literal of EVERY non-test Go file — any file, any position —
// because the thin-delegate services pass these strings to errText
// unwrapped. The only carve-outs are structural: never-rendered positions
// (log call sites, panic arguments, strings predicate needles — goScan) and
// PREFIX_EXEMPT's frozen mechanism tokens.
const PREFIX_RE = /^(store|metrics|query|dialogs|platform|analytics|plugin|library|report|sidecar): /;

// The service layer — top-level *service.go files plus dialogs.go. The
// prefix gate no longer uses it (store-B widened to every Go file); it
// defines the file set for TestServiceErrorsAreUserFacing, the zero-bypass
// pin that asserts service errors are user-facing copy by construction.
const SVC_FILE = /^[^/]*service\.go$|^dialogs\.go$/;

const SRC_EXT = new Set(['.js', '.svelte']);
const isPower = (rel) => POWER_SURFACES.some((e) => e.path === rel) || POWER_PREFIXES.some((e) => rel.startsWith(e.prefix));
const isContent = (f) => CONTENT_FILES.some((e) => (e.prefix ? f.startsWith(e.prefix) : f === e.path));
const isTestFile = (name) => name.endsWith('.test.js');

// stripComments — quote-aware removal of /* … */ and // … tails. This is THE
// canonical stripper (webstorage.test.js:40); it is not exported there and
// importing that test file would register its suite inside this process, so
// the pattern is mirrored here — if webstorage ever exports it, import instead.
function stripComments(src) {
  let out = src.replace(/\/\*[\s\S]*?\*\//g, '');
  out = out
    .split('\n')
    .map((line) => {
      let quote = null;
      for (let i = 0; i < line.length - 1; i++) {
        const c = line[i];
        if (quote) {
          if (c === quote && line[i - 1] !== '\\') quote = null;
          continue;
        }
        if (c === "'" || c === '"' || c === '`') {
          quote = c;
          continue;
        }
        if (c === '/' && line[i + 1] === '/') return line.slice(0, i);
      }
      return line;
    })
    .join('\n');
  return out;
}

function walk(dir, accept, ignore = new Set(), out = []) {
  for (const e of readdirSync(dir, { withFileTypes: true })) {
    if (ignore.has(e.name)) continue;
    const p = path.join(dir, e.name);
    if (e.isDirectory()) walk(p, accept, ignore, out);
    else if (accept(e.name)) out.push(p);
  }
  return out;
}

const rel = (p) => path.relative(SRC, p).split(path.sep).join('/');

// --- denylist evaluation for one prose-context literal ---------------------
function denyHits(text, { expression = true } = {}) {
  if (expression && EXPRESSION_CONTEXT.test(text)) return [];
  const out = DENYLIST.filter((d) => d.re.test(text)).map((d) => `${d.term} (${d.why})`);
  for (const t of TABLE_TERMS) {
    if (new RegExp(`\\b${t}\\b`).test(text)) out.push(`table ${t} in prose`);
  }
  return out;
}

// Content prose (class 3): seed docs are scanned as prose units with the
// `Formula: <expr>` segment cut out (the expression itself is exempt —
// AGENTS.md criterion bullet, "expressions exempt"; the prose around it is
// not, e.g.
// "N is the player_stats rows…"). The segment runs to the em-dash that
// follows it (or the end of the doc).
const contentProse = (doc) => doc.replace(/Formula:[^—]*(?:—|$)/g, ' ');

// ---------------------------------------------------------------------------
// Medium 1 — svelte markup (skip <script>/<style>; class-1 literals only:
// user-facing attrs, text nodes, string literals in markup expressions).
// One shared extractor feeds both Check A (denylist) and Check B (ratchet).
// ---------------------------------------------------------------------------
const USER_ATTRS = new Set(['title', 'aria-label', 'placeholder', 'alt', 'label', 'heading', 'message', 'confirmLabel', 'cancelLabel']);
// SKIP_ATTRS — attribute values that are never free copy: styling/routing/
// wiring tokens. `transform` joined 2026-11-15 (S3-C2): its value is an
// SVG geometry token (`rotate(-90 14 14)`), the same criterion as the
// existing d/fill/stroke entries. Blast radius = the three ring-geometry
// sites in the tree (StatusChip ×1, PlayerCard ×2) — StatusChip's ONLY
// counted literal, which is what lets it drain to 0 with no extraction.
const SKIP_ATTRS = new Set(['scope', 'class', 'style', 'href', 'src', 'd', 'viewBox', 'fill', 'stroke', 'id', 'role', 'tabindex', 'type', 'width', 'height', 'min', 'max', 'step', 'for', 'name', 'value', 'key', 'ref', 'target', 'rel', 'datetime', 'transform']);
const isCopy = (s) => /[A-Za-z]{3}/.test(s) && s.trim().length > 0;

function collectSvelte(file) {
  const ast = parse(readFileSync(file, 'utf8'));
  const lits = [];
  const seen = new Set();
  const visit = (n, ctx) => {
    if (!n || typeof n !== 'object' || seen.has(n)) return;
    if (Array.isArray(n)) {
      for (const c of n) visit(c, ctx);
      return;
    }
    if (typeof n.type === 'string') seen.add(n);
    if (n.type === 'Script' || n.type === 'Style') return; // markup only
    if (n.type === 'Attribute' && typeof n.name === 'string') {
      const nm = n.name;
      const raw = n.value;
      const vals = Array.isArray(raw) ? raw : raw ? [raw] : [];
      const literals = vals
        .filter((v) => v && ((v.type === 'Literal' && typeof v.value === 'string') || (v.type === 'Text' && typeof v.data === 'string')))
        .map((v) => (v.type === 'Text' ? { value: v.data } : v));
      const sub = { ...ctx, attr: nm, inAttr: true };
      if (USER_ATTRS.has(nm) || nm.endsWith('Label')) {
        for (const l of literals) if (isCopy(l.value) && !/^(true|false)$/.test(l.value)) lits.push({ attr: nm, text: l.value });
      } else if (!SKIP_ATTRS.has(nm) && !nm.startsWith('class') && !nm.startsWith('style') && !nm.startsWith('on')) {
        if (!/^(true|false|\d+)$/.test(literals.map((l) => l.value).join(''))) {
          for (const l of literals) if (isCopy(l.value)) lits.push({ attr: `?${nm}`, text: l.value });
        }
      }
      for (const k of Object.keys(n)) {
        if (k === 'type' || k === 'parent' || k === 'start' || k === 'end' || k === 'loc' || k === 'name') continue;
        if (n[k] && typeof n[k] === 'object') visit(n[k], sub);
      }
      return;
    }
    if (n.type === 'Text' && !ctx.inAttr && isCopy(n.data)) lits.push({ attr: '(text)', text: n.data });
    if (n.type === 'Literal' && typeof n.value === 'string' && isCopy(n.value)) {
      const a = ctx.attr;
      if (a && (a.startsWith('class') || a.startsWith('style') || a.startsWith('on'))) {
        // skip — not chrome copy
      } else if (/^[a-z][a-z0-9\-/._]*$/.test(n.value) || /^(codicon|rp-|mp-|pk-|pp-)/.test(n.value)) {
        // skip — codicon/class/route token
      } else {
        lits.push({ attr: a ? `(expr ${a})` : '(expr)', text: n.value });
      }
    }
    for (const k of Object.keys(n)) {
      if (k === 'type' || k === 'parent' || k === 'start' || k === 'end' || k === 'loc') continue;
      if (n[k] && typeof n[k] === 'object') visit(n[k], ctx);
    }
  };
  visit(ast, { attr: null, inAttr: false });
  return lits;
}

// ---------------------------------------------------------------------------
// Medium 2 — JS modules (comment-stripped; import/export specifiers skipped —
// /../bindings/… paths are module wiring, not copy).
// ---------------------------------------------------------------------------
function jsLiterals(file) {
  let code = stripComments(readFileSync(file, 'utf8'));
  code = code
    .replace(/^[ \t]*import\b[\s\S]*?\sfrom\s*['"][^'"]*['"];?/gm, '')
    .replace(/^[ \t]*export\b[\s\S]*?\sfrom\s*['"][^'"]*['"];?/gm, '')
    .replace(/^[ \t]*import\s*['"][^'"]*['"];?/gm, '')
    .replace(/(?:^|[^\w$.])import\(\s*['"][^'"]*['"]\s*\)/g, '');
  const out = [];
  for (const m of code.matchAll(/"((?:[^"\\\n]|\\.)*)"|'((?:[^'\\\n]|\\.)*)'|`((?:[^`\\]|\\.)*)`/g)) {
    const v = (m[1] ?? m[2] ?? m[3] ?? '').replace(/\$\{[^}]*\}/g, '');
    if (v) out.push(v);
  }
  return out;
}

// ---------------------------------------------------------------------------
// Medium 3 — Go (non-test; comments and import declarations stripped;
// denylist over every RENDERED literal; table-in-prose at error-construction
// positions; the package prefix over EVERY rendered literal — store-B's
// ratchet: a layering prefix anywhere in non-test Go is error copy that
// reaches errText verbatim, so the position + service-file gate is gone).
// ---------------------------------------------------------------------------

// argSpan returns the index just past the ')' that matches the '(' at openAt,
// skipping string and rune literals (comments are already stripped). An
// unbalanced span falls back to the end of the line — never wider than the
// statement, so a malformed file can only under-exempt (still scanned).
function argSpan(code, openAt) {
  let depth = 0;
  for (let i = openAt; i < code.length; i++) {
    const c = code[i];
    if (c === '"' || c === '`' || c === "'") {
      const q = c;
      i++;
      while (i < code.length && code[i] !== q) {
        if (code[i] === '\\') i++;
        i++;
      }
      if (i >= code.length) break;
      continue;
    }
    if (c === '(') depth++;
    else if (c === ')') {
      depth--;
      if (depth === 0) return i + 1;
    }
  }
  const nl = code.indexOf('\n', openAt);
  return nl < 0 ? openAt : nl;
}

// maskStrings returns a same-length copy of src with every string and rune
// literal's CONTENT blanked (the quotes stay), so a position scan cannot
// match code that only appears inside a string — `fmt.Errorf("don't
// panic(x)")` must not open a panic range. Indices line up with src, so the
// ranges found on the mask apply to the original.
function maskStrings(src) {
  const out = src.split('');
  let i = 0;
  while (i < src.length) {
    const c = src[i];
    if (c === '"' || c === '`' || c === "'") {
      const q = c;
      const raw = q === '`'; // a raw string has no backslash escapes
      i++;
      while (i < src.length && src[i] !== q) {
        if (!raw && src[i] === '\\' && i + 1 < src.length) {
          out[i] = ' ';
          i++;
        }
        out[i] = ' ';
        i++;
      }
      i++; // the closing quote (or the end of a truncated file)
      continue;
    }
    i++;
  }
  return out.join('');
}

// Never-rendered positions — the criterion for BOTH Go rules (the denylist
// and the prefix rule) is APP-RENDERED copy, so a literal that can only reach
// a developer's screen is out of scope. Three structural shapes; no file,
// package, path or symbol-name list anywhere, and no entry that depends on
// which repo the scanner runs in (AGENTS.md: a false positive is a scanner
// bug, fixed with a general rule):
//   (1) the first argument of a log./slog. call — stderr / the log file.
//       The prefix rule has cut these since store-B (2026-11-15). The
//       denylist joins them here (2026-12-15): a log line is not rendered by
//       the app either, so scanning it "everywhere" carried the copy rule
//       past its own criterion — its first false positive was a SQL commit
//       histogram field in the writer's shutdown summary.
//   (2) the argument of panic(...) — a crash trace, the same developer sink.
//       The range is that call's own balanced parentheses, so nothing else on
//       the line is swept in.
//   (3) the needle argument of a strings predicate (HasPrefix, Contains,
//       Equal, …) — a comparison/parse token: it is matched against, never
//       displayed (`strings.HasPrefix(p, "seed=")` names an env-var key).
// Anything not in one of these positions stays scanned — an fmt.Errorf/
// errors.New string, a const label, a plain literal. The search runs on the
// string-masked source, so a code shape that only occurs inside a string
// never opens a range.
function neverRenderedRanges(code) {
  const mask = maskStrings(code);
  const ranges = [];
  for (const m of mask.matchAll(/\b(?:log|slog)\.\w+\(\s*"((?:[^"\\\n]|\\.)*)"/g)) {
    ranges.push([m.index, m.index + m[0].length]);
  }
  for (const m of mask.matchAll(/\bpanic\(/g)) {
    ranges.push([m.index, argSpan(code, m.index + m[0].length - 1)]);
  }
  for (const m of mask.matchAll(
    /\bstrings\.(?:HasPrefix|HasSuffix|Contains|ContainsAny|ContainsRune|Equal|EqualFold|Index|IndexAny|Compare|Count)\(\s*[^,()]*,\s*"((?:[^"\\\n]|\\.)*)"/g,
  )) {
    ranges.push([m.index, m.index + m[0].length]);
  }
  return ranges;
}

function goScan(file) {
  let code = stripComments(readFileSync(file, 'utf8'));
  code = code
    .replace(/^[ \t]*import\s*\(([\s\S]*?)^[ \t]*\)/gm, '')
    .replace(/^[ \t]*import\s+(?:[\w.]+\s+)?"[^"]*"/gm, '')
    .replace(/^[ \t]*import\s+(?:[\w.]+\s+)?`[^`]*`/gm, '');
  const devRanges = neverRenderedRanges(code);
  const inDev = (m) => devRanges.some(([a, b]) => m.index >= a && m.index + m[0].length <= b);
  const scanned = [];
  for (const m of code.matchAll(/"((?:[^"\\\n]|\\.)*)"|`([^`]*)`/g)) {
    const v = m[1] ?? m[2] ?? '';
    if (!v || inDev(m)) continue;
    scanned.push(v);
  }
  const errors = [];
  for (const m of code.matchAll(/\b(?:fmt\.Errorf|errors\.New)\(\s*"((?:[^"\\\n]|\\.)*)"/g)) errors.push(m[1]);
  // The two helper-label shapes — string literals that reach the user
  // WITHOUT passing through fmt.Errorf/errors.New at their own site
  // (see the dated note where they become candidates below).
  const labels = [];
  for (const m of code.matchAll(/\bconst\s+op\s*=\s*"((?:[^"\\\n]|\\.)*)"/g)) labels.push(m[1]);
  for (const m of code.matchAll(/\baffectedOrNotFound\([^,)]*,\s*"((?:[^"\\\n]|\\.)*)"/g)) labels.push(m[1]);
  return { scanned, errors, labels };
}

// ---------------------------------------------------------------------------
// Medium 4 — seed `doc` column values from schema.sql's metrics INSERT
// (content: extracted for the sweep report, never failing).
// ---------------------------------------------------------------------------
function unquote(s) {
  const t = s.trim();
  return t.startsWith("'") && t.endsWith("'") ? t.slice(1, -1).replace(/''/g, "'") : t;
}
function splitTuples(body) {
  const rows = [];
  let depth = 0;
  let cur = '';
  let inStr = false;
  for (let i = 0; i < body.length; i++) {
    const c = body[i];
    if (inStr) {
      cur += c;
      if (c === "'") {
        if (body[i + 1] === "'") cur += body[++i];
        else inStr = false;
      }
      continue;
    }
    if (c === "'") {
      inStr = true;
      cur += c;
      continue;
    }
    if (c === '(') {
      if (depth === 0) cur = '';
      depth++;
      if (depth > 1) cur += c;
      continue;
    }
    if (c === ')') {
      depth--;
      if (depth === 0) rows.push(cur);
      else cur += c;
      continue;
    }
    if (depth > 0) cur += c;
  }
  return rows;
}
function splitFields(tuple) {
  const fields = [];
  let depth = 0;
  let cur = '';
  let inStr = false;
  for (let i = 0; i < tuple.length; i++) {
    const c = tuple[i];
    if (inStr) {
      cur += c;
      if (c === "'") {
        if (tuple[i + 1] === "'") cur += tuple[++i];
        else inStr = false;
      }
      continue;
    }
    if (c === "'") {
      inStr = true;
      cur += c;
      continue;
    }
    if (c === '(' || c === ')') {
      depth += c === '(' ? 1 : -1;
      if (depth > 0) cur += c;
      continue;
    }
    if (c === ',' && depth === 0) {
      fields.push(cur);
      cur = '';
      continue;
    }
    cur += c;
  }
  fields.push(cur);
  return fields;
}
function seedDocs() {
  const sql = readFileSync(path.join(SRC, 'internal/store/schema.sql'), 'utf8');
  // EVERY metrics INSERT (the seed grew beyond the first statement —
  // the subject-axis and identity addenda ship their addressing/format
  // in later INSERTs, and their docs are tier/denylist-checked here
  // too; per-statement column lists, since the later statements add
  // subject/partition columns).
  const docs = [];
  for (const m of sql.matchAll(/INSERT OR IGNORE INTO metrics \(([^)]*)\) VALUES([\s\S]*?);\n/g)) {
    const cols = m[1].split(',').map((s) => s.trim());
    const docIdx = cols.indexOf('doc');
    if (docIdx < 0) continue;
    for (const tuple of splitTuples(m[2])) {
      const f = splitFields(tuple);
      docs.push({ name: unquote(f[0] ?? ''), doc: unquote(f[docIdx] ?? '') });
    }
  }
  if (docs.length === 0) return { rows: 0, docs: [] };
  return { rows: docs.length, docs };
}

// ---------------------------------------------------------------------------
// The scans (run once — one shared extractor over every medium).
// ---------------------------------------------------------------------------
const svelteFiles = walk(FE, (n) => n.endsWith('.svelte')).sort();
const jsFiles = walk(FE, (n) => n.endsWith('.js') && !isTestFile(n)).sort();
const goFiles = walk(SRC, (n) => n.endsWith('.go') && !n.endsWith('_test.go'), new Set(['frontend', 'node_modules', 'bin'])).sort();

const svelteLits = new Map(); // rel file → [{attr,text}]
for (const f of svelteFiles) svelteLits.set(rel(f), collectSvelte(f));

// chains — the one member-chain reader: collects `S.<a>.<b>…` paths from any
// AST node/value (string paths without the leading `S`). Shared by Check D's
// `title=` derivation and Check E's `placeholder=` resolution — refactor out of
// titleHintKeyScan 2026-11-15 (verb-hints) so neither check owns a copy.
const chains = (n, out = [], seen = new Set()) => {
  if (!n || typeof n !== 'object' || seen.has(n)) return out;
  if (Array.isArray(n)) {
    for (const c of n) chains(c, out, seen);
    return out;
  }
  if (typeof n.type === 'string') seen.add(n);
  if (n.type === 'MemberExpression' || n.type === 'Identifier') {
    const parts = [];
    let cur = n;
    for (;;) {
      if (!cur || cur.type !== 'MemberExpression') {
        if (cur && cur.type === 'Identifier') parts.unshift(cur.name);
        break;
      }
      if (!cur.property || cur.property.type !== 'Identifier' || cur.computed) break;
      parts.unshift(cur.property.name);
      cur = cur.object;
    }
    if (parts[0] === 'S' && parts.length > 1) out.push(parts.slice(1).join('.'));
  }
  for (const k of Object.keys(n)) {
    if (k === 'type' || k === 'parent' || k === 'start' || k === 'end' || k === 'loc' || k === 'name') continue;
    if (n[k] && typeof n[k] === 'object') chains(n[k], out, seen);
  }
  return out;
};

// Check D inputs — which catalog keys are referenced from a `title=` attribute
// anywhere in the markup (a tooltip is a hint, owner 2026-11-15). Title
// position only — every other reference position stays tier 1 by default
// (unknown ⇒ tier 1, the default-tight rule).
function titleHintKeyScan() {
  const keys = new Set();
  for (const f of svelteFiles) {
    const ast = parse(readFileSync(f, 'utf8'));
    const seen = new Set();
    const visit = (n) => {
      if (!n || typeof n !== 'object' || seen.has(n)) return;
      if (Array.isArray(n)) {
        for (const c of n) visit(c);
        return;
      }
      if (typeof n.type === 'string') seen.add(n);
      if (n.type === 'Script' || n.type === 'Style') return; // markup only
      if (n.type === 'Attribute' && typeof n.name === 'string' && n.name === 'title') {
        for (const c of chains(n.value)) keys.add(c);
        return; // a title value is fully handled here
      }
      for (const k of Object.keys(n)) {
        if (k === 'type' || k === 'parent' || k === 'start' || k === 'end' || k === 'loc' || k === 'name') continue;
        if (n[k] && typeof n[k] === 'object') visit(n[k]);
      }
    };
    visit(ast);
  }
  return keys;
}
const titleHintKeys = titleHintKeyScan();

// candidates: pre-suppression denylist hits, keyed `file\0text`
const candidates = new Set();
const add = (file, text) => candidates.add(`${file}\u0000${text}`);
for (const [file, lits] of svelteLits) {
  if (isPower(file)) continue;
  for (const l of lits) if (denyHits(l.text).length) add(file, l.text);
}
for (const f of jsFiles) {
  const file = rel(f);
  if (isContent(file)) continue; // class 3 — content report below
  if (isPower(file)) continue; // POWER_SURFACES: a generated-code or developer-cli file
  for (const text of jsLiterals(f)) if (denyHits(text).length) add(file, text);
}
for (const f of goFiles) {
  const file = rel(f);
  if (isPower(file)) continue;
  const { scanned, errors, labels } = goScan(f);
  // Both Go rules run over the same set — every literal that is not at a
  // never-rendered position (neverRenderedRanges above): the denylist over
  // it, and the package-prefix rule over it (store-B's ratchet: a layering
  // prefix anywhere in non-test Go is error copy that reaches errText
  // verbatim, so the position + service-file gate is gone).
  for (const text of scanned) {
    if (DENYLIST.some((d) => d.re.test(text))) add(file, text);
    if (PREFIX_RE.test(text)) add(file, text);
  }
  // Table-in-prose stays exactly where it was: error-construction positions.
  for (const text of errors) {
    const tableHit = TABLE_TERMS.some((t) => new RegExp(`\\b${t}\\b`).test(text)) && !EXPRESSION_CONTEXT.test(text);
    if (tableHit) add(file, text);
  }
  // Two helper-label shapes, candidates under the SAME pipeline (prefix +
  // denylist → ledger/exempt → violations), 2026-11-15, store-A. Why they
  // need their own shapes: neither literal sits at a fmt.Errorf/errors.New
  // call site, so the position scan above never sees them — yet both reach
  // errText verbatim. (a) `const op = "…"` is rendered by
  // `fmt.Errorf("%s: %w", op, err)` (store's replaceMatchRows and friends),
  // so it appears as `<op>: <err>` in the Settings analysis-failure
  // tooltip; (b) the `affectedOrNotFound(res, "…")` label is rendered by
  // that helper's own `fmt.Errorf("%s: %w", op, err)`. Both are operation
  // labels a player reads on failure, so they carry the prefix rule.
  // store-B's all-literals scan above now subsumes them — the explicit
  // shapes stay as the named pin for exactly these two (no other helper is
  // scanned), so narrowing the general scan cannot silently unpin them.
  for (const text of labels) {
    if (PREFIX_RE.test(text) || DENYLIST.some((d) => d.re.test(text))) add(file, text);
  }
}

const pendingKeys = new Set(
  Object.entries(PENDING_DENYLIST).flatMap(([file, texts]) => texts.map((t) => `${file}\u0000${t}`)),
);
// Exemptions are consulted by Check A alongside the ledger: an exempt key is
// never a violation (its hit is deliberate, in a context the user never
// reads) and, like a ledger entry, must stay live — an exemption whose
// literal stopped matching is dead weight and fails Check A-ledger below.
const exemptKeys = new Set(
  [...Object.entries(DENYLIST_EXEMPT), ...Object.entries(PREFIX_EXEMPT)]
    .flatMap(([file, items]) => items.map((i) => `${file}\u0000${i.text}`)),
);
const violations = [...candidates]
  .filter((k) => !pendingKeys.has(k) && !exemptKeys.has(k))
  .map((k) => k.split('\u0000'));
const staleLedger = [...pendingKeys].filter((k) => !candidates.has(k)).map((k) => k.split('\u0000'));
const staleExempt = [...exemptKeys].filter((k) => !candidates.has(k)).map((k) => k.split('\u0000'));

// Check B inputs: which svelte files still carry class-1 literals
const inlineFiles = [...svelteLits].filter(([, lits]) => lits.length > 0).map(([file]) => file);
// A built-in takes the catalog as S from spectra/helpers (which re-exports it), or imports it directly.
const importsCatalog = (file) => {
  const text = readFileSync(path.join(SRC, file), 'utf8');
  return /strings\/index\.js/.test(text) || /import\s*\{[^}]*\bS\b[^}]*\}\s*from\s*'(?:[^']*builtinhelpers\.js|spectra\/helpers)'/.test(text);
};

// content inputs (class 3 — swept, reported, never failing)
const seed = seedDocs();
const contentHits = [];
for (const { name, doc } of seed.docs) {
  const h = denyHits(contentProse(doc), { expression: false });
  if (h.length) contentHits.push(`internal/store/schema.sql :: ${name} :: ${h.join('; ')}`);
}
for (const t of ['match.md', 'match.html', 'player.md', 'round.md']) {
  const p = path.join(SRC, 'internal/report/templates', t);
  if (!existsSync(p)) continue;
  const prose = readFileSync(p, 'utf8').replace(/\{\{[^}]*\}\}/g, '');
  const h = denyHits(prose, { expression: false });
  if (h.length) contentHits.push(`internal/report/templates/${t} :: ${h.join('; ')}`);
}
for (const text of jsLiterals(path.join(FE, 'lib/definitions.js'))) {
  const h = denyHits(text, { expression: false });
  if (h.length) contentHits.push(`frontend/src/lib/definitions.js :: ${h.slice(0, 4).join('; ')}`);
}

// ---------------------------------------------------------------------------
// The checks
// ---------------------------------------------------------------------------

test('Check A — denylist over every app-rendered literal (svelte markup, JS, Go, + content enumerated)', () => {
  // Sanity: the walk must see the tree (webstorage.test.js:95 pattern — a
  // broken walk would pass vacuously).
  assert.ok(svelteFiles.length > 30, `walked only ${svelteFiles.length} svelte files — the scan is broken`);
  assert.ok(jsFiles.length > 40, `walked only ${jsFiles.length} js files — the scan is broken`);
  assert.ok(goFiles.length > 80, `walked only ${goFiles.length} go files — the scan is broken`);
  assert.ok(candidates.size > 0, 'candidate extraction found nothing — the scan is broken');
  assert.deepEqual(
    violations,
    [],
    'implementation language in user-facing text (criterion: AGENTS.md — user-facing text speaks the user\'s domain). ' +
      'User copy goes in lib/strings/<area>.js; existing hits are sweep scope and belong in PENDING_DENYLIST only if they predate this test:\n' +
      violations.map(([f, t]) => `  ${f} :: ${JSON.stringify(t.slice(0, 160))}`).join('\n'),
  );
});

test('Check A ledger — every PENDING_DENYLIST/DENYLIST_EXEMPT/PREFIX_EXEMPT entry is a live hit and justified (drop reworded entries)', () => {
  assert.deepEqual(
    staleLedger,
    [],
    'stale PENDING_DENYLIST entries — these literals no longer hit the denylist; remove them from the ledger:\n' +
      staleLedger.map(([f, t]) => `  ${f} :: ${JSON.stringify(t)}`).join('\n'),
  );
  assert.deepEqual(
    staleExempt,
    [],
    'stale DENYLIST_EXEMPT/PREFIX_EXEMPT entries — these literals no longer hit; remove them from the exemptions:\n' +
      staleExempt.map(([f, t]) => `  ${f} :: ${JSON.stringify(t)}`).join('\n'),
  );
  // Both exemption sets carry a mandatory `why` — an exemption nobody
  // justified is how a rule quietly rots.
  const noWhy = [...Object.entries(DENYLIST_EXEMPT), ...Object.entries(PREFIX_EXEMPT)]
    .flatMap(([file, items]) => items.filter((i) => !i.why || !i.why.trim()).map((i) => `${file} :: ${JSON.stringify(i.text)}`));
  assert.deepEqual(noWhy, [], `exemptions missing their mandatory why: ${noWhy.join(', ')}`);
});

test('Check A (content) — seed docs / templates / glossary prose are scanned for the sweep (non-blocking)', () => {
  // Class 3 never fails this test (content prose is reported, not
  // blocked); this enumerates the content scope and pins that extraction
  // keeps working.
  assert.ok(seed.rows >= 16, `extracted only ${seed.rows} seed-doc rows — the schema.sql extractor is broken`);
  console.log(`content hits (class-3 scope, ${contentHits.length}):\n  ${contentHits.join('\n  ')}`);
});

// Check B — the ratchet, UNCONDITIONAL since 2026-11-15 (Stage 3 closing):
// the class-1 inline ledger (PENDING_INLINE, seeded 2026-11-14) drained to
// empty with S3-C2, so its bypass is gone. Every non-power-surfaced Svelte
// file that still carries class-1 literals must import the catalog; power
// surfaces (class 4) stay exempt.
test('Check B — every inline-bearing Svelte file imports the catalog (unconditional)', () => {
  const violationsB = inlineFiles.filter((file) => !isPower(file) && !importsCatalog(file));
  console.log(`check B scope: ${inlineFiles.length} inline-bearing svelte file(s)`);
  assert.deepEqual(
    violationsB,
    [],
    'these files carry free chrome copy outside the catalog — move the copy into ' +
      'lib/strings/<area>.js and import it from strings/index.js:\n  ' +
      violationsB.join('\n  '),
  );
});

test('Check C — catalog hygiene: plain-string values, denylist-clean, barrel intact', async () => {
  const S = await import('./strings/index.js');
  const entries = Object.entries(S);
  const areas = entries.filter(([, v]) => v !== null && typeof v === 'object');
  const helpers = entries.filter(([, v]) => typeof v === 'function');
  // The barrel shape (AGENTS.md canonical table, "User-facing chrome copy"):
  // every area exported, fill() the one helper.
  assert.ok(areas.length >= 10, `only ${areas.length} area exports in strings/index.js — the barrel is incomplete`);
  assert.strictEqual(typeof S.fill, 'function', 'fill() must be exported from strings/index.js');
  assert.strictEqual(S.fill('a {x} b', { x: 1 }), 'a 1 b', 'fill() must substitute {arg} placeholders');
  assert.strictEqual(S.fill('keep {x}', {}), 'keep {x}', 'fill() must leave unknown placeholders intact');

  const leaves = [];
  const walkArea = (name, v, trail) => {
    if (typeof v === 'string') {
      leaves.push([trail, v]);
      return;
    }
    assert.ok(v !== null && typeof v === 'object', `catalog entry ${trail} must be a plain string (no functions, no concatenation — the audit test reads values as data)`);
    for (const [k, child] of Object.entries(v)) walkArea(name, child, `${trail}.${k}`);
  };
  for (const [name, area] of areas) walkArea(name, area, name);

  for (const [trail, value] of leaves) {
    assert.deepEqual(
      denyHits(value),
      [],
      `catalog value ${trail} violates the denylist: ${JSON.stringify(value)}`,
    );
  }

  // Duplicates are a warning for now — collapsing them is a later cleanup,
  // never a gate (the values themselves are already denylist-pinned above).
  const byValue = new Map();
  for (const [trail, value] of leaves) {
    if (!byValue.has(value)) byValue.set(value, []);
    byValue.get(value).push(trail);
  }
  for (const [value, trails] of byValue) {
    if (trails.length > 1) console.warn(`duplicate catalog value ${JSON.stringify(value)}: ${trails.join(', ')}`);
  }
});

// ---------------------------------------------------------------------------
// TestServiceErrorsAreUserFacing — added 2026-11-15, Stage 3 closing
// (HANDOFF's optional Stage-4 pin, adopted). A ZERO-BYPASS assertion for the
// service error layer: literals constructed at fmt.Errorf/errors.New
// positions in the service files must (a) carry no PREFIX_RE package prefix
// and (b) pass the DENYLIST — asserted directly against those files' scan
// results, WITHOUT consulting PENDING_DENYLIST or DENYLIST_EXEMPT. That is
// the point: Check A would forgive a service-error hit a ledger entry or an
// exemption could hide, but a service error surfaces through errText
// verbatim, so it may never be ledgered into visibility.
// ---------------------------------------------------------------------------
test('TestServiceErrorsAreUserFacing — service error literals: no package prefix, denylist-clean', () => {
  const svcFiles = goFiles.map(rel).filter((f) => SVC_FILE.test(f));
  // Sanity: the walk must see the service layer (a broken walk would pass
  // vacuously — webstorage.test.js:95 pattern).
  assert.ok(svcFiles.length >= 5, `walked only ${svcFiles.length} service files — the scan is broken`);
  const scans = svcFiles.map((file) => ({ file, errors: goScan(path.join(SRC, file)).errors }));
  const errTotal = scans.reduce((n, s) => n + s.errors.length, 0);
  assert.ok(errTotal > 0, 'the service scan extracted no error literals — goScan is broken');
  console.log(`service pin scope: ${svcFiles.length} files, ${errTotal} error literals`);
  const bad = [];
  for (const { file, errors } of scans) {
    for (const text of errors) {
      if (PREFIX_RE.test(text)) bad.push(`${file} :: package prefix :: ${JSON.stringify(text)}`);
      const hits = DENYLIST.filter((d) => d.re.test(text)).map((d) => d.term);
      if (hits.length) bad.push(`${file} :: denylist (${hits.join(', ')}) :: ${JSON.stringify(text)}`);
    }
  }
  assert.deepEqual(
    bad,
    [],
    'service errors are user-facing copy (they reach errText verbatim): no package prefix, no implementation ' +
      'language — reword at the construction site (AGENTS.md criterion bullet), never ledgered here:\n  ' +
      bad.join('\n  '),
  );
});

// ---------------------------------------------------------------------------
// Check D — length tiers (added 2026-11-15, the owner's three answers). The
// character-budget pin over every user-read medium: catalog values, inline
// class-1 literals, seed `doc` values, definitions.js strings and Go error
// format strings (the two helper-label shapes included — they reach errText
// like errors do). Classification is default-tight — see the dated block
// beside HINT_KEYS above; the media-level exemptions (guide prose, report
// templates, class-4 power surfaces, tests) hold by construction: none of
// those media are walked into the scope below (power surfaces are filtered
// per file, the rest are different files entirely).
// ---------------------------------------------------------------------------
test('Check D — length tiers: common copy ≤70, hints ≤200 (owner, 2026-11-15)', async () => {
  const S = await import('./strings/index.js');
  const leaves = [];
  const walkArea = (v, trail) => {
    if (typeof v === 'string') {
      leaves.push([trail, v]);
      return;
    }
    assert.ok(v !== null && typeof v === 'object', `catalog entry ${trail} must be a plain string`);
    for (const [k, child] of Object.entries(v)) walkArea(child, `${trail}.${k}`);
  };
  for (const [name, area] of Object.entries(S)) {
    if (area !== null && typeof area === 'object') walkArea(area, name);
  }
  const leafPaths = new Set(leaves.map(([t]) => t));

  // definitions.js as exported — the derived *_DEF constants measure with
  // their "Term — " prefix (that is exactly what the user hovers), glossary
  // bodies and chip titles as-is.
  const D = await import('./definitions.js');
  const defs = [];
  const collectDefs = (v) => {
    if (typeof v === 'string') {
      defs.push(v);
      return;
    }
    if (Array.isArray(v)) {
      for (const x of v) collectDefs(x);
      return;
    }
    if (v !== null && typeof v === 'object') for (const x of Object.values(v)) collectDefs(x);
  };
  for (const v of Object.values(D)) if (typeof v !== 'function') collectDefs(v);

  const inline = [];
  for (const [file, lits] of svelteLits) {
    if (isPower(file)) continue;
    for (const l of lits) inline.push({ file, ...l });
  }

  const goErrs = [];
  for (const f of goFiles) {
    const file = rel(f);
    if (isPower(file)) continue;
    const { errors, labels } = goScan(f);
    for (const text of errors) goErrs.push({ file, text });
    for (const text of labels) goErrs.push({ file, text });
  }

  // Anti-vacuity — every medium must have been seen (webstorage.test.js:95
  // pattern: a broken walk would pass vacuously).
  assert.ok(leaves.length > 800, `extracted only ${leaves.length} catalog leaves — the scan is broken`);
  assert.ok(titleHintKeys.size > 100, `title derivation found only ${titleHintKeys.size} keys — the scan is broken`);
  assert.ok(inline.length > 100, `extracted only ${inline.length} inline literals — the scan is broken`);
  assert.ok(seed.docs.length >= 50, `extracted only ${seed.docs.length} seed docs — the schema.sql extractor is broken`);
  // 15, not 20: six unread definitions were removed from definitions.js; 17 remain.
  assert.ok(defs.length >= 15, `extracted only ${defs.length} definitions.js strings — the scan is broken`);
  assert.ok(goErrs.length > 400, `extracted only ${goErrs.length} Go error literals — the scan is broken`);

  // Declaration liveness — `why` mandatory, nothing stale (the ledger
  // contract the denylist exemptions already run).
  const stale = [];
  for (const [key, why] of Object.entries(HINT_KEYS)) {
    if (!why || !why.trim()) stale.push(`HINT_KEYS ${key} is missing its mandatory why`);
    if (!leafPaths.has(key)) stale.push(`HINT_KEYS ${key} is not a catalog key — drop the stale declaration`);
  }
  for (const e of HINT_INLINE) {
    if (!e.why || !e.why.trim()) stale.push(`HINT_INLINE ${JSON.stringify(e.prefix)} is missing its mandatory why`);
    const lits = svelteLits.get(e.file) ?? [];
    if (!lits.some((l) => l.text.trimStart().startsWith(e.prefix))) {
      stale.push(`HINT_INLINE ${e.file} :: ${JSON.stringify(e.prefix)} matches no inline literal — drop the stale declaration`);
    }
  }
  assert.deepEqual(stale, [], `stale or undescribed length-tier declarations:\n  ${stale.join('\n  ')}`);

  const bad = [];
  // Medium 1 — catalog values: tier 2 only via title= derivation or HINT_KEYS.
  for (const [trail, value] of leaves) {
    const max = titleHintKeys.has(trail) || Object.hasOwn(HINT_KEYS, trail) ? TIER2_MAX : TIER1_MAX;
    if (value.length > max) bad.push(`catalog :: ${trail} (${value.length} > ${max}) :: ${JSON.stringify(value)}`);
  }
  // Medium 2 — inline class-1 literals: title position or HINT_INLINE, else tier 1.
  for (const l of inline) {
    const atTitle = l.attr === 'title' || l.attr === '(expr title)';
    const declared = HINT_INLINE.some((e) => e.file === l.file && l.text.trimStart().startsWith(e.prefix));
    const max = atTitle || declared ? TIER2_MAX : TIER1_MAX;
    if (l.text.length > max) bad.push(`inline :: ${l.file} [${l.attr}] (${l.text.length} > ${max}) :: ${JSON.stringify(l.text)}`);
  }
  // Medium 3 — seed docs: tier 2 wholesale (measured whole, Formula included).
  for (const { name, doc } of seed.docs) {
    if (doc.length > TIER2_MAX) bad.push(`seed doc :: ${name} (${doc.length} > ${TIER2_MAX}) :: ${JSON.stringify(doc)}`);
  }
  // Medium 4 — definitions.js: tier 2 wholesale (glossary paragraphs, owner ruling 2).
  for (const text of defs) {
    if (text.length > TIER2_MAX) bad.push(`definitions.js (${text.length} > ${TIER2_MAX}) :: ${JSON.stringify(text)}`);
  }
  // Medium 5 — Go errors: tier 2 wholesale (error details, owner ruling 3).
  for (const { file, text } of goErrs) {
    if (text.length > TIER2_MAX) bad.push(`go error :: ${file} (${text.length} > ${TIER2_MAX}) :: ${JSON.stringify(text)}`);
  }

  console.log(
    `check D scope: ${leaves.length} catalog leaves (${leaves.filter(([t]) => titleHintKeys.has(t) || Object.hasOwn(HINT_KEYS, t)).length} tier-2), ` +
      `${inline.length} inline literals, ${seed.docs.length} seed docs, ${defs.length} definition strings, ` +
      `${goErrs.length} go error literals — ${bad.length} over budget`,
  );
  assert.deepEqual(
    bad,
    [],
    'user-facing text over its length tier (AGENTS.md length-tiers bullet; owner, 2026-11-15): tier 1 ≤70, ' +
      'tier 2 ≤200 — shorten without lying (detail that does not fit belongs in the user guide), or declare a ' +
      'genuine hint in HINT_KEYS/HINT_INLINE:\n  ' + bad.join('\n  '),
  );
});

// ---------------------------------------------------------------------------
// Check E — input hints are verb-like (owner, 2026-11-15). Extraction and
// classification; the rule statement and its declarations live in the dated
// block beside TIER2_MAX above.
//
// Extraction is its own `placeholder` attribute scan — deliberately NOT
// collectSvelte: that extractor skips <script> for markup-copy reasons and
// drops short hints behind isCopy (a `[A-Za-z]{3}` test would swallow 'min'
// and 'max'), while Check E must see EVERY placeholder attribute, inline and
// endpoint markers included. It DOES share the `chains()` member-chain reader
// with Check D's title= derivation (refactored out of titleHintKeyScan for
// exactly this — one chain reader, never two).
//
// Resolution ladder, per attribute value:
//   Text/Literal only        → inline text        (source 'inline')
//   single `{S.a.b}` chain   → the strings barrel (source 'catalog')
//   single `{NAME}`          → same-file `const NAME = '…'`, comments
//                              stripped           (source 'script')
//   anything else            → no text            (source 'unresolved');
//                              must be declared in HINT_PASSTHROUGH
// plus the HINT_SOURCES consts injected per file (source 'source').
// ---------------------------------------------------------------------------
const catalogValue = (root, dotted) =>
  dotted.split('.').reduce((o, k) => (o == null ? o : o[k]), root);

const exprId = (e) => {
  if (!e) return '?';
  if (e.type === 'Identifier') return e.name;
  if (e.type === 'CallExpression' && e.callee && e.callee.type === 'Identifier') return e.callee.name;
  return e.type;
};

function placeholderHintSites(S) {
  const sites = [];
  for (const f of svelteFiles) {
    const file = rel(f);
    const src = readFileSync(f, 'utf8');
    const ast = parse(src);
    // Same-file string consts, comments stripped — a commented-out copy can
    // never satisfy a lookup (webstorage stripComments contract).
    const consts = new Map();
    for (const m of stripComments(src).matchAll(/\bconst\s+([A-Za-z_$][\w$]*)\s*=\s*'((?:[^'\\]|\\.)*)'/g)) {
      consts.set(m[1], m[2]);
    }
    const seen = new Set();
    const visit = (n) => {
      if (!n || typeof n !== 'object' || seen.has(n)) return;
      if (Array.isArray(n)) {
        for (const c of n) visit(c);
        return;
      }
      if (typeof n.type === 'string') seen.add(n);
      if (n.type === 'Script' || n.type === 'Style') return; // sites are markup attributes
      if (n.type === 'Attribute' && n.name === 'placeholder') {
        const vals = Array.isArray(n.value) ? n.value : [];
        const inline = vals
          .filter(
            (v) =>
              (v.type === 'Text' && typeof v.data === 'string') ||
              (v.type === 'Literal' && typeof v.value === 'string'),
          )
          .map((v) => (v.type === 'Text' ? v.data : v.value))
          .join('');
        // `{…}` value nodes: MustacheTag in Svelte 5's AST (Expression in
        // older shapes) — both carry `.expression`.
        const exprs = vals.filter((v) => v && v.expression);
        if (exprs.length === 0 && vals.length > 0) {
          sites.push({ file, id: `inline:${inline}`, text: inline, source: 'inline' });
        } else if (exprs.length === 1 && vals.length === 1) {
          const e = exprs[0].expression;
          // chains() yields every prefix too (`S.a.b` → 'a.b' and 'a'), so the
          // resolution target is the LONGEST chain in the value.
          const keys = chains(e);
          const key = keys.length
            ? keys.reduce((a, b) => (b.split('.').length > a.split('.').length ? b : a))
            : null;
          const text = key ? catalogValue(S, key) : undefined;
          if (typeof text === 'string') {
            sites.push({ file, id: key, text, source: 'catalog' });
          } else if (e.type === 'Identifier' && consts.has(e.name)) {
            sites.push({ file, id: `const:${e.name}`, text: consts.get(e.name), source: 'script' });
          } else {
            sites.push({ file, id: `expr:${exprId(e)}`, text: null, source: 'unresolved' });
          }
        } else {
          sites.push({ file, id: `attr:${inline}`, text: null, source: 'unresolved' });
        }
        return;
      }
      for (const k of Object.keys(n)) {
        if (k === 'type' || k === 'parent' || k === 'start' || k === 'end' || k === 'loc' || k === 'name') continue;
        if (n[k] && typeof n[k] === 'object') visit(n[k]);
      }
    };
    visit(ast);
    for (const [declFile, decl] of Object.entries(HINT_SOURCES)) {
      if (declFile !== file) continue;
      if (decl.catalog) {
        sites.push({ file, id: decl.catalog, text: catalogValue(S, decl.catalog), source: 'source' });
        continue;
      }
      sites.push({
        file,
        id: `const:${decl.name}`,
        text: consts.has(decl.name) ? consts.get(decl.name) : null,
        source: 'source',
      });
    }
  }
  return sites;
}

test('Check E — input hints are verb-like: every placeholder’s first word is a declared verb (owner, 2026-11-15)', async () => {
  const S = await import('./strings/index.js');
  const sites = placeholderHintSites(S);
  // `sites` is 24 placeholder attributes + the injected HINT_SOURCES consts.
  const placeholderSites = sites.filter((s) => s.source !== 'source');
  const bySource = (src) => sites.filter((s) => s.source === src);
  const catalog = bySource('catalog');
  const inline = bySource('inline');
  const script = bySource('script');
  const sources = bySource('source');
  const resolved = sites.filter((s) => s.text);
  const distinctTexts = new Set(resolved.map((s) => s.text));
  // The rule's own scope: every resolved, non-power PLACEHOLDER site — power
  // surfaces are filtered by construction (class 4), and an unresolvable site
  // has no text to classify (it must be declared in HINT_PASSTHROUGH below).
  const classified = placeholderSites.filter((s) => s.text && !isPower(s.file));
  const declaredRefs = new Set(sites.map((s) => `${s.file}#${s.id}`));

  // Verb-style hints: a resolved inline or catalog-resolved hint whose first
  // word is a declared verb. Counted over BOTH media, so moving a hint into the
  // catalog (SqlConsole's, 2026-12-03) never drops the scan's proof below the
  // floor. The floor is 4 and stays 4.
  const verbStyle = (s) => !!s.text && Object.hasOwn(VERB_ALLOWLIST, s.text.trim().split(/\s+/)[0]);
  const verbHints = sites.filter((s) => (s.source === 'inline' || s.source === 'catalog') && verbStyle(s));
  // Anti-vacuity floors — real numbers from the 2026-11-15 inventory (24
  // placeholder sites across 12 files; 17 resolve through the barrel, 5 are
  // inline, 1 is a same-file const, 1 cannot resolve, and 1 HINT_SOURCES
  // const renders a hint with no placeholder attribute of its own). A broken
  // walk or a silently-skipped medium drops under these instead of passing
  // green.
  assert.ok(placeholderSites.length >= 20, `extracted only ${placeholderSites.length} placeholder sites — the scan is broken`);
  assert.ok(distinctTexts.size >= 20, `only ${distinctTexts.size} distinct hint texts — the scan is broken`);
  assert.ok(catalog.length >= 15, `only ${catalog.length} barrel-resolved hints — the scan is broken`);
  assert.ok(verbHints.length >= 4, `only ${verbHints.length} verb-style hints (inline + catalog-resolved) — the scan is broken`);
  assert.ok(script.length >= 1, `only ${script.length} script-const hints — the scan is broken`);
  assert.ok(
    sources.length >= 1 && Object.keys(HINT_SOURCES).length >= 1,
    `only ${sources.length} HINT_SOURCES consts — the owner's canonical hint is unchecked`,
  );
  assert.ok(
    classified.length >= 15,
    `only ${classified.length} classified hints (resolved + non-power) — the rule's scope collapsed`,
  );
  assert.ok(
    Object.keys(VERB_ALLOWLIST).length >= 6,
    `only ${Object.keys(VERB_ALLOWLIST).length} verbs in VERB_ALLOWLIST — a fail-closed rule needs a real vocabulary`,
  );

  // Declaration hygiene: every verb and every exemption is justified, and no
  // exemption is stale (the PENDING_DENYLIST liveness contract: an entry whose
  // site disappeared must be deleted, never left to rot).
  const stale = [];
  const requireWhy = (what, why) => {
    if (!why || !why.trim()) stale.push(`${what} is missing its mandatory why`);
  };
  for (const [key, why] of Object.entries(VERB_ALLOWLIST)) requireWhy(`VERB_ALLOWLIST ${key}`, why);
  for (const [key, e] of Object.entries(HINT_NONVERB)) {
    requireWhy(`HINT_NONVERB ${key}`, e.why);
    if (!sites.some((s) => s.source === 'catalog' && s.id === key)) {
      stale.push(`HINT_NONVERB ${key} matches no live placeholder — drop the stale exemption`);
    }
  }
  for (const [ref, e] of Object.entries(HINT_EXEMPT)) {
    requireWhy(`HINT_EXEMPT ${ref}`, e.why);
    if (!declaredRefs.has(ref)) stale.push(`HINT_EXEMPT ${ref} matches no live site — drop the stale exemption`);
  }
  for (const [ref, e] of Object.entries(HINT_PASSTHROUGH)) {
    requireWhy(`HINT_PASSTHROUGH ${ref}`, e.why);
    if (!declaredRefs.has(ref)) stale.push(`HINT_PASSTHROUGH ${ref} matches no live site — drop the stale exemption`);
  }
  for (const [file, decl] of Object.entries(HINT_SOURCES)) {
    const ref = decl.catalog ?? decl.name;
    requireWhy(`HINT_SOURCES ${file}#${ref}`, decl.why);
    if (!declaredRefs.has(`${file}#${decl.catalog ? decl.catalog : `const:${decl.name}`}`)) {
      stale.push(`HINT_SOURCES ${file}#${ref} matches no live site — drop the stale declaration`);
    }
  }
  assert.deepEqual(stale, [], `stale or undescribed input-hint declarations:\n  ${stale.join('\n  ')}`);

  // The rule — fail-closed: a first word that is not declared is a violation.
  const bad = [];
  const exempted = [];
  for (const s of sites) {
    const ref = `${s.file}#${s.id}`;
    if (isPower(s.file)) continue; // POWER_SURFACES / POWER_PREFIXES file — not scanned here
    if (Object.hasOwn(HINT_PASSTHROUGH, ref)) continue;
    if (Object.hasOwn(HINT_EXEMPT, ref)) {
      exempted.push(ref);
      continue;
    }
    if (Object.hasOwn(HINT_NONVERB, s.id)) {
      exempted.push(ref);
      continue;
    }
    if (!s.text) {
      bad.push(`${ref} :: unresolvable placeholder text — resolve it, or declare it in HINT_PASSTHROUGH with its why`);
      continue;
    }
    const first = s.text.trim().split(/\s+/)[0];
    if (!Object.hasOwn(VERB_ALLOWLIST, first)) {
      bad.push(
        `${ref} :: ${JSON.stringify(s.text)} starts with ${JSON.stringify(first)} — not in VERB_ALLOWLIST ` +
          '(reword the hint, or declare the verb/exempt class with its why)',
      );
    }
  }

  console.log(
    `check E scope: ${placeholderSites.length} placeholder sites + ${sources.length} HINT_SOURCES ` +
      `(${catalog.length} catalog, ${inline.length} inline, ${script.length} script-const, ` +
      `${placeholderSites.filter((s) => !s.text).length} unresolved), ` +
      `${distinctTexts.size} distinct texts, ${classified.length} classified, ${exempted.length} exempt, ` +
      `${bad.length} not verb-like`,
  );
  assert.deepEqual(
    bad,
    [],
    'input hints must be verb-like (AGENTS.md input-hints bullet; owner, 2026-11-15): the first word of every ' +
      'placeholder is an imperative — "Search players…", never "e.g. de_mirage". Reword it in ' +
      'lib/strings/<area>.js (or inline), or declare the verb / exempt class in VERB_ALLOWLIST / ' +
      'HINT_NONVERB / HINT_EXEMPT / HINT_PASSTHROUGH with its why:\n  ' + bad.join('\n  '),
  );
});

// ---------------------------------------------------------------------------
// Check F — builtin panel copy: a builtin panel's
// user-facing text is read through the catalog (S.<module>.<key>), never an
// English literal in the panel source. Scope: every compiled builtin Svelte
// file under lib/builtins/ (generated/ excluded) and the four JS modules that
// hold the Match, Economy, Utility and shared builtin code (their Svelte
// sources are template literals). Three media, one copy test:
//   - Svelte markup: text nodes, attribute values, markup expressions;
//   - Svelte script blocks and the Svelte sources held in JS template
//     literals (each `${…}` interpolation is blanked, then the source is
//     parsed as Svelte, a bare script fragment wrapped in <script>);
//   - plain string literals in the JS modules themselves.
// Copy shape (builtinCopy): the literal has a letter, is not read-only SQL,
// and is not a lowercase code token (a CSS class, an id, a route, a data key,
// a metric or format name). A hit is a violation unless BUILTIN_NONCOPY names
// it with its why; a stale BUILTIN_NONCOPY entry fails too (liveness).
// Known gap: a lowercase one-word copy (a unit or a verb such as "killed")
// reads as a code token, so this shape cannot see it; such words are routed
// through the catalog by review when a panel is written.
// Check F(b) pins the reference side: every S.<area>.<key> a builtin panel
// names resolves to a catalog string.
// ---------------------------------------------------------------------------
const BUILTIN_JS_MODULES = [
  'frontend/src/lib/builtins/match/panelhelpers.js',
  'frontend/src/lib/helperdefs.js',
];
const isBuiltinSvelte = (file) => file.startsWith('frontend/src/lib/builtins/') && !file.includes('/generated/');

// BUILTIN_NONCOPY — panel literals the copy shape reads as copy but that are
// not user-facing text. Keyed file → exact literal, each entry with its `kind`
// and mandatory `why`, liveness pinned in Check F. Empty until a real non-copy
// hit needs one.
const BUILTIN_NONCOPY = {
  'frontend/src/lib/helperdefs.js': [
  ],
  'frontend/src/lib/builtins/match/panelhelpers.js': [
    { text: 'Z', kind: 'code-syntax', why: 'the ISO 8601 UTC designator of the stored import time (date parsing), not copy' },
    { text: 'T', kind: 'code-syntax', why: 'the ISO 8601 date-time separator of the stored import time (date parsing), not copy' },
  ],
};

// The copy shape. Not copy: read-only SQL (SQL_LIKE, and any literal under a
// `const SQL_…` declaration — see panelJsHits); a code token with no inner
// space — a lowercase class, id, route, data key, metric or format name
// (CODE_TOKEN); a camelCase identifier (IDENT); a module or component path
// (CODE_PATH); a string with no letter, or only \uXXXX escapes (a dash, a
// sign). Everything else with a letter is copy.
const SQL_LIKE = /^\s*(SELECT|WITH)\b/;
const CODE_TOKEN = /^[a-z0-9_\-/.:&?=%#]+$/;
const IDENT = /^[a-z][A-Za-z0-9_]*$/;
const CODE_PATH = /^[\w.\-@]*\/[\w.\-@/]*$/;
const builtinCopy = (s) => {
  const t = s.replace(/\\u[0-9a-fA-F]{4}/g, '').trim();
  if (!/[A-Za-z]/.test(t) || SQL_LIKE.test(t)) return false;
  if (CODE_TOKEN.test(t) || IDENT.test(t)) return false;
  if (t.length >= 5 && !/\s/.test(t) && CODE_PATH.test(t)) return false;
  return true;
};

// jsTokens — the string literals and template literals of a JS module, with
// comments skipped (a quote inside a comment is not a literal). Template
// bodies are returned raw; `${…}` nesting is tracked so a closing backtick
// inside an interpolation does not end the template.
function jsTokens(src) {
  const out = [];
  let i = 0;
  while (i < src.length) {
    const c = src[i];
    const n = src[i + 1];
    if (c === '/' && n === '/') {
      const e = src.indexOf('\n', i);
      i = e < 0 ? src.length : e;
    } else if (c === '/' && n === '*') {
      const e = src.indexOf('*/', i + 2);
      i = e < 0 ? src.length : e + 2;
    } else if (c === "'" || c === '"') {
      let j = i + 1;
      let v = '';
      while (j < src.length && src[j] !== c && src[j] !== '\n') {
        if (src[j] === '\\') {
          v += src[j + 1];
          j += 2;
        } else v += src[j++];
      }
      out.push({ kind: 'q', value: v, at: i });
      i = j + 1;
    } else if (c === '`') {
      let j = i + 1;
      let depth = 0;
      while (j < src.length) {
        if (src[j] === '\\') {
          j += 2;
          continue;
        }
        if (depth === 0 && src[j] === '`') break;
        if (src[j] === '$' && src[j + 1] === '{') {
          depth++;
          j += 2;
          continue;
        }
        if (depth > 0 && src[j] === '}') depth--;
        j++;
      }
      out.push({ kind: 't', value: src.slice(i + 1, j), at: i });
      i = j + 1;
    } else i++;
  }
  return out;
}

// Attributes that carry wiring or styling, never copy (the SKIP_ATTRS idea,
// for the panel scan).
const NON_COPY_ATTRS = new Set([
  'class', 'style', 'id', 'for', 'name', 'role', 'scope', 'type', 'value', 'kind', 'align', 'fill', 'stroke',
  'wrapClass', 'href', 'src', 'width', 'height', 'viewBox', 'd', 'tabindex', 'target', 'rel', 'transform', 'key',
  'ref', 'min', 'max', 'step', 'datetime', 'bind:this',
]);

// panelSvelteHits — the copy hits of one Svelte source (a file or a template
// literal's Svelte text). Returns [where, text] pairs.
function panelSvelteHits(src) {
  const ast = parse(src, { modern: true }); // the modern AST: `fragment`, `instance`, `module`
  const hits = [];
  const js = (node, where) => {
    if (!node || typeof node !== 'object') return;
    if (Array.isArray(node)) return node.forEach((c) => js(c, where));
    // read-only SQL: any literal under a `const SQL_…` declaration (the rule panelJsHits applies to JS sources).
    if (node.type === 'VariableDeclarator' && /^SQL_/.test(node.id?.name ?? '')) return;
    if (node.type === 'Literal' && typeof node.value === 'string' && builtinCopy(node.value)) hits.push([where, node.value]);
    if (node.type === 'TemplateElement' && builtinCopy(node.value.cooked ?? '')) hits.push([where, node.value.cooked]);
    for (const k of Object.keys(node)) if (!['parent', 'start', 'end', 'loc', 'metadata'].includes(k) && node[k] && typeof node[k] === 'object') js(node[k], where);
  };
  const visit = (n) => {
    if (!n || typeof n !== 'object') return;
    if (Array.isArray(n)) return n.forEach(visit);
    if (n.type === 'Script') return js(n.content, 'script');
    if (n.type === 'Style') return;
    if (n.type === 'Text') {
      if (/[A-Za-z]/.test(n.data)) hits.push(['text', n.data]);
      return;
    }
    if (n.type === 'Attribute') {
      // Event handlers and wiring/styling attributes carry no copy; every
      // other attribute value is read by the copy shape (a `role`, a
      // `scope`, an id are code tokens and pass it).
      if (/^on/.test(n.name) || NON_COPY_ATTRS.has(n.name)) return;
      const vals = Array.isArray(n.value) ? n.value : n.value && typeof n.value === 'object' ? [n.value] : [];
      for (const v of vals) {
        if (v.type === 'Text' && builtinCopy(v.data)) hits.push([`attr ${n.name}`, v.data]);
        if (v.type === 'ExpressionTag') js(v.expression, `expr@${n.name}`);
      }
      return;
    }
    if (n.type === 'ExpressionTag') return js(n.expression, 'expr');
    for (const k of Object.keys(n)) if (!['parent', 'start', 'end', 'loc', 'metadata'].includes(k) && n[k] && typeof n[k] === 'object') visit(n[k]);
  };
  visit(ast.fragment);
  if (ast.instance) js(ast.instance.content, 'script');
  if (ast.module) js(ast.module.content, 'script');
  return hits;
}

// blankInterpolations — each `${…}` of a template body becomes `0`, a token
// that is valid in an expression, a text node, an attribute and a string
// alike; its braces are counted so a nested object or call does not end early.
function blankInterpolations(raw) {
  let out = '';
  let i = 0;
  while (i < raw.length) {
    if (raw[i] === '$' && raw[i + 1] === '{') {
      let depth = 1;
      let j = i + 2;
      while (j < raw.length && depth > 0) {
        if (raw[j] === '{') depth++;
        else if (raw[j] === '}') depth--;
        j++;
      }
      out += '0';
      i = j;
    } else out += raw[i++];
  }
  return out;
}

// templateSvelte — the Svelte text of one JS template literal, or null when
// it is not Svelte (read-only SQL, a plain text). Interpolations are blanked.
function templateSvelte(raw) {
  const text = blankInterpolations(raw);
  if (SQL_LIKE.test(text)) return null;
  if (text.trimStart().startsWith('<')) return text; // a Svelte source (<script>, then markup)
  if (/\b(function|const|let|return|if)\b|[;={]/.test(text)) return `<script>${text}</script>`; // a code fragment
  return null;
}

// builtinPanelSources — every builtin panel's text, with its file name:
// { file, kind: 'svelte' | 'js', text }. JS modules contribute their template
// literals (Svelte or code), and their raw text is read for the S chains.
const builtinPanelFiles = [
  ...svelteFiles.filter((f) => isBuiltinSvelte(rel(f))).map((f) => rel(f)),
  ...BUILTIN_JS_MODULES,
];
const panelCopyHits = [];
const panelParseErrors = [];
const panelChainText = [];
for (const file of builtinPanelFiles) {
  const abs = path.join(SRC, file);
  const raw = readFileSync(abs, 'utf8');
  panelChainText.push(raw);
  if (file.endsWith('.svelte')) {
    for (const [where, text] of panelSvelteHits(raw)) panelCopyHits.push([file, where, text]);
    continue;
  }
  // The declaration a token sits under: the last `const NAME =` before it.
  // A literal under a `const SQL_…` declaration is read-only SQL (the panel's
  // component query), never copy.
  const decls = [...raw.matchAll(/\bconst\s+(\w+)\s*=/g)].map((m) => [m.index, m[1]]);
  const declAt = (at) => {
    let name = '';
    for (const [idx, n] of decls) if (idx < at) name = n;
    return name;
  };
  for (const tok of jsTokens(raw)) {
    if (declAt(tok.at).startsWith('SQL_')) continue;
    if (tok.kind === 'q') {
      if (builtinCopy(tok.value)) panelCopyHits.push([file, 'literal', tok.value]);
      continue;
    }
    const svelte = templateSvelte(tok.value);
    if (svelte == null) continue;
    try {
      for (const [where, text] of panelSvelteHits(svelte)) panelCopyHits.push([file, `template ${where}`, text]);
    } catch (err) {
      panelParseErrors.push(`${file} :: ${err.message.split('\n')[0]} :: ${JSON.stringify(tok.value.slice(0, 80))}`);
    }
  }
}
const panelNonCopy = new Set(
  Object.entries(BUILTIN_NONCOPY).flatMap(([file, items]) => items.map((i) => `${file}\u0000${i.text}`)),
);
const panelHitKeys = new Set(panelCopyHits.map(([file, , text]) => `${file}\u0000${text}`));
const panelViolations = panelCopyHits.filter(([file, , text]) => !panelNonCopy.has(`${file}\u0000${text}`));
const panelStaleNonCopy = [...panelNonCopy].filter((k) => !panelHitKeys.has(k)).map((k) => k.split('\u0000'));

test('Check F — no English literal in a builtin panel’s user-facing text (ruling 46, C5i)', () => {
  assert.ok(builtinPanelFiles.length >= 24, `walked only ${builtinPanelFiles.length} builtin panel files — the scan is broken`);
  assert.deepEqual(panelParseErrors, [], 'a builtin panel template literal does not parse as Svelte — the copy scan cannot read it');
  assert.deepEqual(
    panelStaleNonCopy.map(([f, t]) => `${f} :: ${JSON.stringify(t)}`),
    [],
    'stale BUILTIN_NONCOPY entries — these literals no longer hit; remove them',
  );
  assert.deepEqual(
    panelViolations.map(([f, w, t]) => `${f} [${w}] ${JSON.stringify(t)}`),
    [],
    'English copy in a builtin panel — read it through the catalog (S.<area>.<key>, lib/strings/) instead:\n  ' +
      panelViolations.map(([f, w, t]) => `${f} [${w}] ${JSON.stringify(t.slice(0, 120))}`).join('\n  '),
  );
});

test('Check F(b) — every catalog key a builtin panel names exists', async () => {
  const S = await import('./strings/index.js');
  const refs = new Set();
  for (const text of panelChainText) for (const m of text.matchAll(/\bS\.([A-Za-z_]\w*)\.([A-Za-z_]\w*)\b/g)) refs.add(`${m[1]}.${m[2]}`);
  const bad = [];
  for (const ref of refs) {
    const [area, key] = ref.split('.');
    if (!S[area] || typeof S[area] !== 'object' || typeof S[area][key] !== 'string') bad.push(`S.${ref}`);
  }
  console.log(`check F(b) scope: ${refs.size} distinct S.<area>.<key> references in ${builtinPanelFiles.length} builtin panel files`);
  assert.deepEqual(bad, [], `builtin panels name catalog keys that do not exist: ${bad.join(', ')}`);
});
