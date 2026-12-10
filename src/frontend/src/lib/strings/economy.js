// strings/economy.js — Economy view chrome (EconCurve head, summary
// cards, per-round table)
// Extracted from views/Economy.svelte (Strings Stage 3, Sweep-B); values
// are plain strings with {arg} placeholders — compose at the call site
// with S.fill(S.economy.slot, { arg }).
// Audit: node --test src/lib/strings-audit.test.js   (from frontend/)

export const economy = {
  classPistol: 'Pistol',
  classEco: 'Eco',
  classHero: 'Hero',
  classForce: 'Force',
  classFull: 'Full',
  // head / alerts
  dismissError: 'Dismiss error',
  loadingDetail: 'Loading economy…',
  roundSuffix: ' round',

  // Economy overview (the curve and the overview cards)
  panelOverview: 'Economy overview',
  cardFullBuyLabel: 'Full buy',
  cardBuyWinKind: 'Win %',
  cardBuyDoc: "Formula: that team's round win rate for the buy class (dim = class), addressed per team over the joined sources — a percent. A dash where no team value is stored for the class.",
  cardVerdictOf: '{won} of {rounds} rounds in that role',
  cardFavoriteWinLabel: 'Favorite win %',
  cardFavoriteWinDoc: "Formula: each team's rounds as favourite (both buy classes known, its class higher) that it won ÷ its rounds as favourite. A percent per team; even buys are left out.",
  cardUnderdogWinLabel: 'Underdog win %',
  cardUnderdogWinDoc: "Formula: each team's rounds as underdog (both buy classes known, its class lower) that it won ÷ its rounds as underdog. A percent per team; even buys are left out.",
  cardEvenWinLabel: 'Even win %',
  cardEvenWinDoc: "Formula: each team's rounds with even buy classes (both known, equal) that it won ÷ its even rounds. A percent per team; a round with no verdict is left out.",
  // The overview cards' pile heading: one card per buy class, then one per role, each a team's win rate.
  summaryHeading: 'Win rate by buy class and role',
  // The profile economy's role cards (the same favourite, underdog and even rounds, per player).
  roleFavoriteLabel: 'Favorite',
  roleUnderdogLabel: 'Underdog',
  roleEvenLabel: 'Even',

  // summary stat cards (label + sub + drill tooltip formula)
  pistolSub: 'pistol wins held next round',
  gapSub: 'avg winner − loser equip per round',
  // The card LABELS and TOOLTITS come from the metric definition now
  // (title = the catalog's label, doc = the card's Formula tooltip) —
  // the card-set migration (owner 2026-11-18) retired the hardcoded
  // label/title/no-force-buys strings with the composed cards.

  // provenance chips (the summary cards — the table's inferred
  // markers left with its footnote, 2026-11-18)
  badgeComputed: 'computed',
  badgeInferred: 'inferred',

  // per-round table
  roundsHeading: 'Rounds',
  noRounds: 'No rounds recorded yet.',
  thWinner: 'Winner',
  thCTBuy: 'CT buy',
  thTBuy: 'T buy',
  thDeathsCT: 'CT Deaths',
  thDeathsT: 'T Deaths',
  deathsTitle: "Deaths suffered by that side's players in this round",
  thLossCT: 'Loss CT',
  thLossT: 'Loss T',
  openRound: 'Open round {round}',
  chipTitle: '{why} (rules v{rule}) — click for full text',
  noExplanation: 'no explanation recorded',
  rulesV: 'rules v',
  closeExplanation: 'Close explanation',
  // Builtin panel copy: read by builtins/panels.
  equipDef: "Equipment value — freeze-time-end value of the gear a side actually holds — every weapon (picked up and carried over included), armor, grenades and the defuse kit. Never this round’s spend.",
  cardLostDoc: "Formula: sum(round_economy.equip_value) of the losing side over decided, team-known rounds — freeze-time money lost, addressed per match (no partition), over the joined sources — a total.",
  cardForceWonDoc: "Formula: count(round_side_classes rows joined to rounds WHERE class = force AND winner = side) — force rounds that team won, addressed per team (no partition), over the joined sources.",
  cardPistolDoc: "Formula: pistol rounds won where that side also won the following round ÷ pistol rounds won — the held-pistol rate, addressed per match (no partition), over the joined sources.",
  netWorthDef: "Net worth — equipment value plus the team’s unspent money at freeze time end — the total the team holds then. Never below equipment value: unspent money never goes negative.",
  cardForceDoc: "Formula: count(round_side_classes rows WHERE class = force) — that team's own force-buy rounds, addressed per team (no partition).",
  curveAriaSuffix: " per round, one line per team — click a column to open the round",
  stripNoVerdict: "no verdict · click a round to open it",
  stripFavorite: "favourite won ·",
  verdictFavorite: "favourite won",
  noRows: "No economy rows for this match.",
  watchRoundSuffix: " from its start in the replay",
  stripUpset: "underdog won ·",
  cardPistolSub: "pistol wins held next round",
  verdictUnknown: "unknown buy type — neutral",
  verdictUpset: "underdog won",
  curveHeadNetWorth: "Team net worth per round",
  curveHeadEquip: "Equip value per round",
  stripEven: "even buy ·",
  cardPistolLabel: "Pistol → next round",
  verdictNoWinner: "no winner recorded",
  verdictEven: "even buy",
  cardForceWonLabel: "Force rounds won",
  loading: "Loading economy…",
  cellWinsBuy: " wins · buy CT ",
  curveAriaEquip: "equipment value",
  cardLostLabel: "Lost equipment",
  panelRounds: "Economy rounds",
  cardPairLabel: "Force and pistol",
  cardPairPistol: "Pistol",
  cardPairForce: "Force",
  cardPairForceOf: "{won} of {rounds}",
  cardPairDoc: "Formula: per team, pistol rounds won (team_pistol_won), and force rounds won of force rounds (team_force_wins ÷ team_force_rounds) — addressed per team (no partition), over the joined sources.",
  cardForceLabel: "Force rounds",
  curveMetricGroup: "Curve metric",
  watchRoundPrefix: "Watch round ",
  curveToggleEquip: "Equip value",
  openRoundAria: "Open round ",
  stripLabel: "Round strip",
  curveLegendLabel: "Team lines",
  cellPistol: " · pistol",
  curveToggleNetWorth: "Net worth",
  curveAriaNetWorth: "net worth",
  cellRound: "Round ",
  colRounds: "Rounds",
  colBuy: "Buy",
  colDeaths: "Deaths",
  colLoss: "Loss",
  cellBuySep: " / T ",

  // Builtin panel copy.
  chipPistol: "pistol",
  // Economy rounds — the per-round gear expansion (one column per side).
  gearCaption: "The loadout each side held that round",
  gearColValue: "Value",
  gearColLoadout: "Loadout",
  gearTotal: "Team total",
  gearNone: "No loadout recorded for this round.",
  tipEquip: "equip",
  titleDeaths: "Deaths suffered by this team's players in this round",
  ruleOpen: " (rules v",
  ruleClose: ") — click for full text",
  rulesPrefix: "rules v",

};
