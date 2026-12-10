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
};
