# WORKING-DOC.md — session record (UNTRACKED, never `git add`)

Session start: 2026-12-10 08:07 EST · starting branch `main` · HEAD `f95d3efabcfa438eaf050689527aa885c9b1e3d5` · tree clean.

## Contents

- Part 1 · noto-fonts-brief.md — **PRUNED 09:1x** (wave merged to `main` as `29a96a61`; no
  in-flight work cites it). Brief history: Noto Sans/Mono bundled through Fontsource, every font
  stack and canvas font string moved to Noto-first, woff2-only `@font-face` in `src/fonts.css`.
- Part 2 · notices-go-brief.md — **PRUNED 09:1x** (wave merged to `main` as `7a379fba`). Brief
  history: `scripts/licenses.mjs` gained a Go-modules section (26 linked-in modules) beside the
  existing npm section, in the same generated file.
- Queue — (empty; both waves integrated)
- **Additional work items** — the owner's 16-item list (2026-12-10) with cluster assignments;
  see the section of the same name below. Live: 4 research waves + `w-window-scale`.

## Active-worktree registry

| Wave | Worktree path | Session | Base SHA | Status |
|---|---|---|---|---|
| w-heatmap | `~/.local/share/spectra-worktrees/w-heatmap` (branch `work/w-heatmap`) | ses_d9fa32affdWjBI1nQgm1kcdK | 7a379fba | implementation in flight (no commits yet) |
| w-poweruser | `~/.local/share/spectra-worktrees/w-poweruser` (branch `work/w-poweruser`) | ses_d9f8df84cffeUWHY2sy4uNTIbV | 7a379fba | implementation in flight (commits present) |
| w-reports-maps-b | `~/.local/share/spectra-worktrees/w-reports-maps-b` (branch `work/w-reports-maps-b`) | ses_d9f8a91e7ffeboBxcMqqVKePhV | 7a379fba | implementation in flight (commits present) |

Retired: `r-heatmap`, `r-ui-small`, `r-poweruser`, `r-reports-maps` (research delivered),
`w-window-scale`, `w-ui-small`, `w-reports-maps-a` (integrated).

## Lead decisions on the 16-item wave (recorded so recovery keeps them)

- **Cluster split:** heatmaps (items 1-4) · zone editor + throw log (5-8) · power-user copy +
  destructive confirms (9-10) · card piles/Economy/heading (11a: items 12,13,14) · map reportable
  entity (11b: item 11) · window + UI scale (15,16, integrated).
- **Soft fences only** (owner ruling) — `MapPanel.svelte`, `panels.js`, `schema.sql` and the
  registry-count test pins are touched by BOTH reports workers (each +1; lead resolves the total
  at merge); `ZoneSetEditor.svelte` footer is shared by power-user (copy button) and ui-small
  (restore button); CSS shared by heatmap/ui-small/power-user.
- **Zone height section:** remove only what the owner named (± jump/crouch buttons + `Height`
  header); **keep** the per-row clear `×` and the `Floor…` picker — flagged to the owner.
- **Heatmap hints:** remove the four pure "what to do" prompts (`generatePrompt`,
  `careerHeatmapNeedsMap`, `bboxHint`, `listHint`); **keep** `noRowsSuffix`/`noEventRows`
  (they explain a null result) and the empty/loading/status strings — flagged to the owner.
- **Map tab state stays component-local** (status quo; no URL/query change) — not requested.
- **Reports builder may author `map` templates** (one scope vocabulary, no arbitrary limits);
  plugin manifests accept `map` scope too.
- **No map HTTP export route** in this wave (the existing route is match-addressed; out of scope).
- **Destructive confirms to ADD (exactly four):** SQL console delete-saved-query,
  clear-history, delete-one-history-line; Replay delete-saved-filter. **Deliberately not
  confirmed:** re-parse (recomputable), placement use/reset (reversible), builder row-switch
  edit loss (noise), Settings re-extract (re-derivable), and the component write surface
  `freeDemoCopy` — **that last one is an API-design question flagged to the owner.**

## Additional work items (owner, 2026-12-10 09:2x EST) — decided scope

1. Heatmap views: warning element flashes (e.g. "loading map pack..."); full-height design makes
   vertical flash a big problem; persistent messages belong in the spot used by
   "controls changed — press Regenerate to redraw the heatmap" → **r-heatmap**
2. Profile view heatmaps panel: double "heatmaps" header; top-right control group over-reserves
   space → **r-heatmap**
