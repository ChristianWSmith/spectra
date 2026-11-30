// strings/profilepanels.js — the Profile teammates and records panels' chrome
// (headings, column heads, empty states, the difference's title and unit).
// Kept beside profiles.js, which other Profile panels own. Values are plain
// strings with {arg} placeholders; compose with S.fill(...) at the call site.

export const profilePanels = {
  teammatesHeading: 'Teammates',
  thTeammate: 'Teammate',
  thWinWith: 'Round win rate with %',
  thWinWithout: 'Round win rate without %',
  thWinDiff: 'With minus without',
  thMatchesTogether: 'Matches together',
  diffTitle: 'Round win rate with minus without, in percentage points',
  diffUnit: 'pts',
  noTeammates: 'No teammates yet.',
  matchupsHeading: 'Matchups',
  // The Others tab's Opponents sub-tab, which holds the Matchups panel (CR-130).
  opponentsLabel: 'Opponents',
  thOpponent: 'Opponent',
  thMatchupKd: 'Matchup K/D',
  thMatchesFaced: 'Matches faced',
  // The opponents table is capped at the top rows by matches faced (WeaponsPanel's TOP).
  loadMoreRows: 'Load {n} more',
  noMatchups: 'No opponents yet.',
  recordsHeading: 'Records',
  openRecordMatch: 'Open match {id}',
  recordMatchTitle: 'The match that sets this record',
  recordDateTitle: 'When the match was imported',
  // P4 openings (DESIGN 5.8): the headline table and the per-match rates.
  openingsHeading: 'Openings',
  openingsByMatchHeading: 'Openings by match',
  thOpeningMatch: 'Match',
  thAttemptRate: 'Attempt rate %',
  thSuccessRate: 'Success rate %',
  thDeathRate: 'Death rate %',
  noOpenings: 'No openings in this window.',
  // P5 clutches (DESIGN 5.9): the headline table and the rows by size.
  clutchesHeading: 'Clutches',
  thClutchMetric: 'Metric',
  thClutchValue: 'Value',
  clutchSizeHeading: 'By size',
  thClutchSize: 'Size',
  thSituations: 'Situations',
  thClutchWinRate: 'Win rate %',
  clutchSizeLabel: '1v{n}',
  noClutchSituations: 'None in this window',
  clutchListHeading: 'Clutch situations',
  thClutchMatch: 'Match',
  thClutchDate: 'Imported',
  thClutchRound: 'Round',
  thClutchOutcome: 'Outcome',
  clutchWonLabel: 'Won',
  clutchLostLabel: 'Lost',
  openClutchMatch: 'Open match {id}',
  noClutchList: 'No clutches in this player’s matches yet.',
  clutchListFailed: 'The clutch list could not be loaded.',
  // P7 utility (DESIGN 5.11): the grouped table of the career utility metrics.
  utilityHeading: 'Utility',
  thUtilityMetric: 'Metric',
  thUtilityValue: 'Value',
  utilityEffectGroup: 'Effect',
  utilityMistakesGroup: 'Mistakes',
  // P3 style (DESIGN 5.7): the frequencies per round and the shares of a stated total.
  styleHeading: 'Style',
  styleFrequencyGroup: 'Frequencies',
  styleShareGroup: 'Shares',
  styleRoundsGroup: 'Conversion and assists',
  // P6 economy (DESIGN 5.10): the round win rate by buy class, in the class order save, pistol, eco, force, full.
  economyHeading: 'Round results by buy class',
  thEconClass: 'Buy class',
  thEconWinRate: 'Round win %',
  thEconRounds: 'Rounds',
  thEconEquip: 'Avg equipment',
};
