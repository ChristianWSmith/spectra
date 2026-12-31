<script>
  import { DataTable } from 'spectra/helpers';
  import { PendingDot, Slot } from 'spectra/helpers';
  import { ProfileLink, TeamBlock } from 'spectra/helpers';
  import { markBestFn, bestDimMarks, isBestDim, dimNumber, metricTitle, teamBlocks, sortedRoster, directionNames } from 'spectra/helpers';
  import { S, fmtMetric, isSteam, isKnifeWeapon, groupWeapons, weaponTypeLabel, isWorldWeapon } from 'spectra/helpers';
  import { aimSource, teamClass, PENDING_UNIT, dimPres, matchPres, MetricTd } from 'spectra/helpers';
  import { WeaponCell, liveIconManifest } from 'spectra/helpers';
  import { openRow, CONTROL_SELECTOR, toggleExpanded } from 'spectra/helpers';
  // The expandable-row mechanism (rowexpand.js — functions, not a component, by
  // the documented ruling): ONE player expanded at a time, toggled by the row.

  // The Aim tab's Weapons subtab (M11, CR3-070): one row per player, grouped by team, expanding to that player's
  // weapons grouped by type. Every number is a stored metric; this panel orders, groups, formats and labels them.
  // The reads go through aimSource; the Encounters subtab is MatchAimEncounters.
  let { spectra, context, back = '' } = $props();

  // The weapon columns (the merged Weapons tab, CR3-070): the per-weapon hit and damage columns, each a
  // match-scope metric partitioned by weapon (the dim), then the per-weapon time columns. A time column's
  // summary is the player's existing match-scope metric of the same measure (summary), read from the main
  // table. A count or rate column's summary cell reads its player-level total (total): a stored metric
  // summing the same per-weapon rows the table shows, so the cell is the sum of the rows above it.
  const WEAPON_COLUMNS = [
    { metric: 'match_weapon_damage', total: 'match_weapon_total_damage', label: S.combat.thWeaponDamage, short: S.combat.thWeaponDamage, format: 'int' },
    // The per-weapon damage per round (dim = weapon). Its summary is the player's ADR (match_adr): damage per
    // round IS ADR, so the parent row reads the stored per-player metric like every other summary cell here.
    { metric: 'match_weapon_dpr', summary: 'match_adr', label: S.combat.thWeaponDpr, short: S.combat.thWeaponDpr, format: 'float1' },
    { metric: 'match_weapon_kills', total: 'match_weapon_total_kills', label: S.combat.thWeaponKills, short: S.combat.thWeaponKills, format: 'int' },
    { metric: 'match_weapon_headshots', total: 'match_weapon_total_headshots', label: S.combat.thWeaponHeadshots, short: S.combat.thWeaponHeadshots, format: 'int' },
    { metric: 'match_weapon_hs_pct', total: 'match_weapon_total_hs_pct', label: S.combat.thWeaponHsPct, short: S.combat.thWeaponHsPct, format: 'percent', rate: true },
    { metric: 'match_weapon_shots', total: 'match_weapon_total_shots', label: S.combat.thWeaponShots, short: S.combat.thWeaponShots, format: 'int' },
    { metric: 'match_weapon_hits', total: 'match_weapon_total_hits', label: S.combat.thWeaponHits, short: S.combat.thWeaponHits, format: 'int' },
    { metric: 'match_weapon_accuracy', total: 'match_weapon_total_accuracy', label: S.combat.thWeaponAccuracy, short: S.combat.thWeaponAccuracy, format: 'percent', rate: true },
    // T36: the head accuracy column sits just after accuracy. T37: its weapon rows are the per-weapon head accuracy
    // (match_weapon_head_accuracy, the shot-level rule); its summary cell is the player's match head accuracy.
    { metric: 'match_weapon_head_accuracy', summary: 'match_aim_head_accuracy', label: S.match.aimHeadAccuracy, short: S.match.aimHeadAccuracy, format: 'percent' },
    { metric: 'match_aim_ttd_ms_by_weapon', summary: 'match_aim_ttd_ms', label: S.match.aimTtd, short: S.match.aimTtdShort, format: 'int' },
    { metric: 'match_aim_ttk_ms_by_weapon', summary: 'match_aim_ttk_ms', label: S.match.aimTtk, short: S.match.aimTtkShort, format: 'int' },
  ];
  // Every weapon column has a by-weapon read (the dim is the weapon); the summary cell reads its `summary` metric when set.
  const DIM_COLUMNS = WEAPON_COLUMNS;
  // The reads, each its own slot: the roster and the team names, one unit per match metric and one per weapon
  // column. A unit still in flight is PENDING_UNIT: its cells draw the pending marker until it arrives.
  const SCALAR_NAMES = [...new Set(WEAPON_COLUMNS.flatMap((c) => [c.summary, c.total]).filter(Boolean))];
  let open = $state([]);
  const aim = aimSource(() => ({ spectra, context }), { scalars: SCALAR_NAMES, dims: DIM_COLUMNS.map((c) => c.metric) });
  const teamReads = aim.teamReads;
  const roster = $derived(teamReads.roster);
  const byMetric = $derived(aim.byMetric);
  const byWeapon = $derived(aim.byWeapon);
  const catalog = $derived(aim.catalog);
  // The open player's weapon rows (rowexpand.js — ONE at a time: opening a
  // player collapses the one already open), keyed by steam id.

  // The players: CT, then T, then anyone with no side; within a side, by name. Empty until the roster arrives.
  const players = $derived(roster ? sortedRoster(roster) : []);
  const teamNames = $derived(teamReads.names);
  // The idle-knife rule of the stored match weapon totals (their seed gates it with
  // the {{KNIFE_WEAPON:…}} macro): a knife that did no damage was only swung, so it
  // is left out. The knife is the STORED name (isKnifeWeapon), spelled exactly as
  // the totals spell it.
  const idleKnife = (steam, weapon) => {
    const u = byWeapon.get('match_weapon_damage');
    return isKnifeWeapon(weapon) && u.state === 'fresh' && !(u.map.get(steam + '\u0001' + weapon) > 0);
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

  $effect(() => {
    void context.matchId;
    open = [];
  });

  // The icon manifest, loaded once for the view: the weapon cells draw the gun icon, or the name
  // when there is none (null until it loads).
  const iconHolder = liveIconManifest();
  const icons = $derived(iconHolder.value);

  // The best value per marked column: the highest stored value, or the lowest where the metric's catalog
  // direction is lower (metrics.direction). A neutral metric carries no mark. A tie marks every tied row.
  // A weapon column's summary cell is marked on its summary metric (once per metric, a shared one kept once).
  const MARKED = $derived.by(() => {
    const names = new Set(WEAPON_COLUMNS.filter((w) => w.summary).map((w) => w.summary));
    return [...names].filter((m) => !isNeutral(m));
  });
  const lowerNames = $derived(directionNames(catalog, 'lower'));
  const isNeutral = (m) => !directionNames(catalog, 'higher').has(m) && !lowerNames.has(m);
  const isBest = $derived(markBestFn(MARKED, data.players, (m) => data.byMetric.get(m), lowerNames));

  // The per-weapon columns' best marks, within each weapon: over the (weapon, player) rows of one
  // weapon, the lowest (or highest) stored value. A tie marks every tied row.
  const bestByWeapon = $derived(
    bestDimMarks(
      DIM_COLUMNS.map((c) => c.metric).filter((m) => !isNeutral(m)),
      (m) => data.byWeapon.get(m),
      lowerNames,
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

  // A summary cell's presentation: the player's stored total or match-scope value, or its state.
  function summaryPres(p, c) {
    return matchPres(data.byMetric.get(c.summary ?? c.total), p.steam);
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
  <div>
      {#if !weaponsReady}
        <p class="muted"><PendingDot box /></p>
      {:else if data.weaponPlayers.length === 0}
        <p class="muted">{S.match.aimNoWeapons}</p>
      {:else}
        <DataTable class="freeze-first aim-weapon-table">
          {#snippet thead()}
            <tr>
              <th scope="col">{S.match.colName}</th>
              {#each WEAPON_COLUMNS as c (c.metric)}
                <th scope="col" class="num" aria-label={c.label} title={metricTitle(data.byWeapon.get(c.metric), c.metric, c.label)}>{c.short}</th>
              {/each}
            </tr>
          {/snippet}
          {#snippet sections()}
          {#each teamBlocks(data.weaponPlayers) as b (b.side)}
            <TeamBlock side={b.side} colspan={1 + WEAPON_COLUMNS.length} cls="weapon-team-block">
              {#snippet head()}<Slot read={headRead(b.side)} />{/snippet}
              {#each b.rows as p (p.steam)}
                {const cls = $derived(teamClass(p.side))}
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
                    {const u = $derived(c.summary || c.total ? data.byMetric.get(c.summary ?? c.total) : data.byWeapon.get(c.metric))}
                    {const best = $derived(c.summary ? isBest(c.summary, p.steam) : false)}
                    {const total = $derived(c.summary ? '' : c.rate ? S.combat.weaponTotalRateTitle : S.combat.weaponTotalTitle)}
                    <MetricTd
                      pres={summaryPres(p, c)}
                      format={(v) => fmtMetric(v, c.format)}
                      title={u.error || total || (best ? S.match.scoreBest : '')}
                      cls={best ? 'best' : ''}
                    />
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
                          {const u = $derived(data.byWeapon.get(c.metric))}
                          {const best = $derived(isBestWeapon(c.metric, w, p.steam))}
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
          {/snippet}
        </DataTable>
      {/if}
  </div>
</div>

<style>
  :global(.aim-weapon-table) tr.weapon-type-head th {
    text-align: left;
    font-weight: 600;
  }
  :global(.aim-weapon-table) td.weapon-cell {
    padding-left: 1.25rem;
  }
  /* The player's summary cells (the totals and time values) are muted against the weapon rows beneath them. */
  :global(.aim-weapon-table) tr.player-row td.num {
    color: var(--muted, currentColor);
  }
</style>
