<script>
  import { ProfileLink } from 'spectra/helpers';
  import { sideSwitchesOf, openRow, CONTROL_SELECTOR, loadForMatch, S } from 'spectra/helpers';
  import { SQL_ROSTER, SQL_SWITCHES, STATE_WORD, readUnit, cellText, kdaText } from 'spectra/helpers';
  import { isSteam } from 'spectra/helpers';
  import { LoadBox } from 'spectra/helpers';
  import { SQL_TEAMS, namesOf, rosterOf, cellValue, sortRows, fmtMetric, DASH } from 'spectra/helpers';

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

  // The stage-1 match summary: the team comparison. The team_* metrics are keyed by team
  // (subject_key 'ct' / 't' = the team that FINISHED on CT / T, via teamKeyAt), so Team 1
  // and Team 2 are the two teams as the match records them, not the sides of each half; the
  // view pairs the stored values per team key and names them from the teams table. Also
  // the top players by plus-minus, then ADR. Every number is a stored metric; this view
  // only orders, groups, pages and formats them.
  const TEAM_ROWS = [
    { metric: 'team_rounds_won', label: S.match.summaryRoundsWon, format: 'int' },
    { metric: 'team_pistol_won', label: S.match.summaryPistolWon, format: 'int' },
    { metric: 'team_force_win_rate', label: S.match.summaryForceWin, format: 'percent' },
    { metric: 'team_eco_force_win_rate', label: S.match.summaryEcoForceWin, format: 'percent' },
    { metric: 'team_clutch_wins', label: S.match.summaryClutchWins, format: 'int' },
    { metric: 'team_clutch_situations', label: S.match.summaryClutchSituations, format: 'int' },
    { metric: 'team_bomb_plants', label: S.match.summaryBombPlants, format: 'int' },
    { metric: 'team_bomb_defuses', label: S.match.summaryBombDefuses, format: 'int' },
  ];
  // The observations (DESIGN 6.4): up to five team-comparison sentences, each about one stored
  // team metric and linking to its tab (the router's MATCH_TABS slug, lowercased). The leader is
  // the team with the larger stored value (an ordering, no arithmetic); the numbers shown are the
  // stored values, formatted.
  const OBSERVATIONS = [
    { metric: 'team_rounds_won', format: 'int', tab: 'rounds', lead: S.match.obsRoundsLead, tie: S.match.obsRoundsTie },
    { metric: 'team_eco_force_win_rate', format: 'percent', tab: 'economy', lead: S.match.obsEcoForceLead, tie: S.match.obsEcoForceTie },
    { metric: 'team_opening_kills', format: 'int', tab: 'openings', lead: S.match.obsOpeningLead, tie: S.match.obsOpeningTie },
    { metric: 'team_clutch_wins', format: 'int', tab: 'trades', lead: S.match.obsClutchLead, tie: S.match.obsClutchTie },
    { metric: 'team_flash_assists', format: 'int', tab: 'utility', lead: S.match.obsFlashLead, tie: S.match.obsFlashTie },
  ];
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

  async function loadSummary(matchId) {
    if (matchId == null) return null;
    const [teamRows, roster, ...units] = await Promise.all([
      spectra.query(SQL_TEAMS),
      spectra.query(SQL_ROSTER),
      ...TEAM_ROWS.map((r) => readUnit(spectra, r.metric)),
      readUnit(spectra, 'plus_minus'),
      readUnit(spectra, 'adr'),
      readUnit(spectra, 'kills'),
      readUnit(spectra, 'deaths'),
      readUnit(spectra, 'assists'),
      ...Z_METRICS.map((c) => readUnit(spectra, c.z)),
      ...Z_METRICS.map((c) => readUnit(spectra, c.metric)),
    ]);
    const names = namesOf(teamRows.rows, rosterOf(roster.rows));
    const teamUnits = units.slice(0, TEAM_ROWS.length);
    const obsUnits = await Promise.all(OBSERVATIONS.map((o) => readUnit(spectra, o.metric)));
    const [plusMinus, adr, kills, deaths, assists] = units.slice(TEAM_ROWS.length, TEAM_ROWS.length + 5);
    const zUnits = units.slice(TEAM_ROWS.length + 5, TEAM_ROWS.length + 5 + Z_METRICS.length);
    const baseUnits = units.slice(TEAM_ROWS.length + 5 + Z_METRICS.length);
    const teams = TEAM_ROWS.map((r, i) => ({
      key: r.metric,
      label: r.label,
      one: cellText(teamUnits[i], 'ct', r.format),
      two: cellText(teamUnits[i], 't', r.format),
    }));
    const candidates = rosterOf(roster.rows)
      .map((p) => ({
        steam: p.steamId,
        name: p.name,
        side: p.side,
        plusMinus: cellValue(plusMinus, p.steamId),
        adr: cellValue(adr, p.steamId),
      }))
      .filter((p) => p.plusMinus != null);
    const top = sortRows(candidates, TOP_ORDER, (k, p) => p[k]).slice(0, TOP_PLAYERS).map((p) => {
      // The two favourable metrics with the largest z-score; a z of zero or below is not favourable.
      const favs = Z_METRICS.map((c, i) => ({
        key: c.z,
        label: c.label,
        z: cellValue(zUnits[i], p.steam),
        value: cellText(baseUnits[i], p.steam, c.format),
        zText: fmtMetric(cellValue(zUnits[i], p.steam), 'float2'),
      }))
        .filter((f) => f.z != null && f.z > 0);
      return {
        steam: p.steam,
        name: p.name,
        team: p.side === 'ct' ? names.ct || S.match.summaryTeam1 : names.t || S.match.summaryTeam2,
        kills: cellText(kills, p.steam, 'int'),
        deaths: cellText(deaths, p.steam, 'int'),
        assists: cellText(assists, p.steam, 'int'),
        adr: cellText(adr, p.steam, 'float1'),
        favs: sortRows(favs, [{ key: 'z', desc: true }], (k, f) => f[k]).slice(0, FAVOURABLE),
      };
    });
    const topState = plusMinus.state === 'fresh' ? DASH : cellText(plusMinus, '', 'int');
    const observations = observationsOf(matchId, names, obsUnits);
    return { names, teams, top, topState, observations };
  }

  // observationsOf builds the sentences whose stored values both exist. A metric with a missing
  // value on either side is left out (no notice, no dash).
  function observationsOf(matchId, names, obsUnits) {
    const out = [];
    OBSERVATIONS.forEach((o, i) => {
      const u = obsUnits[i];
      const ct = cellValue(u, 'ct');
      const t = cellValue(u, 't');
      if (ct == null || t == null) return;
      const ctText = cellText(u, 'ct', o.format);
      const tText = cellText(u, 't', o.format);
      const href = `#/match/${matchId}/${o.tab}`;
      let text;
      if (ct === t) text = S.fill(o.tie, { value: ctText });
      else if (ct > t) text = S.fill(o.lead, { leader: names.ct || S.match.summaryTeam1, lead: ctText, trail: tText });
      else text = S.fill(o.lead, { leader: names.t || S.match.summaryTeam2, lead: tText, trail: ctText });
      out.push({ key: o.metric, text, href });
    });
    return out;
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
      {#if summary.observations.length}
        <h3 class="match-summary-head">{S.match.summaryObservationsHead}</h3>
        <ul class="match-summary-observations">
          {#each summary.observations as o (o.key)}
            <li><a href={o.href}>{o.text}</a></li>
          {/each}
        </ul>
      {/if}
      <h3 class="match-summary-head">{S.match.summaryTeamsHead}</h3>
      <table class="match-summary-teams">
        <thead>
          <tr>
            <th scope="col">{S.match.summaryMetricCol}</th>
            <th scope="col">{S.match.summaryTeam1}<span class="match-summary-name">{summary.names.ct}</span></th>
            <th scope="col">{S.match.summaryTeam2}<span class="match-summary-name">{summary.names.t}</span></th>
          </tr>
        </thead>
        <tbody>
          {#each summary.teams as row (row.key)}
            <tr>
              <th scope="row">{row.label}</th>
              <td>{row.one}</td>
              <td>{row.two}</td>
            </tr>
          {/each}
        </tbody>
      </table>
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
                <span class="match-summary-team">{p.team}</span>
              </div>
              <div class="match-summary-card-line">
                <span class="match-summary-stat">{S.match.summaryCardKills} {p.kills}</span>
                <span class="match-summary-stat">{S.match.summaryCardDeaths} {p.deaths}</span>
                <span class="match-summary-stat">{S.match.summaryCardAssists} {p.assists}</span>
                <span class="match-summary-stat">{S.match.summaryAdr} {p.adr}</span>
              </div>
              {#if p.favs.length}
                <ul class="match-summary-favs">
                  {#each p.favs as f (f.key)}
                    <li>
                      <span>{f.label} {f.value}</span>
                      <span class="match-summary-stat">{S.match.summaryCardZ} {f.zText}</span>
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
</section>

<style>
  .match-summary {
    margin-top: 1rem;
  }
  .match-summary-head {
    margin: 0.75rem 0 0.25rem;
    font-size: 1rem;
  }
  .match-summary-teams {
    width: 100%;
    border-collapse: collapse;
  }
  .match-summary-teams th,
  .match-summary-teams td {
    padding: 0.25rem 0.5rem;
    text-align: right;
  }
  .match-summary-teams th:first-child,
  .match-summary-teams tbody th {
    text-align: left;
  }
  .match-summary-name {
    display: block;
    font-weight: normal;
    font-size: 0.85em;
  }
  .match-summary-observations {
    margin: 0.25rem 0 0;
    padding-left: 1.25rem;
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
  .match-summary-card-line,
  .match-summary-favs {
    margin: 0.25rem 0 0;
    padding: 0;
    list-style: none;
  }
  .match-summary-stat {
    margin-right: 0.75rem;
  }
</style>
