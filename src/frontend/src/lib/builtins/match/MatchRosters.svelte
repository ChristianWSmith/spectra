<script>
  import { ProfileLink } from 'spectra/helpers';
  import { namesOf, rosterOf, openRow, CONTROL_SELECTOR, whileCurrent, progressive, S } from 'spectra/helpers';
  import { SQL_ROSTER, SQL_TEAMS, teamClass, unitAsReady, cellText } from 'spectra/helpers';

  // Match rosters, on the Overview: each side's players, with their K, D, A and ADR. Players sit in
  // the default order (kills, then name). The "Other" table appears only when a player has no
  // recorded side. The frame draws at once: each side's name, the roster and each stat fill in as they arrive.
  let { spectra, context, back = '' } = $props();

  // The stat columns after the player's name: the stored value of each, as its cell text.
  const STAT_COLS = [
    { key: 'match_kills', label: S.match.scoreK, format: 'int' },
    { key: 'match_deaths', label: S.match.scoreD, format: 'int' },
    { key: 'match_assists', label: S.match.scoreA, format: 'int' },
    { key: 'match_adr', label: S.match.colAdr, format: 'float1' },
  ];

  // The reads, each its own slot: the roster and the team names, and one unit per stat. Null until it arrives.
  let roster = $state(null);
  let teams = $state(null);
  let units = $state({});

  $effect(() =>
    whileCurrent((isCurrent) => {
      const matchId = context.matchId;
      roster = null;
      teams = null;
      units = {};
      if (matchId == null) return;
      const reads = progressive({ isCurrent });
      const failed = (_, slot) => spectra.report(slot.cause);
      reads.add('roster', () => spectra.queryAsReady(SQL_ROSTER), { apply: (r) => (roster = r.rows), fail: failed });
      reads.add('teams', () => spectra.queryAsReady(SQL_TEAMS), { apply: (r) => (teams = r.rows), fail: failed });
      for (const c of STAT_COLS) {
        reads.add(c.key, () => unitAsReady(spectra, c.key), { apply: (u) => (units = { ...units, [c.key]: u }) });
      }
    }),
  );

  const mapRow = (r) => ({ steam: r[0], name: r[1], side: r[2] });
  // The team blocks: CT and T always (their names pending until the teams arrive), and Other when a player has no side.
  const names = $derived(roster && teams ? namesOf(teams, rosterOf(roster)) : null);
  const sideOf = (s) => (roster ? roster.filter((r) => r[2] === s).map(mapRow) : null);
  const other = $derived(roster ? roster.filter((r) => r[2] !== 'ct' && r[2] !== 't').map(mapRow) : []);
  const TEAMS = $derived([
    { side: 'ct', name: names?.ct, players: sideOf('ct') },
    { side: 't', name: names?.t, players: sideOf('t') },
  ]);

  const follow = (steam) => spectra.followPlayer(steam, back);
</script>

<div class="roster-grid">
  {#each TEAMS as team (team.side)}
    <section>
      <h2 class={teamClass(team.side)}>{#if team.name != null}{team.name} {S.match.rosterSuffix}{:else}<span class="pending-dot" role="img" aria-label={S.profiles.p1PendingLabel}></span>{/if}</h2>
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
          {#each team.players ?? [] as p (p.steam)}
            <tr class="clickable" tabindex="0" {...openRow(() => follow(p.steam), { ignore: CONTROL_SELECTOR, enterOnly: true })}>
              <td class={teamClass(p.side)}>
                <ProfileLink steam={p.steam} name={p.name} nav={spectra.navigate} variant="name-link" stopRow cls={teamClass(p.side)} />
              </td>
              {#each STAT_COLS as c (c.key)}
                <td class="num">{#if !units[c.key]}<span class="pending-dot" role="img" aria-label={S.profiles.p1PendingLabel}></span>{:else}{cellText(units[c.key], p.steam, c.format)}{/if}</td>
              {/each}
            </tr>
          {/each}
        </tbody>
      </table>
    </section>
  {/each}
  {#if other.length > 0}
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
          {#each other as p (p.steam)}
            <tr class="clickable" tabindex="0" {...openRow(() => follow(p.steam), { ignore: CONTROL_SELECTOR, enterOnly: true })}>
              <td>{p.name}</td>
              {#each STAT_COLS as c (c.key)}
                <td class="num">{#if !units[c.key]}<span class="pending-dot" role="img" aria-label={S.profiles.p1PendingLabel}></span>{:else}{cellText(units[c.key], p.steam, c.format)}{/if}</td>
              {/each}
            </tr>
          {/each}
        </tbody>
      </table>
    </section>
  {/if}
</div>
