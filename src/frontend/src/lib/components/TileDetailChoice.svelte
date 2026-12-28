<script>
  // The map detail: the detail the radar tiles of every map are drawn in, chosen
  // in the export resolutions' steps (fhd to uhd8k). One setting for all maps. It
  // sits in the CS2 data dialog beside the map choice (MapPackPrompt). Choosing a
  // detail starts no work and changes no map's completeness; the maps drawn in
  // another detail are redrawn by a separate action. Disabled while a read runs.
  import { getTileDetail, setTileDetail, errText } from '../services.js';
  import { MAP_DETAIL_KEYS, EXPORT_RESOLUTION_LABEL_KEYS } from '../replay/exportSettings.js';
  import * as S from '../strings/index.js';

  // disabled: kept for callers. The dialog does not show the choice while a run goes.
  // onchanged: a saved choice, so the maps drawn in another detail can be listed again.
  let { disabled = false, onchanged = () => {} } = $props();

  let value = $state('fhd');
  let error = $state('');
  let loaded = $state(false);

  $effect(() => {
    let live = true;
    getTileDetail()
      .then((key) => {
        if (live) value = key;
      })
      .catch(() => {})
      .finally(() => {
        if (live) loaded = true;
      });
    return () => {
      live = false;
    };
  });

  async function change(event) {
    const el = event.currentTarget;
    const key = el.value;
    const prev = value;
    value = key; // optimistic: the choice paints at once
    error = '';
    try {
      await setTileDetail(key);
      onchanged();
    } catch (e) {
      value = prev; // roll back: the choice did not take
      el.value = prev; // and the control shows it at once, whatever the render order
      error = errText(e);
    }
  }
</script>

<div class="tdc">
  <label class="tdc-row">
    <span>{S.common.mapDetailLabel}</span>
    <select class="input" value={value} onchange={change} disabled={disabled || !loaded} aria-describedby="tdc-hint">
      {#each MAP_DETAIL_KEYS as key (key)}
        <option value={key}>{S.exportVideo[EXPORT_RESOLUTION_LABEL_KEYS[key]]}</option>
      {/each}
    </select>
  </label>
  <p id="tdc-hint" class="muted tdc-hint">{S.common.mapDetailHint}</p>
  {#if error}
    <p class="tdc-error" role="alert">{error}</p>
  {/if}
</div>

<style>
  .tdc {
    margin: 12px 0;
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
