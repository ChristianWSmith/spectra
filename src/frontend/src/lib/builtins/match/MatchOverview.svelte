<script>
  import { PendingDot, Slot } from 'spectra/helpers';
  import { ProfileLink, PlayerAvatar } from 'spectra/helpers';
  import { S, SQL_ROSTER, STATE_WORD, isSteam, whileCurrent, progressive, fmtMetric } from 'spectra/helpers';
  import { SQL_TEAMS, namesOf, rosterOf, cellValue, sortRows, DASH, teamClass, unitAsReady } from 'spectra/helpers';
  import { CardPile } from 'spectra/helpers';

  // The Overview: the big picture of the match. Its one block of stats is the top players, each
  // card a player picked by the z-score over the favourable stats below, then the rosters. The frame
  // draws at once: the cards hold their places with pending markers until the ranking reads settle, and
  // each card's stat value fills in as its read arrives.
  let { spectra, context, back = '' } = $props();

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
  // The top players: five cards, ranked by the sum of their stored favourable z-scores (the
  // sum is the player's z over the favourable stats); ADR breaks ties.
  const TOP_PLAYERS = 5;
  const TOP_ORDER = [
    { key: 'match_adr', desc: true },
    { key: 'zSum', desc: true },
  ];
  // The metrics a card shows: the two favourable ones with the largest z-score.
  const FAVOURABLE = 2;
  // Before the ranking: the card places, each with its pending marker, so the row already has its space.
  const HELD = Array.from({ length: TOP_PLAYERS }, (_, i) => i);

  // A read's state object, the one shape a Slot reads: pending until it settles, then its word.
  const PENDING_READ = { state: 'pending', value: null, error: '' };
  // The reads, each its own slot: the teams and the roster, the adr (the tie-break) and each z-score and
  // base value. Null (or missing) until it arrives. teamsRead is the teams read as a state object (the team names' Slot).
  let roster = $state(null);
  let teams = $state(null);
  let teamsRead = $state(PENDING_READ);
  let units = $state({});

  $effect(() =>
    whileCurrent((isCurrent) => {
      const matchId = context.matchId;
      roster = null;
      teams = null;
      teamsRead = PENDING_READ;
      units = {};
      if (matchId == null) return;
      const reads = progressive({ isCurrent });
      const failed = (_, slot) => spectra.report(slot.cause);
      reads.add('teams', () => spectra.queryAsReady(SQL_TEAMS), {
        apply: (r) => {
          teams = r.rows;
          teamsRead = { state: 'value', value: r.rows, error: '' };
        },
        fail: (e, slot) => {
          failed(e, slot);
          teamsRead = { state: 'failed', value: null, error: slot.error };
        },
      });
      reads.add('roster', () => spectra.queryAsReady(SQL_ROSTER), { apply: (r) => (roster = r.rows), fail: failed });
      // Each name is one slot (match_adr is both the tie-break and the ADR card's base value).
      for (const name of new Set(['match_adr', ...Z_METRICS.map((c) => c.z), ...Z_METRICS.map((c) => c.metric)])) {
        reads.add(name, () => unitAsReady(spectra, name), { apply: (u) => (units = { ...units, [name]: u }) });
      }
    }),
  );

  // The lobby's largest stored value of one base metric (the bar's full length); null when the
  // read is not fresh or holds no number.
  function lobbyMaxOf(u) {
    if (u.state !== 'fresh') return null;
    let max = null;
    for (const v of u.map.values()) {
      const n = Number(v);
      if (Number.isFinite(n) && (max == null || n > max)) max = n;
    }
    return max;
  }

  // One subject's value in a unit, as the state object its Slot reads: pending while the unit is in flight,
  // failed with the unit's error (the metric presentation's precedence), else the subject's row or no data.
  function cellRead(u, key) {
    if (!u || u.pending || u.state === 'processing') return PENDING_READ;
    if (u.state === 'failed') return { state: 'failed', value: null, error: u.error };
    return u.map.has(key) ? { state: 'value', value: u.map.get(key), error: '' } : { state: 'nodata', value: null, error: '' };
  }
  const fmtOf = (format) => (v) => fmtMetric(v, format);

  const zUnits = $derived(Z_METRICS.map((c) => units[c.z]));
  const baseUnits = $derived(Z_METRICS.map((c) => units[c.metric]));
  const names = $derived(teams && roster ? namesOf(teams, rosterOf(roster)) : null);
  // The ranking needs the roster, the adr tie-break and every z-score; a base value only fills its cell.
  const ranked = $derived.by(() => {
    if (!roster || !units.match_adr || zUnits.some((u) => !u)) return null;
    const candidates = rosterOf(roster)
      .map((p) => {
        const zs = zUnits.map((u) => cellValue(u, p.steamId)).filter((z) => z != null);
        return {
          steam: p.steamId,
          name: p.name,
          side: p.side,
          zSum: zs.length ? zs.reduce((a, b) => a + b, 0) : null,
          adr: cellValue(units.match_adr, p.steamId),
        };
      })
      .filter((p) => p.zSum != null);
    const lobbyMax = baseUnits.map((u) => (u ? lobbyMaxOf(u) : null));
    const top = sortRows(candidates, TOP_ORDER, (k, p) => p[k]).slice(0, TOP_PLAYERS).map((p) => {
      // The two favourable metrics with the largest z-score; a z of zero or below is not favourable.
      // Each shows its stored value with a bar: the value's share of the lobby's largest one.
      const favs = Z_METRICS.map((c, i) => {
        const v = baseUnits[i] ? cellValue(baseUnits[i], p.steam) : null;
        const max = lobbyMax[i];
        return {
          key: c.z,
          label: c.label,
          z: cellValue(zUnits[i], p.steam),
          value: cellRead(baseUnits[i], p.steam),
          format: c.format,
          pct: v != null && max > 0 ? Math.min(100, Math.max(0, (v / max) * 100)) : null,
        };
      }).filter((f) => f.z != null && f.z > 0);
      const ranks = sortRows(favs, [{ key: 'z', desc: true }], (k, f) => f[k]).slice(0, FAVOURABLE);
      return {
        steam: p.steam,
        name: p.name,
        side: p.side,
        // The team name's state: the name once the teams have arrived, else the teams read itself (pending or failed).
        teamRead: names
          ? { state: 'value', value: p.side === 'ct' ? names.ct || S.match.summaryTeam1 : names.t || S.match.summaryTeam2, error: '' }
          : teamsRead,
        // Every card shows the same number of metric rows: a missing one is an empty row.
        favs: Array.from({ length: FAVOURABLE }, (_, i) => ranks[i] ?? null),
      };
    });
    return top;
  });
  // The text when no card shows: the state of the first z-score read that is not fresh, else a dash.
  const noneState = $derived.by(() => {
    if (!ranked) return null;
    const bad = zUnits.find((u) => u.state !== 'fresh');
    return bad ? STATE_WORD[bad.state] || bad.state : DASH;
  });
</script>

<section class="match-overview">
  <div class="match-summary">
    <h3 class="match-summary-head">{S.match.summaryTopHead}</h3>
    {#if !ranked}
      <CardPile cls="match-summary-cards">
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
      <CardPile cls="match-summary-cards">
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
  <!-- The rosters (R-RS): the Scoreboard tab's rosters block, mounted as-is. Its per-team sections
       are drawn as plain blocks here, not as boxes: the Overview is one panel, so no panel in a panel. -->
  <div class="match-overview-rosters">
    <spectra.Child name="match-rosters" props={{ back }} />
  </div>
</section>

<style>
  .match-summary {
    margin-top: 1rem;
  }
  .match-overview-rosters {
    margin-top: 1rem;
  }
  .match-overview-rosters :global(.panel) {
    background: none;
    border: 0;
    border-radius: 0;
    padding: 0;
  }
  .match-summary-head {
    margin: 0.75rem 0 0.25rem;
    font-size: 1rem;
  }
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
