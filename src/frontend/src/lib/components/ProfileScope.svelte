<script>
  // ProfileScope: the Profile's scope controls row (DESIGN 5.2) and its chips.
  // The controls hold no state of their own: the scope is the URL's (the
  // surface parses it), and every change goes back through `onchange` with a
  // normalized scope, which the surface writes to the route. Defaults are
  // never written: profileScopeQuery omits them.
  import { onMount } from 'svelte';
  import Chip from './Chip.svelte';
  import { listMapNames, listModeNames } from '../services.js';
  import { PROFILE_SCOPE_DEFAULTS, parseProfileScope, profileScopeQuery, profileScopeChips } from '../profilescope.js';
  import * as S from '../strings/index.js';
  import { fill } from '../strings/index.js';

  let { scope, onchange = () => {} } = $props();

  // The window presets the controls offer. A URL count outside them is still
  // shown, so a shared link never loses its value to the select.
  const WINDOW_PRESETS = ['10', '30', '50', '100'];

  let mapNames = $state([]);
  let modeNames = $state([]);
  onMount(() => {
    listMapNames()
      .then((names) => (mapNames = names || []))
      .catch(() => (mapNames = []));
    listModeNames()
      .then((names) => (modeNames = names || []))
      .catch(() => (modeNames = []));
  });

  // The modes the library holds, with 'all' first. A URL mode not in the data
  // is still shown, so a shared link keeps its value.
  const modeOptions = $derived([...new Set(['all', ...modeNames, scope.mode])]);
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

  const chips = $derived(
    profileScopeChips(scope).map((c) => {
      const text = chipText(c.key, c.value);
      return { key: c.key, text };
    }),
  );

  function chipText(key, value) {
    switch (key) {
      case 'mode':
        return fill(S.profiles.scopeChipMode, { value: value });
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
    <label class="scope-field">
      <span class="scope-name">{S.profiles.scopeLabelMode}</span>
      <select value={scope.mode} onchange={(e) => patch({ mode: e.currentTarget.value })}>
        {#each modeOptions as m (m)}
          <option value={m}>{m === 'all' ? S.profiles.scopeAllModes : m}</option>
        {/each}
      </select>
    </label>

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
  </div>

  {#if chips.length}
    <div class="scope-chips" role="group" aria-label={S.profiles.scopeChipsAria}>
      {#each chips as c (c.key)}
        <Chip>
          {c.text}
          <button
            type="button"
            class="scope-chip-x"
            aria-label={fill(S.profiles.scopeChipRemove, { label: c.text })}
            title={fill(S.profiles.scopeChipRemove, { label: c.text })}
            onclick={() => patch({ [c.key]: PROFILE_SCOPE_DEFAULTS[c.key] })}
          ><span class="codicon codicon-close" aria-hidden="true"></span></button>
        </Chip>
      {/each}
      <button type="button" class="btn small ghost" onclick={clearAll}>{S.profiles.scopeClearAll}</button>
    </div>
  {/if}
</div>

<style>
  .scope {
    display: flex;
    flex-direction: column;
    gap: 8px;
    margin: 8px 0 12px;
  }
  .scope-row,
  .scope-chips {
    display: flex;
    flex-wrap: wrap;
    align-items: flex-end;
    gap: 12px;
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
  .scope-chip-x {
    border: none;
    background: none;
    padding: 0 0 0 4px;
    cursor: pointer;
    color: inherit;
  }
</style>
