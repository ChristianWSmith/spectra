<script>
  // The Positioning tab's Zones panel (map-zones): the map's ZONES as the subject — one
  // row per zone of the map's active zone set, one column per player who has a stored
  // value for the chosen kind (map_zone_<kind>).
  //
  // A zone value's dim is "<map>|<zone_key>", and zone_key is the zone's position in the
  // map's ACTIVE zone set, so a row's index into that set is its key and its label is the
  // set's own name for it. The columns are the players the read carries (the metric rows
  // are per player), named from the library; a zone with no stored value shows the dash:
  // never a fabricated name, never a zero.
  //
  // The control mirrors the heatmap's kind selector; the metrics pool the map's whole
  // history, so there is no round or side filter the data could honour.
  import {
    S, DASH, DataTable, MetricTd, PENDING_UNIT,
    HEAT_CORE_KINDS, HEAT_GRENADE_THROW_KINDS, HEAT_GRENADE_DET_KINDS, heatKindLabel,
    dimPres, readDimUnitAsReady, metricCatalog, fmtMetric, settledValue, errText,
    progressive, whileCurrent, onceReporter, subscribeActiveZones, zoneEpoch,
  } from 'spectra/helpers';

  let { spectra, context } = $props();
  const mapName = $derived(context?.mapName || '');

  // The kind selector's groups: the heatmap's own groups over heatkinds.js's ids.
  const KIND_GROUPS = [
    { label: S.heatmaps.kindOverview, kinds: HEAT_CORE_KINDS },
    { label: S.heatmaps.kindGrenadeThrown, kinds: HEAT_GRENADE_THROW_KINDS },
    { label: S.heatmaps.kindGrenadeDetonation, kinds: HEAT_GRENADE_DET_KINDS },
  ];

  // The control: the zone kind.
  let kind = $state('presence');
  const metricName = $derived(`map_zone_${kind}`);

  // The library's player names (the column headers) and the metric catalog (the value
  // format of the chosen metric).
  let players = $state([]);
  let catalog = $state(new Map());
  $effect(() =>
    whileCurrent((isCurrent) => {
      const set = progressive({ isCurrent, errText });
      const report = onceReporter(spectra, isCurrent);
      set.add('players', () => settledValue(spectra.stateful.listPlayers('')), {
        apply: (rows) => (players = rows || []),
        fail: report,
      });
      set.add('catalog', () => metricCatalog(spectra), {
        apply: (c) => (catalog = c),
        fail: report,
      });
    }),
  );

  // The chosen kind's stored values for this map, keyed by (player, zone).
  let unit = $state(PENDING_UNIT);
  $effect(() =>
    whileCurrent((isCurrent) => {
      zoneEpoch(); // zone-set change: a cell's key is `<map>|<zone_key>`, and zone_key is the
      // zone's POSITION in the active set — a changed set runs this read again under the new
      // keys. The EPOCH drives it, not the subscription's delivery: a write landing with no
      // subscription held (a failed meta read) never reaches the callback, and the
      // first-delivery guard cannot tell that apart from mounting. whileCurrent supersedes an
      // in-flight read.
      const name = metricName;
      const map = mapName;
      unit = PENDING_UNIT;
      if (!map) return;
      progressive({ isCurrent, errText }).add('values', () => readDimUnitAsReady(spectra, name), {
        apply: (u) => (unit = u),
        fail: onceReporter(spectra, isCurrent),
      });
    }),
  );

  // The map's active zone set: the rows of the table. SUBSCRIBED (subscribeActiveZones),
  // never one-shot: a zone-set write that lands while this panel is mounted re-reads the
  // set, because a row's key is its POSITION in the set — labels and values move together,
  // or one set's names land on another set's numbers.
  let zoneMeta = $state(null);
  // The delivery only sets the labels: the VALUES read above is driven by zoneEpoch, which moves
  // for every change whether or not a subscription was held, so the two never disagree. The
  // first delivery (mounting, a fresh map) sets the labels and re-reads nothing.
  $effect(() => {
    const m = mapName;
    zoneMeta = null;
    if (!m) return undefined;
    return subscribeActiveZones(m, (meta) => {
      zoneMeta = meta;
    });
  });

  const format = $derived((catalog.get(metricName) || {}).format || 'int');
  const fmt = (v) => fmtMetric(v, format);

  // One row per zone of the set, in the set's own order: zone_key is the zone's POSITION
  // in it, so the row's index is its key.
  const zoneRows = $derived.by(() => {
    const places = zoneMeta && Array.isArray(zoneMeta.places) ? zoneMeta.places : [];
    return places.map((p, i) => ({ key: i, label: (p && (p.label || p.name)) || '' }));
  });
  // The columns: the players the read carries, by name (a player the library has no name
  // for is a dash, never a raw id). A read that is not fresh carries no columns yet.
  const columns = $derived.by(() => {
    if (unit.state !== 'fresh') return [];
    const nameOf = new Map(players.map((p) => [p.steamId, p.name]));
    const seen = new Set();
    const out = [];
    for (const r of unit.rows) {
      const steam = r.subject;
      if (!steam || seen.has(steam)) continue;
      seen.add(steam);
      out.push({ steam, name: nameOf.get(steam) || DASH });
    }
    return out.sort((a, b) => (a.name < b.name ? -1 : a.name > b.name ? 1 : 0));
  });
  const cell = (row, steam) => dimPres(unit, steam, `${mapName}|${row.key}`);
  const zoneName = (row) => row.label || DASH;
</script>

<div class="map-zones">
  {#if !mapName}
    <p class="muted">{S.maps.panelNoMap}</p>
  {:else}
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
    </div>
    {#if zoneRows.length === 0}
      <p class="muted">{S.fill(S.heatmaps.zoneSetMissing, { map: mapName })}</p>
    {:else}
      <DataTable wrapClass="zone-wrap">
        {#snippet thead()}
          <tr>
            <th scope="col">{S.heatmaps.zoneCol}</th>
            {#each columns as c (c.steam)}
              <th scope="col" class="num">{c.name}</th>
            {/each}
          </tr>
        {/snippet}
        {#snippet tbody()}
          {#each zoneRows as row (row.key)}
            <tr>
              <td>{zoneName(row)}</td>
              {#each columns as c (c.steam)}
                <MetricTd pres={cell(row, c.steam)} format={fmt} />
              {/each}
            </tr>
          {/each}
        {/snippet}
      </DataTable>
    {/if}
  {/if}
</div>
