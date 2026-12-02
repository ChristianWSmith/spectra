<script>
  import { indexBy, groupBy, compareAsc, latestOnly, whileCurrent, errText, listedPlayers, seed, remember, S, inSequence, composedSequence, rawItems, isRawId, metricPresentation, metricStateWord, metricStateTitle, liveMetricState, liveMetrics } from 'spectra/helpers';
  import { EmptyNote } from 'spectra/helpers';
  import { DASH } from 'spectra/helpers';
  import { PendingDot } from 'spectra/helpers';
  import { ErrorBanner } from 'spectra/helpers';
  import { PlayerPicker } from 'spectra/helpers';
  import { findTemplate, profileReportTemplates, reportFilename, targetReady, compositeText } from 'spectra/helpers';
  import { TokenSelect } from 'spectra/helpers';

  // settled is the promise of a stateful read's settled value: a failed slot rejects with its cause, as the raw read did.
  const settled = (slot) => slot.done.then((s) => (s.state === 'failed' ? Promise.reject(s.cause ?? new Error(s.error)) : s.value));

  // The Reports builtin: the match
  // report's surface, composed from its panels. It owns the report's loads
  // and selection, and mounts two panels that share that model: the template
  // and target panel, and the stats appendix with the save button. The match
  // is the context's (read-only, ruling 34); the Match view mounts it with its
  // own id, and the standalone Reports route mounts it with the picked match.
  // The Reports Builder is a separate builder and does not use this.
  //
  // The selection (template, player, round, appendix stats) restores through
  // the view-state registry (viewstate.svelte.js, key 'reports'). The composed
  // document and busy/error stay transient and never restore.
  // (getScoreboard is read by the template panel's player picker, not here.)

  // profile: the Player Profile's Reports tab. The target is the Profile's player
  // (context.steamId), the templates are the career scope only, and the match-only
  // parts (the match target, the stats appendix) are not shown.
  let { spectra, context, embedded = false, profile = false } = $props();

  const repSeed = seed('reports', {
    tplId: '',
    steamId: '',
    roundNo: 1,
    // The appendix SELECTION, split by KIND: `stats` holds picked metric ids,
    // `rawStats` the recorded-value ids ('raw:<field>').
    stats: [],
    rawStats: [],
  });

  // The shared model the panels read and write. A panel never reads another
  // panel's state; it reads this object (passed as the `m` prop).
  const m = $state({
    templates: [],
    tplId: repSeed.tplId,
    tplError: '',
    players: [],
    steamId: repSeed.steamId,
    rounds: [],
    roundNo: repSeed.roundNo,
    metrics: [],
    metricsError: '',
    metricStates: new Map(),
    stats: repSeed.stats,
    rawStats: repSeed.rawStats,
    docError: '',
    rendering: false,
    // The statline seeds for the player picker (the templates block fills them).
    sbBySteam: {},
    seeds: new Map(),
  });

  // The match is the context's: the view follows it, and a context change
  // re-reads the rounds below.
  const matchId = $derived(context.matchId || 0);

  // The Profile's tab keeps its own player and template: it does not write the
  // match Reports' saved selection.
  $effect(() => {
    if (profile) return;
    remember('reports', {
      tplId: m.tplId,
      steamId: m.steamId,
      roundNo: m.roundNo,
      stats: m.stats,
      rawStats: m.rawStats,
    });
  });

  // The templates offered: the match Reports offers them all; the Profile's tab offers the career scope.
  const offered = $derived(profile ? profileReportTemplates(m.templates) : m.templates);
  // On the Profile, the target is the Profile's player.
  $effect(() => {
    if (profile) m.steamId = context.steamId || '';
  });

  // The template list (mount AND tplError's Retry).
  // Embedded in a Match (CR-100), the list keeps only the templates that can report on a match: the match,
  // round and player scopes read the match's stored data. The career (profile) scope reads career metrics only.
  const forThisView = (all) => (embedded ? all.filter((t) => t.scope !== 'profile') : all);
  // tplsReady: the template read has settled. Until then the grid draws skeleton tiles, and the empty claim waits.
  let tplsReady = $state(false);
  async function loadTemplates() {
    try {
      // Not spectra.track: the frame's busy hold would hide the grid's skeleton tiles on first paint.
      const t = forThisView((await spectra.listReportTemplates()) || []);
      m.templates = t;
      const list = profile ? profileReportTemplates(t) : t;
      if (list.length && !list.some((x) => x.id === m.tplId)) m.tplId = list[0].id;
      m.tplError = '';
    } catch (e) {
      m.tplError = errText(e);
    } finally {
      tplsReady = true;
    }
  }

  // The compute states are read PER UNIT: the match's (match scope) in the match Reports, and the Profile's
  // player (player scope) on the Profile. Every state read names its unit; there is no library-wide read.
  const stateScope = $derived(profile ? 'player' : 'match');
  const stateId = $derived(profile ? context.steamId || '' : matchId);

  // The metrics catalog. metricsReady: the catalog has settled (the appendix's empty claim waits for it).
  let metricsReady = $state(false);
  async function loadMetricsList() {
    m.metricsError = '';
    await Promise.resolve()
      .then(() => settled(spectra.stateful.listMetrics()))
      .then((rows) => {
        m.metrics = rows || [];
      })
      .catch((e) => {
        m.metricsError = errText(e);
      })
      .finally(() => {
        metricsReady = true;
      });
  }

  // The unit's compute states. Only the newest load applies: a unit change (or a metric-done) during a read drops the older one.
  const runStates = latestOnly();
  function loadStates() {
    const scope = stateScope;
    const id = stateId;
    if (!id) {
      m.metricStates = new Map();
      return;
    }
    runStates(
      Promise.resolve()
        .then(() => spectra.getMetricComputeState(scope, id))
        .then((list) => indexBy(list || [], 'metricId')),
      (map) => {
        m.metricStates = map;
      },
      (e) => {
        m.metricsError = errText(e);
      },
    );
  }

  // Mount, metricsError's Retry and every metric-done reload both slots: the catalog and the unit's states.
  function reloadMetrics() {
    loadMetricsList();
    loadStates();
  }
  m.actions = { loadTemplates, loadMetricsList: reloadMetrics };

  // The unit's states load at mount and again when the view's unit changes (the match, or the Profile's player).
  $effect(() => {
    loadStates();
  });

  $effect(() => {
    loadTemplates();
    loadMetricsList();
    if (profile) return;
    settled(spectra.stateful.listPlayers(''))
      .then((rows) => {
        m.players = listedPlayers(rows) || [];
        if (m.players.length && !m.players.some((p) => p.steamId === m.steamId)) {
          m.steamId = m.players[0].steamId;
        }
      })
      .catch((e) => {
        // The picker stays hidden until the list loads; the failure is the frame's to show.
        spectra.report(e);
      });
  });

  // Completion is the refetch point: metric-done replaced the stored rows, so
  // the state map and the picked set reload, and the appendix re-reads.
  const sweep = liveMetrics({ onDone: () => reloadMetrics() });

  // The match's rounds: the round input's ceiling, and the clamp of a round
  // that the new match does not have.
  $effect(() =>
    whileCurrent((isCurrent) => {
      const id = matchId;
      if (!id) return;
      settled(spectra.stateful.getRounds(id))
        .then((rs) => {
          if (!isCurrent()) return;
          m.rounds = rs || [];
          const max = (rs || []).reduce((x, r) => Math.max(x, r.number), 0);
          if (m.roundNo > max) m.roundNo = Math.max(1, max);
        })
        .catch((e) => {
          if (!isCurrent()) return;
          m.rounds = [];
          spectra.report(e);
        });
    }),
  );

  // --- the templates and target block ---
  // The Reports template and target panel (builtin, composed by ReportsView):
  // the template grid, the target pickers (a player for a player template, a
  // round for a round template) and the one error slot for the template read
  // and the save. The match is the context's; the Match tab shows it as the
  // target, and the standalone route picks it above this panel.

  const tpl = $derived(findTemplate(offered, m.tplId));
  const maxRound = $derived(m.rounds.reduce((x, r) => Math.max(x, r.number), 0));

  // Player-scoped targets: the scoreboard of the match gives the picker each
  // candidate's side (identity only); every statline half is a stored seed row
  // (the match-scope seeds, fresh rows only), so a missing half is the dash.
  // The dot's tone for a metric's no-data and failed reads: constants, so the markup names no literal.
  const NODATA = 'nodata';
  const FAILED = 'failed';
  const STATLINE_SEEDS = ['match_kills', 'match_deaths', 'match_assists', 'match_adr', 'match_rounds_played'];

  $effect(() =>
    whileCurrent((isCurrent) => {
      const id = matchId;
      const scope = tpl && tpl.scope;
      if (!id || scope !== 'player') {
        m.sbBySteam = {};
        m.seeds = new Map();
        return;
      }
      const catalog = new Map((m.metrics || []).filter((d) => d && d.name).map((d) => [d.name, d]));
      const matchDefs = STATLINE_SEEDS.map((n) => catalog.get(n)).filter(
        (d) => d && (d.scope || 'match') === 'match',
      );
      const out = new Map(matchDefs.map((d) => [d.name, { def: d, bySteam: new Map() }]));
      spectra
        .track(
          Promise.all([
            settled(spectra.stateful.getScoreboard(id, '', false)),
            matchDefs.length
              ? spectra.getMetricValuesForMatch(
                  id,
                  matchDefs.map((d) => d.id),
                )
              : Promise.resolve([]),
          ]),
        )
        .then(([rows, values]) => {
          if (!isCurrent()) return;
          const sb = {};
          for (const r of listedPlayers(rows) || []) sb[r.steamId] = r;
          m.sbBySteam = sb;
          const nameById = new Map(matchDefs.map((d) => [d.id, d.name]));
          for (const v of values || []) {
            const name = nameById.get(v.metricId);
            const entry = name && out.get(name);
            if (entry) entry.bySteam.set(v.subjectKey, { value: v.value, format: entry.def.format });
          }
          m.seeds = out;
        })
        .catch((e) => {
          if (isCurrent()) {
            m.sbBySteam = {};
            m.seeds = new Map();
            spectra.report(e);
          }
        });
    }),
  );

  // --- the stats appendix ---
  // The Reports stats appendix (builtin, composed by ReportsView): the one
  // token field of picked stats (metrics and the recorded score), a readout
  // line for each pick, and the save button. A picked metric reads its STORED
  // rows for the match (a saved document is a snapshot the user saves again);
  // a picked metric with no fresh row shows its state, never a number.

  // The raw offer: the recorded-value counterparts of the fixed stats (Score
  // is the one; every other recorded stat offers through the metric catalog).
  const rawOffer = rawItems('match');

  // The sequence is the default (no saved order: the retired ordering pref is
  // not read, ruling 33), so the items are the default order.
  const matchMetrics = $derived(inSequence('match', m.metrics));
  const appendixItems = $derived.by(() => {
    const rawByLabel = new Map(rawOffer.map((r) => [r.label, r]));
    const out = [];
    for (const e of composedSequence('match', m.metrics)) {
      if (e.kind === 'fixed') {
        const raw = rawByLabel.get(e.label);
        if (raw) out.push(raw);
      } else {
        out.push(e.def);
      }
    }
    return out;
  });

  const itemText = (x) => (x.kind === 'raw' ? x.label : x.title || x.name);
  const picked = $derived(
    appendixItems.filter((it) => (isRawId(it.id) ? m.rawStats.includes(it.id) : m.stats.includes(it.id))),
  );

  function addStat(x) {
    if (isRawId(x.id)) {
      if (!m.rawStats.includes(x.id)) m.rawStats = [...m.rawStats, x.id];
    } else if (!m.stats.includes(x.id)) {
      m.stats = [...m.stats, x.id];
    }
  }

  function removeStat(id) {
    if (isRawId(id)) m.rawStats = m.rawStats.filter((x) => x !== id);
    else m.stats = m.stats.filter((x) => x !== id);
  }

  // appendix: id -> { loading, rows?, error?, metric | raw, unitHasRows }. One
  // stored read for the whole picked set; a raw pick reads the scoreboard.
  let appendix = $state({});
  // Only the newest appendix load applies; an older one that lands late is dropped.
  const runAppendix = latestOnly();

  $effect(() => {
    const mid = matchId;
    sweep.reload; // metric-done: refetch the stored rows
    const rawSel = rawOffer.filter((r) => m.rawStats.includes(r.id));
    const defs = indexBy(m.metrics, 'id');
    const sel = m.stats.filter((id) => defs.has(id)).sort((a, b) => a - b);
    if (!sel.length && !rawSel.length) {
      appendix = {};
      return;
    }
    const pending = {};
    for (const id of sel) pending[id] = { loading: true, metric: defs.get(id) };
    for (const r of rawSel) pending[r.id] = { loading: true, raw: r };
    appendix = pending;
    const loading = spectra
      .track(
        Promise.all([
          sel.length ? spectra.getMetricValuesForMatch(mid, sel) : Promise.resolve([]),
          settled(spectra.stateful.getPlayerRefs(mid)),
          rawSel.length ? settled(spectra.stateful.getScoreboard(mid, '', false)) : Promise.resolve(null),
        ]),
      )
      .then(([values, refs, board]) => {
        const bySteam = new Map((refs || []).map((r) => [r.steamId, r.name]));
        const byMetric = groupBy(values || [], (v) => v.metricId);
        const next = {};
        for (const id of sel) {
          const def = defs.get(id);
          // Subject-aware labels: a player row keeps its roster name; a match
          // row's address is the match; a team row keys by its team; an
          // identity row's valueKey names the winner (an unresolvable key is the
          // dash, never a raw id).
          const subject = (def && def.subject) || 'player';
          const labelFor = (v) => {
            if (v.valueKey) return bySteam.get(v.valueKey) || DASH;
            if (subject === 'match') return S.fill(S.reports.matchNumber, { id: mid });
            if (subject === 'team') return v.subjectKey;
            return bySteam.get(v.subjectKey) || v.subjectKey;
          };
          const valRows = (byMetric.get(id) || []).map((v) => ({
            id: v.subjectKey,
            label: labelFor(v),
            value: v.value,
          }));
          next[id] = { loading: false, rows: valRows, metric: def, unitHasRows: valRows.length > 0 };
        }
        // Raw rows: one per roster player (bots never listed), read off the field.
        for (const r of rawSel) {
          const rawRows = (listedPlayers(board || []) || []).map((p) => ({
            id: p.steamId,
            label: bySteam.get(p.steamId) || p.name || p.steamId,
            value: Number.isFinite(p[r.field]) ? p[r.field] : null,
          }));
          next[r.id] = { loading: false, rows: rawRows, raw: r, unitHasRows: rawRows.length > 0 };
        }
        return next;
      });
    runAppendix(
      loading,
      (next) => (appendix = next),
      (e) => {
        spectra.report(e);
        const next = {};
        for (const id of sel) next[id] = { loading: false, error: errText(e), metric: defs.get(id) };
        for (const r of rawSel) next[r.id] = { loading: false, error: errText(e), raw: r };
        appendix = next;
      },
    );
  });

  // The state machine for one entry: the live progress feed wins, then value,
  // dash or chip. RAW entries answer their own kind first.
  function appendixPres(id) {
    const a = appendix[id];
    if (!a || a.loading || a.error) return null;
    if (a.raw) return { kind: 'raw', rows: a.rows || [] };
    const key = Number(id);
    const st = liveMetricState(sweep.progress, m.metricStates, key);
    const row = a.rows && a.rows.length ? a.rows[0] : null;
    // word: the five-state word, which the export line names (a behind or
    // processing entry is text there, never a chip).
    return { ...metricPresentation(st, row, a.unitHasRows), word: metricStateWord(st, row, a.unitHasRows) };
  }

  function appendixChip(id) {
    const pres = appendixPres(id);
    if (!pres) return null;
    if (pres.kind === 'raw') return { kind: 'recorded' };
    if (pres.kind === 'value') return { kind: 'rows', n: appendix[id].rows.length };
    // A metric being calculated (no row yet) is the blue pending dot.
    if (pres.kind === 'pending') return { kind: 'pending' };
    // Only a failed entry draws a chip; no data is the plain dash.
    if (pres.kind === 'nodata') return { kind: 'dash' };
    const st = m.metricStates.get(id);
    return { kind: 'state', state: pres.state, title: metricStateTitle(pres.state, st && st.error) };
  }

  // The appendix entries the export walks, in the composed sequence's order.
  function appendixEntries() {
    const rank = new Map(appendixItems.map((it, i) => [String(it.id), i]));
    return Object.entries(appendix)
      .filter(([, a]) => !a.loading && !a.error && a.rows && (a.metric || a.raw))
      .sort(([a], [b]) => {
        const ra = rank.get(String(a));
        const rb = rank.get(String(b));
        if (ra === undefined && rb === undefined) return compareAsc(String(a), String(b));
        if (ra === undefined) return 1;
        if (rb === undefined) return -1;
        return ra - rb;
      });
  }

  const entryTitle = (a) => (a.raw ? a.raw.label : a.metric.title || a.metric.name);
  const entryHasTable = (id) => ['value', 'raw'].includes((appendixPres(id) || {}).kind);

  // The per-entry line: fresh rows "per subject · N rows", a recorded value its
  // parallel line, any other state the honest "value not computed" line.
  function appendixLine(id, a) {
    if (a.raw) return S.fill(S.reports.rawRecorded, { n: a.rows.length });
    const pres = appendixPres(id);
    if (pres && pres.kind === 'value') {
      const subject = (a.metric && a.metric.subject) || 'player';
      const unit =
        subject === 'match'
          ? S.reports.unitPerMatch
          : subject === 'team'
            ? S.reports.unitPerTeam
            : S.reports.unitPerPlayer;
      return S.fill(S.reports.rowsMatch, { unit, n: a.rows.length, id: matchId });
    }
    const word = pres && pres.word ? pres.word : 'no-data';
    return S.fill(S.reports.valueNotComputed, { word });
  }

  // The entries as the export and the readouts see them: the title, the
  // line, whether a table follows, and the rows.
  const exportEntries = $derived(
    appendixEntries().map(([id, a]) => ({
      title: entryTitle(a),
      line: appendixLine(id, a),
      hasTable: entryHasTable(id),
      rows: a.rows,
    })),
  );

  // Save (was "generate + preview"): render the Go template, compose the
  // appendix onto it, and land the document through the native save dialog.
  async function render() {
    m.rendering = true;
    m.docError = '';
    try {
      const text = await spectra.renderReport(
        m.tplId,
        matchId,
        tpl && (tpl.scope === 'player' || tpl.scope === 'profile') ? m.steamId : '',
        tpl && tpl.scope === 'round' ? m.roundNo : 0,
      );
      const html = (tpl.format || 'md') === 'html';
      // The stats appendix is a per-match table; a career document carries none.
      const body = tpl.scope === 'profile' ? text || '' : compositeText(text || '', exportEntries, tpl.format);
      await spectra.saveText(
        reportFilename(tpl, { matchId, steamId: m.steamId, roundNo: m.roundNo }),
        html ? 'text/html' : 'text/markdown',
        body,
      );
    } catch (e) {
      m.docError = errText(e);
    } finally {
      m.rendering = false;
    }
  }

  const canSave = $derived(targetReady(tpl, { matchId, steamId: m.steamId, roundNo: m.roundNo }));
