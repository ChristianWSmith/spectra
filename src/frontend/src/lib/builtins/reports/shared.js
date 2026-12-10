// shared.js — the pure parts of the Reports builtin: the template lookup,
// the scope filter, the save gate and the saved file's name. No state, no services: the
// component tests call these directly.

// findTemplate: the selected template row, or null.
export function findTemplate(templates, id) {
  return (templates || []).find((t) => t.id === id) || null;
}

// scopeReportTemplates: the templates one surface offers — the templates
// whose scope that surface renders (a scope reads the target that surface
// has: a match, a player's career, one map).
export function scopeReportTemplates(templates, scope) {
  return (templates || []).filter((t) => t.scope === scope);
}

// profileReportTemplates: the templates a Player Profile can render (one player,
// no match). Only the career scope qualifies: a player-scope template reads one
// match's data, which a Profile does not have.
export function profileReportTemplates(templates) {
  return scopeReportTemplates(templates, 'profile');
}

// mapReportTemplates: the templates a Map view can render (one map, across
// its matches). Only the map scope qualifies: the other scopes read a match
// or a player's career, neither of which the map page has.
export function mapReportTemplates(templates) {
  return scopeReportTemplates(templates, 'map');
}

// reportFilename: the save dialog's default name — the template's title
// slugged and the target it addresses. Every report is Markdown.
export function reportFilename(tpl, { matchId, steamId, mapName }) {
  const base =
    String((tpl && (tpl.title || tpl.id)) || 'report')
      .toLowerCase()
      .replace(/[^a-z0-9]+/g, '-')
      .replace(/^-+|-+$/g, '') || 'report';
  let target = `match-${matchId}`;
  if (tpl && tpl.scope === 'profile') target = steamId;
  else if (tpl && tpl.scope === 'map') target = mapName;
  return `${base}-${target}.md`;
}

// targetReady: the save button's gate — the template's target is filled in:
// a player for the profile scope, a map for the map scope, a match for the
// match scope.
export function targetReady(tpl, { matchId, steamId, mapName }) {
  if (!tpl) return false;
  if (tpl.scope === 'profile') return !!steamId;
  if (tpl.scope === 'map') return !!mapName;
  return !!matchId;
}
