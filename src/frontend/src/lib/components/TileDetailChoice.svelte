<script>
  // The render resolution: the one choice for every high-res render (sd to uhd4k), in the CS2 data
  // dialog above the list of maps (MapPackPrompt). It applies to the next render; choosing one starts
  // no work and changes no map. Disabled while renders or a read run.
  import { errText } from '../services.js';
  import { MAP_DETAIL_KEYS, EXPORT_RESOLUTION_LABEL_KEYS } from '../replay/exportSettings.js';
  import { tileDetail, loadTileDetail, chooseTileDetail } from '../tiledetailstore.js';
  import * as S from '../strings/index.js';

  // disabled: the dialog is locked (a read or renders run).
  let { disabled = false } = $props();

  let error = $state('');
  let loaded = $state(false);

  $effect(() => {
    loadTileDetail().finally(() => {
      loaded = true;
    });
  });

  async function change(event) {
    const el = event.currentTarget;
    const key = el.value;
    const prev = $tileDetail;
    tileDetail.set(key); // optimistic: the choice paints at once
    error = '';
    try {
      await chooseTileDetail(key);
    } catch (e) {
      tileDetail.set(prev); // roll back: the choice did not take
      el.value = prev; // and the control shows it at once, whatever the render order
      error = errText(e);
    }
  }
</script>

<div class="tdc">
  <label class="tdc-row">
    <span>{S.common.renderResolutionLabel}</span>
    <select class="input" value={$tileDetail} onchange={change} disabled={disabled || !loaded} aria-describedby="tdc-hint">
      {#each MAP_DETAIL_KEYS as key (key)}
        <option value={key}>{S.exportVideo[EXPORT_RESOLUTION_LABEL_KEYS[key]]}</option>
      {/each}
    </select>
  </label>
  <p id="tdc-hint" class="muted tdc-hint">{S.common.renderResolutionHint}</p>
  {#if error}
    <p class="tdc-error" role="alert">{error}</p>
  {/if}
</div>

<style>
  .tdc {
    margin: 8px 0;
  }
  .tdc-row {
    display: flex;
    justify-content: space-between;
    align-items: center;
    gap: 12px;
    flex-wrap: wrap;
  }
  .tdc-hint {
    font-size: 0.85em;
    margin: 4px 0 0;
  }
  .tdc-error {
    color: var(--danger, #c33);
    font-size: 0.85em;
    margin: 4px 0 0;
  }
</style>
