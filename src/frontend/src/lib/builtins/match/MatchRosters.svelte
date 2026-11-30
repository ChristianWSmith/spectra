<script>
  import { ProfileLink } from 'spectra/helpers';
  import { namesOf, rosterOf, openRow, CONTROL_SELECTOR, loadForMatch, S } from 'spectra/helpers';
  import { sideSwitchesOf } from 'spectra/helpers';
  import { SQL_ROSTER, SQL_TEAMS, SQL_SWITCHES, startClass } from 'spectra/helpers';

  // Match rosters: each side's players, as a name list. The Scoreboard tab's
  // table above already shows each player's K/D/A and ADR, so this block repeats
  // neither. Players sit in the default order (kills, then name). The "Other"
  // table appears only when a player has no recorded side.
  let { spectra, context, back = '' } = $props();

  let data = $state(null);

  async function load(matchId) {
    if (matchId == null) return null;
    const [roster, teamRows, switchRows] = await Promise.all([
      spectra.query(SQL_ROSTER),
      spectra.query(SQL_TEAMS),
      spectra.query(SQL_SWITCHES),
    ]);
    const rows = roster.rows;
    const side = (s) => rows.filter((r) => r[2] === s);
    const other = rows.filter((r) => r[2] !== 'ct' && r[2] !== 't');
    const mapRow = (r) => ({ steam: r[0], name: r[1], side: r[2] });
    return {
      switches: sideSwitchesOf(switchRows),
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
      <section class="panel">
        <h2 class={startClass(ti === 0 ? 'ct' : 't', data.switches)}>{team.name} {S.match.rosterSuffix}</h2>
        <table class="data-table">
          <thead>
            <tr>
              <th scope="col">{S.match.colPlayer}</th>
            </tr>
          </thead>
          <tbody>
            {#each team.players as p (p.steam)}
              <tr class="clickable" tabindex="0" {...openRow(() => follow(p.steam), { ignore: CONTROL_SELECTOR, enterOnly: true })}>
                <td class={startClass(p.side, data.switches)}>
                  <ProfileLink steam={p.steam} name={p.name} nav={spectra.navigate} variant="name-link" stopRow cls={startClass(p.side, data.switches)} />
                </td>
              </tr>
            {/each}
          </tbody>
        </table>
      </section>
    {/each}
    {#if data.other.length > 0}
      <section class="panel">
        <h2>{S.match.rosterOther}</h2>
        <table class="data-table">
          <tbody>
            {#each data.other as p (p.steam)}
              <tr class="clickable" tabindex="0" {...openRow(() => follow(p.steam), { ignore: CONTROL_SELECTOR, enterOnly: true })}>
                <td>{p.name}</td>
              </tr>
            {/each}
          </tbody>
        </table>
      </section>
    {/if}
  {/if}
</div>
