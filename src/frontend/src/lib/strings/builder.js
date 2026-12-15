// strings/builder.js — Builder view chrome (views/Builder.svelte): list rows,
// header note, toolbar + filters, empty states, the metric form and the
// preview panel.
// Values are plain strings with {arg} placeholders (the catalog contract,
// strings/index.js); the view composes them with S.fill at the call site.
// Audit: node --test src/lib/strings-audit.test.js   (from frontend/)

export const builder = {
  // list-row actions (snippet)
  toggleAria: 'Enabled: {name}',
  toggleOnTitle: 'Enabled and computed. Switch off to keep it stored without computing.',
  toggleOffTitle: 'Disabled — stored, not computed. Turn on to compute it again.',
  toggleSweepLocked: 'Locked while metrics are computing. Switch it when they finish.',
  toggleBlockedOff: "Can't turn off: {reason}",
  toggleBlockedOn: "Can't turn on: {reason}",
  deleteMetric: 'Delete metric',
  deleteAria: 'Delete {name}',
  deleteConfirmTitle: 'Delete metric?',
  deleteConfirmMessage: 'Deletes "{name}". This can\'t be undone.',
  deleteConfirmLabel: 'Delete',
  // A document switch in the editor (another list row, New): the editor
  // asks before another metric replaces unsaved changes.
  discardConfirmTitle: 'Discard unsaved changes?',
  discardConfirmMessage: 'Your changes to this metric will be lost.',
  discardConfirmLabel: 'Discard',
  copyMetric: 'Copy',
  copyAria: 'Copy {name}',
  copyTitle: 'Save a copy of this metric as your own',
  // Both delete sites compose these (w19 item 23): the list row's
  // glyph button and the editor footer's destructive action — one
  // word, one aria shape, whichever surface shows the control.

  // header
  heading: 'Metric builder',
  headNoteScopes:
    'A match-scoped metric has one value per match; a profile-scoped metric has one career value per player; a map-scoped metric has one value per official map.',
  metricLanguageHelp: 'Metric language help',
  retry: 'Retry',

  // list toolbar + running-metrics popup (components/RunningMetricsDialog)
  runningLabel: 'Running metrics',
  runningTitle: 'See the metrics running now, and cancel any of them',
  runningHeading: 'Running metrics',
  runningNote: 'Cancelled metrics keep no values until you save them again.',
  runningNone: 'No metrics are running.',
  runningCancel: 'Cancel',
  runningCancelAria: 'Cancel {name}',
  runningClose: 'Close running metrics',
  runningLoadError: "Couldn't read the running metrics.",
  runningCancelError: "Couldn't cancel {name}.",
  runningDismiss: 'Dismiss',

  // list toolbar + filters
  metricsHeading: 'Metrics',
  newLabel: 'New',
  searchAria: 'Search metrics',
  searchPlaceholder: 'Search metrics…',
  filtersTitle: 'Choose which metrics the list shows',
  filtersLabel: 'Filters',
  metricFiltersAria: 'Metric filters',
  originLabel: 'Origin',
  filterBuiltIn: 'Built-in',
  filterCustom: 'Custom',
  filterPlugin: 'Plugin',
  typeLabel: 'Type',
  filterAuto: 'Auto',
  filterInt: 'Int',
  filterFloat1: 'Float1',
  filterFloat2: 'Float2',
  filterPercent: 'Percent',
  filterCurrency: 'Currency',
  // The Type group's seventh box (metrics Phase 7, 2026-11-18): the
  // key-valued identity metrics' filter treatment — like every format
  // option, declared on the definition (its `format` column), never in
  // the expression text.
  filterIdentity: 'Identity',
  // The list's ORIGIN group headers (the run labels over the rows).
  // The user-authored group's header reads "Custom" — it lists exactly
  // the rows the Origin group's Custom box selects (origin 'user'), so
  // the two media say one word for one set (W45's Custom filter
  // ruling); it replaced the inline "Yours" spelling with the catalog
  // home (one spelling per concept). "Builtins" is the header's plural
  // noun — the box's label stays the singular "Built-in".
  groupBuiltins: 'Builtins',
  groupCustom: 'Custom',
  groupPlugins: 'Plugins',
  // empty states + paging
  noMetricsMatch: 'No metrics match “{q}.”',
  noMetricsToShow: 'No metrics to show.',
  showingMetrics: 'Showing {n} metrics',
  loadingMore: 'Loading…',
  loadMore: 'Load more',

  // editor form
  editMetric: 'Edit metric',
  newMetric: 'New metric',
  // A built-in is edited in place (owner ruling 44): its SQL is the one
  // thing that changes; restore to default brings the shipped SQL back.
  builtinEditNote: 'Your edit replaces this built-in. Restore to default undoes it.',
  builtinEditedNote: 'Edited. Restore to default brings back the shipped expression.',
  restoreDefault: 'Restore to default',
  restoreTitle: 'Discard your edit and use the shipped expression',
  restoreConfirmTitle: 'Restore to default?',
  restoreConfirmMessage: 'Restore "{name}" to default? Your changes will be lost.',
  restoreConfirmLabel: 'Restore',
  pluginImmutable:
    'Plugin metrics are immutable — saving stores a copy of this definition as your own metric.',
  fieldName: 'Name',
  namePlaceholder: 'Enter a metric name…',
  fieldTitle: 'Title',
  titlePlaceholder: 'Enter a display label…',
  fieldShortName: 'Short name (optional)',
  shortNamePlaceholder: 'Enter a short label for narrow columns…',
  // The six-character cap (N3) — the save guard's report when a loaded
  // value is already over it (the input's maxlength stops new typing).
  shortNameTooLong: 'Short name must be 30 characters or fewer.',
  fieldFormat: 'Format',
  // Direction: the catalog's side a larger value favours (the tables' best
  // marks and tone read it). The label, the three option words and the
  // select's hover hint (a title=, so tier 2 by the strings-audit rule).
  fieldDirection: 'Direction',
  directionHint: 'Which side a larger value favours — the tables mark the best value on that side.',
  dirNeutral: 'Neutral',
  dirHigher: 'Higher',
  dirLower: 'Lower',
  fieldDoc: 'Doc (formula, required)',
  docPlaceholder: 'Document the formula — what it counts, over what…',
  fieldExpression: 'Expression',
  exprChecking: 'checking…',
  exprValid: 'Valid',

  // actions row
  saving: 'Saving…',
  saved: 'Saved',
  saveMetric: 'Save metric',
  saveNoteDefault: 'Saved metrics are appended to match reports in Reports.',

  // preview panel
  previewHeading: 'Preview',
  preview: 'Preview',
  running: 'Running…',
  previewTruncated: 'truncated',
  storedValuesLabel: 'Stored values ·',
  storedProfileScope: 'career (every player)',
  storedMatchScope: 'newest ready match #',
  storedMapScope: 'official map ',
  storedNoMatch: 'no ready match to read from yet',
  noGroups: 'No groups — empty result.',
  noStoredValues: 'No stored values for this metric yet.',
  colGroup: 'Group',
  colLabel: 'Label',
  colValue: 'Value',
  noDataBehind: 'no data behind this value',
  noPreviewYetLead: 'Nothing previewed yet — press Preview (or',
  noPreviewYetTail: 'on a metric).',
};
