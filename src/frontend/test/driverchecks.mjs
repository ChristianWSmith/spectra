// driverchecks.mjs — THE executed-check table (EXPECTED) and THE check-counting
// rule (countChecks), consumed by the one gate: scripts/test-dom.mjs — the DOM
// suite sweep, which counts each harness's own run as it goes and fails below the
// floor, on a driver with no entry, and on a stale entry for a deleted driver.
// (A standalone re-runner that probed every driver from a private cwd farm was
// removed 2026-12-11: the sweep already gates this same table, so its duplicate
// copy of the numbers only drifted. Git history keeps the probe.) Drivers are
// discovered as `*.dom.mjs`; this file is a helper, named without `.dom`.

// Minimum executed checks per driver (see header). Counts as of the
// 2026-11-12 revival audit — the six revived drivers went 0 → their
// real number here; settings re-pinned 61 → 73 when the concurrent-
// imports control added its section H (2026-11-13), and 73 → 74 when
// that control was replaced by the machine-level "Parallel work" knob
// in its own card (one extra check: the old control's absence);
// econ-tables re-pinned 94 → 98 when section J added the scoreboard
// metric-header cap pins (2026-11-13), and 98 → 100 when the short_name
// display-criterion pin was added (2026-11-13); builder.dom.mjs entered
// with 38 (2026-11-13 — the Builder list filter toggles + built-in
// immutability wave: a NEW driver, the Builder view having had no
// harness of its own).
// W4 (stored-metrics read path, 2026-11-13): builder 38 → 56 (section I
// — state chips on list items + editor card, k/N progress, metric-done
// refetch, the draft-vs-saved preview criterion, no-version pin) and
// econ-tables 100 → 107 (section G — the Match value-slot state machine:
// five states + the honest dash + no-version pin); profiles 45 → 51
// (section I — PlayerProfile's Career metrics panel); reports.dom.mjs is
// NEW at 16 (the flat match-scope list, the stored read, the export
// copy, the behind chip + "value not computed" line, the live feed and
// the no-version pin).
// Dogfooding W1 (metric ordering, 2026-11-14): builder 56 → 72 (section
// J — the Order dialog: entry point, two stacked sections, read-only
// fixed block, write-through keyboard/button moves, Reset → Delete,
// read-only pin indicator, Close) and reports 16 → 18 (section G — the
// appendix list follows the match order pref: saved order re-sequences,
// key gone → default sequence).
// Dogfooding W3 (profile surface, 2026-11-14): profiles 51 → 67 (section
// J — the converted card set is 4 fixed cards, the Career metrics panel
// renders the nine DEFAULT pins in DEFAULT order over a reversed
// catalog, and the Profiles ADR column is metric-backed: stored value,
// honest gap, behind chip, metric-value sort with gaps last).
// Floor re-pin (2026-11-18, the Phase-8 sweep): every floor re-measured
// against the checks its driver actually executes today — five floors
// had drifted below their drivers (builder 165 → 169, econ-tables
// 175 → 189, library 200 → 209, profiles 83 → 103, reports 50 → 60);
// the other twenty-three already matched and are untouched. The
// measurement ran each driver through this guard's own probe and read
// the executed-check count off the shortfall message, so the numbers
// are observations, not estimates.
export const EXPECTED = {
  // app-dock 59 → 66 (2026-11-16, R2 L4 — the Match sidebar tab): +7 —
  // the boot pair right after the mount (the Match tab DISABLED with its
  // why-tooltip while the Library tab beside it stays enabled — the one
  // moment the session memory is empty) and the new section G (enabled
  // + lit on a match route, still enabled away from it with only
  // Profiles lit, a click returning to the remembered FULL hash — path
  // AND query — through resolveNavTarget, plus the two style.css source
  // pins: the greyed .nav-item:disabled rule and the
  // hover:not(:disabled) neutralization, since jsdom never applies
  // hover and has no layout).
  // app-dock 66 → 68 (2026-11-16, N7 — the Profiles sidebar tab's
  // session memory): +1 the boot pair (the Profiles tab is ENABLED on
  // the Library — its policy is 'fallback', always a directory to go
  // to) and +1 the new section H (enter the family with a full player
  // hash + query, leave it, click Profiles → the remembered FULL hash
  // verbatim through the same resolveNavTarget the rail uses).
  // app-dock 95 → 97 (2026-12-01, the folder's active marker): +2 — a
  // folded route lights the folder button while it stays collapsed, and
  // leaving the folded family clears it.
  // app-dock 85 → 95 (2026-12-01, the power-user rail folder): +10 the
  // new section J (collapsed by default with none of the four entries
  // mounted, the folder above Help, the code button expanding with the
  // outline class and the four entries in order, each entry navigating
  // to its own route and lighting only its own action, and the second
  // click collapsing it again).
  // app-dock 68 → 85 (2026-11-17, w29 — the floating background-work
  // indicator): +17 the new section I over App's .wk-pill +
  // lib/workstate.svelte.js (job start shows the pill with the chip's
  // determinate point + the catalog label; the ✕'s aria-label/title
  // pair; ✕ hides while the job is live and same-source updates never
  // re-show it; a NEW source does re-show; last job-done stays visible
  // inside the settle window then hides; the next run shows fresh —
  // dismissal reset at hide; a held failure opens the pill with the
  // failed chip + message and is never settled away, the ✕ dismisses
  // it; and the two style.css source pins — fixed right 26px /
  // bottom 26px / z-index 45 with the visible-keep-alive → bottom-left
  // step-aside (right auto / left 78px / bottom 26px / the width cap),
  // and the cover 40 < pill 45 < probe 50 < dialogs 60 ladder).
  // StatusChip became App's first real component (compiled into the
  // harness as a leaf) — no check of A–H moved.
  // app-dock 97 → 131 (2026-12-10, the pre-warm set): the measured count —
  // +4 is the new warm-set section (one pane per WARM_VIEWS entry, every warm
  // pane hidden while the route is a match, and the Maps directory's and the
  // Zone sets editor's stubs each mounting exactly once); the rest of the gap
  // is drift other waves left unpinned, so 131 is an observation, not 97 + 4.
  // analysis-primitives is NEW at 118 (2026-12-11, the Analysis primitives
  // container): the driver moved OUT of settings.dom.mjs with the Analysis
  // rules panel it pins — sections A, B, C, D, F, N, N2, N2b, N2c and N3
  // re-pointed at views/AnalysisPrimitives.svelte (the zone set editor
  // behind the Zones sub-tab is stubbed there; zone-sets.dom.mjs still
  // drives the real one) — plus the new section T (the sub-tabs: ?tab=
  // selects them, an absent or unknown ?tab= falls back to Zones, the
  // child mounts embedded, and a click writes ?tab= back with ?map/?set
  // intact). Measured by a plain run (ALL PASS, 118 ok lines).
  // analysis-primitives: +6 (2026-12-11, the top-level-tab nits) and +3 (2026-12-11,
  // the sub-tab destroy path) — the two waves merged, so the row is the combined count.
  // The nits: section F gained the header NOTE (the `p.muted …-head-note` line the other
  // top-level tabs carry: the element and its position, its catalog text, and
  // the source spelling across Builder/ReportsBuilder/ComponentBuilder/
  // SqlConsole) ×3, and section T the strip ELEMENT (div.tabs[role=tablist] of
  // .tab buttons, never the .subtabs strip; the source pin that
  // PlayerProfile/MatchTabs spell their first-level strip the same way; and
  // the arrow-key contract the element switch kept) ×3.
  // The destroy path: section T also pins the new contract — BOTH sub-tabs stay mounted
  // and the inactive pane is hidden (display:none), never destroyed (the `{#if}` this
  // replaced killed the zone editor — and every unsaved edit in it — on a sub-tab click),
  // plus the round trip: an editor holding unsaved text survives zones → rules → zones as
  // the SAME instance. The three mutually-exclusive-children checks were rewritten
  // deliberately for the audit's finding; do not flip them back.
  'analysis-primitives.dom.mjs': 132, // +5 (2026-12-21, Parameters regrouping): the field-help popover block (the About button count, closed-by-default, open/anchor, Escape close + focus return); plain run ALL PASS, 132 ok lines
  // app-dock 131 → 131 (2026-12-11, the Analysis primitives rename): the
  // folder's POWER_ORDER/label/route pins and the warm-set pin now name
  // the container view (App mounts AnalysisPrimitives, not ZoneSetEditor),
  // and the stub list gained it; the executed count is unchanged, so this
  // is a re-measurement, not a delta.
  // app-dock 131 → 133 (2026-12-11, the Maps/Profiles header `?`): +2 — the
  // warm-set section gained the two openDocs wiring pins (App hands each of
  // those two views the handler its HelpButton calls; the view stubs now record
  // the App-passed props, so a missing prop fails instead of a dead button).
  // Measured by a plain run (ALL PASS, 133 ok lines).
  // app-dock 133 → 135 (2026-12-14, the metric spool + the bottom-left
  // pill): +2 the two spool pins in section I (a metric burst alone stays
  // hidden inside the 2 s window; past it the pill shows the steady
  // indeterminate "computing" chip with no figure). The section's Q3
  // example moved from metric-progress to a wrapped scan source (metric
  // work is spooled now — same check count) and the two style.css pins
  // rewrote in place for the corner default + the visible-keep-alive →
  // bottom-left step-aside (same check count).
  'app-dock.dom.mjs': 135,
  // builder 72 → 95 (2026-11-14, metrics UI-A + B): UI-A rewrote the
  // filter/editor sections (72 → 91 with section J at its base 16) and
  // UI-B reworked section J 16 → 20 (pins-only list, help line + empty
  // state, grabber drag) — combined 91 − 16 + 20 = 95.
  // builder 95 → 99 (2026-11-14, metrics list-filter multi-select): the
  // three toggle-button lines became ONE Filters trigger + Popover
  // checkbox panel. Section A reworked 7 → 11 (the trigger replaces the
  // lines, opens the panel, pins the defaults — Built-in unchecked,
  // rest checked — and the three labelled groups, then closes it both
  // by click and by Escape); B/C/G/H kept their check counts and only
  // swapped toggle flips for checkbox flips; D/E/F/I/J untouched.
  // builder 99 → 107 (2026-11-14, the Type group = the format filter):
  // +1 section A (all six Type boxes checked by default beside the
  // twelve-box/four-group panel pin), +4 section C (the canonical
  // subset word per flip — Auto off, "auto,percent", all-off → "none",
  // restore), +3 section G (format composing with origin and the search
  // in ONE call, plus the restore); B/H kept their counts and only
  // gained the format arg slot / the twelve-check restore pins;
  // D/E/F/I/J untouched.
  // builder 107 → 111 (2026-11-15, built-in read-only inputs + the
  // two-row form): +4 section D — the three text inputs and the two
  // textareas are readonly (never disabled, so selection/copy stays
  // live), the three selects are disabled, and a loaded user metric
  // lifts every gate again. The row reorder (Denominator before
  // Format) moves no check: fields are addressed by id.
  // builder 111 → 112 (2026-11-15, row-order pin): +1 section D — the
  // eight #bld-* fields in DOM order deep-equal the two fixed rows
  // (Name/Title/Short · Scope/Denominator/Format, then Doc/Expression),
  // so the owner's row ruling is mechanical. The stray ">" text nodes
  // beside the two read-only chips were deleted the same day — the
  // chip assertions read the <span> only, so they moved no count.
  // builder 112 → 111 (2026-11-15, metric-reorder): −1 section J — the
  // handle-driven DnD check died with the drag path (rows are no longer
  // draggable and carry no grip); the grabber pin was rewritten IN PLACE
  // as the "no drag source anywhere" pin, which moves no count.
  // builder 111 → 118 (2026-11-15, preview N-sort — merged atop the 111
  // re-pin): +7 section E — the preview table's client-side sort (default
  // N highest-first; Value highest then lowest first by VALUE not its
  // percent text; N's first click high-first with the header marked and
  // its sample-size tooltip kept, second click low-first; a text column
  // A→Z). The stored-value stub now returns three rows for the previewed
  // metric so an ORDER is observable at all (it was single-row before).
  // builder 118 → 131 (2026-11-16, W6 metrics — N1/N2/N3/N4/N6): +13 —
  // +3 section A (N1: the rows ride one .bld-rows scroller with the
  // header/search/Filters outside it, the style-m3a calc source pin, and
  // N6's idle leg — the actions row always renders its empty validity
  // slot); +2 section D (N3: the short-name maxlength=30 and the
  // over-limit SAVE guard — its own message, no API call, no
  // truncation); +3 section F (N6 anatomy — the row is validity slot +
  // cluster, the indicator is NOT under the textarea any more, and the
  // cluster runs hint → Pin → Save with no divider); +5 section J (the
  // N2 title bar with its icon-only ✕, the Show/Hide toggle pair —
  // Name exempt, metric rows none, never the word "pin" —, the
  // hide write-through with its row-stays-listed invariant, and Reset
  // restoring the hidden Team). The pins the N4 dialog rewrite moved
  // were REWRITTEN in place and move no count: the read-only .mo-fixed
  // block died with the merged listbox (one list of fixed + pinned
  // rows), the Close lookups moved to the header aria-label, the help
  // line and the two dead empty states were re-pointed ("the fixed
  // stats are always listed"), and the move/Reset pins now carry the
  // merged sequence and the FOUR deletes. The old "nothing to order" /
  // "no profile metrics yet" checks were deleted with their dead
  // strings.
  // builder 131 → 137 (2026-11-16, W13a ordering dialog — M1/M4/M5/M6):
  // +4 section J structure pins over the component's own CSS source +
  // DOM (the N1 source-pin idiom — jsdom has no layout): the title bar
  // sits OUTSIDE .mo-body as the panel's direct child above it, the
  // panel clips (overflow:hidden) with .mo-head flex:0 0 auto and
  // mo-body THE scroll region (min-height:0 + overflow-y:auto) while
  // mo-list carries neither max-height nor overflow, the row's
  // controls ride ONE right-aligned .mo-acts cluster (margin-left:auto
  // there, gone from .mo-moves) with no title= on the eye; +2 the new
  // M6 unpin leg (both pin keys written and never metric_order_match,
  // the row gone from .mo-list at once with focus on the neighbouring
  // row, and Builder's list row AND editor Pin button flipping back
  // behind the dialog). The old "no pin anywhere" ban was REVERSED IN
  // PLACE to "the pin control exists on metric rows only" and the
  // help-line pin reworded in place for the new metricOrderNote (both
  // same slot, same count); the Show/Hide and no-drag pins kept theirs.
  // builder 137 → 146 (2026-11-16, w13c filters M7+M8 — +9 layered on
  // W13a's 137; both waves branched from the shared 131 base, sections
  // disjoint): +1 section
  // A (the Denominator group's three boxes and the Pinning pair's two
  // default to checked, beside the fifteen-box/five-group panel pin);
  // +2 section C (Reading B's subset words — every box off → "empty"
  // with the empty state, {Rounds} alone → "rounds" with the one
  // store-side row — replacing the two "denominator-less rows pass
  // everywhere" pins, whose rows-preservation legs kept their counts);
  // +4 section C's new Pinning block (Pinned-only issues NO list call
  // and renders only the pinned row, both boxes off → the empty-state
  // copy with still no call, both back on → the full window, and the
  // trade_rate pin restored for sections D–J); +2 section G (the
  // "rounds,none" subset composing with the search in ONE call, plus
  // its restore). Section C's other denominator pins re-pinned IN PLACE
  // for the subset words ("matches" → "matches,none", "none" → the
  // {None} box, both-on stays "") and section H's parting word
  // ("rounds" → "rounds,none") moved with them — same counts; the
  // twelve-box restore pins became the fifteen-box fifteenOf (same two
  // checks).
  // builder 146 → 148 (2026-11-16, W13b structured fixed labels — +2
  // layered on the post-W13c 146; W13b branched from 52c7ce7's 137):
  // +2 section J — the mono short slot shows K under the Kills row and
  // nothing under Team (never "Team Team"; a metric row carries no mono
  // slot, killing the "Assists assists" title+name doubling), and the
  // fixed rows' aria labels derive from the visible FULL name (Hide
  // Kills / Move Kills up and down, Team still Hide Team). The dNames
  // data-mo-name lists and every other section-J pin were re-pointed in
  // place (they read .mo-title/data-mo-name, which keep their shapes) —
  // same counts. Sections A–I untouched.
  // builder 148 → 148 (2026-11-16, w13d — KDA and Opening K/D leave
  // the fixed block: the count is UNCHANGED, section J was re-pointed
  // in place): the five `dNames('match')` data-mo-name lists lost
  // @KDA and @Opening K/D (ten fixed entries → eight), the row-set
  // counts 13 → 11 (8 fixed + 3 pinned metrics), the fixed/metric
  // slice boundaries 10 → 8, the eye count 9 → 7, and the ADR /
  // Plugin stat row indices re-based (10/12 → 8/10). Sections A–I
  // untouched.
  // builder 148 → 157 (2026-11-16, w19 Builder — row/editor/order
  // restructure + the 23c/23d fixes; the count is the executed ok/FAIL
  // lines): +1 section A (the row's DOM order — title text → raw mono
  // name → ⓘ on line 1, chips only on line 2), +1 section A (23d source
  // pin — the .bld-valid flexible-slot/ellipsis rule; jsdom has no
  // layout), +1 section E (the preview panel's state chip sits
  // immediately LEFT of the Preview button — 23c), +3 section D (the
  // user row's delete wears the trash glyph; the editor footer carries
  // NO delete for a loaded built-in and keeps its two slots; the compact
  // state chip rides the editor header BEFORE the built-in chip), +1
  // section D (the same footer absence for a plugin metric), +1 section
  // F (the editor delete PRECEDES Save — the N6 anatomy checks
  // themselves re-pinned in place for the three-slot user-row footer:
  // delete → validity slot → hint→Pin→Save cluster), +1 section I
  // (processing keeps the BLOCK form only — the header carries no state
  // chip while it is up). Re-pinned IN PLACE (same counts): the
  // denominator-less row now states the 'none' word in its
  // always-present chip (section A), the N6 slot indices (section F),
  // and the Order dialog's metric short slot — ADR under "ADR
  // average", none for a short-less metric (section J, item 5).
  // builder 157 → 158 (2026-11-16, w22 name-keyed pins): +1 section J —
  // the delete-scrub: deleting a PINNED user metric scrubs its NAME
  // from BOTH pin keys (the write is names-only, never an id).
  // builder 158 → 163 (2026-11-16, w25 shape pref — the NEW section K;
  // delta rebased by the lead at merge: w25 branched before w19/w22):
  // +5 — the "Scoreboard starts transposed" checkbox's placement in the
  // match section AFTER its list (and absent from the profile section),
  // its unchecked absent-pref default with the catalog label over a
  // bare-key GetPref read, the click writing ONLY
  // scoreboard_starts_transposed through SetPref, the close+reopen
  // read-back of the written value through a stateful store, and Reset
  // order leaving the shape key untouched (the checkbox stays checked).
  // Sections A–J untouched by w25.
  // builder 163 → 165 (2026-11-17, the Origin group gained the Plugin
  // box and its middle box relabelled Custom): +2 section B — the
  // "builtin,plugin" and "user" checked-set windows pin the third box's
  // subset words beside the existing "plugin"/"none" states.
  // builder 165 → 169 (2026-11-18, floor re-pin): measured by a full
  // probe run — the floor had lagged the sections the drivers gained
  // since the last re-pin.
  // builder 169 → 116 (2026-11-21, C5e ruling 33): the Order dialog section
  // (J), the unpin and Economy placement section (L) and the Pinning filter
  // section left with pinning; the measured run executes 116 checks.
  // 116 → 122 (2026-11-21, C5h ruling 44): a builtin metric's expression is
  // edited in place; section D pins the edit, the refused edit, the restore.
  // 122 → 125 (2026-11-21, ruling 50): an edited metric wears the Edited chip
  // in the list; section D pins the chip on save, its absence on the shipped
  // and user rows, and its removal on restore.
  // 125 → 113 (2026-11-21, ruling 51): scope and subject leave the
  // metrics. The Scope and Subject filter groups, the Subject and Scope
  // selects, and the Subject round trip (section D2) are gone; the origin and
  // type groups and the rest of the Builder are pinned as before.
  // 113 → 148 (2026-12-11, a document switch asks before discarding
  // unsaved edits): +1 section D (New with unsaved edits opens the
  // ConfirmDialog first; only the confirm resets the editor), +6 the new
  // section R (a fresh editor reads clean and switches with no prompt, a
  // dirty one opens the prompt and switches nothing, cancel keeps the
  // document and its edits, a confirmed switch proceeds and the edits are
  // gone, and clicking the metric already open never prompts). The old
  // floor was also low: the base driver already executed 141 checks.
  // 148 (2026-12-11, the New button exempt from the switch guard): the
  // section D New pin inverted — with unsaved edits, New switches
  // immediately with no dialog instead of asking first. The check count
  // is unchanged (the pin was replaced in place).
  // 148 → 150 (2026-12-13, the preview's behind indicator): +2 section I
  // (the preview toolbar shows the pending dot for a behind metric and no
  // state chip; the list row of the same metric still draws no chip —
  // owner ruling 10 covers the preview only).
  // 150 → 157 (2026-12-14, direction as a user-editable field): +7 — the
  // three catalog options in the select, the loaded stored side, the
  // payload carrying a CHANGED side, the payload carrying an UNTOUCHED
  // one (no empty overwrite) with the reload showing the stored value
  // again, the section leaving the document as it found it (section F),
  // and the style-m3a.css source pin for Doc spanning the Format +
  // Direction rows with its textarea grown into them (section M, jsdom
  // has no layout).
  'builder.dom.mjs': 157,
  // builtins-snapshot 53 (2026-12-11, opt-in): a mount smoke over every built-in
  // registry component (27 ids through the real ComponentFrame). The driver had
  // no EXPECTED entry; 53 is the executed-check count measured by a plain run
  // and re-checked at 53 under `node --test` (the liveness probe's mode) — both
  // modes agree.
  'builtins-snapshot.dom.mjs': 53,
  // combat 75 → 86: +2 section J (the KAST
  // cell renders the metric value; the dialog header reads it — the
  // client-side fallback's 100% would disagree with the stored 50%),
  // +2 section L (a dead backend now surfaces the metric-slot alert too
  // — two dismissals), +7 the new section M (header positions, the
  // default KAST-metric order, value/dash cells, the behind chip).
  // combat 86 → 87 (2026-11-14, inferred W2b): +1 section M (the two
  // W2b slots — Untraded deaths / Missed trades — render their metric
  // values, a stored 0 and the honest dash); the behind check widened in
  // place to all five slots (no count change).
  // combat 87 → 88 (2026-11-15, C11 kill tag kind toggles): +1 section
  // A (fresh mount = all four kind toggles off — aria-pressed="false",
  // no .active — with every row shown: all-off = no filter, the lead
  // ruling made mechanical); sections D/E/I re-pinned in place for the
  // OR union and the removed "all" button (labels exactly the four
  // kinds; both-on shows the row once; deselect-all → all rows;
  // opening-only empties; untraded ADDED keeps the traded row) — those
  // kept their check counts.
  // combat 88 → 95 (2026-11-16, matchview V7 — round scope + RD cells):
  // +6 the NEW section N (the Kill tags round selector exists, its
  // options are "All rounds" + the canonical `RD<n> | <ct>-<t>` labels,
  // the default is All rounds with every row showing, picking round 6
  // narrows to its kill and reads back, All rounds restores, and the
  // Clutches card carries no selector — owner answer Q2), +1 section J
  // (the KAST dialog carries no round filter: its grid has no select and
  // the view's only selector is the Kill tags one). Sections A/B/D
  // re-pinned IN PLACE for the bare round numbers under the new 'RD'
  // heading ('RD7' → '7', same check counts); the KAST `RD{n}` labels
  // KEEP (V7 does not touch the grid) and the kind-toggle row shape
  // survives untouched.
  // combat 95 → 96 (2026-11-16, W17 G5-20 — the Kill tags round
  // scope becomes the sanctioned TokenSelect MULTI-select): section N
  // re-pinned to SET semantics, 6 → 7 checks — the token field carries
  // aria-label 'Round' with no visible label left behind, its
  // suggestions are the canonical RD | score labels with NO "All rounds"
  // row (the empty set IS all rounds), the default empty set shows
  // every row, picking RD6 narrows to its kill with the chip reading
  // back, adding RD7 ORs both rounds in (two chips), removing both
  // chips returns every row, and the Clutches card carries no round
  // control (no .tk). Section J re-pinned IN PLACE, same count: the
  // view now carries NO <select> at all (0, was 1 — the round control
  // left the select vocabulary) while #comb-round-filter stays.
  // combat 96 → 84 (2026-11-16, W24 — the Combat stats panel and its
  // KAST drill-down dialog are gone): −12. Section M's eight metric-
  // column checks died with the panel and are replaced by +1 the
  // retired-read counter pin (a fresh mount calls NONE of getCombatStats
  // / getPlayerRounds / listMetrics / getMetricValuesForMatch /
  // getMetricComputeState / subscribeMetricProgress / onMetricDone, and
  // no Combat stats section renders — the stub counts while the window
  // is armed). Section J's five KAST-dialog legs became +1 absence pin
  // (no Combat stats section, exactly two panels, no .comb-kast-btn
  // trigger and no .comb-kast-grid anywhere). Section L 7 → 6: the
  // metric-slot dismiss check died with the second alert (one alert now
  // surfaces and dismisses), "panels around the failure" re-pinned 3 →
  // 2, and the "no false empty claim" check inverted IN PLACE to "the
  // retired section never renders beside the error". Section K kept its
  // 3 checks, re-pinned in place (both panels after the fetch; the
  // mid-load leg reads "no panel heading" instead of the retired
  // empty-state copy). Sections A–I and N untouched; the base fixtures
  // stats/listMetrics/metricValues/metricStates and the Dialog/SortTh
  // component compiles were dropped as dead.
  // combat re-pinned in place, SAME count 84 (2026-11-18, Match view
  // round dropdown + clutches title): section N became the round
  // <select> (7 checks — the visible "Round" field label, the
  // "All rounds" + canonical RD | score options, default round 1's own
  // row, All rounds / round 6 / round 1 round-trip, Clutches none); B
  // and G each re-pinned 1 → 1 for the clutches title chip's removal
  // (absence pins). TokenSelect/Popover compiles dropped as dead.
  // combat 84 → 88 (2026-11-18, the Combat kind filter became a
  // multi-select dropdown): +3 section A (the dropdown's chrome — a
  // "Kind" field label over a trigger with NO toggle buttons left, the
  // closed state reading "All kinds" at the none-checked default with
  // the panel shut, the panel offering one UNchecked box per kind, and
  // Escape closing it with focus back on the trigger), +1 section D
  // (all four boxes checked = the same every-row filter as none
  // checked, closed state still "All kinds"). Sections D/E/I re-pinned
  // IN PLACE for the checkbox selection (OR union over checked boxes,
  // uncheck-all → every row + "All kinds", opening-only empties, the
  // traded box offered, untraded ADDED keeps the traded row) — same
  // counts there. Popover compiles again (the dropdown's anchor).
  // 2026-12-11 (panel titles + card-pile chrome) floor re-pin — seven drivers: combat,
  // heatmap-layer, profiles, match-heatmaps, match-panels, match-tabs, profile-panels.
  // Every number was measured by a plain run of its driver (executed ok/FAIL lines under
  // countChecks). Six had lagged their driver (match-heatmaps already matched at 55), and
  // this change moved two of them (match-tabs +2 frame-chrome pins, heatmap-layer +1
  // legend-gate pin; the title removals re-pointed checks in place and changed no count).
  // combat 105 → 107 (2026-12-11, the kill-tag zone columns): +2 — the two plain-text zone
  // cells between the names and the distance (stored labels, no chip) and the dash pair for
  // a kill with no linkage; the header-order, distance-index and colspan pins re-based in
  // place (same counts).
  // combat 107 → 111 (2026-12-12, the kill-tag zone epoch): +4 — section P (the stored
  // labels on mount, a plain re-render reading nothing, the zone-set write re-running the
  // read, the re-read row carrying the active set's labels).
  // combat 111 → 114 (2026-12-13, the kill-tag behind flag): +3 — section Q (the behind
  // read's pending dot beside the table, a current read drawing no marker, the dot keeping
  // every row on the table).
  'combat.dom.mjs': 114,
  'confirm-dialog.dom.mjs': 20,
  // docs (documentation popup, 2026-11-14): NEW at 41 — section A (the
  // sidebar Help button's chrome/position/never-active pins, the sheet
  // opening at the guide top with the full TOC and no switcher yet, the
  // Close leg + focus return), B (the Builder `?` deep target: header
  // position, aria-current on metric-language, the composed anchor +
  // scrollTop formula, the Builder still mounted), C (Escape and bare-
  // backdrop dismissal, each with focus return), D (TOC navigation,
  // Back to top, the repeated-openDocs token re-target), E (placeholder
  // sections carry ONLY the coming-soon note; the metric chapter is
  // real prose), F (four rendered-text accuracy pins from the manual)
  // and G (a live-registered second manual flips the switcher and swaps
  // the TOC/body — run last so it cannot leak into earlier pins).
  // docs 41 → 46 (2026-11-14, user-manual content onboarding + the W1
  // manual reconciliation): A/D re-pinned in place (26 TOC entries,
  // Introduction leads — same check counts), E became the no-placeholder
  // reality (4 checks: registry flags+blocks, rendered bodies without
  // the note, the sources section's NEW count-free opener, the
  // metric-language intro) for E's old 3, F +3 (guide accuracy pins:
  // importing demos' originals-untouched promise, the Library's honest
  // dash, the SQL console's read-only construction), G +1 (the
  // placeholder render path moved here — the guide no longer ships one).
  // docs 46 → 60 (2026-11-14, docs popup UX wave): +3 section A (the
  // near-fullscreen geometry as computed styles — centred backdrop with
  // its uniform 16px margin, panel = viewport − 2×16px, no modal cap —
  // plus the header order title → search input → Close), +2 section C
  // (the search input's Escape contract: a non-empty query clears
  // first, the next Escape closes), +3 section D (the two Back-to-top
  // pins died with the button; +5 scroll-spy pins — goTo agreement, a
  // manual scroll → .active/aria-current, the threshold holding the
  // previous section, the handover, the bottom-of-doc rule — driven by
  // dispatched scroll events over a 500px-per-section offsetTop model),
  // +6 the NEW section G (TOC-only search: case-insensitive title
  // match, body untouched, transient-state pin, rendered-text-only
  // match, the catalog no-match line, clearing restores), old G
  // re-lettered H with its check count unchanged.
  // docs 60 → 69 (2026-11-14, N3+N4 manual wave): +9 the NEW section H
  // (the two-tier contents list — the ONE subsection toggle on the
  // metric-language row with its default-expanded + catalog-label pins,
  // fold → 13 entries + aria-expanded false, unfold → 26, the dual
  // highlight on a current MINOR (.active + aria-current vs the major's
  // parent-active, exactly one aria-current) and on a current MAJOR
  // (no .parent-active anywhere), a query expanding a FOLDED chapter so
  // its marked match stays listed, the fold state surviving the query,
  // <mark> in a TOC label AND a body section heading with byte-identical
  // text, clearing removing every mark); the second-manual section
  // re-lettered H → I with its 4 checks unchanged.
  // docs 69 → 72 (2026-11-15, manual-search body highlighting): +3
  // section G (the content-only needle now marks the BODY prose, not
  // just the TOC — every <mark> in .doc-body carrying the exact needle
  // inside the importing-demos paragraph, that paragraph's textContent
  // byte-identical to its unmarked render, and the clear removing every
  // body mark); every existing G/H check untouched.
  // docs 72 → 75 (2026-11-15, C4 guide tier headers + separators): +3
  // section H — the body-side tier styling: both declared heading sizes
  // as rendered (majors 1.5rem, minors 1.15rem), the separator rule's
  // `:not(:first-child)` exemption with its 1px var(--divider)
  // border-top, and the `parent` criterion reaching the DOM (classes +
  // the injected rule matching a non-first major only, its 14px/12px
  // gap computing there — jsdom cannot compute a var()-coloured
  // border-top shorthand, so the border is pinned as source + selector
  // match, never as a computed width).
  // docs 75 → 83 (2026-11-16, M1 manual search — match stepping): +8 —
  // section A's header-order pin now also covers NO match-stepper
  // buttons under an empty query (+1); section G +7 — the
  // zero-body-match leg (both stepper buttons DISABLED with Enter still
  // keeping the sheet open), the 5-child header order under a needle
  // (h1 | prev | next | input | close with the catalog title/aria-label
  // pairs and the chevron glyphs), Enter stepping to the next mark
  // (sheet open, focus on the input, the offsetTop − 8 scroll and the
  // step's section taking the TOC highlight), Shift+Enter stepping back,
  // wrapping at BOTH ends over the offsetTop model, and the buttons
  // stepping with focus returned to the input. Section C's Escape
  // contract untouched.
  // docs 83 → 29 (2026-12-11, floor re-pin): the floor had drifted ABOVE the
  // driver — the harness shed checks since the 2026-11-16 pin. Measured at 29
  // by a plain run of the driver and re-checked at 29 under `node --test` (the
  // liveness probe's mode); both modes agree.
  // docs 29 → 44 (2026-12-11, guide tabs — the guide split into one document
  // per tab): section A re-pinned over the TAB STRIP (one button per tab in
  // order, the active button, the open tab's title in the header, a strip
  // click switching the tab's contents, and the Overview tab's own list/body/
  // first-section pins) in place of the single-TOC pins, +3; section C became
  // the OWNING-TAB navigation pin (a requested section switching to its tab —
  // `reports` → Match, the Builder `?` target `metric-language` → the Metric
  // builder tab — a same-tab re-target with its scroll, an unknown id landing
  // at the Overview top), +2; section D gained the no-advance pin (a needle
  // the open tab matches starts in that tab); section E became the CROSS-TAB
  // cursor (the pinned three-tab needle pattern, the query-advance into the
  // first matching tab, boundary steps skipping the empty tabs in both
  // directions, the wraps at both ends, a BACKWARD step landing on the
  // previous tab's LAST mark, and the within-tab mark scroll); section H
  // re-pointed at the Component builder TAB (only the open tab renders, so
  // the bare-id link is read from its owning tab) and gained the CROSS-TAB
  // link leg (the shipped prose links all stay inside their own tab, so the
  // driver composes one bare id naming another tab's section and pins that
  // it switches to the owning tab — goTo's global path; the block is
  // restored after the click). Measured at 46 by a plain run of the driver
  // (countChecks), exit 0, no FAIL/UNCAUGHT; re-checked green under
  // `node --test`.
  // docs 46 → 52 (2026-12-12, the guide strip on the canonical tabs element): +6
  // section A — the strip re-pointed at `div.tabs[role=tablist]` + `.tab`
  // (chrome-only: the content is not a tabpanel, per the owner): the tablist
  // element itself (the .tabs class + its aria-label), every strip item a
  // role=tab BUTTON with no `.doc-switch` leftover anywhere, exactly the
  // active tab wearing aria-selected, the roving tabindex (active 0, the rest
  // −1), and the two arrow-key legs (the strip's roving keyboard moving the
  // selection right and back). Measured at 52 by a plain run of the driver
  // (countChecks), exit 0, no FAIL/UNCAUGHT.
  'docs.dom.mjs': 52,
  // econ-tables 107 → 108: −3 the KAST%
  // error-dismissal sub-checks (combatError died with the KAST% metric
  // column), +4 the new section K (fixed block first, the four
  // converted metric columns after it, the m5-mth cap scope, the
  // fmtMetric cell values).
  // econ-tables 108 → 116 (2026-11-14, inferred-conversion W2a): section
  // K re-pinned for the twelve-column swap (+8: the Opening K/D
  // metric-composed pair both ways, the expand toggle, the expanded
  // row's fixed metric slots raw-vs-metric + tooltips + raw survivors,
  // the roster triple's metric A half both ways).
  // econ-tables 122 → 124 (2026-11-15, round-view C6 — merged atop the
  // 122 re-pin): section C2's round-level chip pins became per-SIDE pins
  // (two chips per round from getEconomy — the CT/T pair split the old
  // one-chip checks, +1 the side-label pin; the `—`/unknown/tooltip pins
  // re-pointed in place), I(c)'s failure source re-pointed to getEconomy.
  // econ-tables 124 → 127 (2026-11-15, help-buttons — merged atop the
  // 124 re-pin): +3 section H (the header `?` is the Match header's last
  // element right of the .spacer with the shared labels + glyph, then the
  // per-tab walk — every one of the nine tabs' `?` opens its OWN guide
  // section, and the walk fires exactly one openDocs call per tab).
  // econ-tables 127 → 121 (2026-11-15, no-expand C13 — merged atop the
  // 127 re-pin): −4 section K (the expand toggle and the expanded row's
  // three panel checks died with the row expansion; the fixed-block/
  // metric index offsets re-based onto the chevron-free first column),
  // −2 section L (the chevron-cell and chevron-button pins deleted; the
  // name cell, the header and the hover twin re-pinned to the ONE frozen
  // column at left 0).
  // econ-tables 121 → 145 (2026-11-15, transpose C14): +24 the NEW section
  // M over a ≥3-player fixture — the sort chain accumulating (the seed
  // order + default kills mark, a DMG sort, a second sort folding with
  // the prior order as the tiebreak inside a death tie, the single-mark
  // rule, the fully-tied MVPs key moving nothing), the transpose button
  // riding the Name header's children slot in BOTH shapes, the transposed
  // structure (player columns in retained order, the eight stat rows in
  // column order, plain row headers with no sort button, the same cell
  // renderers incl. the Opening K/D compound, the profile link + side
  // chip on the player headers, no row-click → replay), the three
  // scoreboard.transposed CSS-text pins, the round trip (order kept,
  // zero marks — the owner's kills example included), and the pinned-
  // metric stat rows (sequence, stored value, state chip). Section K's
  // fixed-block pin dropped 'Rnds' in place (the column left SCORE_COLS).
  // econ-tables 145 → 149 (2026-11-16, matchview V1–V5): −10 — section
  // C2's per-side Class-chip pins (8) died with the Rounds tab's Class
  // column, and section I(c)'s classError dismissal pair (2) with the
  // getEconomy read behind it; +14 — +2 section A (the far-left watch
  // column with its sr-only header, and the row ▶ stamping tick +
  // round-span loop + the Rounds-tab back origin in ONE navigation, so
  // the button never also opens the round page), +5 section D (the
  // buy-types watch column, its ▶'s Economy back origin, the RD cell's
  // ?back= stamp, the five-pip Loss stacks filled 1/2 in the side
  // colours, the dollar amounts kept in the titles), +1 section E (the
  // open why row spans all nine columns), +2 section F (the curve hit
  // rect AND the winner-strip button both carry ?back=match/3/economy —
  // the Overview-fallback fix), +4 section M (the arrow-swap glyph, the
  // sb-name wrapper with the chip as its following sibling, the
  // stylesheet's display:block pin, and the bare-name shape's own
  // mount). Column-index pins re-based IN PLACE for the new far-left
  // column (roundOf/children[2], chipFor nth-child(4), winnerChips 3)
  // and the RD-column checks kept their counts.
  // econ-tables 149 → 150 (2026-11-16, W6 metrics — N4 wire-through):
  // +1 section K — a stored metric_hidden_match=['@K'] drops exactly the
  // K column while the other nine fixed stats and every metric keep
  // their place (the fixed-leads default above stays the absent-key
  // pin; the harness's services stub grew a function-valued read so ONE
  // getPref can answer per-key — plain value fixtures behave as before).
  // econ-tables 150 → 150 (2026-11-16, w13d — KDA and Opening K/D
  // convert: the count is UNCHANGED, the pins were re-pointed in
  // place): section K re-pinned for the fourteen-column swap — the
  // fixed block drops KDA and Opening K/D (ten → eight headers), the
  // converted tail gains KDA, Open K and Open D (twelve → fourteen,
  // m5-mth cap count with it), the two compound-cell checks became the
  // Open K / Open D metric-column checks (same two slots: the numbers
  // 12/9 and the covered-player dash with its state title), and the
  // N4 hidden-K slice re-based onto the seven visible fixed stats.
  // Section M re-pinned in place: six stat rows instead of eight, the
  // transposed renderer pin lost its Opening K/D leg, the
  // pinned-metric row list dropped the two retired keys, and the
  // sb3/sbMixed fixtures dropped their dead `kda` fields. Sections
  // A–J untouched (J's static 'K' header is still there).
  // econ-tables 150 → 153 (2026-11-16, w25 shape pref — the NEW section
  // N): +3 — pref ON + fresh registry opens the scoreboard TRANSPOSED
  // with no click (aria-pressed "true", the bare-key pref read counted),
  // a session RECORD wins over the pref (flipped to player rows, remount
  // with the pref still ON stays player rows — with a second pref read
  // proving the seed path ran), and pref absent + fresh registry stays
  // player rows (the default is off). Section N resetViewState()s FIRST
  // (this driver's registry was never reset and section M left the shape
  // ON); sections A–M untouched.
  // econ-tables re-pinned 153 → 175 (2026-11-17, import-warnings render
  // cap): +5 mine — section Q pins the panel's bounded <li> count over
  // a caller-passed flood, the honest "and {n} more" remainder line, the
  // under-cap full-list/no-line case, and the untouched Loading leg
  // while the capped fetch is in flight (the floor had also lagged the
  // driver's real count — 170 executed at base — so the pin is now the
  // true count). Lead reconciles if a parallel wave re-pins this line.
  // econ-tables 175 → 189 (2026-11-18, floor re-pin): measured by a full
  // probe run — the floor had lagged the sections the drivers gained
  // since the last re-pin.
  // econ-tables 189 → 198 (2026-11-18, Match view per-round table): +7
  // section D (the Rounds panel title, the Equip → CT Deaths / T Deaths
  // header swap, no inferred chip inside the table, the footer gone, the
  // hand-computed round-1 and round-13 death cells and their shared
  // header hover) and +2 the new section S (no per-round player rows →
  // both death cells dash, never 0).
  // econ-tables 198 → 106 (2026-11-21, C5c follow-up): the C5c rewrite
  // deleted the Economy view these sections drove (its panels now run in
  // econ-util-panels.dom.mjs); the measured count is the pin.
  // econ-tables 105 → 128 (2026-12-08, econ rounds team columns): +23 — the team-keyed
  // columns (the Alpha/Beta headers, the halftime side chips, the team-keyed deaths and pips),
  // the two-line loadouts and the team-named gear columns.
  // econ-tables 128 → 140 (2026-12-11, sub-tab persistence): +3 section U — the stale
  // routeSub window (the seeded Round events pick, Economy's own URL sub, and the tab
  // click keeping the remembered Rounds pick instead of recording the old route's sub).
  // The rest of the gap is drift other waves left unpinned since the 2026-12-08 measure,
  // so 140 is a measured observation, not 128 + 3.
  // econ-tables 140 → 148 (2026-12-14, the gear warm): +7 section V — every round's
  // gear reads in the background one the adaptive warm gap step apart with NO row
  // expanded (checked mid-warm and after the walk), each round read exactly once,
  // the paced gaps (adaptive, lib/warm.js), and a warmed row opening at once with no second read.
  // Measured by a plain run of the driver (countChecks): 148 ok lines, exit 0, no
  // FAIL/UNCAUGHT.
  // econ-tables 148 → 153 (2026-12-22, the Match tab's plain return): +5 section W — a fresh
  // open starts on Overview, a route naming a tab shows it, a leave (routeTab empty) keeps the
  // tab, a deep link wins, and a plain return restores the tab left on. Measured by a plain
  // run (countChecks): 153 ok lines, exit 0, no FAIL/UNCAUGHT.
  'econ-tables.dom.mjs': 153,
  // error-banner 7 (2026-12-11, opt-in): the ErrorBanner contract panels rely on
  // (Retry button after the text when onretry is given — one call on click — no
  // button without it, role="alert" text). The driver had no EXPECTED entry; 7 is
  // the measured count by a plain run, re-checked at 7 under `node --test`.
  'error-banner.dom.mjs': 7,
  // heat-events-preview 29 → 31 (2026-12-11, the match-standard columns): +2 —
  // the map cell is the map page link (its tooltip names the map) and the head
  // row pins the leading Match | Map | Imported columns; the row-shape pins
  // widened in place (the score line, map link and import date cells).
  // heat-events-preview 31 → 38 (2026-12-12, the killer/victim split): +7 —
  // the head row and the row shape re-pin to the ten columns (Killer, Victim,
  // Killer zone, Victim zone), both party cells keep their CT/T chip, each zone
  // cell reads its own stored zone beside its stored point (the dash for an
  // unknown linkage, the victim's kept when only the killer's is missing), and
  // a death-shaped row with no recorded killer draws the dash with no chip.
  'heat-events-preview.dom.mjs': 38,
  // heatmap-layer 49 → 71 (2026-11-15, heatmap drag area-select): +22 in
  // the new section O — the rubber-band gesture's two shapes: the overlay
  // while held (presence + CSS-px geometry) with nothing emitted until the
  // release, the clipped world box + anchor value on release, the sub-
  // threshold nudge drawing no box and emitting the old cell, the inclusive
  // 4px boundary taking the region path, the canvas-edge clamp, pointercancel
  // clearing without emitting, the bbox-less kind never starting a gesture,
  // the empty-intersection anchor-cell fallback (out-of-raster, missing
  // value), the straight zero-width drag reaching the raster as a line, and
  // the owner's styling ruling (solid accent, never side colours, never
  // dashed, pointer-events none) as a CSS-text pin.
  // heatmap-layer 71 → 82 (2026-11-15, heat-layout C16+C18): +11 the new
  // section P (source pins over the Heatmaps VIEW, which still has no
  // driver — the floor BUTTON group became one native #heat-floor select
  // bound to `layer` with its options from `layers` and the showLayers
  // gate intact, the .sett-seg group is gone, the content moved into the
  // single section.panel while the literal toolbar opening tag and the
  // block StatusChip still precede it, plus CSS-text pins for the height
  // cap on .heat-canvas-wrap — (100vh − 330px) × --heat-aspect, which the
  // view sets — and the three .heat-view centering rules). Sections A–O
  // untouched; N's toolbar/progress pins stay green by construction.
  // heatmap-layer 82 → 92 (2026-11-16, matchview V8 — heatmaps a–f): +10.
  // H rewrote IN PLACE for roundScoreLabel (the two round-range options
  // compose the canonical `RD<n> | <ct>-<t>` helper — same2 checks plus
  // the import pin, +1). Section N kept its count (toolbar→progress row
  // order is unchanged; only its comment notes the V8b move). The selbox
  // pins rewrote IN PLACE for V8f (white border + translucent white fill,
  // never --ct/--t/accent/dashed; pointer-events none — same 3). P gained
  // +1 the V8c absence pin (no .heat-empty row, no emptyState catalog
  // key) and its card-shape pair inverted/re-scoped in place for V8b
  // (toolbar + block progress INSIDE the single panel; order toolbar →
  // progress → legend → radar → hint with emptyAt === -1), its centering
  // pins re-pointed at the descendant `.heat-view .heat-controls`
  // combinator and the hint-only rule (same 2), and gained +4 NEW Save
  // pins (markup gated on grid && heatCanvas inside the card,
  // downloadCanvasPNG + dated heatmap-<map>-<date>.png name, the
  // onCanvas canvas bridge with no global state, the
  // `.heat-view .panel { position: relative }` + `.heat-save`
  // bottom-right positioning) plus +2 title-cased kind-label pins
  // (Presence/Damage/K/D spellings and "<Type> Thrown/Detonation", read
  // through heatKindLabel at the option site), and +2 NEW mounted checks
  // in section Q (the onCanvas bridge actually hands the view the LIVE
  // <canvas> element, exactly once — a stable callback, not one hand-off
  // per render).
  // heatmap-layer 92 → 100 (2026-11-16, W11 heatmap bbox — the pad-on-drag
  // + clip/anchor-fallback fix): +8. Section O re-pinned IN PLACE: a drag
  // now emits the DRAWN world box verbatim, tagged source 'drag' (the old
  // expectation was the raster-clipped [−40,−50]×[50,40] — now
  // [−40,−460]×[460,40]; +1 the source-tag pin), the miss block's
  // anchor-cell substitution became the honest raw rect (450..850 ×
  // −850..−450 with a missing anchor value — 3 checks → 4, +1), the
  // straight zero-width drag's clipped minY −50 → −460 in place, and the
  // sub-threshold/threshold/clamp/cancel/presence pins kept their counts
  // (the cell emission just gained its 'cell' tag inside the existing
  // check). +1 section I (the bare click is tagged source 'cell'), +1
  // section J (grid.pad is source-CONDITIONAL — only a 'cell' emission
  // expands on all four sides; a drag's applied rect is the drawn bbox,
  // and regionNote still states the applied rect), and +4 NEW section O2
  // over the real de_cache meta (pos_x −2000 / pos_y 3250 / scale 5.5): a
  // known px rect → its hand-computed world corners tagged 'drag', plus
  // the non-playable regression (a drag confined to y > 2288 never reaches
  // into playable space and IS the drawn rect — maxY ≤ drawn maxY, never
  // ±450). Sections A–H, K–Q untouched; M's onRegion signature pin
  // re-pointed at `value, source` in place.
  // heatmap-layer 100 → 101 (2026-11-16, W17 G4-19 — Generate moves to
  // the floating bottom-right cluster beside Save image): +1 the NEW
  // V8e cluster-markup pin (Generate always renders OUT of the toolbar,
  // the gated Save sits to its LEFT, both inside the card); the
  // positioning CSS pin re-pinned IN PLACE (.heat-float now carries the
  // `position: absolute; right: 12px; bottom: 10px` park and .heat-save
  // keeps only the opaque member styling — the old .heat-save park is
  // pinned ABSENT). Sections A–O, Q untouched; N's toolbar/progress and
  // busy-label pins stay green by construction (the label expression
  // moved with the button, unchanged).
  // heatmap-layer 101 → 115 (2026-12-11, floor re-pin; +1 the legend-gate pin)
  // heatmap-layer 116 → 123 (2026-12-11, pan/zoom wiring: +7 section T — the wheel
  // is preventDefault-ed and the draw scales 1.15 about the cursor, the middle-drag
  // translates the draw, the selbox stays screen-space, the left-drag drill emits
  // the composed world box (and NOT the unzoomed one), and pan/zoom emit no region
  // and reload no image)
  // heatmap-layer 123 → 124 (2026-12-11, the positioning batch): +1 — the
  // pre-generate drill-affordance pin: before any raster, even a drillable kind
  // (kills) shows neither the "Drag a box" title nor the stylesheet crosshair,
  // because a drag there lands no region at all.
  // heatmap-layer 124 → 128 (2026-12-11, the pan bound + the overlay resolution
  // cap): +4 — section T's two middle-drag pins (a large drag stops at the pan
  // bound — radarview clampPan — and the drawn image still overlaps the backing
  // store at it) and section U's two overlay pins (below the cap the render is
  // the uncapped zoomed size; at deep zoom it stays within K = 4× the backing
  // store's pixels and the cap demonstrably engaged — a full-radar raster
  // fixture, since the default 63 px grid never binds below z 8).
  // heatmap-layer 128 → 135 (2026-12-12, the legend top-right overlay): +7 —
  // section V: the legend rides HeatmapLayer's children INSIDE
  // .heat-canvas-wrap (mounted), the wrap is its parent and positioning
  // context, the drawn view demonstrably moves under it while the legend's
  // element/style/outerHTML/rect/DOM position stay byte-identical across a
  // wheel zoom + middle-drag pan (the owner's requirement), the CSS text pins
  // (wrap position: relative; legend absolute + top + right, neither rule
  // carries a transform) and the source pin (the card's HeatmapLayer children
  // block carries no pz/transform). P's order/gate pins were RE-POINTED in
  // place (the legend markup now follows <HeatmapLayer>, the grid gate moved
  // inside the children block) and CR-072's legend-centering half became an
  // absence pin (.heat-view .heat-legend rule gone) — same count there.
  'heatmap-layer.dom.mjs': 134,
  // library 167 → 169 (2026-11-15, library-side-color): the score cells
  // and the matchup names were RE-PINNED to the START-side colour rule
  // (owner ruling: BOTH W and L are keyed to the side each team started
  // on, superseding the W cell's end-side rule) — +1 the section B
  // matchup-name colour pin, +1 the section K pin over both rendered
  // rows (their fixtures now carry an ODD side-switch count).
  // library 169 → 171 (2026-11-15, help-buttons): +2 section A (the
  // header `?` is the header's last element right of the .spacer with
  // the shared labels + glyph, and clicking it fires openDocs once with
  // the `library` section id and navigates nowhere).
  // library 171 → 173 (2026-11-15, library-fit C15 — merged atop the 171
  // re-pin; the imported-demos table trailing off the window's right
  // edge): +2 section J width-fit trim pins — both library tables carry
  // the lib-table class, and style.css trims their horizontal cell
  // padding in a rule scoped to that class (the demo-name cap 260px →
  // 170px is an in-place value re-pin; both min-width reservation pins
  // untouched).
  // library 173 → 181 (2026-11-16, map logos W4): +8 section Q — the Map
  // column's logo renders before the map text with alt="" (textContent
  // byte-identical), the logo-less map stays text-only, style.css pins
  // the fixed .lib-map-icon size, and a manifest that never arrives
  // leaves the cell exactly as it was.
  // library 181 → 182 (2026-11-16, R2 L2 — the Clear button moved to the
  // LEFT of the filter row): +1 section A — the order pin (Clear is the
  // first element of .lib-filters and precedes the map input in document
  // order). The L1 placeholder re-pin ('Filter by map...') rewrote the
  // existing hint check IN PLACE and moved no count.
  // library 182 → 186 (2026-11-16, library-buttons N8 + N9 — the Library's
  // header and row-action buttons became icon-only codicon buttons):
  // +2 section A (N8-2: the .lib-filters clear button renders
  // codicon-clear-all with aria-label "Clear filters" and its own title;
  // N8-1: the import-dirs card's rescan button renders codicon-refresh
  // with aria-label "Refresh" and its own title — both keep their visible
  // word as the aria-label so the guide's Clear-filters/Refresh claims
  // stay true), +1 section B (N9: every row-action button carries an
  // aria-label, a title and one decorative glyph and renders no visible
  // text), +1 section I (N9's destructive-family pin: Delete = .btn.danger
  // + codicon-trash, Free copy = codicon-discard with NO danger class,
  // Re-parse neutral + codicon-sync). Eight textContent row-button pins
  // (six in section F, the two order pins in section I) were re-pinned
  // IN PLACE to aria-label, and the section-I freeCopyBtn/deleteBtn
  // finders were re-pointed — count unchanged; the td.row-actions
  // min-width kept its `calc(` form (value re-derived 11rem + 90px →
  // 3rem + 88px for glyph-only buttons, comment rewritten with it).
  // library 186 → 187 (2026-11-16, W17 G4-17): +1 the header Import…
  // icon pin — the file-add codicon LEADS the label (text pins
  // unaffected: textContent.trim() still reads "Import…").
  // library 187 → 200 (2026-11-17, import-dirs row transfer + problems
  // dismiss): +13 — the scan-table flip's three pins were RE-PINNED in
  // place (a queued file is now ABSENT from the dir table — never on
  // both tables — the listed row keeps the plain "not imported" chip
  // and Import + Delete; count unchanged), +8 the transfer block (Import
  // click removes the row while the enqueue is held open, no rescan
  // involved, the synthetic row lands above and the row stays out, and
  // a rejected enqueue restores the row with the error banner), +5 the
  // problems-panel dismiss block (failed job lists on the panel but the
  // pure dequeue never does, the house icon-only ✕ hides it, a NEW
  // problem re-shows it, and the baseline restore). Sections A–E, G–R
  // untouched; the F fixture gained a job-less file so the dir table
  // still has a listable row.
  // library 200 → 209 (2026-11-18, floor re-pin): measured by a full
  // probe run — the floor had lagged the sections the drivers gained
  // since the last re-pin.
  // library 209 → 270 (2026-12-22, job-row section U): the measured count. Section U adds
  // three pins (a running row on a live queued stage reads parsing, the newest point shows,
  // analyze_wait keeps its label); the floor had lagged the sections added since 209.
  // library 285 → 290 (status column stacked, the reserved width as the
  // widest line): the Library's cells pin the stacked chip (.chip-stack on
  // every status cell), the no-wrap detail line, the nowrap short cells
  // (matchup, size, imported) and the ellipsised team names. Three row
  // assertions re-pinned in place to the stacked shape, no count change.
  // library 290 → 279 (copy always kept): the Free copy pins went with the button.
  'library.dom.mjs': 279,
  // map-pack-prompt 48 → 43 (2026-11-17, w29 — close-on-extract): −5.
  // The accept legs went 24 → 19: the popup's progress-display pins
  // (StatusChip block shown, the per-step details text, the family
  // emitter legs — ring/percentage/count advances) and G's
  // counts-line / no-error / auto-close trio died with the widget and
  // the success line; the new legs are close-at-Extract with every
  // family still gated in flight (plus the full-success twin), the
  // widget/label ABSENCES (no chip-block anywhere, asset-progress
  // drives nothing, no "Extracting…" label), the assets.js →
  // reportWorkError wiring pin (the aggregated failure reaches the
  // indicator) and the no-result-line absences. The busy-button /
  // Not-now / Escape / backdrop / busy-cleared pins RE-PINNED IN PLACE
  // over a reopen-mid-run (same shapes, same counts); A–E/H untouched.
  // map-pack-prompt 43 → 76 (2026-12-14, the stale-pack setup gate): the
  // floor had lagged its driver (69 checks were already executing), so this
  // is a re-pin to the measured count PLUS the new section A2 (+7): a stale
  // map pack reopens the screen with every kind present (open, work pill
  // hidden, the status reading Outdated, the same two actions, Escape and
  // backdrop still doing nothing) and the read clearing the staleness closes
  // it again (active false). Measured by a plain run (ALL PASS, 76 ok lines).
  // map-pack-prompt 76 → 152 (2026-12-28): the per-item progress list, the map
  // detail choice with its redraw, and the close rules when opened from Settings.
  // 152 → 160 (2026-12-28): the map picture choice (game radar by default, the drawn
  // one saved and back, the Update maps line).
  // 160 → 216 (2026-12-28): the CS2 data archive (Import data beside the read and Choose folder, its
  // refusal, cancel and lock), the two tabs (CS2 data and High-res radars: which opens, which is disabled
  // while a read or renders run, where the errors show, no tabs on the first start) and the finished view
  // (Done and Back; the screen stays open after a read or import; Done closes it).
  // 216 → 226 (2026-12-28): a card export or import never opens or changes the screen (only a read or
  // render does, by the run's kind from Go), and while one runs the screen is locked.
  // 226 → 233 (2026-12-28): the map row's size floor (a size no finer than its game radar, SD to 4K), and
  // the row-order check that the install is not the first row (measured: 233 ok lines).
  'map-pack-prompt.dom.mjs': 233,
  // maps 9 → 15 (2026-12-30, the Maps tab lists every extracted map): the list reads
  // ExtractedMaps too, a zero-match map is a disabled tile (D), and the directory is
  // 3 rows, so A and C count the third tile.
  // maps is NEW at 6 (2026-12-11, the Maps header `?`): the Maps directory had
  // no driver of its own (the SQL console's precedent: a view header with no
  // surface driver gets one for the shared HelpButton's mount coverage) —
  // A (the `?` is the header's last element right of the .spacer with the
  // shared labels + glyph, exactly one per header, the title and directory
  // hint intact, the rows still rendering) ×4, B (one openDocs call with the
  // `maps` section id) and C (no runtime errors). The App half of the wiring
  // is pinned in app-dock. Measured by a plain run (ALL PASS, 6 ok lines).
  // maps 6 → 9 (2026-12-11, the loading-screen tile backgrounds): +3 — the
  // new section C (each tile backgrounds ITSELF with its own loading.png and
  // no CSS filter, the extracted file ships pre-dimmed; and an assets
  // announcement repaints the tiles with a fresh `?v=` URL, because a
  // first-run extraction is what WRITES those files), with the runtime-error
  // leg re-lettered to D. Measured by a plain run (ALL PASS, 9 ok lines).
  'maps.dom.mjs': 15,
  'match-picker.dom.mjs': 43,
  // player-card 174 → 177 (2026-12-11, the popover pre-warm): +1 the
  // card voice panel's preload structure pin (the mute button's popover
  // mounts behind a hidden slot), and the row was already two behind the
  // driver (176 executed before this wave). Measured by a plain run
  // (177 executed `ok` lines, ALL PASS).
  'player-card.dom.mjs': 177,
  'player-search-hint.dom.mjs': 21,
  // profiles 45 → 51 (section I — PlayerProfile's Career metrics panel),
  // then 51 → 67 for dogfooding W3 (section J — see the header note),
  // then 67 → 71 for inferred-conversion W3a (2026-11-14): +2 section E
  // (the K/D/A cell composes raw K/D with the metric-backed assists, and
  // a null assists renders the honest dash), +2 section J (both
  // converted cards gone from the grid — the Opening duels and Clutches
  // checks join the gone-loop — and their numbers render as rows), −1
  // the retired Clutches CARD value check.
  // then 71 → 79 for profile-trend-career (2026-11-15): +8 section K —
  // the trend card's metric picker (verb hint + aria, the default read
  // by NAME, the sequence listing, the profile-scope exclusion, the
  // picked TITLE in the field, the NAME on the series read, the
  // sparkline's aria-label); sections I/J moved from `tbody tr` to the
  // new `.prof-career-card` grid in place (no count change).
  // profiles 79 → 79 (2026-11-16, P1 career-metrics dissolution — the
  // count is UNCHANGED, the pins were re-pointed in place): section I
  // left the "Career metrics" panel lookup for the merged
  // `.stat-grid.prof-stats` block (pins = the .stat-cell tiles AFTER the
  // fixed pair; the n=/state tooltip assertion moved from the value
  // child to the tile's own `title`, StatCard's anatomy otherwise
  // intact), section J re-scoped to "the fixed pair LEADS, the pinned
  // metric tiles follow" (13 labels) with the six converted-card
  // checks now pinning "never renders twice (fixed card AND metric
  // tile)", and the eleven-pin order pin rides `.stat-cell`.slice(2).
  // profiles 79 → 81 (2026-11-16, W6 metrics — N4): the J1 "fixed pair
  // leads" pin re-worded IN PLACE for the composed sequence (same count,
  // the default composition is unchanged) and +2 the new J4 legs — a
  // stored metric_order_profile reorders the FIXED cards too (Win%
  // leads, Matches second) and a stored metric_hidden_profile=['@Matches']
  // removes that card from the VIEW while every metric tile keeps its
  // place (the hidden entry stays listed in the ordering dialog —
  // visibility is view-display only).
  // profiles 81 → 83 (2026-11-16, w22 name-keyed pins): +2 section I —
  // the DROP-NEVER-MIGRATE pins over an OLD id-array under the profile
  // key: the grid renders the fixed pair alone (no metric selected) and
  // the stored bytes survive the read untouched.
  // profiles 83 → 103 (2026-11-18, floor re-pin): measured by a full
  // probe run — the floor had lagged the sections the drivers gained
  // since the last re-pin.
  // profiles 103 → 135 (2026-12-11, floor re-pin): measured by a plain run.
  // profiles 135 → 138 (2026-12-11, the Profiles header `?`): +3 — the new
  // section O (the shared `?` is the header's LAST element right of the
  // .spacer with the shared labels + question glyph, exactly one per header,
  // and a click opens the guide at the profiles section).
  // profiles 138 → 140 (2026-12-12, the aim split): +2 — section N's two
  // sub-tab shape pins (the Speed pane's four speed cards sit above the
  // by-weapon table, the Accuracy pane's six accuracy cards above the
  // weapons table). The Overall sub-tab's removal re-pointed pins in place
  // (the sub-tab label list, the M2 pre-mount set 13 → 12 panels), same count.
  // Measured by a plain run (ALL PASS, 140 ok lines).
  // profiles 140 → 140 (2026-12-12, the aim card moves): section N's Speed
  // pin re-derived in place at three cards (the counter-strafe rate moved to
  // the Accuracy pile and spray accuracy left it, so Accuracy's six stands)
  // and its comment re-pointed at the piles' new centred headings — same count,
  // measured by a plain run (ALL PASS, 140 ok lines).
  'profiles.dom.mjs': 140,
  // progress-presentation 19 → 17 (2026-11-30, CR-101 — the Details tab
  // is removed): its two Explorer checks (the loading lines and the
  // rules-version absence pin) went with MatchDetails.svelte.
  // progress-presentation 17 → 16 (2026-12-11, floor re-pin): the floor had
  // drifted above the driver — measured at 16 by a plain run and re-checked at
  // 16 under `node --test` (the liveness probe's mode); both modes agree.
  // progress-presentation 16 → 12 (2026-12-30): the feed empty-state, payload-pending
  // and Load-more checks went with the event viewer.
  // progress-presentation 12 → 13 (2026-12-30, transfer progress): +1 pin, the export
  // and import card draws the run list.
  'progress-presentation.dom.mjs': 13,
  // replay 450 → 452 (2026-11-15, help-buttons): +2 section A (the
  // header `?` rides the top bar right of the ribbon — immediately
  // left of the rail toggle — with the shared labels + glyph, and
  // clicking it fires openDocs once with the `replay` section id and
  // navigates nowhere).
  // replay 452 → 453 (2026-11-15, C10 loop-length pref — merged atop the
  // 452 re-pin): +1 the E1b PREF_READS pin (the view reads loop_secs on
  // load — the same store a reload reads back, mirrored from the
  // skip_freeze pin). The quick-range label and both window checks
  // re-pinned IN PLACE for the default 5 s (label ±5 s; 0:05–0:09 at tick
  // 640, 0:00–0:05 at tick 0), so only the new pin moved the count.
  // replay 453 → 463 (2026-11-16, replay-feed C19+C20): +4 section N2
  // (C19 — the row ▶ seeks AND pauses: baseline row+playing glyph, the
  // seek delta to the event tick, pause +1 with no extra play, and the
  // uiPlaying glyph offering Play again). +4 section G3 (C20 — the
  // Position row: a partial row never commits, four finite bounds gain
  // bbox=minX,minY,maxX,maxY, they read back through the URL→prop
  // round trip, and the clear ✕ drops both). +2 beside the default-hides
  // re-pin (the field-gated Position row now SHOWS under the sparse
  // default: seeded empty, and carrying aria-labels with no
  // placeholders). The default-hides check itself, the landing-URL
  // re-pin and the label-sequence re-pin (…· POSITION) moved IN PLACE.
  // replay 463 → 465 (2026-11-16, match-view V11 — the round ribbon is
  // centered over the RADAR): section A's bar-order pins rewrote IN
  // PLACE for the top bar's new three-cell shape (left wing .rp-cluster
  // / ribbon / right wing .rp-tools — the ribbon is the middle cell and
  // the `?` heads the right wing), and section C gained +2 stylesheet
  // pins for the equal-width wing rules that center the ribbon cell
  // (jsdom has no layout — the rules are the pin).
  // replay 465 → 471 (2026-11-16, W9 follow-camera draw order): +6 the
  // new section S — the stage ResizeObserver wiring for the render-area
  // size changes while paused (the observer watches `.replay-stage`, its
  // recorded callback IS the handler that drives renderer.resize(), and
  // firing it after the events-card open and again after entering
  // theater each increments `__resizes` — jsdom never fires a
  // ResizeObserver, so the stub now RECORDS (callback, observed element)
  // and the section drives the callback by hand).
  // replay 471 → 473 (2026-11-16, W12 event-card loop): section N2
  // rewrote IN PLACE under the owner ruling (arming the loop PLAYS —
  // superseding C19's pause for the row ▶ and the detail buttons): +2 —
  // a pause SETUP leg (the transport's own toggle, which the stub never
  // counts) so the play call below is a real transition instead of a
  // no-op against an already-running stub, and the loop-range arm pin
  // (`loop: 0:00–0:07` + the Loop button's aria-pressed — the loop_secs
  // pref's default width armed around the event tick). The baseline
  // row/playing pin, the seek delta and the glyph mirror kept
  // their shape; the old pause-delta leg became the play-delta leg.
  // replay 473 → 555 (2026-12-10, measured re-pin + the volume-trigger
  // glyph): the floor had lagged the sections replay.dom.mjs gained
  // since the last re-pin — measured by running the driver exactly as
  // this suite's probe does (555 executed `ok` lines, ALL PASS) — and
  // +2 of them are the volume trigger's glyph legs: codicon-mute once
  // every audible bus is muted (audioAllMuted, the same derived state
  // the trigger's warn look reads) and codicon-unmute again when one
  // bus is audible.
  // replay 555 → 574 (2026-12-11, the popover pre-warm): +17 the new
  // preload pre-warm section (5 structure pins — the panel mounted behind the
  // hidden slot, the attribute clearing on open and returning on close,
  // and Popover.svelte's source shape — plus 6 popovers × 2: the
  // hidden→shown→hidden flip and "the open→close cycle fires NO renderer
  // call"), +1 openUiPanel answering SHOWN (it clicks a closed panel
  // open), +1 the card voice panel's preload structure. Measured by a
  // plain run (574 executed `ok` lines, ALL PASS).
  // replay 574 → 576 (2026-12-11, the follow selector joins the pre-warm):
  // +2 the follow popover's legs in section U's popoverCycle (the
  // hidden→shown→hidden flip — its open path, since the trigger only
  // exists under `camMode === 'follow'` — and "the open→close cycle fires
  // NO renderer call"). The closed-side pin that asserted the panel's
  // ABSENCE after a pick was re-pointed to `hiddenIn` (same check, same
  // count). Measured by a plain run (576 executed `ok` lines, ALL PASS).
  // replay 576 → 577 (2026-12-12, the displaced-view overlay's popover
  // toggle): +1 the covered-view tree rule — while the ?back= replay
  // overlay is up (inert ⟺ .rp-keepalive-cover), .app-views is
  // display:none, because its boxes make .content overflow/scroll and
  // every popover open/close pays a measured ~185 ms re-composite
  // (frameprobe A/B: display:contents 184-188 ms on 4/4 toggles,
  // visibility:hidden still ~185 ms, display:none clean).
  // replay 577 → 590 (2026-12-14, the live analysis refresh): +7 section
  // X2 — spectra:analysis-done for the OPEN match re-reads the rewritten
  // sidecar docs (the feed list grows by the rewritten row), the analysis
  // stream refetches under the moved meta key, an `error` outcome still
  // refreshes, and a completion for ANOTHER match refreshes nothing. The
  // step also catches the floor up with the checks earlier replay work
  // added without re-pinning: the driver executed 583 at this branch's
  // base commit (7ff825f6). Measured by a plain run (590 executed `ok`
  // lines, ALL PASS).
  // replay 590 → 591 (2026-12-14, the import's analysis-done announce): +1 a
  // section-X2 negative pin — a library change (one of the TWO events every
  // job emits) re-reads no event document, so spectra:analysis-done is the
  // signal that drops the whole-session memo, which is why the import's
  // analyze pass has to emit it after its publish (the Go pin is
  // library.TestImportAnalyzeEmitsAnalysisDoneAfterPublish). The step also
  // resets section X2's library-changed record so section X's still-mounted
  // replay cannot count its own analysis refetch here. Measured by a plain
  // run (591 executed `ok` lines, ALL PASS).
  // replay 590 → 618 (2026-12-22, the late voice index): +10 section VL — the voice
  // index parked until after every canvas stage, resolved and rejected in turn; the
  // controls stay disabled while it is outstanding and the replay starts once it
  // settles (the cold-open hang fix in progressive.js onSettle). Measured by a plain
  // run (618 executed `ok` lines, ALL PASS).
  // replay 618 → 481 (2026-12-30, the event viewer removed): the feed, filter,
  // saved-filter, export-row, detail-pane, ?sel= and marker-answer sections went with
  // it; the rail toggle and aside checks became a single absence pin. Measured by a
  // plain run (481 executed `ok` lines, ALL PASS).
  // replay 481 → 494 (the notes panel: the toggle, the remembered open flag, the scrubber
  // markers, the resting note's text and marks, and play clearing them). Measured by a plain run.
  // replay 494 → 510 (2026-12-30, pause at notes): +16 section XP (the toggle, the stop list, a stop
  // that shows its note, off passing notes, theater, docked). Measured by a plain run.
  // replay 510 → 520 (2026-12-30, draw mode): +10 section XD (the draft's marks on the moment,
  // the toolbar, play and a hidden panel leaving the mode, the saved marks still drawn, the draft
  // back on reopen, Cancel). Measured by a plain run (520 executed `ok` lines, ALL PASS).
  // replay 520 → 534 (2026-12-30: section XF, another annotator's notes read only beside ours, and
  // XG, the notes panel a note stop opened hides again on resume). Measured by a plain run: ALL PASS.
  'replay.dom.mjs': 534,
  // annotation-sidebar: new harness for the notes panel (list states, select, resting, add /
  // edit / cancel / delete, the nickname ask, the draft, the change event, and the pictures: add,
  // paste, refusal, many at once, remove, save lock, draft, edit, resting strip, large view).
  // annotation-sidebar 100 → 129 (2026-12-30, draw mode: sections Q, Q2 and Q3 — the toolbar's tools,
  // colours, undo and redo, delete, the save with its marks, Escape, play and leaving the moment,
  // Draw pausing and seeking while playing, and a note taking many marks). Measured by a plain run:
  // 129 checks, ALL PASS. The note text counter's checks left with the limit. The tool grid, its icon-only
  // actions and the full-screen picture (ImageLightbox) took the count to 139.
  // annotation-sidebar 139 → 150 (2026-12-30, another annotator's notes: section Y — the row label,
  // no edit or delete on theirs, one tick order, a head per set, the set delete with its confirm).
  // Measured by a plain run: 150 checks, ALL PASS.
  // annotation-sidebar 150 → 176 (2026-12-30, voice notes: section V — the editor's voice note button,
  // record with the clock and meter, Stop and Discard, a lost device's message and a lost take kept, a
  // platform without recording, the fallback notice, the saved voice notes in order, the play button and
  // its failure beside the list, another annotator's voice note read only). Measured by a plain run: 176, ALL PASS.
  // annotation-sidebar 176 → 175 (2026-12-31, the export's empty-state line removed with its
  // pin; the full-screen picture now uses PreviewOverlay, its checks re-pointed in place).
  // annotation-sidebar 175 → 192 (2026-12-31, the notes file import from the panel: section I, the
  // preview, confirm, an older file and a file of another match; section L, the editor's stacked order).
  // Measured by a plain run: 195, ALL PASS (section S: a failed save shows its sentence and raw text).
  // annotation-sidebar 195 → 219 (2026-12-31, the notes UI: the export outlined, the editor's two-column
  // add row and footer (L2), the row's layout by class (L3), the counts, pictures, clips with length,
  // attribution, progress and the fixed actions (P), the first-line preview and the editor's clip length).
  // 219 → 220: the export button's bottom-right foot layout pin (section X).
  // Measured by a plain run: 220, ALL PASS.
  'annotation-sidebar.dom.mjs': 220,
  // reports 18 → 20: section G gained the
  // two EXPORTED-document order pins (the appendix sections follow the
  // match sequence with the pref, and return to the default order when
  // the key is gone — design §2.5's addendum).
  // reports 20 → 22 (2026-11-14, inferred-conversion W3b): +2 section H
  // (the player picker's K/D/A triple composes per half — the stored
  // assists METRIC half renders, and an absent row dashes it to
  // 20/5/— while K/D keep their stored fields).
  // reports 22 → 24 (2026-11-15, N7 appendix metric picker): A/B/D/E/G
  // rewrote from checkbox clicks to the dropdown row interaction (+ adds
  // a row, a SuggestInput suggestion picks, − removes) — +1 section D
  // (the new row offers only the stats no other row holds) and +1
  // section G (no rows → no appendix: the − sweep drops the preview's
  // "+ appendix" suffix with only the add button left); C/F/H unchanged.
  // reports 24 → 31 (2026-11-15, appendix chip field + Save report): the
  // checkbox/SuggestInput rows became TokenSelect — picks land as chips
  // with their own ✕ (D gained the remove → re-offerable pin), G gained
  // the registry-restore, chip-sequence, Backspace-removes-last and
  // remaining-✕ pins, B gained the chip-with-remove-button pin, and C
  // became the save path: the preview panel died, so its "renders"
  // checks now read back the downloadText bytes (filename/mime pin, the
  // appendix line and the saved rows ride the file). A/D dedupe and E/F/H
  // keep their shape.
  // reports 31 → 32 (2026-11-15, reports-card): the match view's Reports
  // tab consolidated its content to a single section.panel — +1 the
  // mount-shape pin (exactly one panel renders; both headings stay in it).
  // reports 32 → 34 (2026-11-15, help-buttons — merged atop the 32 re-pin):
  // +2 the new section I (the header `?` is the standalone header's last
  // element right of the .spacer with the shared labels + glyph, and
  // clicking it fires openDocs once with the `reports` section id).
  // reports 34 → 42 (2026-11-16, W6 metrics — N5 raw values): +8 the new
  // section G2 (a raw pick offers from the SAME universe, reads the
  // SCOREBOARD, provably never getMetricValuesForMatch nor PreviewMetric,
  // lands as its own chip, carries ONE static "Recorded value" chip with
  // no expression/state, exports the recorded-value meta line + the table
  // with N = the stored round count and never "value not computed", no
  // Formula:/state word in the export, and the no-version leak scan over
  // the raw surface). Sections A/D/G re-pinned IN PLACE for the seven raw
  // items now leading every option list (same check counts — only their
  // expectations grew), and the section-F leak scan widened to the whole
  // `.rep-metric` readout row.
  // reports 42 → 42 (2026-11-16, w13d — KDA leaves the recorded
  // values: the count is UNCHANGED, the pins were re-pointed in
  // place): RAW_LABELS lost KDA (six raw items now), section A's
  // option-list pin re-pointed onto it (G2 already rides RAW_LABELS),
  // and the GetScoreboard fixture dropped its dead `kda` field. The
  // stale-`raw:kda`-pick contract is pinned in metricorder.test.js
  // (the item universe filters the selection, never the reverse).
  // reports 42 → 44 (2026-11-16, W17 G4-18 — the save button moves to
  // the stats-inputs line): +2 the NEW section A2 — the stats field and
  // the button share ONE .row-between with the button at its right end
  // (the view's only row-between now), and the button leads with the
  // SAVE codicon, never play. The busy shape ({#if rendering}Generating…
  // {:else}) is progress-presentation's pin and stays green; the
  // no-template behavior (the whole appendix block — button included —
  // is {#if tpl}) is covered by this fixture scripting a template.
  // report-banner 7 (2026-12-11, opt-in): the spectra.report(error) author
  // contract — the failure shows in the component's frame banner, the body stays
  // mounted, the reader can dismiss the banner. The driver had no EXPECTED
  // entry; 7 is the measured count by a plain run, re-checked at 7 under
  // `node --test`.
  'report-banner.dom.mjs': 7,
  // reports-map 2026-12-10 (the map report scope): NEW at 13 — a NEW driver
  // for the map page's Reports tab (builtins/map MapPanel + the builtin
  // Reports component over the map scope): A the tab strip's five tabs in
  // view order with Reports last; B only the map-scope template offered, its
  // scope/origin chips, the page map named as what the report covers and
  // Save gated on it; C renderReport taking the map name as its fourth
  // argument and the saved file named for the map; D the pick under its own
  // 'reports:map' view-state key with the match Reports key untouched; and
  // no runtime errors.
  // reports-map 13 → 28 (2026-12-12, the Positioning sub-tab keep-mounted): +13 —
  // section F pins the map page's radar surviving a Heatmaps ↔ Zones switch (both
  // sub-tab panes mounted once the tab shows, warm-hidden while the other shows —
  // the Profile/Match spelling): the pane nodes and the radar canvas keep their
  // identity across the round trip, no meta.json pack round is spent on a switch
  // (loadMapPack never caches — the blank frame's cause), the Zones note branch
  // still opens the pane, and the pick lands in the map's sub-tab record both ways.
  // Measured 28 by a plain run (the pre-section-F run measured 15 against this
  // entry's old 13, so the floor now carries the true count).
  // reports-map 28 → 30 (2026-12-14, the map cells' state ladder): +2 — section A2
  // pins a settled no-data map cell to the YELLOW dot (metricstate.js
  // metricPresentation), which the map panels' own ladder used to draw grey forever;
  // the fixture now lists the Overview's map metrics (with no values, so every cell
  // settles no-data) instead of an empty catalog, which made them all failed reads.
  'reports-map.dom.mjs': 30,
  // reports-subtabs (2026-12-13, the Reports subtabs): NEW at 20 — a NEW driver for the
  // Reports builtin on the Match, Profile and Map surfaces: each lists exactly the
  // compatible registry types (a user template added later appears), no panel header draws,
  // the save sits in the floating cluster. The standalone route is gone (owner, 2026-12-13):
  // the surface is a required prop, and an unknown-scope plugin template never shows.
  // 20 → 25 (2026-12-13): the standalone surface's checks dropped; the unknown-scope checks
  // per surface, the unknown-surface section, and the origin / selection / save / heal
  // section were added. Measured 25 by a plain run.
  'reports-subtabs.dom.mjs': 25,
  // reports-builder (2026-11-16, w21): NEW at 51 — a NEW driver for the
  // template-authoring view (views/ReportsBuilder.svelte): A the mount
  // shape + the header `?` opening the guide at reports-builder; B the
  // list rows carrying title/scope/format/ORIGIN chips in the served
  // order with a trash button on user rows only; C the origin group and
  // title search narrowing client-side with each empty state distinct;
  // D the editor's field order and scope/format vocabularies; E the
  // built-in read-only set (chip title, disabled Save, readonly fields,
  // no delete) and the plugin fork (payload id ""); F the delete as the
  // user-row control bottom-LEFT while Preview + Save stay right; G the
  // create flow (New → fields → Save with id "" → the row lands, clean
  // row reads Saved); H the preview gate (disabled with no target, the
  // DRAFT body through RenderReportDraft, an edit clearing the stale
  // document, the player/round field gates) and I the registry
  // round-trip + resetViewState() defaults.
  // 51 → 58 (2026-11-21, C5h ruling 44): a builtin report's text is edited in
  // place; section E pins the edit, the stored override, and the restore.
  // 58 → 75 (2026-12-10, the map report scope): +4 the map preview target in
  // section H (the map box appears and gates Preview, it offers the library's
  // maps, picking one re-enables Preview, and Preview renders the DRAFT body
  // against that map); the remaining thirteen were the floor's prior lag,
  // measured on the same run.
  // 75 → 86 (2026-12-11, a document switch asks before discarding unsaved
  // edits): +6 the new section K (a fresh editor reads clean and switches
  // with no prompt, a dirty one opens the prompt and switches nothing,
  // cancel keeps the document and its edits, a confirmed switch proceeds
  // and the edits are gone, and clicking the template already open never
  // prompts). The old floor was also low: the base driver already
  // executed 80 checks.
  // 86 → 87 (2026-12-11, the New button exempt from the switch guard): +1
  // section K's new pin — with unsaved edits, New switches immediately
  // with no dialog (the edits go).
  // 87 → 88 (2026-12-13, the report refusal): +1 section H (a draft preview
  // the render funnel refuses shows the out-of-date copy in the preview's
  // error slot).
  'reports-builder.dom.mjs': 88,
  // reports 44 → 50 (2026-11-16, w21 reports-builder): +6 the NEW
  // section J — the template CARDS' origin surfacing, now that the
  // Reports builder adds user templates to this catalog: one card per
  // origin (builtin/user/plugin) each carrying its origin chip beside
  // scope + format, a plugin card selecting on click with Save then
  // calling RenderReport with THAT id, and a stale stored tplId naming a
  // vanished template self-healing to a live one (loadTemplates' guard).
  // reports 50 → 60 (2026-11-18, floor re-pin): measured by a full
  // probe run — the floor had lagged the sections the drivers gained
  // since the last re-pin.
  // reports 60 → 17 (2026-12-11, floor re-pin): the floor had drifted ABOVE the
  // driver — the harness shed checks since the 2026-11-18 pin. Measured at 17
  // by a plain run of the driver and re-checked at 17 under `node --test` (the
  // liveness probe's mode); both modes agree.
  // reports 17 → 19 (2026-12-13, the report refusal): +2 section K (a render
  // the funnel refuses puts the out-of-date copy verbatim in the error banner,
  // and a refused render saves nothing).
  // reports 19 → 17 (2026-12-13, the standalone page is gone): section I (the standalone
  // header's `?`) is dropped, the file now mounts ReportsView on the Match surface.
  'reports.dom.mjs': 17,
  // round-detail 64 → 76 (2026-11-15, round-view C5): header = title only
  // (meta line + buy-class chip moved out — +2 the Round info card pins:
  // renamed card, meta line landed, First kill absence), +2 ribbon pins
  // (top-of-content order, both neighbours enabled at round 5), +6 the
  // Economy card's per-team Class column (header, one chip per side row,
  // palette keys, why+rules tooltip, colspan-4 empty state), +2 the new
  // F2 block (round 1 → prev disabled), and F's end-pin flipped from
  // "next gone" to "next disabled".
  // round-strip 47 → 55 (2026-12-08, round-cut): +8 the section F pins (team and side halves before and
  // after halftime, neutral for an unknown winner, the shared rcut class on every cell, the strip's key title).
  'round-strip.dom.mjs': 41,
  // saving-dialog 15 (2026-12-15, the shutdown "Saving" popup): NEW at 15 — the
  // quit gate's drain dialog over spectra:saving / spectra:saving-error: opens
  // with the spinner and no close control, Escape and the backdrop click never
  // dismiss it, the halted-writer message with its Quit anyway button, the
  // button's AppService.QuitAnyway call, and a rejected call surfacing through
  // errText in the same error line.
  'saving-dialog.dom.mjs': 15,
  // dialog-modal 5 (2026-12-27, Dialog's keyboard rule): NEW at 5 — a locked
  // (non-dismissable) dialog keeps the keys pressed in its panel off the page's
  // window handlers, stops a key that starts outside the panel, returns focus
  // to the panel, ignores Escape; a dismissable dialog still closes on Escape.
  'dialog-modal.dom.mjs': 5,
  // the notice after a run that ended while maps were read (2026-12-28).
  'crash-notice.dom.mjs': 12,
  // the map picture choice in the CS2 data dialog (2026-12-28): the game radar by default, the
  // five options in order, the default when the backend does not answer. 7 → 8 (the default check).
  'tile-detail.dom.mjs': 9,
  // settings 74 → 49 (2026-11-15, N1+N2): the analysis-rules card is
  // save = recompute — the "Re-run analysis…" subsection, the behind
  // list machinery and the rules-version display are gone, and the
  // Stat definitions card went with its guide bullet. Sections A–D
  // rewritten for the new card (pristine gating + card shape, the
  // absence pins for the removed UI, the bumped-save recompute kick,
  // the no-bump honesty), E is the untouched Parallel-work card, and
  // the runtime-error tail closes the file.
  // settings 49 → 51 (2026-11-15, help-buttons): +2 the new section F
  // (the header `?` — Settings gained the .spacer it never had — is the
  // header's last element with the shared labels + glyph, and clicking
  // it fires openDocs once with the `settings` section id); the
  // runtime-error tail stays the closing check after it.
  // settings 51 → 65 (2026-11-15, C10 loop-length pref — merged atop the
  // 51 re-pin): +14 section G — the new "Replay" card's Loop length
  // control: card + label presence, the min 1 / max 60 bounds, the
  // seeded default 5 (the pref read is unset on a fresh profile), NO
  // write on a plain mount, the in-range write verbatim, and the clamps
  // both ways (99 → 60, 0 → 1, garbage → the default) each with the
  // input snapping to what was stored. Sections A–F kept their check
  // counts (F's whole-run error check just runs after G now).
  // settings 65 → 66 (2026-11-16, sql-settings T1): +1 section A — the
  // analysis-rules Save rides a .row-between with the status slot at
  // left (a direct panel child stretches full width; the button sizes
  // to its label and parks right in all three states).
  // settings 66 → 90 (2026-11-16, w20 icon-wave + plugins browse): +24
  // across three NEW sections. The driver stubbed ListPlugins EMPTY, so
  // a plugin row never rendered and none of these surfaces had a pin —
  // H (+9) pins the About/Data/Import-dirs/CS2-assets/Audio/Analysis-rules
  // action buttons: each label keeps its text WITH a decorative glyph
  // (codicon-sync/trash/folder/discard/download/check/save) and its
  // gating, except the import-dir remove row, which is icon-only
  // (codicon-trash, empty text, the dir aria-label kept, the word as its
  // title); I (+9) renders a fixture row — structure, the toggle's TEXT
  // form (aria-pressed + title, exempt from the icon rule), the
  // plugin-row Remove now icon-only (glyph + aria-label + title, empty
  // text) and the shared ConfirmDialog flow (cancel removes nothing,
  // confirm calls RemovePlugin with the id and the row leaves); J (+6)
  // the plugin source row — the read-only path display with no
  // placeholder left, Browse… with its codicon-search arming Install,
  // Install handing the picked path to InstallPlugin and the display
  // clearing afterwards. The old free-typing pins (typable input,
  // Install gated on a typed path, typing arms it) were re-pinned IN
  // PLACE onto the read-only display, and J grew +3 around them (the
  // Browse… label+glyph pin, the browse→display→armed-Install flow, the
  // Install→InstallPlugin hand-off + the display clearing).
  // settings 90 → 94 (2026-11-16, w20 addendum 9b — BOTH picker
  // affordances ship): +4 inside §J. The platform finding was ruled on:
  // no native dialog on Linux/Windows mixes files and folders, so the
  // manifest-file install gets its own icon-only button beside
  // Browse… — +1 static pin (codicon-file, empty text, aria-label
  // "Choose manifest file" + its title), +1 the file pick REPLACING the
  // directory pick in the SAME read-only display with each picker
  // called exactly once (one display, one picked path), +2 the two
  // install rounds (InstallPlugin gets the manifest-file path first,
  // then the bundle path on the second round). The three §J pins from
  // the first commit are untouched.
  // settings 94 → 111 (2026-11-17, w23 Build plugin…): +17 the new
  // section K — the card-header trigger (codicon-export + label on the
  // row-between beside the Plugins heading, clear of the install row),
  // the dialog anatomy (name field + verb hint, the 1.0.0 version
  // default, both TokenSelect fields' placeholders/aria), the
  // USER-ORIGIN-ONLY offer (a mixed-origin fixture: each picker offers
  // exactly its one user row, built-in and plugin rows absent), the chip
  // picks, the Save gating (name AND ≥1 pick; codicon-save leads), the
  // BuildPluginBundle hand-off with exactly the picked ids, the native
  // save receiving spectra-plugin.json with the composed text landing
  // (plus the status line), the silent cancel, the server-failure error
  // line (no save dialog), and the head ✕ closing the dialog.
  // settings 111 → 112 (2026-11-17, w26 save-dismiss): §K's success leg
  // re-pinned — a save that lands the file now CLOSES the dialog (the
  // native dialog closing is the confirmation; the success status line
  // is gone with it), the cancel leg re-pinned to the REOPENED dialog
  // staying open and silent, +1 its state-intact leg (name, both chips,
  // Save armed), the server-failure leg re-pinned to the dialog staying
  // open with the error line (SaveFile still at 2), and the ✕ leg
  // addressing the live dialog.
  // settings 112 → 112 (2026-11-17, w27 file-only plugin install): §J
  // re-pinned in place with the SAME check count — ONE picker now (the
  // folder picker and the icon-only file button are both gone: the
  // source row is exactly Browse… + Install, Browse… carries the
  // manifest-file tooltip), one file-pick round instead of the
  // dir-pick-then-file-replace pair, and the new stall regression (the
  // button must leave "Installing…" once InstallPlugin resolves). The
  // retired folder-picker pins died with the control; §K untouched.
  // (w27's delta is 0 — its 111 was based pre-w26; lead rebased to 112.)
  // settings 112 → 252 (2026-12-10, the threshold cards' two-line gear layout):
  // re-measured by a plain run of the driver (ALL PASS, 252 ok lines) — the floor
  // had lagged the driver (243 executed before this change), which this re-pin
  // closes, plus the change's own +9: four N2b pins (the split itself: two lines
  // with the guns/armour first, ONE line when nothing sits under the armour, the
  // CT card unmirrored, icon and ×N badge in one item) and the N2c source pins
  // (the line layout declared in exactly one file, the shared column/wrap/nowrap
  // shape, both icon rules height-then-width:auto, the card's icons area
  // declaring no layout of its own).
  // settings 252 → 152 (2026-12-11, Analysis rules left Settings): the
  // panel and its script moved to views/AnalysisPrimitives.svelte, so the
  // sections that pinned them moved with it — A (pristine gating + card
  // shape), C (save = recompute), D (the no-bump save's honesty), the
  // Analysis-rules leg of H (the Save rules button's glyph), and N, N2,
  // N2b, N2c and N3 (the loadout editor and the threshold cards) are now
  // analysis-primitives.dom.mjs's. Section B (the retired re-run UI and
  // the Stat definitions card are gone, and no behind fetches happen) and
  // G's panel-order pin STAYED: they never referenced the rules panel, and
  // G's expectation lost its 'Analysis rules' entry. Measured by a plain
  // run (ALL PASS, 152 ok lines).
  // settings 152 → 180 (2026-12-22, replay-sidecar batch): the plain run measured 177 before this batch
  // (the 152 floor had gone stale); +3 now: the mount writes no spatial pref and notifies no listener,
  // each click notifies the live listener once, a failed write notifies none.
  // 190 → 206 (2026-12-28): the CS2 data card's Export data and Import data (cancel, success, failure,
  // refusal, the buttons off without complete data).
  // 206 → 221 (2026-12-28): the import reset after a failed import past its promote (P2): the card's
  // archive section and the services wrapper's reset.
  // 221 → 237 (2026-12-30, voice notes: section V — the input device selector and the missing-device note,
  // the stored device, the test microphone's record, meter, stop and playback, and a platform without recording).
  // Measured by a plain run: 237, ALL PASS.
  'settings.dom.mjs': 236,
  // sfx-engine.dom.mjs is NEW at 5 (2026-11-17, first-load audio resume):
  // the sound-effect engine's liveness contract, mirroring voice-engine
  // — A: a suspended-at-construction context starts SILENTLY on the
  // first document pointerdown (no pending field, no error, cues then
  // flow); B: destroy() removes every retry listener (no leaks — a
  // post-destroy gesture attempts no resume and the context stays
  // closed); C: a REJECTED resume reports the GStreamer hint exactly
  // once and never re-arms (no second report, no listener resurrection);
  // D: cues NEVER spawn while the context is suspended (silence, never
  // a backlog — several playing changes across the fuse, zero sources);
  // E: the bounded gesture-free backoff reaches running with NO DOM
  // event at all (fake timers drive the ladder — the first-context
  // device-init race recovers with no user action).
  'sfx-engine.dom.mjs': 5,
  // sqlconsole (2026-11-15, help-buttons): NEW at 5 — the SQL console
  // is the one view header with no driver of its own (its loading lines
  // are source-pinned in progress-presentation, its engine in Go), so
  // the shared HelpButton's mount coverage lives here: section A (the
  // `?` is the header's last element right of the .spacer with the
  // shared labels + glyph, the head note intact) and B (one openDocs
  // call with the `sql-console` section id, the route unmoved).
  // sqlconsole 5 → 30 (2026-11-15, sql-history C2+C3): +25 — the driver
  // grew into the console's own surface: C (the save form relocated to
  // the Statement card — once, between the textarea and the Run/Export
  // toolbar, its inputs + Save, the saved-queries card free of the form,
  // and the validation error landing under the bar) +5; D (history lines
  // as ROWS — div.sql-hist.as-row with a load body and two ghost
  // buttons, no nested buttons, dot/meta intact, Save/Remove titled) +5;
  // E (the load-into-form flow — the saved row ties the form, a line's
  // Save loads its statement, clears name/description and focuses the
  // name, and naming it after an EXISTING saved row still INSERTS, so a
  // stale save tie never survives) +7; F (Remove → DeleteHistory with
  // the line's id, the row leaves, no error) +3; G (the schema
  // accordion — noted entries collapsed by default, expand/collapse, the
  // column chips and the click-to-insert) +5.
  // sqlconsole 30 → 47 (2026-11-16, sql-settings S1–S3): the statement
  // card's two toolbars became ONE — C 5 → 8 (exactly one toolbar, the
  // right cluster with the Export host first and Run rightmost carrying
  // the shortcut on its title, the export trigger's aria trio + disabled
  // until a result exists, the .sql-hint span gone, and the save error
  // re-pinned as the merged toolbar's nextElementSibling); D re-pinned
  // IN PLACE (the row's ONE ghost is Remove — the per-row Save died,
  // same 5 checks); E −1 (the focus hand-off died with Save; the body
  // click, the cleared form and the stale-tie INSERT pins stay, 7 → 6);
  // F re-pointed at the row's first ghost (same 3); G untouched. +8 the
  // NEW section H (a scripted 25-row run: one page of 10 rows with the
  // absolute range footer, Prev/Next with disabled ends, the render-cap
  // note gone, the re-run reset to page 1, and no pager at all on a
  // single page) and +7 the NEW section I (the Export popover: the armed
  // trigger, the JSON-then-CSV stack under its host, the aria open
  // state, Escape closing with focus returned to the trigger, and both
  // formats reaching the save dialog with the JSON carrying every
  // returned row, not just the page on screen).
  // sqlconsole 47 → 48 (2026-11-16, W17 G2 — the Run button): +1 the
  // icon-placement pin — codicon-run LEADS the label (the play glyph is
  // gone), the busy "Running…" branch stays plain text, and the
  // right-cluster pin (Export then Run, shortcut on Run's title) is
  // untouched.
  // sqlconsole 48 → 72 (2026-12-11, console search + unbounded runs): the pin
  // had drifted BELOW the driver — a plain run measured 65 checks before this
  // wave (the floor last moved 2026-11-16); +7 the NEW section E2 (both
  // cards' type=search inputs with their catalog labels; the history needle
  // narrowing the loaded lines in place, its no-match note replacing "No runs
  // yet" and the clear restoring every line; the saved needle refetching
  // SERVER-side with the needle and its narrowed rows, its no-match note
  // never saying "Nothing saved yet", and the clear refetching the full
  // list). Sections H/I re-derived in place for the 100-row page over a
  // 250-row fixture (same check counts), and the head-note pin re-pointed
  // at the unbounded wording (the console's row cap and timeout are gone).
  // Measured at 72 by a plain run of the driver and re-checked at 72 under
  // `node --test` (the liveness probe's mode); both modes agree.
  // sqlconsole 72 → 78 (2026-12-12, console cancel): +6 the NEW section J (the
  // Cancel control's whole contract — absent while idle, armed beside Run while
  // a run is in flight with Run busy and still rightmost, a click reaching the
  // CancelQuery binding exactly once, the canceled result rendering as an error
  // row with the results closed, and the controls back to idle once the run
  // settles). Measured at 78 by a plain run of the driver.
  // sqlconsole 78 → 84 (2026-12-21, ux-sql-console-layout): the right pane is
  // three tabs (Statement, Saved queries, History) over one shown pane at a
  // time — +6 the NEW section B2 (the tab labels and order, the Statement tab
  // selected at first, each click showing only its own pane, no per-pane h2).
  // The head-note pin now asserts the read-only copy with no row-limit or
  // timeout wording. Measured at 84 by a plain run of the driver.
  'sqlconsole.dom.mjs': 84,
  'stat-card.dom.mjs': 12,
  // toggle-switch 8 (2026-12-11, opt-in): the ToggleSwitch contract — the parent
  // owns the value, so a click reports the requested state and the box returns
  // to the owned value (a refused change leaves it), and a locked switch reports
  // nothing. The driver had no EXPECTED entry; 8 is the measured count by a
  // plain run, re-checked at 8 under `node --test`.
  'toggle-switch.dom.mjs': 8,
  // utility 39 → 41 (2026-11-15, I30 view-aggregate tooltips): +2 — the
  // flash-effectiveness cells' card tooltip and the per-round team-damage
  // line's formula tooltip (the AGENTS view-aggregate rule: the formula
  // lives in the card title or tooltip, not only in the section note).
  // utility 41 → 69 (2026-11-15, wave utility-tab = C7+C8+C9): the
  // per-round group cards became ONE bottom throw log (+9 section D —
  // card order, selectors/count inside, the all-off toggle default and
  // the "toggle round on" preamble the row checks now need; +6 section L
  // — lists render only for the rounds turned on, both empty states
  // distinct), the flash-effectiveness card became the blind-time chart
  // (+10 section K — its own heading, bars, era-flip hue, own pattern id,
  // stripe, legend, honest label + tooltip, the no-blind-time empty state
  // and its restore), C9 added its 2 absence pins (section J), section A
  // gained the SVG title-space pin (the {" "} that keeps "Alpha 40
  // damage" from collapsing), section I its filter-restore pin, section M
  // 3 CSS pins (stacked charts, the single-line toggle row, the retired
  // rules gone) and section E lost the group-header/flash-card checks it
  // replaced. Error-path section re-pinned to the throw-log card.
  // utility 69 → 68 (2026-11-16, matchview V6 — round selector): −1
  // section L (the second empty state and the toggle-state pin died with
  // the per-round toggle row — one empty state remains: the filter that
  // matches nothing), and D's nine checks REWRITTEN in place for the new
  // rule (kind/thrower/ROUND selectors inside the card, the option list
  // in canonical `RD<n> | <ct>-<t>` labels, the FIRST throwing round
  // preselected with its rows rendering, then the "All rounds" preamble
  // the row checks read) — same count there. Section M's `.util-toggles`
  // layout pin became the absence pin over the retired `.util-toggle*`
  // rules (1 check, same slot).
  // utility 68 → 74 (2026-11-16, W10 utility throw-log): +6 — the
  // throw-based cells over the paired/unpaired fixture rows (H2, +4: the
  // paired row's clock/tooltip, its ▶ title/aria-label and its
  // stamp+loop all read the throw tick 1650 — never the detonation
  // 1700 — while the unpaired row's clock/tooltip keep the detonation
  // tick), +1 section G (the actions cell is the row's FIRST child,
  // before the kind chip), +1 section M (the .util-nade grid leads with
  // the play cell's auto track). Section F's coordinate pin was
  // REWRITTEN in place for the throw origin (paired coordinates render,
  // unpaired/both-zero dash, the stored detonation coordinates never
  // show) — same slot; the H fallback pins stay on the unpaired row.
  // utility 74 → 74 (2026-11-16, W17 G5-21 — the throw log moves to the
  // TOP and the summary cards auto-hide): count UNCHANGED, pins
  // re-pinned IN PLACE — section D's "throw log is the LAST card" pin
  // became the FIRST-card pin over the order throwlog → damage → blind,
  // section K's "No blind time…" placeholder pin became the blind
  // card's ABSENCE (damage chart still drawing) with its restore
  // re-strengthened (card back + 4 bars), and section I's empty-filter
  // check gained the both-cards-hide condition (returning with the
  // clear). Sections A–H, J, L–N keep their counts.
  // utility 74 → 77 (2026-12-08, the round table): the one-at-a-time and Enter checks (I2) and the
  // route-request checks (K: ?kinds= and ?round= open the log filtered and expanded).
  // update-dialog 46 (2026-12-08, in-app update dialog): the Go update state over
  // the dialog — opens and closes, each phase's buttons and bindings, the
  // setupActive gate, sanitized notes, and the mount-time read.
  'update-dialog.dom.mjs': 46,
  // utility 77 → 88 (2026-12-10, the zone-set epoch): the measured count, +4 for section Z
  // (the throw log re-reads on a zone-set write — its stored zones re-link — while a plain
  // re-render re-reads nothing).
  // utility 88 → 90 (2026-12-11, the chart bar click): +2 source pins — EChart's optional
  // onselect click relay (registered on mount, removed on destroy) and UtilBars handing a
  // clicked bar to openRound through roundNumbers[dataIndex] (the ribbon's own path).
  'utility.dom.mjs': 90,
  // voice-engine 7 → 8 (2026-11-17, first-load audio resume): +1 the
  // enable-withdrawal pin — setEnabled(false) while suspended tears the
  // shared retry down through the SAME clear() destroy uses (the parked
  // listeners come down with it: a later gesture with a working device
  // cannot resurrect the withdrawn enable, and the withdrawal itself is
  // never an error). The retry mechanics moved from audio.js into the
  // shared audioresume.js helper; this pins the disable path through it.
  // voice-engine 8 → 9 (2026-12-12, the voice context prime): +1 the
  // adoption pin — a LIVE early prime is adopted as-is (setEnabled
  // resumes IT, no fresh AudioContext is constructed, destroy closes it)
  // while a CLOSED prime falls back to fresh construction; the mirror of
  // the sfx engine's audioContext rule, and the fix for the first
  // pointerdown's frame paying the audio device start (the measured
  // ~100 ms first-click hitch that read as popover hitching).
  'voice-engine.dom.mjs': 9,
  // Pinned at their observed executed-check counts (2026-11-21, the
  // kill-tags branch): these drivers were added without an EXPECTED entry.
  // C5f (owner ruling 43, 2026-11-21): the builder edits built-ins in place
  // (save, restore, refusal) and places them as views (set, reset): 48 → 67.
  // Ruling 47 (the compile worker): section K — a valid component mounts
  // through the worker, a syntax error reports its line and writes nothing,
  // a large check shows Cancel and the floater while it runs and keeps the
  // event loop ticking, Cancel during a save reports the cancel and leaves
  // the store unchanged, and the next save starts a fresh worker: 67 → 83.
  // 83 → 84 (2026-11-21, ruling 50): a built-in with no override shows no
  // Edited chip in the list (section C), before any edit is made.
  // 84 → 98 (2026-11-21, C5d list): the Profile view and its six panels are
  // listed (section B), and a Career panel edits, saves and restores (section C1).
  // 98 → 154 (2026-12-11, a document switch asks before discarding unsaved
  // edits): +9 — the two "New with unsaved edits asks first" pins where an
  // edit inherited from the registry meets the New button (sections C3 and
  // K), plus the new section M's seven checks (a fresh editor reads clean
  // and switches with no prompt, a dirty one opens the prompt and switches
  // nothing, cancel keeps the document and its edits, a confirmed switch
  // proceeds and the edits are gone, and clicking the component already
  // open never prompts). The old floor was also low: the base driver
  // already executed 145 checks.
  // 154 (2026-12-11, the New button exempt from the switch guard): the
  // two inherited-edit New pins (sections C3 and K) inverted — New
  // switches immediately with no dialog instead of asking first. The
  // check count is unchanged (each pin was replaced in place).
  'component-builder.dom.mjs': 154,
  // C5f (owner ruling 43): NEW — an edited builtin renders wherever it is
  // mounted (top, nested, placed), restore brings the shipped one back, a
  // surface with no placement renders its default, Reset restores it, and a
  // placement naming nothing shows its refusal.
  'builtin-edits.dom.mjs': 15,
  'component-context.dom.mjs': 16,
  'component-frame.dom.mjs': 32,
  // econ-util-panels 42 → 55 (2026-12-08, the throw log as a round table, one round open at a time):
  // section D's expand-all pin became the one-at-a-time pin and the open-round restore; the new
  // round-table rows are read per open round.
  'econ-util-panels.dom.mjs': 55,
  // match-heatmaps 16 → 22 (the HeatmapCard list refetch on a zone-set change): +6 — the
  // drag on a listScope card opens the list (one read), a zone-set change re-fetches the
  // open list exactly once while a card without a listScope fetches nothing, the popup
  // stays open across the re-fetch, a superseded (late-failing) read is dropped, and a
  // closed popup stays closed and reads nothing.
  // match-heatmaps 22 → 55 (2026-12-10, the zone-set epoch): the measured count — the floor
  // had lagged the driver — with the two new section-I checks: the card whose FIRST zone read
  // FAILED (no meta held, so the delivery guard sees no change) still re-runs its open list on
  // the next change, over the held-meta path the existing pin keeps covering.
  // match-heatmaps 55 → 59 (2026-12-11, the pack reload on an extraction announcement): +4 —
  // section J mounts the card over a map pack and counts meta.json reads: one on mount, NONE
  // for a zone-set change (it cannot write the pack files — the no-event control), exactly one
  // per assets announcement, and a second announcement reloading it again.
  // match-heatmaps 59 → 61 (2026-12-11, the post-unmount subscription teardown): +2 — section J
  // unmounts the card and fires one more assets announcement: it reloads no pack, and the
  // card's listener is gone from the registry (a leak would pile listeners up across mounts).
  // match-heatmaps 61 → 62 (2026-12-12, zones off by default): +1 — section K mounts the
  // Maps heatmaps panel (the third heatmap host) and reads its zones toggle OFF on a fresh
  // mount; section G was RE-POINTED in place (fresh mount reads the toggle off and paints no
  // zone name, then the toggle paints them on and off again — same three checks as before).
  // match-heatmaps 62 → 66 (2026-12-22, the Match heat/zone click lists the results set): +4 — section F
  // asserts the list read (kind, box, arrival filter, the CT roster), the full-screen popup with the match
  // rows, and no navigation, for a team drill and an All-teams drill; the Match card drag opens the popup (+1 in H).
  // The Communication tab on Match, Profile and Map (2026-12-30, new): 21 checks, the per-player tables, the true zero and no data, the absent and unknown sentences, the card piles and their basis, and the Map tab's cold mount.
  'comms-tabs.dom.mjs': 21,
  'match-heatmaps.dom.mjs': 66,
  'match-panels.dom.mjs': 260, // 258 → 260 (2026-12-12, the World pseudo-weapon filter pins: +2 the fixture's World row reaches no summary total and renders as no weapon row); 40 → 257 (2026-12-11, floor re-pin); 257 → 258 (2026-12-11, the weapons table's canonical expandable row: +1 the single-open pin — opening a second player collapses the first; the disclosure flows re-pinned to row clicks with per-player snapshots, same counts)
  // match-rounds 36 → 40 (2026-12-11, the round-detail kill zones): +3 — the zone
  // columns' header pair after Victim, the two plain-text zone cells (never chips),
  // and the CSS-text pin that the detail grid stacks kills above bomb in one
  // full-width column. The two-detail-parts check was re-named in place (kills
  // first, bomb below — same count); the rest of the gap is drift the floor had
  // lagged, so 40 is a measured observation.
  // match-rounds 40 → 46 (2026-12-14, the paced detail warm): +4 section E4 — the
  // background walk opens no row, reads the rounds in order one the adaptive warm gap
  // step apart (adaptive gaps), a click expands a round the walk has not reached
  // within the same settle (its detail rendered, never the loading line), and that
  // click expands in place with no navigation. The driver executed 42 before the
  // section landed (the two of drift measured on the same run), so 46 = 42 + 4.
  // match-rounds 46 → 47 (2026-12-14, the Kills column reads round_counted_kills):
  // +1 — the pre-match rows carry no kill count (a round that never played has no
  // metric unit, so the cell draws the dash instead of the old subquery's 0); the
  // stored-0 pin moved from the pre-match row to round 1, the first counted round,
  // where the value is unchanged.
  'match-rounds.dom.mjs': 45,
  'match-tabs.dom.mjs': 47, // 17 → 47 (2026-12-11, floor re-pin; +2 the Overview frame-chrome pins)
  // profile-panels 21 → 162 (2026-12-11, floor re-pin)
  // profile-panels 164 → 165 (2026-12-12, zones off by default): +1 — the Profile card's
  // zones toggle reads OFF on a fresh mount once a map is picked (the three-surface pin).
  // 165 → 166 (2026-12-12, the aim split): +1 section F's Accuracy-card pin — the six
  // precision cards mount with stats="accuracy", beside the speed set re-pointed in
  // place at A3 and F. (Lead merge: both waves raised 164 → 165 independently; the
  // executed count is the sum.)
  // 166 → 168 (2026-12-12, the World pseudo-weapon filter pins): +2 — the weapon table and
  // the by-weapon table render no World row from the fixture. (Lead merge: three waves
  // raised this floor independently from the same base; the executed count is the sum.)
  // 168 → 170 (2026-12-12, the card-pile headings): +2 — section F pins each aim pile's
  // centred heading (Speed, Accuracy) beside its card-set pins re-derived in place (Speed
  // 4 → 3 cards after the counter-strafe move; Accuracy 6 after −spray +counter-strafe),
  // and K's openings heading pin re-pointed in place (the pile now draws "Openings"
  // above the table's own heading) — same count there. Measured by a plain run
  // (ALL PASS, 170 ok lines).
  'profile-panels.dom.mjs': 170, // 162 → 164 (2026-12-11, the floor/zones row wrap pins: +2 the absent-before / present-after pair on the Profile positioning card)
  // reports-explorer-panels 10 → 8 (2026-12-11, floor re-pin): the floor had
  // drifted above the driver — measured at 8 by a plain run and re-checked at
  // 8 under `node --test` (the liveness probe's mode); both modes agree.
  // 8 → 7 (2026-12-13): the standalone-route check is dropped with the standalone page.
  'reports-explorer-panels.dom.mjs': 7,
  // zone-sets: the Zone sets editor — 92 checks at its 2026-12-10 opt-in (the driver had no
  // EXPECTED entry; the count is the executed ok/FAIL lines of a plain run).
  // 92 → 101 (2026-12-10, the open-set re-open ruling — "Re-open when there are no unsaved
  // edits"): +9 sections S–V — an announced rewrite of the OPEN set re-opens the pane (its
  // zones are the new ones), unsaved edits leave the pane alone and a Save afterwards writes
  // the user's content over the external change, an announced deletion closes the pane to the
  // pick prompt (no phantom document), and an external deletion never drops an unsaved edit.
  // 101 → 107 (2026-12-11, the content-based re-open — no self/external attribution): +6
  // sections W and X — an external rewrite announcing while this pane's own write is still
  // in flight (and then rejects) still re-opens the clean pane to the rewritten zones, and
  // two back-to-back saves keep the Saved notice and the selected zone (nothing re-opens a
  // pane whose content the announcement just confirmed unchanged).
  // 107 → 117 (2026-12-11, the save mirrors the stored form): +10 — section Y, a user set's
  // own save keeps the Saved notice and the selected zone (renamed label, label typed with
  // spaces, and a set opened from a copy whose zones keep their place key as `name`); and
  // section Z, a Use landing after an adopted rewrite writes no Saved notice over content
  // this pane never saved.
  // 117 → 134 (2026-12-11, the save continuation leaves a moved pane alone): +17 — section
  // AA, an edit landing while a save is in flight (a typed label and a seedHeights floor
  // read completing inside the await) survives it: the pane keeps the heights, stays dirty
  // with Save enabled, draws no Saved notice, and a second save stores what survived;
  // section AB, a successful Use reports Saved (the positive half of Z's guard); and
  // section AC, a cleared user-zone label is stored under the zone name the client check
  // already accepted.
  // 134 → 169 (2026-12-11, the save-continuation guards pinned): +35 — section AD, a save
  // landing after a document switch (another set, then New) writes nothing onto the
  // switched-to pane (still New, no name, no notice) while the write lands on the source
  // set, which still holds it on reopen; section AE, a new set takes its stored id across
  // an edit landing mid-save (the pane reads as the stored row, and the second save
  // UPDATES it — no duplicate row); section AF, heights seeded AFTER the save response
  // land on the in-place mirror (Save re-enables, no Saved notice, a second save stores
  // them); section AG, a rejected save keeps the pane dirty, writes no id, reports the
  // error, and a second save succeeds; and section AH, a zone-less user set's map move
  // survives the save (the pane's select keeps the moved map).
  // 169 → 179 (2026-12-11, the floor seeding guards its band): +10 — section AI, a layer
  // switch landing inside the held elevation read does not re-seed the drawn zone from the
  // other layer's floor: the zone stays in the layer list with its selection intact and the
  // save stores no foreign floor, while the control case still seeds from the band it was
  // drawn under (so the guard cannot pass by never seeding).
  // 179 → 190 (2026-12-11, the map-pick lock and the new-set id): +11 — section AJ, a
  // NEW set's map picker locks the moment it has a zone (the store's own criterion), the
  // switch attempt is inert and the save carries the map the zones were drawn on; and
  // section AK, a clean new-set save takes the returned id, so the pane opens as an edit
  // of the stored row and the second save UPDATES it rather than INSERTing a second row.
  // 190 → 200 (2026-12-11, the open-draft window and the floor-document cache): +10 — the
  // map-pick lock extended to an OPEN draft (section AJ2: authoring starts at Add zone, so
  // a three-vertex draft with no committed zone still locks the select, the switch attempt
  // is inert and the save carries the drawn map), a library change drops the cached floor
  // document so the next draw re-reads the elevation endpoint and seeds from the document
  // served after the change (section AL), and section E gained the origin-rule check: an
  // extracted set with NO zones keeps its picker disabled (reverting mapEditable to the
  // zones-only formula would enable it there while every other check stayed green).
  // 200 → 237 (2026-12-11, the floor/pack invalidation, the hull conversion and the
  // saved-map rule): +37 — section AJ2 gained the add-zone-click check (the one state that
  // discriminates `!addMode` from a draft length: addMode with an EMPTY draft); section AH
  // was rewritten for the owner's rule that a SAVED set keeps its map forever (delete every
  // zone of a stored set and the picker stays disabled, a programmatic move is inert and
  // the save carries the set's own map); sections AM–AU are new — a library change landing
  // INSIDE an in-flight floor read does not re-cache the document it retired (AM), a
  // FAILED floor read is not cached as a document so the next draw reads again (AN), an
  // extraction reloads the map pack the pane could not load before (AO), a vertex drag and
  // a Corner delete keep a game-hull zone's height span (AP, AQ — both edit paths through
  // the one conversion helper), the read-only drag guard and the Zone/Corner delete
  // buttons (AR), a new set's first save locks its map while the picker still works
  // before it (AS), a new set always holds a map to save — pinned at its construction,
  // since startNew refuses a map-less set and the option list has no empty entry (AT), and
  // a vertex drag in flight dies with the document it started on (AU: an adopted rewrite
  // drops the stale drag, while a drag started after the adoption still edits).
  // 237 → 263 (2026-12-11, switching asks first — the owner's ruling): +26 — section I is
  // the owner-ruled REVERSAL of its own earlier pin ("switching sets with unsaved edits
  // switches at once (no discard confirmation)"): another set's row while the pane holds
  // unsaved work opens the shared ConfirmDialog, Cancel/Escape/backdrop all keep the set
  // and the edit, the confirm drops the edit and switches, and the open set's own row is a
  // no-op that never prompts. New is EXEMPT (the owner's "exempt New" addendum): it switches
  // immediately with unsaved edits and no dialog, and a pristine New set then switches to
  // another set without asking — which is what pins the dirty flag's false positive
  // (startNew left the saved key empty against a non-empty map). A typed name on a new set
  // asks only for the SET switch; a bare Add-zone click with no corner does not ask while a
  // half-drawn outline does. Section E gained the clean-pane save that ends it (its
  // zero-zone probe now switches away and back, because a click on the open row no longer
  // re-adopts) and section AD gained the confirm its in-flight-save switch now needs.
  // 263 → 274 (2026-12-11, the pack-reload breadth and the floor-seed generation guard):
  // +11 — AV pins that a zone-set write (this pane's own save or an external announcement)
  // and a library change do NOT reload the radar pack (no meta.json round, the pack
  // standing) while an extraction still does, and AW pins a floor read superseded
  // mid-flight leaving the drawn zone unseeded instead of seeding it from the retired
  // document (the control re-reads and seeds from the post-change one).
  // 274 → 276 (2026-12-11, the floor document is read per draw): +2 — the floor CACHE was
  // removed (its sources are announced inconsistently: the background floor scan writes
  // floor_spots with no event of its own, and the library event fires BEFORE the scan's
  // writes), so AL became "every drawn zone reads the floor document fresh": it gained the
  // no-event second draw (the check that fails if a per-map cache is restored) and its
  // unchanged-document control, and lost nothing — the two draws-with-an-event checks it
  // already had are still there.
  // 276 → 283 (2026-12-11, the zone-set editor's entry default and pack settling): +7 —
  // section A's pick-prompt pin re-points to the default selection (first visible row
  // open, no ?set=), C gains the Origin-first group order and the one-shot check (a
  // filter change never re-selects), U's external-deletion pin re-points to the pane
  // re-selecting the first remaining row (same count), AX pins ?set= winning with an
  // explicit-but-missing id consuming the one-shot, and AY holds meta.json unresolved
  // across a map-changing set click: no no-radar note in flight, the note after the
  // read settles. Section N gained the fixture-cache invalidation its silent ZONES
  // mutation needs now that every mount reads the first set.
  // 283 → 300 (2026-12-11, pan and zoom in the editor): +17 — section AZ records the
  // draw's ctx.setTransform (the view is applied at draw time, never as a CSS
  // transform): the wheel is preventDefault-ed and scales to 1.15 about the cursor
  // through an off-size getBoundingClientRect (the client → backing mapping must
  // carry it), repeated wheels clamp at exactly 8× and 0.5× (the replay camera's
  // floor — recoverability over the no-empty-stage preference) with a wheel AT a
  // clamp changing nothing and falling through un-prevented; the middle-button
  // pointerdown
  // is preventDefault-ed (no autoscroll) and its drag translates the draw by the
  // rect-mapped delta until pointerup; pan and zoom leave a clean set's Save dimmed;
  // while an outline is being drawn both wheel and middle-drag still apply and a
  // corner placed under the view lands at the composed world coordinates; and at
  // zoom the vertex pick holds its 8-canvas-px reach (a 6 px near-miss leaves the
  // document clean — the un-divided tolerance would grab it) while a dead-on
  // left-drag still moves the corner to the composed world coordinates.
  // 300 → 303 (2026-12-11, the editor's chrome keeps a constant screen size): +3 —
  // AZ records every arc radius and every font the selection draw sets: at z > 1 the
  // corner handles land at radius ÷ z (3.5 screen px) and the on-canvas label at
  // 12 ÷ z px, both divided by the SAME z the draw transformed with (un-compensated
  // they render 5·z and 12·z px wide while the pick reach stays 8 screen px).
  // 303 → 309 (2026-12-11, the expand growth pin and the map-switch frame freeze): +6 —
  // section M delivers a stage size change through a ResizeObserver shim (jsdom has
  // neither observer nor layout) and pins that the stage sits on the observer, that
  // the radar sizes itself to the stage box, that canvasStyle recomputes to a LARGER
  // box after the expand toggle (the growth chain's re-measure leg), and that the
  // stage CSS centres the radar vertically; section AY counts clearRect redraws and
  // pins that the map-changing click draws NOTHING while its pack read is in flight
  // (the last coherent frame stays) with exactly one redraw after the read settles.
  // 309 → 311 (2026-12-11, the pan bound): +2 — AZ's large middle-drag stops at
  // the bound (radarview clampPan) and the drawn image still overlaps the backing
  // store at it; the exact +120/+80 drag above stays inside the bound at z 0.5
  // and passes untouched (a translation pin, not a limit pin).
  // 311 → 325 (2026-12-12, the expanded radar covers the stage): +14 — section M's
  // cover block (the owner's ruling): the expanded canvas's CSS box and backing
  // store are the stage box on BOTH axes, the drawn frame uses the cover scale
  // max (contain would band the square frame to 700×700) with centred offsets,
  // a corner placed under cover lands at the composed world coordinates (the
  // click → world path through the same affine the draw records), the cover pan
  // bound brings each cropped edge back into the stage (down/up/right hard drags
  // stop at the re-derived bound), and collapsing returns the contain fit (CSS
  // box, image-sized backing store, the image filling it); the growth pin went
  // from "> before" to the exact stage-box width.
  'zone-sets.dom.mjs': 325,
  // zones-panels: the three Zones panels' coherence rule — a zone-set write landing while
  // a panel is mounted re-reads BOTH the set (labels) and the stored values (cells keyed by
  // the set's zone_key positions), the first delivery and a map change never trigger a
  // spurious values re-read, and an unpicked profile map subscribes to nothing.
  // zones-panels 20 → 23 (2026-12-10, the zone-set epoch): +3 — section F pins a write that
  // lands while the profile panel holds NO subscription (its 'all' pick) re-reading the career
  // values before the pick after it, and the pick adding none; section E's first check moved
  // with it (the unpicked panel now re-reads ON the write, and still fetches no set).
  // zones-panels 23 → 26 (2026-12-10, the label gate): +3 — section G holds the meta read back
  // so the values read settles first, and pins that no fresh value is drawn in a row whose
  // label is still the previous set's, that the fresh values show once the labels land, and
  // that the write costs one values read per panel (the gate never doubles it).
  // zones-panels 26 → 31 (2026-12-11, the per-panel label gate): +5 — section G2 runs the
  // same gated window over the map and the profile panels (neither was observed mid-window:
  // dropping their `if (!labelsStale)` held the panel at its pending state forever and still
  // passed) — no fresh value under the previous set's names in either panel's window, the
  // fresh values once the labels land in both, and one values read per panel across it.
  // zones-panels 31 → 39 (2026-12-11, the apply-time hold with a read in flight): +8 —
  // section G3 issues each panel's values read while the labels are current, holds it in the
  // driver, lands a write and delivers the read inside the gated window: without the
  // apply-time hold the new generation's numbers are drawn under the previous set's names
  // (demonstrated by deleting that one line from all three panels), plus the gate-engaged
  // check, the landing in all three panels and the read count.
  // zones-panels 39 → 47 (2026-12-11, the zones radar): +8 — the three panels now draw their
  // zones (components/ZonesRadar.svelte) instead of rendering a table, so the coherence
  // sections re-point their label/value reads at the radar's text list (.zr-list li, the
  // canvas's text alternative — same two fields the table's row carried), and section H pins
  // what a table could not: the floor selector the multi-floor pack offers, the radar's
  // drawing itself (a recording canvas context reads the fillText calls — a jsdom canvas
  // paints no pixels), each surface's metric (the all-players AGGREGATE for "All players"
  // and for Maps, never a per-player row the view could have summed), and a player pick
  // moving the figure from the aggregate to that player's own metric.
  // zones-panels 47 → 52 (2026-12-11, the zones radar's list mirrors the drawing): +5 —
  // the text list now derives from the same floor-scoped shapes the canvas draws (the
  // owner's "only zones on the selected floor"), so the fixture's zones carry height
  // bounds that place them (Xray and Yankee on the Lower floor, Zulu unplaceable and
  // therefore on both) and section H pins the flip: the radar narrows to the live floor's
  // zones, the list follows it exactly with the figures, the other panels keep their own
  // floor's list, the flip reads nothing, and the list round-trips back to the whole set.
  // zones-panels 52 → 56 (2026-12-11, the radar pack reloads on an extraction announcement):
  // +4 — section I counts meta.json reads over the three mounted radars: the control
  // population, NONE for a zone-set change (it cannot write the pack files — the no-event
  // control), exactly one per radar on an assets announcement, and a second announcement
  // reloading them again.
  // zones-panels 56 → 58 (2026-12-11, the post-unmount subscription teardown): +2 — section I
  // unmounts the radars and fires one more assets announcement: it reloads no pack, and the
  // radars' listeners are gone from the registry (a leak would pile listeners up across mounts).
  // zones-panels 58 → 91 (2026-12-11, the generate machine + the shared control group):
  // the three panels read on Generate only (item 6), so every auto-read pin was re-pointed
  // into the generate world (A/B mount+pick read nothing, B2 one read per Generate with the
  // floor z band on the wire, C control change = dirty/no read, D write = labels move +
  // stale line/no read, D2 kind change/no read, D3 Regenerate lands the figures, E/F the
  // epoch raises dirty instead of reading) and three apply-hold sections were added (G, G2,
  // G3 — a read issued before a write never lands, gated on labelsStale AND the epoch it
  // was issued at), plus H2 (player pick = dirty, Regenerate switches grain) and H3 (Clear
  // and Save image through the onCanvas bridge), and H2b (the team filter's roster is the
  // whole scoreboard, bot included — the heatmap's teamIdsFor parity).
  // 91 → 100 (2026-12-11, pan/zoom on the zones radar): +9 — section J stubs the
  // canvas rect (jsdom's is all zeros) and drives the wheel and a middle-drag on the
  // match radar: the wheel is preventDefault-ed, the stage's fillRect scales by 1.15
  // and translates about the cursor, the middle-drag translates it by the rect-mapped
  // delta while the floor select stays untouched, the draw never calls setTransform
  // (identity context — the screen-size fonts depend on it), label fonts stay on the
  // 8–11 px ladder under zoom, a label's anchor moves with the view, and pan/zoom
  // raise no read and no stale line.
  // zones-panels 100 → 105 (2026-12-11, the float cluster's anchoring): +5 — the
  // cluster (Generate / Regenerate / Save image / Clear, with the stale line over it)
  // rendered inside ZonesRadar's .heat-canvas-wrap, whose --radar-h × aspect cap can make
  // it narrower than the panel, so its bottom-right corner was the radar's and not the
  // panel's; it now renders at the panel root where HeatmapCard renders its .heat-foot.
  // Section A pins the render condition (no radar → no cluster), section K the ancestry in
  // all three panels (a direct child of the panel root, with no .heat-canvas-wrap and no
  // .zr among its ancestors) and the panel roots' declared positioning context.
  // zones-panels 105 → 107 (2026-12-11, the positioning batch): +2 — section A's
  // pre-map pins over the NEW ProfileZones radar reserve (an aspect-1 placeholder
  // beside the map-pick note, the heatmaps' rule) and over ZonesRadar's canvas
  // keeping the default cursor (the stylesheet crosshair is the heatmap's promise
  // of a bbox; the zones radar never takes one).
  // zones-panels 107 → 109 (2026-12-11, the pan bound): +2 — section J's
  // middle-drag pins: a large drag stops at the bound (radarview clampPan) and
  // the stage still overlaps the backing store at it.
  // zones-panels 109 → 117 (2026-12-12, the loading-line freeze and the
  // reserve's fill-model parity): +8 — section A0 holds every first-load
  // meta.json read in the driver (the pack-read gate) and pins that no
  // "loading map pack…" line renders during the flight, that no radar touches
  // its ctx at all (the reserved empty box stands), and that releasing the
  // reads paints each mounted radar exactly once (the profile's reserve paints
  // never); section A's pre-map reserve pin re-points at ZonesRadar's OWN
  // reserve chain (the .zr frame with fitRadar's cap and the pre-pack aspect,
  // captured as a computed-style record) and adds the shared .heat-canvas-wrap
  // width-model rule read, section B compares the record with the loaded
  // radar's — the blank box must be the loaded box; section L holds the pack
  // reads open across an assets announcement (the same pack flow a map/set
  // switch takes) and pins that no line renders and no radar redraws in
  // flight, with exactly one repaint per radar after the release.
  // zones-panels 117 → 118 (2026-12-12, the profile's pre-map note removal): +1 —
  // section A pins that the profile zones panel draws NO pre-map note while it waits
  // (the reserved radar frame is the affordance); the string was the profile's own,
  // so the match and map panels' waits are untouched. The existing "waits at its map
  // pick" pin passes unchanged. Measured by a plain run
  // (ALL PASS, 118 ok lines).
  // zones-panels 119 → 124 (2026-12-21, the zones crosshair and the generated-kind labels):
  // (119 ok lines at HEAD, so the 118 floor was already one short) +5 — section A's default-cursor pin now reads before Generate only (1:1); section B2
  // pins the crosshair (no inline cursor) on the match and map canvases after a bbox kind
  // (+2); section D2 pins that the second line keeps the generated kind word (K/D) after a
  // live kind change and that the stale line still shows (+2); section D3 pins the new
  // kind word (Kills) after Regenerate (+1).
  // zones-panels 124 → 132 (2026-12-22, the Match zone click): +6 section B3 — a bare click on
  // a match zone reads the results once for match 7 with the zone key in the box and the K/D
  // kills+deaths filter, opens the results popup, never navigates, and closing leaves no overlay.
  // Measured by a plain run (countChecks): 132 ok lines, exit 0, no FAIL/UNCAUGHT.
  // zones-panels 132 → 161 (2026-12-30): +29 — section N (leave/return, the Profile map change, a key change
  // without a remount), section O (a read held across a key change or a control change), section P (the heatmap card's key change and held read).
  'zones-panels.dom.mjs': 161,
  // utility-library 0 → 15 (2026-12-21, slice 2 of the utility library): the detail popup's
  // Details button, the snapshot fields, the stale and missing notices, the undetonated notice
  // and the Replay tab's mount (a plain run: 15 ok lines, exit 0, no FAIL/UNCAUGHT).
  // 15 → 74 (utility sound popup): the popup volume and mute control's persistence (7 checks)
  // and the rest of the harness's checks (a plain run: 74 ok lines, exit 0, no FAIL/UNCAUGHT).
  // 74 → 100 (utility library filters and sort): one table of every kind and map, the map and kind
  // filters (toggle off hides rows, the fire toggle draws the molotov icon), the map as the leftmost
  // cell of the rows and the popup header, and the sortable columns (first click, reverse, missing
  // values last, a zero sorts as a value). The popup's header now has nine fields (map first).
  // A plain run: 100 ok lines, exit 0, no FAIL/UNCAUGHT/REJECTION.
  // 100 → 123 (utility library still and filter gaps): a superseded pending still is aborted by a second
  // pin, the still cache survives a popup close and reopen (no refetch) and a different pin fetches its own,
  // two kind groups off together, and a pinned map with no extracted pack gets no map button.
  // 123 → 130 (utility still eye height): the still's request carries the pin's own eye height (no
  // detail_json lookup), and a pin with no eye height sends no request, shows the unavailable text in
  // the overlay, and has no Save button or error state; switching to a pin with an eye loads its still.
  'utility-library.dom.mjs': 130,
  // utility-chips (2026-12-21, the throw chips): NEW at 23 — ThrowChips on its own across the throw
  // states (stance, strength, jump, the speed bands, the direction glyph and its title), and the match
  // view's UtilLogRow rendering the same chips for each state (a plain run: 23 ok lines, exit 0).
  'utility-chips.dom.mjs': 23,
  // utility-replay-audio 0 → 31 (2026-12-21, the utility popup's audio): the sound engine is fed only
  // the thrower's utility sound rows in the loop window, the saved utility volume and mute apply at
  // start (defaults when absent), and the popup control changes only its own pref (a plain run:
  // 31 ok lines, exit 0, no FAIL/UNCAUGHT).
  // utility-replay-audio 31 -> 44 (the replay-sidecar batch: the Settings change made during the start read wins
  // over the stale saved pref; the utility batch: the decoy in the popup, a decoy with no explosion row draws no
  // icon but still feeds its rest row and flight track, and a decoy with its explosion gets one icon at its rest
  // point with no shots). A plain run measures 44 ok lines, exit 0, no FAIL/UNCAUGHT.
  'utility-replay-audio.dom.mjs': 44,
  // copy-button.dom.mjs (new, the shared CopyButton the utility row and popup use): the check on a successful copy,
  // its timer, the refused write reporting the error, and an empty command writing nothing. A plain run measures 9.
  'copy-button.dom.mjs': 9,
  'tab-resize.dom.mjs': 11, // new (2026-12-22, the top-level match switch: the resize count per switch and the hidden match's inert/aria-hidden)
  // export-video.dom.mjs (new, 2026-12-22, the Export video settings popup): 53 → 60 when the
  // interval became a round range (the whole-match default, the round lists, the round-order
  // refusal) and the sound rows became the shared SoundBucketControl (the mute toggles, the
  // source pin). The rest: the replay button wiring, the Start payload per control, the
  // validation block, reopen resets, the X button/Escape, no rendering started by the dialog, and the detached copy.
  // 60 -> 71 (round 2, the popup tabs and settings: the camera choice removed, the drop layers, the team visibility,
  // the per-team and per-player voice rows, the X close, the Export label and the tab panels).
  // 71 -> 77 (round 3: the 420p option and its size, the Attenuation On/Off toggles in place of the select,
  // the player voice rows split by team, the four removed hint texts and the Drops heading gone).
  // 77 -> 79 (round 4: the 420p option became 480p (854 x 480) and the player cards option moved to the top
  // of On-screen layers; a team mute shows its members as muted, the live card rule).
  // 79 -> 84 (round 5, the Quality group in General: the group after Playback with its three
  // On/Off segments and the edge trim select, the defaults, the payload of the new levers, and the reopen reset).
  // 84 -> 81 (the Quality group is removed: the radar backdrop is fixed in the export, not a setting. The
  // General tab is Interval and Playback only; the payload carries no quality key; the reopen reset check is gone).
  // 81 -> 84 (round 6, Skip freeze time as the On/Off pair: the Off-pressed check after the click, the
  // reopen reset to On, and the default Start payload carrying skipFreeze true).
  
  // 84 -> 87 (round 6, the Video quality select in Output: the default Standard, the three options in Output,
  // and the Start payload carries bitrate standard).
  // 87 -> 92 (encoder quality: the Encoder quality select in Output with Best and Faster, default Best, the
  // Start payload carries encoderQuality best and Faster reaches it; the bitrate label reads Bitrate with the
  // labels Low (half), Standard, High (double); the old Video quality label is gone).
  'export-video.dom.mjs': 92,
  // export-progress.dom.mjs (new, 2026-12-23, the Video export progress panel): hidden while idle,
  // the Rendering frame line and the MB written event, Cancel once per click (disabled and inert while cancelling), the done path, and the failed error text.
  // 31 -> 41 (two-window export: the panel follows the export window's reports, Cancel reaches the window, and a window closed mid-export fails the job).
  'export-progress.dom.mjs': 41,
};

// Checks = the drivers' `  ok` / `  FAIL` line protocol plus node:test
// ✔ assertions (voice-engine.dom.mjs). The runner's file-level wrapper
// line (`✔ test/<file>.dom.mjs (…ms)`) is NOT a check — excluding it is
// what makes a dead driver count 0 instead of 1.
export const countChecks = (out) =>
  out
    .split('\n')
    .filter(
      (l) =>
        /^ {2}(?:ok|FAIL) /.test(l) ||
        (/^✔\s/.test(l) && !l.includes('.dom.mjs')),
    ).length;
