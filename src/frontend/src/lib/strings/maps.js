// strings/maps.js — the Maps pillar's chrome: the map directory (#/maps), one map's
// page (#/map/:name) and its placeholder panel. Values are plain strings with {arg}
// placeholders — compose at the call site with S.fill(S.maps.slot, { arg }).
// Audit: node --test src/lib/strings-audit.test.js   (from frontend/)

export const maps = {
  title: 'Maps',
  directoryHint: 'Every map in your library. Open one to see everything known about it.',
  emptyTitle: 'No maps yet',
  emptyBody: 'Import a match and its map appears here.',
  openMapTitle: 'Open {map}',
  mapH1Unknown: 'Map',
  backToMaps: 'Maps',
  logoAlt: '{map} logo',
  // The map page's body (the map-view builtin): no map selected, and the utility section.
  panelNoMap: 'No map is selected.',
  utilTitle: 'Utility',
  utilEmpty: 'No match on this map has a throw log yet.',
  loadMoreMatches: 'Load {n} more matches',
  // One match's block in the map's utility log: the teams and the final score, linked to the match.
  matchHead: '{ct} {scoreCt} – {scoreT} {t}',
  openMatchTitle: 'Open this match',
  // Per-row counts in the directory. Plural forms by count (1 is the singular).
  matchesOne: '1 match',
  matchesMany: '{n} matches',
  roundsOne: '1 round',
  roundsMany: '{n} rounds',
  // The map page's tabs (the map-view builtin): Overview · XvY · Heatmaps · Utility.
  tabOverview: 'Overview',
  tabXvy: 'XvY',
  tabHeatmaps: 'Heatmaps',
  // The overview (map-overview): the map's own statistics, pooled over its ready matches.
  overviewMatches: 'Matches',
  overviewRounds: 'Rounds',
  overviewAvgRound: 'Average round time (s)',
  overviewRoundWins: 'Round wins',
  overviewPistol: 'Pistol rounds',
  overviewSites: 'Bomb plant sites',
  overviewReasons: 'How rounds ended',
  overviewBuy: 'Buy classes',
  colSide: 'Side',
  colWinPct: 'Win %',
  colRounds: 'Rounds',
  colShare: 'Share',
  colPlants: 'Plants',
  colReason: 'Ended by',
  colBuy: 'Buy',
  colClass: 'Class',
  colCount: 'Count',
  // The XvY matrix (map-xvy): each cell is one alive state of the two sides.
  xvyHeading: 'XvY win rate',
  xvyCtTitle: 'CT perspective',
  xvyTTitle: 'T perspective',
  xvyOwn: 'Own alive',
  xvyEnemy: 'Enemy alive',
  xvyNoteShare: 'Share of rounds won from each state.',
  xvyNoteReached: 'A round reaches a state at freeze end or after a kill.',
  xvyEmpty: 'No counted round on this map yet.',
  noRounds: 'No counted round on this map yet.',
  noPlants: 'No bomb plant on this map yet.',
  sampleN: 'n {n}',
  // The statistics read as nothing until a value arrives: the cell's dash, with this title.
  pendingTitle: 'Not computed yet',
};
