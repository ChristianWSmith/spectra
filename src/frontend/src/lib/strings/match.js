// strings/match.js — Match view chrome (views/Match.svelte): header meta
// line, import-warnings panel, tab bar + rosters, scoreboard, Rounds-tab
// table and the Details key-facts list.
// Values are plain strings with {arg} placeholders (the catalog contract,
// strings/index.js); the view composes them with S.fill at the call site.
// Audit: node --test src/lib/strings-audit.test.js   (from frontend/)

export const match = {
  // The Rounds tab's per-round details (the row expands in place).
  roundDetailLoading: 'Loading round…',
  roundDetailFailed: 'The round could not be read.',
  // Kill-event flag chips (code and tooltip).
  chatTagAll: '[ALL]', chatTagCt: '[CT]', chatTagT: '[T]',
  flagHS: 'HS', flagHSTitle: 'headshot',
  flagWB: 'WB', flagWBTitle: 'wallbang',
  flagNS: 'NS', flagNSTitle: 'no scope',
  flagSMK: 'SMK', flagSMKTitle: 'through smoke',
  flagBLD: 'BLD', flagBLDTitle: 'attacker blind',
  flagAFL: 'AFL', flagAFLTitle: 'assisted flash',
  bombPlanted: 'Planted',
  bombDefused: 'Defused',
  bombExploded: 'Detonated',
  bombDropped: 'Dropped',
  bombPickedUp: 'Picked up',
  watchKillFollow: 'Watch this kill — follow {name}',
  watchBombFollow: 'Watch this bomb event — follow {name}',
  // header + meta line (watch action, patch/status, chat-key badge)
  dismissError: 'Dismiss error',
  replayReturnTitle: 'Return to the replay (resumes where you left it)',
  replayWatchTitle: 'Watch this match in the replay view',
  watchReplay: 'Watch replay',
  patchLabel: '· patch',
  encryptedChatTitle: 'Encrypted chat present — needs the matching .dem.info file to read it',

  // import-warnings panel
  importWarnings: 'Import warnings',
  dismissWarnings: 'Dismiss warnings',
  warningsNone: 'None — this demo imported cleanly.',
  // Cap line under a long warnings list: {n} is the honest remainder
  // (total − shown), so a capped list never silently truncates.
  warningsMore: 'and {n} more',

  // content notices: the match's map, firearms and grenades Spectra cannot
  // fully use (contentNoticeText in lib/content.js picks the line per notice).
  contentTitle: 'This match has content Spectra doesn\'t know',
  contentMapUnsupported: "Spectra can't read {name}. It isn't among the maps in your CS2 install, so there is no radar, zone or line-of-sight data for it.",
  contentGunUnsupported: "Spectra doesn't support {name} yet. Counter-strafing stats leave out its shots, and the replay shows no tracers for it. This needs a Spectra update.",
  contentMapMissing: "{name} is in your CS2 install, but its map data isn't extracted. Turn it on under Maps in Settings, read the CS2 data again, then reprocess this match.",
  contentWeaponUnknown: "Spectra doesn't recognise a weapon ({name}). A firearm's shots are left out of counter-strafing stats, and a grenade's damage or smoke is left out of utility stats. This needs a Spectra update.",
  contentWeaponNoName: "Spectra found a weapon the CS2 parser could not name. Its shots and throws may be left out of counter-strafing and utility stats. This needs a Spectra update.",
  contentGunMissing: "This demo uses {name}, which isn't in your CS2 data. Read the CS2 data again in Settings, then reprocess this match.",
  contentGrenadeUnsupported: "Spectra doesn't support {name} yet. Utility stats do not count its damage or smoke. This needs a Spectra update.",

  // tab bar + Overview rosters
  matchSectionsAria: 'Match sections',
  followReplayTitle: 'Open the replay following {name}',
  openProfile: 'Open {name} profile',
  rosterSuffix: 'roster',
  colPlayer: 'Player',
  rosterOther: 'Other',


  // Column heads shared beyond this view: RoundDetail's weapon table +
  // kill list and the Rounds tab's kill count.
  colWeapon: 'Weapon',
  colKills: 'Kills',

  // Rounds tab
  colWinner: 'Winner',
  colReason: 'Reason',
  colDuration: 'Duration',
  colSite: 'Site',
  colMvp: 'MVP',
  firstBloodLabel: 'First blood',
  // Per-side buy-class chip (RoundDetail's Economy card — the Rounds
  // tab's Class column left with the watch column, W3a): the why text +
  // rules version only — round-level confidence never rides a side chip,
  // and the tooltip never promises a click (those chips are not buttons;
  // Economy.chipTitle is the click-for-full-text one).
  sideClassTitle: '{why} (rules v{rule})',
  sideCt: 'CT',
  sideT: 'T',
  killedVerb: 'killed',


  // The Rounds tab's round detail (builtins/match/MatchRounds.svelte — shares this area file)
  backBtn: 'Back',
  watchRoundTitle: 'Watch round {round} from its start in the replay',
  watchRoundAria: 'Watch round {round}',
  knifeRoundTitle: 'pre-match knife round — not counted play',
  warmupRoundTitle: 'warmup round — not counted play',
  roundWord: 'round',
  roundLabel: 'Round',
  siteMeta: '· site',
  mvpMeta: '· MVP',
  retryBtn: 'Retry',
  roundInfoHeading: 'Round info',
  scoreLabel: 'Resulting score',
  scoreCountedTitle: 'Counted-round wins through this round',
  noKills: 'No kills this round.',
  colTime: 'Time',
  colKiller: 'Killer',
  colVictim: 'Victim',
  colFlags: 'Flags',
  colAlive: 'Alive',
  aliveTitle: 'Players still alive on each side at this kill (XvY)',
  colWatch: 'Watch',
  tickTitle: 'tick {n}',
  watchKillIdle: 'Watch from this kill in the replay',
  bombHeading: 'Bomb',
  noBombEvents: 'No bomb events this round.',
  colEvent: 'Event',
  roundChatHeading: 'Round chat',
  noChat: 'No chat this round.',
  prevRoundLabel: 'Previous round',
  nextRoundLabel: 'Next round',

  // Builtin Match panels (builtins/match/Match*.svelte, ruling 46): the panel names the
  // builtin list shows, the overview's identity cards, the rosters, the
  // scoreboard's column heads and the rounds table's round column.
  panelScoreboardLabel: 'Match scoreboard',
  panelRoundsLabel: 'Match rounds',
  panelDetailsLabel: 'Match details',
  panelFactsLabel: 'Match voice and demo copy',
  summaryTopHead: 'Top players',
  summaryTeam1: 'Team 1',
  summaryTeam2: 'Team 2',
  summaryClutchWins: 'Clutches won',
  summaryAdr: 'ADR',
  summaryMetricKpr: 'KPR',
  summaryMetricDpr: 'DPR',
  summaryMetricApr: 'APR',
  summaryMetricKast: 'KAST %',
  summaryMetricOpening: 'Opening success %',
  summaryMetricTrade: 'Trade success %',
  rosterKdaHead: 'K/D/A',
  colName: 'Name',
  colTeam: 'Team',
  colScore: 'Player score',
  colRd: 'Round',
  colRoundScore: 'Score',
  scoreKast: 'KAST %',
  scoreHs: 'HS %',
  scorePm: '+/-',
  // The scoreboard's Trade column: its own label, not the metric's short name (Trade kills, Combat trades).
  scoreTrade: 'Trade',
  scoreBest: 'Best in this column',
  // The scoreboard's team blocks and filters (DESIGN 6.5). A filter only orders or hides fetched rows.
  scoreFiltersAria: 'Scoreboard filters',
  scoreSideLabel: 'Side',
  scoreSideBoth: 'Both sides',
  scoreSideT: 'T side',
  scoreSideCt: 'CT side',
  // The Aim tab (M11, DESIGN 6.13): the table's headings.
  aimHeading: 'Aim',
  aimEngagements: 'Engagements',
  aimTtd: 'Time to damage (ms)',
  aimTtk: 'Time to kill (ms)',
  aimTtfs: 'Time to first shot (ms)',
  aimCrosshair: 'Crosshair placement (median °)',
  // The short headings of the Aim tables (CR-091); the full name above is the tooltip and the accessible name.
  aimTtdShort: 'TTD (ms)',
  aimTtkShort: 'TTK (ms)',
  aimTtfsShort: 'TTFS (ms)',
  aimCrosshairShort: 'Crosshair median',
  // The Aim tab's sub-tabs (CR-090).
  aimSubEncounters: 'Encounters',
  aimSubWeapons: 'Weapons',
  aimAccuracy: 'Accuracy %',
  aimAccuracyShort: 'ACC. %',
  aimCounterStrafe: 'Counter-strafe %',
  aimSpray: 'Spray accuracy %',
  // CR3-081: accuracy and head accuracy within the encounter windows (the Encounters view).
  aimSpottedAccuracy: 'Spotted accuracy %',
  aimSpottedAccuracyShort: 'SP. ACC. %',
  aimSpottedHeadAccuracy: 'Spotted head accuracy %',
  // CR3-081: the head accuracy moved to the last column of the Weapons table.
  aimHeadAccuracy: 'Head accuracy %',
  aimWeaponHeading: 'Time by weapon',
  // The weapon-type groups of a player's weapons (CR-081): the group headings.
  weaponTypePistol: 'Pistols',
  weaponTypeSmg: 'SMGs',
  weaponTypeHeavy: 'Heavy',
  weaponTypeRifle: 'Rifles',
  weaponTypeSniper: 'Snipers',
  weaponTypeOther: 'Other',
  aimNoWeapons: 'No weapon aim rows in this match.',
  // The round-events grid (DESIGN 4.15), on the Rounds tab: one row per player, one column per round.
  roundGridHeading: 'Round events',
  roundGridOpenRound: 'Open round {round} in Match rounds',
  roundGridDamageTitle: 'Damage to enemies in the round',
  roundGridKillsShort: 'K',
  roundGridAssistsShort: 'A',
  roundGridDeathsShort: 'D',
  roundGridKillsTitle: 'Kills in the round',
  roundGridAssistsTitle: 'Assists in the round',
  roundGridDeathsTitle: 'Deaths in the round',
  // The Positioning tab (M9, DESIGN 6.11): the per-player zone table's headings and empty state.
  positionHeading: 'Positioning',
  positionZone: 'Zone',
  positionKills: 'Kills',
  positionDeaths: 'Deaths',
  positionKd: 'K/D',
  positionShare: 'Share of events %',
  positionNone: 'No zone values in this match.',
  positionPlayer: 'Player',
  positionFloor: 'Floor',
  positionMetric: 'Zone metric',
  positionSummary: 'Zone values',
  positionNoPack: 'No map pack for this match: zone values only, no radar.',
  positionZonesMissing: 'zones not extracted for {map}: radar and zone values still show',
  positionZonesReextract: 'zone outlines for {map} need the map pack re-extracted',
  // The Heatmaps content, folded into the Positioning tab under its own sub-heading.
  heatmapsHeading: 'Heatmaps',
};
