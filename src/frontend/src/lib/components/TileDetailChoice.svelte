<script>
  // The map picture: the game's own radar image (the default, "Game radar"), or the picture Spectra
  // draws from the game's 3D data in one of the four detail steps (fhd to uhd8k). One setting for all
  // maps. It sits in the CS2 data dialog beside the map choice (MapPackPrompt). Choosing a picture starts
  // no work and changes no map's picture; the maps showing another picture are updated by a separate
  // action. Disabled while a read runs.
  import { getTileDetail, setTileDetail, errText } from '../services.js';
  import { MAP_PICTURE_KEYS, MAP_PICTURE_RADAR, mapPictureKey, EXPORT_RESOLUTION_LABEL_KEYS } from '../replay/exportSettings.js';
  import * as S from '../strings/index.js';

  // disabled: kept for callers. The dialog does not show the choice while a run goes.
  // onchanged: a saved choice, so the maps showing another picture can be listed again.
  let { disabled = false, onchanged = () => {} } = $props();

  let value = $state(MAP_PICTURE_RADAR);
  let error = $state('');
  let loaded = $state(false);

  // The option labels: the game radar, then the drawn pictures named by their export resolution.
  const label = (key) =>
    key === MAP_PICTURE_RADAR
      ? S.common.mapDetailRadarOption
      : S.fill(S.common.mapDetailDrawnOption, { resolution: S.exportVideo[EXPORT_RESOLUTION_LABEL_KEYS[key]] });
  const hint = $derived(value === MAP_PICTURE_RADAR ? S.common.mapDetailHintRadar : S.common.mapDetailHintDrawn);

  $effect(() => {
    let live = true;
    getTileDetail()
      .then((key) => {
        if (live) value = mapPictureKey(key);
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
      {#each MAP_PICTURE_KEYS as key (key)}
        <option value={key}>{label(key)}</option>
      {/each}
    </select>
  </label>
  <p id="tdc-hint" class="muted tdc-hint">{hint}</p>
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