3. Remove heatmap hints ("Pick a kind and rounds, then hit Generate…", "Choose a map to draw this
   career heatmap.", etc. — enumerate all) → **r-heatmap**
4. Heatmap event-selection results (profile/map): play buttons leftmost, then match; match =
   teams + score (`team_X N - M team_Y`, match-view header format), NOT the map name; throw
   results drop match+round-only → match only; show round number, not time; paginate → **r-heatmap**
5. Zone set editor: "restore to default" always visible, disabled when not possible → **r-ui-small**
6. Zone set editor: height section overblown — drop +/- jump/crouch buttons and "height" header,
   keep top/bottom inputs + the jump/crouch-height hint → **r-ui-small**
7. Zone set editor: "fullscreen" button like the other editors → **r-ui-small**
8. Utility throw log: expanded rows break between play-button and kind column (row line segment
   shifts); happens in several places → generic fix → **r-ui-small**
9. Power-user tabs (excl. SQL console): copy button per element type, bottom-left of the editor,
   rightmost in its group; `profile` → `profile-copy` → `profile-copy-2`, suffix detected (no
   `profile-copy-copy`) → **r-poweruser**
10. Deep audit of destructive (data-loss) actions with no confirmation popup; focus power-user
    tabs + library → **r-poweruser**
11. Map view: add Reports tab; make map a reportable entity; builtin "map report" template as
    default, dumping all data per-tab like existing templates → **r-reports-maps**
12. All card piles: heading required, centered → **r-reports-maps**
13. Maps view: new "Economy" tab after Overview; move per-buy-class-per-side card piles and the
    favorite/underdog card pile there → **r-reports-maps**
14. Reports tabs heading "TEMPLATE & TARGET" → target is retired → **r-reports-maps**
15. Window: minimum 1120×920, default 1265×980 → **w-window-scale**
16. Settings UI scale: choosing medium must REMOVE the font-size override (medium is default);
    the "UI scale" name stays (owner ruling — do not question) → **w-window-scale**

Fence policy (owner, 2026-12-10): **soft fences preferred over hard fences** — clusters run in
parallel; the lead absorbs merge conflicts. Declared soft-fence overlaps: power-user builders ↔
reports builder (items 9/11/14); maps view ↔ heatmap results (items 4/11/13); Settings view ↔
zone-set editor reachability (items 6/16); card piles are cross-cutting (items 3/12/13).

## Integration log

- **w1-noto-fonts merged to `main`** — merge commit `29a96a61` (`--no-ff`, matching repo style),
  branch tip `ad8f4a89`. Verified on `main`: `npm test` 1924/0, `npm run build` green, 18 `.woff2`
  (442,896 B) in `dist/assets` and 0 `.woff`, emitted CSS references 18 `.woff2` and 0 `.woff`,
  `make deadscan` clean. Worktree removed, branch `work/w1-noto-fonts` deleted.
- **w1-notices-go merged to `main`** — merge commit `7a379fba` (`--no-ff`), branch tip `656f9ba0`.
  Verified on `main`: `node scripts/licenses.mjs` → `wrote` then `unchanged` (idempotent),
  **32 npm packages** (both Noto packages listed `OFL-1.1` with full text) + **26 Go modules**,
  6,433 lines, 0 absolute paths; `npm test` 1924/0; `make deadscan` clean. Hook not moved; the
  Taskfile `sources` now include `go.mod`, `go.sum`, `**/*.go`. Worktree removed, branch
  `work/w1-notices-go` deleted.
- **w-window-scale merged to `main`** — merge commit `70ae67d5` (`--no-ff`), branch tip `688bbfb6`
  (two commits: window sizes 1265×980 / min 1120×920 in `src/main.go`; UI-scale medium stored as
  pref ABSENCE via new `deletePref` + `clearCategory` in Settings, with `fontSizeHint` and the
  Settings guide section corrected in place). Verified on `main`: `npm test` 1924/0,
  `test/settings.dom.mjs` ALL PASS (incl. 4 new checks), `test/docs.dom.mjs` exit 0 / 0 FAIL,
  `make deadscan` clean (only pre-existing report-only notes), `make vet` clean,
  `make lint` 0 issues. Worktree removed, branch deleted. The worker also flagged (not touched):
  CSS breakpoints at `max-width: 1000/1100px` are now unreachable below the 1120px minimum.
- **Lesson (npm + symlinked worktrees):** `scripts/new-worktree` symlinks
  `src/frontend/node_modules` to the main checkout's. A worker's `npm install` REPLACED that
  symlink with a real directory, so the new packages landed only in the worktree — `main`'s build
  then failed to resolve them (`didn't resolve at build time`, zero woff2 emitted) even though the
  worker's own build was green. **Integration must run `npm install` in `main` after merging a
  dependency change, and verify the build there — a worker's green build does not cover `main`.**
  (Caught during the fonts integration; `main`'s node_modules now carries @fontsource.)
- **Known deferred items:** no Settings → About link to `THIRD_PARTY_LICENSES.txt` (reachable at
  `/THIRD_PARTY_LICENSES.txt` via the asset handler; adding UI copy would drag in the strings
  catalog + docs lockstep — not requested).

## Queue

(empty — nothing fenced or gated yet)

## Owner rulings

- **2026-12-10 09:3x EST — user-guide responsibility (applies to EVERY implementation brief).**
  Each implementer is responsible for updating the user guide **IFF its change is relevant to the
  guide's content** — i.e. it changes what a user sees/does: a new surface, a new control, changed
  behavior, changed wording. Cosmetic/internal fixes (layout flash, row alignment, default window
  dimensions, pref-storage internals) are NOT guide-relevant and must not be written up.
  **The guide must never read like a changelog**: no narration of what changed, no dates/versions,
  no "now", no before/after, no entries for fixes. The guide describes the product as it IS,
  code-cited, count-free (AGENTS.md "The manual stays in lockstep" + docslockstep pin). A new
  user-visible surface gets a guide section (or explicit placeholder) in the SAME wave; an existing
  section whose description is now wrong gets corrected in place — silently, as description, not
  as announcement.
- **2026-12-10 08:5x EST — full suite is gated on the owner.** Do NOT run `make test-full`
  (or the `npm run test:dom` sweep as a substitute) until the owner explicitly says to.
  Integration of both waves used focused verification only (`npm test`, targeted DOM harnesses,
  `npm run build`, `make deadscan`).
  **STATUS: gate NOT yet released — no full suite has been run on the integrated `main`
  (`7a379fba`). This is the one outstanding verification step.**
