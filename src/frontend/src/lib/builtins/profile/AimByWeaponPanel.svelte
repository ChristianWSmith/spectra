<script>
  import { S, cellFormat, compareAsc, dimsOf, MetricTd, splitTable } from 'spectra/helpers';
  import { WeaponCell, liveIconManifest, LoadMore, createPager, isWorldWeapon } from 'spectra/helpers';
  // Aim by weapon (builtin profile panel, DESIGN 5.12 P8): the aim time-to-damage and
  // time-to-kill per weapon for the context's player, all time — the Aim tab's Speed
  // sub-tab, where the table draws its own heading (the sub-tab shares several panels), one row per
  // weapon (the dim). The view orders, labels
  // and formats the fetched values; it computes nothing. The rows page 10 at a time
  // (LoadMore); the table draws its headers while the reads are in flight, and the
  // rows fill in as they arrive.

  let { spectra, context } = $props();
  const steamId = $derived(context.steamId);

  // The by-weapon rows, one metric per column.
  const BY_WEAPON = ['career_aim_ttd_ms_by_weapon', 'career_aim_ttk_ms_by_weapon'];

  const table = splitTable(() => ({ spectra, steamId, seeds: [...BY_WEAPON] }));

  // The rows page: every fetched weapon is listed, one default page at a time (paging.svelte.js).
  const pager = createPager();

  // The icon manifest, loaded once for the view: the weapon cells draw the gun icon, or the name
  // when there is none (null until it loads).
  const iconHolder = liveIconManifest();
  const icons = $derived(iconHolder.value);
  const defs = $derived(table.defs);
  const reads = $derived(table.reads);
  const { cellFor } = table;

  // The unit each row shows after its value (the catalog titles carry none).
  const UNITS = {
    career_aim_ttd_ms_by_weapon: ' ms',
    career_aim_ttk_ms_by_weapon: ' ms',
  };
  // The weapons with a by-weapon value, by name — never the World pseudo-weapon
  // (isWorldWeapon): a weapon statistic never surfaces it.
  const weapons = $derived(dimsOf(reads, BY_WEAPON).filter((w) => !isWorldWeapon(w)).sort(compareAsc));
  const rows = $derived(pager.take(weapons));

</script>

<div>
  {#if weapons.length || table.pendingOf(BY_WEAPON)}
    <h2>{S.profilePanels.aimByWeaponHeading}</h2>
    <div class="table-scroll">
      <table class="data-table prof-aim-weapons">
        <thead>
          <tr>
            <th scope="col">{S.profiles.thWeapon}</th>
            <th scope="col" class="num" title={defs.get(BY_WEAPON[0])?.doc}>{S.profiles.thTimeToDamage}</th>
            <th scope="col" class="num" title={defs.get(BY_WEAPON[1])?.doc}>{S.profiles.thTimeToKill}</th>
          </tr>
        </thead>
        <tbody>
          {#each rows as w (w)}
            <tr>
              <td class="mono"><WeaponCell name={w} manifest={icons} /></td>
              {#each BY_WEAPON as name (name)}
                <MetricTd pres={cellFor(name, w)} format={cellFormat(defs, name, UNITS[name])} />
              {/each}
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
  {/if}
  <LoadMore {pager} total={weapons.length} />
</div>
