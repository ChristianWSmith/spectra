<script>
  // The Positioning tab's Zones panel (match-zones): the match's ZONES as the subject —
  // one row per zone of the match's map, one column per player, each cell that player's
  // stored zone metric for the chosen kind (match_zone_<kind>).
  //
  // A zone value's dim is "<map>|<zone_key>" (the metric's own keying), and zone_key is
  // the zone's position in the map's ACTIVE zone set — the set the match's zone-event
  // linkages were resolved against — so a row's index into that set is its key, and the
  // row's label is the set's own name for it. A dim the set does not name is dropped, and
  // a zone with no stored value shows the dash: never a fabricated name, never a zero.
  //
  // Controls mirror the heatmap's (the same kind ids framed for zones, the same player
  // selector). The metrics are whole-match, so there is no round or side filter the data
  // could honour — a control the values cannot answer would only mislead.
  import {
    S, DASH, DataTable, MetricTd, PENDING_UNIT,
    HEAT_CORE_KINDS, HEAT_GRENADE_THROW_KINDS, HEAT_GRENADE_DET_KINDS, heatKindLabel,
    dimPres, readDimUnitAsReady, metricCatalog, fmtMetric, settledValue, errText,
    progressive, whileCurrent, onceReporter, subscribeActiveZones, zoneEpoch, sortedRoster, SQL_ROSTER,
  } from 'spectra/helpers';

  let { spectra, context } = $props();

  // The kind selector's groups: the heatmap's own groups over heatkinds.js's ids.
  const KIND_GROUPS = [
    { label: S.heatmaps.kindOverview, kinds: HEAT_CORE_KINDS },
    { label: S.heatmaps.kindGrenadeThrown, kinds: HEAT_GRENADE_THROW_KINDS },
    { label: S.heatmaps.kindGrenadeDetonation, kinds: HEAT_GRENADE_DET_KINDS },
  ];

  // The controls: the zone kind, and the player whose columns show ('' = every player
  // on the roster, one column each — the values are per player, so nothing is summed here).
  let kind = $state('presence');
  let player = $state('');
  const metricName = $derived(`match_zone_${kind}`);

  // The match's map (the dim's prefix and the zone list's map), the roster (the columns)
  // and the metric catalog (the value format of the chosen metric).
  let map = $state('');
  let roster = $state([]);
  let catalog = $state(new Map());
  $effect(() =>
    whileCurrent((isCurrent) => {
      const matchId = context.matchId;
      map = '';
      roster = [];
      if (matchId == null) return;
      const report = onceReporter(spectra, isCurrent);
      const set = progressive({ isCurrent, errText });
      const rosterSlot = set.add('roster', () => spectra.queryAsReady(SQL_ROSTER), { fail: report });
      set.add('players', (r) => sortedRoster(r.rows), {
        after: rosterSlot,
        apply: (p) => (roster = p),
        fail: report,
      });
      set.add('match', () => settledValue(spectra.stateful.getMatch(matchId)), {
        apply: (m) => (map = (m && m.map) || ''),
        fail: report,
      });
      set.add('catalog', () => metricCatalog(spectra), {
        apply: (c) => (catalog = c),
        fail: report,
      });
    }),
  );

  // The metric catalog (the value format of the chosen metric): an empty Map until it lands.
  const format = $derived((catalog.get(metricName) || {}).format || 'int');
  const fmt = (v) => fmtMetric(v, format);

  // The chosen kind's stored values for this match, keyed by (player, zone). A read that
  // is behind or failed carries its state into every cell (the dot), never a stale number.
  let unit = $state(PENDING_UNIT);
  $effect(() =>
    whileCurrent((isCurrent) => {
      zoneEpoch(); // zone-set change: a cell's key is `<map>|<zone_key>`, and zone_key is the zone's
      // POSITION in the active set — a changed set moves the keys, so this read runs again
      // under the new set's keys. The EPOCH drives it, not the subscription's delivery: a write
      // landing with no subscription held (a failed meta read) never reaches the callback, and
      // the first-delivery guard cannot tell that apart from mounting. whileCurrent supersedes
      // an in-flight read, so two changes in a row never both apply.
      const name = metricName;
      const matchId = context.matchId;
      unit = PENDING_UNIT;
      if (matchId == null) return;
      progressive({ isCurrent, errText }).add('values', () => readDimUnitAsReady(spectra, name), {
        apply: (u) => (unit = u),
        fail: onceReporter(spectra, isCurrent),
      });
    }),
  );

  // The map's active zone set: the rows of the table, in the set's own order. SUBSCRIBED
  // (subscribeActiveZones), never one-shot: a zone-set write that lands while this panel is
  // mounted must re-read the set, because a row's key is its POSITION in the set — labels and
  // values have to move together, or one set's names land on another set's numbers.
  let zoneMeta = $state(null);
  // The delivery only sets the labels: the VALUES read above is driven by zoneEpoch, which moves
  // for every change whether or not a subscription was held, so the two never disagree. The
  // first delivery (mounting, a fresh map) sets the labels and re-reads nothing.
  $effect(() => {
    const m = map;
    zoneMeta = null;
    if (!m) return undefined;
    return subscribeActiveZones(m, (meta) => {
      zoneMeta = meta;
    });
  });

  // One row per zone of the set. zone_key is the zone's POSITION in the set, so the row's
  // index is its key; the label is the set's own name for it (a set entry with neither is
  // drawn as the dash, never as its raw key).
  const zoneRows = $derived.by(() => {
    const places = zoneMeta && Array.isArray(zoneMeta.places) ? zoneMeta.places : [];
    return places.map((p, i) => ({ key: i, label: (p && (p.label || p.name)) || '' }));
  });
  // The columns: the roster's players, or the one the selector picked.
  const columns = $derived(player ? roster.filter((r) => r.steam === player) : roster);
  const dimOf = (row) => `${map}|${row.key}`;
  const cell = (row, steam) => dimPres(unit, steam, dimOf(row));
  const zoneName = (row) => row.label || DASH;
</script>

<div class="match-zones">
  {#if !map}
    <p class="muted">{S.heatmaps.zoneMapUnknown}</p>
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
      <div class="heat-field">
        <label class="field-label" for="zone-player">{S.heatmaps.playerLabel}</label>
        <select class="input" id="zone-player" bind:value={player}>
          <option value="">{S.heatmaps.allPlayers}</option>
          {#each roster as p (p.steam)}
            <option value={p.steam}>{p.name}</option>
          {/each}
        </select>
      </div>
    </div>
    {#if zoneRows.length === 0}
      <p class="muted">{S.fill(S.heatmaps.zoneSetMissing, { map })}</p>
    {:else}
      <DataTable wrapClass="zone-wrap">
        {#snippet thead()}
          <tr>
            <th scope="col">{S.heatmaps.zoneCol}</th>
            {#each columns as c (c.steam)}
              <th scope="col" class="num">{c.name || DASH}</th>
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
