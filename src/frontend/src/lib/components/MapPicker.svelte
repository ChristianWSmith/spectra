<script>
  // The map picker of a pooled heatmap or zones view (the Positioning tab's first control):
  // 'all' is the unpicked state, and the host waits for a map. Content only.
  import * as S from '../strings/index.js';

  let { id, value = $bindable('all'), maps = [] } = $props();
</script>

<div class="heat-field">
  <label class="field-label" for={id}>{S.profiles.careerHeatmapMapLabel}</label>
  <select class="input" {id} bind:value>
    <option value="all">{S.profiles.careerHeatmapMapPick}</option>
    {#each maps as name (name)}
      <option value={name}>{name}</option>
    {/each}
  </select>
</div>
