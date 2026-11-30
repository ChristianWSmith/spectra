// strings/profiles.js — Profiles list chrome (header, count, empty
// states, table headers)
// Extracted from views/Profiles.svelte (Strings Stage 3, Sweep-B);
// values are plain strings with {arg} placeholders.
// Audit: node --test src/lib/strings-audit.test.js   (from frontend/)

export const profiles = {
  title: 'Profiles',
  tabsLabel: 'Profile sections',
  tabOverview: 'Overview',
  tabAim: 'Aim',
  tabUtility: 'Utility',
  tabPositioning: 'Positioning',
  tabCombat: 'Combat',
  tabEconomy: 'Economy',
  tabPlaystyle: 'Playstyle',
  tabMatches: 'Matches',
  // The Aim tab's player-encounter sub-tab (the Aim panel).
  subEncounters: 'Encounters',
  // The Matches tab's history sub-tab (the match rows; Maps sits beside it).
  tabHistory: 'History',
  tabReports: 'Reports',
  // Panel basis lines (R-SCOPE): stored all-time values, or the stored matches the panel lists (the count is in the panel heading).
  subtitle: 'Every player in the library — click a row for their profile.',
  playerSuffix: ' player',
  retry: 'Retry',
  adrErrorLead: 'ADR unavailable: ',
  dismissAdrError: 'Dismiss ADR error',
  loadingPlayersDetail: 'Loading players…',
  noPlayers: 'No players yet',
  noPlayersHint: 'Players appear here once matches are imported.',
  noMatchPrefix: 'No players match “',
  tryDifferentName: 'Try a different name.',
  thPlayer: 'Player',
  thMatches: 'Matches',
  thAdr: 'ADR',
  thLastImport: 'Last import',

  // PlayerProfile — the profile surface (career metrics, trend, splits
  // and match history). The fixed cards' LABELS are not chrome copy:
  // they are metricorder data (metric titles, read through
  // composedSequence) — W13b retired statMatchesLabel / statWinPctLabel
  // as their second home, and the unification of 2026-11-18 retired the
  // two statTitle tooltips with their raw-card branches (every card is a
  // metric tile now: its `labelTitle` carries the seed's own doc).
  h1Player: 'Player',
  trendHeading: 'Trend',
  // The trend card's metric picker (the shared SuggestInput): the one
  // place a metric NAME is chosen for the sparkline.
  trendMetricAria: 'Trend metric',
  trendAriaLead: ' trend across ',
  trendAriaTail: ' matches',
  openMatchDot: 'Open match — {title}',
  sparkMinLead: ' matches · min ',
  sparkMaxLead: ' · max ',
  sparkFootnote: '· x = sequence (patch order → import order within a patch) · click a dot to open the match',
  onlyOneMatch: 'Only one match so far — the trend line needs at least two.',
  noTrendData: 'No trend data for this stat yet.',
  sidesHeading: 'Sides',
  thSide: 'Side',
  thRounds: 'Rounds',
  thWinPct: 'Round win %',
  thKast: 'KAST %',
  thKpr: 'KPR',
  thDpr: 'DPR',
  thApr: 'APR',
  noSides: 'No CT/T breakdown yet.',
  mapsHeading: 'Maps',
  aimHeading: 'Aim',
  aimByWeaponHeading: 'By weapon',
  thTimeToDamage: 'Time to damage',
  thTimeToKill: 'Time to kill',
  careerHeading: 'Career',
  thAimMetric: 'Metric',
  thAimValue: 'Value',
  thMap: 'Map',
  thWinRate: 'Win rate',
  openMapTitle: 'Open {map} matches for this player in the Library',
  noMaps: 'No per-map breakdown yet.',
  weaponsPrefix: 'Weapons ',
  topPrefix: '(top ',
  thWeapon: 'Weapon',
  thHsPct: 'HS %',
  thAccuracy: 'Accuracy %',
  noWeapons: 'No weapon rows.',
  matchHistoryHeading: 'Match history',
  importedTitle: 'Import date of the demo — CS2 demos record no played time',
  thImported: 'Imported',
  thResult: 'Result',
  thScore: 'Score',
  thKastPct: 'KAST %',
  openMatchRow: 'Open match {id}',
  startSideTitle: 'Side the player started the match on',
  scoreFinishedCt: 'Your team first: finished on CT',
  scoreFinishedT: 'Your team first: finished on T',
  noHistory: 'No matches yet.',
  loadingDetail: 'Loading…',
  // Builtin panel copy.
  colKdaHead: "K/D/A",
  colKdHead: "K/D",
  // Weapon hit-location columns: the stored body hit groups in column order (the
  // order is catalog data, comma-separated), each labelled by hit<Group>.
  hitGroupOrder: "Head,Chest,Stomach,LeftArm,RightArm,LeftLeg,RightLeg",
  hitHead: "Head",
  hitChest: "Chest",
  hitStomach: "Stomach",
  hitLeftArm: "Left arm",
  hitRightArm: "Right arm",
  hitLeftLeg: "Left leg",
  hitRightLeg: "Right leg",
  winLetter: "W",
  lossLetter: "L",

  // Builtin panel copy.
  trendImportedTitle: "{patch} · Imported {date} · {value}",

  // Scope controls (DESIGN 5.2): the row above the sections, its chips and Clear all.
  scopeControlsAria: 'Profile scope',
  scopeLabelWindow: 'Matches',
  scopeLabelMap: 'Map',
  scopeLabelSide: 'Side',
  scopeAllMaps: 'All maps',
  scopeWindowAll: 'All matches',
  scopeWindowLast: 'Last {n} matches',
  scopeSideBoth: 'Both',
  scopeSideT: 'T',
  scopeSideCT: 'CT',
  scopeChipMap: 'Map: {value}',
  scopeChipSide: 'Side: {value}',
  scopeChipsAria: 'Active profile controls',
  scopeChipRemove: 'Remove {label}',
  scopeClearAll: 'Clear all',

  // The Positioning tab's career heatmap (builtins/profile/CareerHeatmapPanel.svelte):
  // its own map control, which the profile scope does not reach.
  positioningHeading: 'Positioning',
  careerHeatmapMapLabel: 'Map',
  careerHeatmapMapPick: 'Choose a map',
  careerHeatmapNeedsMap: 'Choose a map to draw this career heatmap.',


  // Window and baseline comparison (DESIGN 3.1, 3.2): the P1 summary's two sets.
  compareBasisOwn: 'vs your other matches',
  compareBasisSameMap: 'vs your other matches on this map',
  compareBasisPrevious: 'vs the {n} matches before this window',
  compareNoSet: 'No comparison set',
  compareUnitPts: 'pts',
  // P1 summary cells (DESIGN 5.5). Labels are the metric titles; these are the
  // cell's own lines and separators.
  p1PairSep: ' / ',
  p1NoBaseline: 'no baseline yet',
  // The favourable direction of a cell's baseline line (the cell's declaration,
  // read by CareerPanel): a rise is favourable for a 'higher' cell, a fall for a
  // 'lower' one (DPR). The value is the direction word itself.
  p1DirectionHigher: 'higher',
  p1DirectionLower: 'lower',
  p1LabelRates: 'KPR and DPR',
  p1LabelApr: 'Assists per round',
  p1LabelKdAdr: 'K/D and ADR',
  p1LabelWin: 'Win rate',
  p1LabelKast: 'KAST',
  p1LabelOpening: 'Opening success rate',
  p1LabelClutch: 'Clutch win rate',
  p1LabelAdrSpread: 'ADR spread',
  p1SampleMatchOne: '{n} match',
  p1SampleMatches: '{n} matches',
  p1SampleOpeningOne: '{n} opening',
  p1SampleOpenings: '{n} openings',
  p1SampleClutchOne: '{n} clutch',
  p1SampleClutches: '{n} clutches',
  p1SparkLabel: 'Last {n} matches',
  p1SparkLabelOne: 'Last {n} match',

  // P2 trend (DESIGN 5.6): the chart, its legend, tooltip and outcome strip.
  trendLegendMatch: 'Match',
  trendLegendRolling: 'Rolling mean, last {n}',
  trendLegendWindow: 'Window mean',
  trendNotEnough: 'Not enough matches for a trend ({n} of {min})',
  trendSummary: '{label} trend across {n} matches: {min} to {max}',
  trendTip: '{map} · CT {ct} – T {t} · {result}',
  trendAxisNote: 'x = sequence (patch order → import order within a patch)',
  trendThMatch: 'Match',
  trendThDate: 'Date',
  trendThResult: 'Result',
  trendThRolling: 'Rolling mean',
  trendStripAria: 'Outcome of each match, in trend order',
  trendStripNoResult: 'Result not shown: older than the last 100 matches',
};
