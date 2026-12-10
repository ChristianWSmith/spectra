// strings/settings.js — Settings view chrome (views/Settings.svelte): About,
// Data, Import dirs, Background work, CS2 data, Appearance, Custom CSS,
// Plugins, Audio & voice and Analysis rules panels. The update check lives in About.
// Values are plain strings with {arg} placeholders (the catalog contract,
// strings/index.js); the view composes them with S.fill at the call site.
// The panel <h2> headings are catalog keys (`*Heading`); the pinned
// loading-chip copy stays inline (progress-presentation.dom.mjs pins it).
// docslockstep.test.js's panel census resolves `{S.settings.*}` headings
// back to their catalog values.
// Audit: node --test src/lib/strings-audit.test.js   (from frontend/)

export const settings = {
  // header + About
  settingsHeading: 'Settings',
  // panel headings (Settings.svelte <h2>, in page order)
  aboutHeading: 'About',
  dataHeading: 'Data',
  importDirsHeading: 'Import dirs',
  backgroundWorkHeading: 'Background work',
  appearanceHeading: 'Appearance',
  pluginsHeading: 'Plugins',
  overridesHeading: 'Custom CSS',
  audioVoiceHeading: 'Audio & voice',
  analysisRulesHeading: 'Analysis rules',
  dismissAria: 'Dismiss',
  // A non-failing extraction note (a pool map that did not extract, a
  // remembered map kept from earlier data). {note} is the note text.
  mapNoteLine: 'Note: {note}',
  spectraName: 'Spectra',
  aboutTagline: '— an offline CS2 demo viewer and match analysis toolkit.',
  updateCheckHint:
    'Checks GitHub Releases for a newer version and offers to install it when one exists.',
  checking: 'Checking…',
  checkForUpdates: 'Check for Updates…',

  // Data panel
  factDatabase: 'Database',
  factMatchesDir: 'Matches directory',
  factDemoCopies: 'Demo copies',
  factParserVersion: 'Parser version',
  demoCopyHint:
    'Spectra keeps a copy of each imported demo so Re-parse works after your original moves or disappears. Freeing copies reclaims space — matches keep their data, but Re-parse needs the original.',
  freeCopiesBusyTitle: 'An import is still running — try again once it finishes',
  freeCopiesEmptyTitle: 'No demo copies to free',
  freeCopiesTitle: 'Delete every demo copy from Spectra’s data folder',
  freeing: 'Freeing…',
  freeAllCopies: 'Free all demo copies',

  // Import dirs panel
  libraryListsLead: 'The Library lists',
  extDem: '.dem',
  extDemZst: '.dem.zst',
  importDirsNote:
    'files found in these import dirs and imports them with one click — originals are never moved, modified or deleted. Subfolders are scanned four levels deep; demos already in the Library are left out.',
  noImportDirs: 'No import dirs — the Library won’t offer any demos to import.',
  remove: 'Remove',
  retry: 'Retry',
  defaultsCustom: 'Saved as your list — the defaults no longer apply.',
  defaultsEffect:
    'Defaults in effect: your Downloads folder and the CS2 replay folder, where the client saves downloaded matches.',
  addFolder: 'Add folder…',
  resetDefaults: 'Reset to defaults',
  copyOnImportLabel: 'Copy demos into Spectra’s data folder',
  copyOnImportHint:
    'On (the default): every import keeps its own copy, so Re-parse works\n        after your original moves or is deleted. Off: nothing is duplicated —\n        Re-parse then needs that file to still exist.',

  // Background work panel
  backgroundWorkNote:
    'Imports, rules re-runs and CS2 data reads share one budget of heavy work on this machine.',
  parallelWorkLabel: 'Parallel work',
  parallelWorkHint: 'Tasks running at once. 1 = one at a time. Maximum {max}, this machine’s parallelism.',
  memoryHeadroomLabel: 'Memory headroom',
  memoryHeadroomHint: 'Free memory (MB) that must stay available before work starts. 0 = never wait.',

  // CS2 assets panel
  cs2AssetsNote:
    'Read from your own Counter-Strike 2 install on this machine. Nothing is uploaded, and no Valve assets ship with the app.',
  factCs2Install: 'CS2 install',
  notFound: 'not found',
  manualChip: 'manual',
  factCs2Status: 'Status',
  cs2MissingNote: 'Some CS2 data is missing. Read CS2 data to fill it in.',
  extractHint: 'Safe to run again, for example after a CS2 update.',
  chooseFolder: 'Choose folder…',

  // Appearance panel
  themeHint: 'Theme — Match system follows your OS. Dark and Light also insert their colour rule in Custom CSS.',
  themeAria: 'Theme',
  themeDark: 'Dark',
  themeLight: 'Light',
  themeSystem: 'Match system',
  fontSizeHint: 'UI scale — sets the base size. Most of the app sizes itself from it. Small and large insert a size rule; medium, the default, clears it.',
  fontSizeAria: 'UI scale',
  colorblindLabel: 'Colorblind mode',
  colorblindHint: 'Colorblind mode — clearer colors, plus shapes and labels. On also inserts its color rules.',
  colorblindOn: 'On',
  colorblindOff: 'Off',
  appearLabel: 'Animate new content',
  appearHint: 'Animations — new content fades in as it appears. Match system follows your motion setting.',
  appearHintSystemOff: 'Animations — new content fades in as it appears. Your system has motion turned off.',
  overridesHint: 'Custom CSS — layered on the base theme and UI scale.',
  overridesAria: 'CSS overrides',
  overridesNote: 'Clicking a button again replaces its rule. Edits apply as you type.',
  overridesReset: 'Reset overrides',

  // Plugins panel
  pluginsNoteLead: 'Declarative bundles: a single',
  pluginManifestName: 'spectra-plugin.json',
  pluginsNoteTail:
    'with your metrics and report\n      templates inlined. Enabled plugins contribute metrics and report\n      templates on the next list — no restart.',
  pluginPathAria: 'Plugin source path',
  browsePlugin: 'Browse…',
  choosePluginFileTitle: 'Choose the spectra-plugin.json file to install',
  installing: 'Installing…',
  installFromPath: 'Install from path',
  noPluginsYet: 'No plugins installed yet.',
  metricsContributedTitle: 'Metrics contributed',
  metricWord: 'metric',
  metricsWord: 'metrics',
  reportTplsContributedTitle: 'Report templates contributed',
  templateWord: 'template',
  templatesWord: 'templates',
  componentsContributedTitle: 'Components contributed',
  componentWord: 'component',
  componentsWord: 'components',
  invalid: 'invalid',
  disablePlugin: 'Disable plugin',
  enablePlugin: 'Enable plugin',
  enabled: 'Enabled',
  disabled: 'Disabled',
  failed: 'failed',
  removePluginLabel: 'Remove plugin',
  removePluginTitle: 'Remove this plugin and its bundle from disk',
  trustModelNote:
    'Trust model: install only bundles you built or got from someone you\n      trust — manifests may pin a sha256 hash; there is no auto-update.',

  // Build plugin… (the w23 dialog): the name/version line over the two
  // TokenSelect chip inputs (user-origin report templates + metrics
  // only), then the native save of the composed single-file manifest.
  buildPlugin: 'Build plugin…',
  buildDialogTitle: 'Build a plugin to share',
  buildPluginNote: 'Bundle your own metrics and report templates into one file to share.',
  buildNameLabel: 'Name',
  buildNamePlaceholder: 'Name this plugin…',
  buildVersionLabel: 'Version',
  buildTplsLabel: 'Report templates',
  buildTplsAria: 'Report templates to bundle',
  buildTplsPlaceholder: 'Search report templates…',
  buildMetricsLabel: 'Metrics',
  buildMetricsAria: 'Metrics to bundle',
  buildMetricsPlaceholder: 'Search metrics…',
  buildNoTpls: 'No report templates of your own yet.',
  buildNoMetrics: 'No custom metrics of your own yet.',
  buildComponentsLabel: 'Components',
  buildComponentsAria: 'Components to bundle',
  buildComponentsPlaceholder: 'Search components…',
  buildNoComponents: 'No components of your own yet.',
  buildZoneSetsLabel: 'Zone sets',
  buildZoneSetsAria: 'Zone sets to bundle',
  buildZoneSetsPlaceholder: 'Search zone sets…',
  buildNoZoneSets: 'No zone sets of your own yet.',
  buildSave: 'Save plugin',
  buildSaving: 'Saving…',
  buildSaved: 'Saved {name} to {path}',

  // Audio & voice panel
  audioSelfTestHint: 'Audio self-test — checks Spectra can open your audio device.',
  audioPass: 'PASS — audio device open at',
  audioFail: 'FAIL —',
  audioHintLead: 'Hint: on Linux install',
  gstPluginsGood: 'gst-plugins-good',
  audioHintTail: '(GStreamer) so WebKitGTK can open the audio device, then retry.',
  volVoiceHint: "Voice volume — the players' radio chatter in the replay.",
  volVoiceAria: 'Voice volume',
  volGunsHint: 'Guns volume — weapon fire in the replay.',
  volGunsAria: 'Guns volume',
  volUtilityHint: 'Utility volume — grenade detonations in the replay.',
  volUtilityAria: 'Utility volume',
  volC4Hint: "C4 volume — the planted bomb's beeps and its explosion.",
  volC4Aria: 'C4 volume',
  volAnnouncerHint: 'Announcer volume — the round-win / bomb voice lines in the\n        replay.',
  volAnnouncerAria: 'Announcer volume',
  volFootstepsHint: 'Footsteps volume — player footsteps and landings in the replay.',
  audioMuteNote: 'Mute buttons set how each replay starts.',
  volFootstepsAria: 'Footsteps volume',
  soundEffectsNote:
    'Sound effects are read from your local CS2 install (see CS2 data\n      below); the replay plays gun, utility, C4, announcer and footstep\n      sounds when they are available.',
  voiceDecodeNote:
    'Voice is decoded as the replay plays and streamed in small pieces — no\n      extra disk space, always in sync with the replay.',

  // Analysis rules panel
  tradeWindowLabel: 'Trade window (seconds)',
  tradeWindowHint: 'Kill after a teammate death within this window = trade (default 5).',
  tradeOppTitle:
    'A death is a missed trade opportunity only if a living teammate of the victim was within this distance of the killer at the death tick. Measured at import; saving recomputes analyzed matches.',
  tradeOppLabel: 'Trade-opportunity distance (units)',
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
    'The cheapest set of gear one player must hold for this buy. The team threshold is five times the value. Accept keeps the edit on its card until Save rules applies it.',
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
  // Save rules is the one commit (see saveRules below).
  loadoutAccept: 'Accept',
  loadoutCardSaved: 'saved',
  loadoutCardUnsaved: 'unsaved',
  loadoutCardUnsavedTitle:
    'Accepted here but not applied yet — Save rules applies every accepted change and refreshes the analysis once.',
  loadoutQtyMaxed: 'At most {max} of these fit one player’s gear.',
  loadoutGrenadeFull: 'All {max} grenade slots are taken — remove one first.',
  loadoutUtilityMaxed: 'One player carries at most {max} grenades.',
  loadoutOrderForceHigh: '{side} Force is above {side} Full — lower Force or raise Full.',
  loadoutOrderFullLow: '{side} Full is below {side} Force — raise Full or lower Force.',
  // Save rules is THE commit: it stores the trade rules and every accepted
  // loadout in ONE call — one rule bump, one background recompute.
  saveRules: 'Save rules',
  noChanges: 'No changes — the rules above are already saved.',
  saveNoChanges: 'No changes — the rules were already saved with these values.',
  saveRecomputing: 'Saved — matches behind the new rules recompute in the background.',
};
