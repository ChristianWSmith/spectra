<!-- InfoPopover — a row's description, behind an info icon. The text is hidden until the
     info button is pressed; the button toggles a small panel anchored under it. Dismissal
     (outside pointerdown, Escape) comes from Popover.svelte. Escape returns focus to the info
     button; an outside press does not move focus, so it stays wherever the user clicked. The
     text is not in the DOM while closed. -->
<script>
  import Popover from './Popover.svelte';
  import * as S from '../strings/index.js';

  let { text, name = '' } = $props();

  let open = $state(false);
  let wrap = $state(null);
  let button = $state(null);
  const label = $derived(`${S.settings.infoAria} ${name}`);
  const panelId = `info-${Math.random().toString(36).slice(2, 9)}`;

  function close(returnFocus) {
    open = false;
    if (returnFocus) button?.focus();
  }
</script>

<span class="sett-info" bind:this={wrap}>
  <button
    bind:this={button}
    class="btn small sett-info-btn"
    type="button"
    title={label}
    aria-label={label}
    aria-expanded={open}
    aria-controls={panelId}
    onclick={() => (open = !open)}
  >
    <span class="codicon codicon-info" aria-hidden="true"></span>
  </button>
  <Popover
    {open}
    anchor={wrap}
    onClose={() => close(true)}
    onOutside={() => close(false)}
  >
    <span class="sett-info-pop" id={panelId} role="note">{text}</span>
  </Popover>
</span>

<style>
  .sett-info {
    position: relative;
    display: inline-flex;
    align-items: center;
  }
  .sett-info-pop {
    position: absolute;
    top: calc(100% + 6px);
    left: 0;
    z-index: 30;
    width: max-content;
    max-width: 280px;
    padding: 8px 10px;
    background: var(--panel);
    border: 1px solid var(--border);
    border-radius: var(--radius);
    color: var(--text, inherit);
    font-size: 0.9em;
    line-height: 1.4;
    white-space: normal;
  }
</style>
