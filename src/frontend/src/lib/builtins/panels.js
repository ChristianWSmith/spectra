// The shipped Profile view as builtin components. Each panel is app Svelte compiled by the bundler, so it
// mounts through ComponentFrame's `component` prop (nested mounts from
// ChildFrame, and the Profile component's own frame from the surface). The
// ids live in the reserved builtin namespace (componentbuiltins.js
// BUILTIN_PREFIX). BUILTIN_COMPONENTS (componentbuiltins.js) lists every
// key of BUILTIN_PANELS, labelled from the string catalog, so the Component
// builder shows, edits and restores each one.
import ProfileView from './profile/ProfileView.svelte';
import CareerPanel from './profile/CareerPanel.svelte';
import TrendPanel from './profile/TrendPanel.svelte';
import SidesPanel from './profile/SidesPanel.svelte';
import MapsPanel from './profile/MapsPanel.svelte';
import WeaponsPanel from './profile/WeaponsPanel.svelte';
import HistoryPanel from './profile/HistoryPanel.svelte';
import AimPanel from './profile/AimPanel.svelte';
import AimByWeaponPanel from './profile/AimByWeaponPanel.svelte';
import OpeningsPanel from './profile/OpeningsPanel.svelte';
import OpeningsByMatchPanel from './profile/OpeningsByMatchPanel.svelte';
import ClutchesPanel from './profile/ClutchesPanel.svelte';
import ClutchSituationsPanel from './profile/ClutchSituationsPanel.svelte';
import UtilityPanel from './profile/UtilityPanel.svelte';
import TradesPanel from './profile/TradesPanel.svelte';
import EconomyPanel from './profile/EconomyPanel.svelte';
import TeammatesPanel from './profile/TeammatesPanel.svelte';
import OpponentsPanel from './profile/OpponentsPanel.svelte';
import RecordsPanel from './profile/RecordsPanel.svelte';
// The Positioning tab's career heatmap: the shared heatmap card on the player's career, on one map.
import CareerHeatmapPanel from './profile/CareerHeatmapPanel.svelte';
// The Positioning tab's zone table: the player's career zone values on one map.
import ProfileZones from './profile/ProfileZones.svelte';
import ProfileComms from './profile/ProfileComms.svelte';
import MapPanel from './map/MapPanel.svelte';
import ReportsView from './reports/ReportsView.svelte';
// The Match view's Heatmaps content (the Positioning tab's heatmap panel) and the Openings, Trades and Weapons tabs: each tab
// is a composition, and its panels are mounted by the tab through Child.
import HeatmapPanel from './match/HeatmapsPanel.svelte';
// The Positioning tab's zone table: the match's zone values per player.
import MatchZones from './match/MatchZones.svelte';
import CombatKillTags from './match/CombatKillTags.svelte';
import CombatClutches from './match/CombatClutches.svelte';
// The M7 trades table: one row per player, over the match's trade metrics.
import CombatTrades from './match/CombatTrades.svelte';
// The M6 duels: the openings table and the kill matrices, over the match's opening and kill metrics.
import CombatDuels from './match/CombatDuels.svelte';
import CombatDuelMatrix from './match/CombatDuelMatrix.svelte';
// The M11 aim table: one row per player, over the match's aim metrics (the Aim tab).
import MatchAimEncounters from './match/MatchAimEncounters.svelte';
import MatchAimWeapons from './match/MatchAimWeapons.svelte';
import MatchComms from './match/MatchComms.svelte';
// The round-events grid (DESIGN 4.15): one row per player, one column per round, on the Rounds tab.
import RoundGrid from './match/RoundGrid.svelte';
import MatchTabs from './match/MatchTabs.svelte';
// The Economy and Utility tabs: a composer and the panels it mounts. The
// helpers they import are on the spectra/helpers surface.
import EconOverview from './econ/EconOverview.svelte';
import EconRoundsView from './econ/EconRoundsView.svelte';
import EconCurve from './econ/EconCurve.svelte';
import EconCards from './econ/EconCards.svelte';
import EconRounds from './econ/EconRounds.svelte';
import UtilCharts from './util/UtilCharts.svelte';
import UtilLogView from './util/UtilLogView.svelte';
import UtilLog from './util/UtilLog.svelte';
// The M8 summary table: one row per player and the team footer, over the match's utility metrics.
import UtilSummary from './util/UtilSummary.svelte';
// One component, two panels: the measure prop tells the bars which they are.
import UtilBars from './util/UtilBars.svelte';
// The map page's panels: the overview, the economy, the XvY matrix and the heatmaps (the map-view tabs).
import MapOverview from './map/MapOverview.svelte';
import MapEconomy from './map/MapEconomy.svelte';
import MapXvY from './map/MapXvY.svelte';
import MapHeatmaps from './map/MapHeatmaps.svelte';
import MapZones from './map/MapZones.svelte';
import MapComms from './map/MapComms.svelte';
// The Match view's panels: the overview, rosters, scoreboard, rounds, details and
// facts. Their shared helpers are in ./match/panelhelpers.js.
import MatchOverview from './match/MatchOverview.svelte';
import MatchRosters from './match/MatchRosters.svelte';
import MatchScoreboard from './match/MatchScoreboard.svelte';
import MatchRounds from './match/MatchRounds.svelte';

