<script>
  import { ProfileBasis } from 'spectra/helpers';
  import { S, DASH, fmtMetric, fmtPercent, compareAsc, listPlayers, listedPlayers, loadThen, whileCurrent, splitTable, dimsOf, EmptyTableRow, MetricTd } from 'spectra/helpers';
  // Matchups (builtin profile panel, DESIGN 5.15 P11, split from the Teammates panel
  // by PF-11): kills, deaths and K/D by opponent. Every number is a stored metric read
  // for the context's player. Names come from the player list (listPlayers), the same
  // name source the profile header and the Builder use. Sits in the Combat tab.

  let { spectra, context } = $props();
  const steamId = $derived(context.steamId);

  const KILLS = 'matchup_kills';
  const DEATHS = 'matchup_deaths';
  const KD = 'matchup_kd';
  const SEEDS = [KILLS, DEATHS, KD];

  const table = splitTable(() => ({ spectra, steamId, seeds: SEEDS }));
  const sweep = table.sweep;
  const defs = $derived(table.defs);
  const reads = $derived(table.reads);
  const { cellFor } = table;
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

  // Every opponent met, by name.
  const opponents = $derived(dimsOf(reads, SEEDS).sort(byName));

  // Percent cells show the fetched 0..100 value; other formats go through fmtMetric.
  const cellFormat = (name) => {
    const f = defs.get(name)?.format;
    return f === 'percent' ? fmtPercent : (v) => fmtMetric(v, f);
  };
</script>

<div>
  <h2>{S.profilePanels.matchupsHeading}</h2>
  <ProfileBasis />
  <div class="table-scroll">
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
            {#each SEEDS as name (name)}
              <MetricTd pres={cellFor(name, sid)} format={cellFormat(name)} chip={sweep.chip(defs.get(name))} />
            {/each}
          </tr>
        {:else}
          <EmptyTableRow colspan={4} {empty} text={S.profilePanels.noMatchups} chip={sweep.chip(empty?.def)} />
        {/each}
      </tbody>
    </table>
  </div>
</div>
