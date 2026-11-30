<script>
  import { ProfileLink } from 'spectra/helpers';
  import { sideSwitchesOf, openRow, CONTROL_SELECTOR, loadForMatch, S } from 'spectra/helpers';
  import { SQL_ROSTER, SQL_SWITCHES, STATE_WORD, readUnit, cellText, kdaText } from 'spectra/helpers';
  import { isSteam } from 'spectra/helpers';
  import { LoadBox } from 'spectra/helpers';
  import { SQL_TEAMS, namesOf, rosterOf, cellValue, sortRows, DASH, teamClass } from 'spectra/helpers';

  // Match overview cards: the five identity metrics of the match, one card
  // each, in their default order (top fragger, best ADR, most util, entry
  // opens, most MVPs). A card with no pool shows nothing (never a name).
  let { spectra, context, back = '' } = $props();

  const CARDS = [
    { metric: 'top_fragger', label: S.match.cardTopFragger },
    { metric: 'best_adr', label: S.match.cardBestAdr },
    { metric: 'most_util', label: S.match.cardMostUtil },
    { metric: 'entry_opens', label: S.match.cardEntryOpens },
    { metric: 'most_mvps', label: S.match.cardMostMvps },
  ];

  // The stage-1 match summary: the top players by plus-minus, then ADR. Every number is a
  // stored metric; this view only orders, groups, pages and formats them.
  const TOP_PLAYERS = 3;
  // The top players' order: plus-minus descending, ADR descending on ties. sortRows
  // applies the stack's last entry as the primary key.
  const TOP_ORDER = [
    { key: 'adr', desc: true },
    { key: 'plusMinus', desc: true },
  ];
  // The player cards' favourable metrics: each z is the stored match z-score (the
  // favourable sign is in the metric), and metric is the base value the card shows.
  const Z_METRICS = [
    { z: 'match_kpr_z', metric: 'match_kpr', label: S.match.summaryMetricKpr, format: 'float2' },
    { z: 'match_dpr_fz', metric: 'match_dpr', label: S.match.summaryMetricDpr, format: 'float2' },
    { z: 'match_apr_z', metric: 'match_apr', label: S.match.summaryMetricApr, format: 'float2' },
    { z: 'match_adr_z', metric: 'adr', label: S.match.summaryAdr, format: 'float1' },
    { z: 'match_kast_z', metric: 'kast', label: S.match.summaryMetricKast, format: 'percent' },
    { z: 'match_opening_success_z', metric: 'opening_success_rate', label: S.match.summaryMetricOpening, format: 'percent' },
    { z: 'match_trade_rate_z', metric: 'trade_rate', label: S.match.summaryMetricTrade, format: 'percent' },
    { z: 'match_clutch_wins_z', metric: 'match_clutch_wins', label: S.match.summaryClutchWins, format: 'int' },
  ];
  const FAVOURABLE = 2;

  let cards = $state([]);
  let ready = $state(false);
  let summary = $state(null);

  async function load(matchId) {
    if (matchId == null) return { cards: [], switches: 0 };
    const [roster, switchRows, kills, deaths, assists, adr, util, opens, mvps] = await Promise.all([
      spectra.query(SQL_ROSTER),
      spectra.query(SQL_SWITCHES),
      readUnit(spectra, 'kills'),
      readUnit(spectra, 'deaths'),
      readUnit(spectra, 'assists'),
      readUnit(spectra, 'adr'),
      readUnit(spectra, 'utility_damage'),
      readUnit(spectra, 'entry_kills'),
      readUnit(spectra, 'mvps'),
    ]);
    const switches = sideSwitchesOf(switchRows);
    const who = new Map(roster.rows.map((r) => [r[0], { name: r[1], side: r[2] }]));
    const out = [];
    const reads = await spectra.readMetrics(CARDS.map((c) => c.metric));
    for (const card of CARDS) {
      const m = reads.get(card.metric);
      if (m.state === 'no-data') continue;
      let steam = null;
      let value = '';
      if (m.state === 'fresh') {
        const row = m.rows[0];
        if (!row || !who.has(row.valueKey)) continue;
        steam = row.valueKey;
        if (card.metric === 'top_fragger') {
          value = kdaText(kills, deaths, assists, steam);
        } else if (card.metric === 'best_adr') {
          value = cellText(adr, steam, 'float1');
        } else if (card.metric === 'most_util') {
          value = cellText(util, steam, 'int');
        } else if (card.metric === 'entry_opens') {
          value = cellText(opens, steam, 'int');
        } else {
          value = cellText(mvps, steam, 'int');
        }
      } else {
        value = STATE_WORD[m.state] || m.state;
      }
      const person = steam ? who.get(steam) : null;
      out.push({
        key: card.metric,
        label: card.label,
        value,
        steam,
        name: person ? person.name : '',
        side: person ? person.side : '',
        state: m.state,
        title: m.error || '',
      });
    }
    return { cards: out, switches };
  }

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
    const [teamRows, roster, plusMinus, adr, ...units] = await Promise.all([
      spectra.query(SQL_TEAMS),
      spectra.query(SQL_ROSTER),
      readUnit(spectra, 'plus_minus'),
      readUnit(spectra, 'adr'),
      ...Z_METRICS.map((c) => readUnit(spectra, c.z)),
      ...Z_METRICS.map((c) => readUnit(spectra, c.metric)),
    ]);
    const names = namesOf(teamRows.rows, rosterOf(roster.rows));
    const zUnits = units.slice(0, Z_METRICS.length);
    const baseUnits = units.slice(Z_METRICS.length);
    const candidates = rosterOf(roster.rows)
      .map((p) => ({
        steam: p.steamId,
        name: p.name,
        side: p.side,
        plusMinus: cellValue(plusMinus, p.steamId),
        adr: cellValue(adr, p.steamId),
      }))
      .filter((p) => p.plusMinus != null);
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
      })
        .filter((f) => f.z != null && f.z > 0);
      return {
        steam: p.steam,
        name: p.name,
        side: p.side,
        team: p.side === 'ct' ? names.ct || S.match.summaryTeam1 : names.t || S.match.summaryTeam2,
        favs: sortRows(favs, [{ key: 'z', desc: true }], (k, f) => f[k]).slice(0, FAVOURABLE),
      };
    });
    const topState = plusMinus.state === 'fresh' ? DASH : cellText(plusMinus, '', 'int');
    return { top, topState };
  }

  $effect(
    loadForMatch(
      () => context.matchId,
      load,
      (res) => {
        cards = res.cards;
        ready = true;
      },
      (e) => spectra.report(e),
    ),
  );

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

  const follow = (steam) => spectra.followPlayer(steam, back);