export const PROFILE_VIEW_ID = 'profile';
// The Maps view's fallback (the map page's placed-or-default body; Phase 0 placeholder).
export const MAP_VIEW_ID = 'map-view';
// The map page's tab panels (the map-view builtin mounts them): the overview (totals, round
// wins, rounds and bombs), the economy (buy classes and roles), the XvY matrix and the heatmaps.
export const MAP_OVERVIEW_ID = 'map-overview';
export const MAP_ECONOMY_ID = 'map-economy';
export const MAP_XVY_ID = 'map-xvy';
export const MAP_HEATMAPS_ID = 'map-heatmaps';
// The map page's Reports tab: the Reports builtin over the map's own scope.
export const MAP_REPORTS_ID = 'map-reports';
const REPORTS_VIEW_ID = 'match-reports';

// The Match tabs' component ids (the Match view mounts the tab components
// directly, with its context).
export const MATCH_TABS_ID = 'match';
const MATCH_TRADES_ID = 'match-trades';
const MATCH_DUELS_ID = 'match-duels';
const MATCH_DUEL_MATRIX_ID = 'match-duels-matrix';
const MATCH_AIM_ENCOUNTERS_ID = 'match-aim-encounters';
const MATCH_AIM_WEAPONS_ID = 'match-aim-weapons';
const MATCH_COMMS_ID = 'match-comms';
const MATCH_ROUND_GRID_ID = 'match-round-grid';

// The Economy and Utility tabs' ids (the Match view mounts the composers).
const ECONOMY_OVERVIEW_ID = 'match-economy-overview';
const ECONOMY_ROUNDS_ID = 'match-economy-rounds-view';
const ECON_CURVE_ID = 'match-economy-curve';
const ECON_CARDS_ID = 'match-economy-cards';
const ECON_ROUNDS_ID = 'match-economy-rounds';
const UTIL_CHARTS_VIEW_ID = 'match-utility-charts-view';
const UTIL_LOG_VIEW_ID = 'match-utility-log-view';
const UTIL_LOG_ID = 'match-utility-log';
const UTIL_SUMMARY_ID = 'match-utility-summary';
const UTIL_DAMAGE_ID = 'match-utility-damage';
const UTIL_BLIND_ID = 'match-utility-blind';
const UTIL_SMOKES_ID = 'match-utility-smokes';

// The Match view's six panels.
const MATCH_OVERVIEW_ID = 'match-overview';
const MATCH_ROSTERS_ID = 'match-rosters';
const MATCH_SCOREBOARD_ID = 'match-scoreboard';
const MATCH_ROUNDS_ID = 'match-rounds';

