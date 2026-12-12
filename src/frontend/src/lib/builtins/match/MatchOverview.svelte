<script>
  import { PendingDot, Slot } from 'spectra/helpers';
  import { ProfileLink, PlayerAvatar } from 'spectra/helpers';
  import { S, STATE_WORD, isSteam, whileCurrent, progressive, fmtMetric, matchReads } from 'spectra/helpers';
  import { rosterOf, cellValue, sortRows, DASH, teamClass, unitAsReady, readDimUnitAsReady, dimNumber } from 'spectra/helpers';
  import { unitRead, unitMax, percentOfMax } from 'spectra/helpers';
  import { CardPile } from 'spectra/helpers';

  // The Overview: the big picture of the match. Its one block of stats is the top players, each
  // card a player picked by the z-score over the favourable stats below. The frame draws at once:
  // the cards hold their places with pending markers until the ranking reads settle, and
  // each card's stat value fills in as its read arrives. The rosters are the sibling panel the
  // tab composer stacks below this one (match-rosters).
  let { spectra, context } = $props();

  // The player cards' favourable metrics: each z is the stored match z-score (the
  // favourable sign is in the metric), and metric is the base value the card shows.
  const Z_METRICS = [
    { z: 'match_kpr_z', metric: 'match_kpr', label: S.match.summaryMetricKpr, format: 'float2' },
    { z: 'match_dpr_fz', metric: 'match_dpr', label: S.match.summaryMetricDpr, format: 'float2' },
    { z: 'match_apr_z', metric: 'match_apr', label: S.match.summaryMetricApr, format: 'float2' },
    { z: 'match_adr_z', metric: 'match_adr', label: S.match.summaryAdr, format: 'float1' },
    { z: 'match_kast_z', metric: 'match_kast', label: S.match.summaryMetricKast, format: 'percent' },
    { z: 'match_opening_success_z', metric: 'match_opening_success_rate', label: S.match.summaryMetricOpening, format: 'percent' },
    { z: 'match_trade_rate_z', metric: 'match_trade_rate', label: S.match.summaryMetricTrade, format: 'percent' },
    { z: 'match_clutch_wins_z', metric: 'match_clutch_wins', label: S.match.summaryClutchWins, format: 'int' },
  ];
  // The top players: five cards, ranked by the stored match_overview_score (the sum of the players' z-scores);
  // ADR breaks ties. The last key is the primary one (sortRows).
  const TOP_PLAYERS = 5;
  const TOP_ORDER = [
    { key: 'adr', desc: true },
    { key: 'score', desc: true },
  ];
  // The metrics a card shows: the two favourable ones with the largest z-score.
  const FAVOURABLE = 2;
  // Before the ranking: the card places, each with its pending marker, so the row already has its space.
  const HELD = Array.from({ length: TOP_PLAYERS }, (_, i) => i);

  // The reads, each its own slot: the teams and the roster, the adr (the tie-break) and each z-score and
  // base value. Null (or missing) until it arrives.
  const teamReads = matchReads(() => spectra);
  const roster = $derived(teamReads.roster);
  let units = $state({});
  // The favourable stats: one dim row per z-score above zero (match_overview_fav, dim = the z metric).
  let favUnit = $state(null);

  $effect(() =>
    whileCurrent((isCurrent) => {
      const matchId = context.matchId;
      teamReads.reset();
      units = {};
      favUnit = null;
      if (matchId == null) return;
      const reads = progressive({ isCurrent });
      teamReads.add(reads);
      // Each name is one slot (match_adr is both the tie-break and the ADR card's base value).
      for (const name of new Set(['match_adr', 'match_overview_score', ...Z_METRICS.map((c) => c.metric)])) {
        reads.add(name, () => unitAsReady(spectra, name), { apply: (u) => (units = { ...units, [name]: u }) });
      }
      reads.add('match_overview_fav', () => readDimUnitAsReady(spectra, 'match_overview_fav'), { apply: (u) => (favUnit = u) });
    }),
  );

  const fmtOf = (format) => (v) => fmtMetric(v, format);

  const baseUnits = $derived(Z_METRICS.map((c) => units[c.metric]));
  const names = $derived(teamReads.names);
  // The ranking needs the roster, the score, the adr tie-break and the favourable stats; a base value only fills its cell.
  const ranked = $derived.by(() => {
    if (!roster || !units.match_overview_score || !units.match_adr || !favUnit) return null;
    const candidates = rosterOf(roster)
      .map((p) => ({
        steam: p.steamId,
        name: p.name,
        side: p.side,
        score: cellValue(units.match_overview_score, p.steamId),
        adr: cellValue(units.match_adr, p.steamId),
      }))
      .filter((p) => p.score != null);
    // Each bar is a share of the lobby's largest stored value of its base metric.
    const lobbyMax = baseUnits.map((u) => (u ? unitMax(u) : null));
    const top = sortRows(candidates, TOP_ORDER, (k, p) => p[k]).slice(0, TOP_PLAYERS).map((p) => {
      // The two favourable metrics with the largest z-score (the stored rows: a z above zero). Each shows its
      // stored value with a bar: the value's share of the lobby's largest one.
      const favs = Z_METRICS.map((c, i) => {
        const v = baseUnits[i] ? cellValue(baseUnits[i], p.steam) : null;
        const max = lobbyMax[i];
        return {
          key: c.z,
          label: c.label,
          z: dimNumber(favUnit, p.steam, c.z),
          value: unitRead(baseUnits[i], p.steam),
          format: c.format,
          pct: percentOfMax(v, max),
        };
      }).filter((f) => f.z != null);
      const ranks = sortRows(favs, [{ key: 'z', desc: true }], (k, f) => f[k]).slice(0, FAVOURABLE);
      return {
        steam: p.steam,
        name: p.name,
        side: p.side,
        // The team name's state: the name once the teams have arrived, else the pending or failed state of the team reads.
        teamRead: names
          ? { state: 'value', value: p.side === 'ct' ? names.ct || S.match.summaryTeam1 : names.t || S.match.summaryTeam2, error: '' }
          : teamReads.nameRead(p.side, ''),
        // Every card shows the same number of metric rows: a missing one is an empty row.
        favs: Array.from({ length: FAVOURABLE }, (_, i) => ranks[i] ?? null),
      };
    });
    return top;
  });
  // The text when no card shows: the state of the first z-score read that is not fresh, else a dash.
  const noneState = $derived.by(() => {
    if (!ranked) return null;
    const bad = [units.match_overview_score, favUnit].find((u) => u && u.state !== 'fresh');
    return bad ? STATE_WORD[bad.state] || bad.state : DASH;
  });
