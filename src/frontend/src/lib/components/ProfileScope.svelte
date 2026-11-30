<script>
  // ProfileScope: the Profile's scope controls row (DESIGN 5.2), the applied filters as plain
  // labels, and Clear all at the row's right end. The optional metric dropdown (`metrics`,
  // `metric`, `onmetric`) sits first in the row when the host passes its options (the Trend).
  // The controls hold no state of their own: the scope is the URL's (the
  // surface parses it), and every change goes back through `onchange` with a
  // normalized scope, which the surface writes to the route. Defaults are
  // never written: profileScopeQuery omits them.
  import { onMount } from 'svelte';
  import Chip from './Chip.svelte';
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

  const mapOptions = $derived([...new Set([...mapNames, ...(scope.map === 'all' ? [] : [scope.map])])]);
  const windowOptions = $derived(
    [...new Set([...WINDOW_PRESETS, scope.window])].filter((w) => w !== 'all').sort((a, b) => Number(a) - Number(b)),
  );

  const SIDE_LABEL = { all: S.profiles.scopeSideBoth, t: S.profiles.scopeSideT, ct: S.profiles.scopeSideCT };
  const SIDES = ['all', 't', 'ct'];
  const BASELINE_LABEL = {
    all_other: S.profiles.scopeBaseOwn,
    same_map: S.profiles.scopeBaseSameMap,
    previous: S.profiles.scopeBasePrevious,
    none: S.profiles.scopeBaseNone,
  };
  const BASELINES = ['all_other', 'same_map', 'previous', 'none'];

  // patch applies a change and hands the surface the normalized scope:
  // parsing the query form drops a baseline the window or map cannot carry
  // ("previous" with all matches, "same_map" with all maps).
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
      case 'baseline':
        return fill(S.profiles.scopeChipBaseline, { value: BASELINE_LABEL[value] });
      default:
        return '';
    }
  }
</script>

<div class="scope">
  <div class="scope-row" role="group" aria-label={S.profiles.scopeControlsAria}>
    {#if metrics}
      <label class="scope-field">
        <span class="scope-name">{S.profiles.trendMetricAria}</span>
        <select value={metric} onchange={(e) => onmetric(e.currentTarget.value)}>
          {#each metrics as m (m.name)}
            <option value={m.name}>{m.label}</option>
          {/each}
        </select>
      </label>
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

    <div class="scope-field">
      <span class="scope-name">{S.profiles.scopeLabelSide}</span>
      <div class="scope-seg">
        {#each SIDES as s (s)}
          <button
            type="button"
            class="btn small"
            aria-pressed={scope.side === s}
            onclick={() => patch({ side: s })}
          >{SIDE_LABEL[s]}</button>
        {/each}
      </div>
    </div>

    <label class="scope-field">
      <span class="scope-name">{S.profiles.scopeLabelBaseline}</span>
      <select value={scope.baseline} onchange={(e) => patch({ baseline: e.currentTarget.value })}>
        {#each BASELINES as b (b)}
          <option
            value={b}
            disabled={(b === 'previous' && scope.window === 'all') || (b === 'same_map' && scope.map === 'all')}
          >{BASELINE_LABEL[b]}</option>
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
    margin-left: auto;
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
  .scope-seg {
    display: flex;
    gap: 4px;
  }
  .scope-seg button[aria-pressed='true'] {
    font-weight: 600;
    text-decoration: underline;
  }
</style>
