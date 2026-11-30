<script>
  import { fmtInt, fmtPercent, S } from 'spectra/helpers';
  import { EmptyTableRow, MetricCell, MetricTd } from 'spectra/helpers';
  import { splitTable, sortRows, toggleSortStack, SortTh } from 'spectra/helpers';
  // Weapons (builtin profile panel): kills, damage, headshots and the hit-location
  // share per weapon, each cell one stored partitioned read for the context's player
  // (the dim is the weapon; the hit-location dim is "weapon · hitgroup"). The top
  // rows are chosen by kills, then damage, then name (DEFAULT_SORT); the header
  // sort (the shared rule, toggleSortStack) orders those rows. Weapon damage is a
  // tick-join builtin (ruling 24). The hit shares are drawn as pie (donut) charts; the
  // view computes nothing: every value is a fetched metric cell.
  import { dimsOf } from 'spectra/helpers';

  let { spectra, context } = $props();
  const steamId = $derived(context.steamId);

  // The count and share columns, in column order; the percent ones are already scaled.
  const SEEDS = [
    'weapon_kills',
    'weapon_damage',
    'weapon_headshots',
    'weapon_hs_pct',
    'weapon_shots',
    'weapon_hits',
    'weapon_accuracy',
  ];
  const PERCENT = new Set(['weapon_hs_pct', 'weapon_accuracy']);
  const LABEL = {
    weapon_kills: S.profiles.thKills,
    weapon_damage: S.profiles.thDamage,
    weapon_headshots: S.profiles.colHsHead,
    weapon_hs_pct: S.profiles.thHsPct,
    weapon_shots: S.profiles.thShots,
    weapon_hits: S.profiles.thHits,
    weapon_accuracy: S.profiles.thAccuracy,
  };
  const cellFormat = (name) => (PERCENT.has(name) ? fmtPercent : fmtInt);
  const HIT = 'weapon_hit_location';
  const TOP = 8;
  // The stored body hit groups as columns: [stored name, catalog label]. The Generic and
  // Unknown groups are not surfaced.
  const HIT_GROUPS = S.profiles.hitGroupOrder.split(',').map((g) => [g, S.profiles[`hit${g}`]]);
  const COLSPAN = 1 + SEEDS.length + HIT_GROUPS.length;

  const table = splitTable(() => ({ spectra, steamId, seeds: [...SEEDS, HIT] }));
  const sweep = table.sweep;
  const defs = $derived(table.defs);
  const reads = $derived(table.reads);
  const { cellFor, rawValue } = table;

  // The rule that picks the top rows: kills desc, then damage desc, then weapon
  // name asc. The stack's last entry is the primary key (see sortRows).
  const DEFAULT_SORT = [
    { key: 'weapon', desc: false },
    { key: 'weapon_damage', desc: true },
    { key: 'weapon_kills', desc: true },
  ];
  // The header sort the reader picked; it orders the rows already chosen.
  let sortStack = $state(DEFAULT_SORT);
  const sortKey = $derived(sortStack[sortStack.length - 1].key);
  const sortDesc = $derived(sortStack[sortStack.length - 1].desc);
  const ariaSort = (key) => (sortKey !== key ? 'none' : sortDesc ? 'descending' : 'ascending');

  // The weapon rows come from the three weapon seeds only (the hit-location dims
  // are "weapon · hitgroup", not weapons).
  // Pair each weapon with its hit-location row dims: weapon -> (hitgroup -> dim).
  // A weapon with no row for a group has no entry; that group has no hits, so its circle is empty.
  const hitDims = $derived.by(() => {
    const byWeapon = new Map();
    for (const r of reads.get(HIT)?.rows ?? []) {
      // Split at the last separator: a weapon name may itself contain ' · '.
      const dim = String(r.dim);
      const at = dim.lastIndexOf(' · ');
      if (at < 0) continue;
      const weapon = dim.slice(0, at);
      const group = dim.slice(at + 3);
      if (!group) continue;
      if (!byWeapon.has(weapon)) byWeapon.set(weapon, new Map());
      byWeapon.get(weapon).set(group, r.dim);
    }
    return byWeapon;
  });
  // The sort value of one weapon for a key: the name, a weapon metric, or a hit
  // group ("hit:Head"). A missing value sorts last (sortRows).
  function valueOf(key, weapon) {
    if (key === 'weapon') return weapon;
    if (key.startsWith('hit:')) {
      const dim = hitDims.get(weapon)?.get(key.slice(4));
      return dim == null ? null : rawValue(HIT, dim);
    }
    return rawValue(key, weapon);
  }
  // The top rows are chosen by the default rule; the reader's header sort orders them.
  const weapons = $derived(
    sortRows(sortRows(dimsOf(reads, SEEDS), DEFAULT_SORT, valueOf).slice(0, TOP), sortStack, valueOf),
  );
  const empty = $derived(table.empty);

  // The circle's share: a stored value, or 0 for a group with no hit row (an empty circle,
  // not a dash). Any other state (a chip) is not drawn as a circle.
  function pieValue(pres) {
    if (pres.kind === 'value') return pres.value;
    if (pres.kind === 'nodata') return 0;
    return null;
  }

  function onSort(key) {
    sortStack = toggleSortStack(sortStack, key);
  }
