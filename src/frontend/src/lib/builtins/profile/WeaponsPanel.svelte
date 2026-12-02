<script>
  import { fmtPercent, S } from 'spectra/helpers';
  import { EmptyTableRow, MetricCell, MetricTd } from 'spectra/helpers';
  import { WeaponCell, loadIconManifest } from 'spectra/helpers';
  import { splitTable, sortRows, sortHeaders, SortTh, whileCurrent } from 'spectra/helpers';
  // Weapons (builtin profile panel): the headshot and accuracy rates and the hit-location
  // share per weapon (the kill, damage, shot and hit counts pick the top rows and are not shown), each cell one stored partitioned read for the context's player
  // (the dim is the weapon; the hit-location dim is "weapon · hitgroup"). The top
  // rows are chosen by kills, then damage, then name (DEFAULT_SORT); the header
  // sort (sortHeaders: a column's default direction, then the flip) orders those rows. Weapon damage is a
  // tick-join builtin (ruling 24). The hit shares are drawn as pie (donut) charts; the
  // view computes nothing: every value is a fetched metric cell.
  import { dimsOf } from 'spectra/helpers';

  let { spectra, context } = $props();
  const steamId = $derived(context.steamId);

  // The metrics read for the weapon rows. Only the rates are shown; the counts pick the top rows.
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
  const TOP = 8;
  // The stored body hit groups as columns: [stored name, catalog label]. The Generic and
  // Unknown groups are not surfaced.
  const HIT_GROUPS = S.profiles.hitGroupOrder.split(',').map((g) => [g, S.profiles[`hit${g}`]]);
  const COLSPAN = 1 + SHOWN.length + HIT_GROUPS.length;

  const table = splitTable(() => ({ spectra, steamId, seeds: [...SEEDS, HIT] }));
  const sweep = table.sweep;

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
  const defs = $derived(table.defs);
  const reads = $derived(table.reads);
  const { cellFor, rawValue } = table;

  // The rule that picks the top rows: kills desc, then damage desc, then weapon
  // name asc. The stack's last entry is the primary key (see sortRows).
  const DEFAULT_SORT = [
    { key: 'weapon', desc: false },
    { key: 'career_weapon_damage', desc: true },
    { key: 'career_weapon_kills', desc: true },
  ];
  // The header sort the reader picked; it orders the rows already chosen.
  const head = sortHeaders(DEFAULT_SORT, { weapon: false });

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
    sortRows(sortRows(dimsOf(reads, SEEDS), DEFAULT_SORT, valueOf).slice(0, TOP), head.stack, valueOf),
  );
  const empty = $derived(table.empty);

  // The circle's share: a stored value, or 0 for a group with no hit row (an empty circle,
  // not a dash). Any other state (a chip) is not drawn as a circle.
  function pieValue(pres) {
    if (pres.kind === 'value') return pres.value;
    if (pres.kind === 'nodata') return 0;
    return null;
  }

</script>

<div>
  <h2>{S.profiles.weaponsPrefix}<span class="muted">{S.profiles.topPrefix}{weapons.length})</span></h2>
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
        {#each weapons as w (w)}
          <tr>
            <td class="mono"><WeaponCell name={w} manifest={icons} /></td>
            {#each SHOWN as name (name)}
              {@const p = cellFor(name, w)}
              <MetricTd pres={p} format={fmtPercent} chip={sweep.chip(defs.get(name))} />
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
          {#if !table.pendingOf(SEEDS)}<EmptyTableRow colspan={COLSPAN} {empty} text={S.profiles.noWeapons} chip={sweep.chip(empty?.def)} />{/if}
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