</script>

<section class="match-overview">
  <div class="match-summary">
    {#if !ranked}
      <CardPile cls="match-summary-cards" label={S.match.summaryTopHead}>
        {#each HELD as i (i)}
          <div class="match-summary-card match-summary-card-pending">
            <div class="match-summary-card-head">&nbsp;</div>
            <ul class="match-summary-favs">
              {#each Array.from({ length: FAVOURABLE }, (_, k) => k) as k (k)}
                <li>&nbsp;</li>
              {/each}
            </ul>
            <div class="match-summary-card-fill"><PendingDot box /></div>
          </div>
        {/each}
      </CardPile>
    {:else if ranked.length}
      <CardPile cls="match-summary-cards" label={S.match.summaryTopHead}>
        {#each ranked as p (p.steam)}
          <div class="match-summary-card">
            <div class="match-summary-card-head">
              <PlayerAvatar steam={p.steam} />
              {#if isSteam(p.steam)}
                <ProfileLink steam={p.steam} name={p.name} nav={spectra.navigate} variant="name-link" cls={teamClass(p.side)} />
              {:else}
                <span class={teamClass(p.side)}>{p.name}</span>
              {/if}
              <span class="match-summary-team {teamClass(p.side)}"><Slot read={p.teamRead} /></span>
            </div>
            <ul class="match-summary-favs">
              {#each p.favs as f, i (i)}
                <li>
                  {#if f}
                    <span>{f.label} <Slot read={f.value} format={fmtOf(f.format)} /></span>
                    {#if f.pct != null}
                      <span class="match-summary-bar" aria-hidden="true"><span style="width: {f.pct}%"></span></span>
                    {/if}
                  {:else}
                    <span>&nbsp;</span>
                  {/if}
                </li>
              {/each}
            </ul>
          </div>
        {/each}
      </CardPile>
    {:else}
      <p class="match-summary-empty">{noneState}</p>
    {/if}
  </div>
</section>

<style>
  .match-summary-card {
    display: flex;
    flex-direction: column;
    height: 100%;
    box-sizing: border-box;
    min-width: 0;
    border: 1px solid var(--border);
    border-radius: 0.375rem;
    padding: 0.5rem;
    background: var(--panel);
  }
  /* The loading card keeps the finished card's layout; its one dot fills the card out of flow (so the
     card's height holds) and the box centres the dot in it. */
  .match-summary-card-pending {
    position: relative;
  }
  .match-summary-card-fill {
    position: absolute;
    inset: 0;
  }
  .match-summary-card-head {
    font-weight: 600;
    overflow-wrap: anywhere;
  }
  .match-summary-team {
    display: block;
    font-weight: normal;
    font-size: 0.85em;
  }
  .match-summary-favs {
    margin: 0.35rem 0 0;
    padding: 0;
    list-style: none;
  }
  .match-summary-favs li {
    min-height: 2.6rem;
  }
  .match-summary-bar {
    display: block;
    height: 0.3rem;
    margin: 0.15rem 0 0.35rem;
    border-radius: 0.15rem;
    background: color-mix(in srgb, currentColor 15%, transparent);
  }
  .match-summary-bar > span {
    display: block;
    height: 100%;
    border-radius: inherit;
    background: currentColor;
  }
</style>
