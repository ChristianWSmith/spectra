<script>
  import { PendingDot, Slot } from 'spectra/helpers';
  import { ProfileLink, TeamBlock } from 'spectra/helpers';
  import { markBestFn, bestDimMarks, isBestDim, dimNumber, sumDims, weightedRate, metricTitle, teamBlocks, sortedRoster, PENDING_PRES } from 'spectra/helpers';
  import { whileCurrent, progressive, S, fmtMetric, isSteam, isKnife, groupWeapons, weaponTypeLabel, isWorldWeapon } from 'spectra/helpers';
  import { matchReads, teamClass, unitAsReady, readDimUnitAsReady, PENDING_UNIT, dimPres, cellValue, matchPres, MetricTd } from 'spectra/helpers';
  import { WeaponCell, liveIconManifest } from 'spectra/helpers';
  // The expandable-row mechanism (rowexpand.js — functions, not a component, by
  // the documented ruling): ONE player expanded at a time, toggled by the row.
  import { openRow, CONTROL_SELECTOR, toggleExpanded } from 'spectra/helpers';

  // M11 aim (DESIGN 6.13), in two sub-tabs (CR-090): Encounters, the player aim table (one row per player,
  // grouped by team, with the match-scope aim metrics); and Weapons, the per-weapon table (CR3-070: the old
  // Weapons tab merged in, so its hit and damage columns sit beside the per-weapon time columns). Every number
  // is a stored metric; this panel only orders, groups, formats and labels them, and computes nothing. Best marks are an ordering fact: the highest stored value, or the lowest where DESIGN 4.8 gives
  // the column a Lower direction (time to damage, time to kill, time to first shot, crosshair placement).
  // Engagements has no favourable direction, so it carries no mark. The Weapons sub-table is grouped by
  // team, then player (R-WEAP): each player line is the canonical expandable row (rowexpand.js — a
  // clickable, focusable row with aria-expanded, one open at a time) whose value cells are the player's
  // existing match-scope time metrics, and whose expansion lists that player's weapons grouped by weapon
  // type and sorted by kills, grenades left out (CR-081, groupWeapons). Its marks are the best value per
  // column within each weapon (the lowest for the time columns).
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
  // The reads, each its own slot: the roster and the team names, one unit per match metric and one per weapon
  // column. A unit still in flight is PENDING_UNIT: its cells draw the pending marker until it arrives.
  const teamReads = matchReads(() => spectra);
  const roster = $derived(teamReads.roster);
  const SCALAR_NAMES = [...new Set([...COLUMNS.map((c) => c.metric), ...WEAPON_COLUMNS.map((c) => c.summary).filter(Boolean)])];
  let byMetric = $state(new Map(SCALAR_NAMES.map((n) => [n, PENDING_UNIT])));
  let byWeapon = $state(new Map(DIM_COLUMNS.map((c) => [c.metric, PENDING_UNIT])));
  // The open player's weapon rows (rowexpand.js — ONE at a time: opening a
  // player collapses the one already open), keyed by steam id.
  let open = $state([]);

  // The players: CT, then T, then anyone with no side; within a side, by name. Empty until the roster arrives.
  const players = $derived(roster ? sortedRoster(roster) : []);
  const teamNames = $derived(teamReads.names);
  const idleKnife = (steam, weapon) => {
    const u = byWeapon.get('match_weapon_damage');
    return isKnife(weapon) && u.state === 'fresh' && !(u.map.get(steam + '\u0001' + weapon) > 0);
  };
  // Whether every weapon column has arrived: until then the weapon list is not known (no "no weapons" note).
  const weaponsReady = $derived(DIM_COLUMNS.every((c) => byWeapon.get(c.metric) !== PENDING_UNIT && byWeapon.has(c.metric)));
  // Each player's weapons: every weapon any weapon column carries for that player, in name order. A knife
  // that did no damage was only swung, so it is left out.
  const weaponPlayers = $derived.by(() => {
    if (!weaponsReady) return [];
    const weaponsOf = new Map();
    for (const c of DIM_COLUMNS) {
      for (const r of byWeapon.get(c.metric).rows) {
        // The World pseudo-weapon is never a weapon row of this table
        // (isWorldWeapon): a weapon statistic never surfaces it.
        if (!r.dim || isWorldWeapon(r.dim)) continue;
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
      .map((p) => ({ ...p, weapons: [...weaponsOf.get(p.steam)].filter((w) => !idleKnife(p.steam, w)).sort() }))
      .filter((p) => p.weapons.length > 0);
  });
  const data = $derived({ players, teams: teamNames, byMetric, byWeapon, weaponPlayers });

  $effect(() =>
    whileCurrent((isCurrent) => {
      const matchId = context.matchId;
      open = [];
      teamReads.reset();
      byMetric = new Map(SCALAR_NAMES.map((n) => [n, PENDING_UNIT]));
      byWeapon = new Map(DIM_COLUMNS.map((c) => [c.metric, PENDING_UNIT]));
      if (matchId == null) return;
      const reads = progressive({ isCurrent });
      teamReads.add(reads);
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
  const iconHolder = liveIconManifest();
  const icons = $derived(iconHolder.value);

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
  const isBest = $derived(
    markBestFn(
      MARKED.map((c) => c.metric),
      data.players,
      (m) => data.byMetric.get(m),
      new Set(MARKED.filter((c) => c.mark === 'lower').map((c) => c.metric)),
    ),
  );

  // The per-weapon columns' best marks, within each weapon: over the (weapon, player) rows of one
  // weapon, the lowest (or highest) stored value. A tie marks every tied row.
  const bestByWeapon = $derived(
    bestDimMarks(
      DIM_COLUMNS.map((c) => c.metric),
      (m) => data.byWeapon.get(m),
      new Set(DIM_COLUMNS.filter((c) => c.mark === 'lower').map((c) => c.metric)),
    ),
  );
  const isBestWeapon = (metric, weapon, steam) =>
    isBestDim(bestByWeapon, metric, weapon, data.byWeapon.get(metric).map.get(steam + '\u0001' + weapon));

  // A player's stored value of one weapon column with one weapon (null when absent).
  const dimVal = (metric, steam, weapon) => dimNumber(data.byWeapon.get(metric), steam, weapon);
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
      return sumDims(p.weapons.map((w) => dimVal(metric, p.steam, w)));
    }
    const part = RATE_PARTS[metric];
    if (!part) return null;
    if ([part.den, part.num].some((m) => data.byWeapon.get(m).state !== 'fresh')) return null;
    return weightedRate(p.weapons.map((w) => ({ den: dimVal(part.gate, p.steam, w), num: dimVal(part.num, p.steam, w) })));
  }
  // A summary cell's presentation: the total or rate, a time column's match-scope value, or the state.
  function summaryPres(p, c) {
    if (c.summary) return matchPres(data.byMetric.get(c.summary), p.steam);
    const u = data.byWeapon.get(c.metric);
    if (u.pending) return PENDING_PRES;
    const v = summaryValue(p, c.metric);
    if (v !== null) return { kind: 'value', value: v };
    return u.state === 'failed' ? { kind: 'failed', title: '' } : { kind: 'nodata' };
  }


  // A team block's header name, as the state its Slot reads: pending while the team names are in flight.
  const headRead = (side) => teamReads.nameRead(side, S.match.rosterOther);

  // The player row's expand toggle (rowexpand.js): open it, or close it — one
  // open player at a time, every other expansion collapsing with it.
  function togglePlayer(steam) {
    open = toggleExpanded(open, steam);
  }
</script>

<div class="aim-view">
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
                <th scope="col" class="num" aria-label={c.label} title={metricTitle(data.byWeapon.get(c.metric), c.metric, c.label)}>{c.short}</th>
              {/each}
            </tr>
          </thead>
          {#each teamBlocks(data.weaponPlayers) as b (b.side)}
            <TeamBlock side={b.side} colspan={1 + WEAPON_COLUMNS.length} cls="weapon-team-block">
              {#snippet head()}<Slot read={headRead(b.side)} />{/snippet}
              {#each b.rows as p (p.steam)}
                {@const cls = teamClass(p.side)}
                <tr
                  class="player-row clickable"
                  tabindex="0"
                  aria-expanded={open.includes(p.steam)}
                  {...openRow(() => togglePlayer(p.steam), { ignore: CONTROL_SELECTOR, enterOnly: true })}
                >
                  <td class="name-cell {cls}">
                    {#if isSteam(p.steam)}
                      <ProfileLink steam={p.steam} name={p.name} nav={spectra.navigate} variant="name-link" cls={cls} />
                    {:else}
                      {p.name}
                    {/if}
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
                        title={u.error || total || (best ? S.match.scoreBest : '')}
                        cls={best ? 'best' : ''}
                      />
                    {/if}
                  {/each}
                </tr>
                {#if open.includes(p.steam)}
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
                            title={u.error || (best ? S.match.scoreBest : '')}
                            cls={best ? 'best' : ''}
                          />
                        {/each}
                      </tr>
                    {/each}
                  {/each}
                {/if}
              {/each}
            </TeamBlock>
          {/each}
        </table>
      {/if}
    {:else}
      <table class="data-table aim-table">
        <thead>
          <tr>
            <th scope="col">{S.match.colName}</th>
            {#each COLUMNS as c (c.metric)}
              <th scope="col" class="num" aria-label={c.label} title={metricTitle(data.byMetric.get(c.metric), c.metric, c.label)}>{c.short}</th>
            {/each}
          </tr>
        </thead>
        {#each teamBlocks(data.players) as b (b.side)}
          <TeamBlock side={b.side} colspan={COLUMNS.length + 1}>
            {#snippet head()}<Slot read={headRead(b.side)} />{/snippet}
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
                    title={u.error || (best ? S.match.scoreBest : '')}
                    cls={best ? 'best' : ''}
                  />
                {/each}
              </tr>
            {/each}
          </TeamBlock>
        {/each}
      </table>
    {/if}
  </div>
</div>

<style>
  .aim-weapon-table tr.weapon-type-head th {
    text-align: left;
    font-weight: 600;
  }
  .aim-weapon-table td.weapon-cell {
    padding-left: 1.25rem;
  }
  /* The player's summary cells (the totals and time values) are muted against the weapon rows beneath them. */
  .aim-weapon-table tr.player-row td.num {
    color: var(--muted, currentColor);
  }
</style>
