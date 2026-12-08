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
  // Server defaults echoed in the header (store.DefaultRowLimit / DefaultTimeoutMS).
  headNote: 'rows cap 5,000 · timeout 5 s · read-only',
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
  dismiss: 'Dismiss',
  resultsTitle: 'Results',
  msChip: '{ms} ms',
  rowsChip: '{count} rows',
  truncatedTitle: 'Hit the row limit — narrow the query for more.',
  truncatedChip: 'showing first {count} (truncated)',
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
  showingSaved: 'Showing {count} saved queries',
  loading: 'Loading…',
  loadMore: 'Load more',
  deleteSavedTitle: 'Delete saved query',
  deleteSavedAria: 'Delete {name}',
  historyHeading: 'History (last 50)',
  clear: 'Clear',
  okTitle: 'ok',
  errorTitle: 'error',
  historyMeta: '{ms} ms · {rows} rows',
  removeHistoryTitle: 'Remove this line from history',
  removeHistoryAria: 'Remove history line: {sql}',
  noRuns: 'No runs yet.',
  // Glyph-only values: the loading mark, the NULL cell and the truncation mark.
  pending: '…',
  nullCell: '∅',
  ellipsis: '…',
};
