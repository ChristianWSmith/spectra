// strings/settings.js — Settings view chrome (views/Settings.svelte): About,
// Data, Import dirs, Background work, CS2 data, Appearance, Custom CSS,
// Plugins and Audio & voice panels. The update check lives in About; the
// Analysis rules panel lives with the Analysis primitives view
// (strings/analysisrules.js).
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
  dismissAria: 'Dismiss',
  // A non-failing extraction note (a pool map that did not extract, a
  // remembered map kept from earlier data). {note} is the note text.
  mapNoteLine: 'Note: {note}',
  spectraName: 'Spectra',
  aboutTagline: '— an offline CS2 demo viewer and match analysis toolkit.',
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
  removeDirFromList: 'Remove from the list (the folder is not deleted)',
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
    'Imports, asset extraction, CS2 data reads and re-runs that rebuild visibility share one budget of heavy work on this machine. Other rule re-runs are light work and do not count against it.',
  parallelWorkLabel: 'Parallel work',
  parallelWorkHint: 'Tasks running at once. 1 = one at a time. Maximum {max}, this machine’s parallelism.',
  memoryHeadroomLabel: 'Memory headroom',
  memoryHeadroomHint: 'Free memory (MB) that must stay available before work starts. 0 = never wait.',
  firstReserveLabel: 'First-job reserve',
  firstReserveHint:
    'Extra free memory (MB) above the headroom that a map drawing needs to start beside another, and that the low-memory warning checks. Used until a drawing is measured, then its real growth counts.',

  // CS2 assets panel
  cs2AssetsNote:
    'Read from your own Counter-Strike 2 install on this machine. Nothing is uploaded, and no Valve assets ship with the app.',
  factCs2Install: 'CS2 install',
  notFound: 'not found',
  manualChip: 'manual',
  factCs2Status: 'Status',
  cs2MissingNote: 'Some CS2 data is missing. Open CS2 data to fill it in.',
  cs2OpenHint: 'Reading, and the list of its progress, happen in the CS2 data window.',
  cs2TransferNote:
    'Export writes all extracted CS2 data to one zip file. Import reads such a zip and replaces the maps it holds. Other maps stay.',
  cs2ExportButton: 'Export data', // the card's button: saves the extracted CS2 data as one zip
  cs2ImportButton: 'Import data', // the card's button: reads a zip made by Export data
  cs2ExportBusy: 'Exporting…', // the export button while the zip is written
  cs2ImportBusy: 'Importing…', // the import button while the zip is read
  cs2ExportDone: 'Saved to {path}: {count} {word}, {size}.', // the export's result line
  cs2ImportDone: 'Imported {count} {word} from {file}.', // the import's result line
  extractHint: 'Safe to run again, for example after a CS2 update.',
  chooseFolder: 'Choose folder…',

  // Appearance panel
  themeName: 'Theme',
  themeHint: 'Match system follows your OS. Dark and Light also insert their colour rule in Custom CSS.',
  themeAria: 'Theme',
  themeDark: 'Dark',
  themeLight: 'Light',
  themeSystem: 'Match system',
  fontSizeName: 'UI scale',
  fontSizeHint: 'Sets the base size. Most of the app sizes itself from it. Small and large insert a size rule; medium, the default, clears it.',
  fontSizeAria: 'UI scale',
  colorblindLabel: 'Colorblind mode',
  colorblindName: 'Colorblind mode',
  colorblindHint: 'Clearer colors, plus shapes and labels. On also inserts its color rules.',
  colorblindOn: 'On',
  colorblindOff: 'Off',
  highVisName: 'High vis replay',
  highVisHint: 'Adds a thin white and black outline to replay and exported map marks, so they stand out on busy maps. Off by default.',
  highVisOn: 'On',
  highVisOff: 'Off',
  highResName: 'Use high-res radar when available',
  highResHint:
    "On shows a map's high-res render where one exists. Off shows the game's own radar everywhere. Renders are kept either way.",
  highResOn: 'On',
  highResOff: 'Off',
  highResFailed: 'The setting could not be saved.',
  appearLabel: 'Animate new content',
  appearName: 'Animations',
  appearHint: 'New content fades in as it appears. Match system follows your motion setting.',
  appearHintSystemOff: 'New content fades in as it appears. Your system has motion turned off.',
  infoAria: 'More information about',
  overridesHint: 'Custom CSS — layered on the base theme and UI scale.',
  overridesAria: 'CSS overrides',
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
  audioSelfTestName: 'Audio self-test',
  audioInputLabel: 'Input device',
  audioInputHint: 'The microphone voice notes are recorded from.',
  audioInputDefault: 'System default',
  audioInputUnavailable: 'Recording is not available on this computer.',
  audioInputMissing: 'Microphone not connected. Using the system default for now.',
  audioInputFellBack: 'Microphone not connected. Recording from the system default.',
  audioInputLevel: 'Input level',
  audioTestMicLabel: 'Test microphone',
  audioTestMicHint: 'Records a few seconds, plays them back, and keeps nothing.',
  audioTestMicStart: 'Record test',
  audioTestMicStop: 'Stop',
  audioTestMicPlayed: 'Playing the test recording. It is not kept.',
  audioTestFailed: "Couldn't record from the microphone.",
  audioSelfTestHint: 'Checks Spectra can open your audio device.',
  audioPass: 'PASS — audio device open at',
  audioFail: 'FAIL —',
  audioHintLead: 'Hint: on Linux install',
  gstPluginsGood: 'gst-plugins-good',
  audioHintTail: '(GStreamer) so WebKitGTK can open the audio device, then retry.',
  volVoiceName: 'Voice volume',
  volVoiceHint: "The players' radio chatter in the replay.",
  volVoiceAria: 'Voice volume',
  volGunsName: 'Guns volume',
  volGunsHint: 'Weapon fire in the replay.',
  volGunsAria: 'Guns volume',
  volUtilityName: 'Utility volume',
  volUtilityHint: 'Grenade detonations in the replay.',
  volUtilityAria: 'Utility volume',
  volC4Name: 'C4 volume',
  volC4Hint: "The planted bomb's beeps and its explosion.",
  volC4Aria: 'C4 volume',
  volAnnouncerName: 'Announcer volume',
  volAnnouncerHint: 'The round-win and bomb voice lines in the replay.',
  volAnnouncerAria: 'Announcer volume',
  volFootstepsName: 'Footsteps volume',
  volFootstepsHint: 'Player footsteps and landings in the replay.',
  volDropsName: 'Drops volume',
  volDropsHint: 'Items landing on the floor in the replay: weapons, utility and kits.',
  volDropsAria: 'Drops volume',
  audioMuteNote: 'Mute buttons set how each replay starts.',
  spatialAudioLabel: 'Attenuation',
  spatialOn: 'On',
  spatialOff: 'Off',
  spatialAudioHint: 'Sounds outside the replay view get quieter and more muffled.',
  volFootstepsAria: 'Footsteps volume',
  soundEffectsNote:
    'Sound effects are read from your local CS2 install (see CS2 data\n      below); the replay plays gun, utility, C4, announcer, footstep and drop\n      sounds when they are available.',

};
