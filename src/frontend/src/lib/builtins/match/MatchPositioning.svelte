<script>
  import { namesOf, rosterOf, whileCurrent, S, fmtMetric, getMatch, loadMapPack, HeatmapLayer, readFrameBase, readDimUnit, dimPres, STATE_WORD, MetricTd, DASH, zoneOutlines, teamClass } from 'spectra/helpers';

  // Combat · Positioning (M9, DESIGN 6.11; MA-01 redesign, R16 approach A): the radar of the match's
  // map with each zone's outline drawn over it (HeatmapLayer's zone layer), and a summary table of the
  // chosen player's zone values. The viewing controls pick the player (every player's values are one
  // choice away), the metric shown on the zone outlines, and the floor on a multi-floor map. The
  // numbers are the stored match-scope zone metrics (match_zone_kills, _deaths, _kd, _share), partitioned
  // by zone; this view only orders, formats, tints and labels them and computes nothing. Best marks are
  // an ordering fact within the chosen player's column across the zones: the highest for kills, K/D and
  // share, the lowest for deaths; a tie marks every tied zone. The tint is the value's share of that
  // player's largest value for the metric, so it is a shading, not a score. Not built here: the zone
  // colour against the map baseline (a difference of two values, outside the pairwise step) and the
  // density over positions (a view computation over raw rows).
  let { spectra, context, back = '' } = $props();

  const METRICS = [
    { metric: 'match_zone_kills', label: S.match.positionKills, format: 'int', mark: 'higher' },
    { metric: 'match_zone_deaths', label: S.match.positionDeaths, format: 'int', mark: 'lower' },
    { metric: 'match_zone_kd', label: S.match.positionKd, format: 'float2', mark: 'higher' },
    { metric: 'match_zone_share', label: S.match.positionShare, format: 'percent', mark: 'higher' },
  ];
  const SIDE_RANK = { ct: 0, t: 1 };

  let data = $state(null);
  // Viewing controls (transient: they reset when the match changes).
  let steam = $state(''); // the chosen player's steamId; '' = the first player
  let metric = $state(METRICS[0].metric); // the metric the zone outlines show
  let floor = $state(0); // the pack's floor (layer) index

  async function load(matchId) {
    if (matchId == null) return null;
    const names = METRICS.map((c) => c.metric);
    const [roster, teamRows, , match, ...units] = await Promise.all([
      ...readFrameBase(spectra),
      Promise.resolve().then(() => getMatch(matchId)).catch(() => null),
      ...names.map((n) => readDimUnit(spectra, n)),
    ]);
    const map = (match && match.map) || '';
    const pack = map ? await loadMapPack(map).catch(() => null) : null;
    const byMetric = new Map(names.map((n, i) => [n, units[i]]));
    const players = rosterOf(roster.rows).map((p) => ({ steam: p.steamId, name: p.name, side: p.side }));
    // The players: CT, then T, then anyone with no side; within a side, by name.
    const rank = (s) => (s in SIDE_RANK ? SIDE_RANK[s] : 2);
    players.sort((a, b) => rank(a.side) - rank(b.side) || (a.name < b.name ? -1 : a.name > b.name ? 1 : 0));
    // The team groups, in the same order, each with its players (a group with no player is left out).
    const teams = namesOf(teamRows.rows, rosterOf(roster.rows));
    const groups = [];
    for (const side of ['ct', 't', '']) {
      const members = players.filter((p) => (side === '' ? !(p.side in SIDE_RANK) : p.side === side));
      if (members.length) groups.push({ side, name: side === 'ct' ? teams.ct : side === 't' ? teams.t : DASH, players: members });
    }
    // The zone rows: every zone label any zone metric carries, in name order.
    const zones = [...new Set(units.flatMap((u) => u.rows.map((r) => r.dim)).filter(Boolean))].sort((a, b) =>
      a < b ? -1 : a > b ? 1 : 0,
    );
    return { map, pack, groups, players, zones, byMetric };
  }

  $effect(() =>
    whileCurrent((isCurrent) => {
      const matchId = context.matchId;
      spectra.loadThen(isCurrent, load(matchId), (d) => {
        data = d;
      });
    }),
  );

  // The player on view: the chosen one, else the first in the roster order.
  const sel = $derived.by(() => {
    if (!data || !data.players.length) return null;
    return data.players.find((p) => p.steam === steam) || data.players[0];
  });

  // The floors of a multi-floor pack (the same reader as the heatmap's: pack.transform.layers).
  const layers = $derived(data && data.pack && data.pack.transform && Array.isArray(data.pack.transform.layers) ? data.pack.transform.layers : []);
  const showFloors = $derived(layers.length >= 2);
  const floorIndex = $derived(floor < layers.length ? floor : 0);

  // The zone notes: the pack's zone geometry state (zonefootprint.js), stated, never invented.
  const zoneInfo = $derived(data ? zoneOutlines(data.pack && data.pack.meta) : null);
  const zoneNote = $derived.by(() => {
    if (!data) return '';
    if (!data.pack) return S.match.positionNoPack;
    if (zoneInfo.status === 'reextract') return S.fill(S.match.positionZonesReextract, { map: data.map });
    if (zoneInfo.status === 'missing') return S.fill(S.match.positionZonesMissing, { map: data.map });
    return '';
  });

  // The stored value of one (player, zone) cell, when it is fresh; null otherwise.
  // The unit's map is keyed by subject and dim, joined by a \u0001 separator (readDimUnit's key).
  const valueOf = (u, steam, zone) => {
    const key = steam + '\u0001' + zone;
    return u.state === 'fresh' && u.map.has(key) ? u.map.get(key) : null;
  };

  // The best value per metric across the chosen player's zones (highest, or lowest for deaths).
  const bestByMetric = $derived.by(() => {
    const out = new Map();
    if (!data || !sel) return out;
    for (const c of METRICS) {
      const u = data.byMetric.get(c.metric);
      const vals = data.zones.map((z) => valueOf(u, sel.steam, z)).filter((v) => Number.isFinite(v));
      if (vals.length) out.set(c.metric, c.mark === 'lower' ? Math.min(...vals) : Math.max(...vals));
    }
    return out;
  });
  const isBest = (m, zone) => {
    const best = bestByMetric.get(m);
    return best !== undefined && valueOf(data.byMetric.get(m), sel.steam, zone) === best;
  };

  // The zone outlines' value for the chosen player and metric: the tint is the share of that player's
  // largest value, and the label carries the formatted value. A zone with no stored value gets no mark.
  const zoneMark = $derived.by(() => {
    if (!data || !sel) return null;
    const c = METRICS.find((m) => m.metric === metric);
    const u = data.byMetric.get(metric);
    const top = data.zones.reduce((acc, z) => {
      const v = valueOf(u, sel.steam, z);
      return Number.isFinite(v) && v > acc ? v : acc;
    }, 0);
    return (label) => {
      const v = valueOf(u, sel.steam, label);
      if (!Number.isFinite(v)) return null;
      return { t: top > 0 ? Math.max(0, v) / top : 0, text: fmtMetric(v, c.format) };
    };
  });

  // A metric header's tooltip: its formula (the catalog's doc, else the metric name), plus the engine's error.
  function headerTitle(m) {
    const u = data.byMetric.get(m);
    return (u.doc || m) + (u.error ? S.builtins.couldntCalculate + u.error : '');
  }
