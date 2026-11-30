<script>
  import { ProfileLink } from 'spectra/helpers';
  import { namesOf, rosterOf, whileCurrent, S, fmtMetric, sideSwitchesOf, isSteam, groupWeapons, weaponTypeLabel } from 'spectra/helpers';
  import { readFrameBase, teamClass, readUnit, readDimUnit, dimPres, cellValue, matchPres, STATE_WORD, MetricTd } from 'spectra/helpers';

  // M11 aim (DESIGN 6.13), in two sub-tabs (CR-090): Encounters, the player aim table (one row per player,
  // grouped by team, with the match-scope aim metrics); and Weapons, the per-weapon time table. Every number
  // is a stored metric; this panel only orders, groups, formats and labels them, and computes nothing. The
  // one approximation notice (DESIGN 4.8, the same text as the Profile's aim panel) is shown once, above the
  // content. Best marks are an ordering fact: the highest stored value, or the lowest where DESIGN 4.8 gives
  // the column a Lower direction (time to damage, time to kill, time to first shot, crosshair placement).
  // Engagements has no favourable direction, so it carries no mark. The Weapons sub-table is grouped by
  // team, then player (R-WEAP): each player line is an expandable summary (a native disclosure) whose value
  // cells are the player's existing match-scope time metrics, and whose expansion lists that player's
  // weapons grouped by weapon type and sorted by kills, grenades left out (CR-081, groupWeapons). Its marks
  // are the lowest value per column within each weapon. The counter-strafing column has no metric yet.
  //
  // `sub` is the sub-tab picked in MatchTabs: 'encounters' (the default) or 'weapons'.
  let { spectra, context, back = '', sub = 'encounters' } = $props();

  // format is each metric's own catalog format (the seed rows in schema.sql); a metric read carries no
  // format, so the column names it, as the other Match tables do. `label` is the full name (the tooltip and
  // the accessible name); `short` is the visible heading (CR-091).
  const COLUMNS = [
    { metric: 'match_aim_engagements', label: S.match.aimEngagements, short: S.match.aimEngagements, format: 'int', mark: null },
    { metric: 'match_aim_ttd_ms', label: S.match.aimTtd, short: S.match.aimTtdShort, format: 'int', mark: 'lower' },
    { metric: 'match_aim_ttk_ms', label: S.match.aimTtk, short: S.match.aimTtkShort, format: 'int', mark: 'lower' },
    { metric: 'match_aim_ttfs_ms', label: S.match.aimTtfs, short: S.match.aimTtfsShort, format: 'int', mark: 'lower' },
    { metric: 'match_aim_crosshair_median_deg', label: S.match.aimCrosshair, short: S.match.aimCrosshairShort, format: 'float1', mark: 'lower' },
    { metric: 'match_aim_spray_accuracy', label: S.match.aimSpray, short: S.match.aimSpray, format: 'percent', mark: 'higher' },
    { metric: 'match_aim_accuracy', label: S.match.aimAccuracy, short: S.match.aimAccuracy, format: 'percent', mark: 'higher' },
    { metric: 'match_aim_head_accuracy', label: S.match.aimHeadAccuracy, short: S.match.aimHeadAccuracy, format: 'percent', mark: 'higher' },
  ];
  // The per-weapon time columns: match-scope metrics partitioned by weapon (the dim). Each is read
  // with readDimUnit. The summary value of a player's line is the player's existing match-scope metric
  // of the same measure (summary), read from the main table; no per-weapon total is computed.
  const WEAPON_COLUMNS = [
    { metric: 'match_aim_ttd_ms_by_weapon', summary: 'match_aim_ttd_ms', label: S.match.aimTtd, short: S.match.aimTtdShort, format: 'int', mark: 'lower' },
    { metric: 'match_aim_ttk_ms_by_weapon', summary: 'match_aim_ttk_ms', label: S.match.aimTtk, short: S.match.aimTtkShort, format: 'int', mark: 'lower' },
  ];
  const SIDE_RANK = { ct: 0, t: 1 };

  let data = $state(null);
  // The open state of each player's weapon disclosure, keyed by steam id.
  let open = $state({});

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
    // The stored kills per weapon: the sort key of each player's weapon groups (CR-081). Not a column.
    const killsByWeapon = await readDimUnit(spectra, 'match_weapon_kills');
    // Each player's weapons: every weapon either column carries for that player, in name order.
    const weaponsOf = new Map();
    for (const u of weaponUnits) {
      for (const r of u.rows) {
        if (!r.dim) continue;
        if (!weaponsOf.has(r.subject)) weaponsOf.set(r.subject, new Set());
        weaponsOf.get(r.subject).add(r.dim);
      }
    }
    // Rostered players with a weapon, in roster order; then any stored subject not on the roster.
    const known = new Set(players.map((p) => p.steam));
    const weaponPlayers = [
      ...players,
      ...[...weaponsOf.keys()].filter((s) => !known.has(s)).sort().map((s) => ({ steam: s, name: s, side: '' })),
    ]
      .filter((p) => weaponsOf.has(p.steam))
      .map((p) => ({ ...p, weapons: [...weaponsOf.get(p.steam)].sort() }));
    return {
      switches: sideSwitchesOf(switchRows),
      teams: namesOf(teamRows.rows, rosterOf(roster.rows)),
      players,
      byMetric,
      byWeapon,
      killsByWeapon,
      weaponPlayers,
    };
  }

  $effect(() =>
    whileCurrent((isCurrent) => {
      const matchId = context.matchId;
      spectra.loadThen(isCurrent, load(matchId), (d) => {
        open = {};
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

  // The per-weapon columns' best marks, within each weapon: over the (weapon, player) rows of one
  // weapon, the lowest (or highest) stored value. A tie marks every tied row.
  const bestByWeapon = $derived.by(() => {
    const out = new Map();
    if (!data) return out;
    for (const c of WEAPON_COLUMNS) {
      const u = data.byWeapon.get(c.metric);
      if (u.state !== 'fresh') continue;
      for (const r of u.rows) {
        if (!r.dim || !Number.isFinite(r.value)) continue;
        const k = c.metric + '\u0002' + r.dim;
        const cur = out.get(k);
        if (cur === undefined || (c.mark === 'lower' ? r.value < cur : r.value > cur)) out.set(k, r.value);
      }
    }
    return out;
  });
  const isBestWeapon = (metric, weapon, steam) => {
    const best = bestByWeapon.get(metric + '\u0002' + weapon);
    return best !== undefined && data.byWeapon.get(metric).map.get(steam + '\u0001' + weapon) === best;
  };

  // A player's stored kills with one weapon, the sort key of its type group (null when not fresh or absent).
  const killsOf = (steam, weapon) => {
    const u = data.killsByWeapon;
    return u.state === 'fresh' ? (u.map.get(steam + '\u0001' + weapon) ?? null) : null;
  };

  // A header's tooltip: its full name, then its formula (the catalog's doc, else the metric name), plus the engine's error.
  function headerTitle(label, metric, u = data.byMetric.get(metric)) {
    return label + ': ' + (u.doc || metric) + (u.error ? S.builtins.couldntCalculate + u.error : '');
  }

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
    {#if data && sub === 'weapons'}
      {#if data.weaponPlayers.length === 0}
        <p class="muted">{S.match.aimNoWeapons}</p>
      {:else}
        <h3>{S.match.aimWeaponHeading}</h3>
        <table class="data-table freeze-first aim-weapon-table">
          <thead>
            <tr>
              <th scope="col">{S.match.colName}</th>
              {#each WEAPON_COLUMNS as c (c.metric)}
                <th scope="col" class="num" aria-label={c.label} title={headerTitle(c.label, c.metric, data.byWeapon.get(c.metric))}>{c.short}</th>
              {/each}
            </tr>
          </thead>
          {#each teamBlocks(data.weaponPlayers) as b (b.side)}
            <tbody class="weapon-team-block">
              <tr class="team-head">
                <th class={teamClass(b.side)} colspan={1 + WEAPON_COLUMNS.length} scope="colgroup">{headOf(b.side)}</th>
              </tr>
              {#each b.rows as p (p.steam)}
                {@const cls = teamClass(p.side)}
                <tr class="player-row">
                  <td class="name-cell {cls}">
                    <details class="player-disclosure" bind:open={open[p.steam]}>
                      <summary>
                        {#if isSteam(p.steam)}
                          <ProfileLink steam={p.steam} name={p.name} nav={spectra.navigate} variant="name-link" cls={cls} />
                        {:else}
                          {p.name}
                        {/if}
                      </summary>
                    </details>
                  </td>
                  {#each WEAPON_COLUMNS as c (c.metric)}
                    {@const u = data.byMetric.get(c.summary)}
                    {@const best = isBest(c.summary, p.steam)}
                    <MetricTd
                      pres={matchPres(u, p.steam)}
                      format={(v) => fmtMetric(v, c.format)}
                      words={STATE_WORD}
                      title={u.error || (best ? S.match.scoreBest : '')}
                      cls={best ? 'best' : ''}
                    />
                  {/each}
                </tr>
                {#if open[p.steam]}
                  {#each groupWeapons(p.weapons, (w) => killsOf(p.steam, w)) as g (g.type)}
                    <tr class="weapon-type-head">
                      <th colspan={1 + WEAPON_COLUMNS.length} scope="colgroup">{weaponTypeLabel(g.type)}</th>
                    </tr>
                    {#each g.weapons as w (w)}
                      <tr class="weapon-row">
                        <td class="weapon-cell">{w}</td>
                        {#each WEAPON_COLUMNS as c (c.metric)}
                          {@const u = data.byWeapon.get(c.metric)}
                          {@const best = isBestWeapon(c.metric, w, p.steam)}
                          <MetricTd
                            pres={dimPres(u, p.steam, w)}
                            format={(v) => fmtMetric(v, c.format)}
                            words={STATE_WORD}
                            title={u.error || (best ? S.match.scoreBest : '')}
                            cls={best ? 'best' : ''}
                          />
                        {/each}
                      </tr>
                    {/each}
                  {/each}
                {/if}
              {/each}
            </tbody>
          {/each}
        </table>
      {/if}
    {:else if data}
      <table class="data-table aim-table">
        <thead>
          <tr>
            <th scope="col">{S.match.colName}</th>
            {#each COLUMNS as c (c.metric)}
              <th scope="col" class="num" aria-label={c.label} title={headerTitle(c.label, c.metric)}>{c.short}</th>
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
  .aim-weapon-table tr.team-head th,
  .aim-weapon-table tr.weapon-type-head th {
    text-align: left;
    font-weight: 600;
  }
  .aim-weapon-table tr.player-row td.name-cell summary {
    cursor: pointer;
  }
  .aim-weapon-table td.weapon-cell {
    padding-left: 1.25rem;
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
