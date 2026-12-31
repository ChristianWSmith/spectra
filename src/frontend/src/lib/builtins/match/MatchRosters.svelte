<script>
  import { DataTable } from 'spectra/helpers';
  import { Slot } from 'spectra/helpers';
  import { ProfileLink } from 'spectra/helpers';
  import { openRow, CONTROL_SELECTOR, whileCurrent, progressive, S, fmtMetric, sortRows, cellValue } from 'spectra/helpers';
  import { matchReads, teamClass, unitAsReady } from 'spectra/helpers';
  import { metricCatalog, metricHeader } from 'spectra/helpers';
  import { unitRead } from 'spectra/helpers';

  // Match rosters, on the Overview: each side's players, with their K, D, A and ADR. Players sit in
  // the default order (kills, then name — the stored match_kills metric, sorted here; SQL_ROSTER
  // orders by name because a count in a view's SQL is a statistic, and counts are metrics).
  // The "Other" table appears only when a player has no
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

  // The reads, each its own slot: the roster and the team names, and one unit per stat. Null until it arrives.
  const teamReads = matchReads(() => spectra);
  const roster = $derived(teamReads.roster);
  let units = $state({});

  $effect(() =>
    whileCurrent((isCurrent) => {
      const matchId = context.matchId;
      teamReads.reset();
      units = {};
      catalog = null;
      if (matchId == null) return;
      const reads = progressive({ isCurrent });
      reads.add('catalog', () => metricCatalog(spectra), { apply: (m) => (catalog = m) });
      teamReads.add(reads);
      for (const c of STAT_COLS) {
        reads.add(c.key, () => unitAsReady(spectra, c.key), { apply: (u) => (units = { ...units, [c.key]: u }) });
      }
    }),
  );

  const fmtOf = (format) => (v) => fmtMetric(v, format);

  const mapRow = (r) => ({ steam: r[0], name: r[1], side: r[2] });
  // The default order (kills, then name): the stored match_kills metric sorted with sortRows —
  // descending, a player with no stored value last (sortRows' null rule), the roster's own name
  // order as the tie-break. Until that read lands every row has no value, so the rows sit in name
  // order and take their kills order when it settles.
  const ordered = $derived(
    roster
      ? sortRows(roster.map(mapRow), [{ key: 'match_kills', desc: true }], (k, p) => cellValue(units.match_kills, p.steam))
      : null,
  );
  // The team blocks: CT and T always (their names pending until the teams arrive), and Other when a player has no side.
  const sideOf = (s) => (ordered ? ordered.filter((r) => r.side === s) : null);
  const other = $derived(ordered ? ordered.filter((r) => r.side !== 'ct' && r.side !== 't') : []);
  const nameRead = (side) => teamReads.nameRead(side, '');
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
      <DataTable>
        {#snippet thead()}
          <tr>
            <th scope="col">{S.match.colPlayer}</th>
            {#each STAT_COLS as c (c.key)}
              <th scope="col" class="num">{headerOf(c)}</th>
            {/each}
          </tr>
        {/snippet}
        {#snippet tbody()}
          {#each team.players ?? [] as p (p.steam)}
            <tr class="clickable" tabindex="0" {...openRow(() => follow(p.steam), { ignore: CONTROL_SELECTOR, enterOnly: true })}>
              <td class={teamClass(p.side)}>
                <ProfileLink steam={p.steam} name={p.name} nav={spectra.navigate} variant="name-link" stopRow cls={teamClass(p.side)} />
              </td>
              {#each STAT_COLS as c (c.key)}
                <td class="num"><Slot read={unitRead(units[c.key], p.steam)} format={fmtOf(c.format)} /></td>
              {/each}
            </tr>
          {/each}
        {/snippet}
      </DataTable>
    </section>
  {/each}
  {#if other.length > 0}
    <section>
      <h2>{S.match.rosterOther}</h2>
      <DataTable>
        {#snippet thead()}
          <tr>
            <th scope="col">{S.match.colPlayer}</th>
            {#each STAT_COLS as c (c.key)}
              <th scope="col" class="num">{headerOf(c)}</th>
            {/each}
          </tr>
        {/snippet}
        {#snippet tbody()}
          {#each other as p (p.steam)}
            <tr class="clickable" tabindex="0" {...openRow(() => follow(p.steam), { ignore: CONTROL_SELECTOR, enterOnly: true })}>
              <td>{p.name}</td>
              {#each STAT_COLS as c (c.key)}
                <td class="num"><Slot read={unitRead(units[c.key], p.steam)} format={fmtOf(c.format)} /></td>
              {/each}
            </tr>
          {/each}
        {/snippet}
      </DataTable>
    </section>
  {/if}
</div>
