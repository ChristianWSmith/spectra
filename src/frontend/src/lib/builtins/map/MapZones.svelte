<script>
  // The Positioning tab's Zones panel (map-zones): the map's ZONES as the subject — the
  // map's active zone set drawn on a radar (ZonesRadar), each zone carrying the map's
  // stored all-players zone figure for the chosen kind (map_zone_all_<kind>).
  //
  // The map surface is AGGREGATE ONLY (owner ruling): it has no player selector and reads
  // the all-players metric — never a sum of per-player rows (AGENTS "View computation":
  // a view never aggregates).
  //
  // A zone value's dim is "<map>|<zone_key>", and zone_key is the zone's position in the
  // map's ACTIVE zone set, so a zone's index into that set is its key and its label is the
  // set's own name for it. A zone with no stored value shows the dash: never a fabricated
  // name, never a zero.
  //
  // The control mirrors the heatmap's kind selector (ZonesRadar carries the floor
  // selector); the metrics pool the map's whole history, so there is no round or side
  // filter the data could honour.
  import {
    S, PENDING_UNIT,
    HEAT_CORE_KINDS, HEAT_GRENADE_THROW_KINDS, HEAT_GRENADE_DET_KINDS, heatKindLabel,
    readDimUnitAsReady, metricCatalog, settledValue, errText,
    progressive, whileCurrent, onceReporter, subscribeActiveZones, zoneEpoch, ZonesRadar,
  } from 'spectra/helpers';

  let { spectra, context } = $props();
  const mapName = $derived(context?.mapName || '');
  // The floor pick's viewstate key (ZonesRadar): this map's own record.
  const registryKey = $derived(mapName ? `map-zones-${mapName}` : '');

  // The kind selector's groups: the heatmap's own groups over heatkinds.js's ids.
  const KIND_GROUPS = [
    { label: S.heatmaps.kindOverview, kinds: HEAT_CORE_KINDS },
    { label: S.heatmaps.kindGrenadeThrown, kinds: HEAT_GRENADE_THROW_KINDS },
    { label: S.heatmaps.kindGrenadeDetonation, kinds: HEAT_GRENADE_DET_KINDS },
  ];

  // The control: the zone kind. The aggregate metric's rows carry the empty subject.
  let kind = $state('presence');
  const metricName = $derived(`map_zone_all_${kind}`);
  const subject = '';

  // The metric catalog (the value format of the chosen metric).
  let catalog = $state(new Map());
  $effect(() =>
    whileCurrent((isCurrent) => {
      const set = progressive({ isCurrent, errText });
      const report = onceReporter(spectra, isCurrent);
      set.add('catalog', () => metricCatalog(spectra), {
        apply: (c) => (catalog = c),
        fail: report,
      });
    }),
  );

  // The chosen kind's stored values for this map, keyed by (subject, zone).
  let unit = $state(PENDING_UNIT);
  $effect(() =>
    whileCurrent((isCurrent) => {
      zoneEpoch(); // zone-set change: a cell's key is `<map>|<zone_key>`, and zone_key is the
      // zone's POSITION in the active set — a changed set runs this read again under the
      // new keys. The EPOCH drives it, not the subscription's delivery: a write landing with no
      // subscription held (a failed meta read) never reaches the callback, and the
      // first-delivery guard cannot tell that apart from mounting. whileCurrent supersedes an
      // in-flight read.
      if (labelsStale) return; // labels are still the previous set's: HOLD the applied unit (the
      // old set's names over its own numbers) until this epoch's delivery lands and re-runs the
      // effect — issuing here would draw fresh numbers under the previous set's names.
      const name = metricName;
      const map = mapName;
      unit = PENDING_UNIT;
      if (!map) return;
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

  // The map's active zone set: the zones of the radar, in the set's own order. SUBSCRIBED
  // (subscribeActiveZones), never one-shot: a zone-set write that lands while this panel is
  // mounted re-reads the set, because a zone's key is its POSITION in the set — labels and
  // values move together, or one set's names land on another set's numbers.
  let zoneMeta = $state(null);
  // labelsEpoch: the zoneEpoch() the delivered zoneMeta is current for; labelsStale gates the
  // values read above — true only while a write has moved the epoch past the last delivery and
  // zoneMeta still holds rows. With no rows (no map, failed delivery) it is false, so the epoch
  // alone still drives the read: a write nothing subscribed to is still read.
  let labelsEpoch = $state(zoneEpoch());
  const labelsStale = $derived(zoneMeta !== null && labelsEpoch !== zoneEpoch());
  // The delivery sets the labels and their epoch together, so labelsStale falls in the same
  // flush the new set's names land in. The subscription's first delivery (mounting, a fresh
  // map) sets both and, with labelsStale never rising, re-reads nothing.
  $effect(() => {
    const m = mapName;
    zoneMeta = null;
    if (!m) return undefined;
    return subscribeActiveZones(m, (meta) => {
      zoneMeta = meta;
      labelsEpoch = zoneEpoch();
    });
  });

  const format = $derived((catalog.get(metricName) || {}).format || 'int');

  // One zone per entry of the set, in the set's own order: zone_key is the zone's POSITION
  // in it, so the entry's index is its key.
  const zoneRows = $derived.by(() => {
    const places = zoneMeta && Array.isArray(zoneMeta.places) ? zoneMeta.places : [];
    return places.map((p, i) => ({ key: i, label: (p && (p.label || p.name)) || '' }));
  });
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
      <ZonesRadar map={mapName} {zoneMeta} {unit} {subject} {kind} {format} {registryKey} />
    {/if}
  {/if}
</div>
