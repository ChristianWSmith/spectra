# PATH.md — roadmap execution plan

The authoritative, **living** execution plan for every accepted roadmap
item. It replaces the old `ROADMAP.md` (deleted — this file is now the
list). Product identity, principles, and the feature decision rubric
live in [`PRODUCT.md`](../PRODUCT.md) — read it before proposing or
building anything.

**Research basis:** each item links its pre-research report in this
directory (`roadmap/*.md`) — LoE, implementation path, scaffolding to
reuse, risks. Read the linked report before starting an item.

## How to use this document

- **Authority chain:** `PRODUCT.md` > this plan > per-item reports.
- **Checking off:** when an item ships, mark it `[x]` and append
  `— YYYY-MM-DD (<commit>)`. Never delete checked entries; the history
  is the record.
- **Phases are soft:** order within and across phases reflects priority
  and dependencies; any item whose prerequisites are met may start early.
- **New candidates:** only on the owner's request; append to the
  appropriate phase. Agents do not invent roadmap items.
- **Status legend:** `[ ]` not started · `[~]` in progress · `[x]` done
  · `[!]` blocked (note the blocker on the line).
- **Status pass (2026-12-14):** every item below was re-verified
  against the tree at hand; each carries a dated verdict with the code
  that proves it. `[x]` = implemented (file cited), `[~]` = a
  different or partial implementation exists (the delta is on the
  line), `[ ]` = not implemented as of that date, `[!]` = still
  blocked. An item whose architecture moved under it says so in one
  line ("superseded by …") instead of being deleted.

## De-confliction rules (read before starting work)

1. **ONE mistake/moments engine.** `stats-advanced` owns the engine
   core (moments table + `analytics.Compute` integration + Moments
   panel); `video-detection` owns the flag rule set, extensibility, and
   reels. Two engines = the forbidden second rule layer. The same rule
   applies to **unused utility value** (`stats-descriptive` #5): it must
   be one implementation with `stats-advanced`'s mistake moments (both
   need kill-time grenade inventory). **(2026-12-14: the
   unused-utility half has since shipped as the `death_utility`
   derivation — the moments detectors must reuse it, never re-derive
   prices; the moments engine itself is still unbuilt.)**
2. **ONE home for user-authored per-map data** (callout zones ×
   lineups × strategic board) — decision **D1** below before any of the
   three builds storage. **(2026-12-14: zones shipped first,
   with the DB zone-set home — `internal/store/zoneset_store.go` — now
   the standing precedent for the other two.)**
3. **Per-match user data must survive reprocess.** `matches/<id>/` is
   extract-owned and `RemoveAll`ed on failed reprocess — bookmarks,
   notes, voice notes, drawings never go there (annotations' pattern:
   SQLite rows + a sibling data dir). The drawings report's
   `matches/<id>/drawings.json` proposal is therefore rejected until
   the cleanup contract is fixed (**D2**).
   **(2026-12-14: still true — `internal/library/library.go`
   `cleanupPartial` still removes the whole per-match dir on a failed
   parse.)**
4. **Video pipeline contracts:** `video-export` owns all encoders (no
   second encoder anywhere); `video-detection` composes reels and hands
   off. Smart Mode must suspend during capture (`replay-playback` ↔
   `video-export`). Anything painted on the replay canvas is recorded —
   drawings/overlays keep that contract.
5. **One CLI harness** (`export-tooling`); video headless and export
   flags ride it. Keep dump logic Go-side for reuse.
6. **`played_at`:** `metadata` detects and owns the value;
   `export-tooling` only orders by it — semantics decision **D4**.
   **(2026-12-14: no `played_at` column exists yet; rule unchanged.)**
7. **YAML metrics:** authority model decision **D5** first;
   `stats-advanced` thresholds align to its field names.
   **(2026-12-14: obsolete — metrics are raw SQL and user-authored
   rules exist natively in the Builder; tunable analysis values are
   `thresholds.All` / `analysis_settings` rows, not YAML fields.)**
