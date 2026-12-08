<script>
  // The map list: which maps the next CS2 data read extracts. One control, used
  // by the first-run prompt (MapPackPrompt) and by Settings > CS2 data. Collapsed
  // it is one line ("Maps: 7 selected"); expanded it lists the Active Duty maps
  // and the other offered maps in a capped, scrolling grid. Toggles save at once
  // and apply at the next read (the backend says so too).
  import { getMapChoices, setMapsSelected, errText } from '../services.js';
  import * as S from '../strings/index.js';

  // cs2Dir: the install to probe ('' = the saved or detected install). The list
  // is read again whenever it changes. disabled: a read is running.
  // count and noneReason are bound out: the parent disables Read at zero.
  let {
    cs2Dir = '',
    disabled = false,
    count = $bindable(0),
    noneReason = $bindable(''),
  } = $props();

  let open = $state(false);
  let loading = $state(true);
  let saving = $state(false);
  let error = $state('');
  let data = $state(null); // MapChoices from the Go probe
  let filter = $state('');
  let seq = 0; // drops a probe that a newer one overtook

  const FILTER_MIN = 20; // the filter box shows only past this many maps

  async function load() {
    const mine = ++seq;
    loading = true;
    error = '';
    try {
      const d = await getMapChoices(cs2Dir);
      if (mine !== seq) return;
      data = d;
      count = d.selected;
    } catch (e) {
      if (mine !== seq) return;
      data = null;
      count = 0;
      error = errText(e);
    } finally {
      if (mine === seq) loading = false;
    }
  }

  $effect(() => {
    // Re-probe when the install changes.
    void cs2Dir;
    load();
  });

  // Zero selected maps disables the parent's Read button, with this reason.
  $effect(() => {
    noneReason = count === 0 ? S.common.mapChoiceNone : '';
  });

  const maps = $derived(data ? data.maps : []);
  const activeDuty = $derived(maps.filter((m) => m.activeDuty));
  const other = $derived(maps.filter((m) => !m.activeDuty));
  const shown = $derived((list) => {
    const q = filter.trim().toLowerCase();
    return q ? list.filter((m) => m.name.includes(q)) : list;
  });
  const offered = $derived(maps.filter((m) => m.offered));

  // setNames turns the named maps on or off in one save, then re-probes so the
  // rows and the count follow what was saved.
  async function setNames(names, selected) {
    if (names.length === 0) return;
    saving = true;
    error = '';
    try {
      await setMapsSelected(cs2Dir, names, selected);
      await load();
    } catch (e) {
      error = errText(e);
    } finally {
      saving = false;
    }
  }

  // setSelection makes the offered maps in want (a predicate) selected and the
  // rest not, with at most two saves.
  function setSelection(want) {
    const on = [];
    const off = [];
    for (const m of offered) {
      const target = want(m);
      if (target !== m.selected) (target ? on : off).push(m.name);
    }
    setNames(on, true).then(() => setNames(off, false));
  }

  const busy = $derived(disabled || saving || loading);
</script>

<div class="maps-choice">
  <button
    class="maps-line"
    type="button"
    aria-expanded={open}
    aria-controls="maps-choice-panel"
    onclick={() => (open = !open)}
  >
    <span class="codicon {open ? 'codicon-chevron-down' : 'codicon-chevron-right'}" aria-hidden="true"></span>
    <span>{loading && !data ? S.common.mapChoiceProbing : S.fill(S.common.mapChoiceSummary, { count })}</span>
  </button>

  {#if error}
    <p class="error" role="alert">{S.fill(S.common.mapChoiceFailed, { err: error })}</p>
  {/if}
  {#if data && data.err}
    <p class="muted maps-note" role="status">{S.fill(S.common.mapChoicePoolUnreadable, { err: data.err })}</p>
  {/if}

  {#if open && data}
    <div id="maps-choice-panel" class="maps-panel">
      <div class="maps-tools">
        <button class="btn small" type="button" disabled={busy} onclick={() => setSelection((m) => m.activeDuty)}>
          {S.common.mapChoiceActiveOnly}
        </button>
        <button class="btn small" type="button" disabled={busy} onclick={() => setSelection(() => true)}>
          {S.common.mapChoiceAll}
        </button>
        {#if maps.length > FILTER_MIN}
          <input
            class="maps-filter"
            type="search"
            placeholder={S.common.mapChoiceFilter}
            aria-label={S.common.mapChoiceFilter}
            bind:value={filter}
          />
        {/if}
      </div>

      {#each [[S.common.mapChoiceActiveDuty, activeDuty], [S.common.mapChoiceOther, other]] as [heading, list] (heading)}
        {#if shown(list).length > 0}
          <h3 class="maps-group">{heading}</h3>
          <ul class="maps-grid">
            {#each shown(list) as m (m.name)}
              <li>
                <label class:off={!m.offered}>
                  <input
                    type="checkbox"
                    checked={m.selected}
                    disabled={busy || !m.offered}
                    onchange={(e) => setNames([m.name], e.currentTarget.checked)}
                  />
                  <span class="mono">{m.name}</span>
                  {#if m.extracted}<span class="chip">{S.common.mapChoiceData}</span>{/if}
                  {#if m.groupType === 'hostage'}<span class="muted maps-tag">{S.common.mapChoiceHostage}</span>{/if}
                  {#if !m.offered}<span class="muted maps-tag">{S.common.mapChoiceNotOffered}</span>{/if}
                </label>
              </li>
            {/each}
          </ul>
        {/if}
      {/each}
      <p class="muted maps-note">{S.common.mapChoiceApplies}</p>
    </div>
  {/if}
</div>

<style>
  .maps-choice {
    margin: 10px 0;
  }
  .maps-line {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    background: none;
    border: 0;
    padding: 2px 0;
    color: inherit;
    font: inherit;
    cursor: pointer;
  }
  .maps-panel {
    margin-top: 6px;
    border: 1px solid var(--border, rgba(127, 127, 127, 0.25));
    border-radius: 6px;
    padding: 8px 10px;
  }
  .maps-tools {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
    align-items: center;
    margin-bottom: 4px;
  }
  .maps-filter {
    margin-left: auto;
    min-width: 10em;
  }
  .maps-group {
    margin: 8px 0 4px;
    font-size: 0.9em;
    font-weight: 600;
    opacity: 0.85;
  }
  /* Compact columns, a capped height and its own scroll: dozens of maps fit. */
  .maps-grid {
    list-style: none;
    margin: 0;
    padding: 0;
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(180px, 1fr));
    gap: 2px 12px;
    max-height: 14rem;
    overflow-y: auto;
  }
  .maps-grid label {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 4px;
    padding: 2px 0;
  }
  .maps-grid label.off {
    opacity: 0.6;
  }
  .maps-tag {
    font-size: 0.85em;
  }
  .maps-note {
    font-size: 0.85em;
    margin: 6px 0 0;
  }
</style>
