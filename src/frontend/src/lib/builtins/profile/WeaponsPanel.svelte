<script>
  import { ProfileBasis } from 'spectra/helpers';
  import { fmtInt, fmtPercent, S } from 'spectra/helpers';
  import { EmptyTableRow } from 'spectra/helpers';
  import { splitTable, sortRows, toggleSortStack, SortTh } from 'spectra/helpers';
  // Weapons (builtin profile panel): kills, damage, headshots and the hit-location
  // share per weapon, each cell one stored partitioned read for the context's player
  // (the dim is the weapon; the hit-location dim is "weapon · hitgroup"). The top
  // rows are chosen by kills, then damage, then name (DEFAULT_SORT); the header
  // sort (the shared rule, toggleSortStack) orders those rows. Weapon damage is a
  // tick-join builtin (ruling 24). The view computes nothing: every value is a
  // fetched metric cell.
  import { MetricTd } from 'spectra/helpers';
  import { dimsOf } from 'spectra/helpers';

  let { spectra, context } = $props();
  const steamId = $derived(context.steamId);

  const SEEDS = ['weapon_kills', 'weapon_damage', 'weapon_headshots'];
  const HIT = 'weapon_hit_location';
  const TOP = 8;
  // The stored hit groups as columns: [stored name, catalog label].
  const HIT_GROUPS = S.profiles.hitGroupOrder.split(',').map((g) => [g, S.profiles[`hit${g}`]]);
  // The two groups hidden by default (PF-01): a reader sees the rest, and the toggle
  // below shows these two. Nothing is dropped; the default set keeps the table within
  // the default width.
  const SECONDARY = S.profiles.hitSecondaryGroups.split(',');
  let showSecondary = $state(false);
  const hitCols = $derived(showSecondary ? HIT_GROUPS : HIT_GROUPS.filter(([g]) => !SECONDARY.includes(g)));
  const COLSPAN = $derived(1 + SEEDS.length + hitCols.length);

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
  // A weapon with no row for a group has no entry, and its cell is the dash.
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

  function onSort(key) {
    sortStack = toggleSortStack(sortStack, key);
  }
  // Hiding the secondary groups also drops a header sort on one of them (it has no header left).
  function toggleSecondary() {
    showSecondary = !showSecondary;
    if (!showSecondary && sortStack.some((e) => SECONDARY.some((g) => e.key === `hit:${g}`))) sortStack = DEFAULT_SORT;
  }
</script>

<div>
  <h2>{S.profiles.weaponsPrefix}<span class="muted">{S.profiles.topPrefix}{weapons.length})</span></h2>
  <ProfileBasis />
  <div class="table-scroll">
    <table class="data-table">
      <thead>
        <tr>
          <SortTh label={S.profiles.thWeapon} ariaSort={ariaSort('weapon')} active={sortKey === 'weapon'} desc={sortDesc} onclick={() => onSort('weapon')} />
          <SortTh label={S.profiles.thKills} cls="num" title={defs.get('weapon_kills')?.doc} ariaSort={ariaSort('weapon_kills')} active={sortKey === 'weapon_kills'} desc={sortDesc} onclick={() => onSort('weapon_kills')} />
          <SortTh label={S.profiles.thDamage} cls="num" title={defs.get('weapon_damage')?.doc} ariaSort={ariaSort('weapon_damage')} active={sortKey === 'weapon_damage'} desc={sortDesc} onclick={() => onSort('weapon_damage')} />
          <SortTh label={S.profiles.colHsHead} cls="num" title={defs.get('weapon_headshots')?.doc} ariaSort={ariaSort('weapon_headshots')} active={sortKey === 'weapon_headshots'} desc={sortDesc} onclick={() => onSort('weapon_headshots')} />
          {#each hitCols as [group, label] (label)}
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
              <MetricTd pres={p} format={(v) => fmtInt(v)} chip={sweep.chip(defs.get(name))} />
            {/each}
            {#each hitCols as [group] (group)}
              {@const dim = hitDims.get(w)?.get(group) ?? ''}
              <MetricTd pres={cellFor(HIT, dim)} format={fmtPercent} chip={sweep.chip(defs.get(HIT))} />
            {/each}
          </tr>
        {:else}
          <EmptyTableRow colspan={COLSPAN} {empty} text={S.profiles.noWeapons} chip={sweep.chip(empty?.def)} />
        {/each}
      </tbody>
    </table>
  </div>
  <button type="button" class="hit-toggle" aria-expanded={showSecondary} onclick={toggleSecondary}>
    {showSecondary ? S.profiles.weaponsHideSecondary : S.profiles.weaponsShowSecondary}
  </button>
</div>