</script>

<div>
  <h2>{S.profiles.weaponsPrefix}<span class="muted">{S.profiles.topPrefix}{weapons.length})</span></h2>
  <div class="table-scroll">
    <table class="data-table prof-weapons">
      <thead>
        <tr>
          <SortTh label={S.profiles.thWeapon} ariaSort={ariaSort('weapon')} active={sortKey === 'weapon'} desc={sortDesc} onclick={() => onSort('weapon')} />
          {#each SEEDS as name (name)}
            <SortTh label={LABEL[name]} cls="num" title={defs.get(name)?.doc} ariaSort={ariaSort(name)} active={sortKey === name} desc={sortDesc} onclick={() => onSort(name)} />
          {/each}
          {#each HIT_GROUPS as [group, label] (group)}
            <SortTh label={label} cls="num" title={defs.get(HIT)?.doc} ariaSort={ariaSort(`hit:${group}`)} active={sortKey === `hit:${group}`} desc={sortDesc} onclick={() => onSort(`hit:${group}`)} />
          {/each}
        </tr>
      </thead>
      <tbody>
        {#each weapons as w (w)}
          <tr>
            <td class="mono">{w}</td>
            {#each SEEDS as name (name)}
              {@const p = cellFor(name, w)}
              <MetricTd pres={p} format={cellFormat(name)} chip={sweep.chip(defs.get(name))} />
            {/each}
            {#each HIT_GROUPS as [group, label] (group)}
              {@const dim = hitDims.get(w)?.get(group) ?? ''}
              {@const pres = cellFor(HIT, dim)}
              {@const pie = pieValue(pres)}
              <td class="num">
                {#if pie != null}
                  <svg class="prof-pie" viewBox="0 0 36 36" role="img" aria-label="{label}: {fmtPercent(pie)}">
                    <title>{label}: {fmtPercent(pie)}</title>
                    <circle class="prof-pie-track" cx="18" cy="18" r="15.915" />
                    <circle class="prof-pie-slice" cx="18" cy="18" r="15.915" pathLength="100" stroke-dasharray="{pie} 100" transform="rotate(-90 18 18)" />
                  </svg>
                {:else}
                  <MetricCell {pres} format={fmtPercent} chip={sweep.chip(defs.get(HIT))} />
                {/if}
              </td>
            {/each}
          </tr>
        {:else}
          <EmptyTableRow colspan={COLSPAN} {empty} text={S.profiles.noWeapons} chip={sweep.chip(empty?.def)} />
        {/each}
      </tbody>
    </table>
  </div>
</div>

<style>
  .prof-pie {
    width: 24px;
    height: 24px;
    display: inline-block;
    vertical-align: middle;
  }
  .prof-pie-track,
  .prof-pie-slice {
    fill: none;
    stroke-width: 6;
  }
  .prof-pie-track {
    stroke: var(--border);
  }
  .prof-pie-slice {
    stroke: var(--accent);
  }
</style>
