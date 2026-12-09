<script>
  // KindFilter — a multi-select dropdown of kinds: a trigger button that shows the
  // closed-state summary, and a Popover panel of checkboxes (the shared .filt-check rows).
  // The checked kinds are the consumer's state: `checked` is the list of checked kinds,
  // `ontoggle(kind)` is called when one row changes. The field label is the caller's.
  //
  // Dismissal: Escape closes and returns focus to the trigger; an outside pointerdown closes
  // without moving focus. `hostClass`, `panelClass` and `popId` keep the caller's DOM hooks
  // (the host span is the Popover anchor; `popId` also sets the trigger's aria-controls).
  import Popover from './Popover.svelte';

  let {
    options = [],
    checked = [],
    summary = '',
    label = '',
    ontoggle,
    labelOf = (k) => k,
    hostClass = '',
    panelClass = '',
    popId = null,
  } = $props();

  let open = $state(false);
  let anchor = $state(null);
  let trigger = $state(null);

  function close() {
    open = false;
    trigger?.focus();
  }
  function closeOutside() {
    open = false;
  }
</script>

<span class={hostClass} bind:this={anchor}>
  <button
    type="button"
    class="input multi-trigger"
    class:multi-open={open}
    bind:this={trigger}
    aria-haspopup="true"
    aria-expanded={open}
    aria-controls={popId && open ? popId : null}
    onclick={() => (open = !open)}
  >
    {summary}
  </button>
  <Popover {open} {anchor} onClose={close} onOutside={closeOutside}>
    <div class={panelClass} id={popId} role="group" aria-label={label}>
      {#each options as k (k)}
        <label class="filt-check">
          <input type="checkbox" checked={checked.includes(k)} onchange={() => ontoggle(k)} />
          {labelOf(k)}
        </label>
      {/each}
    </div>
  </Popover>
</span>
