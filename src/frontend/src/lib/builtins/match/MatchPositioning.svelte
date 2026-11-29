<script>
  import { ProfileLink } from 'spectra/helpers';
  import { namesOf, rosterOf, whileCurrent, S, fmtMetric, sideSwitchesOf, isSteam } from 'spectra/helpers';
  import { readFrameBase, startClass, readDimUnit, dimPres, STATE_WORD, MetricTd, DASH } from 'spectra/helpers';

  // Combat · Positioning (M9, DESIGN 6.11): a per-player table by zone. The rows are the zone labels
  // (the dim of the zone metrics, sorted by name); the columns are the players, grouped by team, and
  // each player has four columns: kills, deaths, K/D and share of events, as the stored zone metrics
  // give them. Every number is a stored match-scope metric partitioned by zone; this panel only
  // orders, groups, formats and labels them, and computes nothing. Best marks are an ordering fact,
  // within one player's column across the zones: the highest stored value for kills, K/D and share,
  // and the lowest for deaths. A tie marks every tied zone. Not built here: the zone colour against
  // the map baseline (a difference of two values, outside the pairwise step) and the density over
  // positions (a view computation over raw rows).
  let { spectra, context, back = '' } = $props();

  const METRICS = [
    { metric: 'match_zone_kills', label: S.match.positionKills, format: 'int', mark: 'higher' },
    { metric: 'match_zone_deaths', label: S.match.positionDeaths, format: 'int', mark: 'lower' },
    { metric: 'match_zone_kd', label: S.match.positionKd, format: 'float2', mark: 'higher' },
    { metric: 'match_zone_share', label: S.match.positionShare, format: 'percent', mark: 'higher' },
  ];
  const SIDE_RANK = { ct: 0, t: 1 };

  let data = $state(null);

  async function load(matchId) {
    if (matchId == null) return null;
    const names = METRICS.map((c) => c.metric);
    const [roster, teamRows, switchRows, ...units] = await Promise.all([
      ...readFrameBase(spectra),
      ...names.map((n) => readDimUnit(spectra, n)),
    ]);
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
    return { switches: sideSwitchesOf(switchRows), groups, players, zones, byMetric };
  }

  $effect(() =>
    whileCurrent((isCurrent) => {
      const matchId = context.matchId;
      spectra.loadThen(isCurrent, load(matchId), (d) => {
        data = d;
      });
    }),
  );

  // The stored value of one (player, zone) cell, when it is fresh; null otherwise.
  // The unit's map is keyed by subject and dim, joined by a \u0001 separator (readDimUnit's key).
  const valueOf = (u, steam, zone) => {
    const key = steam + '\u0001' + zone;
    return u.state === 'fresh' && u.map.has(key) ? u.map.get(key) : null;
  };

  // The best value per (metric, player) column: the highest, or the lowest for deaths, across that
  // player's zones. A column with no stored value has no best.
  const bestByColumn = $derived.by(() => {
    const out = new Map();
    if (!data) return out;
    for (const c of METRICS) {
      const u = data.byMetric.get(c.metric);
      for (const g of data.groups) {
        for (const p of g.players) {
          const vals = data.zones.map((z) => valueOf(u, p.steam, z)).filter((v) => Number.isFinite(v));
          if (vals.length) out.set(c.metric + '\u0001' + p.steam, c.mark === 'lower' ? Math.min(...vals) : Math.max(...vals));
        }
      }
    }
    return out;
  });
  const isBest = (metric, steam, zone) => {
    const best = bestByColumn.get(metric + '\u0001' + steam);
    return best !== undefined && valueOf(data.byMetric.get(metric), steam, zone) === best;
  };

  // A metric header's tooltip: its formula (the catalog's doc, else the metric name), plus the engine's error.
  function headerTitle(metric) {
    const u = data.byMetric.get(metric);
    return (u.doc || metric) + (u.error ? S.builtins.couldntCalculate + u.error : '');
  }
</script>

<div class="comb-sec positioning-view">
  <h2>{S.match.positionHeading}</h2>
  <div class="table-scroll">
    {#if data}
      {#if data.zones.length === 0}
        <p class="muted">{S.match.positionNone}</p>
      {:else}
        <table class="data-table freeze-first positioning-table">
          <thead>
            <tr>
              <th scope="col" rowspan="3">{S.match.positionZone}</th>
              {#each data.groups as g (g.side)}
                <th scope="colgroup" colspan={g.players.length * METRICS.length} class="team-head">{g.name}</th>
              {/each}
            </tr>
            <tr>
              {#each data.groups as g (g.side)}
                {#each g.players as p (p.steam)}
                  {@const cls = startClass(p.side, data.switches)}
                  <th scope="colgroup" colspan={METRICS.length} class="name-cell {cls}">
                    {#if isSteam(p.steam)}
                      <ProfileLink steam={p.steam} name={p.name} nav={spectra.navigate} variant="name-link" cls={cls} />
                    {:else}
                      {p.name}
                    {/if}
                  </th>
                {/each}
              {/each}
            </tr>
            <tr>
              {#each data.groups as g (g.side)}
                {#each g.players as p (p.steam)}
                  {#each METRICS as c (c.metric)}
                    <th scope="col" class="num" title={headerTitle(c.metric)}>{c.label}</th>
                  {/each}
                {/each}
              {/each}
            </tr>
          </thead>
          <tbody>
            {#each data.zones as z (z)}
              <tr>
                <th scope="row">{z}</th>
                {#each data.groups as g (g.side)}
                  {#each g.players as p (p.steam)}
                    {#each METRICS as c (c.metric)}
                      {@const u = data.byMetric.get(c.metric)}
                      {@const best = isBest(c.metric, p.steam, z)}
                      <MetricTd
                        pres={dimPres(u, p.steam, z)}
                        format={(v) => fmtMetric(v, c.format)}
                        words={STATE_WORD}
                        title={u.error || (best ? S.match.scoreBest : '')}
                        cls={best ? 'best' : ''}
                      />
                    {/each}
                  {/each}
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
  .positioning-table th.team-head {
    text-align: center;
    border-bottom: 1px solid var(--border, currentColor);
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
