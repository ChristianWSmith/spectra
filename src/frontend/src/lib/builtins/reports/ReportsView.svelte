<script>
  import { errText, listedPlayers, seed, remember, S } from 'spectra/helpers';
  import { EmptyNote } from 'spectra/helpers';
  import { ErrorBanner } from 'spectra/helpers';
  import { PlayerPicker } from 'spectra/helpers';
  import { findTemplate, profileReportTemplates, reportFilename, targetReady } from 'spectra/helpers';

  // The Reports builtin: the template grid and the Save button. It owns the
  // report's loads and selection. The match is the context's (read-only,
  // ruling 34); the Match view mounts it with its own id, and the standalone
  // Reports route mounts it with the picked match. The Reports Builder is a
  // separate builder and does not use this.
  //
  // Two scopes only (owner ruling, 2026-12-03): a match template reads the
  // context's match; a profile template reads one player's career and takes
  // the Profile's player (context.steamId), or a player picked on the
  // standalone route. Every saved report is Markdown.
  //
  // The selection (template, player) restores through the view-state registry
  // (viewstate.svelte.js, key 'reports'). The busy and error state stay
  // transient and never restore.

  // profile: the Player Profile's Reports tab. The target is the Profile's player
  // (context.steamId) and the templates are the career scope only.
  let { spectra, context, embedded = false, profile = false } = $props();

  // settled is the promise of a stateful read's settled value: a failed slot rejects with its cause.
  const settled = (slot) => slot.done.then((s) => (s.state === 'failed' ? Promise.reject(s.cause ?? new Error(s.error)) : s.value));

  const repSeed = seed('reports', { tplId: '', steamId: '' });

  // The shared model the panels read and write.
  const m = $state({
    templates: [],
    tplId: repSeed.tplId,
    tplError: '',
    players: [],
    steamId: repSeed.steamId,
    docError: '',
    rendering: false,
  });

  // The match is the context's: the view follows it.
  const matchId = $derived(context.matchId || 0);

  // The Profile's tab keeps its own player and template: it does not write the
  // match Reports' saved selection.
  $effect(() => {
    if (profile) return;
    remember('reports', { tplId: m.tplId, steamId: m.steamId });
  });

  // The templates offered: the match Reports offers them all; the Profile's tab offers the career scope.
  const offered = $derived(profile ? profileReportTemplates(m.templates) : m.templates);
  // On the Profile, the target is the Profile's player.
  $effect(() => {
    if (profile) m.steamId = context.steamId || '';
  });

  // The template list (mount AND tplError's Retry).
  // Embedded in a Match, the list keeps only the match-scope templates: the career
  // (profile) scope reads career metrics only, and the Profile tab offers it.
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
  m.actions = { loadTemplates };

  $effect(() => {
    loadTemplates();
    if (profile) return;
    // The player picker feeds the profile-scope template on the standalone route.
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

  // --- the templates and target block ---
  const tpl = $derived(findTemplate(offered, m.tplId));
  const steamId = $derived(profile ? context.steamId || '' : m.steamId);

  // Save: render the Go template and land the Markdown document through the
  // native save dialog.
  async function render() {
    m.rendering = true;
    m.docError = '';
    try {
      const text = await spectra.renderReport(m.tplId, matchId, tpl && tpl.scope === 'profile' ? steamId : '');
      await spectra.saveText(reportFilename(tpl, { matchId, steamId }), 'text/markdown', text || '');
    } catch (e) {
      m.docError = errText(e);
    } finally {
      m.rendering = false;
    }
  }

  const canSave = $derived(targetReady(tpl, { matchId, steamId }));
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
      {#if tpl.scope === 'profile'}
        <div class="rep-field">
          <label class="field-label" for="rep-player">{S.reports.playerLabel}</label>
          <PlayerPicker
            players={m.players}
            value={m.steamId}
            id="rep-player"
            onerror={(e) => spectra.report(e)}
            onselect={(sid) => (m.steamId = sid)}
          />
        </div>
      {/if}
    </div>
  {/if}
</div>

{#snippet generate()}
  <button class="btn primary" disabled={m.rendering || !canSave} onclick={render}>
    {#if m.rendering}{S.reports.rendering}{:else}<span class="codicon codicon-save" aria-hidden="true"
      ></span>
      {S.reports.generateReport}{/if}
  </button>
{/snippet}

<div>
  {#if tpl}
    <div class="row-between">{@render generate()}</div>
  {/if}
</div>
