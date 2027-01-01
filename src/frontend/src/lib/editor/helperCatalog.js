import { BUILTIN_HELPERS, HELPERS_SPECIFIER } from '../componentruntime/compile.js';
// The helpers a user component can use, by name: the `spectra` prop, the
// pieces under `spectra.ui`, and the fields of the `context` prop. This is the
// one list the component builder's completions read. componentHelperCatalog.test.js
// checks it against the prop the frame builds (components/ComponentFrame.svelte
// and componentruntime/readapi.js), so a helper added to the prop without an
// entry here fails the suite.

// call(name, args, doc): a function helper, inserted with its parameters as tab stops.
function call(name, args, doc) {
  return { name, kind: 'function', detail: `spectra.${name}(${args})`, doc, insert: `${name}(${args ? '$1' : ''})`, snippet: true };
}

function value(name, detail, doc) {
  return { name, kind: 'property', detail: `spectra.${name}: ${detail}`, doc, insert: name, snippet: false };
}

export const SPECTRA_HELPERS = [
  call('metric', 'name, binds?', 'The stored value of one saved metric: { name, doc, state, value, valueKey, error, rows }. state is fresh, no-data, processing, failed or behind. A failed read also rejects.'),
  call('metricsByMatch', 'steamId, names, matchIds', "One player's values for several metrics across many matches, in one read: a Map from match id to a Map from metric name to that metric's read."),
  call('getMatch', 'matchId', 'One match’s record: its map, scores, date and tick rate.'),
  call('getScoreboard', 'matchId, sortKey, desc', 'The scoreboard of a match, one row per player, sorted by sortKey (desc for descending).'),
  call('getRounds', 'matchId', 'The rounds of a match: the number, winner and span of each.'),
  call('getClutches', 'matchId', 'The clutch situations of a match: one row per 1vN.'),
  call('getKillTags', 'matchId, kind', 'The kill tags of a match, for one kind (an empty kind is every kind): [rows, behind], where behind says the stored tags are out of date.'),
  call('getHeatmap', 'matchId, kind, filter', 'The heatmap raster of a match for one event kind and filter.'),
  call('getHeatmapKD', 'matchId, filter', 'The signed kill and death heatmap raster of a match.'),
  call('getUserHeatmap', 'scope, def, filter', 'The raster of a heatmap kind the component passed in, over a scope: { kind: "match", matchId } | { kind: "career", steamId, window, map, side } | { kind: "map", map }. def is { kind: "heatmap", positive, polar?, negative?, positiveLabel?, negativeLabel? } with raw SQL over facts (the positions shape), run now and never stored.'),
  call('getUserZoneValues', 'scope, def, filter', 'The per-zone values of a zones kind the component passed in, over a scope (as getUserHeatmap): def is { kind: "zones", positive, events? } with raw SQL returning subject_key, dim ("<map>|<zone_key>") and value, run once for the whole scope and never stored. filter is the view\'s filter: the statement reads the binds it uses (:round_from, :round_to, :steam_id, :steam_ids, :side_rounds, :z_min, :z_max).'),
  call('getPlayerRefs', 'matchId', 'The roster of a match: each player’s identity, final side and bot flag.'),
  call('getMetricValuesForMatch', 'matchId, ids', 'The fresh stored rows of the metrics with these ids, for one match. spectra.metric gives one value with its state.'),
  call('getMetricComputeState', 'scope, id', 'The compute state of every metric for one unit: scope is match (id = match id) or player (id = steam id). An unscoped call is refused.'),
  call('getProfile', 'steamId', "One player's profile: the career summary and the match history."),
  call('getProfileClutches', 'steamId', "One player's clutch situations across their matches, in match order."),
  call('getCareerTrend', 'steamId, metric, scope?', "One player's series for one metric across their matches (the scope narrows the matches)."),
  call('getCareerHeatmap', 'steamId, window, map, side, kind, filter', "One player's career heatmap raster for a window, map, side and event kind."),
  call('getMapHeatmap', 'mapName, side, kind, filter', "One map's heatmap raster, pooled over all its matches: the events (or presence) of side (all, t or ct) for one kind."),
  call('getZoneValues', 'matchId, kind, filter', "One match's zone figures for one zone kind and filter: rows of subject, dim and value, the all-players fold included."),
  call('getCareerZoneValues', 'steamId, map, kind, filter', "One player's career zone figures for one map (an empty map pools every map), zone kind and filter."),
  call('getMapZoneValues', 'mapName, kind, filter', "One map's zone figures pooled over all its matches, for one zone kind and filter."),
  call('listMetrics', '', 'The saved metric catalogue: each metric’s name, id, format and scope.'),
  call('listPlayers', 'query', 'The players of the library that match query (an empty query lists all).'),
  call('listMapNames', '', 'The map names in the library.'),
  call('listReportTemplates', '', 'The report templates: the built-in and the user ones.'),
  call('renderReport', 'templateId, matchId, steamId, mapName', 'Render a report template for a match, a player or a map, as its text.'),
  call('query', 'sql, binds?', 'A live, read-only statement over the library, with no freshness. Resolves to { columns, rows }.'),
  call('metricAsReady', 'name, binds?', 'spectra.metric, but not a tracked read: a panel that draws each piece as it arrives holds no frame spinner for it.'),
  call('queryAsReady', 'sql, binds?', 'spectra.query, but not a tracked read: a panel that draws each piece as it arrives holds no frame spinner for it.'),
  call('readMetrics', 'names', 'spectra.metric for each name at once: a Map from name to read. A failed read is its own failed state.'),
  call('readMetricsAsReady', 'names, onRead', 'spectra.readMetrics, but onRead(name, read) runs as each read settles, so a panel fills in cell by cell.'),
  call('queryAsReady', 'sql, binds?', 'spectra.query, but it does not count as a read in flight: the panel draws at once and the rows fill in when they arrive. Resolves to { columns, rows }.'),
  call('metricAsReady', 'name, binds?', 'spectra.metric, but it does not count as a read in flight: the panel draws at once and the value fills in when it arrives.'),
  call('track', 'promise', 'Counts a load the component runs itself as a read in flight.'),
  value('busy', 'boolean', 'True while any read or tracked load is in flight.'),
  call('whileCurrent', 'run', 'For a load started in an effect: run receives isCurrent(), and a late result is dropped once the inputs change.'),
  call('liveMetrics', '{ onDone }', "A panel's metric progress and reload wiring: progress, frac(id), stage(id), chip(def), and reload, which grows each time a metric finishes."),
  call('cancelUserKindRuns', '', 'Cancels the heatmap and zones kinds of your own that are still reading facts. Changes no data; resolves to how many runs were cancelled.'),
  call('freeDemoCopy', 'matchId', "Frees Spectra's own copy of a match's demo (the Free copy action), asking for confirmation first. The one write a component can make; it resolves false if the user cancels."),
  call('saveText', 'filename, mime, text', 'Saves a text file through the native save dialog (CSV, JSON, Markdown, HTML). Resolves to the path it wrote, or to an empty string when the user cancels.'),
  call('saveCanvasPNG', 'canvas, filename', 'Saves a canvas as a PNG through the native save dialog. Resolves to the path it wrote, or to an empty string when the user cancels.'),
  call('navigate', 'route','Opens a view: a hash such as #/match/…, or { path, query }. Does nothing once the component has been torn down.'),
  call('onMetricDone', 'callback', 'Runs callback each time a metric finishes (its stored rows changed). Returns an unsubscribe. The listener is removed when the component is torn down; a call after that keeps no listener.'),
  call('guard', 'fn', "Wraps an event or async handler so its error goes to the component's box instead of being lost."),
  call('activateOnKey', 'fn, { enterOnly }', 'Makes a clickable row work from the keyboard: Enter, and Space unless enterOnly is set.'),
  call('isHuman', 'row', 'True unless the roster row is a bot.'),
  call('listedPlayers', 'rows', 'The roster rows with the bots taken out, in order.'),
  call('metricPresentation', 'state, row, unitHasRows', 'Maps a read onto what a cell shows: a value, or a dot. The dot is grey while a value is being calculated, yellow when there is no data, and red when the calculation failed.'),
  call('fmtMetric', 'value, format, key?, resolveName?', "The text of a stored value in a format: int, float1, float2, percent, currency. A percent is a 0 to 1 fraction, shown as 0 to 100%. identity names a player: key is their steam id, and resolveName(key) gives the name (the dash when unresolved). Any other format name shows an integer, or two decimals."),
  value('dash', 'string', 'The one dash a missing value shows.'),
  call('openMatch', 'matchId', 'Opens a match\'s view.'),
  call('openPlayer', 'steamId', "Opens a player's profile."),
  call('followPlayer', 'steamId, back?', "Opens the replay of the component's match, following this player. back is the route the replay returns to; the match when omitted."),
  call('loadForMatch', 'getMatchId, load, apply, failed?', "The effect body of a load for the component's match: $effect(spectra.loadForMatch(() => context.matchId, load, apply)). apply takes the loaded value while the load is still current. A failure goes to the frame banner, unless failed takes it."),
  call('openRow', 'open, options?', "Spread onto a clickable row: <tr {...spectra.openRow(open)}>. A click, or Enter (and Space unless enterOnly), runs open. ignore is a selector for controls inside the row that must not open it."),
  call('latestOnly', '', "A runner for one kind of load. Create it once, then call it for each load: run(promise, apply, fail?). Only the newest load's result applies, so a slow earlier one cannot overwrite a later one. A failure goes to the frame banner, unless fail takes it."),
  call('loadThen', 'isCurrent, promise, apply, failed?', "A panel load: apply takes the result while isCurrent() still holds, and a failure goes to failed (the frame banner by default)."),
  call('report', 'error',"Shows a failure in the component's frame banner, which the reader can dismiss. Use it for a failed load the component has no banner of its own for."),
  call('state', 'name, initial', "A persistence cell for this component: { get, set }. get() reads the remembered value; set(value) remembers it, and a display or effect reading get() re-runs when set writes. Scoped to this component and the match, player or round it is mounted on, so two components and two contexts never share a value, and no view's own state is reachable. It lasts for the session only — nothing is saved to disk. name is a non-empty string, and set keeps the kind of initial."),
  call('fmtDate', 'd', 'A timestamp as a local date and time, or the dash when the match was never extracted.'),
  call('fmtDuration', 'seconds', 'A span in seconds, as a readable duration (1h02m03s over an hour), or the dash when it is unknown.'),
  value('stateful', 'object', 'The stored-data reads as slots, the same names as the reads above (getMatch, getMatches, getScoreboard, getRounds, getClutches, getKillTags, getHeatmap, getHeatmapKD, getPlayerRefs, getProfile, getProfileClutches, getCareerTrend, getCareerHeatmap, getMapHeatmap, getZoneValues, getCareerZoneValues, getMapZoneValues, listMetrics, listPlayers, listMapNames): spectra.stateful.getMatch(matchId) returns at once a slot { name, state, value, error, done } with state pending until it settles to value, nodata (the value is null or an empty list), or failed (error is the message). done is a promise of the same slot once it settles. An owner-gone read leaves its slot pending. The raw reads are unchanged.'),
  value('ui', 'object','The shared display pieces: spectra.ui.ErrorBanner, EmptyNote, EmptyTableRow, LoadBox, MetricCell, MetricTd, PendingDot, RetryButton, Slot, SortTh, WinnerCell, StatCard and StatusChip.'),
  value('Child', 'component', 'Mounts another named component inside this one: <spectra.Child name="…" props={…} />.'),
];

