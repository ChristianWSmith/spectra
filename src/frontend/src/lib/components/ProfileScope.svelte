<script>
  // ProfileScope: the Profile's scope controls row (DESIGN 5.2), the applied filters as plain
  // labels, and Clear all right after them. The optional metric picker (`metrics`,
  // `metric`, `onmetric`) sits first in the row when the host passes its options (the Trend).
  // The picker is the shared SuggestInput (the same searchable box as the player search):
  // free text only filters, and only a pick from its list calls `onmetric` with a real metric name.
  // The controls hold no state of their own: the scope is the URL's (the
  // surface parses it), and every change goes back through `onchange` with a
  // normalized scope, which the surface writes to the route. Defaults are
  // never written: profileScopeQuery omits them.
  import { onMount } from 'svelte';
  import Chip from './Chip.svelte';
  import SuggestInput from './SuggestInput.svelte';
  import { listMapNames } from '../services.js';
  import { PROFILE_SCOPE_DEFAULTS, parseProfileScope, profileScopeQuery, profileScopeChips } from '../profilescope.js';
  import * as S from '../strings/index.js';
  import { fill } from '../strings/index.js';

  // metrics: [{ name, label }] for the metric dropdown; metric: the picked name.
  let { scope, onchange = () => {}, metrics = null, metric = '', onmetric = () => {} } = $props();

  // The window presets the controls offer. A URL count outside them is still
  // shown, so a shared link never loses its value to the select.
  const WINDOW_PRESETS = ['10', '30', '50', '100'];

  let mapNames = $state([]);
  onMount(() => {
    listMapNames()
      .then((names) => (mapNames = names || []))
      .catch(() => (mapNames = []));
  });

  // The metric picker's own text (a filter over the list, never the metric itself).
  let metricQuery = $state('');
  // The shown metric's label, printed under the picker so the current pick stays visible.
  const metricLabel = $derived(metrics?.find((m) => m.name === metric)?.label ?? '');

  const mapOptions = $derived([...new Set([...mapNames, ...(scope.map === 'all' ? [] : [scope.map])])]);
  const windowOptions = $derived(
    [...new Set([...WINDOW_PRESETS, scope.window])].filter((w) => w !== 'all').sort((a, b) => Number(a) - Number(b)),
  );

  const SIDE_LABEL = { all: S.profiles.scopeSideBoth, t: S.profiles.scopeSideT, ct: S.profiles.scopeSideCT };
  const SIDES = ['all', 't', 'ct'];

  // patch applies a change and hands the surface the normalized scope.
  function patch(change) {
    onchange(parseProfileScope(profileScopeQuery({ ...scope, ...change })));
  }

  function clearAll() {
    onchange({ ...PROFILE_SCOPE_DEFAULTS });
  }

  const applied = $derived(
    profileScopeChips(scope).map((c) => ({ key: c.key, text: chipText(c.key, c.value) })),
  );

  function chipText(key, value) {
    switch (key) {
      case 'window':
        return value === 'all' ? S.profiles.scopeWindowAll : fill(S.profiles.scopeWindowLast, { n: value });
      case 'map':
        return fill(S.profiles.scopeChipMap, { value: value });
      case 'side':
        return fill(S.profiles.scopeChipSide, { value: SIDE_LABEL[value] });
      default:
        return '';
    }
  }
</script>

<div class="scope">
  <div class="scope-row" role="group" aria-label={S.profiles.scopeControlsAria}>
    {#if metrics}
      <div class="scope-field">
        <span class="scope-name">{S.profiles.trendMetricAria}</span>
        <SuggestInput
          id="profile-trend-metric"
          ariaLabel={S.profiles.trendMetricAria}
          placeholder={S.profiles.trendMetricHint}
          items={metrics}
          text={(m) => m.label}
          align="start"
          bind:value={metricQuery}
          onselect={(m) => {
            metricQuery = '';
            onmetric(m.name);
          }}
        />
        <span class="scope-current">{metricLabel}</span>
      </div>
    {/if}
    <label class="scope-field">
      <span class="scope-name">{S.profiles.scopeLabelWindow}</span>
      <select value={scope.window} onchange={(e) => patch({ window: e.currentTarget.value })}>
        {#each windowOptions as w (w)}
          <option value={w}>{fill(S.profiles.scopeWindowLast, { n: w })}</option>
        {/each}
        <option value="all">{S.profiles.scopeWindowAll}</option>
      </select>
    </label>

    <label class="scope-field">
      <span class="scope-name">{S.profiles.scopeLabelMap}</span>
      <select value={scope.map} onchange={(e) => patch({ map: e.currentTarget.value })}>
        <option value="all">{S.profiles.scopeAllMaps}</option>
        {#each mapOptions as m (m)}
          <option value={m}>{m}</option>
        {/each}
      </select>
    </label>

    <label class="scope-field">
      <span class="scope-name">{S.profiles.scopeLabelSide}</span>
      <select value={scope.side} onchange={(e) => patch({ side: e.currentTarget.value })}>
        {#each SIDES as s (s)}
          <option value={s}>{SIDE_LABEL[s]}</option>
        {/each}
      </select>
    </label>

    {#if applied.length}
      <div class="scope-applied">
        {#each applied as c, i (c.key)}{#if i > 0}<span class="scope-sep" aria-hidden="true">·</span>{/if}<span>{c.text}</span>{/each}
      </div>
      <button type="button" class="btn small ghost scope-clear" onclick={clearAll}>{S.profiles.scopeClearAll}</button>
    {/if}
  </div>
</div>

<style>
  .scope {
    display: flex;
    flex-direction: column;
    gap: 8px;
    margin: 8px 0 12px;
  }
  .scope-row {
    display: flex;
    flex-wrap: wrap;
    align-items: flex-end;
    gap: 12px;
  }
  .scope-applied {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
    align-items: center;
    font-size: 12px;
    color: var(--muted);
    align-self: center;
  }
  .scope-clear {
    align-self: flex-end;
  }
  .scope-field {
    display: flex;
    flex-direction: column;
    gap: 2px;
    font-size: 12px;
  }
  .scope-name {
    text-transform: uppercase;
    opacity: 0.7;
  }
  .scope-current {
    color: var(--muted);
  }
</style>
