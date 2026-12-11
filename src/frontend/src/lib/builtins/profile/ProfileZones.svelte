<script>
  // The Positioning tab's Zones panel (profile-zones): the player's CAREER zones as the
  // subject — one row per zone of one map, one value column for this player, holding the
  // stored career zone metric for the chosen kind (career_zone_<kind>).
  //
  // A career zone value's dim is "<map>|<zone_key>", so a value names the map it pooled
  // over: the panel reads the career rows and shows ONE map's zones, picked with the same
  // map control the career heatmap uses (the profile scope does not reach either). Rows of
  // another map are simply never looked up — the cell key carries this map's prefix.
  //
  // The controls mirror the heatmap's kind selector; the metrics pool a whole career, so
  // there is no round or side filter the data could honour.
  import {
    S, DASH, DataTable, MetricTd, PENDING_UNIT,
    HEAT_CORE_KINDS, HEAT_GRENADE_THROW_KINDS, HEAT_GRENADE_DET_KINDS, heatKindLabel,
    dimPres, readDimUnitAsReady, metricCatalog, metricHeader, fmtMetric, settledValue, errText,
    progressive, whileCurrent, onceReporter, subscribeActiveZones, zoneEpoch,
  } from 'spectra/helpers';

  let { spectra, context } = $props();
  const steamId = $derived(context.steamId);

  // The kind selector's groups: the heatmap's own groups over heatkinds.js's ids.
  const KIND_GROUPS = [
    { label: S.heatmaps.kindOverview, kinds: HEAT_CORE_KINDS },
    { label: S.heatmaps.kindGrenadeThrown, kinds: HEAT_GRENADE_THROW_KINDS },
    { label: S.heatmaps.kindGrenadeDetonation, kinds: HEAT_GRENADE_DET_KINDS },
  ];

  // The controls: the zone kind, and the map whose zones show ('all' = none picked, so
  // the table waits: a career value cannot be shown without the map its key names).
  let kind = $state('presence');
  let mapPick = $state('all');
  const map = $derived(mapPick === 'all' ? '' : mapPick);
  const metricName = $derived(`career_zone_${kind}`);

  // The map names the picker lists (the career heatmap's own list source), the metric
  // catalog (the value format and the column's label) and the read values.
  let maps = $state([]);
  let catalog = $state(new Map());
  $effect(() =>
    whileCurrent((isCurrent) => {
      const set = progressive({ isCurrent, errText });
      const report = onceReporter(spectra, isCurrent);
      set.add('maps', () => settledValue(spectra.stateful.listMapNames()), {
        apply: (names) => (maps = names || []),
        fail: report,
      });
      set.add('catalog', () => metricCatalog(spectra), {
        apply: (c) => (catalog = c),
        fail: report,
      });
    }),
  );

  // The chosen kind's stored career values for this player, keyed by (player, dim).
  let unit = $state(PENDING_UNIT);
  $effect(() =>
    whileCurrent((isCurrent) => {
      zoneEpoch(); // zone-set change: a cell's key is `<map>|<zone_key>` over the picked map's
      // set, so a changed set runs this read again under the new keys. The epoch is read here,
      // not the subscription's delivery: a write that lands with NO subscription held (this
      // panel at its 'all' pick, a failed meta read) never reaches the callback, and the
      // first-delivery guard cannot tell that apart from mounting. whileCurrent supersedes an
      // in-flight read, so two changes in a row never both apply.
      if (labelsStale) return; // labels are still the previous set's: HOLD the applied unit (the
      // old set's names over its own numbers) until this epoch's delivery lands and re-runs the
      // effect — issuing here would draw fresh numbers under the previous set's names.
      const name = metricName;
      const sid = steamId;
      unit = PENDING_UNIT;
      if (!sid) return;
      progressive({ isCurrent, errText }).add('values', () => readDimUnitAsReady(spectra, name), {
        apply: (u) => {
          // The same gate at APPLY time: a read issued before the write can settle between the
          // epoch's move and this effect's re-run, while isCurrent still holds.
          if (!labelsStale) unit = u;
        },
        fail: onceReporter(spectra, isCurrent),
      });
    }),
  );

  // The picked map's active zone set: the rows of the table. SUBSCRIBED (subscribeActiveZones),
  // never one-shot: a zone-set write that lands while this panel is mounted re-reads the set,
  // because a row's key is its POSITION in the set — labels and values move together, or one
  // set's names land on another set's numbers.
  let zoneMeta = $state(null);
  // labelsEpoch: the zoneEpoch() the delivered zoneMeta is current for; labelsStale gates the
  // values read above — true only while a write has moved the epoch past the last delivery and
  // zoneMeta still holds rows. With no rows ('all' pick, failed delivery) it is false, so the
  // epoch alone still drives the read: a write nothing subscribed to is still read.
  let labelsEpoch = $state(zoneEpoch());
  const labelsStale = $derived(zoneMeta !== null && labelsEpoch !== zoneEpoch());
  // The delivery sets the labels and their epoch together, so labelsStale falls in the same
  // flush the new set's names land in. The subscription's first delivery (mounting, a fresh
  // pick) sets both and, with labelsStale never rising, re-reads nothing.
  $effect(() => {
    const m = map;
    zoneMeta = null;
    if (!m) return undefined;
    return subscribeActiveZones(m, (meta) => {
      zoneMeta = meta;
      labelsEpoch = zoneEpoch();
    });
  });

  const format = $derived((catalog.get(metricName) || {}).format || 'int');
  const fmt = (v) => fmtMetric(v, format);
  const columnLabel = $derived(metricHeader(catalog.get(metricName), metricName));

  // One row per zone of the set, in the set's own order: zone_key is the zone's POSITION
  // in it, so the row's index is its key. The cell key carries the picked map's prefix.
  const zoneRows = $derived.by(() => {
    const places = zoneMeta && Array.isArray(zoneMeta.places) ? zoneMeta.places : [];
    return places.map((p, i) => ({ key: i, label: (p && (p.label || p.name)) || '' }));
  });
  const cell = (row) => dimPres(unit, steamId, `${map}|${row.key}`);
  const zoneName = (row) => row.label || DASH;
