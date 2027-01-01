// The user-component compiler: Svelte 5 source → a mountable component,
// in the webview, lazily.
//
// - The compile itself runs in a Web Worker (ruling 47): compileclient.js
//   sends the source to compile.worker.js, which holds svelte/compiler and
//   loads it on the first compile, never at launch. This module does the
//   rest on the calling thread: the import rewrite, the refusal wording and
//   the cache. Nothing else in src/ may import svelte/compiler statically
//   (componentcompile.test.js pins that).
// - The compiler's output imports Svelte's runtime by bare specifier,
//   which a module evaluated from a string cannot resolve. rewriteModule
//   turns every import into a lookup in ONE registry (RUNTIME_MODULES)
//   that hands back the app's OWN runtime instance, so user and app
//   components share reactivity, context and the scheduler. The registry
//   loaders are dynamic imports too: a flags module (`flags/legacy`,
//   `flags/async`) flips a runtime flag when evaluated, so it is evaluated
//   only when a compiled module actually imports it — the same moment
//   ESM would have evaluated it.
// - Compiled modules are cached in memory, keyed by a hash of the source
//   (the entry keeps the source and a hit compares it, so a collision can
//   never mount the wrong component). Only source is ever stored.
// - checkComponentSource is the save-time check: compile + rewrite, no
//   evaluation, the answer {ok, line, column, message}. Runtime failures
//   are the frame's job (ComponentFrame.svelte), not this module's.
//
// Builtin components are app source compiled by the bundler; they never
// pass through here.

import * as S from '../strings/index.js';
import { compileWork, compileRequested } from './compileclient.js';
// The Svelte runtime modules below are already in the app bundle (the app's
// own components import them), so they are imported statically: a dynamic
// import of a module that is also static splits nothing. The flags modules
// stay dynamic on purpose: evaluating one flips a runtime flag, so it must
// run only when a compiled module imports it. The helper barrel stays dynamic
// (helperbarrel.js) so that loading this module outside the bundler is safe.
import * as svelteClientRuntime from 'svelte/internal/client';
import * as svelteDiscloseVersion from 'svelte/internal/disclose-version';
import * as svelteInitOperations from 'svelte/internal/init-operations';
import * as svelteRoot from 'svelte';
import * as svelteStore from 'svelte/store'; // the main bundle holds it already (tiledetailstore.js)

// The registry: every specifier a compiled user module may import. The
// runes-only compile emits client and disclose-version (flags/async only
// in async mode); flags/legacy is kept for the legacy-mode runtime but no
// runes output imports it. The public svelte modules are what a user's
// own <script> may import. Anything else is refused at check time.
const RUNTIME_MODULES = {
  'svelte/internal/client': () => svelteClientRuntime,
  'svelte/internal/disclose-version': () => svelteDiscloseVersion,
  // Svelte 5.63 emits this bare import at the top of DOM components; it sets up
  // the DOM operations once, so a static import splits nothing (client runtime).
  'svelte/internal/init-operations': () => svelteInitOperations,
  'svelte/internal/flags/legacy': () => import('svelte/internal/flags/legacy'),
  'svelte/internal/flags/async': () => import('svelte/internal/flags/async'),
  svelte: () => svelteRoot,
  'svelte/animate': () => import('svelte/animate'),
  'svelte/easing': () => import('svelte/easing'),
  'svelte/events': () => import('svelte/events'),
  'svelte/motion': () => import('svelte/motion'),
  'svelte/reactivity': () => import('svelte/reactivity'),
  'svelte/store': () => svelteStore,
  'svelte/transition': () => import('svelte/transition'),
};

export const RUNTIME_SPECIFIERS = Object.freeze(Object.keys(RUNTIME_MODULES));

