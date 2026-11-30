<script>
  import { compareAsc, fmtInt, fmtPercent, S } from 'spectra/helpers';
  import { EmptyTableRow } from 'spectra/helpers';
  import { splitTable } from 'spectra/helpers';
  // Weapons (builtin profile panel): kills, damage, headshots and the hit-location
  // share per weapon, each cell one stored partitioned read for the context's player
  // (the dim is the weapon; the hit-location dim is "weapon · hitgroup"). Top rows by
  // kills, then damage, then name. Weapon damage is a tick-join builtin (ruling 24).
  // The view computes nothing: every value is a fetched metric cell.
  import { MetricTd } from 'spectra/helpers';
  import { dimsOf } from 'spectra/helpers';

  let { spectra, context } = $props();
  const steamId = $derived(context.steamId);

  const SEEDS = ['weapon_kills', 'weapon_damage', 'weapon_headshots'];
  const HIT = 'weapon_hit_location';
  const TOP = 8;
  // The stored hit groups as columns: [stored name, catalog label].
  const HIT_GROUPS = S.profiles.hitGroupOrder.split(',').map((g) => [g, S.profiles[`hit${g}`]]);
  const COLSPAN = 1 + SEEDS.length + HIT_GROUPS.length;

  const table = splitTable(() => ({ spectra, steamId, seeds: [...SEEDS, HIT] }));
  const sweep = table.sweep;
  const defs = $derived(table.defs);
  const reads = $derived(table.reads);
  const { cellFor, rawValue } = table;

  // The weapon rows come from the three weapon seeds only (the hit-location dims
  // are "weapon · hitgroup", not weapons). Kills desc, then damage desc, then
  // weapon name asc; the top rows only.
  const weapons = $derived(
    dimsOf(reads, SEEDS)
      .map((weapon) => ({
        weapon,
        kills: rawValue('weapon_kills', weapon),
        damage: rawValue('weapon_damage', weapon),
      }))
      .sort(
        (a, b) =>
          (b.kills ?? -1) - (a.kills ?? -1) ||
          (b.damage ?? -1) - (a.damage ?? -1) ||
          compareAsc(a.weapon, b.weapon),
      )
      .slice(0, TOP),
  );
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
  const empty = $derived(table.empty);
</script>

<div>
  <h2>{S.profiles.weaponsPrefix}<span class="muted">{S.profiles.topPrefix}{weapons.length})</span></h2>
  <div class="table-scroll">
    <table class="data-table">
      <thead>
        <tr>
          <th scope="col">{S.profiles.thWeapon}</th>
          <th scope="col" class="num" title={defs.get('weapon_kills')?.doc}>{S.profiles.thKills}</th>
          <th scope="col" class="num" title={defs.get('weapon_damage')?.doc}>{S.profiles.thDamage}</th>
          <th scope="col" class="num" title={defs.get('weapon_headshots')?.doc}>{S.profiles.colHsHead}</th>
          {#each HIT_GROUPS as [, label] (label)}
            <th scope="col" class="num" title={defs.get(HIT)?.doc}>{label}</th>
          {/each}
        </tr>
      </thead>
      <tbody>
        {#each weapons as w (w.weapon)}
          <tr>
            <td class="mono">{w.weapon}</td>
            {#each SEEDS as name (name)}
              {@const p = cellFor(name, w.weapon)}
              <MetricTd pres={p} format={(v) => fmtInt(v)} chip={sweep.chip(defs.get(name))} />
            {/each}
            {#each HIT_GROUPS as [group] (group)}
              {@const dim = hitDims.get(w.weapon)?.get(group) ?? ''}
              <MetricTd pres={cellFor(HIT, dim)} format={fmtPercent} chip={sweep.chip(defs.get(HIT))} />
            {/each}
          </tr>
        {:else}
          <EmptyTableRow colspan={COLSPAN} {empty} text={S.profiles.noWeapons} chip={sweep.chip(empty?.def)} />
        {/each}
      </tbody>
    </table>
  </div>
</div>
