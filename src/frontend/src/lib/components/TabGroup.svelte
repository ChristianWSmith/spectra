<script>
  // TabGroup: the one tab group primitive (AGENTS.md "Tab groups and content groups"). A built-in
  // is a tab group (its items are tabs, each optionally holding a subtab group), a subtab group, or a
  // content group; this component draws the strip, the panes and the warm walk for either level.
  //
  // `items` is [{ id, label, disabled?, subs? }] where `subs` is the item's own subtabs, the same
  // shape. An item with no `subs` (or one sub) is a leaf: its pane is `pane(id, null)`. An item with
  // more than one sub draws a subtab strip in its pane and one pane per sub, `pane(id, subId)`.
  // `level` picks the strip: 'top' is the view's own tab strip (role tablist, the `.tabs` look), 'sub'
  // is the second-level SubTabs look.
  //
  // The pick is the caller's: `selected` and `onselect(id)` for the tab, `subOf(id)` and
  // `onsubselect(id, subId)` for the subtab. Each caller keeps its pick where it is stored today (the
  // URL or a view-registry record); this component holds no pick of its own.
  //
  // Warming, the same at both levels: a pane mounts on its first showing and then stays mounted, hidden
  // with warm-hidden (display: contents while shown). With `premount` (the default), every item and
  // subtab not yet shown is mounted hidden after the shown one, in order, on this group's warm queue
  // (lib/warm.js, createWarmQueue: one staggerWarm walk), each after the adaptive gap. The overview-like
  // first item is included like any other. The walk restarts only when `walkKey` changes (a new match,
  // map or player); a pick never restarts it. The queue is provided by context: a content group inside a
  // pane pushes its row warms into it (enclosingWarmQueue), behind the tabs, and the walkKey change drops
  // whatever is still queued.
  import { untrack } from 'svelte';
  import SubTabs from './SubTabs.svelte';
  import { createWarmQueue, provideWarmQueue } from '../warm.js';
  import { subsOf, shownSubOf, subPaneKey, tabWarmQueue } from '../tabgroup.js';

  let {
    label = '',
    level = 'top',
    items = [],
    selected = null,
    onselect = () => {},
    subOf = () => null,
    onsubselect = () => {},
    premount = true,
    walkKey = null,
    // `replaced`: a placed component stands in for the panes (the strip stays). `placed` draws it.
    replaced = false,
    pane,
    placed,
  } = $props();

  const shownSub = (it) => shownSubOf(it, subOf(it.id));
  const subKey = subPaneKey;

  // Mounted panes, kept once shown: the tabs by id, the subtab panes by `${tab}/${sub}`.
  let seen = $state({});
  let seenSub = $state({});
  const isMounted = (id) => id === selected || !!seen[id];
  const isSubMounted = (it, sub) => sub === shownSub(it) || !!seenSub[subKey(it.id, sub)];

  $effect(() => {
    if (selected !== null && !seen[selected]) seen = { ...seen, [selected]: true };
  });
  $effect(() => {
    for (const it of items) {
      const sub = shownSub(it);
      if (sub !== null && !seenSub[subKey(it.id, sub)]) {
        const k = subKey(it.id, sub);
        untrack(() => {
          seenSub = { ...seenSub, [k]: true };
        });
      }
    }
  });

  // The group's warm queue: one walk drains it, and a content group inside a pane pushes its rows into it.
  const warm = createWarmQueue();
  provideWarmQueue(warm);

  // One premount step: mount the tab or subtab pane it names.
  const mountStep = (step) => {
    if (step.sub === undefined) {
      if (!seen[step.id]) seen = { ...seen, [step.id]: true };
    } else {
      const k = subKey(step.id, step.sub);
      if (!seenSub[k]) seenSub = { ...seenSub, [k]: true };
    }
  };

  // The premount steps, built untracked (tabWarmQueue in lib/tabgroup.js), are queued ahead of any row a
  // content group pushes later. A walkKey change, or the unmount, drops what is still queued.
  const premountQueue = () => tabWarmQueue(items, { selected, seen, seenSub, pick: subOf });
  $effect(() => {
    void walkKey;
    if (premount) {
      const steps = untrack(() => premountQueue());
      for (const step of steps) warm.push(() => mountStep(step));
    }
    return () => warm.drop();
  });
</script>

{#if level === 'top'}
  <div class="tabs" role="tablist" aria-label={label}>
    {#each items as it (it.id)}
      <button
        type="button"
        role="tab"
        class={["tab", { active: selected === it.id }]}
        aria-selected={selected === it.id}
        tabindex={selected === it.id ? 0 : -1}
        disabled={it.disabled}
        onclick={() => onselect(it.id)}>{it.label}</button
      >
    {/each}
  </div>
{:else}
  <SubTabs {label} items={items} selected={selected} onselect={onselect} />
{/if}

{#if replaced}
  {@render placed?.()}
{:else}
{#each items as it (it.id)}
  {#if isMounted(it.id)}
    <div
      class={["tab-pane", { "warm-hidden": it.id !== selected }]}
      data-tab={it.id}
      style:display={it.id === selected ? 'contents' : null}
    >
      {#if subsOf(it).length}
        <SubTabs label={it.label} items={subsOf(it)} selected={shownSub(it)} onselect={(s) => onsubselect(it.id, s)} />
        {#each subsOf(it) as s (s.id)}
          {#if isSubMounted(it, s.id)}
            <div
              class={["tab-subpane", { "warm-hidden": s.id !== shownSub(it) }]}
              data-sub={s.id}
              style:display={s.id === shownSub(it) ? 'contents' : null}
            >
              {@render pane(it.id, s.id)}
            </div>
          {/if}
        {/each}
      {:else}
        {@render pane(it.id, null)}
      {/if}
    </div>
  {/if}
{/each}
{/if}
