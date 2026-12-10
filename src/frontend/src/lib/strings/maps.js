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
  // The map page's placeholder (the map-view builtin, until map statistics arrive).
  panelTitle: 'Map statistics',
  panelPending: 'Map statistics arrive in a later phase.',
  panelNoMap: 'No map is selected.',
  // Per-row counts in the directory. Plural forms by count (1 is the singular).
  matchesOne: '1 match',
  matchesMany: '{n} matches',
  roundsOne: '1 round',
  roundsMany: '{n} rounds',
};