</script>

<div class="comb-sec positioning-view">
  <h2>{S.match.positionHeading}</h2>
  {#if data && sel}
    <div class="pos-controls">
      <div class="pos-field">
        <label class="field-label" for="pos-player">{S.match.positionPlayer}</label>
        <select class="input" id="pos-player" bind:value={steam}>
          {#each data.groups as g (g.side)}
            <optgroup label={g.name} class={teamClass(g.side)}>
              {#each g.players as p (p.steam)}
                <option value={p.steam}>{p.name}</option>
              {/each}
            </optgroup>
          {/each}
        </select>
      </div>
      {#if showFloors}
        <div class="pos-field">
          <label class="field-label" for="pos-floor">{S.match.positionFloor}</label>
          <select class="input" id="pos-floor" bind:value={floor}>
            {#each layers as l, i (i)}
              <option value={i}>{l.name || l.id}</option>
            {/each}
          </select>
        </div>
      {/if}
      <div class="comb-kinds" role="group" aria-label={S.match.positionMetric}>
        {#each METRICS as c (c.metric)}
          <button
            type="button"
            class="btn small comb-kind"
            class:active={metric === c.metric}
            aria-pressed={metric === c.metric}
            onclick={() => (metric = c.metric)}
          >
            {c.label}
          </button>
        {/each}
      </div>
    </div>
  {/if}

  <HeatmapLayer
    map={data ? data.map : ''}
    pack={data ? data.pack : null}
    layer={floorIndex}
    gridLayer={floorIndex}
    kind="presence"
    showZones={true}
    {zoneMark}
  />
  {#if zoneNote}
    <p class="muted" role="status">{zoneNote}</p>
  {/if}

  <div class="table-scroll">
    {#if data}
      {#if data.zones.length === 0}
        <p class="muted">{S.match.positionNone}</p>
      {:else if sel}
        <h3 class="pos-summary-head">{S.match.positionSummary}: {sel.name}</h3>
        <table class="data-table freeze-first positioning-table">
          <thead>
            <tr>
              <th scope="col">{S.match.positionZone}</th>
              {#each METRICS as c (c.metric)}
                <th scope="col" class="num" title={headerTitle(c.metric)}>{c.label}</th>
              {/each}
            </tr>
          </thead>
          <tbody>
            {#each data.zones as z (z)}
              <tr>
                <th scope="row">{z}</th>
                {#each METRICS as c (c.metric)}
                  {@const u = data.byMetric.get(c.metric)}
                  <MetricTd
                    pres={dimPres(u, sel.steam, z)}
                    format={(v) => fmtMetric(v, c.format)}
                    words={STATE_WORD}
                    title={u.error || (isBest(c.metric, z) ? S.match.scoreBest : '')}
                    cls={isBest(c.metric, z) ? 'best' : ''}
                  />
                {/each}
              </tr>
            {/each}
          </tbody>
        </table>
      {/if}
    {/if}
  </div>
</div>

<style>
  .pos-controls {
    display: flex;
    flex-wrap: wrap;
    gap: 0.75rem;
    align-items: flex-end;
    margin-bottom: 0.5rem;
  }
  .pos-field {
    display: flex;
    flex-direction: column;
    gap: 0.2rem;
  }
  .pos-summary-head {
    margin: 0.75rem 0 0.25rem;
  }
  .positioning-table :global(td.best) {
    position: relative;
    padding-right: 1.1rem;
  }
  /* The best-in-column dot: 6 px, at the cell's right edge, not a border (as the Match scoreboard). */
  .positioning-table :global(td.best)::after {
    content: '';
    position: absolute;
    right: 0.35rem;
    top: 50%;
    width: 6px;
    height: 6px;
    margin-top: -3px;
    border-radius: 50%;
    background: var(--accent);
  }
</style>
