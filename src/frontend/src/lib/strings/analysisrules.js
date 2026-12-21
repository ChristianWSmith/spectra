// strings/analysisrules.js — the Analysis primitives view
// (views/AnalysisPrimitives.svelte): the view's own header and its two
// sub-tabs (Zones / Analysis rules), plus the Analysis rules panel it
// hosts — the trade window, the trade-opportunity distance and the four
// side-specific loadout threshold cards. The loadout editor dialog
// (components/LoadoutEditor.svelte) takes its copy from here too.
// Values are plain strings with {arg} placeholders (the catalog
// contract, strings/index.js); the view composes them with S.fill at
// the call site.
// Audit: node --test src/lib/strings-audit.test.js   (from frontend/)

export const analysisrules = {
  // View header + sub-tabs (the container's own chrome)
  heading: 'Analysis primitives',
  // The header note under the title — the same `<p class="muted …-head-note">`
  // line the other top-level tabs carry (Metric builder, Reports builder,
  // Component builder, SQL console). Tier 2 (in-place explanatory note,
  // declared in strings-audit's HINT_KEYS).
  headNote:
    'Zone sets describe a map’s areas and heights; parameters set the trade window and buy thresholds — both are the inputs your metrics and components read.',
  zonesTab: 'Zones',
  rulesTab: 'Parameters',

  // Analysis rules panel
  tradeWindowLabel: 'Trade window (seconds)',
  tradeWindowHint: 'Kill after a teammate death within this window = trade (default 5).',
  tradeOppTitle:
    'A death is a missed trade opportunity only if a living teammate of the victim was within this distance of the killer at the death tick. Measured at import; saving recomputes analyzed matches.',
  tradeOppLabel: 'Trade-opportunity distance (units)',
  rangeError:
    'Enter valid values before saving: trade window 1–30 s, blind floor 0–4870 ms, aim window 0–5000 ms, cone 0–90°, grace and burst gap 0–2000 ms, burst min 1–30, grid 2–5, points 1+, others 0+.',
  blindFloorLabel: 'Flash blind floor (ms)',
  blindFloorHint: 'A flash blind shorter than this does not count as blinded (default 300; the game cap of 4870 ms is fixed).',
  aimEngageLabel: 'Aim engagement window (ms)',
  aimEngageHint: 'Damage or fire at the enemy within this long after a sighting counts as an engagement (default 2000).',
  aimConeLabel: 'Aim shot cone (degrees)',
  aimConeHint: "A shot whose view lies within this many degrees of the enemy's head counts toward time to first shot (default 10).",
  aimGraceLabel: 'Aim kill grace (ms)',
  aimGraceHint: "A kill this long after an encounter's last visible tick still counts as inside that encounter (default 250).",
  burstGapLabel: 'Burst gap (ms)',
  burstGapHint: 'Neighbouring shots closer than this are one burst (default 1000).',
  burstMinLabel: 'Burst minimum shots',
  burstMinHint: 'The shortest run of shots that counts as a burst (default 4).',
  // Encounter visibility (the EncounterBuild rule; the Visibility group)
  visHeading: 'Visibility Sampling',
  // Parameters pane groups and subsections (the owner's grouping): Combat Event
  // Detection holds the Trade, Aim and Burst subsections; Utility holds the flash
  // blind floor on its own; Buy Classification is the four loadout cards.
  combatHeading: 'Combat Event Detection',
  tradeHeading: 'Trade',
  aimHeading: 'Aim',
  burstHeading: 'Burst',
  utilityHeading: 'Utility',
  buyHeading: 'Buy Classification',
  // Field help: each long description opens in a popover behind this button;
  // the unit/range line under the input stays visible.
  infoAria: 'About {label}',
  infoTitle: 'What this setting does',
  unitRangeBetween: '{unit} · {min} to {max}',
  unitRangeFrom: '{unit} · {min} or more',
  unitSeconds: 'seconds',
  unitWorldUnits: 'world units',
  unitMs: 'ms',
  unitDegrees: 'degrees',
  unitShots: 'shots',
  unitPointsPerEdge: 'points per edge',
  unitPoints: 'points',
  unitTicks: 'ticks',
  visCostNote:
    'Cost grows with the grid density squared: a grid of 3 points per edge takes roughly 1.5 to 2 times as long to build as the default 2. Saving recomputes analyzed matches.',
  visGridLabel: 'Visibility grid (points per edge)',
  visGridHint: 'Points on each visible face of a player box, from 2 to 5 (default 2).',
  visRequiredLabel: 'Points required',
  visRequiredHint: 'Visible points a player needs on the enemy for a sighting. Capped at the points visible from that view (default 1, any point).',
  visMinLabel: 'Minimum visible duration (ticks)',
  visMinHint: 'A sighting shorter than this many ticks does not count. 0 turns the minimum off (default 2).',
  visGapLabel: 'Gap tolerance (ticks)',
  visGapHint: 'Two sightings of the same pair in the same round merge when the ticks between them are at most this many. 0 turns merging off (default 4).',
  visDistLabel: 'Maximum distance (units)',
  visDistHint: 'Samples farther apart than this many world units are not sightings. 0 means unlimited (default 0).',
  tradeOppHint:
    '“Missed trades” counts a death nobody answered only when a living teammate of the victim was within this distance of the killer (default 1000).',

  // Loadout thresholds — the four side-specific buy definitions that
  // replaced the two raw money inputs (T/CT × force/full).
  loadoutForceTLabel: 'T Force',
  loadoutForceCtLabel: 'CT Force',
  loadoutFullTLabel: 'T Full',
  loadoutFullCtLabel: 'CT Full',
  loadoutPerPlayer: 'one player',
  loadoutTeamOfFive: 'team of five',
  loadoutEdit: 'Edit',
  loadoutEditTitle: 'Edit this minimum loadout',
  loadoutNoItems: 'No equipment yet',
  loadoutNoPrices: 'Read CS2 data in the CS2 data section to value these loadouts.',
  loadoutNoPricesTitle:
    'Equipment prices come from your extracted Counter-Strike 2 data, so the dollar values cannot be shown yet.',
  loadoutCardsHint:
    'Each definition is one player’s cheapest full set of gear; the team figure is five of them.',
  // The loadout editor dialog
  loadoutEditorLabel: 'Minimum loadout editor',
  loadoutEditorTitle: '{side} {tier} minimum loadout',
  loadoutCancel: 'Cancel',
  loadoutEditorIntro:
    'The cheapest set of gear one player must hold for this buy. The team threshold is five times the value. Accept keeps the edit on its card until Save parameters applies it.',
  loadoutEditorNoPrices: 'Equipment values need extracted CS2 data.',
  loadoutCatPrimary: 'Primary weapons',
  loadoutCatSecondary: 'Secondary weapons',
  loadoutCatArmor: 'Armor',
  loadoutCatUtility: 'Grenades and utility',
  loadoutCatMisc: 'Miscellaneous',
  loadoutPlayerValue: 'One player’s loadout',
  loadoutTeamValue: 'Team threshold (five players)',
  // The editor's primary action ACCEPTS the draft: it stages the
  // definition on the card (saved/unsaved chip) and commits nothing —
  // Save parameters is the one commit (see saveRules below).
  loadoutAccept: 'Accept',
  loadoutCardSaved: 'saved',
  loadoutCardUnsaved: 'unsaved',
  loadoutCardUnsavedTitle:
    'Accepted here but not applied yet — Save parameters applies every accepted change and refreshes the analysis once.',
  loadoutQtyMaxed: 'At most {max} of these fit one player’s gear.',
  loadoutGrenadeFull: 'All {max} grenade slots are taken — remove one first.',
  loadoutUtilityMaxed: 'One player carries at most {max} grenades.',
  loadoutOrderForceHigh: '{side} Force is above {side} Full — lower Force or raise Full.',
  loadoutOrderFullLow: '{side} Full is below {side} Force — raise Full or lower Force.',
  // Save parameters is THE commit: it stores the trade rules and every accepted
  // loadout in ONE call — one rule bump, one background recompute.
  saveRules: 'Save parameters',
  noChanges: 'No changes — the parameters above are already saved.',
  saveNoChanges: 'No changes — the parameters were already saved with these values.',
  saveRecomputing: 'Saved — matches behind the new parameters recompute in the background.',
};
