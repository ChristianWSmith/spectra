<script>
  // The map economy (builtin map-economy, the Economy tab): one official map's round win rate
  // of each buy class for CT and for T, and its favourite and underdog rates. Every value pools
  // over the map's ready matches (no window: the map is the scope), and each card shows its
  // denominator (rounds) beside it, so a rate reads with its n. Every cell goes through THE state
  // ladder (metricstate.js metricPresentation): the stored value, the grey pending dot while a
  // read is in flight or owed, the yellow no-data dot when it settles with no row, and the red
  // dot with the read's error as its card title when it fails. Rings are RateRing on the 0..100
  // scale (ringPres), coloured by side.
  import { S, DASH, fmtInt, liveMetrics, whileCurrent, StatCard, RateRing, CardPile, BUY_CLASSES, ringPres, metricPresentation, metricStateTitle, PENDING_PRES } from 'spectra/helpers';

  let { spectra, context } = $props();
  const mapName = $derived(context?.mapName || '');

  // The map's statistics the tab draws (each a builtin map metric, bound to the map).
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
  // Favourite and underdog only: the even role is always half the pool (both sides' rounds pool), so no card.
  const ROLES = [
    { key: 'favorite', label: S.economy.roleFavoriteLabel },
    { key: 'underdog', label: S.economy.roleUnderdogLabel },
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
  // The presentation of one cell: THE state ladder (metricstate.js metricPresentation — the one
  // mapping the match and profile cells read through) over this dim's row: the stored value, the
  // yellow no-data dot (a settled no-data read, or a fresh read with no row for this dim), the
  // grey pending dot (a read in flight or owed), the red dot when it failed. A percent cell is a
  // ring's, on the 0..100 scale (ringPres).
  function presOf(name, dim = '') {
    const r = reads.get(name);
    if (!r || r.state === undefined) return PENDING_PRES;
    const row = rowOf(name, dim);
    return ringPres(metricPresentation(r.state, row && Number.isFinite(row.value) ? { value: row.value } : null, false));
  }
  // The cell's tooltip when the read failed: the engine's error text — the reason the red dot
  // keeps (metricstate.js metricStateTitle) — and nothing for any other state.
  function titleOf(name) {
    const r = reads.get(name);
    return r && r.state === 'failed' ? metricStateTitle('failed', r.error) : '';
  }
  // The count under a card: the row's extra column (rounds), as "{n} <one|many>".
  function nOf(row, field, one, many) {
    const v = row?.extra?.[field];
    return Number.isFinite(v) ? S.fill(v === 1 ? one : many, { n: fmtInt(v) }) : DASH;
  }
  const sideName = (side) => (side === 'ct' ? S.match.sideCt : S.match.sideT);
  const loaded = $derived(reads.size > 0);
</script>

{#if mapName}
  <div class="map-economy">
    {#each SIDES as side (side)}
      <CardPile cls="map-buy-cards" label={S.fill(S.maps.buyCardsLabel, { side: sideName(side) })}>
        {#each BUY_CLASSES as cls (cls)}
          {@const row = rowOf(BUY, `${side}:${cls}`)}
          <StatCard label={S.fill(S.maps.buyCardLabel, { side: sideName(side), cls: CLASS_LABEL[cls] })} title={titleOf(BUY) || undefined} sub={loaded ? nOf(row, 'rounds', S.maps.sampleRound, S.maps.sampleRounds) : ''}>
            {#snippet valueSlot()}
              <RateRing pres={presOf(BUY, `${side}:${cls}`)} prefix={S.maps.colWinPct} {side} />
            {/snippet}
          </StatCard>
        {/each}
      </CardPile>
    {/each}

    <CardPile cls="map-role-cards" label={S.maps.overviewRoles}>
      {#each ROLES as role (role.key)}
        {@const row = rowOf(ROLE, role.key)}
        <StatCard label={role.label} title={titleOf(ROLE) || undefined} sub={loaded ? nOf(row, 'rounds', S.maps.sampleRound, S.maps.sampleRounds) : ''}>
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
