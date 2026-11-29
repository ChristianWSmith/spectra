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

  // The stage-1 match summary: the team comparison (Team 1 = the CT side key, Team 2 =
  // the T side key, the same side-to-team mapping the scoreboard names its teams by) and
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
  const TOP_PLAYERS = 3;
  // The top players' order: plus-minus descending, ADR descending on ties. sortRows
  // applies the stack's last entry as the primary key.
  const TOP_ORDER = [
    { key: 'adr', desc: true },
    { key: 'plusMinus', desc: true },
  ];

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
    ]);
    const names = namesOf(teamRows.rows, rosterOf(roster.rows));
    const teamUnits = units.slice(0, TEAM_ROWS.length);
    const [plusMinus, adr] = units.slice(TEAM_ROWS.length);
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
        plusMinus: cellValue(plusMinus, p.steamId),
        adr: cellValue(adr, p.steamId),
      }))
      .filter((p) => p.plusMinus != null);
    const top = sortRows(candidates, TOP_ORDER, (k, p) => p[k]).slice(0, TOP_PLAYERS).map((p) => ({
      steam: p.steam,
      name: p.name,
      plusMinus: fmtMetric(p.plusMinus, 'int'),
      adr: cellText(adr, p.steam, 'float1'),
    }));
    const topState = plusMinus.state === 'fresh' ? DASH : cellText(plusMinus, '', 'int');
    return { names, teams, top, topState };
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
        <ol class="match-summary-top">
          {#each summary.top as p (p.steam)}
            <li>
              {#if isSteam(p.steam)}
                <ProfileLink steam={p.steam} name={p.name} nav={spectra.navigate} variant="name-link" />
              {:else}
                {p.name}
              {/if}
              <span class="match-summary-stat">{S.match.summaryPlusMinus} {p.plusMinus}</span>
              <span class="match-summary-stat">{S.match.summaryAdr} {p.adr}</span>
            </li>
          {/each}
        </ol>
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
  .match-summary-top {
    margin: 0;
    padding-left: 1.5rem;
  }
  .match-summary-stat {
    margin-left: 0.75rem;
  }
</style>
