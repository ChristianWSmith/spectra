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
  noMatchesTitle: 'No matches on this map',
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
  // The map page's tabs (the map-view builtin): Overview · Economy · Player Advantage · Positioning · Reports.
  tabOverview: 'Overview',
  tabEconomy: 'Economy',
  tabXvy: 'Player Advantage',
  tabPositioning: 'Positioning',
  tabCommunication: 'Communication',
  // The Communication basis line: the ready matches on the map with readable voice, out of all of them.
  commBasis: '{n} of {m} matches on this map with readable voice',
  commBasisOne: '{n} of {m} match on this map with readable voice',
  commBasisNone: 'No match on this map has readable voice, out of {m}',
  tabReports: 'Reports',
  // The overview (map-overview): the map's own statistics, pooled over its ready matches.
  // Each pile's label is its visible, centred heading — and its accessible name.
  overviewMatches: 'Matches',
  overviewRounds: 'Rounds',
  overviewTotals: 'Map totals',
  overviewAvgRound: 'Average round time (s)',
  overviewRoundWins: 'Round win % by side',
  // The buy-class win % per side: a card is "{side} {cls}" (CT Pistol), a pile "{side} buy-class win %".
  buyCardLabel: '{side} {cls}',
  buyCardsLabel: '{side} buy-class win %',
  overviewRoles: 'Favourite and underdog',
  overviewBombs: 'Bomb plant and defuse',
  // The bomb sites as the rows name them (the site codes), and their cards.
  siteA: 'A',
  siteB: 'B',
  bombPlantA: 'A Plant',
  bombPlantB: 'B Plant',
  bombDefuseA: 'A Defuse',
  bombDefuseB: 'B Defuse',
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
  samplePlanted: '{n} planted',
  // The statistics read as nothing until a value arrives: the cell's dash, with this title.
  pendingTitle: 'Not computed yet',
};
