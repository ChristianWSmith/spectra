// strings/utility.js — Utility view chrome (damage/blind-time charts,
// the consolidated throw log, per-throw rows)
// Extracted from views/Utility.svelte (Strings Stage 3, Sweep-B); values
// are plain strings with {arg} placeholders — compose at the call site
// with S.fill(S.utility.slot, { arg }).
// Audit: node --test src/lib/strings-audit.test.js   (from frontend/)

export const utility = {
  dismissError: 'Dismiss error',
  loadingDetail: 'Loading utility events…',
  kindLabel: 'Kind',
  allKinds: 'All kinds',
  noKinds: 'No kind checked',
  throwerLabel: 'Thrower',
  allPlayers: 'All players',
  grenadeSuffix: ' grenade',
  damagePerRoundHeading: 'Utility damage per round',
  noDamage: 'No utility damage in this selection.',
  barsLabel: 'Team utility damage per round',
  roundTitlePrefix: 'Round ',
  damageSuffix: ' damage',
  badgeComputed: 'computed',
  damageTitle: 'total damage in the current filter, by thrower team',
  maxPrefix: 'max ',
  maxSuffix: ' dmg/round · totals of recorded damage',
  // The blind-time chart (C8) — the damage chart's twin over the stored
  // per-throw blind milliseconds. The label is the HONEST semantics of
  // that total: it is NOT enemy-gated (any blind the throw applied
  // counts; the enemy-only gate applies to the affected COUNTS), which
  // is why the wording matches the shipped util_flash_ms metric doc.
  flashPerRoundHeading: 'Blind time per round',
  noFlashTime: 'No blind time in this selection.',
  flashBarsLabel: 'Team blind time per round',
  flashSuffix: ' blind time',
  flashMaxSuffix: ' blind/round · totals of recorded blind time',
  flashTitle: 'total blind time from this team\'s flashes, by thrower team',
  inferredTitle: 'calculated from the demo\'s blind events',
  badgeInferred: 'inferred',
  // The consolidated throw log (C7): ONE card, last in the Utility view (after the
  // summary and the damage and blind bars; the sub-tab order follows it), carrying the
  // filters, the live count and the ONE round selector. The selector
  // opens on "All rounds" (R-UTL: no round is preselected). The log is one summary
  // row per round, expanding to its throws (R-UTL, 2026-11-30).
  throwLogHeading: 'Throw log',
  roundLabel: 'Round',
  allRounds: 'All rounds',
  noGrenades: 'No grenades match the current filters.',
  openProfile: 'Open {name} profile',
  tickTitle: 'tick {tick} — time into round {round}',
  damageDealtTitle: 'damage dealt',
  blindTimeTitle: 'total blind time',
  affectedTitle: 'affected players (blinded or damaged by this throw)',
  watchThrowFallback: 'Watch this throw in the replay',
  // The place cell shows the THROW origin (the throw-based ruling) — an
  // unpaired row, whose origin was never observed, dashes instead.
  coordTitle: 'throw world coordinates',
  // Builtin panel copy: read by builtins/panels.
  titleAffected: "affected players (blinded or damaged by this throw)",
  titleComputedBlind: "calculated from the demo's blind events",
  noMatch: "No grenades match the current filters.",
  watchThrowTitle: "Watch this throw in the replay",
  damageTeamTitle: "Team utility damage per round",
  watchThrowFollow: "Watch this throw — follow ",
  blindTeamTitle: "Team blind time per round",
  panelDamage: "Utility damage per round",
  loading: "Loading utility events…",
  // The throw chips (UtilLog.svelte): the strength, stance, jump and movement words, and the
  // direction chip's accessible name.
  chipLeft: "left",
  chipMiddle: "middle",
  chipRight: "right",
  chipStanding: "standing",
  chipCrouching: "crouching",
  chipJumping: "jumping",
  chipStill: "still",
  chipWalking: "walking",
  chipRunning: "running",
  dirForward: "moving forward",
  dirForwardLeft: "moving forward-left",
  dirLeft: "moving left",
  dirBackLeft: "moving back-left",
  dirBack: "moving back",
  dirBackRight: "moving back-right",
  dirRight: "moving right",
  dirForwardRight: "moving forward-right",
  // The copy button beside a throw position: the console commands that put the player there.
  copySetpos: "Copy the commands that reproduce this throw",
  copiedSetpos: "Copied",
  titlePosition: "the zone the throw was made from",
  titleDetonation: "the zone the grenade detonated in",
  panelBlind: "Blind time per round",
  panelSmokes: "Smokes thrown per round",
  smokesTeamTitle: "Team smokes thrown per round",
  smokesSuffix: " smokes",
  // A round button under a chart: it shows that round's throws in the Utility throw log.
  roundLogSuffix: ": show its throws in the throw log",
  openRoundLogAria: "Show the throw log for round ",
  timeIntoRound: " — time into round ",
  panelLog: "Utility throw log",
  titleTotalBlind: "total blind time",
  titleDamageDealt: "damage dealt",
  blindSuffix: " blind time",
  throwLogHead: "Throw log",
  grenadeWord: " grenade",
  colThrower: "Thrower",
  panelUtility: "Utility",
  panelSummary: "Summary",
  panelCharts: "Charts",
  roundPrefix: "Round ",
  colRound: "Round",
  openPrefix: "Open ",
  colKind: "Kind",
  // The throw log's round rows: the grenade count and the kind mix (a round row, expandable).
  colGrenades: "Grenades",
  colKindMix: "Kinds",
  // Column heads of the throw log rows (the grid the rows share).
  colPlay: "",
  colTime: "Time",
  colDamage: "Dmg",
  colBlind: "Blind",
  colAffected: "Aff.",
  colPosition: "Throw position",
  colDetPosition: "Detonation position",
  ofSeparator: " of ",

  // Builtin panel copy.
  panelBlindUtility: "Utility blind time per round",

  // M8 utility summary (UtilSummary.svelte): the column groups and the column heads.
  sumGroupThrown: "Thrown",
  sumGroupEffect: "Effect",
  sumGroupWaste: "Waste at death",
  sumFlashesThrown: "Flashes thrown",
  sumSmokesThrown: "Smokes thrown",
  sumHeThrown: "HE thrown",
  sumMolotovsThrown: "Molotovs and incendiaries thrown",
  sumDecoysThrown: "Decoys thrown",
  sumFlashSuccess: "Flash success %",
  sumBlindedPerFlash: "Enemies blinded per flash",
  sumBlindTimePerFlash: "Enemy blind time per flash (s)",
  sumBlindKills: "Blind kills",
  sumFlashAssists: "Flash assists",
  sumHeDmgPerHe: "HE damage per HE",
  sumUnusedSmoke: "Unused smoke at death",
  sumUnusedHe: "Unused HE at death",
  sumUnusedMolotov: "Unused molotov at death",
  sumUnusedIncendiary: "Unused incendiary at death",
  sumUnusedDecoy: "Unused decoy at death",
  sumUnusedUtility: "Unused utility at death",
  sumGrenadesThrown: "Grenades thrown",
  sumUtilDmgDealt: "Utility damage dealt",
  sumBlindTimeMs: "Blind time (ms)",
  sumTimesFlashed: "Times flashed",
  sumTeammatesBlinded: "Teammates blinded",
  sumTeammateBlindTimeMs: "Teammate blind time (ms)",

  // Builtin panel copy.
  unitDamage: "dmg",
  unitAffected: "aff",
  tickPrefix: "tick ",
  profileSuffix: " profile",

};
