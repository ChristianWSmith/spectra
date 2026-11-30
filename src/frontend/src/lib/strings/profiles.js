// strings/profiles.js — Profiles list chrome (header, count, empty
// states, table headers)
// Extracted from views/Profiles.svelte (Strings Stage 3, Sweep-B);
// values are plain strings with {arg} placeholders.
// Audit: node --test src/lib/strings-audit.test.js   (from frontend/)

export const profiles = {
  title: 'Profiles',
  tabsLabel: 'Profile sections',
  tabOverview: 'Overview',
  tabCombat: 'Combat',
  tabPlaystyle: 'Playstyle',
  tabOthers: 'Others',
  tabMatches: 'Matches',
  tabReports: 'Reports',
  // Panel basis lines (R-SCOPE): stored all-time values, or the stored matches the panel lists (the count is in the panel heading).
  basisAllTime: 'All time',
  basisHistory: 'Stored matches, most recent first',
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
  noSides: 'No CT/T breakdown yet.',
  mapsHeading: 'Maps',
  aimHeading: 'Aim',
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
  thKills: 'Kills',
  thDamage: 'Damage',
  noWeapons: 'No weapon rows.',
  matchHistoryPrefix: 'Match history ',
  // The history table is capped at the last 100 matches (store GetPlayerHistory, LIMIT 100).
  historyWindow: '(last 100 matches, most recent first)',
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
  historyPagerAria: 'Match history pages',
  historyPrev: 'Previous page',
  historyNext: 'Next page',
  historyPageOf: 'Page {n} of {total}',
  loadingDetail: 'Loading…',
  // Builtin panel copy.
  colKdaHead: "K/D/A",
  colKdHead: "K/D",
  colHsHead: "HS",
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
  // The aim panel's one standing method notice (a disclosure, not a data-confidence note).
  aimApproxNotice: "Engagements are approximated from the game's team-shared visibility flag.",
  winLetter: "W",
  lossLetter: "L",

  // Builtin panel copy.
  trendImportedTitle: "{patch} · Imported {date} · {value}",

  // Scope controls (DESIGN 5.2): the row above the sections, its chips and Clear all.
  scopeControlsAria: 'Profile scope',
  scopeLabelWindow: 'Matches',
  scopeLabelMap: 'Map',
  scopeLabelSide: 'Side',
  scopeLabelBaseline: 'Compare with',
  scopeAllMaps: 'All maps',
  scopeWindowAll: 'All matches',
  scopeWindowLast: 'Last {n} matches',
  scopeSideBoth: 'Both',
  scopeSideT: 'T',
  scopeSideCT: 'CT',
  scopeBaseOwn: 'Own history',
  scopeBaseSameMap: 'Own history on this map',
  scopeBasePrevious: 'Previous window',
  scopeBaseNone: 'None',
  scopeChipMap: 'Map: {value}',
  scopeChipSide: 'Side: {value}',
  scopeChipBaseline: 'Compared with: {value}',
  scopeClearAll: 'Clear all',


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
  p1WinWordOne: 'win',
  p1WinWordMany: 'wins',
  p1MatchWordOne: 'match',
  p1MatchWordMany: 'matches',
  p1WinSample: '{wins} {winWord} of {n} {matchWord}',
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
