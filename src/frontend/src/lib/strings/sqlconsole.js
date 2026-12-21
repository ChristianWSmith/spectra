// strings/sqlconsole.js — SQL console chrome (the power surface's copy: the
// statement and saved-query forms, the result grid and pager, the export
// menu, the schema and history lists). Owner ruling: power surfaces are NOT
// exempt from the catalog — every user-facing English string lives here, so
// localization is one place.
// Extracted from views/SqlConsole.svelte; values are plain strings with {arg}
// placeholders — compose at the call site with S.fill(S.sqlconsole.slot, { arg }).
// Audit: node --test src/lib/strings-audit.test.js   (from frontend/)

export const sqlconsole = {
  heading: 'SQL console',
  // The header's note: the console's runs are read-only (store.RunConsole).
  headNote: 'read-only',
  slowChip: 'running…',
  slowElapsed: '{s} s',
  runningLabel: 'Running…',
  schemaHeading: 'Schema',
  connectionChip: 'read-only connection · multi-statement and writes rejected',
  connectionTitle:
    'The console opens a separate connection: mode=ro + query_only, single statement only — multi-statement and writes are rejected before execution.',
  retry: 'Retry',
  noColumns: 'No columns.',
  columnTitle: '{name} {type}{note} · click to insert',
  columnNote: ' — {note}',
  statementHeading: 'Statement',
  // The screen-reader name of the right pane's tab strip.
  tabsAria: 'SQL console panes',
  statementAria: 'SQL statement',
  namePlaceholder: 'name…',
  nameAria: 'Query name',
  descriptionPlaceholder: 'description…',
  descriptionAria: 'Query description',
  save: 'Save',
  nameRequired: 'Query name is required.',
  descriptionRequired: 'Query description is required.',
  sqlRequired: 'SQL is required.',
  runTitle: 'Ctrl/Cmd+Enter runs the statement.',
  run: 'Run',
  // The escape hatch beside Run, shown only while a statement runs: it
  // stops the run, which comes back worded as canceled (the service's
  // run registry — queryservice.go, CancelQuery).
  cancel: 'Cancel',
  dismiss: 'Dismiss',
  resultsTitle: 'Results',
  msChip: '{ms} ms',
  rowsChip: '{count} rows',
  exportTitle: 'Export every returned row as JSON or CSV',
  exportLabel: 'Export',
  exportFormatAria: 'Export format',
  json: 'JSON',
  csv: 'CSV',
  exportFailed: 'Export failed: {err}',
  zeroRows: '0 rows.',
  pageRange: 'Rows {start}–{end} of {total}',
  prev: 'Prev',
  next: 'Next',
  runHint: 'Run a statement to see rows here.',
  savedHeading: 'Saved queries',
  savedEmpty: 'Nothing saved yet — run a statement, name it, describe it, press Save.',
  savedFilterPlaceholder: 'Search saved queries…',
  savedFilterAria: 'Search saved queries',
  historyFilterPlaceholder: 'Search history…',
  historyFilterAria: 'Search history',
  noMatches: 'No matches.',
  showingSaved: 'Showing {count} saved queries',
  loading: 'Loading…',
  loadMore: 'Load more',
  deleteSavedTitle: 'Delete saved query',
  deleteSavedAria: 'Delete {name}',
  deleteSavedConfirmTitle: 'Delete saved query?',
  deleteSavedConfirmMessage: 'Deletes "{name}". This can\'t be undone.',
  deleteSavedConfirmLabel: 'Delete',
  historyHeading: 'History (last 50)',
  clear: 'Clear',
  clearHistoryConfirmTitle: 'Clear query history?',
  clearHistoryConfirmMessage: 'Every run in the history is removed. This can\'t be undone.',
  clearHistoryConfirmLabel: 'Clear',
  okTitle: 'ok',
  errorTitle: 'error',
  historyMeta: '{ms} ms · {rows} rows',
  removeHistoryTitle: 'Remove this line from history',
  removeHistoryAria: 'Remove history line: {sql}',
  removeHistoryConfirmTitle: 'Remove this history line?',
  removeHistoryConfirmMessage: 'This line is removed from your query history.',
  removeHistoryConfirmLabel: 'Remove',
  noRuns: 'No runs yet.',
  // Glyph-only values: the loading mark, the NULL cell and the truncation mark.
  pending: '…',
  nullCell: '∅',
  ellipsis: '…',
};
