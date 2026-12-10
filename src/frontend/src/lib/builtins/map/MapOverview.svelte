<script>
  // The map overview (builtin map-overview): one official map's own statistics, pooled over
  // every ready match on it (no window: the map is the scope). Each value is read through the
  // map's metric reads and shows its denominator (n) beside it, so a rate reads with its
  // rounds. A value with no fresh row is a dash.
  import { S, DASH, fmtMetric, liveMetrics, readMetricsAsReady, whileCurrent, EmptyTableRow } from 'spectra/helpers';

  let { spectra, context } = $props();
  const mapName = $derived(context?.mapName || '');

  // The map's statistics the overview draws (each a builtin map metric, bound to the map).
  const NAMES = [
    'map_matches',
    'map_rounds',
    'map_avg_round_seconds',
    'map_round_win_pct',
    'map_pistol_win_pct',
    'map_bomb_plant_sites',
    'map_round_end_reasons',
    'map_buy_class_win_pct',
  ];
  // The buy classes in their order (the rest follow by name).
  const CLASS_ORDER = ['pistol', 'eco', 'force', 'half', 'full'];

  let reads = $state(new Map());
  const sweep = liveMetrics();
  $effect(() =>
    whileCurrent((isCurrent) => {
      sweep.reload;
      const map = mapName;
      reads = new Map();
      if (!map) return;
      // Each read draws its cells as it settles; a cell not yet read is a dash.
      spectra.readMetricsAsReady(NAMES, (name, read) => {
        if (isCurrent()) reads = new Map(reads).set(name, read);
      });
    }),
  );

  // The fresh rows of one metric; a metric that is not fresh has none.
  function rowsOf(name) {
    const r = reads.get(name);
    return r && r.state === 'fresh' && Array.isArray(r.rows) ? r.rows : [];
  }
  function rowOf(name, dim = '') {
    return rowsOf(name).find((r) => (r.dim || '') === dim) || null;
  }
  function valueOf(name, dim = '', format = 'int') {
    const row = rowOf(name, dim);
    return row && Number.isFinite(row.value) ? fmtMetric(row.value, format) : DASH;
  }
  function extraOf(row, key) {
    const v = row?.extra?.[key];
    return Number.isFinite(v) ? fmtMetric(v, 'int') : DASH;
  }
  const sideName = (side) => (side === 'ct' ? S.match.sideCt : S.match.sideT);

  const matches = $derived(valueOf('map_matches'));
  const rounds = $derived(valueOf('map_rounds'));
  const avgSeconds = $derived(valueOf('map_avg_round_seconds', '', 'float1'));
  // The side rows, CT first, in the fixed side order.
  const sideRows = (name) => ['ct', 't'].map((side) => ({ side, row: rowOf(name, side) }));
  const reasons = $derived(
    rowsOf('map_round_end_reasons')
      .slice()
      .sort((a, b) => (b.value ?? -1) - (a.value ?? -1) || String(a.dim).localeCompare(String(b.dim))),
  );
  const sites = $derived(rowsOf('map_bomb_plant_sites').slice().sort((a, b) => String(a.dim).localeCompare(String(b.dim))));
  const buy = $derived(
    rowsOf('map_buy_class_win_pct')
      .map((r) => {
        const [side, cls] = String(r.dim).split(':');
        return { side, cls: cls || '', row: r };
      })
      .sort(
        (a, b) =>
          (a.side === 'ct' ? 0 : 1) - (b.side === 'ct' ? 0 : 1) ||
          (CLASS_ORDER.indexOf(a.cls) < 0 ? 99 : CLASS_ORDER.indexOf(a.cls)) - (CLASS_ORDER.indexOf(b.cls) < 0 ? 99 : CLASS_ORDER.indexOf(b.cls)) ||
          a.cls.localeCompare(b.cls),
      ),
  );
  const loaded = $derived(reads.size > 0);
</script>