// --- the helper surface -----------------------------------------------------
// BUILTIN_HELPERS is THE surface a component imports from, whether it is built
// in or user-written (AGENTS.md "Helper surface"). A component imports it as
// HELPERS_SPECIFIER ('spectra/helpers'); the only other specifiers a component
// may import are the Svelte runtime modules in RUNTIME_MODULES above. Every export
// a component may take is listed in `names` with a line on what it is for; a name
// not listed is refused at save. The module lives in builtinhelpers.js, the one
// barrel for app helpers, shared components and the built-ins' own helpers.
// The list has no writes: stored data changes only through the spectra prop
// (ReadApi), never through an import. builtinedits.test.js pins that every
// listed name is exported by the barrel.
export const HELPERS_SPECIFIER = 'spectra/helpers';
// provideHelperModule is a test seam: a node driver whose services are scripted hands in
// the namespace the surface should resolve to (its bundled copy), so the built-ins read the
// script. The app never calls it.
const providedHelpers = new Map();
export function provideHelperModule(key, namespace) {
  providedHelpers.set(key, namespace);
}
const HELPERS_KEY = 'src/lib/builtinhelpers.js';
export const BUILTIN_HELPERS = Object.freeze({
  [HELPERS_KEY]: {
    load: () => (providedHelpers.has(HELPERS_KEY) ? Promise.resolve(providedHelpers.get(HELPERS_KEY)) : import('./helperbarrel.js')),
    names: {
    rollingMean: 'the mean of each value and the w-1 before it (null until w values exist, and for any window with a missing value)',
    positiveMax: 'the largest value, or 1 when none is above zero (a chart axis top)',
    percentOfMax: 'a value as a percent of a maximum, clamped to 0..100 (null without a value or a positive maximum)',
    zipLongest: 'two lists paired by position, to the longer one’s length (a missing entry is undefined)',
    runsBy: 'a list split into its runs of consecutive items with the same key',
    linePath: 'the SVG path of a series on a chart box (slot centres, scaled to a maximum, with top and bottom padding)',
    xOf: 'the x of slot i among n on a chart box of width w (slot centres)',
    yOf: 'the y of a value on a chart box of height h, scaled to a maximum, with top and bottom padding',
    ringSlices: 'the arcs of values on a ring (length and dash offset of each share of the total)',
    sqrtShade: 'a cell’s 0 to 1 shade: the square root of its value over the maximum',
    verdictOutcome: 'a round’s buy verdict: favorite, upset, even, unknown or noWinner',
    cutClassesOf: 'the corner-cut ribbon classes of a round: the winning team and the side it played',
    withSubHash: 'the route hash of a match sub-tab, keeping or dropping the query, or null when not this match',
    throwsByKey: 'the grenade throws of a throw read, parsed and keyed by throwKey',
    kindMix: 'a list of throws counted by grenade kind, in display order',
    onceReporter: 'a failure reporter that reports only the first failure of a panel, while it is current',
    signedFmt1: 'a number to one decimal with a plus or a minus sign',
    diffTone: 'the colour class of a signed value: favourable above zero, unfavourable below, neutral otherwise',
    directionTone: 'a signed value’s colour by its metric’s direction: a lower-is-better value flips its sign first, no direction carries no colour',
    pairDiff: 'the difference of two values (with minus without), or null when either is missing',
    displayScale: 'a stored value at display scale (a percent stored as a fraction is shown 0 to 100)',
    resultLetter: 'a match’s result letter: W for a win, L for a loss',
    fmtDisplayValue: 'a value already at display scale (a percent is 0 to 100) formatted by its format tag',
    escapeHtml: 'text escaped for HTML (its characters as numeric entities)',
    tickRateOf: 'a match’s stored tick rate, or null when it is not positive (no data: a dash, never a guessed 64)',
    readAsReady: 'one metric read for this match as a progressive unit, keyed by subject or a chosen key; it never fails, a failed read is state failed',
    settledValue: 'a stateful read’s settled value; a failed slot rejects with its cause',
    knownNumber: 'a stored number, or null when missing or not finite (a dash, never 0)',
    reportSlot: 'a progressive slot’s fail handler: report the failure to the frame',
    sortedRoster: 'a roster read as player rows, CT then T then no side, by name',
    toList: 'a value as a list: an array as it is, one value as a one-item list, nothing as an empty list',
    parseJsonArray: 'the JSON array a string holds, or an empty list when it holds none',
    toggleIn: 'a list with an item added when absent or removed when present',
    filterSummary: 'a checkbox filter’s closed wording: all, none, or the checked options joined',
    replayAround: 'open a match’s replay at a tick, looped around its entry and following a player',
    NODATA_READ: 'the read of a cell with no stored value (the yellow no-data dot)',
    PENDING_READ: 'the read of a cell still in flight (the pending dot)',
    PENDING_PRES: 'the presentation of a cell still in flight (the pending marker)',
    valueRead: 'the read of one stored value: no data when it is missing',
    unitRead: 'one cell of a metric unit as its read: pending, failed, the stored value, or no data',
    metricTitle: 'a cell’s or header’s tooltip: its formula (or metric name), the engine’s error, after an optional label',
    markBestFn: 'a best-mark test over a player list: isBest(metric, steam)',
    directionNames: 'the metric names whose catalog direction is higher or lower (a Set; empty until the catalog lands)',
    bestDimMarks: 'the best stored value of each (metric, dim) over the fresh units (lowest where lower is better)',
    isBestDim: 'whether a (metric, dim) cell’s value is the best mark of its pair (a tie marks every tied cell)',
    dimNumber: 'one (subject, dim) cell’s stored number, or null when absent',
    scalarOf: 'a one-row metric read’s value as a number, or null unless fresh',
    unitMax: 'the largest finite stored value of a fresh metric unit, or null',
    valueOrNull: 'a presentation’s value when it is a value, else null',
    TeamBlock: 'a player table’s block for one team: a head row in the team colour, then the rows',
    rowOf: 'one result row shaped into an object by a column spec',
    indexBy: 'a list of records keyed by one of their fields',
    bySide: 'a value of a pair, by side (ct or t)',
    groupBy: 'a list grouped into a Map by a key function, in list order',
    sideBySteam: 'each roster steam id to its side',
    matchPath: 'the route of a match',
    matchTab: 'the route of a match tab',
    roundsTabHash: 'the route of a match’s rounds table (Match rounds) at a round',
    openRoundsTab: 'open a match’s rounds tab at a round',
    openUtilityLog: 'open a match’s Utility throw log filtered to grenade types, with a round expanded',
    openEconRoundsTab: 'open a match’s economy rounds sub-tab with that round’s gear expansion asked open',
    openReplay: 'open a match’s replay with its route extras (tick, loop, follow, back)',
    openMatch: 'open a match’s view',
    SQL_ROUND_SPANS: 'the match rounds read (number, winner and span of each round)',
    roundsOf: 'the round objects of a rounds read',
    rosterOf: 'the roster objects of a roster read',
    namesOf: 'the team names of a teams read over a roster',
    sideSwitchesOf: 'the side switch count of a match read',
    maxRoundsOf: 'the match’s regulation length (mp_maxrounds) of a match read, null when the demo did not carry it',
    sideClassOf: 'the side colour class (side-ct / side-t), or empty',
    asTick: 'a tick read strictly: absent values are NaN, never zero',
    buildEconRows: 'the economy rows of a match from the economy query',
    economyReads: 'the economy of one match as progressive slots: each piece (rows, rounds, names, side switches, winner) is handed to apply as its read settles',
    DASH: 'the one dash a missing cell shows',
    econColumns: 'one side’s equip and net value of an economy row',
    econValue: 'one economy value of an economy row, by metric',
    entryLoopAround: 'the loop span around a replay entry',
    entryLoopSpan: 'the loop span between two ticks',
    fmt1: 'a number to one decimal',
    fmtInt: 'a whole number with grouping',
    fmtMoney: 'money with its sign',
    fmtMs: 'milliseconds as seconds',
    fmtZeroDash: 'a count of nothing as a dash',
    followPlayer: 'open the replay following a player',
    SQL_ROSTER: 'the match roster read (humans only, name order)',
    SQL_TEAMS: 'the team names read',
    chatClock: 'a chat line’s clock, RD-prefixed in a round',
    chatTag: 'a chat line’s speaker tag ([ALL], [CT], [T])',
    hashOf: 'a route hash from a path and its query',
    isSteam: 'a SteamID64 (17 digits): a link target, else not one',
    isKnife: 'whether a weapon name is a knife',
    isKnifeWeapon: 'whether a weapon name is the stored knife (every knife model is one name)',
    lossPips: 'the loss-bonus pips of a stored loss bonus (null when not stored)',
    gearLoadout: 'one player’s gear for the gear table: knives and the C4 left out, in its side’s order',
    gearLoadoutLines: 'one player’s gear split for the gear table: the guns and armour line, then the rest',
    moneyResetIndexes: 'the money-reset rounds of a match',
    openPlayer: 'open a player’s profile',
    playerSideAt: 'the side (ct or t) a player held in a round, from the stored round sides; empty when unknown (the chat tag’s side)',
    playerTeamClass: 'the team colour class of a player by name or steam id (never the side colour)',
    roundWinnerName: 'the team name of a round’s stored winner (rounds.winner_team), empty when the round has none',
    roundWinnerTeam: 'the winning team’s key (ct or t) of a round from its stored winner_team, empty when the round has none',
    roundScoreAt: 'the stored running team score {ct, t} through a round from the match_round_score rows, null when missing',
    roundClock: 'a round time as a clock',
    playClock: 'a tick as time into the gameplay of its round: from the freeze end, freeze excluded (the dash inside freeze or without a freeze end)',
    roundWinTick: 'the tick a round’s point was scored (its round_end row); the round itself runs to its roundEndTick, the tick before the next round starts',
    roundPlayRange: 'a round’s replay range {from, to}: its start tick to the tick before the next round starts; the last round’s to is LAST_TICK (null when unknown)',
    roundIndexLabel: 'a round’s number label',
    roundsByNumber: 'a match’s rounds keyed by number',
    roundScoreLabel: 'a round’s picker label from its running score ({ct, t} or null), RD<n> | <ct>-<t> or a dash',
    roundStartTick: 'the start tick of a round',
    separatorFlags: 'where a half or overtime separator falls (rows, and the match’s regulation length; null draws none)',
    teamNames: 'the team display names',
    scoreline: 'THE match score line: the two team names around the final score (team_X 13–7 team_Y)',
    mapPath: 'the route of one map’s page (#/map/:name), or null for a name with no valid map id',
    teamClass: 'the team colour class of a team by its final side',
    roundCutClasses: 'the classes of a round button cut into team and side halves',
    teamNameOf: 'a side’s team name (ct or t), or the fallback for any other side',
    compareAsc: 'from sortstate.js',
    latestOnly: 'from current.js',
    loadForMatch: 'from current.js',
    loadThen: 'from current.js',
    whileCurrent: 'from current.js',
    errText: 'from services.js',
    listedPlayers: 'from players.js',
    matchKey: 'from viewstate.svelte.js',
    matchRecord: 'from viewstate.svelte.js',
    mapKey: 'from viewstate.svelte.js',
    playerKey: 'from viewstate.svelte.js',
    remember: 'from viewstate.svelte.js',
    seed: 'from viewstate.svelte.js',
    DEFAULT_CARDS: 'from metricorder.js',
    composedSequence: 'from metricorder.js',
    inSequence: 'from metricorder.js',
    isRawId: 'from metricorder.js',
    rawItems: 'from metricorder.js',
    sigmaOf: 'from metricorder.js',
    liveMetricState: 'from metricstate.js',
    metricPresentation: 'from metricstate.js',
    metricStateTitle: 'from metricstate.js',
    metricStateWord: 'from metricstate.js',
    liveMetrics: 'from metricslive.svelte.js',
    economySource: 'from economysource.svelte.js',
    aimSource: 'the Combat aim reads for one match (the roster and team names, the match-scope metrics and the per-weapon metrics the composer passes, and the metric catalog) as progressive slots: a subtab composer calls it once at its top level',
    duelsSource: 'the Combat duels’ reads for one match as progressive slots (roster, teams, switches, the openings rates and side metrics, or the kill grid and its totals, by option): a subtab composer calls it once at its top level',
    utilitySource: 'the Utility tab’s reads for one match as progressive slots (rows, rounds, names, side switches, round scores, players, tick rate, pending): a subtab composer calls it once at its top level',
    liveIconManifest: 'the equipment and map icon manifest as reactive state: read .value in the template or a $derived (null until the first load, then the manifest; the empty one when icons are not extracted). It re-reads after each CS2 extraction',
    iconURL: 'the icon URL for a canonical equipment name from a loaded manifest, or null (show the text instead)',
    fmtBytes: 'from fmt.js',
    fmtDate: 'from fmt.js',
    fmtDuration: 'from fmt.js',
    fmtMetric: 'from fmt.js',
    fmtPatch: 'from fmt.js',
    fmtPercent: 'from fmt.js',
    plural: 'from fmt.js',
    CONTROL_SELECTOR: 'from keys.js',
    openRow: 'from keys.js',
    toggleExpanded: 'the expandable-row toggle: one expanded row at a time ({ multiple: true } keeps several)',
    seedExpanded: 'the expandable-row opener: the row the URL asks open, once its rows are known',
    HEAT_CORE_KINDS: 'from heatkinds.js',
    HEAT_GRENADE_DET_KINDS: 'from heatkinds.js',
    HEAT_GRENADE_THROW_KINDS: 'from heatkinds.js',
    heatKindLabel: 'from heatkinds.js',
    utilKindLabel: 'from heatkinds.js',
    heatRegionTakesBBox: 'from heatkinds.js',
    DEATH_STOPS: 'from heatramp.js',
    HEAT_STOPS: 'from heatramp.js',
    rampCss: 'from heatramp.js',
    signedRampCss: 'from heatramp.js',
    loadMapPack: 'from components/mapxform.js',
    zoneOutlines: 'from components/zonefootprint.js (the zone outlines of a zone meta, by label)',
    loadActiveZoneMeta: 'from activezones.svelte.js (the map’s active zone set as a zone meta, a Promise)',
    subscribeActiveZones: 'from activezones.svelte.js (the map’s active zone meta, re-read on every zone-set change)',
    runWork: 'from workstate.svelte.js',
    entryLoopSpanAround: 'from nav.js',
    clutchLoopSpan: 'from nav.js',
    LAST_TICK: 'the loop end meaning the demo’s last tick (-1), for entryLoopSpan / ?loop=FROM,-1: from nav.js',
    KILL_TAG_DIST_DEF: 'from definitions.js',
    KILL_TAG_KIND_TITLES: 'from definitions.js',
    MATCH_TABS: 'from router.js',
    matchTabSlug: 'from router.js',
    S: 'the strings catalog (S.area.key), the one copy every built-in reads',
    fmt2: 'a helper a built-in takes from spectra/helpers',
    getPref: 'one stored preference (read)',
    replayHash: 'the route to a replay at a point',
    combatPanel: 'the data layer of a Combat panel: the match’s list with its side data, the error line and the replay a row opens',
    splitTable: 'the data of a profile split table (sides, maps, weapons) for the player, reloaded on change',
    playerNames: 'the player list as names by steam id (pass () => spectra), with the read of a name cell (pending until the list lands)',
    matchReads: 'a match’s roster and team names (pass () => spectra): its two reads join a progressive set, and nameRead(side, fallback) is a team name’s Slot state',
    progressive: 'a set of reads that draw at once and fill in as each settles: a slot is pending, value, nodata or failed; a slot can wait on another',
    createPager: 'a load-more pager for a paged table: how many rows show, and the step that adds the next page',
    activateOnKey: 'keyboard activation of a clickable row (Enter, and Space unless enterOnly)',
    whenCurrent: 'a promise callback that runs only while its load is current',
    readMetrics: 'read several stored metrics by name, a failed read shown as its own state',
    readMetricsAsReady: 'read several stored metrics by name, each handed to a callback as it settles',
    chartToken: 'a CSS colour token of the page, read for a chart (re-read on a theme switch)',
    colorblindOn: 'whether the colourblind mode is on, reactive: a derivation that calls it re-runs on the switch',
    teamBarItemStyle: 'the ECharts itemStyle of a team bar: its colour, striped with a decal when given a stripe colour',
    SQL_FACTS: 'the stored facts read of the details panel',
    SQL_ROUNDS: 'the rounds read of the rounds panel',
    SQL_SWITCHES: 'the side-switch count read',
    SQL_MATCH_MAX_ROUNDS: 'the regulation length read (mp_maxrounds)',
    SQL_MATCH_SCORES: 'the stored team scores read of the match scoreboard',
    SQL_MATCH_TICK_RATE: 'the match tick rate read',
    SQL_ROUND_KILLS: 'a round’s kill rows read',
    SQL_ROUND_BOMBS: 'a round’s bomb rows read',
    SQL_ROUND_ECONOMY: 'a round’s economy rows read',
    SQL_ROUND_SIDE_CLASSES: 'a round’s side class rows read',
    SQL_ROUND_CHAT: 'a round’s chat rows read',
    STATE_WORD: 'the words of a metric state (calculating, failed, out of date)',
    cellText: 'one stored value as its cell text',
    kdaText: 'a player’s kills/deaths/assists line as cell text',
    matchPres: 'one stored value’s cell presentation (value, dash or state)',
    cellValue: 'one stored value, or null when not fresh',
    fill: 'fill a {placeholder} in catalog copy',
    numOf: 'a stored value as a number (NaN when absent)',
    parseStamp: 'the stored import time, read as Go wrote it',
    unitAsReady: 'one metric read for this match as a unit, untracked: it settles into its progressive slot and does not hold the frame',
    readDimUnitAsReady: 'one metric read for this match partitioned by dim, untracked: the unit of a progressive slot',
    metricCatalog: 'the metric catalog as a Map by name (spectra.stateful.listMetrics); a failed read is an empty Map',
    metricHeader: 'a metric’s column header: its short name, else its title, else its name',
    columnHeader: 'a table column’s header: its literal label, else its metric’s header once the catalog has landed',
    PENDING_UNIT: 'the unit of a read still in flight: no rows, every cell pending (a unit map starts as this)',
    dimKey: 'the key of one (subject, dim) stored value in a partitioned read',
    barRow: 'one team’s bar of a card: a 0..1 fraction as its percent text and a clamped width',
    dimPres: 'one (subject, dim) stored value’s cell presentation (value, dash or state)',
    roundOf: 'one stored round row, shaped for the panel',
    sortRows: 'the chained sort of the scoreboard',
    teamBlocks: 'a player list grouped into its CT, T and no-side blocks, in that order',
    bestMarks: 'the best stored value of each metric over a player list (lowest where lower-is-better)',
    isBestMark: 'whether a player’s stored value is the best mark of its metric',
    toggleSortStack: 'the header sort rule: a header flips the primary key, or becomes it',
    groupWeapons: 'a player’s weapons grouped by weapon type, each by kills (grenades left out)',
    isWorldWeapon: 'is this the World pseudo-weapon (world/self deaths) — a weapon statistic never surfaces it',
    weaponTypeLabel: 'the display label of a weapon type',
    KILL_TAG_KINDS: 'the kill tag kinds',
    groupKillTags: 'group kill tags into duels',
    clutchKillTicks: 'the kill ticks of a clutch',
    cell: 'one stored value as a table cell',
    dimValue: 'one dimension value of a breakdown',
    dimsOf: 'the dimensions of a breakdown',
    emptyChip: 'the failed-metric mark shown for an empty breakdown',
    readCell: 'the cell of a whole-subject read (one value per player)',
    percentCell: 'the cell of a whole-subject percent read, on the 0..100 scale a ring draws',
    ringPres: 'a value cell scaled from a 0..1 fraction to the 0..100 scale a ring draws (other cells as they are)',
    awaitedCell: 'the cell of a read that may still be in flight: the pending marker until it arrives, then its cell',
    pendingCell: 'the cell of a read that has not arrived yet: the pending marker (neither the dash nor a chip)',
    matchCell: 'the cell of one match’s stored read: the pending marker until that match has settled, then its cell',
    historyRead: 'a match-history panel’s reads for one player: the catalog and the profile, then one slot per match (progressive)',
    defaultCardDefs: 'the profile-scope definitions of the default career cards',
    BUY_CLASSES: 'the buy classes in display order (pistol, eco, hero, force, full)',
    mapCells: 'the map panels’ cell helpers over their reads Map (rowsOf, rowOf, presOf, titleOf)',
    nOf: 'the count under a card: a row’s extra column as “{n} one|many”, or a dash',
    sideName: 'a side’s label (CT or T) as the match’s side name',
    withDiff: 'a subject’s with-minus-without difference of two stored values (a missing side is no difference)',
    withDiffTone: 'the colour of a with-minus-without difference, by the catalog direction of its “with” metric',
    cellFormat: 'the formatter of a metric value cell, by its catalog format (percent scaled, else fmtMetric)',
    sortHeaders: 'a table’s header sort: the sort stack, its primary key and direction, aria-sort, and the header click (a column’s default direction on a new column)',
    findTemplate: 'find a report template by id',
    profileReportTemplates: 'the report templates a Player Profile can render (the career scope only)',
    mapReportTemplates: 'the report templates a Map view can render (the map scope only)',
    scopeReportTemplates: 'the report templates of one scope (match, profile or map)',
    reportFilename: 'the file name of a report export',
    targetReady: 'whether a report target is ready to render',
    StatusChip: 'the state chip (a component)',
    LoadBox: 'the loading shell (a component)',
    MetricCell: 'the body of a stored-value table cell: the value, or the grey dot while pending, the yellow dot for no data, the red dot for failed',
    PendingDot: 'the pending marker, a read still in flight: a 6 px grey dot inline in text, or with box, filling a box it is given and centred in it (a component)',
    Slot: 'one value from one read: the grey dot while pending, the value, the yellow dot for no data, the red dot for failed or not applicable (a component; read, format, fallback, failed, box)',
    WinnerCell: 'the winner chip of a round: the team name, or the side',
    SideChip: 'the CT or T side chip: the side word, capitalized (a component; side, label, title)',
    RetryButton: 'the button a panel shows beside a failed read, to load it again',
    SortTh: 'a sortable table header cell (the view keeps its own sort state)',
    MetricTd: 'a numeric table cell that shows one stored value',
    WeaponCell: 'a weapon table cell: the gun icon sized to the row (the name as tooltip), or the name as text when there is no icon',
    EmptyTableRow: 'the one row a table shows when it has nothing to list (a red dot for a failed metric, or the text)',
    EmptyNote: 'the line a panel shows where there is nothing to show (its text is the children)',
    ErrorBanner: 'the one error line a panel shows (its text is the children)',
    StatCard: 'a stat card (a component)',
    MatchCells: 'the three leading cells of a row that shows a match: the score line, the map link and the import date (a component; slot renders the pending or no-data marker in all three)',
    CardPile: 'the card pile of a view: its required centred heading (label), over a bare row of cards (stat cards) that share one layout (a component)',
    MetricStatCard: 'a stat card of one stored metric: its title and doc, and its value as a MetricCell (a component)',
    RateRing: 'a percent rate as a ring, or its state as a cell (a component)',
    OutcomeChip: 'a clutch outcome as a won or lost status chip (a component)',
    ClutchToggles: 'the won and lost toggles of a clutch list, bound to the caller’s state (a component)',
    SuggestInput: 'a suggestion input (a component)',
    PlayerPicker: 'a player picker (a component)',
    TokenSelect: 'a token select (a component)',
    EventPlay: 'a replay play control for one event (a component)',
    ProfileLink: 'a link to a player’s profile (a component)',
    PlayerAvatar: 'a player’s profile picture as a circle; nothing when the player has no picture (a component)',
    LoadMore: 'the load-more button under a paged table (a component)',
    Donut: 'a percent donut ring with its centre figure (a component)',
    Popover: 'a popover (a component)',
    KindFilter: 'a multi-select kind dropdown: a trigger and a checkbox panel of kinds (a component)',
    UtilLogRow: 'one grenade row of the utility throw log: the thrower, throw chips, damage, blind, affected, the zones and the copy-setpos button (a component)',
    DataTable: 'the one scrolling data table: thead and tbody snippets (and an optional tfoot), class and wrapClass (a component)',
    HeatmapLayer: 'a heatmap layer (a component)',
    zoneOutlines: 'the zone outlines of a zone meta: a status and the drawable zones. Zones come from the map’s active zone set: pass await loadActiveZoneMeta(map), not a map pack’s meta',
    loadActiveZoneMeta: 'the map’s ACTIVE zone set as the zone meta zoneOutlines reads: a Promise (the set the map uses: the user’s choice, else the extracted set; empty when it has none). Zones are never read from a map pack',
    subscribeActiveZones: 'subscribe(map, fn): fn gets the map’s active zone meta now and after each zone-set change; returns the unsubscribe',
    zoneEpoch: 'the count of zone-set changes this process has seen: read it in a $effect so the read re-runs after a zone set changes — a subscription alone misses a change that lands while nothing is held',
    logRowOf: 'one throw-log row: the utility row’s fields, its paired throw and the stored zones of the throw and the detonation (throwfacts.js)',
    zoneOf: 'the zone stored on an event row’s linkage: the row’s own zone field, or the linkage named by the second argument (attackerZone / victimZone on a kill-shaped row), or null when it has none (no active zone set, or no stored position) — it never resolves geometry',
    copyText: 'write text to the clipboard (rejects when the platform refuses)',
    parseThrow: 'a grenade_throw row’s detail_json read into the throw contract fields (null when absent)',
    throwChips: 'the chips a parsed throw shows, one per known aspect (strength, stance, jump, movement, direction)',
    dirGlyph: 'a throw direction code as its codicon and rotation in degrees, or null',
    setposCommand: 'the console pair that reproduces a throw: setpos_exact and setang_exact, six decimals, or null',
    throwKey: 'the join key of a throw row and a utility row: tick, thrower and kind',
    utilKindOfWeapon: 'the utility kind a grenade weapon name pairs as',
    HeatmapCard: 'the heatmap card: controls, zone table, radar and region drill (a component)',
    sideloadDef: 'from heatkinds.js: a sideloaded kind config { id, label, kind: "heatmap" | "zones", sql, negativeSql?, positiveLabel?, negativeLabel? } as the definition the sideloaded read takes, with the view’s params',
    sideloadId: 'from heatkinds.js: the selector id of a sideloaded kind (user:<id>)',
    sideloadControls: 'from heatkinds.js: the selector groups and labels of a list of sideloaded kind configs, for HeatControls’ kinds and ZonesRadar',
    HeatmapScope: 'the heatmap scope: the one composition every heatmap built-in declares ({ kind: match|map|career, ... }); content only (a component)',
    ZonesScope: 'the zones scope: the one composition every Zones built-in declares ({ kind: match|map|career, ... }); content only (a component)',
    HeatMapPicker: 'the map picker of a pooled heatmap or zones view: all or one map, bound to the host (a component)',
    HeatControls: 'the ONE control group of a heat surface: kind, side at round, team, player, rounds from/to and floor fields, bound to the host (a component)',
    ZonesRadar: 'the Zones radar: the active zone set drawn over the map pack, each zone filled at its figure and labelled with its name and figure, plus its text list (a component)',
    KIND_GROUPS: 'the heatmap kind selector’s groups: core kinds and comms, then grenade thrown, then detonation',
    ZONE_KIND_GROUPS: 'the zones kind selector’s groups: the heatmap groups without comms (zones have no comms population)',
    zoneRegion: 'a zones-radar click’s region as a bbox: the zone’s drawn loops (region plus holes) and their bounds, or null',
    ZoneEvents: 'the heat-events list popup of a zone click: scope (career, map or match), the request { kind, box, filter } and the close (a component)',
    filterKey: 'the key a generated raster’s controls are compared under (the dirty gate)',
    teamIdsFor: 'the steamIds of the roster rows on a chosen final side (bots included); undefined when no team is picked',
    fetchFilter: 'the fetch filter for one Generate: round range, player, side, team list and the floor’s z band',
    zoneDefaults: 'the control record a Zones panel starts from and restores to (controls plus its generated read)',
    zoneUnit: 'a zone-value read’s rows as the unit vocabulary dimPres reads (fresh, keyed by subject and dim)',
    zoneRasterName: 'the default filename of a zone radar’s PNG: zones-<map or map>-<date>.png',
    EChart: 'a chart over ECharts (a component)',
    RoundStrip: 'the round progression strip, one cell per round (a component)',
    SubTabs: 'the second-level tab bar of a view: its items, the selected id and onselect (a component)',
    TabGroup: 'the one tab group: a tab strip (level top) or subtab strip (level sub), the panes of its items (each with optional subtabs), mount-on-first-show then kept warm-hidden, and the premount walk; the caller keeps the picks (selected, subOf) and draws each pane (a snippet pane(id, sub))',
    staggerWarm: 'the staggered warm walk: apply one item per step over a queue built once by the caller (apply, isCurrent, flush); the gap after each item is adaptive (measured cost, shared frame); returns the cancel the effect cleanup runs',
    warmGap: 'the adaptive warm gap in ms after a step that cost mountMs (the floor in frames, or the share of that cost)',
    runWhenInputIdle: 'run a callback now, or once pending input is handled (the warm walk defers its next step while a click or key waits)',
    createWarmQueue: 'a pushable warm queue one walk drains: push(step) queues a step and starts the walk when idle, drop() empties the queue and stops the walk (a TabGroup provides its own)',
    enclosingWarmQueue: 'the warm queue of the nearest enclosing TabGroup, or undefined outside one: a content group pushes its row warms into it (call during init)',
    flushRender: 'flush the Svelte render: flushRender(fn) runs fn and flushes the updates it wrote; flushRender() flushes pending updates (the time it takes is a mount cost)',
    ProfileBasis: 'the basis line of a Profile panel: its own text when given, otherwise nothing (a component)',
    ProfileScope: 'the Profile scope controls (window, map, side) and their chips, as a row (a component)',
    rate: 'a 0..1 fraction as an integer percent (one decimal below a denominator of 20)',
    ratio: 'K/D as a ratio with two decimals',
    perRound: 'a per-round value (KPR, DPR, APR) with two decimals',
    adr: 'damage per round as an integer, grouped (fmt.js fmtInt)',
    ms: 'a time in milliseconds, as seconds with one decimal (fmt.js fmtMs)',
    angle: 'degrees with one decimal and a degree sign',
    money: 'dollars, rounded and grouped, with a minus sign before the dollar sign (fmt.js fmtMoney)',
    count: 'an integer with a thousands separator (fmt.js fmtInt)',
    delta: 'a signed change in its own unit (zero carries no sign)',
    duration: 'a length of time as m:ss, or h:mm:ss from an hour on (fmt.js fmtClock)',
    date: 'a timestamp as “N d ago” under seven days, else a day and month',
    cellState: 'the state of a value cell: a value or no data',
    },
  },
});