export const UI_PIECES = [
  { name: 'ErrorBanner', detail: 'spectra.ui.ErrorBanner', doc: 'An error line, with an optional Retry and an optional dismiss. Props: onretry, retryLabel, ondismiss, dismissLabel; children.' },
  { name: 'EmptyNote', detail: 'spectra.ui.EmptyNote', doc: 'A muted note for an empty state. Children.' },
  { name: 'EmptyTableRow', detail: 'spectra.ui.EmptyTableRow', doc: 'The one row a table shows when it has nothing to list: a red dot for a failed metric, or the text. Props: colspan, empty, text.' },
  { name: 'LoadBox', detail: 'spectra.ui.LoadBox', doc: 'The loading shell: holds its height while a load runs and shows a spinner over the content. Props: busy, name, key, tag, class; children.' },
  { name: 'RetryButton', detail: 'spectra.ui.RetryButton', doc: 'The button beside a failed read, to load it again. Props: onretry, label.' },
  { name: 'MetricCell', detail: 'spectra.ui.MetricCell', doc: "A metric's cell. Props: pres (from metricPresentation), format." },
  { name: 'WinnerCell', detail: 'spectra.ui.WinnerCell', doc: "A round's winning team, as a chip (team colour). Props: name, team, winner, title." },
  { name: 'StatCard', detail: 'spectra.ui.StatCard', doc: 'A labelled figure, with an optional sub-line. Props: label, labelTitle, value, sub, title, cls, subCls, badge, onclick (a card that is clicked becomes a button); slots subSlot and valueSlot.' },
  { name: 'PendingDot', detail: 'spectra.ui.PendingDot', doc: 'The marker for a read with no value to show: a 6 px dot. Grey while the read is in flight (the default). Inline in text by default; box fills a box it is given and centres the dot in it. Props: box, tone (pending, nodata for yellow no data, failed or na for red).' },
  { name: 'Slot', detail: 'spectra.ui.Slot', doc: 'One value from one read, the same at every site: a grey pending dot while it is in flight or behind with nothing stored, the value when fresh, a yellow dot for no data, a red dot when it failed, a red dot for not applicable, and nothing once its owner has gone. Props: read (a spectra.metric read, a progressive slot, or undefined until it arrives), format (applied to the value), fallback (text shown for no data instead of the yellow dot), failed (the error text, in place of the read\'s own), box (the dot in its box form).' },
  { name: 'MetricTd', detail: 'spectra.ui.MetricTd', doc: 'A numeric table cell (td) for one stored value. Props: pres (from metricPresentation), format, title, cls (a class for the cell, such as a best-in-column mark).' },
  { name: 'SortTh', detail: 'spectra.ui.SortTh', doc: 'A sortable table header cell. Props: label, cls, title, active, desc, ariaSort (the header\'s aria-sort state), onclick. The view keeps its own sort state.' },
  { name: 'StatusChip', detail: 'spectra.ui.StatusChip', doc: 'A status chip, with optional progress. Props: status, progress, stage, block, stacked, detail, title, stageLeft (the stage named on the left of the bar, in place of the status word).' },
];

