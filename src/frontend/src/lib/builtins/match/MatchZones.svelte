<script>
  // The Positioning tab's Zones panel (match-zones): the match's ZONES as the
  // subject — the map's active zone set drawn on a radar (ZonesRadar), each
  // zone carrying this match's stored zone figure for the chosen kind
  // (match_zone_<kind>, or match_zone_all_<kind> when the selector is on all
  // players: the all-players AGGREGATE metric is read, never a sum of the
  // per-player rows — AGENTS "View computation": a view never aggregates).
  //
  // A zone value's dim is "<map>|<zone_key>" (the metric's own keying), and zone_key is
  // the zone's position in the map's ACTIVE zone set — the set the match's zone-event
  // linkages were resolved against — so a row's index into that set is its key, and the
  // label is the set's own name for it. A dim the set does not name is dropped, and
  // a zone with no stored value shows the dash: never a fabricated name, never a zero.
  //
  // Controls mirror the heatmap's (the same kind ids framed for zones, the same player
  // selector; ZonesRadar carries the floor selector). The metrics are whole-match, so
  // there is no round or side filter the data could honour — a control the values
  // could not answer would only mislead.
  import {
    S, PENDING_UNIT,
    HEAT_CORE_KINDS, HEAT_GRENADE_THROW_KINDS, HEAT_GRENADE_DET_KINDS, heatKindLabel,
    readDimUnitAsReady, metricCatalog, settledValue, errText,
    progressive, whileCurrent, onceReporter, subscribeActiveZones, zoneEpoch, sortedRoster,
    SQL_ROSTER, ZonesRadar,
  } from 'spectra/helpers';

  let { spectra, context } = $props();

  // The kind selector's groups: the heatmap's own groups over heatkinds.js's ids.
  const KIND_GROUPS = [
    { label: S.heatmaps.kindOverview, kinds: HEAT_CORE_KINDS },
    { label: S.heatmaps.kindGrenadeThrown, kinds: HEAT_GRENADE_THROW_KINDS },
    { label: S.heatmaps.kindGrenadeDetonation, kinds: HEAT_GRENADE_DET_KINDS },
  ];

  // The controls: the zone kind, and the player whose figure shows ('' = every
  // player on the roster, one figure — read from the all-players AGGREGATE
  // metric, the sum of the columns a player pick would have shown).
  let kind = $state('presence');
  let player = $state('');
  const metricName = $derived(player ? `match_zone_${kind}` : `match_zone_all_${kind}`);
  // The read's subject: the picked player, or '' for the aggregate rows.
  const subject = $derived(player);
  // The floor pick's viewstate key (ZonesRadar): this match's own record.
  const registryKey = $derived(context.matchId == null ? '' : `match-zones-${context.matchId}`);

  // The match's map (the dim's prefix and the zone list's map), the roster (the
  // player selector) and the metric catalog (the value format of the chosen metric).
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
      if (labelsStale) return; // labels are still the previous set's: HOLD the applied unit — the
      // old set's names over its own numbers is one coherent frame — until the delivery for this
      // epoch lands (it moves labelsStale back and re-runs this effect). Issuing here would draw
      // fresh numbers under the previous set's names for as long as the meta read takes.
      const name = metricName;
      const matchId = context.matchId;
      unit = PENDING_UNIT;
      if (matchId == null) return;
      progressive({ isCurrent, errText }).add('values', () => readDimUnitAsReady(spectra, name), {
        apply: (u) => {
          // The same gate at APPLY time: a read issued before the write settles between the
          // epoch's move and this effect's re-run, while isCurrent still holds — dropping it
          // costs nothing, because the epoch (or the delivery) re-runs this effect anyway.
          if (!labelsStale) unit = u;
        },
        fail: onceReporter(spectra, isCurrent),
      });
    }),
  );

  // The map's active zone set: the zones of the radar, in the set's own order. SUBSCRIBED
  // (subscribeActiveZones), never one-shot: a zone-set write that lands while this panel is
  // mounted must re-read the set, because a zone's key is its POSITION in the set — labels and
  // values have to move together, or one set's names land on another set's numbers.
  let zoneMeta = $state(null);
  // labelsEpoch: the zoneEpoch() the delivered zoneMeta is current for. labelsStale is the
  // values read's gate — true only while a write has moved the epoch past the last delivery
  // AND zoneMeta still holds rows (the window in which a fast values read would pair the new
  // set's numbers with the old set's names). With no rows (no subscription, a failed delivery,
  // no map picked) it is false, so the epoch alone still drives the read: a write nothing
  // subscribed to is still read — the gate never re-introduces a missed unsubscribed write.
  let labelsEpoch = $state(zoneEpoch());
  const labelsStale = $derived(zoneMeta !== null && labelsEpoch !== zoneEpoch());
  // The delivery sets the labels and the epoch they are current for, together — so labelsStale
  // falls in the same flush the new set's names land in, and the values effect above re-runs
  // under the new set's keys. The first delivery (mounting, a fresh map) sets both and, with
  // labelsStale never rising, re-reads nothing.
  $effect(() => {
    const m = map;
    zoneMeta = null;
    if (!m) return undefined;
    return subscribeActiveZones(m, (meta) => {
      zoneMeta = meta;
      labelsEpoch = zoneEpoch();
    });
  });

  // One zone per entry of the set. zone_key is the zone's POSITION in the set, so the entry's
  // index is its key; the label is the set's own name for it (a set entry with neither is
  // drawn as the dash, never as its raw key). The radar draws these; the empty set is the
  // one state where there is nothing to draw at all.
  const zoneRows = $derived.by(() => {
    const places = zoneMeta && Array.isArray(zoneMeta.places) ? zoneMeta.places : [];
    return places.map((p, i) => ({ key: i, label: (p && (p.label || p.name)) || '' }));
  });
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
      <ZonesRadar {map} {zoneMeta} {unit} {subject} {kind} {format} {registryKey} />
    {/if}
  {/if}
</div>
