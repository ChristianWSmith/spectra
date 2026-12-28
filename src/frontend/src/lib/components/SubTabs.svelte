<script>
  // SubTabs (owner ruling R-SUB, restated by the owner 2026-12-11): the strip for a view's
  // high-level tabs within a top-level view — Match's sections, the profile's panels, the map
  // panel's tabs. It shows the same tab look as the top bar, so it reads as the level below it.
  // A top-level view's OWN primary strip is deliberately NOT this component: it is the plain
  // `tab` element (`div.tabs[role=tablist]` — see PlayerProfile and AnalysisPrimitives).
  // `items` is [{id, label, disabled?}], `selected` the id shown, `onselect(id)` the change. A disabled
  // item is shown but cannot be chosen (the caller says why in its own copy).
  // `label` names the strip for screen readers. Keyboard: the arrow keys move between the tabs
  // (roving tabindex), as the top bar does. The bar holds no state: the caller keeps the selection.
  let { items = [], selected = null, label = '', onselect = () => {} } = $props();

  function onkey(e, i) {
    const last = items.length - 1;
    let next = null;
    if (e.key === 'ArrowRight') next = i >= last ? 0 : i + 1;
    else if (e.key === 'ArrowLeft') next = i <= 0 ? last : i - 1;
    else if (e.key === 'Home') next = 0;
    else if (e.key === 'End') next = last;
    if (next === null || items[next].disabled) return;
    e.preventDefault();
    onselect(items[next].id);
    e.currentTarget.parentElement?.children[next]?.focus();
  }
</script>

{#if items.length > 1}
  <div class="subtabs" role="tablist" aria-label={label}>
    {#each items as it, i (it.id)}
      <button
        type="button"
        role="tab"
        class="tab"
        class:active={selected === it.id}
        aria-selected={selected === it.id}
        tabindex={selected === it.id ? 0 : -1}
        disabled={it.disabled}
        onclick={() => onselect(it.id)}
        onkeydown={(e) => onkey(e, i)}>{it.label}</button
      >
    {/each}
  </div>
{/if}

<style>
  /* The second level: the top bar's tab look (the global .tab), on a plain strip. */
  .subtabs {
    display: flex;
    flex-wrap: wrap;
    gap: 2px;
    border-bottom: 1px solid var(--border);
    padding: 0 4px;
    margin-bottom: 8px;
    /* Centered, as the top tab bar is (CR-001). */
    justify-content: center;
  }
  .subtabs :global(.tab) {
    font-size: 0.92em;
    padding: 5px 12px;
  }
</style>
