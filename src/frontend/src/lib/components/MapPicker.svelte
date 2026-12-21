<script>
  import { stepActive, onListKey, scrollActive, popOpensAbove } from '../listnav.js';
  // Map selector for the component builder's Map target: the PlayerPicker
  // shape (a trigger showing the current choice, a popover behind a filter
  // box), so the list opens UPWARD when there is no room below, like the
  // player list. Each row carries the map's icon and its match count in the
  // library (the Maps pillar's ListMaps rows).
  //
  // Keyboard follows PlayerPicker: the filter input owns focus, ↑↓ move the
  // highlight, Enter selects, Esc closes (returning focus to the trigger);
  // clicking outside closes. aria-activedescendant points at the highlight.
  import { mapIconURL } from '../replay/icons.js';
  import { liveIconManifest } from '../iconmanifest.svelte.js';
  import * as S from '../strings/index.js'; // chrome copy (strings-audit Check B)
  import Popover from './Popover.svelte';

  // maps: MapService.ListMaps rows ({map, matchCount, ...}), from services.loadMapNames.
  // value: the chosen map name ('' for none). onselect receives the map name.
  let { maps = [], value = '', id = '', onselect = () => {} } = $props();

  const iconHolder = liveIconManifest();
  const iconManifest = $derived(iconHolder.value);

  let open = $state(false);
  let query = $state('');
  let active = $state(0);
  let root = $state(null);
  let listEl = $state(null);
  let inputEl = $state(null);
  let triggerEl = $state(null);
  // Opens above the trigger when the room below is short and the room above is more.
  let above = $state(false);

  const cur = $derived(maps.find((m) => m.map === value) || null);

  const filtered = $derived.by(() => {
    const q = query.trim().toLowerCase();
    if (!q) return maps;
    return maps.filter((m) => (m.map || '').toLowerCase().includes(q));
  });

  // Highlight index clamped to the filtered list (it shrinks while typing).
  const activeIdx = $derived(filtered.length ? Math.min(active, filtered.length - 1) : -1);
  const activeId = $derived(activeIdx >= 0 && filtered[activeIdx] ? `${id || 'mp'}-opt-${activeIdx}` : '');

  function countLabel(n) {
    return n === 1 ? S.maps.matchesOne : S.fill(S.maps.matchesMany, { n });
  }

  function openPop() {
    above = popOpensAbove(triggerEl);
    open = true;
    query = '';
    const at = filtered.findIndex((m) => m.map === value);
    active = at >= 0 ? at : 0;
    requestAnimationFrame(() => inputEl && inputEl.focus());
  }

  function close(refocus = false) {
    if (!open) return;
    open = false;
    query = '';
    if (refocus && triggerEl) triggerEl.focus();
  }

  function togglePop() {
    if (open) close(true);
    else openPop();
  }

  function pick(i) {
    const m = filtered[i];
    if (!m) return;
    close(true);
    onselect(m.map);
  }

  function move(d) {
    active = stepActive(filtered.length, activeIdx, d);
  }

  function onInputKey(e) {
    onListKey(e, { move, pick: () => pick(activeIdx) });
  }

  // Popover owns the outside-pointerdown and Escape dismissals.
  function closeOnEscape() {
    close(true);
  }
  function closeOnOutside() {
    close(false);
  }

  // Keep the highlighted row in view (DOM-only, no state loop).
  $effect(() => {
    activeIdx;
    open;
    filtered.length;
    if (!open) return;
    scrollActive(listEl, '.mp-opt.active');
  });
</script>

