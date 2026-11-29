<script>
  import { S, DASH, fmt1, fmtMetric, fmtPercent, compareAsc, listPlayers, listedPlayers, loadThen, whileCurrent, splitTable, dimsOf, EmptyTableRow, MetricTd } from 'spectra/helpers';
  // Teammates and matchups (builtin profile panel, DESIGN 5.15 P11). Every number is a
  // stored metric read for the context's player: the round win rate with and without
  // each teammate (keyed by partner), and kills, deaths and K/D by opponent. The
  // difference is the one view step PRODUCT.md allows: one subtraction of two fetched
  // values, for a combinatorial pair (teammate by teammate), labelled in the title.
  // Names come from the player list (listPlayers), the same name source the profile
  // header and the Builder use.

  let { spectra, context } = $props();
  const steamId = $derived(context.steamId);

  const WITH = 'teammate_win_with';
  const WITHOUT = 'teammate_win_without';
  const TOGETHER = 'teammate_matches';
  const KILLS = 'matchup_kills';
  const DEATHS = 'matchup_deaths';
  const KD = 'matchup_kd';
  const SEEDS = [WITH, WITHOUT, TOGETHER, KILLS, DEATHS, KD];

  const table = splitTable(() => ({ spectra, steamId, seeds: SEEDS }));
  const sweep = table.sweep;
  const defs = $derived(table.defs);
  const reads = $derived(table.reads);
  const { cellFor, rawValue } = table;
  const empty = $derived(table.empty);

  // steamId → name, from the library's player list (bots are never listed).
  let names = $state(new Map());
  $effect(() =>
    whileCurrent((isCurrent) => {
      loadThen(
        isCurrent,
        spectra.track(listPlayers('')),
        (rows) => {
          names = new Map(listedPlayers(rows || []).map((r) => [r.steamId, r.name || '']));
        },
        (e) => spectra.report(e),
      );
    }),
  );

  const nameOf = (sid) => names.get(sid) || '';
  const byName = (a, b) => compareAsc(nameOf(a) || a, nameOf(b) || b);

  // Every teammate with a shared match (a partner in any of the teammate reads), by name.
  const teammates = $derived(dimsOf(reads, [WITH, WITHOUT, TOGETHER]).sort(byName));
  // Every opponent met, by name.
  const opponents = $derived(dimsOf(reads, [KILLS, DEATHS, KD]).sort(byName));

  // The difference: with minus without, in percentage points. Both operands are the
  // fetched (already percent-scaled) values; a missing side is no difference.
  function diffOf(sid) {
    const w = rawValue(WITH, sid);
    const wo = rawValue(WITHOUT, sid);
    return w == null || wo == null ? null : w - wo;
  }
  const signed = (v) => (v > 0 ? '+' : v < 0 ? '−' : '') + fmt1(Math.abs(v));
  const toneOf = (d) => (d == null || d === 0 ? '' : d > 0 ? 'cmp-good' : 'cmp-bad');

  // Percent cells show the fetched 0..100 value; other formats go through fmtMetric.
  const cellFormat = (name) => {
    const f = defs.get(name)?.format;
    return f === 'percent' ? fmtPercent : (v) => fmtMetric(v, f);
  };
</script>

<div>
  <h2>{S.profilePanels.teammatesHeading}</h2>
  <table class="data-table">
    <thead>
      <tr>
        <th scope="col">{S.profilePanels.thTeammate}</th>
        <th scope="col" class="num" title={defs.get(WITH)?.doc}>{S.profilePanels.thWinWith}</th>
        <th scope="col" class="num" title={defs.get(WITHOUT)?.doc}>{S.profilePanels.thWinWithout}</th>
        <th scope="col" class="num" title={S.profilePanels.diffTitle}>{S.profilePanels.thWinDiff}</th>
        <th scope="col" class="num" title={defs.get(TOGETHER)?.doc}>{S.profilePanels.thMatchesTogether}</th>
      </tr>
    </thead>
    <tbody>
      {#each teammates as sid (sid)}
        {@const d = diffOf(sid)}
        <tr>
          <td title={sid}>{nameOf(sid) || DASH}</td>
          <MetricTd pres={cellFor(WITH, sid)} format={cellFormat(WITH)} chip={sweep.chip(defs.get(WITH))} />
          <MetricTd pres={cellFor(WITHOUT, sid)} format={cellFormat(WITHOUT)} chip={sweep.chip(defs.get(WITHOUT))} />
          <td class="num" title={S.profilePanels.diffTitle}>
            {#if d == null}{DASH}{:else}<span class={toneOf(d)}>{signed(d)} {S.profilePanels.diffUnit}</span>{/if}
          </td>
          <MetricTd pres={cellFor(TOGETHER, sid)} format={cellFormat(TOGETHER)} chip={sweep.chip(defs.get(TOGETHER))} />
        </tr>
      {:else}
        <EmptyTableRow colspan={5} {empty} text={S.profilePanels.noTeammates} chip={sweep.chip(empty?.def)} />
      {/each}
    </tbody>
  </table>

  <h2>{S.profilePanels.matchupsHeading}</h2>
  <table class="data-table">
    <thead>
      <tr>
        <th scope="col">{S.profilePanels.thOpponent}</th>
        <th scope="col" class="num" title={defs.get(KILLS)?.doc}>{S.profilePanels.thKillsOf}</th>
        <th scope="col" class="num" title={defs.get(DEATHS)?.doc}>{S.profilePanels.thDeathsTo}</th>
        <th scope="col" class="num" title={defs.get(KD)?.doc}>{S.profilePanels.thMatchupKd}</th>
      </tr>
    </thead>
    <tbody>
      {#each opponents as sid (sid)}
        <tr>
          <td title={sid}>{nameOf(sid) || DASH}</td>
          {#each [KILLS, DEATHS, KD] as name (name)}
            <MetricTd pres={cellFor(name, sid)} format={cellFormat(name)} chip={sweep.chip(defs.get(name))} />
          {/each}
        </tr>
      {:else}
        <EmptyTableRow colspan={4} {empty} text={S.profilePanels.noMatchups} chip={sweep.chip(empty?.def)} />
      {/each}
    </tbody>
  </table>
</div>
