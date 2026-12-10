<script>
  // The map XvY panel (builtin map-xvy): one table per side's perspective. Rows are the side's
  // own alive players, columns the enemy's alive players. A cell is the share of the map's
  // counted rounds that side won from that state, with the rounds that reached the state (n).
  // A round reaches a state at its freeze-end roster and after each kill (the alive-count
  // substrate). A cell no round reached is a dash.
  import { S, DASH, fmtMetric, liveMetrics, whileCurrent } from 'spectra/helpers';

  let { spectra, context } = $props();
  const mapName = $derived(context?.mapName || '');
  const NAME = 'map_xvy_win_pct';

  let reads = $state(new Map());
  const sweep = liveMetrics();
  $effect(() =>
    whileCurrent((isCurrent) => {
      sweep.reload;
      const map = mapName;
      reads = new Map();
      if (!map) return;
      spectra.readMetricsAsReady([NAME], (name, read) => {
        if (isCurrent()) reads = new Map(reads).set(name, read);
      });
    }),
  );

  // The fresh rows; each row carries its side (subject) and its state (dim "own v enemy").
  const rows = $derived.by(() => {
    const r = reads.get(NAME);
    return r && r.state === 'fresh' && Array.isArray(r.rows) ? r.rows : [];
  });
  // The largest alive count in the data, at least one, so the grid covers every state drawn.
  const top = $derived(
    Math.max(
      1,
      ...rows.flatMap((r) => String(r.dim).split('v').map((x) => Number(x)).filter((x) => Number.isFinite(x))),
    ),
  );
  const counts = $derived(Array.from({ length: top + 1 }, (_, i) => top - i));
  const low = $derived(Array.from({ length: top + 1 }, (_, i) => i));
  function cellOf(side, own, enemy) {
    return rows.find((r) => r.subject === side && r.dim === `${own}v${enemy}`) || null;
  }
  const sideTitle = (side) => (side === 'ct' ? S.maps.xvyCtTitle : S.maps.xvyTTitle);
  const sideHas = (side) => rows.some((r) => r.subject === side);
</script>

{#if mapName}
  <div class="map-xvy">
    <p class="muted">{S.maps.xvyNoteShare} {S.maps.xvyNoteReached}</p>
    {#if rows.length === 0}
      <p class="muted">{S.maps.xvyEmpty}</p>
    {/if}
    {#each ['ct', 't'] as side (side)}
      {#if sideHas(side)}
        <h3>{sideTitle(side)}</h3>
        <div class="table-scroll">
          <table class="data-table xvy-matrix">
            <thead>
              <tr>
                <th scope="col">{S.maps.xvyOwn} / {S.maps.xvyEnemy}</th>
                {#each low as enemy (enemy)}
                  <th scope="col" class="num">{enemy}</th>
                {/each}
              </tr>
            </thead>
            <tbody>
              {#each counts as own (own)}
                <tr>
                  <th scope="row" class="num">{own}</th>
                  {#each low as enemy (enemy)}
                    {@const c = cellOf(side, own, enemy)}
                    <td class="num" title={c ? `${own}v${enemy}` : ''}>
                      {#if c && Number.isFinite(c.value)}
                        <span>{fmtMetric(c.value, 'percent')}</span>
                        <small class="muted">{S.fill(S.maps.sampleN, { n: fmtMetric(c.extra?.rounds, 'int') })}</small>
                      {:else}
                        {DASH}
                      {/if}
                    </td>
                  {/each}
                </tr>
              {/each}
            </tbody>
          </table>
        </div>
      {/if}
    {/each}
  </div>
{:else}
  <p class="muted">{S.maps.panelNoMap}</p>
{/if}