8. **The sidecar positions layout is frozen** (8 B/player/frame,
   `q16`). New per-frame data (e.g. shot telemetry) goes to new tables,
   never into the sidecar. **(2026-12-14: still the layout —
   `internal/sidecar/sidecar.go` documents x/y/z + yaw + flags per
   frame.)**
9. **Honest unknowns:** share code, rank outside Valve-MM, played-at
   outside Valve demos may be absent — render "unknown" + `N`, never a
   guess (`PRODUCT.md` honest-metrics rule).

## Open decisions & probes

| # | Decision | Kind | Blocks | Status (2026-12-14) |
|---|---|---|---|---|
| D1 | Single storage home for user-authored per-map data (DB table vs pack-meta key vs data-dir files) | owner + tech | zones, lineups, board | **partially answered:** zones shipped with a DB home (`internal/store/zoneset_store.go` — `zone_sets`/`zone_set_zones` + overrides, one active set per map via `map_zone_selection`; `src/zoneservice.go`, `ZoneSetEditor.svelte`). Lineups/board still need the ruling, but the zone-set shape is now the precedent |
| D2 | Per-match user-data home + deliberate fix of the reprocess `RemoveAll` cleanup contract | tech | drawings, annotations | **still open** — the failed-parse cleanup still `RemoveAll`s the whole per-match dir (`internal/library/library.go` `cleanupPartial`); no user-data home built yet (no bookmarks/notes/drawings exist) |
| D3 | Moments-engine ownership (proposal stands: `stats-advanced` core, `video-detection` rules) | tech (confirm) | advanced analytics, mistake flagging | **moot for now** — no moments engine exists anywhere in the tree (verified 2026-12-14); the proposal stands for whenever either item starts |
| D4 | `played_at` semantics: demo date vs last-opened | owner | parse-cache ordering, metadata | **still open** — no `played_at`/`last_opened` column exists (`matches` DDL, `internal/store/schema.sql`) |
| D5 | YAML metrics authority: DB-native vs files-as-truth | owner + tech | export-metrics, thresholds | **obsolete** — metrics became raw SQL with stored values (Builder + save gate); user-authored rules exist natively, so the YAML layer was never needed |
| D6 | MP4 probe: does WebKitGTK `MediaRecorder`/WebCodecs do MP4? (else ffmpeg → licensing + packaging conflict) | probe | full video export, MP4 clips | **still open** — no MP4/ffmpeg anywhere in the tree (verified 2026-12-14) |
| D7 | Language ranking below RU/EN ("most commonly spoken in CS2, work down") | owner | localization scope | **still open** — no localization infra exists yet |
| D8 | Occlusion ("could-see") go/no-go: `.custom.occlusion`/`vvis_c` are undecoded | owner, after cones | vision occlusion spike | **still open** — those formats remain undecoded; note the starting point changed: map packs now ship render geometry + door pose runs (`internal/mappack/render.go`, `internal/sidecar/doors.go`), so a cone raycast has real geometry to consult |
| D9 | Trajectory export scope: player-only (M) vs non-player entities (L, new storage) | owner | position export | **still open** — no position export exists to scope yet |
| D10 | Wails pin check: mic permission (`getUserMedia`) works in pinned Wails v3 (PR #5567) | probe | voice notes | **still open** — no `getUserMedia` use anywhere; voice notes were never built (voice playback ships, recording does not) |

## Phase 0 — decisions & probes (unblocks everything)

- [ ] **D1–D10** — work the table above; owner decisions as listed.
  **2026-12-14:** D1 partially answered (zone sets), D5 obsolete
  (raw-SQL metrics), D3 moot (no moments engine yet); D2, D4, D6–D10
  still open — see the table's status column.

## Phase 1 — replay & analysis quick wins (P1: core loop, main differentiator)

Replay (both reports: feasibility high):

- [ ] **Vision cones** · S · [replay-overlays](replay-overlays.md) —
  yaw already stored; pure renderer wedge. (Occlusion is separate: D8.)
  **2026-12-14: not done** — no cone/wedge draw exists in
  `frontend/src/lib/replay/` (only the chevron indicator,
  `renderer.js` `chevronPath`).
- [x] **Callout zones** · M · [replay-overlays](replay-overlays.md) —
  needs D1 + zone authoring (or probe `m_szLastPlaceName`).
  **2026-12-14: done, via zone sets instead of meta keys** —
  `internal/zones/zone.go` `ZoneAt` + `frontend/src/lib/components/zonefootprint.js`
  (one resolver, shared vectors in `internal/models/testdata/zone_vectors.json`),
  `ZoneService` (`src/zoneservice.go`), store tables
  `zone_sets`/`zone_set_overrides`/`map_zone_selection`
  (`internal/store/zoneset_store.go`), extraction ships sets with the
  map pack (`src/packsink.go`), `ZoneSetEditor.svelte` authors them,
  and the `ZoneLinks` derivation stores `event_zones`
  (`internal/analytics/zonelinks.go`). The D1 meta-key path below is
  superseded for zones. (Gap: the report's live per-team occupancy
  overlay at the playhead does not exist — Replay draws no zones; zone
  *values* are team-filterable in the Positioning/Map zone tables.)
- [ ] **Smart Mode playback** · M · [replay-playback](replay-playback.md)
  — frontend-only; dwell hysteresis protects audio; suspend during
  capture (rule 4).
  **2026-12-14: not done** — no auto-speed/policy module in
  `lib/replay/` (camera `'smart'` is unrelated).
- [ ] **Floating damage numbers** · S ·
  [replay-playback](replay-playback.md) — frontend-only, data exists.
  **2026-12-14: not done** — no damage-numeral draw pass in
  `lib/replay/renderer.js`.

Statistics — descriptive batch (aggregate L, [stats-descriptive](stats-descriptive.md)):

- [x] **Kill and damage matrices** · S — **2026-12-14: done** —
  builtins `match_kill_matrix` / `match_killed_by_matrix`
  (`internal/store/schema.sql` seeds, over `kill_credit`), rendered by
  `frontend/src/lib/builtins/match/CombatDuels.svelte` (row/col
  totals), also exported in `internal/report/match_dump.go`.
- [ ] **Clutch step-by-step breakdown** · M (replay UI; don't fork
  `clutches.go`) — **2026-12-14: not done** — the Combat tab lists
  clutches (`builtins/match/CombatClutches.svelte`), but Replay has no
  clutch step mode (zero `clutch` references in `views/Replay.svelte`).
- [x] **Per-match side-split table** · S (ADR-basis formula decision)
  — **2026-12-14: done, HP-capped basis chosen** — `match_side_*`
  metric family (kills/deaths/assists/dmg/rounds/plus-minus/adr/kast/kd/kda
  partitioned by side, `internal/store/schema.sql`), read by
  `builtins/match/MatchScoreboard.svelte` (stored side metrics, the
  view computes nothing) plus `career_side_*` career folds.
- [~] **Exact opening success rate** · S (rename `OpeningRate` together
  with the definition change — no drift) — **2026-12-14: partial** —
  the rename shipped (`career_opening_rate` "Opening kill tags") and
  `match_opening_success_rate` exists, but its definition is opening
  kills ÷ opening attempts (duel win), NOT "opening kill whose round
  was later won" as this item scoped; no round-won-after-entry metric
  exists (`round_entries` stores first kills, nothing folds them by
  round outcome).
- [x] **Unused utility value** · M (ONE implementation — rule 1;
  reimport/golden-fixture decision included) — **2026-12-14: done** —
  `death_utility` derivation (`internal/analytics/deathutility.go`,
  prices from extracted `equipment_prices` via `models.UtilityPrices`)
  with builtins `match_unused_utility_at_death`,
  `match_unused_utility_value`, `match_unused_utility_total`
  (`internal/store/schema.sql`).
- [x] **Per-player blind-time aggregate** · S — **2026-12-14: done** —
  `match_enemy_blind_ms`, `match_enemy_blind_time_per_flash`,
  `career_enemy_blind_time_per_flash` over `utility_flash_blinds`
  (the `FlashBlinds` derivation, 4.87 s cap).
- [x] **Grenades thrown by type** · XS — **2026-12-14: done** —
  `match_flashes_thrown`, `match_smokes_thrown`, `match_he_thrown`,
  `match_molotovs_thrown`, `match_decoys_thrown`, `match_util_nades`
  (`internal/store/schema.sql`).
- [x] **Per-throw grenade effectiveness** · M (`analytics.Utility` stays
  the single owner) — **2026-12-14: done** — `utility_events` paired
  rows (`Utility` derivation) + `utility_flash_blinds`
  (per-flash victims with `killer_on_thrower_side` for the
  teammate/enemy split) feeding `match_enemies_blinded_per_flash`,
  `match_enemy_blind_time_per_flash`, `match_blind_kills`
  (`internal/store/schema.sql`).

Tooling & metadata:

- [~] **Keyboard shortcut reference** · S ·
  [export-tooling](export-tooling.md) — canonical `lib/shortcuts.js` +
  palette dialog; no keymap rewrite.
  **2026-12-14: partial** — the user guide now carries a full
  "Keyboard shortcuts" table (`frontend/src/lib/docs/manuals/user-guide-content.js`),
  but there is no `lib/shortcuts.js` registry, no palette (the old
  CommandPalette is gone from the tree), and `KBD_HINTS` stays
  view-local in `Replay.svelte`.
- [ ] **Parse cache & played-at ordering** · S–M ·
  [export-tooling](export-tooling.md) — after D4; stamp honesty note in
  report. **2026-12-14: not done** — no `played_at` column and no
  skip-reparse fast path (`Reprocess` still always reparses;
  `matches.parser_version` still stamped, never consulted as a skip).
- [ ] **Match metadata detection** · M · [metadata](metadata.md) —
  after D4 for `played_at`; probe-first for game mode; honest unknowns.
  **2026-12-14: not done** — no share-code, game-mode, provider or
  played-at detection (`matches` DDL has none of them; `gamemodes.txt`
  parsing exists only for map selection, `internal/mappack/gamemodes.go`).
- [ ] **Voice comms metrics (slice a of voice analysis)** · M ·
  [voice](voice.md) — model-free talk-time/overlap/density from the
  existing `.idx` streams; first delivery of the main differentiator.
  **2026-12-14: not done** — voice ships presence + playback only
  (`src/voiceservice.go` `GetVoicePresence`, replay voice engine); no
  talk-time/overlap/density computation exists anywhere.

## Phase 2 — export, ratings & advanced analytics (P1: core)

Export (all [export-formats](export-formats.md), shared core → ship
together, aggregate M):

- [~] **Whole-match stats export (CSV/JSON bundle + profile md/json)** ·
  M — publish OUR table catalog; CSDM deferred (private layout).
  **2026-12-14: partial** — reports are now saveable documents
  (`builtins/reports/ReportsView.svelte` writes the rendered Markdown
  through the native save dialog; match/map/career templates in
  `internal/report/templates/`, plus `GET /api/export/<matchID>/report`),
  but there is still no CSV/JSON bundle route (no
  `/api/export/<matchID>/bundle`, no `encoding/csv`/`archive/zip` in
  Go) and no profile export beyond the career report template.
- [ ] **Position / trajectory export** · M — rides the stored 64 Hz
  positions sidecar; scope per D9. **2026-12-14: not done** — no
  positions export route or surface (grenade trajectories are stored as
  `utility_events.trajectory_ref`, but nothing exports them or the
  player frames).
- [ ] **XLSX / PDF / TXT export** · M — excelize (pre-approved dep);
  PDF mirrors report templates. **2026-12-14: not done** — no
  excelize/pdf/txt exporter anywhere (grep over `go.mod` + tree is
  empty).

Ratings ([stats-rating](stats-rating.md), aggregate L):

- [ ] **Composite rating metric** · M — documented approximation
  (weights unpublished); formula docs are a CS2.md follow-up.
  **2026-12-14: not done** — no rating metric exists in
  `internal/store/schema.sql`.
- [x] **Progress graphs & personal records** · M — read-time; no new
  tables. **2026-12-14: done (as stored metrics, not read-time SQL)** —
  `builtins/profile/TrendPanel.svelte` over `getCareerTrend`
  (`frontend/src/lib/services.js`) plots stored metric series, and
  `builtins/profile/RecordsPanel.svelte` shows five all-time records
  (`career_record_most_kills`, `career_record_highest_kd`,
  `career_record_most_clutch_wins`, `career_record_longest_win_streak`,
  `career_record_opening_success` + their `_match` companions).
- [~] **Cross-library player overview** · L — after metadata (rank +
  played-at); honest rank-unknown handling.
  **2026-12-14: partial** — `views/Profiles.svelte` is a searchable,
  sortable player directory (rows from `listPlayers`, matches count,
  avatar, profile link), but the rank/played-at columns this item
  scoped are absent (they depend on the unimplemented metadata item).

Extensibility & CLI:

- [x] **User-authored YAML metric rules** · M ·
  [export-metrics](export-metrics.md) — after D5; builder-parity gap
  list in report. **2026-12-14: superseded — capability delivered
  natively.** Metrics are raw SQL with stored values
  (`AGENTS.md` metric pipeline): the Builder
  (`views/Builder.svelte` + `components/SourceEditor.svelte`, Monaco)
  authors user SQL with a live check and save gate
  (`internal/metrics` `CheckRawSave` over `GateSQL`), macros
  (`internal/store/ExpandMetricMacros`) and plugins ship rows too — a
  YAML layer would have been a weaker second language, so D5 died with
  the grammar. Any residual gap is ruleset *export/import*, not
  authoring.
- [ ] **CLI / flag-driven scripting (scoped v1)** · M ·
  [export-tooling](export-tooling.md) — multi-instance DB policy is an
  open question; unscoped parity explicitly out.
  **2026-12-14: not done** — the only CLI is `spectra -import <path>`
  (`src/cli_extract.go`, `main.go`); `src/cmd/` holds dev tools only
  (cs2find, deadscan, macroopt, thresholdgen), no `-list`/`-query`/
  `-report` flags.

Advanced analytics ([stats-advanced](stats-advanced.md), aggregate L;
after D3 + YAML field alignment):

- [ ] **Conditions → actions frequency tables** · M (vocabulary design
  first; no new extraction) — **2026-12-14: not done** — no
  condition/decision vocabulary or `round_decisions`-style table exists.
- [ ] **Duel stance and distance analysis** · M (sidecar streaming
  pass; document our peek/hold formula) — **2026-12-14: not done** —
  no stance classifier and no distance-bucket metrics (grep for
  distance metrics over `schema.sql` is empty).
- [ ] **Self-review mistake moments** · M (**ships the moments engine
  core** — rule 1) — **2026-12-14: not done** — no moments table,
  detector module or Moments panel anywhere in the tree.
- [ ] **Player habit / pattern mining** · L (depends on the condition
  vocabulary above) — **2026-12-14: not done**.

## Phase 3 — moments, annotations & video (P2: worth)

Detection ([video-detection](video-detection.md), aggregate 2×M; rides
the Phase-2 engine):

- [ ] **Rule-driven highlight detection + reels composition** · M —
  reels encoding hands off to video-export (rule 4); CS2.md lookups for
  spray-transfer/ninja-defuse. **2026-12-14: not done** — no
  `moments`/`reels` tables and no highlight/reel surface (grep for
  reel/highlight code is empty).
- [ ] **Automatic mistake flagging (built-ins + extensible rules)** · M
  — declarative sibling of the YAML rules dir; observed predicates only.
  **2026-12-14: not done** — no flag rules, no moments engine (the
  YAML-rules-dir dependency also died with D5).

Annotations ([notes-annotations](notes-annotations.md), aggregate M;
after D2; probe D10 for voice notes):

- [ ] **Bookmarks with notes** · M — SQLite (survives reprocess);
  `!bm` chat trigger is an on-read scan (plaintext-chat bound).
  **2026-12-14: not done** — no bookmark table or UI anywhere.
- [ ] **Voice notes** · M — sibling `voicenotes/` dir; PCM→WAV in JS.
  **2026-12-14: not done** — no recording path in the tree
  (`getUserMedia` unused; D10 unprobed).
- [ ] **Demo notes with autosave** · S — **2026-12-14: not done** (the
  `internal/query/notes_test.go` hit is schema-browser documentation
  notes, unrelated).
- [ ] **Tag store** · S — **2026-12-14: not done** — no tag store
  (`kill_tags` is the trade/opening rule table, unrelated).

Drawings ([notes-drawings](notes-drawings.md)):

- [ ] **Drawing / telestration** · M (v1 S) — after D2; pure `lib/draw/`
  geometry module is **shared with the strategic board** (rule: fork it
  and you pay twice); canvas paint = auto burn-in for clips.
  **2026-12-14: not done** — no `lib/draw/` module and no replay
  drawing surface (the zone editor's stage drawing is map-pack
  authoring, a different thing).

Video ([video-export](video-export.md), aggregate L; feasibility
medium — probe D6 first):

- [ ] **Full video export — WebM + GIF first slice** · S–M — extract
  the existing clip recorder; frame-timed deterministic stepping.
  **2026-12-14: not done** — the in-app clip recorder
  (`views/Replay.svelte` `startClip`, `canvas.captureStream` +
  `MediaRecorder`) is the pre-existing stopgap this item was meant to
  extract; no GIF encoder and no deterministic frame-timed export path
  exists.
- [ ] **Full video export — MP4 + headless CLI** · M — gated on D6
  (licensing/packaging) and the CLI harness (rule 5).
  **2026-12-14: not done** — D6 unprobed, no CLI harness (see Phase 2).

## Phase 4 — strategy & library (P3: further out)

Strategy ([strategy-lineups](strategy-lineups.md) M ·
[strategy-board](strategy-board.md) L→M):

- [ ] **Utility lineup library** · M — after D1; read-side clustering
  pass; JSON export/import for sharing. **2026-12-14: not done** — no
  lineup code anywhere (grep for "lineup" over the tree is empty).
- [ ] **Lineup replay aids** · S — radar throw replay +
  `setpos/setang` clipboard; pitch probe (extract-time enrichment)
  first. **2026-12-14: not done** — no `setpos/setang` clipboard or
  throw-replay aid (grenade flight paths ARE stored per-tick now,
  `internal/extract/grenadepath.go`, which is a better foundation than
  this report assumed).
- [ ] **Strategic board / tactic editor** · L (stripped v1 M) — after
  D1 and the `lib/draw/` module; "far down the road" per owner.
  **2026-12-14: not done** — no board/tactic editor; both prerequisites
  (`lib/draw/`, a ruling beyond zones) are unmet.

Library ([library.md](library.md), aggregate L):

- [~] **Storage management tools** · M — size dashboard, bulk frees,
  cron-less retention; honest "reprocess impossible after free" UX
  (parse-cache note). **2026-12-14: partial** — per-match Free copy
  (`LibraryService.EvictDemoCopy`), bulk free
  (`FreeAllDemoCopies`) and a Settings → Data panel with locations and
  a managed-copy count/bytes (`GetDataInfo`, `libraryservice.go`) ship
  today; a whole-library size dashboard and retention are absent.
- [ ] **Workspaces** · L — last: session-indirection refactor across
  ~12 services + DB lock guard for the never-open-another-instance
  rule. **2026-12-14: not done** — no session/workspace indirection
  exists (per-worktree XDG instance isolation covers parallel dev
  instances, which is a different concern).

## Phase 5 — later & data-gated (P4–P5)

- [~] **Per-shot aim telemetry** · S–M · [metadata](metadata.md) —
  "later"; new `shots` table (~240 KB/match); punch angles probe.
  **2026-12-14: partial** — per-shot rows exist as aim facts
  (`aim_shots`/`aim_hits`/`aim_encounter_shots`/`aim_shot_rules`,
  written by the `AimFacts`/`AimRules` derivations — shooter, tick,
  weapon, encounter, counter-strafe), but the payload this item scoped
  (per-shot yaw/pitch and punch angles) is not stored.
- [ ] **Localization** · L, phased M-first · [platform](platform.md) —
  after D7; infra first, then sweep by canonical home.
  **2026-12-14: not done** — no i18n infrastructure; the strings
  catalog (`frontend/src/lib/strings/`) is English-only, as the
  reports always planned.
- [ ] **Voice comms analysis — STT slice** · L · [voice](voice.md) —
  local model/external process/WASM runtime decision; licensing check
  (whisper weights often non-commercial); user-supplied models only.
  **2026-12-14: not done** (and slice a above is also unbuilt — the
  STT slice now waits on both).
- [!] **Coach voice support** · S · [voice](voice.md) — **blocked: no
  coach-bearing demo exists** (needs a golden fixture).
  **2026-12-14: still blocked** — no coach-bearing demo in `golden/`.
- [ ] **Vision occlusion ("could-see")** · L ·
  [replay-overlays](replay-overlays.md) — gated on D8; ships after
  cones regardless. **2026-12-14: not done** — D8 unprobed, cones not
  built; note the map pack now ships render geometry + door pose runs
  (`internal/mappack/render.go`, `internal/sidecar/doors.go`), so the
  spike starts from real geometry rather than "nothing raycasts".
- [ ] **Trajectory export — non-player entities** · L ·
  [export-formats](export-formats.md) — only if D9 approves.
  **2026-12-14: not done** — D9 still open; grenade per-tick paths are
  stored (`internal/extract/grenadepath.go` → `utility_events`
  trajectory refs), which narrows the storage gap this item assumed.

## Effort summary

| Phase | Scope | Aggregate LoE |
|---|---|---|
| 0 | decisions & probes | days at most (mostly meetings/probes) |
| 1 | replay wins + descriptive stats + tooling + metadata + voice metrics | L (≈3–4 weeks) |
| 2 | export formats + ratings + YAML + CLI + advanced analytics | L (≈4–6 weeks) |
| 3 | detection/reels + annotations + drawings + video | L (≈4–6 weeks) |
| 4 | lineups + board + storage + workspaces | L (≈4–6 weeks) |
| 5 | telemetry, localization, STT, coach, occlusion | L (≈3–5 weeks) |

Grand total: **XL** (several months of steady work). Feasibility is
high everywhere except video (medium — MP4/headless probes) and voice
STT (medium — runtime/licensing choice).

**Effort figures are the 2026-11-10 estimates** and do not account for
the metric-pipeline rewrite (raw SQL + read gate), the derivations
registry, or the component system that landed afterwards — re-estimate
an item when you pick it up.

**Status pass 2026-12-14:** of the 49 tracked lines, 9 are done (the
YAML-metrics item among them superseded by the raw-SQL pipeline), 6
partial, 1 still blocked, 33 not done (including the D1–D10 decisions
line).
