<script>
  // The Positioning tab's Zones panel (match-zones): the match's ZONES as the
  // subject — the map's active zone set drawn on a radar (ZonesRadar), each
  // zone carrying this match's zone figure for the chosen kind (match_zone_<kind>,
  // or match_zone_all_<kind> when the selector is on all players: the
  // all-players AGGREGATE row is READ from the response, never a sum of the
  // per-player rows — AGENTS "View computation": a view never aggregates).
  //
  // The controls are the ONE shared group (components/HeatControls.svelte —
  // the heatmap card renders the same component), so the two surfaces' groups
  // are visually identical and carry the same options: kind, side at round,
  // team, player, rounds from/to and the floor. They mirror the heatmap's
  // vocabulary exactly (HM-ZONES item 3), including its persistence
  // (viewstate seed/remember) and its Generate machine (item 6): a control
  // change only marks the figures out of date — the read is SERVER-side
  // admitted (GetZoneValues over one HeatmapFilter) and fires only when the
  // user presses Generate, so a heavy read never stalls a navigation.
  //
  // A zone value's dim is "<map>|<zone_key>" (the read's own keying), and zone_key is
  // the zone's position in the map's ACTIVE zone set — the set the match's zone-event
  // linkages were resolved against — so a row's index into that set is its key, and the
  // label is the set's own name for it. A dim the set does not name is dropped, and a
  // zone with no figure shows the dash: never a fabricated name, never a zero.
  //
  // Labels and figures still move together: the set stays SUBSCRIBED, a zone-set
  // write raises `dirty` instead of auto-reading (the epoch is part of the dirty
  // gate), and labelsStale still gates APPLYING a read that was in flight when the
  // write landed — one coherent old-labels/old-figures frame until Regenerate.
  import {
    S, errText, metricCatalog, settledValue, loadThen, whileCurrent,
    subscribeActiveZones, zoneEpoch, listedPlayers, teamNames,
    seed, remember, ZonesRadar, HeatControls, ErrorBanner, readDimUnitAsReady, ZONE_KIND_GROUPS,
    filterKey, teamIdsFor, fetchFilter, zoneDefaults, zoneUnit,
    zoneRegion, heatRegionTakesBBox, ZoneEvents, zoneRasterName,
  } from 'spectra/helpers';

  let { spectra, context } = $props();

  // The controls AND the generated figures are view-local working state
  // (State placement): the process-scoped registry under this match's key, the
  // HeatmapCard record shape — one record holds the controls together with the
  // read they produced, so a restored panel comes back coherent.
  const registryKey = $derived(context.matchId == null ? '' : `match-zones-${context.matchId}`);
  // Deliberate ONE-time init capture (Svelte's state_referenced_locally fix):
  // the combined reseed/write-through effect below owns every later key change.
  const zoneInit = () => ({ ...seed(registryKey, zoneDefaults()), key: registryKey });
  const zoneSeed = zoneInit();

  let kind = $state(zoneSeed.kind);
  let player = $state(zoneSeed.player); // steamId, '' = every player (the aggregate)
  let team = $state(zoneSeed.team); // '' | ct | t — SIDE at the round (the wire key stays `team`)
  let finalTeam = $state(zoneSeed.finalTeam); // '' | ct | t — the TEAM filter, keyed by final side
  let roundFrom = $state(zoneSeed.roundFrom); // <0 = all
  let roundTo = $state(zoneSeed.roundTo); // <0 = all
  let layer = $state(zoneSeed.layer); // the floor index (the pack reports its list below)
  let unit = $state(zoneSeed.unit); // the generated figures (null until Generate)
  let lastKey = $state(zoneSeed.lastKey); // the controls the figures were generated under
  let readEpoch = $state(zoneSeed.readEpoch); // the zone-set epoch the figures were generated under

  // The kind and format the generated figures were READ under: the radar's labels,
  // shape and colours follow these, so they move only on Generate (a live kind
  // change re-labels nothing). The dirty gate and the stale line stay on the live kind.
  let shownKind = $state(zoneSeed.shownKind);
  let shownFormat = $state(zoneSeed.shownFormat);
  // The filter the generated figures were READ under (fetchFilter's wire shape). The zone popup
  // reads this same population, so a control moved after Generate never moves the list.
  let shownFilter = $state(zoneSeed.shownFilter);
  // Combined re-seed + write-through (viewstate.svelte.js), the HeatmapCard pattern: the host's
  // {#if} chain reuses this panel when only the key changes, so a key change applies the NEW
  // key's record (defaults when it has none) and writes nothing. While the key is unchanged,
  // every control and figure change writes through, so a remount restores the same panel.
  // genRun: the Generate run counter (see HeatmapCard): a read that is no longer the latest, or
  // whose key changed while it was out, lands nothing.
  let genRun = 0;
  let zoneLastKey = zoneSeed.key;
  $effect(() => {
    const k = registryKey;
    // Every field is READ before the branch, so this effect tracks the whole record on every
    // run (the restore branch included): a later control change still writes through.
    const snap = { kind, player, team, finalTeam, roundFrom, roundTo, layer, unit, lastKey, readEpoch, shownKind, shownFormat, shownFilter };
    if (k !== zoneLastKey) {
      zoneLastKey = k;
      genRun++;
      loading = false;
      const s = seed(k, zoneDefaults());
      kind = s.kind;
      player = s.player;
      team = s.team;
      finalTeam = s.finalTeam;
      roundFrom = s.roundFrom;
      roundTo = s.roundTo;
      layer = s.layer;
      unit = s.unit;
      lastKey = s.lastKey;
      readEpoch = s.readEpoch;
      shownKind = s.shownKind;
      shownFormat = s.shownFormat;
      shownFilter = s.shownFilter;
      return;
    }
    remember(k, snap);
  });

  const metricName = $derived(player ? `match_zone_${kind}` : `match_zone_all_${kind}`);
  // The read's subject: the picked player, or '' for the aggregate rows.
  const subject = $derived(player);

  // The match's map, the WHOLE scoreboard (the team filter's membership — bots
  // included, exactly the heatmap's roster), the player picker's humans, the
  // rounds and the metric catalog (the figure's format). One load, the
  // Heatmaps panel's own shape (loadThen over one Promise.all).
  let map = $state('');
  let players = $state([]);
  let roster = $state([]);
  let rounds = $state([]);
  let roundScores = $state([]);
  let catalog = $state(new Map());
  const teamLabels = $derived(teamNames({ players }));
  $effect(() =>
    whileCurrent((isCurrent) => {
      const matchId = context.matchId;
      map = '';
      players = [];
      roster = [];
      rounds = [];
      roundScores = [];
      if (matchId == null) return;
      loadThen(
        isCurrent,
        Promise.all([
          settledValue(spectra.stateful.getMatch(matchId)),
          settledValue(spectra.stateful.getScoreboard(matchId, 'match_kills', true)),
          settledValue(spectra.stateful.getRounds(matchId)),
          metricCatalog(spectra),
          readDimUnitAsReady(spectra, 'match_round_score'),
        ]),
        ([m, sb, rs, cat, scores]) => {
          map = (m && m.map) || '';
          roundScores = (scores && scores.rows) || [];
          players = listedPlayers(sb) || [];
          roster = Array.isArray(sb) ? sb : [];
          rounds = rs || [];
          catalog = cat;
        },
        (e) => spectra.report(e),
      );
    }),
  );

  // The metric catalog (the figure's format): an empty Map until it lands.
  const format = $derived((catalog.get(metricName) || {}).format || 'int');

  // A zone click opens the results set (the full-screen list, ZoneEvents) for that zone's events:
  // the zone's box, and the filter the figures were generated under (shownFilter), so the list
  // is the population the clicked figure counts. The rendered kind (shownKind) decides the rows.
  // A row in the popup opens the replay at its tick; the click does not navigate.
  let zoneRequest = $state(null);
  function onZoneRegion(zone, kindNow) {
    if (!context.matchId || !shownFilter || !heatRegionTakesBBox(kindNow)) return;
    const box = zoneRegion(zone);
    if (!box) return;
    zoneRequest = { kind: kindNow, box, filter: { ...shownFilter } };
  }

  // The map's active zone set: the zones of the radar, in the set's own order. SUBSCRIBED
  // (subscribeActiveZones), never one-shot: a zone-set write that lands while this panel is
  // mounted must re-read the set, because a zone's key is its POSITION in the set — labels and
  // figures have to move together, or one set's names land on another set's numbers.
  let zoneMeta = $state(null);
  // labelsEpoch: the zoneEpoch() the delivered zoneMeta is current for. labelsStale is the
  // read-APPLY gate — true only while a write has moved the epoch past the last delivery
  // AND zoneMeta still holds rows (the window in which a fast read would pair the new
  // set's figures with the old set's names). With no rows (no subscription, a failed delivery,
  // no map picked) it is false, so an epoch move is still seen — by the dirty gate below,
  // which reads the epoch directly: a write nothing subscribed to is still out of date.
  let labelsEpoch = $state(zoneEpoch());
  const labelsStale = $derived(zoneMeta !== null && labelsEpoch !== zoneEpoch());
  // The delivery sets the labels and the epoch they are current for, together — so labelsStale
  // falls in the same flush the new set's names land in. The first delivery (mounting, a fresh
  // map) sets both and, with labelsStale never rising, applies nothing.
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

  // The pack's floor list, reported upward by the radar (onLayers): the panel
  // composes the selected floor's z band into the Generate filter from it and
  // clamps a restored index the pack does not have — the panel owns the index,
  // so it must never load the pack itself (loadMapPack never caches).
  let packLayers = $state([]);
  const onPackLayers = (ls) => {
    packLayers = ls;
    if (ls.length && layer >= ls.length) layer = 0;
  };

  // The dirty gate (HeatmapCard's, over the same filterKey): the figures on
  // screen no longer match the controls, OR a zone-set write has moved the
  // epoch past the read that produced them. Either way the numbers on screen
  // are no longer the answer to what is shown, and only Regenerate re-reads.
  const dirty = $derived(
    !!unit &&
      (lastKey !== filterKey(kind, player, team, finalTeam, roundFrom, roundTo, layer) ||
        readEpoch !== zoneEpoch()),
  );

  let loading = $state(false);
  let error = $state('');
  // The radar's canvas (the Save bridge, ZonesRadar's onCanvas): a live element
  // handle, never seeded/remembered — handed over on mount, withdrawn on teardown.
  let radarCanvas = $state(null);
  let radarSettle = null; // the radar's settle: resolves once its tiles on screen are ready
  const onRadarCanvas = (c, settle) => {
    radarCanvas = c;
    radarSettle = settle || null;
  };

  // The generate run: one server-side admitted read (GetZoneValues) fired ONLY
  // from the button, through the frame's tracker — no inline spinner (the same
  // busy rule the heatmap's Generate follows).
  function generateClick() {
    return spectra.track(runGenerate());
  }

  async function runGenerate() {
    if (roundFrom >= 0 && roundTo >= 0 && roundFrom > roundTo) {
      error = S.heatmaps.roundRangeError;
      return;
    }
    const run = ++genRun;
    const runKey = registryKey;
    // The values this read is sent under: lastKey records THESE, never the live controls after the await.
    const sent = { kind, player, team, finalTeam, roundFrom, roundTo };
    loading = true;
    error = '';
    const sel = layer;
    // The epoch this read is ISSUED at: a zone-set write landing while it is in
    // flight moves the keys the rows are admitted under, so the figures may only
    // land while the epoch still stands (the labels gate below is the other half).
    const issued = zoneEpoch();
    const issuedKind = kind;
    const issuedFormat = format;
    const teamIds = teamIdsFor(roster, finalTeam);
    try {
      // The pack's own z band for the selected floor (fetchFilter), the
      // heatmap's wire shape exactly: the same HeatmapFilter fields.
      const filter = fetchFilter({ roundFrom, roundTo, player, team, steamIds: teamIds }, packLayers[sel], sel);
      const rows = await settledValue(spectra.stateful.getZoneValues(context.matchId, kind, filter));
      if (run !== genRun || runKey !== registryKey) return;
      // A zone-set write landed while this read was in flight: HOLD the applied
      // figures (the old set's names over its own numbers is one coherent frame)
      // until its delivery lands — and dirty stays up either way, because the
      // epoch the read was generated under is never the moved one.
      if (!labelsStale && issued === zoneEpoch()) {
        unit = zoneUnit(rows);
        shownKind = issuedKind;
        shownFormat = issuedFormat;
        shownFilter = filter;
        lastKey = filterKey(sent.kind, sent.player, sent.team, sent.finalTeam, sent.roundFrom, sent.roundTo, sel);
        readEpoch = zoneEpoch();
      }
    } catch (e) {
      if (run !== genRun || runKey !== registryKey) return;
      unit = null;
      shownFilter = null;
      lastKey = '';
      readEpoch = 0;
      error = errText(e);
    } finally {
      if (run === genRun) loading = false;
    }
  }

  // Clear: drop the generated figures back to the pre-generate state (the
  // controls stay as they are; no fetch).
  function clearRead() {
    unit = null;
    shownFilter = null;
    lastKey = '';
    readEpoch = 0;
    error = '';
  }

  // Save image: the radar's own canvas (the onCanvas bridge) through the
  // canonical spectra.saveCanvasPNG. A cancelled dialog resolves "" and stays
  // silent; a genuine failure lands in the dismissible error alert above.
  async function saveRadar() {
    if (!radarCanvas) return;
    try {
      await radarSettle?.();
      await spectra.saveCanvasPNG(radarCanvas, zoneRasterName(map));
    } catch (e) {
      error = errText(e);
    }
  }

