<script>
  import { ProfileBasis } from 'spectra/helpers';
  import { EmptyTableRow } from 'spectra/helpers';
  import { DASH, compareAsc, openRow, fmt1, fmt2, fmtInt, fmtPercent, S } from 'spectra/helpers';
  import { splitTable } from 'spectra/helpers';
  // Per-map breakdown (builtin profile panel): matches, win rate and ADR per map,
  // each cell one stored partitioned read for the context's player (the dim
  // is the map). The win rate is the stored map_win_pct metric (matches won on the
  // map over matches played on it; ties are no win), not a view computation.
  // A row opens the Library filtered to this player and map.
  import { MetricTd, MetricCell, StatCard } from 'spectra/helpers';
  import { dimsOf } from 'spectra/helpers';
  // The map columns beside ADR (K/D and the per-round rates), and the zone cards: the
  // kills and deaths per zone (the stored zone dims; a zone is named by its stored dim).

  let { spectra, context } = $props();
  const steamId = $derived(context.steamId);

  const SEEDS = ['map_matches', 'map_wins', 'map_win_pct', 'map_adr', 'map_kpr', 'map_dpr', 'map_apr', 'map_kd'];
  const ZONE_SEEDS = ['zone_kills', 'zone_deaths'];

  const table = splitTable(() => ({ spectra, steamId, seeds: [...SEEDS, ...ZONE_SEEDS] }));
  const sweep = table.sweep;
  const defs = $derived(table.defs);
  const reads = $derived(table.reads);
  const { cellFor, rawValue } = table;

  // Most matches first, then the map name.
  const maps = $derived(
    dimsOf(reads, SEEDS)
      .map((map) => ({ map, matches: rawValue('map_matches', map) }))
      .sort((a, b) => (b.matches ?? -1) - (a.matches ?? -1) || compareAsc(a.map, b.map)),
  );
  const empty = $derived(table.empty);
  // The zones with a stored kill or death row, by name ('unplaced' is its own zone).
  const zones = $derived(dimsOf(reads, ZONE_SEEDS).sort(compareAsc));

  // Opens the Library filtered to this player's matches on that map (the
  // route query is the Library's receiving contract).
  function openMapInLibrary(map) {
    if (!map || !steamId) return;
    spectra.navigate({ path: '/library', query: { map, player: steamId } });
  }
</script>

<div>
  <h2>{S.profiles.mapsHeading}</h2>
  <ProfileBasis />
  <div class="table-scroll">
    <table class="data-table">
      <thead>
        <tr>
          <th scope="col">{S.profiles.thMap}</th>
          <th scope="col" class="num" title={defs.get('map_matches')?.doc}>{S.profiles.thMatches}</th>
          <th scope="col" class="num" title={defs.get('map_wins')?.doc}>{S.profiles.thWins}</th>
          <th scope="col" class="num" title={defs.get('map_win_pct')?.doc}>{S.profiles.thWinRate}</th>
          <th scope="col" class="num" title={defs.get('map_adr')?.doc}>{S.profiles.thAdr}</th>
          <th scope="col" class="num" title={defs.get('map_kpr')?.doc}>{S.profiles.thKpr}</th>
          <th scope="col" class="num" title={defs.get('map_dpr')?.doc}>{S.profiles.thDpr}</th>
          <th scope="col" class="num" title={defs.get('map_apr')?.doc}>{S.profiles.thApr}</th>
          <th scope="col" class="num" title={defs.get('map_kd')?.doc}>{S.profiles.colKdHead}</th>
        </tr>
      </thead>
      <tbody>
        {#each maps as m (m.map)}
          <tr
            class="clickable"
            tabindex="0"
            title={S.fill(S.profiles.openMapTitle, { map: m.map || DASH })}
            {...openRow(() => openMapInLibrary(m.map))}
          >
            <td>{m.map || DASH}</td>
            {#each [['map_matches', fmtInt], ['map_wins', fmtInt], ['map_win_pct', fmtPercent], ['map_adr', fmt1], ['map_kpr', fmt2], ['map_dpr', fmt2], ['map_apr', fmt2], ['map_kd', fmt2]] as [name, fmt] (name)}
              {@const p = cellFor(name, m.map)}
              <MetricTd pres={p} format={(v) => fmt(v)} chip={sweep.chip(defs.get(name))} />
            {/each}
          </tr>
        {:else}
          <EmptyTableRow colspan={9} {empty} text={S.profiles.noMaps} chip={sweep.chip(empty?.def)} />
        {/each}
      </tbody>
    </table>
  </div>
  {#if zones.length}
    <h3>{S.profiles.zonesHeading}</h3>
    <div class="stat-grid prof-zones">
      {#each zones as zone (zone)}
        <StatCard label={zone}>
          {#snippet valueSlot()}
            <MetricCell pres={cellFor('zone_kills', zone)} format={fmtInt} chip={sweep.chip(defs.get('zone_kills'))} />
          {/snippet}
          {#snippet subSlot()}
            <span class="prof-zone-deaths">{S.profiles.thZoneDeaths} <MetricCell pres={cellFor('zone_deaths', zone)} format={fmtInt} chip={sweep.chip(defs.get('zone_deaths'))} /></span>
          {/snippet}
        </StatCard>
      {/each}
    </div>
  {/if}
</div>

<style>
  .prof-zones {
    display: flex;
    flex-wrap: wrap;
    justify-content: center;
  }
  .prof-zones :global(.stat-cell) {
    flex: 0 1 auto;
    min-width: 10rem;
    text-align: center;
    align-items: center;
  }
</style>
