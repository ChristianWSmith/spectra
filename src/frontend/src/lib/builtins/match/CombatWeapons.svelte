<script>
  import { ProfileLink } from 'spectra/helpers';
  import { namesOf, rosterOf, whileCurrent, S, fmtMetric, sideSwitchesOf, isSteam } from 'spectra/helpers';
  import { readFrameBase, teamClass, readDimUnit, dimPres, STATE_WORD, MetricTd } from 'spectra/helpers';

  // Combat · Weapons (M10, DESIGN 6.12). One group per weapon (the weapon dim), with one row per
  // player who has a stored value for it under the group. Every number is a stored match-scope
  // metric partitioned by weapon; this panel only orders, groups, formats and labels them. Each
  // weapon's group header carries its name and no total: there is no stored weapon-total metric,
  // so the view sums nothing. Best marks are an ordering fact: the highest stored value in each
  // column, across every row, and a tie marks every tied row.
  let { spectra, context, back = '' } = $props();

  const COLUMNS = [
    { metric: 'match_weapon_kills', label: S.combat.thWeaponKills, format: 'int' },
    { metric: 'match_weapon_headshots', label: S.combat.thWeaponHeadshots, format: 'int' },
    { metric: 'match_weapon_damage', label: S.combat.thWeaponDamage, format: 'int' },
    { metric: 'match_weapon_shots', label: S.combat.thWeaponShots, format: 'int' },
    { metric: 'match_weapon_hits', label: S.combat.thWeaponHits, format: 'int' },
    { metric: 'match_weapon_accuracy', label: S.combat.thWeaponAccuracy, format: 'percent' },
    { metric: 'match_weapon_hs_pct', label: S.combat.thWeaponHsPct, format: 'percent' },
    { metric: 'match_weapon_dpr', label: S.combat.thWeaponDpr, format: 'float1' },
  ];
  const SIDE_RANK = { ct: 0, t: 1 };

  let data = $state(null);

  async function load(matchId) {
    if (matchId == null) return null;
    const names = COLUMNS.map((c) => c.metric);
    const [roster, teamRows, switchRows, ...units] = await Promise.all([
      ...readFrameBase(spectra),
      ...names.map((n) => readDimUnit(spectra, n)),
    ]);
    const byMetric = new Map(names.map((n, i) => [n, units[i]]));
    const players = rosterOf(roster.rows).map((p) => ({ steam: p.steamId, name: p.name, side: p.side }));
    // The players: CT, then T, then anyone with no side; within a side, by name.
    const rank = (s) => (s in SIDE_RANK ? SIDE_RANK[s] : 2);
    players.sort((a, b) => rank(a.side) - rank(b.side) || (a.name < b.name ? -1 : a.name > b.name ? 1 : 0));
    const byName = new Map(players.map((p) => [p.steam, p]));
    // The groups: every (weapon, player) pair any column carries, grouped by weapon in name
    // order, then players in roster order.
    const pairs = new Map();
    for (const u of units) {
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
      const p = byName.get(row.steam) || { steam: row.steam, name: row.steam, side: '' };
      if (last && last.weapon === row.weapon) last.rows.push(p);
      else groups.push({ weapon: row.weapon, rows: [p] });
    }
    return {
      switches: sideSwitchesOf(switchRows),
      teams: namesOf(teamRows.rows, rosterOf(roster.rows)),
      groups,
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

  // The best value per column: the highest fresh stored value across the rows. A tie marks every tied row.
  const bestByMetric = $derived.by(() => {
    const out = new Map();
    if (!data) return out;
    for (const c of COLUMNS) {
      const u = data.byMetric.get(c.metric);
      const vals = [...u.map.entries()].filter(([, v]) => Number.isFinite(v)).map(([, v]) => v);
      if (u.state === 'fresh' && vals.length) out.set(c.metric, Math.max(...vals));
    }
    return out;
  });
  // A cell is the best when its stored value is the column's highest. The unit's map is keyed by
  // subject and dim, the same key readDimUnit writes (subject, then a \u0001 separator, then dim).
  const isBest = (metric, weapon, steam) => {
    const best = bestByMetric.get(metric);
    const u = data.byMetric.get(metric);
    return best !== undefined && u.map.get(steam + '\u0001' + weapon) === best;
  };

  // A metric header's tooltip: its formula (the catalog's doc, else the metric name), plus the engine's error.
  function headerTitle(metric) {
    const u = data.byMetric.get(metric);
    return (u.doc || metric) + (u.error ? S.builtins.couldntCalculate + u.error : '');
  }

  // The team name of a side, or a dash for a player with no side.
  // The team blocks (CT, T, no side) of a weapon's rows, each named by its team in a header row. The
  // rows arrive in that order already, so the blocks keep the table's sort.
  const TEAM_SIDES = ['ct', 't'];
  const teamBlocks = (rows) =>
    [...TEAM_SIDES, ''].map((side) => ({
      side,
      rows: rows.filter((p) => (side === '' ? !TEAM_SIDES.includes(p.side) : p.side === side)),
    })).filter((b) => b.rows.length > 0);
  const headOf = (side) => (side === 'ct' ? data.teams.ct : side === 't' ? data.teams.t : S.match.rosterOther);
</script>

<div class="comb-sec">
  <h2>{S.combat.weaponsHeading}</h2>
  <div class="table-scroll">
    {#if data}
      {#if data.groups.length === 0}
        <p class="muted">{S.combat.noWeapons}</p>
      {:else}
        <table class="data-table freeze-first weapons-table">
          <thead>
            <tr>
              <th scope="col">{S.match.colName}</th>
              {#each COLUMNS as c (c.metric)}
                <th scope="col" class="num" title={headerTitle(c.metric)}>{c.label}</th>
              {/each}
            </tr>
          </thead>
          <tbody>
            {#each data.groups as g (g.weapon)}
              <tr class="weapon-head">
                <th colspan={1 + COLUMNS.length} scope="rowgroup">{g.weapon}</th>
              </tr>
              {#each teamBlocks(g.rows) as b (b.side)}
                <tr class="team-head">
                  <th class={teamClass(b.side)} colspan={1 + COLUMNS.length} scope="colgroup">{headOf(b.side)}</th>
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
                      {@const best = isBest(c.metric, g.weapon, p.steam)}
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
  .weapons-table tr.team-head th {
    text-align: left;
    font-weight: 600;
  }
  .weapons-table tr.weapon-head th {
    text-align: left;
    border-top: 1px solid var(--border, currentColor);
  }
  .weapons-table td.best {
    position: relative;
    padding-right: 1.1rem;
  }
  /* The best-in-column dot: 6 px, at the cell's right edge, not a border (as the Match scoreboard). */
  .weapons-table td.best::after {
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
