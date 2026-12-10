// strings/heatmaps.js — Heatmaps view chrome (controls, legend, hints)
// Extracted from views/Heatmaps.svelte (Strings Stage 3, Sweep-B); values
// are plain strings with {arg} placeholders — compose at the call site with
// fill() from strings/index.js (the catalog contract).
// Audit: node --test src/lib/strings-audit.test.js   (from frontend/)

export const heatmaps = {
  dismissError: 'Dismiss error', // the ✕ inside the load/generate alert
  kindLabel: 'Kind',
  floorLabel: 'Floor', // field label + the floor group's aria-label
  playerLabel: 'Player',
  allPlayers: 'All players',
  teamLabel: 'Team', // the team filter: final side, regardless of side at round
  allTeams: 'All teams',
  sideLabel: 'Side at round',
  bothSides: 'Both',
  roundsFrom: 'Rounds from',
  roundsTo: 'Rounds to',
  allRounds: 'All', // both round-range selects' open-bound option
  controlsChanged: 'controls changed — press Regenerate to redraw the heatmap',
  bboxHint:
    'Drag a box on the map to open the replay events inside exactly that region. A single click\n        opens the square you clicked, padded to the splat’s reach.',
  noRowsSuffix: ' has no event rows behind it — a drag or click opens nothing.',
  saveImage: 'Save image', // the floating Save on the radar card (V8e)
  clearHeatmap: 'Clear', // the floating Clear: drops the generated raster back to the pre-generate state
  // Builtin panel copy.
  kindOverview: "Overview",
  kindGrenadeThrown: "Grenade thrown",
  kindGrenadeDetonation: "Grenade detonation",
  regionFiltered: "filtered by region",
  regionNotApplied: "region not applied",
  noMapName: "map name unknown — heatmap overlay unavailable",
  loadingMapPack: "loading map pack…",
  timeWeighted: "time-weighted seconds · live play",
  killsMinusDeaths: "kills − deaths (net)",
  roundRangeError: "First round can’t be higher than the last round.",
  generating: "Generating…",
  regenerate: "Regenerate",
  generate: "Generate",
  generatePrompt: "Pick a kind and rounds, then hit Generate to draw the heatmap.",

  // Builtin panel copy.
  mapNotFound: "map not found for {map} — overlay only, no map image",
  mapNoTransform: "map data for {map} has no transform — overlay only, no map image",
  mapNoRadar: "map data for {map} has no map image — overlay only",
  zonesToggle: "Zones",
  zonesMissing: "no zone set is active for {map} — the radar and heatmap still work",
  zonesReextract: "zone outlines for {map} need the map pack re-extracted",
  noEventRows: "{kind} has no event rows behind it — nothing to query, so the click did not open the replay",
  bboxLabel: "bbox ({x0}, {y0}) → ({x1}, {y1})",

  // The region list: a drag or click on the Profile and Maps heatmaps opens the events inside the box.
  listHint: "Drag a box to list the events inside it; a click lists its square.",
  listTitle: "{kind} · {count} events in selection",
  listLoading: "reading the events in this selection…",
  listEmpty: "no events inside this selection",
  listShowing: "showing {shown} of {total}",
  listKindKills: "kills",
  listKindDeaths: "deaths",
  listKindDamage: "damage",
  listKindKd: "kills and deaths",
  listGrenadeThrown: "{util} thrown",
  listGrenadeDet: "{util} detonated",
  listDamage: "{dmg} damage",
  listFlagHeadshot: "headshot",
  listFlagWallbang: "wallbang",
  listFlagSmoke: "through smoke",
  listFlagBlind: "blind",
  listColMatch: "Match",
  listColRound: "Round",
  listColTime: "Time",
  listColWho: "Player",
  listColWhat: "Event",
  listColWhere: "Where",
  listReplay: "Open the replay at this event",

  // Builtin panel copy.
  unitCount: "count",

};
