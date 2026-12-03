// shared.js — the pure parts of the Reports builtin: the template lookup,
// the scope filter, the save gate and the saved file's name. No state, no services: the
// component tests call these directly.

// findTemplate: the selected template row, or null.
export function findTemplate(templates, id) {
  return (templates || []).find((t) => t.id === id) || null;
}

// profileReportTemplates: the templates a Player Profile can render (one player,
// no match). Only the career scope qualifies: a player-scope template reads one
// match's data, which a Profile does not have.
export function profileReportTemplates(templates) {
  return (templates || []).filter((t) => t.scope === 'profile');
}

// reportFilename: the save dialog's default name — the template's title
// slugged and the target it addresses. Every report is Markdown.
export function reportFilename(tpl, { matchId, steamId }) {
  const base =
    String((tpl && (tpl.title || tpl.id)) || 'report')
      .toLowerCase()
      .replace(/[^a-z0-9]+/g, '-')
      .replace(/^-+|-+$/g, '') || 'report';
  const target = tpl.scope === 'profile' ? steamId : `match-${matchId}`;
  return `${base}-${target}.md`;
}

// targetReady: the save button's gate — the template's target is filled in:
// a player for the profile scope, a match for the match scope.
export function targetReady(tpl, { matchId, steamId }) {
  if (!tpl) return false;
  if (tpl.scope === 'profile') return !!steamId;
  return !!matchId;
}