</script>

<div>
  <h2>{S.reports.templateAndTarget}</h2>
  {#if m.docError}
    <!-- The one error slot for render + save (cancel stays silent). -->
    <ErrorBanner>{m.docError}</ErrorBanner>
  {/if}
  {#if m.tplError}
    <ErrorBanner onretry={() => m.actions.loadTemplates()} retryLabel={S.reports.retry}>{m.tplError}</ErrorBanner>
  {/if}
  <div class="rep-tpl-grid">
    {#each offered as t (t.id)}
      <button
        class="rep-tpl"
        class:active={m.tplId === t.id}
        aria-pressed={m.tplId === t.id}
        onclick={() => {
          m.tplId = t.id;
          m.docError = '';
        }}
      >
        <span class="rep-tpl-title">{t.title}</span>
        <span class="rep-tpl-meta">
          <span class="chip">{t.scope}</span>
          <span class="chip">{t.format}</span>
          <span class="chip flag" title={S.reports.originTitle}>{t.origin || 'builtin'}</span>
        </span>
      </button>
    {:else}
      {#if !tplsReady}
        <!-- The grid draws now: skeleton tiles hold its shape until the template read lands. -->
        {#each [0, 1, 2] as k (k)}
          <div class="rep-tpl rep-skel" aria-hidden="true"><span class="lib-skel-bar"></span></div>
        {/each}
      {:else if !m.tplError}
        <!-- Gated on tplError: a failed template read is UNKNOWN, never "no templates". -->
        <EmptyNote>{S.reports.noTemplates}</EmptyNote>
      {/if}
    {/each}
  </div>
  {#if tpl && !profile}
    <div class="rep-targets">
      {#if embedded}
        <EmptyNote>{S.reports.targetThisMatch}</EmptyNote>
      {/if}
      {#if tpl.scope === 'player' || tpl.scope === 'profile'}
        <div class="rep-field">
          <label class="field-label" for="rep-player">{S.reports.playerLabel}</label>
          <PlayerPicker
            players={m.players}
            stats={m.sbBySteam}
            seeds={m.seeds}
            onerror={(e) => spectra.report(e)}
            states={m.metricStates}
            value={m.steamId}
            id="rep-player"
            onselect={(sid) => (m.steamId = sid)}
          />
        </div>
      {/if}
      {#if tpl.scope === 'round'}
        <div class="rep-field">
          <label class="field-label" for="rep-round">{S.reports.roundLabel}</label>
          <input
            class="input"
            id="rep-round"
            type="number"
            min="1"
            max={Math.max(1, maxRound)}
            bind:value={m.roundNo}
          />
          <span class="muted rep-hint">1..{Math.max(1, maxRound)}</span>
        </div>
      {/if}
    </div>
  {/if}
</div>
{#if m.metricsError}
  <ErrorBanner onretry={() => m.actions.loadMetricsList()} retryLabel={S.reports.retry}>{m.metricsError}</ErrorBanner>
{/if}

{#snippet generate()}
  <button class="btn primary" disabled={m.rendering || !canSave} onclick={render}>
    {#if m.rendering}{S.reports.rendering}{:else}<span class="codicon codicon-save" aria-hidden="true"
      ></span>
      {S.reports.generateReport}{/if}
  </button>
{/snippet}

<div>
  {#if tpl && profile}
    <div>{@render generate()}</div>
  {:else if tpl}
    <h2>{S.reports.statsAppendix}</h2>
    <p class="muted">{S.reports.appendixHint}</p>
    {#if metricsReady && matchMetrics.length === 0 && !m.metricsError}
      <!-- A NOTE, not a gate: the recorded values are always on offer. -->
      <EmptyNote>{m.metrics.length ? S.reports.noMatchScopedStats : S.reports.noCustomStats}</EmptyNote>
    {/if}
    <div class="row-between">
      <TokenSelect
        id="rep-stats"
        items={appendixItems}
        text={itemText}
        tokens={picked.map((x) => ({ id: x.id, label: itemText(x) }))}
        placeholder={S.reports.metricHint}
        ariaLabel={S.reports.metricAria}
        removeAria={S.reports.removeStatAria}
        align="start"
        onselect={addStat}
        onremove={removeStat}
      />
      {@render generate()}
    </div>
    {#each picked as x (x.id)}
      <div class="rep-metric">
        <strong>{itemText(x)}</strong>
        {#if x.kind !== 'raw'}
          <span class="muted mono rep-metric-expr">{x.expr}</span>
        {/if}
        {#if appendix[x.id] && appendix[x.id].loading}
          <span class="muted">…</span>
        {:else if appendix[x.id] && appendix[x.id].error}
          <span class="error-text" title={appendix[x.id].error}>{S.reports.failedLabel}</span>
        {:else if x.kind === 'raw'}
          <span class="chip">{S.reports.recordedValue}</span>
        {:else}
          {@const chip = appendixChip(x.id)}
          {#if chip && chip.kind === 'rows'}
            <span class="chip">{chip.n}{S.reports.rowsSuffix}</span>
          {:else if chip && chip.kind === 'dash'}
            <PendingDot tone={NODATA} />
          {:else if chip && chip.kind === 'pending'}
            <PendingDot />
          {:else if chip}
            <span title={chip.title}><PendingDot tone={FAILED} /></span>
          {/if}
        {/if}
      </div>
    {/each}
  {/if}
</div>

<style>
  .rep-metric {
    display: flex;
    align-items: center;
    gap: 8px;
    flex-wrap: wrap;
    margin-top: 6px;
  }
</style>
