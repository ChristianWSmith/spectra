// strings/reports.js — Reports view chrome (template, subject, save)
// Extracted from views/Reports.svelte (Strings Stage 3, Sweep-B); values
// are plain strings with {arg} placeholders — compose at the call site
// with S.fill(...).
// Audit: node --test src/lib/strings-audit.test.js   (from frontend/)

export const reports = {
  title: 'Reports',
  subtitle: 'Templated match, map and profile reports.',
  retry: 'Retry',
  templateHeading: 'Report template',
  // The trailing space died with the trailing play glyph (W17, owner
  // 2026-11-16): the save codicon now LEADS this label, and the space
  // between them lives in the markup at the call site.
  generateReport: 'Save report',
  originTitle: 'Origin',
  noTemplates: 'No report templates available.',
  noMatches: 'No matches in the library yet.',
  coversThisMatch: 'This report covers this match.',
  coversThisMap: 'This report covers this map.',
  matchLabel: 'Match',
  playerLabel: 'Player',
  rendering: "Generating…",
};