// loadRuntimeModule gives the module object one import reads: a runtime
// module as it is, a helper as only its listed names (or the whole namespace
// when `'*'` is listed).
async function loadRuntimeModule(key) {
  if (Object.hasOwn(RUNTIME_MODULES, key)) return RUNTIME_MODULES[key]();
  const h = BUILTIN_HELPERS[key];
  const m = await h.load();
  if (Object.hasOwn(h.names, '*')) return m;
  const out = {};
  for (const n of Object.keys(h.names)) out[n] = m[n];
  return out;
}

// compilerRequested reports whether a compile has been asked for in this
// process — false until the first user-component compile (the "not loaded
// at launch" pin reads it).
export function compilerRequested() {
  return compileRequested();
}

// --- errors -----------------------------------------------------------------

// CompileCancelledError: the author stopped the compile (the Cancel button,
// ruling 47). Nothing was written; the message is the catalog's sentence.
export class CompileCancelledError extends Error {
  constructor() {
    super(S.components.compileCancelled);
    this.name = 'CompileCancelledError';
  }
}

// ComponentSourceError is a refusal of the SOURCE (a compile error or an
// import the registry cannot provide), positioned by 1-based line/column
// (0 when the position is unknown). Its message is already user-facing.
export class ComponentSourceError extends Error {
  constructor(message, line, column) {
    super(line > 0 ? S.fill(S.components.sourceAtLine, { line, err: message }) : message);
    this.name = 'ComponentSourceError';
    this.detail = message;
    this.line = line;
    this.column = column;
  }
}

