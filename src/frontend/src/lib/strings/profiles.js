// strings/profiles.js — Profiles list chrome (header, count, empty
// states, table headers)
// Extracted from views/Profiles.svelte (Strings Stage 3, Sweep-B);
// values are plain strings with {arg} placeholders.
// Audit: node --test src/lib/strings-audit.test.js   (from frontend/)

export const profiles = {
  title: 'Profiles',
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
  trendMetricSearch: 'Search metrics…',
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
  thWinPct: 'Win%',
  thKast: 'KAST',
  noSides: 'No CT/T breakdown yet.',
  mapsHeading: 'Maps',
  thMap: 'Map',
  thWins: 'Wins',
  openMapTitle: 'Open {map} matches for this player in the Library',
  noMaps: 'No per-map breakdown yet.',
  weaponsPrefix: 'Weapons ',
  topPrefix: '(top ',
  thWeapon: 'Weapon',
  thKills: 'Kills',
  thDamage: 'Damage',
  noWeapons: 'No weapon rows.',
  matchHistoryPrefix: 'Match history ',
  mostRecentFirst: '(most recent first)',
  importedTitle: 'Import date of the demo — CS2 demos record no played time',
  thImported: 'Imported',
  thResult: 'Result',
  thScore: 'Score',
  thStartingSide: 'Starting side',
  thKastPct: 'KAST%',
  openMatchRow: 'Open match {id}',
  startSideTitle: 'Side the player started the match on',
  noHistory: 'No matches yet.',
  loadingDetail: 'Loading…',
  // Builtin panel copy.
  colKdaHead: "K/D/A",
  colKdHead: "K/D",
  colHsHead: "HS",
  winLetter: "W",
  lossLetter: "L",

  // Builtin panel copy.
  trendImportedTitle: "{patch} · Imported {date} · {value}",

  // Scope controls (DESIGN 5.2): the row above the sections, its chips and Clear all.
  scopeControlsAria: 'Profile scope',
  scopeLabelMode: 'Mode',
  scopeLabelWindow: 'Matches',
  scopeLabelMap: 'Map',
  scopeLabelSide: 'Side',
  scopeLabelBaseline: 'Compare with',
  scopeAllModes: 'All modes',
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
  scopeChipMode: 'Mode: {value}',
  scopeChipMap: 'Map: {value}',
  scopeChipSide: 'Side: {value}',
  scopeChipBaseline: 'Compared with: {value}',
  scopeChipsAria: 'Active profile controls',
  scopeChipRemove: 'Remove {label}',
  scopeClearAll: 'Clear all',


  // Window and baseline comparison (DESIGN 3.1, 3.2): the P1 summary's two sets.
  compareHeading: 'Window and baseline',
  compareWindowRow: 'Selected window',
  compareBaselineRow: 'Baseline',
  compareDiffRow: 'Difference',
  compareMatches: '{n} matches',
  compareBasisOwn: 'vs your other matches',
  compareBasisSameMap: 'vs your other matches on this map',
  compareBasisPrevious: 'vs the {n} matches before this window',
  compareNoBaseline: 'no baseline yet ({n} of {min} matches)',
  compareNoSet: 'No comparison set',
  compareUnitPts: 'pts',
  compareMetricWinRate: 'Win rate',
  compareLoading: 'Loading the comparison',
  // P1 summary cells (DESIGN 5.5). Labels are the metric titles; these are the
  // cell's own lines and separators.
  p1PairSep: ' / ',
  p1NoBaseline: 'no baseline yet',
  p1SampleMatchOne: '{n} match',
  p1SampleMatches: '{n} matches',
  p1SampleOpenings: '{n} openings',
  p1SampleClutches: '{n} clutches',
  p1WinSampleOne: '{wins} wins of {n} match',
  p1WinSample: '{wins} wins of {n} matches',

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
