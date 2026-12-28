<script>
  // Modal dialog: fixed backdrop + panel with role="dialog"/aria-modal.
  // Dismissal: Escape while focus is inside, and a click that lands on the
  // bare backdrop — both gated by `dismissable` (MapPackPrompt passes
  // false while extracting). Focus moves into the panel on open and
  // returns to whatever held it before on close.
  //
  // A dialog that cannot be dismissed is modal for the keyboard too: its
  // keys never reach the page behind it (the backdrop stops them on the
  // way up, the window capture below catches any that start outside the
  // panel), and focus stays inside the panel. This is the one place that
  // rule lives; views must not check for a dialog themselves.
  //
  // Variants are Dialog-owned classes passed by name:
  //   backClass="top"   — panel hangs under the top edge instead of centred
  //   panelClass="wide" — modal-width scrolling body (KAST grid), or a
  //                       component's own prefix class for its panel size.
  let {
    open = false,
    label = '',
    backClass = '',
    panelClass = '',
    dismissable = true,
    onClose = () => {},
    children,
  } = $props();

  let panelEl = $state(null);
  let restoreTo = null;

  $effect(() => {
    if (!open) return;
    restoreTo = document.activeElement;
    const panel = panelEl;
    if (panel) panel.focus();
    return () => {
      const prev = restoreTo;
      restoreTo = null;
      // Only hand focus back if it was lost with the dialog — never yank
      // it away from somewhere the user moved it to in the meantime.
      if (
        prev &&
        prev !== document.body &&
        prev !== document.documentElement &&
        typeof prev.focus === 'function' &&
        prev !== document.activeElement
      ) {
        prev.focus();
      }
    };
  });

  // Locked (not dismissable) while open: focus is kept in the panel and a key
  // aimed outside it is stopped before any window handler sees it.
  $effect(() => {
    if (!open || dismissable) return;
    const keepFocus = () => {
      if (panelEl && !panelEl.contains(document.activeElement)) panelEl.focus();
    };
    const onKeyCapture = (e) => {
      if (panelEl && panelEl.contains(e.target)) return;
      e.stopPropagation();
      e.preventDefault();
      keepFocus();
    };
    document.addEventListener('focusin', keepFocus);
    window.addEventListener('keydown', onKeyCapture, true);
    return () => {
      document.removeEventListener('focusin', keepFocus);
      window.removeEventListener('keydown', onKeyCapture, true);
    };
  });

  function dismiss() {
    if (dismissable) onClose();
  }

  function onBackdropKey(e) {
    // Keys from the panel stop here, so a page-level handler (document or
    // window, bubble phase) never acts on them while the dialog is up.
    if (!dismissable) {
      e.stopPropagation();
      return;
    }
    if (e.key === 'Escape') {
      e.preventDefault();
      dismiss();
    }
  }
</script>

{#if open}
  <div
    class="dlg-back{backClass ? ' ' + backClass : ''}"
    role="presentation"
    onclick={(e) => {
      if (e.target === e.currentTarget) dismiss();
    }}
    onkeydown={onBackdropKey}
  >
    <div
      class="dlg-panel{panelClass ? ' ' + panelClass : ''}"
      bind:this={panelEl}
      role="dialog"
      aria-modal="true"
      aria-label={label}
      tabindex="-1"
    >
      {@render children()}
    </div>
  </div>
{/if}
