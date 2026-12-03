<script>
  import { Slot } from 'spectra/helpers';
  import { ProfileLink } from 'spectra/helpers';
  import { namesOf, rosterOf, openRow, CONTROL_SELECTOR, whileCurrent, progressive, S, fmtMetric } from 'spectra/helpers';
  import { SQL_ROSTER, SQL_TEAMS, teamClass, unitAsReady } from 'spectra/helpers';
  import { metricCatalog, metricHeader } from 'spectra/helpers';

  // Match rosters, on the Overview: each side's players, with their K, D, A and ADR. Players sit in
  // the default order (kills, then name). The "Other" table appears only when a player has no
  // recorded side. The frame draws at once: each side's name, the roster and each stat fill in as they arrive.
  let { spectra, context, back = '' } = $props();

  // The stat columns after the player's name: the stored value of each, as its cell text.
  const STAT_COLS = [
    { key: 'match_kills', format: 'int' },
    { key: 'match_deaths', format: 'int' },
    { key: 'match_assists', format: 'int' },
    { key: 'match_adr', format: 'float1' },
  ];
  // The metric catalog by name, read once per match: a column's header is the metric's short name, else its title.
  let catalog = $state(null);
  const headerOf = (c) => (catalog ? metricHeader(catalog.get(c.key), c.key) : '');

  // A read's state object, the one shape a Slot reads: pending until it settles, then its word.
  const PENDING_READ = { state: 'pending', value: null, error: '' };
  // The reads, each its own slot: the roster and the team names, and one unit per stat. Null until it arrives.
  // rosterRead and teamsRead are the two name reads as state objects (a failure shows in the team's name).
  let roster = $state(null);
  let teams = $state(null);
  let rosterRead = $state(PENDING_READ);
  let teamsRead = $state(PENDING_READ);
  let units = $state({});

  $effect(() =>
    whileCurrent((isCurrent) => {
      const matchId = context.matchId;
      roster = null;
      teams = null;
      rosterRead = PENDING_READ;
      teamsRead = PENDING_READ;
      units = {};
      catalog = null;
      if (matchId == null) return;
      const reads = progressive({ isCurrent });
      const failed = (_, slot) => spectra.report(slot.cause);
      reads.add('catalog', () => metricCatalog(spectra), { apply: (m) => (catalog = m) });
      reads.add('roster', () => spectra.queryAsReady(SQL_ROSTER), {
        apply: (r) => {
          roster = r.rows;
          rosterRead = { state: 'value', value: r.rows, error: '' };
        },
        fail: (e, slot) => {
          failed(e, slot);
          rosterRead = { state: 'failed', value: null, error: slot.error };
        },
      });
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
      for (const c of STAT_COLS) {
        reads.add(c.key, () => unitAsReady(spectra, c.key), { apply: (u) => (units = { ...units, [c.key]: u }) });
      }
    }),
  );

  // One subject's value in a unit, as the state object its Slot reads: pending while the unit is in flight,
  // failed with the unit's error (the metric presentation's precedence), else the subject's row or no data.
  function cellRead(u, key) {
    if (!u || u.pending || u.state === 'processing') return PENDING_READ;
    if (u.state === 'failed') return { state: 'failed', value: null, error: u.error };
    return u.map.has(key) ? { state: 'value', value: u.map.get(key), error: '' } : { state: 'nodata', value: null, error: '' };
  }
  const fmtOf = (format) => (v) => fmtMetric(v, format);

  const mapRow = (r) => ({ steam: r[0], name: r[1], side: r[2] });
  // The team blocks: CT and T always (their names pending until the teams arrive), and Other when a player has no side.
  const names = $derived(roster && teams ? namesOf(teams, rosterOf(roster)) : null);
  const sideOf = (s) => (roster ? roster.filter((r) => r[2] === s).map(mapRow) : null);
  const other = $derived(roster ? roster.filter((r) => r[2] !== 'ct' && r[2] !== 't').map(mapRow) : []);
  // A team's name as the state its Slot reads: the first failed name read, else the name once both have arrived.
  const nameRead = (side) => {
    const failedRead = [teamsRead, rosterRead].find((r) => r.state === 'failed');
    if (failedRead) return failedRead;
    return names?.[side] == null ? PENDING_READ : { state: 'value', value: names[side], error: '' };
  };
  const TEAMS = $derived([
    { side: 'ct', name: nameRead('ct'), players: sideOf('ct') },
    { side: 't', name: nameRead('t'), players: sideOf('t') },
  ]);

  const follow = (steam) => spectra.followPlayer(steam, back);
</script>

<div class="roster-grid">
  {#each TEAMS as team (team.side)}
    <section>
      <h2 class={teamClass(team.side)}><Slot read={team.name} format={(n) => `${n} ${S.match.rosterSuffix}`} /></h2>
      <table class="data-table">
        <thead>
          <tr>
            <th scope="col">{S.match.colPlayer}</th>
            {#each STAT_COLS as c (c.key)}
              <th scope="col" class="num">{headerOf(c)}</th>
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
                <td class="num"><Slot read={cellRead(units[c.key], p.steam)} format={fmtOf(c.format)} /></td>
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
              <th scope="col" class="num">{headerOf(c)}</th>
            {/each}
          </tr>
        </thead>
        <tbody>
          {#each other as p (p.steam)}
            <tr class="clickable" tabindex="0" {...openRow(() => follow(p.steam), { ignore: CONTROL_SELECTOR, enterOnly: true })}>
              <td>{p.name}</td>
              {#each STAT_COLS as c (c.key)}
                <td class="num"><Slot read={cellRead(units[c.key], p.steam)} format={fmtOf(c.format)} /></td>
              {/each}
            </tr>
          {/each}
        </tbody>
      </table>
    </section>
  {/if}
</div>
