<script>
  import { ProfileLink } from 'spectra/helpers';
  import { namesOf, rosterOf, whileCurrent, S, fmtMetric, sideSwitchesOf, isSteam } from 'spectra/helpers';
  import { readFrameBase, startClass, readUnit, cellValue, matchPres, STATE_WORD, MetricTd, DASH } from 'spectra/helpers';

  // M11 aim (DESIGN 6.13): one row per player (the match's human roster), grouped by team, with the
  // match-scope aim metrics. Every number is a stored metric; this panel only orders, groups, formats
  // and labels them, and computes nothing. The one approximation notice (DESIGN 4.8, the same text as
  // the Profile's aim panel) is shown once, above the table. Best marks are an ordering fact: the
  // highest stored value, or the lowest where DESIGN 4.8 gives the column a Lower direction (time to
  // damage, time to kill, time to first shot, crosshair placement). Engagements has no favourable
  // direction, so it carries no mark. The counter-strafing column has no metric yet, and the weapon
  // group selector is not built.
  let { spectra, context, back = '' } = $props();

  // format is each metric's own catalog format (the seed rows in schema.sql); a metric read carries no
  // format, so the column names it, as the other Match tables do.
  const COLUMNS = [
    { metric: 'match_aim_engagements', label: S.match.aimEngagements, format: 'int', mark: null },
    { metric: 'match_aim_ttd_ms', label: S.match.aimTtd, format: 'int', mark: 'lower' },
    { metric: 'match_aim_ttk_ms', label: S.match.aimTtk, format: 'int', mark: 'lower' },
    { metric: 'match_aim_ttfs_ms', label: S.match.aimTtfs, format: 'int', mark: 'lower' },
    { metric: 'match_aim_crosshair_median_deg', label: S.match.aimCrosshair, format: 'float1', mark: 'lower' },
    { metric: 'match_aim_spray_accuracy', label: S.match.aimSpray, format: 'percent', mark: 'higher' },
    { metric: 'match_aim_accuracy', label: S.match.aimAccuracy, format: 'percent', mark: 'higher' },
    { metric: 'match_aim_head_accuracy', label: S.match.aimHeadAccuracy, format: 'percent', mark: 'higher' },
  ];
  const SIDE_RANK = { ct: 0, t: 1 };

  let data = $state(null);

  async function load(matchId) {
    if (matchId == null) return null;
    const names = COLUMNS.map((c) => c.metric);
    const [roster, teamRows, switchRows, ...units] = await Promise.all([
      ...readFrameBase(spectra),
      ...names.map((n) => readUnit(spectra, n)),
    ]);
    const byMetric = new Map(names.map((n, i) => [n, units[i]]));
    const players = rosterOf(roster.rows).map((p) => ({ steam: p.steamId, name: p.name, side: p.side }));
    // The rows: CT, then T, then anyone with no side; within a side, by name.
    const rank = (s) => (s in SIDE_RANK ? SIDE_RANK[s] : 2);
    players.sort((a, b) => rank(a.side) - rank(b.side) || (a.name < b.name ? -1 : a.name > b.name ? 1 : 0));
    return {
      switches: sideSwitchesOf(switchRows),
      teams: namesOf(teamRows.rows, rosterOf(roster.rows)),
      players,
      byMetric,
    };
  }

  $effect(() =>
    whileCurrent((isCurrent) => {
      const matchId = context.matchId;
      spectra.loadThen(isCurrent, load(matchId), (d) => {
        data = d;
      });
    }),
  );

  // The best value per marked column: the highest stored value, or the lowest where the column is
  // lower-is-better. A tie marks every tied row.
  const bestByMetric = $derived.by(() => {
    const out = new Map();
    if (!data) return out;
    for (const c of COLUMNS) {
      if (!c.mark) continue;
      const u = data.byMetric.get(c.metric);
      const vals = data.players.map((p) => cellValue(u, p.steam)).filter((v) => Number.isFinite(v));
      if (vals.length) out.set(c.metric, c.mark === 'lower' ? Math.min(...vals) : Math.max(...vals));
    }
    return out;
  });
  const isBest = (metric, steam) => {
    const best = bestByMetric.get(metric);
    return best !== undefined && cellValue(data.byMetric.get(metric), steam) === best;
  };

  // A metric header's tooltip: its formula (the catalog's doc, else the metric name), plus the engine's error.
  function headerTitle(metric) {
    const u = data.byMetric.get(metric);
    return (u.doc || metric) + (u.error ? S.builtins.couldntCalculate + u.error : '');
  }
</script>

<div class="aim-view">
  <h2>{S.match.aimHeading}</h2>
  <p class="muted">{S.profiles.aimApproxNotice}</p>
  <div class="table-scroll">
    {#if data}
      <table class="data-table aim-table">
        <thead>
          <tr>
            <th scope="col">{S.match.colName}</th>
            <th scope="col">{S.match.colTeam}</th>
            {#each COLUMNS as c (c.metric)}
              <th scope="col" class="num" title={headerTitle(c.metric)}>{c.label}</th>
            {/each}
          </tr>
        </thead>
        <tbody>
          {#each data.players as p (p.steam)}
            {@const cls = startClass(p.side, data.switches)}
            <tr>
              <td class="name-cell {cls}">
                {#if isSteam(p.steam)}
                  <ProfileLink steam={p.steam} name={p.name} nav={spectra.navigate} variant="name-link" cls={cls} />
                {:else}
                  {p.name}
                {/if}
              </td>
              <td>
                <span class="chip {cls}">{p.side === 'ct' ? data.teams.ct : p.side === 't' ? data.teams.t : DASH}</span>
              </td>
              {#each COLUMNS as c (c.metric)}
                {@const u = data.byMetric.get(c.metric)}
                {@const best = isBest(c.metric, p.steam)}
                <MetricTd
                  pres={matchPres(u, p.steam)}
                  format={(v) => fmtMetric(v, c.format)}
                  words={STATE_WORD}
                  title={u.error || (best ? S.match.scoreBest : '')}
                  cls={best ? 'best' : ''}
                />
              {/each}
            </tr>
          {/each}
        </tbody>
      </table>
    {/if}
  </div>
</div>

<style>
  .aim-table td.best {
    position: relative;
    padding-right: 1.1rem;
  }
  /* The best-in-column dot: 6 px, at the cell's right edge, not a border (as the Match scoreboard). */
  .aim-table td.best::after {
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
