<script>
  import { whileCurrent, S, fmtMetric, readDimUnit, dimPres, sortRows, SQL_ROSTER, STATE_WORD, DASH } from 'spectra/helpers';
  import { EmptyNote } from 'spectra/helpers';
  // The buy-class matrix (DESIGN 6.7), the Economy tab's Buy classes sub-tab (owner ruling R-MX): the
  // buy classes in order down the rows, the two sides across, and each cell's stored rounds, round win
  // rate and average equipment for the picked player. The player picker sits above the matrix.
  // Mounted by the Economy composer with this frame's context (the match).
  let { spectra, context } = $props();

  const BUY_CLASSES = [
    { key: 'save', label: S.economy.classSave },
    { key: 'pistol', label: S.economy.classPistol },
    { key: 'eco', label: S.economy.classEco },
    { key: 'force', label: S.economy.classForce },
    { key: 'full', label: S.economy.classFull },
  ];
  const BUY_METRICS = [
    { metric: 'match_buy_class_rounds', format: 'int' },
    { metric: 'match_buy_class_win_rate', format: 'percent' },
    { metric: 'match_buy_class_avg_equip', format: 'currency' },
  ];
  const BUY_SIDES = ['ct', 't'];
  const SIDE_RANK = { ct: 0, t: 1 };
  const sideLabel = (side) => (side === 'ct' ? S.match.sideCt : S.match.sideT);

  let buy = $state(null);
  let buyPick = $state('');

  async function loadBuy(matchId) {
    const [roster, ...units] = await Promise.all([
      spectra.query(SQL_ROSTER),
      ...BUY_METRICS.map((m) => readDimUnit(spectra, m.metric)),
    ]);
    const players = sortRows(
      roster.rows.map((r) => ({ steam: r[0], name: r[1] || r[0], side: r[2] })),
      [{ key: 'name' }, { key: 'side' }],
      (key, p) => (key === 'side' ? (p.side in SIDE_RANK ? SIDE_RANK[p.side] : 2) : p.name),
    );
    return { matchId, players, units: new Map(BUY_METRICS.map((m, i) => [m.metric, units[i]])) };
  }

  $effect(() =>
    whileCurrent((isCurrent) => {
      const matchId = context.matchId;
      buy = null;
      if (matchId == null) return;
      spectra.loadThen(isCurrent, loadBuy(matchId), (d) => {
        buy = d;
        buyPick = d.players.length ? d.players[0].steam : '';
      });
    }),
  );

  // The picked player (the first of the team order until one is picked).
  const buyWho = $derived(buy ? buy.players.find((p) => p.steam === buyPick) ?? buy.players[0] ?? null : null);

  // One stored cell: the value in its format, a dash where the read holds no row, or the state word.
  function buyText(steam, cls, side, m) {
    const p = dimPres(buy.units.get(m.metric), steam, cls + '|' + side);
    if (p.kind === 'value') return fmtMetric(p.value, m.format);
    if (p.kind === 'nodata') return DASH;
    return STATE_WORD[p.state] || p.state;
  }
</script>

{#if buy}
  <section class="econ-buy">
    <h2>{S.economy.buyClassHeading}</h2>
    {#if !buyWho}
      <EmptyNote>{S.economy.buyClassNoData}</EmptyNote>
    {:else}
      <label class="econ-buy-pick">
        {S.economy.buyClassPlayer}
        <select bind:value={buyPick}>
          {#each buy.players as p (p.steam)}
            <option value={p.steam}>{p.name}</option>
          {/each}
        </select>
      </label>
      <p class="muted">{S.fill(S.economy.buyClassSummary, { name: buyWho.name })}</p>
      <div class="table-scroll">
        <table class="data-table buy-matrix">
          <thead>
            <tr>
              <th scope="col" rowspan="2">{S.economy.buyClassClass}</th>
              {#each BUY_SIDES as side (side)}
                <th scope="col" colspan="3">{sideLabel(side)}</th>
              {/each}
            </tr>
            <tr>
              {#each BUY_SIDES as side (side)}
                <th scope="col" class="num">{S.economy.buyClassRounds}</th>
                <th scope="col" class="num">{S.economy.buyClassWinRate}</th>
                <th scope="col" class="num">{S.economy.buyClassAvgEquip}</th>
              {/each}
            </tr>
          </thead>
          <tbody>
            {#each BUY_CLASSES as c (c.key)}
              <tr>
                <th scope="row">{c.label}</th>
                {#each BUY_SIDES as side (side)}
                  {#each BUY_METRICS as m (m.metric)}
                    <td class="num">{buyText(buyWho.steam, c.key, side, m)}</td>
                  {/each}
                {/each}
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
    {/if}
  </section>
{/if}
