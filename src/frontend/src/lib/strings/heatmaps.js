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
  // The Zones panels' own status line (the heatmap's controlsChanged names the
  // heatmap): it covers BOTH stale axes a zone figure has — a control change and
  // a zone-set write that moved the keys under the read.
  zoneControlsChanged: 'zones out of date — press Regenerate to redraw',
  noRowsSuffix: ' has no event rows behind it — a drag or click opens nothing.',
  saveImage: 'Save image', // the floating Save on the radar card (V8e)
  clearHeatmap: 'Clear', // the floating Clear: drops the generated raster back to the pre-generate state
  // Builtin panel copy.
  kindOverview: "Overview",
  kindGrenadeThrown: "Grenade thrown",
  kindGrenadeDetonation: "Grenade detonation",
  regionNotApplied: "region not applied",
  noMapName: "map name unknown — heatmap overlay unavailable",
  loadingMapPack: "loading map pack…",
  timeWeighted: "time-weighted seconds · live play",
  killsMinusDeaths: "kills − deaths (net)",
  roundRangeError: "First round can’t be higher than the last round.",
  generating: "Generating…",
  regenerate: "Regenerate",
  generate: "Generate",

  // Builtin panel copy.
  mapNotFound: "map not found for {map} — overlay only, no map image",
  mapNoTransform: "map data for {map} has no transform — overlay only, no map image",
  zonesToggle: "Zones",
  zonesMissing: "no zone outlines for {map}; the radar and heatmap still work",
  // The Positioning tab's sub-tabs: the Match, Profile and Maps surfaces draw the same pair.
  subTabHeatmaps: "Heatmaps",
  subTabZones: "Zones",
  // The Zones sub-tab's radar: its canvas and the text list under it, the two
  // states where no zone can be drawn (a map the app cannot name, and a map
  // whose zone set is not active), and the line that says the map pack gave no
  // radar to place the zones on.
  zoneMapUnknown: "map name unknown — zones unavailable",
  zoneSetMissing: "no zone set is active for {map}",
  zoneRadarLabel: "Zone figures over the map radar", // the radar canvas's aria-label
  zoneListLabel: "Zone figures", // the text list's aria-label (the radar's alternative)
  zoneRadarNoMap: "no map data for {map} — zones cannot be placed on a radar",
  noEventRows: "{kind} has no event rows behind it — nothing to query, so the click did not open the replay",

  // The region list: a drag or click on the Profile and Maps heatmaps opens the events inside the box.
  listTitle: "{kind} · {count} events in selection",
  listLoading: "reading the events in this selection…",
  listEmpty: "no events inside this selection",
  listShowing: "showing {shown} of {total}",
  listPagePrev: "Previous page",
  listPageNext: "Next page",
  listPageOf: "Page {n} of {m}",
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
  listColWhat: "Event",
  listReplay: "Open the replay at this event",
  // A sideloaded kind's list: the rows the component's statement returned (no kind-specific columns).
  userListTitle: "{kind} · {count} rows in selection",
  userListColPlayer: "Player",
  userListColPosition: "Position",
  userListColTick: "Tick",
  userListColSource: "End",
  userListNoTick: "no event in this row, so no replay",
  userListSourcePositive: "positive end",
  userListSourceNegative: "negative end",
  userListSourceBoth: "both ends",
  userListNoRows: "no rows inside this selection",

  // Builtin panel copy.
  unitCount: "count",
  // Comms: where players are when they talk (seconds of talk, not presence).
  commsUnit: "seconds of talk · live play",
  commsVoiceAbsent: "This demo has no voice messages, so nothing is plotted.",
  commsVoiceUnknown: "Voice unknown: encrypted messages, no key, so voice may be hidden.",

};
