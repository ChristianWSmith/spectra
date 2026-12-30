<script>
  import { fmtPercent, S } from 'spectra/helpers';
  import { EmptyTableRow, MetricCell, MetricTd } from 'spectra/helpers';
  import { WeaponCell, liveIconManifest } from 'spectra/helpers';
  import { splitTable, sortRows, sortHeaders, SortTh } from 'spectra/helpers';
  import { dimsOf, valueOrNull, isWorldWeapon } from 'spectra/helpers';
  import { LoadMore, createPager } from 'spectra/helpers';
  // Weapons (builtin profile panel): the headshot and accuracy rates and the hit-location
  // share per weapon — the Aim tab's Accuracy sub-tab (its sub-tab is the heading; the
  // panel draws none). EVERY weapon the reads carry is a row — the World
  // pseudo-weapon is the one exception (isWorldWeapon: a weapon statistic never
  // surfaces it) — (the kill, damage, shot and
  // hit counts are not shown), paged 10 at a time (paging.svelte.js); each cell is one
  // stored partitioned read for the context's player
  // (the dim is the weapon; the hit-location dim is "weapon · hitgroup"). The rows are
  // ordered by kills, then damage, then name (DEFAULT_SORT); the header
  // sort (sortHeaders: a column's default direction, then the flip) re-orders those rows. Weapon damage is a
  // tick-join builtin (ruling 24). The hit shares are drawn as pie (donut) charts; the
  // view computes nothing: every value is a fetched metric cell.

  let { spectra, context } = $props();
  const steamId = $derived(context.steamId);

  // The metrics read for the weapon rows. Only the rates are shown; the counts order them.
  const SEEDS = [
    'career_weapon_kills',
    'career_weapon_damage',
    'career_weapon_headshots',
    'career_weapon_hs_pct',
    'career_weapon_shots',
    'career_weapon_hits',
    'career_weapon_accuracy',
  ];
  const SHOWN = ['career_weapon_hs_pct', 'career_weapon_accuracy'];
  const LABEL = {
    career_weapon_hs_pct: S.profiles.thHsPct,
    career_weapon_accuracy: S.profiles.thAccuracy,
  };
  const HIT = 'career_weapon_hit_location';
  // The stored body hit groups as columns: [stored name, catalog label]. The Generic and
  // Unknown groups are not surfaced.
  const HIT_GROUPS = S.profiles.hitGroupOrder.split(',').map((g) => [g, S.profiles[`hit${g}`]]);
  const COLSPAN = 1 + SHOWN.length + HIT_GROUPS.length;

  const table = splitTable(() => ({ spectra, steamId, seeds: [...SEEDS, HIT] }));
  const sweep = table.sweep;

  // The icon manifest, loaded once for the view: the weapon cells draw the gun icon, or the name
  // when there is none (null until it loads).
  const iconHolder = liveIconManifest();
  const icons = $derived(iconHolder.value);
  const defs = $derived(table.defs);
  const reads = $derived(table.reads);
  const { cellFor, rawValue } = table;

  // The rule that orders the rows: kills desc, then damage desc, then weapon
  // name asc. The stack's last entry is the primary key (see sortRows).
  const DEFAULT_SORT = [
    { key: 'weapon', desc: false },
    { key: 'career_weapon_damage', desc: true },
    { key: 'career_weapon_kills', desc: true },
  ];
  // The header sort the reader picked; it orders the rows.
  const head = sortHeaders(DEFAULT_SORT, { weapon: false });

  // The rows page: every fetched weapon is a row, one default page at a time (paging.svelte.js).
  const pager = createPager();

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
  // Every weapon row is shown, ordered by the default rule (kills desc, damage
  // desc, name asc — the counts are not shown); the reader's header sort re-orders them.
  const weapons = $derived(
    sortRows(sortRows(dimsOf(reads, SEEDS).filter((w) => !isWorldWeapon(w)), DEFAULT_SORT, valueOf), head.stack, valueOf),
  );
  const rows = $derived(pager.take(weapons));
  const empty = $derived(table.empty);

  // The circle's share is the stored value. No data (no hit row, no fabricated 0) and every other state are not a
  // circle: they draw the MetricCell's state dot (the yellow no-data dot, the grey pending dot, the red failed dot).

</script>

<div>
  <h2>{S.profilePanels.weaponsHeading}</h2>
  <div class="table-scroll">
    <table class="data-table prof-weapons">
      <thead>
        <tr>
          <SortTh label={S.profiles.thWeapon} ariaSort={head.ariaSort('weapon')} active={head.key === 'weapon'} desc={head.desc} onclick={() => head.onSort('weapon')} />
          {#each SHOWN as name (name)}
            <SortTh label={LABEL[name]} cls="num" title={defs.get(name)?.doc} ariaSort={head.ariaSort(name)} active={head.key === name} desc={head.desc} onclick={() => head.onSort(name)} />
          {/each}
          {#each HIT_GROUPS as [group, label] (group)}
            <SortTh label={label} cls="num" title={defs.get(HIT)?.doc} ariaSort={head.ariaSort(`hit:${group}`)} active={head.key === `hit:${group}`} desc={head.desc} onclick={() => head.onSort(`hit:${group}`)} />
          {/each}
        </tr>
      </thead>
      <tbody>
        {#each rows as w (w)}
          <tr>
            <td class="mono"><WeaponCell name={w} manifest={icons} /></td>
            {#each SHOWN as name (name)}
              {const p = $derived(cellFor(name, w))}
              <MetricTd pres={p} format={fmtPercent} />
            {/each}
            {#each HIT_GROUPS as [group, label] (group)}
              {const dim = $derived(hitDims.get(w)?.get(group) ?? '')}
              {const pres = $derived(cellFor(HIT, dim))}
              {const pie = $derived(valueOrNull(pres))}
              <td class="num">
                {#if pie != null}
                  <svg class="prof-pie" viewBox="0 0 36 36" role="img" aria-label="{label}: {fmtPercent(pie)}">
                    <title>{label}: {fmtPercent(pie)}</title>
                    <circle class="prof-pie-track" cx="18" cy="18" r="15.915" />
                    <circle class="prof-pie-slice" cx="18" cy="18" r="15.915" pathLength="100" stroke-dasharray="{pie} 100" transform="rotate(-90 18 18)" />
                  </svg>
                {:else}
                  <MetricCell {pres} format={fmtPercent} />
                {/if}
              </td>
            {/each}
          </tr>
        {:else}
          {#if !table.pendingOf(SEEDS)}<EmptyTableRow colspan={COLSPAN} {empty} text={S.profiles.noWeapons} />{/if}
        {/each}
      </tbody>
    </table>
  </div>
  <LoadMore {pager} total={weapons.length} />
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