</script>

<div class="match-zones">
  {#if error}
    <ErrorBanner ondismiss={() => (error = '')} dismissLabel={S.heatmaps.dismissError}>{error}</ErrorBanner>
  {/if}
  {#if !map}
    <p class="muted">{S.heatmaps.zoneMapUnknown}</p>
  {:else}
    <HeatControls
      kindGroups={ZONE_KIND_GROUPS}
      bind:kind
      bind:player
      bind:team
      bind:finalTeam
      bind:roundFrom
      bind:roundTo
      bind:layer
      {players}
      {rounds}
      {roundScores}
      {teamLabels}
      layers={packLayers}
    />
    {#if zoneRows.length === 0}
      <p class="muted">{S.fill(S.heatmaps.zoneSetMissing, { map })}</p>
    {:else}
      <ZonesRadar {map} {zoneMeta} {unit} {subject} kind={shownKind} format={shownFormat} {layer} onLayers={onPackLayers} onCanvas={onRadarCanvas} onRegion={onZoneRegion} />
      <ZoneEvents spectra={spectra} scope={{ kind: 'match', matchId: context.matchId }} request={zoneRequest} />
      <!-- The floating cluster — the heatmap card's own arrangement (Generate
           always, Save image gated on a generated read AND the bridged canvas,
           Clear to its left), with the one status line above the buttons. It is
           rendered HERE, at the panel's root, and not inside the radar's wrap:
           the wrap is capped by --radar-h × aspect, so its bottom-right corner
           is not the panel's (the heatmap card's cluster sits in the card's own
           section for the same reason — style-m3a.css .heat-foot / .heat-view
           section). The render rides the radar's own branch, so the cluster
           exists only while a radar does. -->
      <div class="heat-foot">
        <div class="heat-float">
          {#if dirty}
            <p class="heat-stale muted heat-stale-float" role="status">{S.heatmaps.zoneControlsChanged}</p>
          {/if}
          <div class="heat-float-row">
            {#if unit}
              <button class="btn heat-clear" onclick={clearRead}>{S.heatmaps.clearHeatmap}</button>
            {/if}
            {#if unit && radarCanvas}
              <button class="btn heat-save" onclick={saveRadar}>
                <span class="codicon codicon-save" aria-hidden="true"></span>
                {S.heatmaps.saveImage}
              </button>
            {/if}
            <button class="btn primary heat-generate" disabled={loading} onclick={generateClick}>
              <span class="codicon codicon-play" aria-hidden="true"></span>
              {loading ? S.heatmaps.generating : unit ? S.heatmaps.regenerate : S.heatmaps.generate}
            </button>
          </div>
        </div>
      </div>
    {/if}
  {/if}
</div>