</script>

<section class="match-overview">
  <div class="stat-grid">
    {#if ready}
      {#each cards as c (c.key)}
        <LoadBox tag="div" class="stat-box" busy={spectra.busy} name="match-overview-card" key={c.key}>
          <div
            class="stat-cell"
            role="button"
            tabindex="0"
            title={c.title || undefined}
            {...openRow(() => c.steam && follow(c.steam), { ignore: CONTROL_SELECTOR, enterOnly: true })}
          >
            <span class="field-label">{c.label}</span>
            <span class="stat-value">{c.value}</span>
            <span class="stat-sub">
              {#if c.steam && isSteam(c.steam)}
                <ProfileLink steam={c.steam} name={c.name} nav={spectra.navigate} variant="name-link" stopRow />
              {:else}
                {c.name}
              {/if}
            </span>
          </div>
        </LoadBox>
      {/each}
    {:else}
      <!-- Before the data: one held, spinning card per identity metric, so the grid already has its space. -->
      {#each CARDS as card (card.metric)}
        <LoadBox tag="div" class="stat-box" busy name="match-overview-card" key=""></LoadBox>
      {/each}
    {/if}
  </div>
  {#if summary}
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
              {#if p.favs.length}
                <ul class="match-summary-favs">
                  {#each p.favs as f (f.key)}
                    <li>
                      <span>{f.label} {f.value}</span>
                      {#if f.pct != null}
                        <span class="match-summary-bar" aria-hidden="true"><span style="width: {f.pct}%"></span></span>
                      {/if}
                    </li>
                  {/each}
                </ul>
              {/if}
            </div>
          {/each}
        </div>
      {:else}
        <p class="match-summary-empty">{summary.topState}</p>
      {/if}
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
  .match-summary-cards {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(14rem, 1fr));
    gap: 0.5rem;
  }
  .match-summary-card {
    border: 1px solid currentColor;
    border-radius: 0.375rem;
    padding: 0.5rem;
  }
  .match-summary-card-head {
    font-weight: 600;
  }
  .match-summary-team {
    display: block;
    font-weight: normal;
    font-size: 0.85em;
  }
  .match-summary-favs {
    margin: 0.25rem 0 0;
    padding: 0;
    list-style: none;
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
