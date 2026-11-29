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
};
