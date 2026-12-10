<script>
  // The map economy (builtin map-economy, the Economy tab): one official map's buy-class win %
  // per side (pistol included, the buy order pistol, eco, hero, force, full) and the favourite,
  // underdog and even win rates, pooled over every ready match on it. Each card is a RateRing
  // with its rounds underneath, so every rate reads with its n. No minimum sample.
  import { S, DASH, fmtInt, liveMetrics, whileCurrent, BUY_CLASSES, StatCard, RateRing, CardPile } from 'spectra/helpers';

  let { spectra, context } = $props();
  const mapName = $derived(context?.mapName || '');

  // The map's statistics the overview draws (each a builtin map metric, bound to the map).
  const BUY = 'map_buy_class_win_pct';
  const ROLE = 'map_role_win_pct';
  const NAMES = [BUY, ROLE];
  const SIDES = ['ct', 't'];
  // The buy classes in the shared order (econ.js BUY_CLASSES: pistol, eco, hero, force, full).
  const CLASS_LABEL = {
    pistol: S.economy.classPistol,
    eco: S.economy.classEco,
    hero: S.economy.classHero,
    force: S.economy.classForce,
    full: S.economy.classFull,
  };
  const ROLES = [
    { key: 'favorite', label: S.economy.roleFavoriteLabel },
    { key: 'underdog', label: S.economy.roleUnderdogLabel },
    { key: 'even', label: S.economy.roleEvenLabel },
  ];

  let reads = $state(new Map());
  const sweep = liveMetrics();
  $effect(() =>
    whileCurrent((isCurrent) => {
      sweep.reload;
      const map = mapName;
      reads = new Map();
      if (!map) return;
      // Each read draws its cells as it settles; a cell not yet read is a pending dot.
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
  // The presentation of one cell: a value, the no-data dot (fresh, no row), the pending dot
  // (not read yet) or the failed dot. RateRing and MetricCell draw it.
  function presOf(name, dim = '') {
    const r = reads.get(name);
    if (!r || r.state === undefined) return { kind: 'pending' };
    if (r.state === 'failed') return { kind: 'failed' };
    if (r.state !== 'fresh') return { kind: 'pending' };
    const row = rowOf(name, dim);
    return row && Number.isFinite(row.value) ? { kind: 'value', value: row.value } : { kind: 'nodata' };
  }
  // The rounds under a card (the row's rounds extra).
  function nOf(row) {
    const v = row?.extra?.rounds;
    return Number.isFinite(v) ? S.fill(v === 1 ? S.maps.sampleRound : S.maps.sampleRounds, { n: fmtInt(v) }) : DASH;
  }
  const sideName = (side) => (side === 'ct' ? S.match.sideCt : S.match.sideT);
  const loaded = $derived(reads.size > 0);
  // The buy-class rows of one side, in the shared class order.
  const classCells = (side) => BUY_CLASSES.map((cls) => ({ cls, key: `${side}:${cls}` }));
</script>

{#if mapName}
  <div class="map-economy">
    {#each SIDES as side (side)}
      <h3>{S.maps.economyBuyHeading} · {sideName(side)}</h3>
      <CardPile cls="map-buy-cards" label={`${S.maps.economyBuyHeading} · ${sideName(side)}`}>
        {#each classCells(side) as c (c.key)}
          {@const row = rowOf(BUY, c.key)}
          <StatCard label={CLASS_LABEL[c.cls]} sub={loaded ? nOf(row) : ''}>
            {#snippet valueSlot()}
              <RateRing pres={presOf(BUY, c.key)} prefix={S.maps.colWinPct} />
            {/snippet}
          </StatCard>
        {/each}
      </CardPile>
    {/each}

    <h3>{S.maps.economyRoleHeading}</h3>
    <CardPile cls="map-role-cards" label={S.maps.economyRoleHeading}>
      {#each ROLES as role (role.key)}
        {@const row = rowOf(ROLE, role.key)}
        <StatCard label={role.label} sub={loaded ? nOf(row) : ''}>
          {#snippet valueSlot()}
            <RateRing pres={presOf(ROLE, role.key)} prefix={S.maps.colWinPct} />
          {/snippet}
        </StatCard>
      {/each}
    </CardPile>
  </div>
{:else}
  <p class="muted">{S.maps.panelNoMap}</p>
{/if}
