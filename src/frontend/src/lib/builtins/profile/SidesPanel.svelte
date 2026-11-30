<script>
  import { fmt1, fmt2, fmtInt, fmtPercent, S } from 'spectra/helpers';
  import { EmptyTableRow } from 'spectra/helpers';
  import { splitTable } from 'spectra/helpers';
  // CT / T breakdown (builtin profile panel): rounds, round win %, ADR, KAST %
  // and K/D per side, each cell one stored partitioned read for the context's
  // player (the dim is the side).
  import { MetricTd } from 'spectra/helpers';

  let { spectra, context } = $props();
  const steamId = $derived(context.steamId);

  const SEEDS = [
    'side_rounds',
    'side_win_pct',
    'side_adr',
    'side_apr',
    'side_kast',
    'side_kd',
    'side_kpr',
    'side_dpr',
    'side_plus_minus',
  ];

  const table = splitTable(() => ({ spectra, steamId, seeds: SEEDS }));
  const sweep = table.sweep;
  const defs = $derived(table.defs);
  const reads = $derived(table.reads);
  const { cellFor } = table;

  const hasDim = (dim) => SEEDS.some((n) => reads.get(n)?.rows?.some((r) => r.dim === dim));
  const sideRows = $derived(['ct', 't'].filter(hasDim));
  const empty = $derived(table.empty);
</script>

<div class="prof-sides">
  <h2>{S.profiles.sidesHeading}</h2>
  <div class="table-scroll">
    <table class="data-table">
      <thead>
        <tr>
          <th scope="col">{S.profiles.thSide}</th>
          <th scope="col" class="num" title={defs.get('side_rounds')?.doc}>{S.profiles.thRounds}</th>
          <th scope="col" class="num" title={defs.get('side_win_pct')?.doc}>{S.profiles.thWinPct}</th>
          <th scope="col" class="num" title={defs.get('side_adr')?.doc}>{S.profiles.thAdr}</th>
          <th scope="col" class="num" title={defs.get('side_apr')?.doc}>{S.profiles.thApr}</th>
          <th scope="col" class="num" title={defs.get('side_kast')?.doc}>{S.profiles.thKast}</th>
          <th scope="col" class="num" title={defs.get('side_kd')?.doc}>{S.profiles.colKdHead}</th>
          <th scope="col" class="num" title={defs.get('side_kpr')?.doc}>{S.profiles.thKpr}</th>
          <th scope="col" class="num" title={defs.get('side_dpr')?.doc}>{S.profiles.thDpr}</th>
          <th scope="col" class="num" title={defs.get('side_plus_minus')?.doc}>{S.profiles.thPlusMinus}</th>
        </tr>
      </thead>
      <tbody>
        {#each sideRows as side (side)}
          {@const c = (name) => cellFor(name, side)}
          <tr>
            <td><span class="chip side {side}">{side.toUpperCase()}</span></td>
            {#each [['side_rounds', fmtInt], ['side_win_pct', fmtPercent], ['side_adr', fmt1], ['side_apr', fmt2], ['side_kast', fmtPercent], ['side_kd', fmt2], ['side_kpr', fmt2], ['side_dpr', fmt2], ['side_plus_minus', fmtInt]] as [name, fmt] (name)}
              {@const p = c(name)}
              <MetricTd pres={p} format={(v) => fmt(v)} chip={sweep.chip(defs.get(name))} />
            {/each}
          </tr>
        {:else}
          <EmptyTableRow colspan={10} {empty} text={S.profiles.noSides} chip={sweep.chip(empty?.def)} />
        {/each}
      </tbody>
    </table>
  </div>
</div>
