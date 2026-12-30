<script>
  // The one confirmation modal — the replacement for window.confirm(),
  // whose dialog title is the page title ("JavaScript -
  // wails://localhost/#/library"). Built on Dialog.svelte, so it gets the
  // app's backdrop/panel, focus restore and Escape dismissal for free.
  //
  // Imperative usage (the same pattern as MapPackPrompt.maybePrompt):
  //   let confirm;  …  <ConfirmDialog bind:this={confirm} />
  //   if (!(await confirm?.ask({ title, message, confirmLabel }))) return;
  // An optional list ({ heading, items }) sits under the message: a heading line and one
  // list item per entry (the match delete names the pinned throws it also removes).
  // The promise resolves true for the confirm button and false for
  // Cancel, Escape, a backdrop click or a superseding ask — dismissal is
  // always cancel, never confirm.
  import Dialog from './Dialog.svelte';
  import * as S from '../strings/index.js'; // chrome copy (strings-audit Check B)

  let open = $state(false);
  let title = $state('');
  let message = $state('');
  let confirmLabel = $state('Confirm');
  let danger = $state(true); // destructive confirm → .btn danger, else .btn primary
  let cancelText = $state(null); // the cancel button's label; null = the common "Cancel"
  let compact = $state(false); // a small window (the export window): tighter padding, smaller type
  let list = $state(null); // { heading, items } under the message, or null
  let settle = null; // resolve of the pending ask()

  // ask opens the prompt and returns its answer as a promise. A second
  // ask while one is open cancels the first (its promise resolves false)
  // — prompts never stack.
  export function ask({ title: t, message: m, confirmLabel: c = 'Confirm', danger: d = true, cancelLabel = null, compact: k = false, list: l = null } = {}) {
    if (settle) settle(false);
    title = t;
    message = m;
    list = l;
    confirmLabel = c;
    danger = d;
    cancelText = cancelLabel;
    compact = k;
    return new Promise((resolve) => {
      settle = resolve;
      open = true;
    });
  }

  function done(result) {
    open = false;
    const resolve = settle;
    settle = null;
    if (resolve) resolve(result);
  }

  // Enter confirms while focus sits on the dialog panel itself (on a
  // button the browser already activates it natively, so BUTTON targets
  // are left alone). Scoped to the open dialog: mounted on open, removed
  // on close.
  $effect(() => {
    if (!open) return;
    const onKey = (e) => {
      const tag = e.target && e.target.tagName;
      if (e.key === 'Enter' && tag && tag !== 'BUTTON') {
        e.preventDefault();
        done(true);
      }
    };
    document.addEventListener('keydown', onKey);
    return () => document.removeEventListener('keydown', onKey);
  });
</script>

<Dialog
  open={open}
  label={title}
  backClass={compact ? 'cf-compact' : ''}
  panelClass={compact ? 'cf-prompt cf-compact' : 'cf-prompt'}
  onClose={() => done(false)}
>
  <div class="cf-body">
    <h2 class="cf-title">{title}</h2>
    <p class="muted cf-msg">{message}</p>
    {#if list}
      <p class="cf-list-head">{list.heading}</p>
      <ul class="cf-list">
        {#each list.items as item, i (i)}
          <li>{item}</li>
        {/each}
      </ul>
    {/if}
    <div class="toolbar cf-actions">
      <span class="spacer"></span>
      <button class="btn {compact ? 'small' : ''}" onclick={() => done(false)}>{cancelText ?? S.common.confirmDialogCancel}</button>
      <button class="btn {compact ? 'small ' : ''}{danger ? 'danger' : 'primary'}" onclick={() => done(true)}>
        {confirmLabel}
      </button>
    </div>
  </div>
</Dialog>

<style>
  /* The panel element belongs to Dialog.svelte, so the confirm's size has
     to reach it through a global selector (cf- = ConfirmDialog). */
  :global(.dlg-panel.cf-prompt) {
    width: min(440px, 94vw);
    padding: 18px 20px;
  }
  .cf-title {
    margin: 0 0 8px;
    font-size: 1.1em;
  }
  .cf-msg {
    margin: 0;
    line-height: 1.45;
  }
  .cf-list-head {
    margin: 10px 0 4px;
  }
  .cf-list {
    margin: 0;
    padding-left: 18px;
    max-height: 40vh;
    overflow: auto;
  }
  /* A long name wraps inside the fixed-width panel instead of widening it. */
  .cf-list li {
    overflow-wrap: anywhere;
    line-height: 1.4;
  }
  .cf-actions {
    margin-top: 16px;
  }
  .cf-actions .spacer {
    flex: 1;
  }

  /* The compact variant (ask({ compact: true }), the export window's 360x120 window):
     the dialog backdrop's own 20px padding and the panel's 70vh cap would leave too
     little room, so both shrink here. The text is two short lines and both buttons
     fit beside each other with no scrolling. */
  :global(.dlg-back.cf-compact) {
    padding: 4px;
  }
  :global(.dlg-panel.cf-prompt.cf-compact) {
    width: min(340px, 96vw);
    max-height: calc(100vh - 8px);
    padding: 8px 10px;
  }
  :global(.dlg-panel.cf-compact) .cf-title {
    margin: 0 0 2px;
    font-size: 13px;
  }
  :global(.dlg-panel.cf-compact) .cf-msg {
    font-size: 12px;
    line-height: 1.3;
  }
  :global(.dlg-panel.cf-compact) .cf-actions {
    margin-top: 8px;
    gap: 6px;
  }
</style>
