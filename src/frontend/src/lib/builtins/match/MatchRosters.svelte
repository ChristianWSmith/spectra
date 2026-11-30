<script>
  import { ProfileLink } from 'spectra/helpers';
  import { namesOf, rosterOf, openRow, CONTROL_SELECTOR, loadForMatch, S } from 'spectra/helpers';
  import { sideSwitchesOf } from 'spectra/helpers';
  import { SQL_ROSTER, SQL_TEAMS, SQL_SWITCHES, teamClass, readUnit, cellText } from 'spectra/helpers';

  // Match rosters, on the Overview: each side's players, with their K, D, A and ADR. Players sit in
  // the default order (kills, then name). The "Other" table appears only when a player has no
  // recorded side.
  let { spectra, context, back = '' } = $props();

  // The stat columns after the player's name: the stored value of each, as its cell text.
  const STAT_COLS = [
    { key: 'match_kills', label: S.match.scoreK, format: 'int' },
    { key: 'match_deaths', label: S.match.scoreD, format: 'int' },
    { key: 'match_assists', label: S.match.scoreA, format: 'int' },
    { key: 'match_adr', label: S.match.colAdr, format: 'float1' },
  ];

  let data = $state(null);

  async function load(matchId) {
    if (matchId == null) return null;
    const [roster, teamRows, switchRows, kills, deaths, assists, adr] = await Promise.all([
      spectra.query(SQL_ROSTER),
      spectra.query(SQL_TEAMS),
      spectra.query(SQL_SWITCHES),
      readUnit(spectra, 'match_kills'),
      readUnit(spectra, 'match_deaths'),
      readUnit(spectra, 'match_assists'),
      readUnit(spectra, 'match_adr'),
    ]);
    const rows = roster.rows;
    const side = (s) => rows.filter((r) => r[2] === s);
    const other = rows.filter((r) => r[2] !== 'ct' && r[2] !== 't');
    const mapRow = (r) => ({ steam: r[0], name: r[1], side: r[2] });
    return {
      switches: sideSwitchesOf(switchRows),
      units: { match_kills: kills, match_deaths: deaths, match_assists: assists, match_adr: adr },
      ct: { name: namesOf(teamRows.rows, rosterOf(rows)).ct, players: side('ct').map(mapRow) },
      t: { name: namesOf(teamRows.rows, rosterOf(rows)).t, players: side('t').map(mapRow) },
      other: other.map(mapRow),
    };
  }

  $effect(
    loadForMatch(
      () => context.matchId,
      load,
      (d) => (data = d),
      (e) => spectra.report(e),
    ),
  );

  const follow = (steam) => spectra.followPlayer(steam, back);
</script>

<div class="roster-grid">
  {#if data}
    {#each [data.ct, data.t] as team, ti (ti)}
      <section>
        <h2 class={teamClass(ti === 0 ? 'ct' : 't')}>{team.name} {S.match.rosterSuffix}</h2>
        <table class="data-table">
          <thead>
            <tr>
              <th scope="col">{S.match.colPlayer}</th>
              {#each STAT_COLS as c (c.key)}
                <th scope="col" class="num">{c.label}</th>
              {/each}
            </tr>
          </thead>
          <tbody>
            {#each team.players as p (p.steam)}
              <tr class="clickable" tabindex="0" {...openRow(() => follow(p.steam), { ignore: CONTROL_SELECTOR, enterOnly: true })}>
                <td class={teamClass(p.side)}>
                  <ProfileLink steam={p.steam} name={p.name} nav={spectra.navigate} variant="name-link" stopRow cls={teamClass(p.side)} />
                </td>
                {#each STAT_COLS as c (c.key)}
                  <td class="num">{cellText(data.units[c.key], p.steam, c.format)}</td>
                {/each}
              </tr>
            {/each}
          </tbody>
        </table>
      </section>
    {/each}
    {#if data.other.length > 0}
      <section>
        <h2>{S.match.rosterOther}</h2>
        <table class="data-table">
          <thead>
            <tr>
              <th scope="col">{S.match.colPlayer}</th>
              {#each STAT_COLS as c (c.key)}
                <th scope="col" class="num">{c.label}</th>
              {/each}
            </tr>
          </thead>
          <tbody>
            {#each data.other as p (p.steam)}
              <tr class="clickable" tabindex="0" {...openRow(() => follow(p.steam), { ignore: CONTROL_SELECTOR, enterOnly: true })}>
                <td>{p.name}</td>
                {#each STAT_COLS as c (c.key)}
                  <td class="num">{cellText(data.units[c.key], p.steam, c.format)}</td>
                {/each}
              </tr>
            {/each}
          </tbody>
        </table>
      </section>
    {/if}
  {/if}
</div>