export const BUILTIN_PANELS = Object.freeze({
  [PROFILE_VIEW_ID]: ProfileView,
  [MAP_VIEW_ID]: MapPanel,
  [MAP_OVERVIEW_ID]: MapOverview,
  [MAP_ECONOMY_ID]: MapEconomy,
  [MAP_XVY_ID]: MapXvY,
  [MAP_HEATMAPS_ID]: MapHeatmaps,
  // The Map view's Positioning tab's zone table (the map's zones as the subject).
  'map-zones': MapZones,
  // The Map view's Communication tab (the map's pooled voice talk, a card pile).
  'map-comms': MapComms,
  // The Map view's Reports tab (the same Reports builtin, the map scope).
  [MAP_REPORTS_ID]: ReportsView,
  'profile-career': CareerPanel,
  'profile-trend': TrendPanel,
  'profile-sides': SidesPanel,
  'profile-maps': MapsPanel,
  'profile-weapons': WeaponsPanel,
  'profile-history': HistoryPanel,
  'profile-aim': AimPanel,
  'profile-aim-byweapon': AimByWeaponPanel,
  'profile-openings': OpeningsPanel,
  'profile-openings-bymatch': OpeningsByMatchPanel,
  'profile-clutches': ClutchesPanel,
  'profile-clutches-situations': ClutchSituationsPanel,
  'profile-utility': UtilityPanel,
  'profile-trades': TradesPanel,
  'profile-economy': EconomyPanel,
  'profile-teammates': TeammatesPanel,
  'profile-opponents': OpponentsPanel,
  'profile-records': RecordsPanel,
  'profile-positioning': CareerHeatmapPanel,
  // The Profile view's Positioning tab's zone table (the player's career zones on one map).
  'profile-zones': ProfileZones,
  // The Profile view's Communication tab (the player's career voice talk, a card pile).
  'profile-comms': ProfileComms,
  // The Match view's Reports tab (the composed report and its panels).
  [REPORTS_VIEW_ID]: ReportsView,
  [MATCH_TABS_ID]: MatchTabs,
  'match-heatmap': HeatmapPanel,
  // The Match view's Positioning tab's zone table (the match's zones as the subject).
  'match-zones': MatchZones,
  'match-combat-kill-tags': CombatKillTags,
  'match-combat-clutches': CombatClutches,
  [MATCH_TRADES_ID]: CombatTrades,
  [MATCH_DUELS_ID]: CombatDuels,
  [MATCH_DUEL_MATRIX_ID]: CombatDuelMatrix,
  [MATCH_AIM_ENCOUNTERS_ID]: MatchAimEncounters,
  [MATCH_AIM_WEAPONS_ID]: MatchAimWeapons,
  [MATCH_COMMS_ID]: MatchComms,
  [MATCH_ROUND_GRID_ID]: RoundGrid,
  [ECONOMY_OVERVIEW_ID]: EconOverview,
  [ECONOMY_ROUNDS_ID]: EconRoundsView,
  [ECON_CURVE_ID]: EconCurve,
  [ECON_CARDS_ID]: EconCards,
  [ECON_ROUNDS_ID]: EconRounds,
  [UTIL_CHARTS_VIEW_ID]: UtilCharts,
  [UTIL_LOG_VIEW_ID]: UtilLogView,
  [UTIL_LOG_ID]: UtilLog,
  [UTIL_SUMMARY_ID]: UtilSummary,
  [UTIL_DAMAGE_ID]: UtilBars,
  [UTIL_BLIND_ID]: UtilBars,
  [UTIL_SMOKES_ID]: UtilBars,
  [MATCH_OVERVIEW_ID]: MatchOverview,
  [MATCH_ROSTERS_ID]: MatchRosters,
  [MATCH_SCOREBOARD_ID]: MatchScoreboard,
  [MATCH_ROUNDS_ID]: MatchRounds,
});

// builtinPanelById is the compiled component of a panel id, or null.
export function builtinPanelById(id) {
  return Object.hasOwn(BUILTIN_PANELS, id) ? BUILTIN_PANELS[id] : null;
}

// BUILTIN_CHROME declares the chrome a builtin's frame draws around it (the `chrome`
// prop of ComponentFrame, which the frame turns into a class):
//   'panel' (the default, not listed) the frame draws the panel box;
//   'bare'  no outer box: the component supplies its own cards or sections, and each card is the box.
// Only the builtins that are not 'panel' are listed. The key is the builtin id.
export const BUILTIN_CHROME = Object.freeze({
  'profile-career': 'bare',
  'profile-utility': 'bare',
  'profile-trades': 'bare',
  'profile-economy': 'bare',
  'profile-comms': 'bare',
  'profile-records': 'bare',
  // The card piles: a pile draws no box of its own, so its frame must not draw
  // one either — a panel box around a row of boxes reads as a pile inside an
  // outer panel (the owner's "card pile on panel").
  [MATCH_OVERVIEW_ID]: 'bare',
  'profile-openings': 'bare',
  'profile-clutches': 'bare',
  'profile-aim': 'bare',
  [ECON_CARDS_ID]: 'bare',
  [MAP_OVERVIEW_ID]: 'bare',
  [MAP_ECONOMY_ID]: 'bare',
  'map-comms': 'bare',
});

// builtinChromeById is the declared chrome of a builtin id: 'panel' or 'bare'.
export function builtinChromeById(id) {
  return Object.hasOwn(BUILTIN_CHROME, id) ? BUILTIN_CHROME[id] : 'panel';
}