<div class="mp" bind:this={root}>
  <button
    type="button"
    class="mp-trigger multi-trigger"
    {id}
    bind:this={triggerEl}
    aria-haspopup="listbox"
    aria-expanded={open}
    aria-controls={open ? `${id || 'mp'}-list` : null}
    aria-label={S.componentbuilder.mapLabel}
    onclick={togglePop}
  >
    {#if cur}
      {@const logo = mapIconURL(cur.map, iconManifest)}
      {#if logo}<img src={logo} alt="" class="mp-icon" />{/if}
      <span class="mp-trigger-name">{cur.map}</span>
    {:else}
      <span class="muted">{S.componentbuilder.mapSelectPlaceholder}</span>
    {/if}
    <span class="mp-caret" aria-hidden="true"><span class="codicon {open ? 'codicon-chevron-up' : 'codicon-chevron-down'}"></span></span>
  </button>

  <Popover {open} anchor={root} onClose={closeOnEscape} onOutside={closeOnOutside}>
    <div class="mp-pop" class:up={above}>
      <input
        class="input mp-search"
        type="search"
        placeholder={S.componentbuilder.mapFilterPlaceholder}
        aria-label={S.componentbuilder.mapFilterLabel}
        role="combobox"
        aria-expanded="true"
        aria-controls={filtered.length > 0 ? `${id || 'mp'}-list` : null}
        aria-activedescendant={activeId || null}
        aria-autocomplete="list"
        bind:this={inputEl}
        bind:value={query}
        onkeydown={onInputKey}
      />
      {#if filtered.length > 0}
        <div class="mp-list" id={`${id || 'mp'}-list`} role="listbox" aria-label={S.componentbuilder.mapListLabel} bind:this={listEl}>
          {#each filtered as m, i (m.map)}
            {@const logo = mapIconURL(m.map, iconManifest)}
            <button
              type="button"
              class="mp-opt"
              class:active={i === activeIdx}
              class:current={m.map === value}
              id={`${id || 'mp'}-list-opt-${i}`}
              role="option"
              aria-selected={m.map === value}
              onmouseenter={() => (active = i)}
              onclick={() => pick(i)}
            >
              {#if logo}<img src={logo} alt="" class="mp-icon" />{:else}<span class="mp-icon-gap" aria-hidden="true"></span>{/if}
              <span class="mp-name">{m.map}</span>
              <span class="spacer"></span>
              <span class="muted num mp-count">{countLabel(m.matchCount || 0)}</span>
            </button>
          {/each}
        </div>
      {:else}
        <p class="mp-empty muted" role="status">
          {query.trim()
            ? S.fill(S.componentbuilder.mapNoMatch, { q: query.trim() })
            : S.componentbuilder.mapEmpty}
        </p>
      {/if}
      <div class="mp-foot muted">
        <span><span class="codicon codicon-arrow-up"></span><span class="codicon codicon-arrow-down"></span>{S.common.pickerMoveHint}</span><span>{S.common.pickerEnterSelect}</span><span>{S.common.pickerEscClose}</span>
        <span class="spacer"></span>
        <span class="num">{filtered.length}/{maps.length}</span>
      </div>
    </div>
  </Popover>
</div>

<style>
  .mp {
    position: relative;
    display: inline-flex;
  }

  .mp-trigger {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    max-width: 320px;
    min-width: 0;
    /* The picker's caret (below) is the only chevron: drop the select's static one. */
    background-image: none;
    padding-right: 8px;
  }

  .mp-trigger:hover {
    border-color: var(--muted);
  }

  .mp-trigger:focus-visible {
    outline: 2px solid var(--focus);
    outline-offset: 1px;
  }

  .mp-trigger-name {
    font-weight: 600;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .mp-caret {
    color: var(--muted);
    font-size: 0.75em;
  }

  .mp-icon {
    width: 18px;
    height: 18px;
    object-fit: cover;
    border-radius: 2px;
    flex: none;
  }

  .mp-icon-gap {
    display: inline-block;
    width: 18px;
    flex: none;
  }

  .mp-pop.up {
    top: auto;
    bottom: calc(100% + 4px);
  }

  .mp-pop {
    position: absolute;
    top: calc(100% + 4px);
    left: 0;
    z-index: 35;
    display: flex;
    flex-direction: column;
    gap: 6px;
    width: max-content;
    min-width: 100%;
    max-width: min(480px, 92vw);
    padding: 6px;
    background: var(--widget-bg);
    border: 1px solid var(--border);
    border-radius: var(--radius);
    box-shadow: 0 8px 24px rgba(0, 0, 0, 0.45);
  }

  .mp-search {
    width: 100%;
  }

  .mp-list {
    display: flex;
    flex-direction: column;
    gap: 2px;
    max-height: 320px;
    overflow-y: auto;
  }

  .mp-opt {
    display: flex;
    align-items: center;
    gap: 8px;
    width: 100%;
    padding: 4px 8px;
    line-height: 1.3;
    text-align: left;
    background: none;
    border: 1px solid transparent;
    border-radius: 3px;
    color: var(--text);
    font: inherit;
    cursor: pointer;
  }

  .mp-opt:hover {
    background: var(--list-hover);
  }

  .mp-opt.active {
    background: var(--list-hover-strong);
  }

  /* Current selection: amber indent guide + tint, as the player list. */
  .mp-opt.current {
    background: var(--accent-tint);
    box-shadow: inset 2px 0 0 var(--accent);
  }

  .mp-opt.current.active {
    background: var(--list-hover-strong);
  }

  .mp-name {
    font-weight: 600;
    white-space: nowrap;
  }

  .mp-count {
    white-space: nowrap;
  }

  .mp-empty {
    padding: 6px 8px;
    font-size: 0.9em;
  }

  .mp-foot {
    display: flex;
    gap: 10px;
    padding-top: 4px;
    font-size: 0.8em;
    border-top: 1px solid var(--divider);
  }
</style>
