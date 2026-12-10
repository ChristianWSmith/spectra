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
  // The map page's body (the map-view builtin): no map selected.
  panelNoMap: 'No map is selected.',
  // Per-row counts in the directory. Plural forms by count (1 is the singular).
  matchesOne: '1 match',
  matchesMany: '{n} matches',
  roundsOne: '1 round',
  roundsMany: '{n} rounds',
  // The map page's tabs (the map-view builtin): Overview · Economy · Rounds · XvY · Heatmaps.
  tabOverview: 'Overview',
  tabEconomy: 'Economy',
  tabRounds: 'Rounds',
  tabXvy: 'XvY',
  tabHeatmaps: 'Heatmaps',
  // The overview (map-overview): the map's own statistics, pooled over its ready matches.
  overviewMatches: 'Matches',
  overviewRounds: 'Rounds',
  overviewTotals: 'Map totals',
  overviewAvgRound: 'Average round time (s)',
  overviewRoundWins: 'Round win % by side',
  // The economy (map-economy): the buy-class win % per side, and the favourite, underdog and even rates.
  economyBuyHeading: 'Buy-class win %',
  economyRoleHeading: 'Favourite, underdog and even',
  // The rounds (map-rounds): how rounds ended and where the bomb was planted.
  overviewSites: 'Bomb plant sites',
  overviewReasons: 'How rounds ended',
  colWinPct: 'Win %',
  colShare: 'Share',
  // The XvY matrix (map-xvy): one CT win % per (T alive, CT alive) state.
  xvyRowHead: 'T alive',
  xvyColHead: 'CT alive',
  xvyEmpty: 'No counted round on this map yet.',
  noRounds: 'No counted round on this map yet.',
  noPlants: 'No bomb plant on this map yet.',
  sampleRound: '{n} round',
  sampleRounds: '{n} rounds',
  samplePlant: '{n} plant',
  samplePlants: '{n} plants',
  // The statistics read as nothing until a value arrives: the cell's dash, with this title.
  pendingTitle: 'Not computed yet',
};
