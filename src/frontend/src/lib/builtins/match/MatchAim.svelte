<script>
  import { ProfileLink } from 'spectra/helpers';
  import { namesOf, rosterOf, whileCurrent, S, fmtMetric, sideSwitchesOf, isSteam } from 'spectra/helpers';
  import { readFrameBase, teamClass, readUnit, readDimUnit, dimPres, cellValue, matchPres, STATE_WORD, MetricTd } from 'spectra/helpers';

  // M11 aim (DESIGN 6.13): one row per player (the match's human roster), grouped by team, with the
  // match-scope aim metrics. Every number is a stored metric; this panel only orders, groups, formats
  // and labels them, and computes nothing. The one approximation notice (DESIGN 4.8, the same text as
  // the Profile's aim panel) is shown once, above the table. Best marks are an ordering fact: the
  // highest stored value, or the lowest where DESIGN 4.8 gives the column a Lower direction (time to
  // damage, time to kill, time to first shot, crosshair placement). Engagements has no favourable
  // direction, so it carries no mark. The per-weapon sub-table (M11 Q19) is one row per (weapon, player)
  // with the two per-weapon time columns; its marks are the lowest value per column, as above. The
  // counter-strafing column has no metric yet.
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
  // The per-weapon time columns: match-scope metrics partitioned by weapon (the dim). Each is read
  // with readDimUnit; the rows are the (weapon, player) pairs either column carries.
  const WEAPON_COLUMNS = [
    { metric: 'match_aim_ttd_ms_by_weapon', label: S.match.aimTtd, format: 'int', mark: 'lower' },
    { metric: 'match_aim_ttk_ms_by_weapon', label: S.match.aimTtk, format: 'int', mark: 'lower' },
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
    const weaponUnits = await Promise.all(WEAPON_COLUMNS.map((c) => readDimUnit(spectra, c.metric)));
    const byWeapon = new Map(WEAPON_COLUMNS.map((c, i) => [c.metric, weaponUnits[i]]));
    // The groups: every (weapon, player) pair either column carries, grouped by weapon in name order,
    // then players in roster order.
    const pairs = new Map();
    for (const u of weaponUnits) {
      for (const r of u.rows) {
        if (!r.dim) continue;
        pairs.set(r.dim + '\u0001' + r.subject, { weapon: r.dim, steam: r.subject });
      }
    }
    const order = new Map(players.map((p, i) => [p.steam, i]));
    const sorted = [...pairs.values()].sort((a, b) => {
      if (a.weapon !== b.weapon) return a.weapon < b.weapon ? -1 : 1;
      return (order.get(a.steam) ?? players.length) - (order.get(b.steam) ?? players.length);
    });
    const groups = [];
    for (const row of sorted) {
      const last = groups[groups.length - 1];
      const p = players.find((x) => x.steam === row.steam) || { steam: row.steam, name: row.steam, side: '' };
      if (last && last.weapon === row.weapon) last.rows.push(p);
      else groups.push({ weapon: row.weapon, rows: [p] });
    }
    return {
      switches: sideSwitchesOf(switchRows),
      teams: namesOf(teamRows.rows, rosterOf(roster.rows)),
      players,
      byMetric,
      byWeapon,
      groups,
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

  // The per-weapon columns' best marks, over every (weapon, player) row of each column (a tie marks
  // every tied row), as the Combat weapons table marks its columns.
  const bestByWeapon = $derived.by(() => {
    const out = new Map();
    if (!data) return out;
    for (const c of WEAPON_COLUMNS) {
      const u = data.byWeapon.get(c.metric);
      const vals = [...u.map.values()].filter((v) => Number.isFinite(v));
      if (u.state === 'fresh' && vals.length) out.set(c.metric, c.mark === 'lower' ? Math.min(...vals) : Math.max(...vals));
    }
    return out;
  });
  const isBestWeapon = (metric, weapon, steam) => {
    const best = bestByWeapon.get(metric);
    return best !== undefined && data.byWeapon.get(metric).map.get(steam + '\u0001' + weapon) === best;
  };

  // A metric header's tooltip: its formula (the catalog's doc, else the metric name), plus the engine's error.
  function headerTitle(metric, u = data.byMetric.get(metric)) {
    return (u.doc || metric) + (u.error ? S.builtins.couldntCalculate + u.error : '');
  }

  // The team name of a side, or a dash for a player with no side.
  // The team blocks (CT, T, no side) of a row list, each named by its team in a header row. The rows
  // arrive in that order already, so the blocks keep the table's sort.
  const TEAM_SIDES = ['ct', 't'];
  const teamBlocks = (rows) =>
    [...TEAM_SIDES, ''].map((side) => ({
      side,
      rows: rows.filter((p) => (side === '' ? !TEAM_SIDES.includes(p.side) : p.side === side)),
    })).filter((b) => b.rows.length > 0);
  const headOf = (side) => (side === 'ct' ? data.teams.ct : side === 't' ? data.teams.t : S.match.rosterOther);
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
            {#each COLUMNS as c (c.metric)}
              <th scope="col" class="num" title={headerTitle(c.metric)}>{c.label}</th>
            {/each}
          </tr>
        </thead>
        {#each teamBlocks(data.players) as b (b.side)}
          <tbody class="team-block">
            <tr class="team-head">
              <th class={teamClass(b.side)} colspan={COLUMNS.length + 1} scope="colgroup">{headOf(b.side)}</th>
            </tr>
            {#each b.rows as p (p.steam)}
              {@const cls = teamClass(p.side)}
              <tr>
                <td class="name-cell {cls}">
                  {#if isSteam(p.steam)}
                    <ProfileLink steam={p.steam} name={p.name} nav={spectra.navigate} variant="name-link" cls={cls} />
                  {:else}
                    {p.name}
                  {/if}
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
        {/each}
      </table>
      {#if data.groups.length === 0}
        <p class="muted">{S.match.aimNoWeapons}</p>
      {:else}
        <h3>{S.match.aimWeaponHeading}</h3>
        <table class="data-table freeze-first aim-weapon-table">
          <thead>
            <tr>
              <th scope="col">{S.match.colName}</th>
              {#each WEAPON_COLUMNS as c (c.metric)}
                <th scope="col" class="num" title={headerTitle(c.metric, data.byWeapon.get(c.metric))}>{c.label}</th>
              {/each}
            </tr>
          </thead>
          <tbody>
            {#each data.groups as g (g.weapon)}
              <tr class="weapon-head">
                <th colspan={1 + WEAPON_COLUMNS.length} scope="rowgroup">{g.weapon}</th>
              </tr>
              {#each teamBlocks(g.rows) as b (b.side)}
                <tr class="team-head">
                  <th class={teamClass(b.side)} colspan={1 + WEAPON_COLUMNS.length} scope="colgroup">{headOf(b.side)}</th>
                </tr>
                {#each b.rows as p (p.steam)}
                  {@const cls = teamClass(p.side)}
                  <tr>
                    <td class="name-cell {cls}">
                      {#if isSteam(p.steam)}
                        <ProfileLink steam={p.steam} name={p.name} nav={spectra.navigate} variant="name-link" cls={cls} />
                      {:else}
                        {p.name}
                      {/if}
                    </td>
                    {#each WEAPON_COLUMNS as c (c.metric)}
                      {@const u = data.byWeapon.get(c.metric)}
                      {@const best = isBestWeapon(c.metric, g.weapon, p.steam)}
                      <MetricTd
                        pres={dimPres(u, p.steam, g.weapon)}
                        format={(v) => fmtMetric(v, c.format)}
                        words={STATE_WORD}
                        title={u.error || (best ? S.match.scoreBest : '')}
                        cls={best ? 'best' : ''}
                      />
                    {/each}
                  </tr>
                {/each}
              {/each}
            {/each}
          </tbody>
        </table>
      {/if}
    {/if}
  </div>
</div>

<style>
  .aim-table td.best,
  .aim-weapon-table td.best {
    position: relative;
    padding-right: 1.1rem;
  }
  .aim-table tr.team-head th,
  .aim-weapon-table tr.team-head th {
    text-align: left;
    font-weight: 600;
  }
  .aim-weapon-table tr.weapon-head th {
    text-align: left;
    border-top: 1px solid var(--border, currentColor);
  }
  /* The best-in-column dot: 6 px, at the cell's right edge, not a border (as the Match scoreboard). */
  .aim-table td.best::after,
  .aim-weapon-table td.best::after {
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
