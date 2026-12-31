// The one surface a component imports from (AGENTS.md "Helper surface"), as
// 'spectra/helpers'. The helper definitions are in helperdefs.js; this file adds the
// shared display components and the built-ins' own helper modules. Every name here is
// listed in BUILTIN_HELPERS (componentruntime/compile.js).
export * from './helperdefs.js';
// The built-ins' data sources live here, not in helperdefs.js: shared components load that
// file (the replay view among them), and a source's reads must not come with it.
export { economySource } from './economysource.svelte.js';
export { utilitySource } from './utilitysource.svelte.js';
export { duelsSource } from './duelssource.svelte.js';
export { aimSource } from './aimsource.svelte.js';
// the shared display components, and the built-ins' own helper modules. A user component
// reaches it as 'spectra/helpers'; a built-in reaches it the same way. Every name here is
// listed in BUILTIN_HELPERS (componentruntime/compile.js); a name not listed is not importable.
export { getPref } from './services.js';
export { staggerWarm, warmGap, runWhenInputIdle, createWarmQueue, enclosingWarmQueue } from './warm.js';
export { flushRender } from './warm.js';
export { replayHash } from './nav.js';
export { combatPanel } from './builtins/match/combatpanel.svelte.js';
export { matchReads } from './builtins/match/matchreads.svelte.js';
export { splitTable, playerNames } from './builtins/profile/splittable.svelte.js';
export { createPager } from './builtins/profile/paging.svelte.js';
export { default as LoadMore } from './builtins/profile/LoadMore.svelte';
export { activateOnKey } from './keys.js';
export { whenCurrent } from './current.js';
export { progressive } from './progressive.js';
export { readMetrics, readMetricsAsReady } from './metricreads.js';
export { chartToken, colorblindOn } from './chartcolors.svelte.js';
export { teamBarItemStyle } from './chartcolors.js';
export { zoneOutlines } from './components/zonefootprint.js';
export { loadActiveZoneMeta, subscribeActiveZones, zoneEpoch } from './activezones.svelte.js';
export { copyText } from './clipboard.js';
export { parseThrow, throwChips, dirGlyph, setposCommand, throwKey, utilKindOfWeapon, logRowOf } from './throwfacts.js';
export { default as HeatmapCard } from './components/HeatmapCard.svelte';
export { default as HeatControls } from './components/HeatControls.svelte';
export { default as HeatmapScope } from './components/HeatmapScope.svelte';
export { default as HeatMapPicker } from './components/HeatMapPicker.svelte';
export { default as ZonesScope } from './components/ZonesScope.svelte';
export { default as ZonesRadar } from './components/ZonesRadar.svelte';
// The heat/zones shared control vocabulary: the kind groups and the Generate
// filter/dirty-gate helpers the heatmap card and the three Zones panels compose
// through (heatmapshared.js is their one home).
export { KIND_GROUPS, ZONE_KIND_GROUPS, filterKey, teamIdsFor, fetchFilter, zoneDefaults, zoneRegion } from './heatmapshared.js';
// A sideloaded kind is declared once, { id, label, kind: 'heatmap' | 'zones', sql, ... }: the selector
// (HeatControls kinds) and the read (sideloadDef, the definition spectra.getUserHeatmap and
// spectra.getUserZoneValues take) both read that one config.
export { sideloadDef, sideloadId, sideloadControls, zonesKindFromEvents } from './heatkinds.js';
export { default as ZoneEvents } from './components/ZoneEvents.svelte';
export { SQL_FACTS, SQL_ROUNDS, SQL_SWITCHES, SQL_MATCH_MAX_ROUNDS, maxRoundsOf, SQL_MATCH_SCORES, SQL_MATCH_TICK_RATE, SQL_ROUND_KILLS, SQL_ROUND_BOMBS, SQL_ROUND_ECONOMY, SQL_ROUND_SIDE_CLASSES, SQL_ROUND_CHAT, STATE_WORD, cellText, kdaText, matchPres, fill, numOf, parseStamp, unitAsReady, metricCatalog, metricHeader, columnHeader, readDimUnitAsReady, zoneUnit, zoneRasterName, PENDING_UNIT, dimPres, roundOf, teamClass, teamNameOf, weaponTypeLabel } from './builtins/match/panelhelpers.js';
export { mapCells, nOf, sideName } from './builtins/map/mapcells.js';
export { withDiff, withDiffTone } from './builtins/profile/shared.js';
export { PENDING_READ, valueRead, unitRead, metricTitle, dimNumber, scalarOf, unitMax, valueOrNull } from './builtins/match/panelhelpers.js';
export { default as TeamBlock } from './components/TeamBlock.svelte';
export { groupWeapons, isWorldWeapon, isKnifeWeapon } from './weapontypes.js';
export { KILL_TAG_KINDS, groupKillTags, clutchKillTicks } from './builtins/match/combatmodel.js';
export { cell, cellFormat, dimValue, dimsOf, emptyChip, readCell, percentCell, awaitedCell, pendingCell, matchCell, historyRead, defaultCardDefs, resultLetter } from './builtins/profile/shared.js';
export { sortHeaders } from './builtins/profile/sortheaders.svelte.js';
export { findTemplate, scopeReportTemplates, profileReportTemplates, mapReportTemplates, reportFilename, targetReady } from './builtins/reports/shared.js';
export { default as StatusChip } from './components/StatusChip.svelte';
export { default as LoadBox } from './components/LoadBox.svelte';
export { default as MetricCell } from './components/MetricCell.svelte';
export { default as PendingDot } from './components/PendingDot.svelte';
export { default as Slot } from './components/Slot.svelte';
export { default as WinnerCell } from './components/WinnerCell.svelte';
export { default as SideChip } from './components/SideChip.svelte';
export { default as RetryButton } from './components/RetryButton.svelte';
export { default as SortTh } from './components/SortTh.svelte';
export { default as MetricTd } from './components/MetricTd.svelte';
export { default as WeaponCell } from './components/WeaponCell.svelte';
export { default as EmptyTableRow } from './components/EmptyTableRow.svelte';
export { default as EmptyNote } from './components/EmptyNote.svelte';
export { default as ErrorBanner } from './components/ErrorBanner.svelte';
export { default as StatCard } from './components/StatCard.svelte';
// MatchCells: the three leading identifying cells (score line, map link,
// import date) of every table that shows a match.
export { default as MatchCells } from './components/MatchCells.svelte';
export { default as CardPile } from './components/CardPile.svelte';
export { default as MetricStatCard } from './components/MetricStatCard.svelte';
export { default as RateRing } from './components/RateRing.svelte';
export { default as OutcomeChip } from './components/OutcomeChip.svelte';
export { default as ClutchToggles } from './components/ClutchToggles.svelte';
export { default as Donut } from './components/Donut.svelte';
export { default as SuggestInput } from './components/SuggestInput.svelte';
export { default as PlayerPicker } from './components/PlayerPicker.svelte';
export { default as TokenSelect } from './components/TokenSelect.svelte';
export { default as EventPlay } from './components/EventPlay.svelte';
export { default as ProfileLink } from './components/ProfileLink.svelte';
export { default as UtilLogRow } from './components/UtilLogRow.svelte';
export { default as PlayerAvatar } from './components/PlayerAvatar.svelte';
export { default as ProfileBasis } from './components/ProfileBasis.svelte';
export { default as ProfileScope } from './components/ProfileScope.svelte';
export { default as Popover } from './components/Popover.svelte';
export { default as KindFilter } from './components/KindFilter.svelte';
export { default as DataTable } from './components/DataTable.svelte';
export { default as HeatmapLayer } from './components/HeatmapLayer.svelte';
export { default as EChart } from './components/EChart.svelte';
export { default as RoundStrip } from './components/RoundStrip.svelte';
export { default as SubTabs } from './components/SubTabs.svelte';
export { default as TabGroup } from './components/TabGroup.svelte';
