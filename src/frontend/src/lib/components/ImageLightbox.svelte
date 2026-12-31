<script>
  // ImageLightbox: one picture of a note, full screen over the view, and nothing else. The X in the
  // top right corner closes it, and so does Escape (a capture listener takes the key before the
  // replay or the editor sees it). It is a Dialog: focus moves in on open and back on close, and a
  // click on the bare backdrop closes it too. The picture keeps its aspect ratio inside the window.
  import Dialog from './Dialog.svelte';
  import * as S from '../strings/index.js';

  let { open = false, src = '', alt = '', closeLabel = '', onClose = () => {} } = $props();

  function onKey(e) {
    if (open && e.key === S.common.keyEscape) {
      e.preventDefault();
      e.stopImmediatePropagation();
      onClose();
    }
  }
</script>

<svelte:window onkeydowncapture={onKey} />

<Dialog {open} label={alt} backClass="lb-back" panelClass="lb-panel" {onClose}>
  <button type="button" class="btn small lb-close" aria-label={closeLabel} title={closeLabel} onclick={onClose}>
    <span class="codicon codicon-close" aria-hidden="true"></span>
  </button>
  <img class="lb-img" {src} {alt} />
</Dialog>

<style>
  /* The Dialog's backdrop and panel belong to Dialog.svelte, so the lightbox's size reaches them
     through global selectors (lb- = ImageLightbox). The panel is the whole window. */
  :global(.dlg-back.lb-back) {
    padding: 0;
    background: var(--overlay-60);
  }
  :global(.dlg-panel.lb-panel) {
    width: 100vw;
    height: 100vh;
    max-height: none;
    padding: 56px 24px 24px;
    box-sizing: border-box;
    position: relative;
    background: none;
    border: none;
    box-shadow: none;
    overflow: hidden;
    align-items: center;
    justify-content: center;
  }
  .lb-close {
    position: absolute;
    top: 12px;
    right: 12px;
    z-index: 1;
  }
  .lb-img {
    display: block;
    max-width: 100%;
    max-height: 100%;
    width: auto;
    height: auto;
    object-fit: contain;
  }
</style>