// The compiler's message carries a trailing documentation link line —
// keep the sentence only.
function compilerMessage(e) {
  return String((e && e.message) || e).split('\n')[0].trim();
}

// Position of the first occurrence of a quoted specifier in the source,
// so an import refusal points at its own line.
function specifierPosition(source, spec) {
  for (const q of ["'", '"']) {
    const i = source.indexOf(q + spec + q);
    if (i >= 0) {
      const before = source.slice(0, i);
      const line = before.split('\n').length;
      return { line, column: i - before.lastIndexOf('\n') - 1 };
    }
  }
  return { line: 0, column: 0 };
}

// --- the rewrite (pure) ------------------------------------------------------

// rewriteModule turns the compiler's ESM output into a function body that
// takes `__runtime` (specifier → module namespace) and returns the
// component. Returns {body, specs} with specs in import order, or throws
// {unknownSpecifier} for an import outside the registry. Only the leading
// import block is rewritten (the compiler hoists every import there), so
// markup text that happens to start a line with "import" is never touched.
export function rewriteModule(js, known = RUNTIME_SPECIFIERS) {
  const allowed = new Set(known);
  const specs = [];
  const head = [];
  let rest = js;
  // Leading import statements, one at a time (a statement may wrap lines).
  // A clause never contains a quote or a semicolon, so a match can never
  // run on into the next statement.
  const BARE = /^\s*import\s*(['"])([^'"]+)\1\s*;?[ \t]*(?:\r?\n|$)/;
  const FROM = /^\s*import\s*([^'";]*?)\s*from\s*(['"])([^'"]+)\2\s*;?[ \t]*(?:\r?\n|$)/;
  for (;;) {
    let whole;
    let clause = '';
    let spec;
    const bare = rest.match(BARE);
    const from = bare ? null : rest.match(FROM);
    if (bare) [whole, , spec] = bare;
    else if (from) [whole, clause, , spec] = from;
    else break;
    // A component imports the helper surface as HELPERS_SPECIFIER and the
    // Svelte runtime by its own specifier. Anything else (a relative path,
    // an app module, a package) is refused. Built-ins and user components
    // share this rule.
    let key = spec;
    if (spec === HELPERS_SPECIFIER) key = HELPERS_KEY;
    else if (!allowed.has(spec)) {
      const err = new Error('unknown runtime import: ' + spec);
      err.unknownSpecifier = spec;
      throw err;
    }
    if (clause && Object.hasOwn(BUILTIN_HELPERS, key)) checkHelperNames(key, spec, clause);
    if (!specs.includes(key)) specs.push(key);
    const ref = `__runtime[${JSON.stringify(key)}]`;
    if (clause) head.push(importBinding(clause.trim(), ref));
    rest = rest.slice(whole.length);
  }
  let body = rest
    .replace(/^export\s+default\s+function\b/m, 'const __default = function')
    .replace(/^export\s+(?=(?:async\s+)?function\b|const\b|let\b|var\b|class\b)/gm, '')
    .replace(/^export\s*\{[^}]*\}\s*;?[ \t]*$/gm, '');
  if (!/const __default = function/.test(body)) {
    throw new Error('compiled module has no default component export');
  }
  body = head.join('\n') + '\n' + body + '\nreturn __default;\n';
  return { body, specs };
}

// checkHelperNames refuses a built-in's import of a name the helper does not
// list (ruling 45): a default, a namespace, or each named binding must be in
// the helper's `names`. The error carries the name and the module specifier.
function checkHelperNames(key, spec, clause) {
  const names = BUILTIN_HELPERS[key].names;
  const refuse = (name) => {
    const err = new Error('helper name not listed: ' + name);
    err.unknownName = name;
    err.unknownSpecifier = spec;
    throw err;
  };
  let c = clause.trim();
  const def = c.match(/^([\w$]+)\s*(?:,\s*|$)/);
  if (def) {
    if (!Object.hasOwn(names, 'default')) refuse('default');
    c = c.slice(def[0].length).trim();
  }
  if (c.startsWith('*')) {
    if (!Object.hasOwn(names, '*')) refuse('*');
  } else if (c.startsWith('{')) {
    for (const part of c.replace(/^\{|\}$/g, '').split(',')) {
      const p = part.trim();
      if (!p) continue;
      const m = p.match(/^([\w$]+)(?:\s+as\s+[\w$]+)?$/);
      if (!m) throw new Error('unsupported import clause: ' + clause);
      if (!Object.hasOwn(names, m[1])) refuse(m[1]);
    }
  }
}

// importBinding renders one import clause as a const over the registry
// entry: `* as $`, `{ a, b as c }`, `def`, and `def, { a }` / `def, * as ns`.
function importBinding(clause, ref) {
  const out = [];
  let c = clause;
  const def = c.match(/^([\w$]+)\s*(?:,\s*|$)/);
  if (def) {
    out.push(`const ${def[1]} = ${ref}.default;`);
    c = c.slice(def[0].length).trim();
  }
  if (c.startsWith('*')) {
    const ns = c.match(/^\*\s*as\s+([\w$]+)$/);
    if (!ns) throw new Error('unsupported import clause: ' + clause);
    out.push(`const ${ns[1]} = ${ref};`);
  } else if (c.startsWith('{')) {
    const inner = c.replace(/^\{|\}$/g, '').trim();
    const parts = inner
      .split(',')
      .map((p) => p.trim())
      .filter(Boolean)
      .map((p) => {
        const m = p.match(/^([\w$]+)(?:\s+as\s+([\w$]+))?$/);
        if (!m) throw new Error('unsupported import clause: ' + clause);
        return m[2] ? `${m[1]}: ${m[2]}` : m[1];
      });
    out.push(`const { ${parts.join(', ')} } = ${ref};`);
  } else if (c) {
    throw new Error('unsupported import clause: ' + clause);
  }
  return out.join('\n');
}

// --- compile + check ---------------------------------------------------------

// legacyRefusal words a legacy-syntax refusal (a compile reply, compileclient
// → compilecore.js) through the catalog.
function legacyRefusal(reply) {
  return new ComponentSourceError(S.fill(S.components.legacyRefused, { err: reply.message }), reply.line, reply.column);
}

// compileSource compiles in the worker, then rewrites on this thread; throws
// ComponentSourceError for anything the author must fix, and
// CompileCancelledError when the author stopped the compile.
async function compileSource(source, filename, builtinDir = null, opts = {}) {
  const reply = await compileWork(String(source), filename, opts);
  if (reply.cancelled) throw new CompileCancelledError();
  if (!reply.ok) {
    if (reply.legacy) throw legacyRefusal(reply);
    throw new ComponentSourceError(reply.message, reply.line, reply.column);
  }
  const js = reply.js;
  try {
    return { ...rewriteModule(js, RUNTIME_SPECIFIERS), refs: reply.refs || { components: [], metrics: [], untracked: [] } };
  } catch (e) {
    if (e && e.unknownName) {
      const pos = specifierPosition(String(source), e.unknownSpecifier);
      throw new ComponentSourceError(
        S.fill(S.components.helperNameRefused, { name: e.unknownName, module: e.unknownSpecifier }),
        pos.line,
        pos.column,
      );
    }
    if (e && e.unknownSpecifier) {
      const pos = specifierPosition(String(source), e.unknownSpecifier);
      throw new ComponentSourceError(
        S.fill(S.components.importRefused, { name: e.unknownSpecifier }),
        pos.line,
        pos.column,
      );
    }
    throw new ComponentSourceError(compilerMessage(e), 0, 0);
  }
}

// checkComponentSource is the save-time syntax check: compile + rewrite
// without evaluating anything. {ok: true} or {ok: false, line, column,
// message} (line/column 1-based, 0 when unknown; message is the bare
// reason — the caller positions it).
export async function checkComponentSource(source, filename = 'Component.svelte', builtinDir = null, opts = {}) {
  try {
    const { refs } = await compileSource(source, filename, builtinDir, opts);
    // Every component's references must be trackable by name (the store guards renames and
    // deletes with them). Built-ins get no exemption: the same rule applies to both.
    const [first] = refs.untracked;
    if (first) return { ok: false, line: first.line, column: first.column, message: first.message };
    return { ok: true, refs };
  } catch (e) {
    if (e instanceof ComponentSourceError) {
      return { ok: false, line: e.line, column: e.column, message: e.detail };
    }
    throw e;
  }
}

// --- load + cache ------------------------------------------------------------

// sourceHash: two independent 32-bit FNV-1a lanes + the length — a cache
// KEY, not an integrity check (the entry's source is compared on a hit).
export function sourceHash(source) {
  const s = String(source);
  let a = 0x811c9dc5;
  let b = 0x01000193 ^ s.length;
  for (let i = 0; i < s.length; i++) {
    const c = s.charCodeAt(i);
    a = Math.imul(a ^ c, 0x01000193);
    b = Math.imul(b ^ c, 0x01000193) ^ (b >>> 15);
  }
  return (a >>> 0).toString(16).padStart(8, '0') + (b >>> 0).toString(16).padStart(8, '0') + s.length.toString(16);
}

const cache = new Map(); // hash -> {source, promise}

// loadComponent resolves to the mountable component for `source`
// (compiled once per distinct source per process). A source refusal
// rejects with ComponentSourceError; a module-evaluation error rejects
// with the thrown error. Source refusals stay cached (the same source
// fails the same way); any other failure (the compiler chunk did not
// load, the module threw while evaluating) is dropped so the next mount
// retries.
export function loadComponent(source, filename = 'Component.svelte', builtinDir = null) {
  // A built-in (builtinDir set) and a user component with the same source
  // compile differently (only a built-in may import helpers), so the key
  // carries the directory.
  const key = sourceHash(source) + '|' + (builtinDir || '');
  const hit = cache.get(key);
  if (hit && hit.source === source) return hit.promise;
  const promise = (async () => {
    const { body, specs } = await compileSource(source, filename, builtinDir);
    const runtime = {};
    // Sequential, in import order: evaluation order matters for the
    // flag modules exactly as it would under ESM.
    for (const spec of specs) runtime[spec] = await loadRuntimeModule(spec);
    return new Function('__runtime', body)(runtime);
  })();
  cache.set(key, { source, promise });
  promise.catch((e) => {
    if (e instanceof ComponentSourceError) return;
    const entry = cache.get(key);
    if (entry && entry.promise === promise) cache.delete(key);
  });
  return promise;
}

