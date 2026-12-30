<script>
  // PreviewOverlay: a builder's preview results, shown full screen over the view.
  // The Preview control on the editor card opens it; the X in the top right
  // closes it, and so does Escape. It mounts only while open, so its contents
  // exist only for the preview that is on screen. It portals to document.body, so a
  // positioned ancestor (a card) cannot trap it: it is full screen wherever it is mounted.
  import * as S from '../strings/index.js';
  import { portal } from '../portal.js';

  let { open = false, title = '', onClose = () => {}, chips = null, children } = $props();

  function onKey(e) {
    // An open popover inside the overlay (Popover) handles its own Escape first, on the document, and
    // marks it handled: that Escape closes the popover only, not the results behind it.
    if (open && e.key === S.common.keyEscape && !e.defaultPrevented) {
      e.stopPropagation();
      onClose();
    }
  }
</script>

<svelte:window onkeydown={onKey} />

{#if open}
  <div class="panel preview-overlay" role="dialog" aria-label={title} {@attach portal}>
    <div class="row-between">
      <h2>{title}</h2>
      <div class="toolbar">
        {#if chips}{@render chips()}{/if}
        <button
          type="button"
          class="btn small preview-close"
          aria-label={S.common.closePreview}
          title={S.common.closePreview}
          onclick={onClose}
        >
          <span class="codicon codicon-close" aria-hidden="true"></span>
        </button>
      </div>
    </div>
    <div class="preview-overlay-body">
      {@render children()}
    </div>
  </div>
{/if}
