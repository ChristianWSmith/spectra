<script>
  import { PendingDot, Slot } from 'spectra/helpers';
  import { teamNameOf } from 'spectra/helpers';
  import { ProfileLink } from 'spectra/helpers';
  import { bestMarks, isBestMark } from 'spectra/helpers';
  import { teamBlocks } from 'spectra/helpers';
  import { namesOf, rosterOf, whileCurrent, progressive, S, fmtMetric, isSteam, groupWeapons, weaponTypeLabel } from 'spectra/helpers';
  import { SQL_ROSTER, SQL_TEAMS, teamClass, unitAsReady, readDimUnitAsReady, PENDING_UNIT, dimPres, cellValue, matchPres, STATE_WORD, MetricTd } from 'spectra/helpers';
  import { WeaponCell, loadIconManifest } from 'spectra/helpers';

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
    // unit: a suffix on each value of the column (the degree sign, moved from the heading).
    { metric: 'match_aim_crosshair_median_deg', label: S.match.aimCrosshair, short: S.match.aimCrosshairShort, format: 'float1', unit: '°', mark: 'lower' },
    { metric: 'match_aim_accuracy', label: S.match.aimAccuracy, short: S.match.aimAccuracyShort, format: 'percent', mark: 'higher' },
    { metric: 'match_counter_strafe_rate', label: S.match.aimCounterStrafe, short: S.match.aimCounterStrafe, format: 'percent', mark: 'higher' },
    { metric: 'match_aim_spray_accuracy', label: S.match.aimSpray, short: S.match.aimSpray, format: 'percent', mark: 'higher' },
    { metric: 'match_aim_spotted_accuracy', label: S.match.aimSpottedAccuracy, short: S.match.aimSpottedAccuracyShort, format: 'percent', mark: 'higher' },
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
    // T36: the head accuracy column sits just after accuracy. T37: its weapon rows are the per-weapon head accuracy
    // (match_weapon_head_accuracy, the shot-level rule); its summary cell is the player's match head accuracy.
    { metric: 'match_weapon_head_accuracy', summary: 'match_aim_head_accuracy', label: S.match.aimHeadAccuracy, short: S.match.aimHeadAccuracy, format: 'percent', mark: 'higher' },
    { metric: 'match_aim_ttd_ms_by_weapon', summary: 'match_aim_ttd_ms', label: S.match.aimTtd, short: S.match.aimTtdShort, format: 'int', mark: 'lower' },
    { metric: 'match_aim_ttk_ms_by_weapon', summary: 'match_aim_ttk_ms', label: S.match.aimTtk, short: S.match.aimTtkShort, format: 'int', mark: 'lower' },
  ];
  // Every weapon column has a by-weapon read (the dim is the weapon); the summary cell reads its `summary` metric when set.
  const DIM_COLUMNS = WEAPON_COLUMNS;
  // The count columns sum to the player's summary; the rate columns are the ratio of the totals they are built from.
  const COUNT_METRICS = new Set(['match_weapon_kills', 'match_weapon_headshots', 'match_weapon_damage', 'match_weapon_shots', 'match_weapon_hits']);
  const RATE_PARTS = {
    // headshot kills over kills, over the weapons with kills (a missing headshot row is no headshot).
    match_weapon_hs_pct: { den: 'match_weapon_kills', num: 'match_weapon_headshots', gate: 'match_weapon_kills' },
    // shots with at least one counted hit (a multi-pellet shot counts once) over shots, over the weapons with shots
    // (a missing hit row is no hit).
    match_weapon_accuracy: { den: 'match_weapon_shots', num: 'match_weapon_hits', gate: 'match_weapon_shots' },
  };
  // Only a failed metric draws a chip here; processing and behind show the dash (metricstate.js).
  const CHIP_STATES = ['failed'];
  const SIDE_RANK = { ct: 0, t: 1 };

  // The reads, each its own slot: the roster and the team names, one unit per match metric and one per weapon
  // column. A unit still in flight is PENDING_UNIT: its cells draw the pending marker until it arrives.
  // A read's state object, the one shape a Slot reads: pending until it settles, then its word.
  const PENDING_READ = { state: 'pending', value: null, error: '' };
  let roster = $state(null);
  let teams = $state(null);
  // The roster and team reads as state objects: a failed one shows in the team's header.
  let rosterRead = $state(PENDING_READ);
  let teamsRead = $state(PENDING_READ);
  const SCALAR_NAMES = [...new Set([...COLUMNS.map((c) => c.metric), ...WEAPON_COLUMNS.map((c) => c.summary).filter(Boolean)])];
  let byMetric = $state(new Map(SCALAR_NAMES.map((n) => [n, PENDING_UNIT])));
  let byWeapon = $state(new Map(DIM_COLUMNS.map((c) => [c.metric, PENDING_UNIT])));
  // The open state of each player's weapon disclosure, keyed by steam id.
  let open = $state({});

  // The players: CT, then T, then anyone with no side; within a side, by name. Empty until the roster arrives.
  const players = $derived.by(() => {
    if (!roster) return [];
    const list = rosterOf(roster).map((p) => ({ steam: p.steamId, name: p.name, side: p.side }));
    const rank = (s) => (s in SIDE_RANK ? SIDE_RANK[s] : 2);
    list.sort((a, b) => rank(a.side) - rank(b.side) || (a.name < b.name ? -1 : a.name > b.name ? 1 : 0));
    return list;
  });
  const teamNames = $derived(teams && roster ? namesOf(teams, rosterOf(roster)) : null);
  // Whether every weapon column has arrived: until then the weapon list is not known (no "no weapons" note).
  const weaponsReady = $derived(DIM_COLUMNS.every((c) => byWeapon.get(c.metric) !== PENDING_UNIT && byWeapon.has(c.metric)));
  // Each player's weapons: every weapon any weapon column carries for that player, in name order.
  const weaponPlayers = $derived.by(() => {
    if (!weaponsReady) return [];
    const weaponsOf = new Map();
    for (const c of DIM_COLUMNS) {
      for (const r of byWeapon.get(c.metric).rows) {
        if (!r.dim) continue;
        if (!weaponsOf.has(r.subject)) weaponsOf.set(r.subject, new Set());
        weaponsOf.get(r.subject).add(r.dim);
      }
    }
    // Rostered players with a weapon, in roster order; then any stored subject not on the roster.
    const known = new Set(players.map((p) => p.steam));
    return [
      ...players,
      ...[...weaponsOf.keys()].filter((s) => !known.has(s)).sort().map((s) => ({ steam: s, name: s, side: '' })),
    ]
      .filter((p) => weaponsOf.has(p.steam))
      .map((p) => ({ ...p, weapons: [...weaponsOf.get(p.steam)].sort() }));
  });
  const data = $derived({ players, teams: teamNames, byMetric, byWeapon, weaponPlayers });

  $effect(() =>
    whileCurrent((isCurrent) => {
      const matchId = context.matchId;
      open = {};
      roster = null;
      teams = null;
      rosterRead = PENDING_READ;
      teamsRead = PENDING_READ;
      byMetric = new Map(SCALAR_NAMES.map((n) => [n, PENDING_UNIT]));
      byWeapon = new Map(DIM_COLUMNS.map((c) => [c.metric, PENDING_UNIT]));
      if (matchId == null) return;
      const reads = progressive({ isCurrent });
      const failed = (_, slot) => spectra.report(slot.cause);
      reads.add('roster', () => spectra.queryAsReady(SQL_ROSTER), {
        apply: (r) => {
          roster = r.rows;
          rosterRead = { state: 'value', value: r.rows, error: '' };
        },
        fail: (e, slot) => {
          failed(e, slot);
          rosterRead = { state: 'failed', value: null, error: slot.error };
        },
      });
      reads.add('teams', () => spectra.queryAsReady(SQL_TEAMS), {
        apply: (r) => {
          teams = r.rows;
          teamsRead = { state: 'value', value: r.rows, error: '' };
        },
        fail: (e, slot) => {
          failed(e, slot);
          teamsRead = { state: 'failed', value: null, error: slot.error };
        },
      });
      for (const n of SCALAR_NAMES) {
        reads.add(n, () => unitAsReady(spectra, n), { apply: (u) => (byMetric = new Map(byMetric).set(n, u)) });
      }
      // The per-weapon metrics, one slot each (the dim is the weapon).
      for (const c of DIM_COLUMNS) {
        reads.add('weapon:' + c.metric, () => readDimUnitAsReady(spectra, c.metric), { apply: (u) => (byWeapon = new Map(byWeapon).set(c.metric, u)) });
      }
    }),
  );

  // The icon manifest, loaded once for the view: the weapon cells draw the gun icon, or the name
  // when there is none (null until it loads).
  let icons = $state(null);
  $effect(() =>
    whileCurrent((isCurrent) => {
      loadIconManifest().then((m) => {
        if (isCurrent()) icons = m;
      });
    }),
  );

  // The best value per marked column: the highest stored value, or the lowest where the column is
  // lower-is-better. A tie marks every tied row.
  // A weapon column's summary cell is marked on its summary metric (once per metric, a shared one kept once).
  const MARKED = [
    ...new Map(
      [...COLUMNS, ...WEAPON_COLUMNS.filter((w) => w.summary).map((w) => ({ metric: w.summary, mark: w.mark }))]
        .filter((c) => c.mark)
        .map((c) => [c.metric, c]),
    ).values(),
  ];
  const bestByMetric = $derived(
    data
      ? bestMarks(
          MARKED.map((c) => c.metric),
          data.players,
          (m) => data.byMetric.get(m),
          new Set(MARKED.filter((c) => c.mark === 'lower').map((c) => c.metric)),
        )
      : new Map(),
  );
  const isBest = (metric, steam) => isBestMark(bestByMetric, metric, data.byMetric.get(metric), steam);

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
    const u = data.byWeapon.get(c.metric);
    if (u.pending) return { kind: 'pending', title: '', label: S.profiles.p1PendingLabel };
    const v = summaryValue(p, c.metric);
    if (v !== null) return { kind: 'value', value: v };
    return CHIP_STATES.includes(u.state) ? { kind: 'chip', state: u.state } : { kind: 'nodata' };
  }

  // A header's tooltip: its full name, then its formula (the catalog's doc, else the metric name), plus the engine's error.
  function headerTitle(label, metric, u = data.byMetric.get(metric)) {
    return label + ': ' + (u.doc || metric) + (u.error ? S.builtins.couldntCalculate + u.error : '');
  }

  // A team block's name: undefined while the teams are in flight (the pending marker).
  // A team's header name, as the state its Slot reads: pending while the team names are in flight, failed when a name read failed.
  const headRead = (side) => {
    const failedRead = [teamsRead, rosterRead].find((r) => r.state === 'failed');
    if (failedRead) return failedRead;
    return teamNames ? { state: 'value', value: teamNameOf(teamNames, side, S.match.rosterOther), error: '' } : PENDING_READ;
  };
</script>

<div class="aim-view">
  <h2>{S.match.aimHeading}</h2>
  <div class="table-scroll">
    {#if sub === 'weapons'}
      {#if !weaponsReady}
        <p class="muted"><PendingDot box /></p>
      {:else if data.weaponPlayers.length === 0}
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
                <th class={teamClass(b.side)} colspan={1 + WEAPON_COLUMNS.length} scope="colgroup"><Slot read={headRead(b.side)} /></th>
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
                        <td class="weapon-cell"><WeaponCell name={w} manifest={icons} /></td>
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
    {:else}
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
              <th class={teamClass(b.side)} colspan={COLUMNS.length + 1} scope="colgroup"><Slot read={headRead(b.side)} /></th>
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
                    format={(v) => fmtMetric(v, c.format) + (c.unit ?? '')}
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
    background: var(--success);
  }
</style>
