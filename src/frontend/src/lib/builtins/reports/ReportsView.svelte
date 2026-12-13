<script>
  import { errText, seed, remember, S } from 'spectra/helpers';
  import { EmptyNote } from 'spectra/helpers';
  import { ErrorBanner } from 'spectra/helpers';
  import { findTemplate, profileReportTemplates, mapReportTemplates, scopeReportTemplates, reportFilename, targetReady } from 'spectra/helpers';

  // The Reports builtin: the template grid and the Save button. It owns the
  // report's loads and selection. The reports live on three surfaces only
  // (owner ruling, 2026-12-13): the Match view's Reports tab, the Player
  // Profile's Reports tab and the Map page's Reports tab. Each surface mounts
  // this component with its own `surface` and offers only its scope:
  //   match   — a match template, reads the context's match;
  //   profile — a career template, reads the Profile's player (context.steamId);
  //   map     — a map template, reads the map page's map (context.mapName).
  // The Reports Builder is a separate builder and does not use this.
  //
  // The selection (template) restores through the view-state registry
  // (viewstate.svelte.js): the Match surface keeps the key 'reports', the Map
  // tab its own 'reports:map'. The Profile keeps no saved pick. The busy and
  // error state stay transient and never restore.

  // SURFACE_TEMPLATES — the one place a surface names its scope. A template of
  // any other scope (including an unknown one a plugin declares) never shows.
  const SURFACE_TEMPLATES = {
    match: (all) => scopeReportTemplates(all, 'match'),
    profile: profileReportTemplates,
    map: mapReportTemplates,
  };
  // The mount's surface is required and fixed for the component's life. An
  // unrecognized surface draws nothing rather than guessing a scope.
  let { spectra, context, surface } = $props();
  // svelte-ignore state_referenced_locally (the surface is fixed at mount)
  const known = Object.hasOwn(SURFACE_TEMPLATES, surface);
  if (!known) {
    // svelte-ignore state_referenced_locally (the surface is fixed at mount)
    console.warn(S.fill(S.reports.unknownSurfaceWarning, { surface: String(surface) }));
  }

  // svelte-ignore state_referenced_locally (intentional seed — the surface is
  // fixed at mount: the Map tab's pick restores under its own key and is
  // written back by the effect below, never re-keyed while mounted)
  const repSeed = seed(surface === 'map' ? 'reports:map' : 'reports', { tplId: '' });

  // The shared model the panels read and write.
  const m = $state({
    templates: [],
    tplId: repSeed.tplId,
    tplError: '',
    docError: '',
    rendering: false,
  });

  // The match is the context's: the view follows it.
  const matchId = $derived(context.matchId || 0);

  // The Match and the Map tab each keep their own saved template. The Profile
  // keeps none.
  $effect(() => {
    if (surface === 'match') remember('reports', { tplId: m.tplId });
    else if (surface === 'map') remember('reports:map', { tplId: m.tplId });
  });

  // forThisView — THE scope filter: this surface's templates only.
  const forThisView = (all) => (known ? SURFACE_TEMPLATES[surface](all || []) : []);
  const offered = $derived(forThisView(m.templates));
  // tplsReady: the template read has settled. Until then the grid draws skeleton tiles, and the empty claim waits.
  let tplsReady = $state(false);
  async function loadTemplates() {
    try {
      // Not spectra.track: the frame's busy hold would hide the grid's skeleton tiles on first paint.
      const t = forThisView((await spectra.listReportTemplates()) || []);
      m.templates = t;
      // t is already this surface's scope: the first row is the default pick.
      if (t.length && !t.some((x) => x.id === m.tplId)) m.tplId = t[0].id;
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
  });

  // --- the template and subject block ---
  const tpl = $derived(findTemplate(offered, m.tplId));
  // On the Profile, the report covers the Profile's player; on the Map tab, the page's map.
  const steamId = $derived(surface === 'profile' ? context.steamId || '' : '');
  const mapName = $derived(surface === 'map' ? context.mapName || '' : '');

  // Save: render the Go template and land the Markdown document through the
  // native save dialog.
  async function render() {
    m.rendering = true;
    m.docError = '';
    try {
      const text = await spectra.renderReport(
        m.tplId,
        matchId,
        tpl && tpl.scope === 'profile' ? steamId : '',
        tpl && tpl.scope === 'map' ? mapName : '',
      );
      await spectra.saveText(reportFilename(tpl, { matchId, steamId, mapName }), 'text/markdown', text || '');
    } catch (e) {
      m.docError = errText(e);
    } finally {
      m.rendering = false;
    }
  }

  const canSave = $derived(targetReady(tpl, { matchId, steamId, mapName }));
</script>

<!-- One subtab is one view: no panel header (owner, 2026-12-13). The save cluster floats bottom-right, the
     heatmap card's own arrangement (style-m3a.css .heat-foot / .heat-float). -->
{#if known}
<div class="rep-view">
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
  {#if tpl}
    <div class="heat-foot">
      <div class="heat-float">
        <div class="heat-float-row">{@render generate()}</div>
      </div>
    </div>
  {/if}
</div>

{/if}

{#snippet generate()}
  <button class="btn primary" disabled={m.rendering || !canSave} onclick={render}>
    {#if m.rendering}{S.reports.rendering}{:else}<span class="codicon codicon-save" aria-hidden="true"
      ></span>
      {S.reports.generateReport}{/if}
  </button>
{/snippet}

