<script>
  import { ProfileLink } from 'spectra/helpers';
  import { loadForMatch, S, SQL_ROSTER, readUnit, STATE_WORD, isSteam } from 'spectra/helpers';
  import { SQL_TEAMS, namesOf, rosterOf, cellValue, cellText, sortRows, DASH, teamClass } from 'spectra/helpers';
  import { LoadBox } from 'spectra/helpers';

  // The Overview: the big picture of the match. Its one block of stats is the top players, each
  // card a player picked by the z-score over the favourable stats below, then the rosters.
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
  // The team bomb metrics (stored per team: subject = ct or t): the plants and the defuses, one line each.
  const TEAM_BOMBS = [
    { metric: 'team_bomb_plants', label: S.match.teamBombPlants },
    { metric: 'team_bomb_defuses', label: S.match.teamBombDefuses },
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
  // Before the data: one held, spinning card per top-player slot, so the row already has its space.
  const HELD = Array.from({ length: TOP_PLAYERS }, (_, i) => i);

  let summary = $state(null);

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

  async function loadSummary(matchId) {
    if (matchId == null) return null;
    const [teamRows, roster, adr, ...units] = await Promise.all([
      spectra.query(SQL_TEAMS),
      spectra.query(SQL_ROSTER),
      readUnit(spectra, 'match_adr'),
      ...Z_METRICS.map((c) => readUnit(spectra, c.z)),
      ...Z_METRICS.map((c) => readUnit(spectra, c.metric)),
    ]);
    const names = namesOf(teamRows.rows, rosterOf(roster.rows));
    const bombUnits = await Promise.all(TEAM_BOMBS.map((c) => readUnit(spectra, c.metric)));
    const bombs = TEAM_BOMBS.map((c, i) => ({
      key: c.metric,
      label: c.label,
      teams: [
        { side: 'ct', name: names.ct || S.match.summaryTeam1 },
        { side: 't', name: names.t || S.match.summaryTeam2 },
      ].map((t) => ({ ...t, text: cellText(bombUnits[i], t.side, 'int') })),
    }));
    const zUnits = units.slice(0, Z_METRICS.length);
    const baseUnits = units.slice(Z_METRICS.length);
    const candidates = rosterOf(roster.rows)
      .map((p) => {
        const zs = zUnits.map((u) => cellValue(u, p.steamId)).filter((z) => z != null);
        return {
          steam: p.steamId,
          name: p.name,
          side: p.side,
          zSum: zs.length ? zs.reduce((a, b) => a + b, 0) : null,
          adr: cellValue(adr, p.steamId),
        };
      })
      .filter((p) => p.zSum != null);
    const lobbyMax = baseUnits.map(lobbyMaxOf);
    const top = sortRows(candidates, TOP_ORDER, (k, p) => p[k]).slice(0, TOP_PLAYERS).map((p) => {
      // The two favourable metrics with the largest z-score; a z of zero or below is not favourable.
      // Each shows its stored value with a bar: the value's share of the lobby's largest one.
      const favs = Z_METRICS.map((c, i) => {
        const v = cellValue(baseUnits[i], p.steam);
        const max = lobbyMax[i];
        return {
          key: c.z,
          label: c.label,
          z: cellValue(zUnits[i], p.steam),
          value: cellText(baseUnits[i], p.steam, c.format),
          pct: v != null && max > 0 ? Math.min(100, Math.max(0, (v / max) * 100)) : null,
        };
      }).filter((f) => f.z != null && f.z > 0);
      const ranked = sortRows(favs, [{ key: 'z', desc: true }], (k, f) => f[k]).slice(0, FAVOURABLE);
      return {
        steam: p.steam,
        name: p.name,
        side: p.side,
        team: p.side === 'ct' ? names.ct || S.match.summaryTeam1 : names.t || S.match.summaryTeam2,
        // Every card shows the same number of metric rows: a missing one is an empty row.
        favs: Array.from({ length: FAVOURABLE }, (_, i) => ranked[i] ?? null),
      };
    });
    // The text when no card shows: the state of the first z-score read that is not fresh, else a dash.
    const bad = zUnits.find((u) => u.state !== 'fresh');
    const topState = bad ? STATE_WORD[bad.state] || bad.state : DASH;
    return { top, topState, bombs };
  }

  $effect(
    loadForMatch(
      () => context.matchId,
      loadSummary,
      (res) => {
        summary = res;
      },
      (e) => spectra.report(e),
    ),
  );
</script>

<section class="match-overview">
  {#if !summary}
    <div class="match-summary">
      <h3 class="match-summary-head">{S.match.summaryTopHead}</h3>
      <div class="match-summary-cards">
        {#each HELD as i (i)}
          <LoadBox tag="div" class="match-summary-card" busy name="match-overview-card" key=""></LoadBox>
        {/each}
      </div>
    </div>
  {:else}
    <div class="match-summary">
      <h3 class="match-summary-head">{S.match.summaryTopHead}</h3>
      {#if summary.top.length}
        <div class="match-summary-cards">
          {#each summary.top as p (p.steam)}
            <div class="match-summary-card">
              <div class="match-summary-card-head">
                {#if isSteam(p.steam)}
                  <ProfileLink steam={p.steam} name={p.name} nav={spectra.navigate} variant="name-link" />
                {:else}
                  {p.name}
                {/if}
                <span class="match-summary-team {teamClass(p.side)}">{p.team}</span>
              </div>
              <ul class="match-summary-favs">
                {#each p.favs as f, i (i)}
                  <li>
                    {#if f}
                      <span>{f.label} {f.value}</span>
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
        </div>
      {:else}
        <p class="match-summary-empty">{summary.topState}</p>
      {/if}
    </div>
  {/if}
  {#if summary && summary.bombs}
    <div class="match-team-bombs">
      <h3 class="match-summary-head">{S.match.teamBombsHead}</h3>
      <ul class="match-team-bomb-list">
        {#each summary.bombs as b (b.key)}
          <li>
            <span class="match-team-bomb-label">{b.label}</span>
            {#each b.teams as t (t.side)}
              {' '}<span class="match-team-bomb-value {teamClass(t.side)}">{t.name} {t.text}</span>
            {/each}
          </li>
        {/each}
      </ul>
    </div>
  {/if}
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
  .match-team-bombs {
    margin-top: 1rem;
  }
  .match-team-bomb-list {
    margin: 0;
    padding: 0;
    list-style: none;
  }
  .match-team-bomb-list li {
    display: flex;
    flex-wrap: wrap;
    gap: 0.25rem 1rem;
    padding: 0.15rem 0;
  }
  .match-team-bomb-label {
    min-width: 9rem;
    font-weight: 600;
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
  /* Five equal cards in one row; two to a row on a phone. */
  .match-summary-cards {
    display: grid;
    grid-template-columns: repeat(5, minmax(0, 1fr));
    gap: 0.5rem;
  }
  @media (max-width: 640px) {
    .match-summary-cards {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }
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
