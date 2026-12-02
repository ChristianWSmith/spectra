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
    'career_side_rounds',
    'career_side_win_pct',
    'career_side_adr',
    'career_side_apr',
    'career_side_kast',
    'career_side_kd',
    'career_side_kpr',
    'career_side_dpr',
  ];

  const table = splitTable(() => ({ spectra, steamId, seeds: SEEDS }));
  const sweep = table.sweep;
  const defs = $derived(table.defs);
  const reads = $derived(table.reads);
  const { cellFor } = table;

  const hasDim = (dim) => SEEDS.some((n) => reads.get(n)?.rows?.some((r) => r.dim === dim));
  // The two sides draw at once; a side with no data is dropped only once the reads have settled.
  const sideRows = $derived(table.pendingOf(SEEDS) ? ['ct', 't'] : ['ct', 't'].filter(hasDim));
  const empty = $derived(table.empty);
</script>

<div class="prof-sides">
  <h2>{S.profiles.sidesHeading}</h2>
  <div class="table-scroll">
    <table class="data-table">
      <thead>
        <tr>
          <th scope="col">{S.profiles.thSide}</th>
          <th scope="col" class="num" title={defs.get('career_side_rounds')?.doc}>{S.profiles.thRounds}</th>
          <th scope="col" class="num" title={defs.get('career_side_win_pct')?.doc}>{S.profiles.thWinPct}</th>
          <th scope="col" class="num" title={defs.get('career_side_adr')?.doc}>{S.profiles.thAdr}</th>
          <th scope="col" class="num" title={defs.get('career_side_apr')?.doc}>{S.profiles.thApr}</th>
          <th scope="col" class="num" title={defs.get('career_side_kast')?.doc}>{S.profiles.thKast}</th>
          <th scope="col" class="num" title={defs.get('career_side_kd')?.doc}>{S.profiles.colKdHead}</th>
          <th scope="col" class="num" title={defs.get('career_side_kpr')?.doc}>{S.profiles.thKpr}</th>
          <th scope="col" class="num" title={defs.get('career_side_dpr')?.doc}>{S.profiles.thDpr}</th>
        </tr>
      </thead>
      <tbody>
        {#each sideRows as side (side)}
          {@const c = (name) => cellFor(name, side)}
          <tr>
            <td><span class="chip side {side}">{side.toUpperCase()}</span></td>
            {#each [['career_side_rounds', fmtInt], ['career_side_win_pct', fmtPercent], ['career_side_adr', fmt1], ['career_side_apr', fmt2], ['career_side_kast', fmtPercent], ['career_side_kd', fmt2], ['career_side_kpr', fmt2], ['career_side_dpr', fmt2]] as [name, fmt] (name)}
              {@const p = c(name)}
              <MetricTd pres={p} format={(v) => fmt(v)} chip={sweep.chip(defs.get(name))} />
            {/each}
          </tr>
        {:else}
          <EmptyTableRow colspan={9} {empty} text={S.profiles.noSides} chip={sweep.chip(empty?.def)} />
        {/each}
      </tbody>
    </table>
  </div>
</div>
