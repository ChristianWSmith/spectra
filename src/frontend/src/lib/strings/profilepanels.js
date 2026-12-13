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
  opponentsHeading: 'Opponents',
  thOpponent: 'Opponent',
  thMatchupKd: 'Matchup K/D',
  thOpponentWinWith: 'Round win % against',
  noOpponents: 'No opponents yet.',
  loadMoreRows: 'Load {n} more',
  recordsHeading: 'Records',
  openRecordMatch: 'Open match {id}',
  recordMatchTitle: 'The match that sets this record',
  recordDateTitle: 'When the match was imported',
  // P4 openings (DESIGN 5.8): the headline table and the per-match rates.
  openingsHeading: 'Openings',
  openingsByMatchHeading: 'Openings by match',
  // The Aim tab's Speed and Accuracy sub-tabs: their by-weapon tables, each under its own heading.
  aimByWeaponHeading: 'Time by weapon',
  weaponsHeading: 'Weapons',
  thAttemptRate: 'Attempt %',
  thSuccessRate: 'Success %',
  thDeathRate: 'Death %',
  noOpenings: 'No openings in this window.',
  // P5 clutches (DESIGN 5.9): the headline table and the rows by size.
  clutchesHeading: 'Clutches',
  thClutchMetric: 'Metric',
  thClutchValue: 'Value',
  clutchSizeHeading: 'By size',
  thClutchSize: 'Size',
  thSituations: 'Situations',
  thClutchWinRate: 'Win %',
  clutchSizeLabel: '1v{n}',
  noClutchSituations: 'None in this window',
  clutchListHeading: 'Clutch situations',
  thClutchRound: 'Round',
  thClutchOutcome: 'Outcome',
  clutchNoneSelected: 'No clutch outcome selected. Toggle won or lost above.',
  clutchNoneWon: 'No won clutches in this player’s matches.',
  clutchNoneLost: 'No lost clutches in this player’s matches.',
  noClutchList: 'No clutches in this player’s matches yet.',
  clutchListFailed: 'The clutch list could not be loaded.',
  // P7 utility (DESIGN 5.11): the grouped table of the career utility metrics.
  utilityHeading: 'Utility',
  thUtilityMetric: 'Metric',
  thUtilityValue: 'Value',
  utilityEffectGroup: 'Effect',
  utilityMistakesGroup: 'Mistakes',
  // P6 economy (DESIGN 5.10): the round win rate by buy class, in the class order pistol, eco, force, full.
  economyHeading: 'Round results by buy class',
  // The second pile: the same rounds by the role the player's side had in them.
  economyRoleHeading: 'Round results by role',
  thEconClass: 'Buy class',
  thEconWinRate: 'Round win %',
  thEconRounds: 'Rounds',
};
