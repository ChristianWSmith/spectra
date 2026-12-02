<script>
  import { S, fmtMetric, fmtPercent, compareAsc, dimsOf, MetricTd } from 'spectra/helpers';
  import { splitTable, whileCurrent } from 'spectra/helpers';
  import { WeaponCell, loadIconManifest } from 'spectra/helpers';
  // Aim and engagements (builtin profile panel, DESIGN 5.12 P8): the aim_* values for
  // the context's player, all time. The view orders, labels and formats the fetched
  // values; it computes nothing. Each value is a card (the stat-grid pattern), with its unit.
  import { MetricStatCard, StatCard, MetricCell, CardPile } from 'spectra/helpers';

  let { spectra, context } = $props();
  const steamId = $derived(context.steamId);

  // The crosshair placement card: the median and the spread, two values on one card (the
  // Career ADR card's pattern: the values in a row, a separator between them).
  const CROSSHAIR = ['career_aim_crosshair_median_deg', 'career_aim_crosshair_spread_deg'];
  // The shown cards, in DESIGN order. A string is one metric's card; an array is a
  // multi-value card, one value per name.
  const ROWS = [
    'career_aim_ttd_ms',
    'career_aim_ttk_ms',
    'career_aim_ttfs_ms',
    CROSSHAIR,
    'career_aim_accuracy',
    'career_aim_head_accuracy',
    'career_aim_spray_accuracy',
    'career_aim_spotted_accuracy',
    'career_aim_spotted_head_accuracy',
    'career_counter_strafe_rate',
  ];
  // The by-weapon rows: one table under the cards, a row per weapon (the dim).
  const BY_WEAPON = ['career_aim_ttd_ms_by_weapon', 'career_aim_ttk_ms_by_weapon'];

  const table = splitTable(() => ({ spectra, steamId, seeds: [...ROWS.flat(), ...BY_WEAPON] }));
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
  const { cellFor } = table;

  // The unit each row shows after its value (the catalog titles carry none).
  const UNITS = {
    career_aim_ttd_ms: ' ms',
    career_aim_ttk_ms: ' ms',
    career_aim_ttfs_ms: ' ms',
    career_aim_crosshair_median_deg: '°',
    career_aim_crosshair_spread_deg: '°',
    career_aim_ttd_ms_by_weapon: ' ms',
    career_aim_ttk_ms_by_weapon: ' ms',
  };
  // The weapons with a by-weapon value, by name.
  const weapons = $derived(dimsOf(reads, BY_WEAPON).sort(compareAsc));

  // A card formats the percent-scaled value (fmtPercent); other formats go through fmtMetric.
  const cellFormat = (name) => {
    const f = defs.get(name)?.format;
    const unit = UNITS[name] ?? '';
    return f === 'percent' ? (v) => fmtPercent(v) : (v) => fmtMetric(v, f) + (Number.isFinite(v) ? unit : '');
  };
</script>

<div>
  <CardPile cls="prof-aim" label={S.profiles.aimHeading}>
    {#each ROWS as row (Array.isArray(row) ? row[0] : row)}
      {#if Array.isArray(row)}
        <StatCard label={S.profiles.aimCrosshairHeading} labelTitle={defs.get(row[0])?.doc} title={defs.get(row[0])?.doc}>
          {#snippet valueSlot()}
            {#each row as name, i (name)}
              {#if i > 0}<span class="prof-pair-sep">{S.profiles.p1PairSep}</span>{/if}
              <MetricCell pres={cellFor(name, '')} format={cellFormat(name)} chip={sweep.chip(defs.get(name))} />
            {/each}
          {/snippet}
        </StatCard>
      {:else}
        <MetricStatCard name={row} {defs} pres={cellFor(row, '')} chip={sweep.chip(defs.get(row))} format={cellFormat(row)} />
      {/if}
    {/each}
  </CardPile>
  {#if weapons.length || table.pendingOf(BY_WEAPON)}
    <h3>{S.profiles.aimByWeaponHeading}</h3>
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
          {#each weapons as w (w)}
            <tr>
              <td class="mono"><WeaponCell name={w} manifest={icons} /></td>
              {#each BY_WEAPON as name (name)}
                <MetricTd pres={cellFor(name, w)} format={cellFormat(name)} chip={sweep.chip(defs.get(name))} />
              {/each}
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
  {/if}
</div>

<style>
  .prof-pair-sep {
    margin: 0 4px;
  }
</style>