// The fields of the `context` prop: the match, player and round the component is mounted on.
export const CONTEXT_FIELDS = [
  { name: 'matchId', detail: 'context.matchId', doc: 'The match the component is mounted on (a number), or null.' },
  { name: 'steamId', detail: 'context.steamId', doc: 'The player the component is mounted on (a SteamID64 string), or null.' },
  { name: 'round', detail: 'context.round', doc: 'The round the component is mounted on, or null.' },
];

// importNameItems offers each name the helper surface lists, for an import's braces.
function importNameItems() {
  const names = Object.values(BUILTIN_HELPERS)[0].names;
  return Object.entries(names)
    .filter(([n]) => n !== '*' && n !== 'default')
    .map(([n, doc]) => ({
      label: n,
      kind: /^[A-Z]/.test(n) && n !== n.toUpperCase() ? 'component' : 'function',
      detail: `from ${HELPERS_SPECIFIER}`,
      doc,
      insert: n,
      snippet: false,
    }));
}

// componentCompletions returns the items for a component source at the cursor.
// linePrefix is the text of the line before the cursor: after `spectra.ui.` the
// ui pieces are offered, after `spectra.` the helpers, after `context.` its fields.
export function componentCompletions(linePrefix) {
  // Inside an import's braces: the names the helper surface lists (the same list the save gate checks).
  if (/\bimport\s*\{[^}]*$/.test(linePrefix)) return importNameItems();
  // After `from '`: the one module a component imports from.
  if (/\bfrom\s*['"][^'"]*$/.test(linePrefix)) {
    return [{ label: HELPERS_SPECIFIER, kind: 'property', detail: 'the helper surface', doc: "Every helper, shared component and built-in helper a component may import. Nothing else can be imported.", insert: HELPERS_SPECIFIER, snippet: false }];
  }
  if (/\bspectra\.ui\.\w*$/.test(linePrefix)) {
    return UI_PIECES.map((p) => ({ label: p.name, kind: 'component', detail: p.detail, doc: p.doc, insert: p.name, snippet: false }));
  }
  if (/\bspectra\.\w*$/.test(linePrefix)) {
    return SPECTRA_HELPERS.map((h) => ({ label: h.name, kind: h.kind, detail: h.detail, doc: h.doc, insert: h.insert, snippet: h.snippet }));
  }
  if (/\bcontext\.\w*$/.test(linePrefix)) {
    return CONTEXT_FIELDS.map((f) => ({ label: f.name, kind: 'property', detail: f.detail, doc: f.doc, insert: f.name, snippet: false }));
  }
  return [
    { label: 'spectra', kind: 'helper', detail: 'the read API and helpers prop', doc: 'The read API and helpers a component receives. Type spectra. for the list.', insert: 'spectra', snippet: false },
    { label: 'context', kind: 'property', detail: 'the mounting surface', doc: 'The match, player and round the component is mounted on.', insert: 'context', snippet: false },
  ];
}
