// strings/profilepanels.js — the Profile teammates and records panels' chrome
// (headings, column heads, empty states, the difference's title and unit).
// Kept beside profiles.js, which other Profile panels own. Values are plain
// strings with {arg} placeholders; compose with S.fill(...) at the call site.

export const profilePanels = {
  teammatesHeading: 'Teammates',
  thTeammate: 'Teammate',
  thWinWith: 'Round win % with',
  thWinWithout: 'Round win % without',
  thWinDiff: 'With minus without',
  diffTitle: 'Round win % with minus without, in percentage points',
  diffUnit: 'pts',
  noTeammates: 'No teammates yet.',
  matchupsHeading: 'Matchups',
  thOpponent: 'Opponent',
  thKillsOf: 'Kills of opponent',
  thDeathsTo: 'Deaths to opponent',
  thMatchupKd: 'Matchup K/D',
  noMatchups: 'No opponents yet.',
  recordsHeading: 'Records',
  heldBy: 'Held by {name}',
  // P4 openings (DESIGN 5.8): the headline table and the per-match rates.
  openingsHeading: 'Openings',
  thOpeningMetric: 'Metric',
  thOpeningValue: 'Value',
  openingsByMatchHeading: 'Openings by match',
  thOpeningMatch: 'Match',
  thAttemptRate: 'Attempt rate',
  thSuccessRate: 'Success rate',
  thDeathRate: 'Death rate',
  noOpenings: 'No openings in this window.',
  // P5 clutches (DESIGN 5.9): the headline table and the rows by size.
  clutchesHeading: 'Clutches',
  thClutchMetric: 'Metric',
  thClutchValue: 'Value',
  clutchSizeHeading: 'By size',
  thClutchSize: 'Size',
  thSituations: 'Situations',
  thClutchLosses: 'Losses',
  thClutchWinRate: 'Win rate',
  clutchSizeLabel: '1v{n}',
  noClutchSituations: 'None in this window',
  // P7 utility (DESIGN 5.11): the grouped table of the career utility metrics.
  utilityHeading: 'Utility',
  thUtilityMetric: 'Metric',
  thUtilityValue: 'Value',
  thUtilityBaseline: 'Minus baseline',
  utilityNoBaseline: 'no baseline yet',
  utilityEffectGroup: 'Effect',
  utilityCostGroup: 'Cost to team',
  utilityWasteGroup: 'Waste',
  utilityThrownGroup: 'Thrown',
};