</script>

<div class="prof-zones">
  <div class="toolbar heat-controls zone-controls">
    <div class="heat-field">
      <label class="field-label" for="zone-kind">{S.heatmaps.kindLabel}</label>
      <select class="input" id="zone-kind" bind:value={kind}>
        {#each KIND_GROUPS as group (group.label)}
          <optgroup label={group.label}>
            {#each group.kinds as k (k)}
              <option value={k}>{heatKindLabel(k)}</option>
            {/each}
          </optgroup>
        {/each}
      </select>
    </div>
    <!-- T53's map control, the career heatmap's own: the profile scope does not reach it. -->
    <div class="heat-field">
      <label class="field-label" for="zone-map">{S.profiles.careerHeatmapMapLabel}</label>
      <select class="input" id="zone-map" bind:value={mapPick}>
        <option value="all">{S.profiles.careerHeatmapMapPick}</option>
        {#each maps as name (name)}
          <option value={name}>{name}</option>
        {/each}
      </select>
    </div>
  </div>
  {#if !map}
    <p class="muted">{S.profiles.zonesMapPick}</p>
  {:else if zoneRows.length === 0}
    <p class="muted">{S.fill(S.heatmaps.zoneSetMissing, { map })}</p>
  {:else}
    <DataTable wrapClass="zone-wrap">
      {#snippet thead()}
        <tr>
          <th scope="col">{S.heatmaps.zoneCol}</th>
          <th scope="col" class="num">{columnLabel}</th>
        </tr>
      {/snippet}
      {#snippet tbody()}
        {#each zoneRows as row (row.key)}
          <tr>
            <td>{zoneName(row)}</td>
            <MetricTd pres={cell(row)} format={fmt} />
          </tr>
        {/each}
      {/snippet}
    </DataTable>
  {/if}
</div>
