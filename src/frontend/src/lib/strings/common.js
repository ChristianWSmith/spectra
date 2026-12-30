// strings/common.js — shared chrome — button labels, dialog verbs, generic nouns (Save/Cancel/Retry-class copy across every view)
// Populated by Sweep-B extraction; values are plain strings with {arg}
// placeholders — compose at the call site with fill() (strings/index.js).
// Audit: node --test src/lib/strings-audit.test.js   (from frontend/)

export const common = {
  // The one line every map view shows when the map has no picture (no tile pyramid).
  noPicture: 'No picture for this map.',
  // the start-up notice after a session that ended during heavy work (CrashNotice.svelte)
  crashNoticeTitle: 'Spectra closed unexpectedly while reading CS2 data. It may have run out of memory.',
  crashNoticeAdvice: 'Close other programs or lower Parallel work under Settings, then try again.',
  crashNoticeMaps: 'Maps being read: {maps}.',
  crashNoticeClose: 'Close notice',
  // Keyboard key names the widgets compare against (not copy: the key the event reports).
  keyEscape: 'Escape',
  // source editor: the expand toggle on every Monaco / textarea source box
  expandEditor: 'Expand editor',
  collapseEditor: 'Collapse editor',
  // the big-screen toggle on a builder's preview
  expandPreview: 'Expand preview',
  collapsePreview: 'Collapse preview',
  closePreview: 'Close preview', // the X on the full-screen preview results
  filtersLabel: 'Filters', // a list's filter dropdown: its button's name
  filtersTitle: 'Filter the list',
  // The chips the builder lists and editors share (components/Chip.svelte): one spelling each.
  chipBuiltin: 'built-in', // a shipped row (the edit stays in place)
  chipEdited: 'edited', // a built-in whose shipped version has an edit over it
  chipEditedTitle: 'You have edited this built-in. Its shipped version is the default.',
  chipPlugin: 'plugin', // a row a plugin owns
  chipPluginDisabled: 'disabled', // the owning plugin is switched off
  chipReadOnly: 'read-only source', // a plugin row: it can be copied, not edited
  chipViewMatch: 'match view', // a component the user placed on the match view
  chipViewProfile: 'profile view', // a component the user placed on the profile view
  chipViewMaps: 'maps view', // a component the user placed on the maps view
  // docs popup (DocsPopup.svelte — routed at merge, strings Stage 1 ∥ docs wave)
  closeHelp: 'Close help',
  closeLabel: 'Close', // a fullscreen popup's close button: title + aria-label
  tocLabel: 'Contents',
  guideTabsLabel: 'Guide tabs', // the strip's aria-label (div.tabs[role=tablist])
  searchSections: 'Search', // header input: placeholder + aria-label
  searchPrev: 'Previous match', // match-stepper button: title + aria-label
  searchNext: 'Next match', // match-stepper button: title + aria-label
  noSectionsMatch: 'No sections match your search.', // TOC empty state under a filter
  guideComingSoon: 'Coming soon — this part of the guide isn\'t written yet.',
  // manual TOC subsection toggle (manual-console wave, 2026-11-14) — the
  // one per-major fold button; the label reads from the EXPANDED state
  // (aria-expanded carries the state too)
  collapseSubsections: 'Collapse subsections',
  expandSubsections: 'Expand subsections',

  // App shell (App.svelte — the sidebar rail and the replay dock)
  appSidebarLabel: 'Main', // <nav class="sidebar"> accessible name
  appMarkAlt: 'Spectra', // alt text for the About section's logo (public/logo.png)
  appHelpLabel: 'Help', // sidebar Help button: title + aria-label
  appPowerLabel: 'Power-user tabs', // sidebar code button (folder of builder/console tabs): title + aria-label
  viewHelp: 'Help for this view', // view-header `?` (HelpButton.svelte): title + aria-label
  appExpandReplayLabel: 'Expand replay', // collapsed dock wrapper: title + aria-label
  appCloseReplayLabel: 'Close replay', // dock close X: aria-label
  appCloseReplayTitle: 'Close the replay — it reloads when reopened', // dock close X: title
  navMatchDisabled: 'Open a match first', // disabled sidebar Match tab: title (why it is greyed)

  // Floating background-work indicator (App.svelte's .wk-pill)
  workIndicatorLabel: 'Background work', // the pill's short label beside the chip
  workIndicatorDismissLabel: 'Hide indicator', // the pill's icon-only ✕: aria-label
  workIndicatorDismissTitle: 'Hide the indicator — background work keeps running', // the ✕: title
  // The addendum line shown while the free-memory gate is holding work
  // back (the "system memory low" line the owner asked for, 2026-12-07):
  // tier 1 as rendered copy, its title explanation tier 2.
  workIndicatorHoldNote: 'System memory low — work starts when memory frees',
  workIndicatorHoldTitle:
    'Background work is waiting to start until enough memory is free above your Memory headroom setting.',

  // economy curve panel (EconCurve.svelte — the hand-rolled SVG chart)
  econCurveEquipHeading: 'Equip value per round', // panel heading, equip metric
  econCurveNetWorthHeading: 'Team net worth per round', // panel heading, net-worth metric
  econCurveMetricGroupLabel: 'Curve metric', // toggle group aria-label
  econCurveEquipToggle: 'Equip value', // toggle button label
  econCurveNetWorthToggle: 'Net worth', // toggle button label
  econCurveNoRows: 'No economy rows for this match.', // empty state
  econCurveTeamLinesLabel: 'Team lines', // legend aria-label
  econCurveEquipAria: 'equipment value', // chart aria-label, equip metric
  econCurveNetWorthAria: 'net worth', // chart aria-label, net-worth metric
  econCurveChartAriaSuffix: ' per round, one line per team — click a column to open the round', // chart aria-label, after the metric name
  econCurveOpenRoundAria: 'Open round ', // hit-area aria-label prefix, before {r.round}
  econCurveRoundTitle: 'Round ', // round number prefix (<title> + tooltip <strong>)
  econCurvePistolChip: 'pistol', // hover tooltip's pistol-round chip
  econCurveTooltipEquip: 'equip', // hover tooltip column label
  econCurveTooltipNetWorth: 'net worth', // hover tooltip column label
  econCurveStripLabel: 'Round strip', // winner-strip aria-label
  // Strip legend (the <p> under the strip): each phrase runs up to the
  // next codicon glyph; the values carry the exact spacing the static
  // text rendered with (edge whitespace the compiler trimmed is already
  // trimmed here — rendered text stays byte-identical).
  econCurveStripPistol: ' pistol round · ',
  econCurveStripFavorite: ' favorite (higher buy\n      type) held · ',
  econCurveStripUpset: ' upset (lower buy type\n      won) · ',
  econCurveStripEven: ' even buy (toss-up) · ',
  econCurveStripNoVerdict: ' no verdict · click a round to open\n      it',

  // confirmation dialog (ConfirmDialog.svelte — the one window.confirm replacement)
  confirmDialogCancel: 'Cancel', // the cancel button label (the confirm button's label is the caller's confirmLabel prop)

  // shutdown "Saving" dialog (SavingDialog.svelte — the quit gate's drain popup)
  savingHeading: 'Saving', // the dialog's heading, body text and aria-label while the drain runs
  savingQuitAnyway: 'Quit anyway', // the halted-drain error state's force-quit button

  // kill-event flag chips (EventFlags.svelte — the "no flags apply" fallback)
  eventFlagsNone: 'none', // rendered when the none prop is set and no flag chip applies

  // event-filter bar (FilterBar.svelte — the Replay feed's advanced filter)
  filterBarLabel: 'Event filters', // the group aria-label
  filterBarRound: 'Round', // the round row's label cell
  filterBarFrom: 'from', // round-from input placeholder
  filterBarTo: 'to', // round-to input placeholder
  filterBarFirstRound: 'First round', // round-from input aria-label
  filterBarLastRound: 'Last round', // round-to input aria-label
  filterBarPlayer: 'Player', // the player facet's label cell
  filterBarAll: 'All', // every unconstrained <select>'s option text
  filterBarSide: 'Side', // the side facet's label cell
  filterBarStartSide: 'Start side', // the start-side facet's label cell (the options are sides, not teams)
  filterBarStartedCt: 'Started CT', // team option — the start-side identity spelled out
  filterBarStartedT: 'Started T', // team option — the start-side identity spelled out
  filterBarWeapon: 'Weapon', // the weapon facet's label cell
  filterBarDist: 'Dist', // the distance row's label cell
  filterBarMin: 'min', // distance-min input placeholder
  filterBarMax: 'max', // distance-max input placeholder
  filterBarMinDist: 'Minimum distance', // distance-min input aria-label
  filterBarMaxDist: 'Maximum distance', // distance-max input aria-label
  filterBarHeadshotsOnly: 'Headshots only', // the headshot facet's label cell
  // The Position row (the bbox filter — first-class and manually
  // enterable): the row label, the two static axis labels (NO input
  // placeholders — Check E stays out; the axis letter in front of each
  // min–max pair is the per-field visible name) and one aria-label per
  // spinner. The old chip's two fill strings left WITH the chip: the
  // bounds are now readable in the inputs themselves.
  filterBarPosition: 'Position', // the position row's label cell
  filterBarBboxAxisX: 'X', // static axis label in front of the X min–max pair
  filterBarBboxAxisY: 'Y', // static axis label in front of the Y min–max pair
  filterBarBboxMinX: 'Position minimum X', // the x-min spinner's aria-label
  filterBarBboxMaxX: 'Position maximum X', // the x-max spinner's aria-label
  filterBarBboxMinY: 'Position minimum Y', // the y-min spinner's aria-label
  filterBarBboxMaxY: 'Position maximum Y', // the y-max spinner's aria-label
  filterBarClearBbox: 'Clear position filter', // the clear × button's aria-label
  filterBarReset: 'Reset', // the local reset button

  // canvas heatmap layer (HeatmapLayer.svelte — the radar/raster overlay)
  heatmapLayerLabel: 'Heatmap over the map grid', // the canvas aria-label
  heatmapLayerDrillTitle: 'Drag a box or click the map to open the replay events for that region', // drillable kind: the canvas tooltip
  heatmapLayerNoDrillTitle: 'No region drill for this heatmap kind — its raster has no event rows behind it', // non-drillable kind: the canvas tooltip

  // landmark row (LandmarkRow.svelte — the shared event presentation)
  landmarkRowRoundPrefix: 'Round ', // the round label cell + its tooltip prefix
  landmarkRowSiteInfix: ' · site ', // between a site event's kind and its site
  landmarkRowTitleInfix: ' — tick ', // between the row title and its tick
  landmarkRowTickTitle: 'tick ', // the match-clock tooltip prefix

  // required CS2 data setup (MapPackPrompt.svelte — the first-run screen
  // that cannot be dismissed; IMPLEMENTATION.md 5.2 and 5.5 wording)
  mapPackNotFoundTitle: 'Counter-Strike 2 not found', // not-found variant: dialog label + heading
  mapPackFoundTitle: 'Found Counter-Strike 2', // found variant: heading
  mapPackInstallFallback: 'CS2 install', // the path line's fallback when no path is known yet
  mapPackChooseFolder: 'Choose folder…', // the manual-install button label (the only action when not found)
  mapPackRetry: 'Retry', // re-runs the CS2 probe after a probe error (not shown for not-found)
  mapPackExtracting: 'Reading CS2 data…', // the read button, busy
  mapPackExtractAll: 'Read CS2 data', // the read button, idle (the verb is "Read", not "Extract")
  mapPackImport: 'Import data', // the import button beside the read (and beside Choose folder… when CS2 is not found)
  mapPackImportHint: 'Import reads a zip made by Export data in Settings, for example from another of your machines. It replaces the maps the zip holds.', // the popup's note on the import
  cs2ImportingTitle: 'Importing CS2 data', // the title while an import runs from this popup
  cs2DoneTitle: 'CS2 data is ready', // the finished view's title after a read or import
  cs2DoneLine: 'Done goes to the app. Back changes maps or renders high-res radars.', // the finished view's line
  cs2DoneButton: 'Done', // closes the CS2 data screen
  cs2BackButton: 'Back', // returns from the finished view to the normal view
  // The question before a user-started read when free memory is short (the backend's rule
  // decides; nothing has started yet). Continue starts the read as usual; Cancel starts nothing.
  mapPackLowMemoryTitle: 'Low memory',
  mapPackLowMemoryMessage: 'Spectra may run out of memory. Close other programs first.',
  mapPackLowMemoryContinue: 'Continue anyway',
  mapPackLowMemoryCancel: 'Cancel',
  // The CS2 data as one status (Ready, Missing, Reading…) on the screen and in
  // Settings; Outdated on the screen when a pack needs a re-read (stale).
  cs2DataName: 'CS2 data', // the whole set the read produces
  // The map list (components/MapChoices.svelte): one shared control in the first-run
  // prompt and in Settings > CS2 data.
  mapChoiceSummary: 'Maps: {count} selected', // the collapsed line; {count} is the selected maps
  mapChoicePanelLabel: 'maps to read', // the popover's accessible name
  mapChoiceProbing: 'Reading the maps in your CS2 install…',
  mapChoiceFailed: 'Couldn\'t read the maps in this CS2 install: {err}',
  mapChoicePoolUnreadable: 'Active Duty pool not read ({err}). Showing maps on disk and turned on.',
  mapChoiceActiveDuty: 'Active Duty',
  mapChoiceOther: 'Other maps',
  mapChoiceActiveOnly: 'Active Duty only',
  mapChoiceAll: 'All',
  mapChoiceFilter: 'Filter maps',
  mapChoiceData: 'data',
  mapChoiceNotOffered: 'not in this install',
  mapChoiceNone: 'None',
  mapChoiceApplies: 'Applies at the next read. Turning a map off keeps its data.',
  cs2StateReady: 'Ready', // all of the CS2 data is present
  cs2StateMissing: 'Missing', // some of the CS2 data is not present yet
  cs2StateStale: 'Outdated', // every part is present but a map pack was read by an older Spectra
  cs2StateReading: 'Reading…', // the CS2 data is being read right now
  cs2ReadDone: 'CS2 data read.', // the result line after a successful read
  cs2Finishing: 'Finishing…', // after the last step, while the read is applied
  cs2SetupHeading: 'Set up CS2 data', // the Settings section heading and the screen's lead
  cs2SetupTabsLabel: 'CS2 data sections', // the tab strip's accessible name (CS2 data and High-res radars)
  // The progress list of a CS2 data read (AssetRunList.svelte). Plain English;
  // the step texts name what the read is doing, the counts follow them.
  runListLabel: 'CS2 data read progress', // the list's accessible name
  runCountLine: '{done} of {total} done', // the overall line
  runLeftLine: '{time} left', // the time estimate
  runEstimating: 'Estimating time left…', // before the estimate is stable
  runWaitingImports: 'Waiting for running imports to finish', // the read waits; the time left does not count it
  runFailedCount: '{n} failed', // the overall line after a read, when a row failed
  cs2ReadingTitle: 'Reading Counter-Strike 2 data', // the title while a read runs
  runSecondsLeft: '{n} s', // duration pieces of the estimate
  runMinutesLeft: '{n} min',
  runHoursLeft: '{h} h {m} min',
  runStepPack: 'Reading map data', // the step of one map (zones, sites, layout)
  runStepGeometry: 'Reading geometry',
  runStepFloors: 'Learning floors',
  runStepPlanning: 'Planning the picture',
  runStepDrawing: 'Making tiles, {done} of {total}', // the map pictures in tiles, for both a radar picture and a drawn one
  runStepDrawingOnly: 'Making tiles', // while the total is not known yet (a later section's planning)
  runStepIcons: 'Reading icons',
  runStepSounds: 'Reading sounds',
  runStepWeapons: 'Reading weapon stats',
  runStepPromote: 'Saving the new data',
  runStateQueued: 'Waiting',
  runStateRunning: 'In progress',
  runStateDone: 'Done',
  runStateFailed: 'Failed',
  runStateSkipped: 'Not started',
  runRowNote: 'Note: {note}',
  runRowError: 'Failed: {error}',
  runNameIcons: 'Icons', // the install rows' names
  runNameSounds: 'Sounds',
  runNameWeapons: 'Weapon stats',
  runNamePromote: 'Install',
  cs2SetupClose: 'Close', // the dialog's close button (opened from Settings, not while a read runs)
  cs2MoreDetails: 'Folder and maps', // folds the intro, folder and map choice under the list after a read with failures
  // The high-res render list of the CS2 data dialog (MapPackPrompt, MapRenderList, TileDetailChoice).
  renderHeading: 'High-res radars',
  renderHint:
    "Drawn from the game's 3D data. Sharper when you zoom in. Takes one to three minutes per map at FHD, longer at higher resolutions, and about 4 GB of free memory.",
  renderResolutionLabel: 'Resolution',
  renderResolutionHint: 'Applies to the next render. Renders you already made are kept.',
  renderListLabel: 'Extracted maps',
  renderStateNone: 'Game radar', // a map with no high-res render: the game's own radar
  renderStateHighRes: 'High-res, {res}', // a map with a render; {res} is its short resolution name
  renderResSd: 'SD',
  renderResHd: 'HD',
  renderResFhd: 'FHD',
  renderResQhd: 'QHD',
  renderResUhd4k: '4K',
  // A render at the chosen resolution would not be finer than the map's game radar: no Render button there.
  renderRefusedReason: "The game's radar is already this fine; a render would add no detail.",
  renderButton: 'Render',
  renderAgainButton: 'Render again',
  renderCancelButton: 'Cancel', // takes a waiting map out of the queue
  renderingTitle: 'Rendering high-res radars', // the dialog title while renders run
  renderLocked: 'This window stays open when the renders are done.', // why close is unavailable while renders run
  cs2SetupLocked: 'Done is available once the CS2 data is ready.', // why close is unavailable (opened by a missing kind)
  cs2SetupLockedFromSettings: 'The window stays open afterwards.', // why close is unavailable (opened from Settings)
  cs2SetupFromSettingsIntro: 'Read again after a game update. Current data stays if a read fails.',
  cs2SetupOpenSettings: 'Open CS2 data', // Settings' button that opens this dialog
  // Body paragraphs of the required setup screen (HINT_KEYS: tier-2 copy).
  mapPackNotFoundIntro:
    'Spectra needs data from your local Counter-Strike 2 installation before it can import matches. Choose the folder where Counter-Strike 2 is installed.',
  mapPackNotFoundFine:
    'Nothing from Counter-Strike ships with the app, and nothing is uploaded. Your game files are read locally and the data is stored in Spectra\'s data folder on this machine.',
  mapPackFoundIntro:
    'Spectra reads CS2 data from your local Counter-Strike 2 installation. Importing matches needs all of it.',
  mapPackFoundFine:
    'Data is read from your game files and stored in Spectra\'s data folder on this machine. Nothing is uploaded, and nothing from Counter-Strike ships with the app.',

  // match picker (MatchPicker.svelte — the Explorer/Reports match selector)
  matchPickerTriggerLabel: 'Match', // the trigger button's aria-label
  matchPickerFilterLabel: 'Filter matches', // the filter input's aria-label
  matchPickerFilterPlaceholder: 'Filter matches…', // the filter input's placeholder
  matchPickerListLabel: 'Matches', // the listbox's aria-label
  matchPickerRoundsTitle: 'Rounds', // the rounds-count cell's tooltip
  matchPickerDurationTitle: 'Duration', // the duration cell's tooltip
  matchPickerShowing: 'Showing {cap} of {n} — type more to narrow.', // the render-cap hint (fill: cap = the render cap, n = matches after filtering)
  matchPickerNoMatch: 'No matches match “{q}.”', // empty state under a typed query (fill: q = the query)
  matchPickerEmpty: 'No matches yet — import one in the Library.', // empty state with no query

  // picker popover footers (MatchPicker + PlayerPicker share the ↑↓/Enter/Esc row)
  pickerMoveHint: ' move', // after the ↑↓ arrow glyphs
  pickerEnterSelect: 'Enter select',
  pickerEscClose: 'Esc close',

  // payload browser (PayloadTree.svelte — Explorer's generic payload tree)
  payloadTreeNoKeys: 'No keys match “{query}.”', // the key-filter empty state (fill: query = the filter text)

  // player card (PlayerCard.svelte — one player's live replay card)
  playerCardNoStateTitle: 'No player state for this match', // the whole-card tooltip when no state stream exists
  playerCardFollowTitle: 'Camera follows this player', // the follow marker's tooltip
  playerCardDeadTitle: 'Dead — showing last-known state', // the DEAD chip's tooltip
  playerCardDeadLabel: 'dead', // the DEAD chip's text
  playerCardNoStreamTitle: 'This replay has no player state stream', // the "no state" marker's tooltip
  playerCardNoStateLabel: 'no state', // the "no state" marker's text
  playerCardMuteLabel: 'Mute {name}', // the mute button's aria-label (fill: name = the player)
  playerCardReloadingTitle: 'Reloading', // the reload ring's tooltip
  playerCardMoneyTitle: 'Unspent money', // the money cell's tooltip
  playerCardC4Title: 'C4 bomb', // the bomb badge's tooltip
  playerCardKitTitle: 'Defuse kit', // the kit badge's tooltip
  playerCardKitLabel: 'Kit', // the kit badge's icon alt + its mandatory text fallback

  // player picker (PlayerPicker.svelte — the Reports target selector)
  playerPickerTriggerLabel: 'Player', // the trigger button's aria-label
  playerPickerSelectPlayer: 'Select player…', // the trigger's empty-selection text
  playerPickerFilterLabel: 'Filter players', // the filter input's aria-label
  playerPickerFilterPlaceholder: 'Filter players…', // the filter input's placeholder
  playerPickerListLabel: 'Players', // the listbox's aria-label
  playerPickerKdaTitle: 'K / D / A in this match', // the K/D/A cell's tooltip
  playerPickerMatchesSuffix: ' matches', // after the career-matches count
  playerPickerAdrSuffix: ' ADR', // after the career ADR value
  playerPickerInMatch: 'in this match', // the line-2 state, player appears in the selected match
  playerPickerNotInMatch: 'not in this match', // the line-2 state, player absent from the match
  playerPickerSeenPrefix: 'seen ', // before the last-seen date
  playerPickerNoMatch: 'No players match “{q}.”', // empty state under a typed query (fill: q = the query)
  playerPickerEmpty: 'No players yet — import a match in the Library.', // empty state with no query

  // round progression strip (RoundStrip.svelte — one cell per round)
  roundStripLabel: 'Round progression', // the strip's aria-label
  // The round button cut (the shared .rcut look): upper-left is the winning team, lower-right its side.
  roundCutKey: 'Upper left: the winning team. Lower right: the side it played.',

  // sortable table header (SortTh.svelte — label + direction caret)
  dismissErrorLine: 'Dismiss error', // the ✕ of a view's own error line
  sortThSortByPrefix: 'Sort by ', // the sort button's aria-label, before the column label

  // suggestion dropdown (SuggestInput.svelte — the one suggest panel)
  suggestInputSuggestions: 'Suggestions', // the listbox's fallback aria-label
  suggestInputMatchWord: ' match', // the player row's count word, before the plural morpheme
  suggestInputAdrPrefix: 'ADR ', // the player row's career ADR prefix

  // player search (Profiles, PlayerProfile, Library's player facet, SuggestInput's player hint)
  searchPlayersAria: 'Search players', // the search box's aria-label (and PlayerProfile's sr-only label)
  searchPlayersHint: 'Search players...', // the player-search box's placeholder (three ASCII periods)

  // metric value state (metricstate.js — the value-slot tooltip; componentruntime/readstate.js — a disabled read's error text)
  metricNoDataTitle: 'no data for this subject', // the value slot's no-data tooltip (subject-neutral)
  metricDisabled: 'disabled — stored, not computed; turn it on to compute it again', // the disabled metric's tooltip and failed-read text

  // team column (TeamColumn.svelte — one team's card stack)
  teamColumnMuteLabel: 'Mute {name} voice', // the team mute button's aria-label (fill: name = the team)
};