{#if mapName}
  <div class="map-overview">
    <dl class="map-totals">
      <div>
        <dt>{S.maps.overviewMatches}</dt>
        <dd>{matches}</dd>
      </div>
      <div>
        <dt>{S.maps.overviewRounds}</dt>
        <dd>{rounds}</dd>
      </div>
      <div>
        <dt>{S.maps.overviewAvgRound}</dt>
        <dd>{avgSeconds}</dd>
      </div>
    </dl>

    <h3>{S.maps.overviewRoundWins}</h3>
    <div class="table-scroll">
      <table class="data-table">
        <thead>
          <tr>
            <th scope="col">{S.maps.colSide}</th>
            <th scope="col" class="num">{S.maps.colWinPct}</th>
            <th scope="col" class="num">{S.maps.colRounds}</th>
          </tr>
        </thead>
        <tbody>
          {#each sideRows('map_round_win_pct') as { side, row } (side)}
            <tr>
              <td>{sideName(side)}</td>
              <td class="num">{row && Number.isFinite(row.value) ? fmtMetric(row.value, 'percent') : DASH}</td>
              <td class="num">{extraOf(row, 'rounds')}</td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>

    <h3>{S.maps.overviewPistol}</h3>
    <div class="table-scroll">
      <table class="data-table">
        <thead>
          <tr>
            <th scope="col">{S.maps.colSide}</th>
            <th scope="col" class="num">{S.maps.colWinPct}</th>
            <th scope="col" class="num">{S.maps.colRounds}</th>
          </tr>
        </thead>
        <tbody>
          {#each sideRows('map_pistol_win_pct') as { side, row } (side)}
            <tr>
              <td>{sideName(side)}</td>
              <td class="num">{row && Number.isFinite(row.value) ? fmtMetric(row.value, 'percent') : DASH}</td>
              <td class="num">{extraOf(row, 'rounds')}</td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>

    <h3>{S.maps.overviewSites}</h3>
    <div class="table-scroll">
      <table class="data-table">
        <thead>
          <tr>
            <th scope="col">{S.maps.colSide}</th>
            <th scope="col" class="num">{S.maps.colShare}</th>
            <th scope="col" class="num">{S.maps.colPlants}</th>
          </tr>
        </thead>
        <tbody>
          {#each sites as r (r.dim)}
            <tr>
              <td>{r.dim}</td>
              <td class="num">{fmtMetric(r.value, 'percent')}</td>
              <td class="num">{extraOf(r, 'n')}</td>
            </tr>
          {:else}
            {#if loaded}<EmptyTableRow colspan={3} text={S.maps.noPlants} />{/if}
          {/each}
        </tbody>
      </table>
    </div>

    <h3>{S.maps.overviewReasons}</h3>
    <div class="table-scroll">
      <table class="data-table">
        <thead>
          <tr>
            <th scope="col">{S.maps.colReason}</th>
            <th scope="col" class="num">{S.maps.colShare}</th>
            <th scope="col" class="num">{S.maps.colCount}</th>
          </tr>
        </thead>
        <tbody>
          {#each reasons as r (r.dim)}
            <tr>
              <td>{r.dim}</td>
              <td class="num">{fmtMetric(r.value, 'percent')}</td>
              <td class="num">{extraOf(r, 'n')}</td>
            </tr>
          {:else}
            {#if loaded}<EmptyTableRow colspan={3} text={S.maps.noRounds} />{/if}
          {/each}
        </tbody>
      </table>
    </div>

    <h3>{S.maps.overviewBuy}</h3>
    <div class="table-scroll">
      <table class="data-table">
        <thead>
          <tr>
            <th scope="col">{S.maps.colSide}</th>
            <th scope="col">{S.maps.colClass}</th>
            <th scope="col" class="num">{S.maps.colWinPct}</th>
            <th scope="col" class="num">{S.maps.colRounds}</th>
          </tr>
        </thead>
        <tbody>
          {#each buy as b (b.row.dim)}
            <tr>
              <td>{sideName(b.side)}</td>
              <td>{b.cls}</td>
              <td class="num">{fmtMetric(b.row.value, 'percent')}</td>
              <td class="num">{extraOf(b.row, 'rounds')}</td>
            </tr>
          {:else}
            {#if loaded}<EmptyTableRow colspan={4} text={S.maps.noRounds} />{/if}
          {/each}
        </tbody>
      </table>
    </div>
  </div>
{:else}
  <p class="muted">{S.maps.panelNoMap}</p>
{/if}
