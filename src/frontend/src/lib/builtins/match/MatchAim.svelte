<script>
  import { ProfileLink } from 'spectra/helpers';
  import { namesOf, rosterOf, whileCurrent, S, fmtMetric, sideSwitchesOf, isSteam, groupWeapons, weaponTypeLabel } from 'spectra/helpers';
  import { readFrameBase, teamClass, readUnit, readDimUnit, dimPres, cellValue, matchPres, STATE_WORD, MetricTd } from 'spectra/helpers';

  // M11 aim (DESIGN 6.13), in two sub-tabs (CR-090): Encounters, the player aim table (one row per player,
  // grouped by team, with the match-scope aim metrics); and Weapons, the per-weapon table (CR3-070: the old
  // Weapons tab merged in, so its hit and damage columns sit beside the per-weapon time columns). Every number
  // is a stored metric; this panel only orders, groups, formats and labels them, and computes nothing. Best marks are an ordering fact: the highest stored value, or the lowest where DESIGN 4.8 gives
  // the column a Lower direction (time to damage, time to kill, time to first shot, crosshair placement).
  // Engagements has no favourable direction, so it carries no mark. The Weapons sub-table is grouped by
  // team, then player (R-WEAP): each player line is an expandable summary (a native disclosure) whose value
  // cells are the player's existing match-scope time metrics, and whose expansion lists that player's
  // weapons grouped by weapon type and sorted by kills, grenades left out (CR-081, groupWeapons). Its marks
  // are the best value per column within each weapon (the lowest for the time columns).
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
    { metric: 'match_aim_accuracy', label: S.match.aimAccuracy, short: S.match.aimAccuracy, format: 'percent', mark: 'higher' },
    { metric: 'match_counter_strafe_rate', label: S.match.aimCounterStrafe, short: S.match.aimCounterStrafe, format: 'percent', mark: 'higher' },
    { metric: 'match_aim_spray_accuracy', label: S.match.aimSpray, short: S.match.aimSpray, format: 'percent', mark: 'higher' },
    { metric: 'match_aim_spotted_accuracy', label: S.match.aimSpottedAccuracy, short: S.match.aimSpottedAccuracy, format: 'percent', mark: 'higher' },
    { metric: 'match_aim_spotted_head_accuracy', label: S.match.aimSpottedHeadAccuracy, short: S.match.aimSpottedHeadAccuracy, format: 'percent', mark: 'higher' },
  ];
  // The weapon columns (the merged Weapons tab, CR3-070): the per-weapon hit and damage columns, each a
  // match-scope metric partitioned by weapon (the dim), then the per-weapon time columns. A time column's
  // summary is the player's existing match-scope metric of the same measure (summary), read from the main
  // table. The count and rate columns' summary is derived from the per-weapon values (summaryValue).
  const WEAPON_COLUMNS = [
    { metric: 'match_weapon_damage', label: S.combat.thWeaponDamage, short: S.combat.thWeaponDamage, format: 'int', mark: 'higher' },
    // The per-weapon damage per round (dim = weapon). Its summary cell is blank: the stored value is per weapon, and
    // no player total of it is stored, so the cell is not summed from the weapon rows.
    { metric: 'match_weapon_dpr', label: S.combat.thWeaponDpr, short: S.combat.thWeaponDpr, format: 'float1', mark: 'higher', noSummary: true },
    { metric: 'match_weapon_kills', label: S.combat.thWeaponKills, short: S.combat.thWeaponKills, format: 'int', mark: 'higher' },
    { metric: 'match_weapon_headshots', label: S.combat.thWeaponHeadshots, short: S.combat.thWeaponHeadshots, format: 'int', mark: 'higher' },
    { metric: 'match_weapon_hs_pct', label: S.combat.thWeaponHsPct, short: S.combat.thWeaponHsPct, format: 'percent', mark: 'higher', rate: true },
    { metric: 'match_weapon_shots', label: S.combat.thWeaponShots, short: S.combat.thWeaponShots, format: 'int', mark: 'higher' },
    { metric: 'match_weapon_hits', label: S.combat.thWeaponHits, short: S.combat.thWeaponHits, format: 'int', mark: 'higher' },
    { metric: 'match_weapon_accuracy', label: S.combat.thWeaponAccuracy, short: S.combat.thWeaponAccuracy, format: 'percent', mark: 'higher', rate: true },
    { metric: 'match_aim_ttd_ms_by_weapon', summary: 'match_aim_ttd_ms', label: S.match.aimTtd, short: S.match.aimTtdShort, format: 'int', mark: 'lower' },
    { metric: 'match_aim_ttk_ms_by_weapon', summary: 'match_aim_ttk_ms', label: S.match.aimTtk, short: S.match.aimTtkShort, format: 'int', mark: 'lower' },
    // CR3-081: the match head accuracy, moved here from the Encounters table. A match-scope value with no per-weapon
    // rows: its summary cell is the player's value, and its weapon rows are blank.
    { metric: 'match_aim_head_accuracy', summary: 'match_aim_head_accuracy', summaryOnly: true, label: S.match.aimHeadAccuracy, short: S.match.aimHeadAccuracy, format: 'percent', mark: 'higher' },
  ];
  // The per-weapon columns (those with a by-weapon read); the summary-only columns carry no read of their own.
  const DIM_COLUMNS = WEAPON_COLUMNS.filter((c) => !c.summaryOnly);
  // The count columns sum to the player's summary; the rate columns are the ratio of the totals they are built from.
  const COUNT_METRICS = new Set(['match_weapon_kills', 'match_weapon_headshots', 'match_weapon_damage', 'match_weapon_shots', 'match_weapon_hits']);
  const RATE_PARTS = {
    // headshot kills over kills, over the weapons with kills (a missing headshot row is no headshot).
    match_weapon_hs_pct: { den: 'match_weapon_kills', num: 'match_weapon_headshots', gate: 'match_weapon_kills' },
    // hits over shots, over the weapons with shots (a missing hit row is no hit).
    match_weapon_accuracy: { den: 'match_weapon_shots', num: 'match_weapon_hits', gate: 'match_weapon_shots' },
  };
  const CHIP_STATES = ['processing', 'failed', 'behind'];
  const SIDE_RANK = { ct: 0, t: 1 };

  let data = $state(null);
  // The open state of each player's weapon disclosure, keyed by steam id.
  let open = $state({});

  async function load(matchId) {
    if (matchId == null) return null;
    const names = [...COLUMNS, ...WEAPON_COLUMNS.filter((c) => c.summaryOnly)].map((c) => c.metric);
    const [roster, teamRows, switchRows, ...units] = await Promise.all([
      ...readFrameBase(spectra),
      ...names.map((n) => readUnit(spectra, n)),
    ]);
    const byMetric = new Map(names.map((n, i) => [n, units[i]]));
    const players = rosterOf(roster.rows).map((p) => ({ steam: p.steamId, name: p.name, side: p.side }));
    // The rows: CT, then T, then anyone with no side; within a side, by name.
    const rank = (s) => (s in SIDE_RANK ? SIDE_RANK[s] : 2);
    players.sort((a, b) => rank(a.side) - rank(b.side) || (a.name < b.name ? -1 : a.name > b.name ? 1 : 0));
    // The per-weapon metrics, read once each: the weapon columns (the dim is the weapon).
    const weaponUnits = await Promise.all(DIM_COLUMNS.map((c) => readDimUnit(spectra, c.metric)));
    const byWeapon = new Map(DIM_COLUMNS.map((c, i) => [c.metric, weaponUnits[i]]));
    // Each player's weapons: every weapon any weapon column carries for that player, in name order.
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
    for (const c of [...COLUMNS, ...WEAPON_COLUMNS.filter((w) => w.summaryOnly)]) {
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
    for (const c of DIM_COLUMNS) {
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

  // A player's stored value of one weapon column with one weapon (null when absent).
  const dimVal = (metric, steam, weapon) => {
    const v = data.byWeapon.get(metric).map.get(steam + '\u0001' + weapon);
    return Number.isFinite(v) ? v : null;
  };
  // A player's stored kills with one weapon, the sort key of its type group (null when not fresh or absent).
  const killsOf = (steam, weapon) => {
    const u = data.byWeapon.get('match_weapon_kills');
    return u.state === 'fresh' ? dimVal('match_weapon_kills', steam, weapon) : null;
  };

  // A weapon row has activity (CR3-072) when one of its stored values is a number other than zero. A weapon
  // with only blanks and zeros for the player (no shots, no kills, no time) is left out of the expansion; a
  // row with any real number stays. The summary totals are unaffected (a zero adds nothing).
  const hasActivity = (steam, weapon) =>
    DIM_COLUMNS.some((c) => {
      const v = dimVal(c.metric, steam, weapon);
      return v !== null && v !== 0;
    });

  // The summary value of a count or rate column: the sum of the player's per-weapon values that are present,
  // or the ratio of the totals a rate is built from, over the weapons its formula covers. Null when none.
  function summaryValue(p, metric) {
    if (COUNT_METRICS.has(metric)) {
      if (data.byWeapon.get(metric).state !== 'fresh') return null;
      let sum = null;
      for (const w of p.weapons) {
        const v = dimVal(metric, p.steam, w);
        if (v !== null) sum = (sum ?? 0) + v;
      }
      return sum;
    }
    const part = RATE_PARTS[metric];
    if (!part) return null;
    if ([part.den, part.num].some((m) => data.byWeapon.get(m).state !== 'fresh')) return null;
    let num = 0;
    let den = 0;
    for (const w of p.weapons) {
      const d = dimVal(part.gate, p.steam, w);
      if (d === null || d <= 0) continue;
      den += d;
      num += dimVal(part.num, p.steam, w) ?? 0;
    }
    return den > 0 ? num / den : null;
  }
  // A summary cell's presentation: the total or rate, a time column's match-scope value, or the state.
  function summaryPres(p, c) {
    if (c.summary) return matchPres(data.byMetric.get(c.summary), p.steam);
    const v = summaryValue(p, c.metric);
    if (v !== null) return { kind: 'value', value: v };
    const u = data.byWeapon.get(c.metric);
    return CHIP_STATES.includes(u.state) ? { kind: 'chip', state: u.state } : { kind: 'nodata' };
  }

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
                <th scope="col" class="num" aria-label={c.label} title={headerTitle(c.label, c.metric, c.summaryOnly ? data.byMetric.get(c.metric) : data.byWeapon.get(c.metric))}>{c.short}</th>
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
                    {#if c.noSummary}
                      <td class="num"></td>
                    {:else}
                      {@const u = c.summary ? data.byMetric.get(c.summary) : data.byWeapon.get(c.metric)}
                      {@const best = c.summary ? isBest(c.summary, p.steam) : false}
                      {@const total = c.summary ? '' : c.rate ? S.combat.weaponTotalRateTitle : S.combat.weaponTotalTitle}
                      <MetricTd
                        pres={summaryPres(p, c)}
                        format={(v) => fmtMetric(v, c.format)}
                        words={STATE_WORD}
                        title={u.error || total || (best ? S.match.scoreBest : '')}
                        cls={best ? 'best' : ''}
                      />
                    {/if}
                  {/each}
                </tr>
                {#if open[p.steam]}
                  {#each groupWeapons(p.weapons.filter((w) => hasActivity(p.steam, w)), (w) => killsOf(p.steam, w)) as g (g.type)}
                    <tr class="weapon-type-head">
                      <th colspan={1 + WEAPON_COLUMNS.length} scope="colgroup">{weaponTypeLabel(g.type)}</th>
                    </tr>
                    {#each g.weapons as w (w)}
                      <tr class="weapon-row">
                        <td class="weapon-cell">{w}</td>
                        {#each WEAPON_COLUMNS as c (c.metric)}
                          {#if c.summaryOnly}
                            <td class="num"></td>
                          {:else}
                            {@const u = data.byWeapon.get(c.metric)}
                            {@const best = isBestWeapon(c.metric, w, p.steam)}
                            <MetricTd
                              pres={dimPres(u, p.steam, w)}
                              format={(v) => fmtMetric(v, c.format)}
                              words={STATE_WORD}
                              title={u.error || (best ? S.match.scoreBest : '')}
                              cls={best ? 'best' : ''}
                            />
                          {/if}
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
  /* The player's summary cells (the totals and time values) are muted against the weapon rows beneath them. */
  .aim-weapon-table tr.player-row td.num {
    color: var(--muted, currentColor);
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
