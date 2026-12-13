<script>
  import { settledValue } from 'spectra/helpers';
  import { errText, listedPlayers, seed, remember, S } from 'spectra/helpers';
  import { EmptyNote } from 'spectra/helpers';
  import { ErrorBanner } from 'spectra/helpers';
  import { PlayerPicker } from 'spectra/helpers';
  import { findTemplate, profileReportTemplates, mapReportTemplates, scopeReportTemplates, reportFilename, targetReady } from 'spectra/helpers';

  // The Reports builtin: the template grid and the Save button. It owns the
  // report's loads and selection. The match is the context's (read-only,
  // ruling 34); the Match view mounts it with its own id, and the standalone
  // Reports route mounts it with the picked match. The Reports Builder is a
  // separate builder and does not use this.
  //
  // Three scopes (owner ruling, 2026-12-03, extended to maps): a match
  // template reads the context's match; a profile template reads one
  // player's career and takes the Profile's player (context.steamId), or a
  // player picked on the standalone route; a map template reads the map
  // page's map (context.mapName). Every saved report is Markdown.
  //
  // The selection (template, player) restores through the view-state registry
  // (viewstate.svelte.js): the Match and standalone surfaces share the key
  // 'reports', the Map tab its own 'reports:map' — a surface's pick is that
  // surface's working state and never clobbers another's. The busy and error
  // state stay transient and never restore.

  // profile: the Player Profile's Reports tab. The report covers the Profile's player
  // (context.steamId) and the templates are the career scope only.
  // map: the Map view's Reports tab. The target is the page's map
  // (context.mapName) and the templates are the map scope only.
  let { spectra, context, embedded = false, profile = false, map = false } = $props();


  // svelte-ignore state_referenced_locally (intentional seed — the surface is
  // fixed at mount: the Map tab's pick restores under its own key and is
  // written back by the effect below, never re-keyed while mounted)
  const repSeed = seed(map ? 'reports:map' : 'reports', { tplId: '', steamId: '' });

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

  // The Profile's and the Map tab keep their own player and template: neither
  // writes the match Reports' saved selection.
  $effect(() => {
    if (profile || map) return;
    remember('reports', { tplId: m.tplId, steamId: m.steamId });
  });
  $effect(() => {
    if (!map) return;
    remember('reports:map', { tplId: m.tplId, steamId: m.steamId });
  });

  // forThisView — THE scope filter: each surface offers the scope it
  // renders, so a match template never reaches the Map tab nor a map
  // template the Match tab. The standalone route offers every scope it has
  // a subject for (a match and a player).
  const forThisView = (all) => {
    if (profile) return profileReportTemplates(all);
    if (map) return mapReportTemplates(all);
    if (embedded) return scopeReportTemplates(all, 'match');
    return (all || []).filter((t) => t.scope !== 'map');
  };
  const offered = $derived(forThisView(m.templates));
  // On the Profile, the report covers the Profile's player; on the Map tab, the page's map.
  $effect(() => {
    if (profile) m.steamId = context.steamId || '';
  });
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
    if (profile || map) return;
    // The player picker feeds the profile-scope template on the standalone route.
    settledValue(spectra.stateful.listPlayers(''))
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

  // --- the template and subject block ---
  const tpl = $derived(findTemplate(offered, m.tplId));
  const steamId = $derived(profile ? context.steamId || '' : m.steamId);
  // The Map tab's target: the page's map (context.mapName), the same
  // context the map panels read.
  const mapName = $derived(map ? context.mapName || '' : '');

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
  {#if tpl && !profile && !map}
    <div class="rep-targets">
      {#if embedded}
        <EmptyNote>{S.reports.coversThisMatch}</EmptyNote>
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
  {#if tpl}
    <div class="heat-foot">
      <div class="heat-float">
        <div class="heat-float-row">{@render generate()}</div>
      </div>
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

