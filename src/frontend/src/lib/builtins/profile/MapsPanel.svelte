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
  import { MetricTd } from 'spectra/helpers';
  import { dimsOf } from 'spectra/helpers';
  // Per-map rates and the matches each map is built on (the sample). Map wins and the zone
  // kills and deaths are counts and are not shown (rates only).

  let { spectra, context } = $props();
  const steamId = $derived(context.steamId);

  const SEEDS = ['career_map_matches', 'career_map_win_pct', 'career_map_adr', 'career_map_kpr', 'career_map_dpr', 'career_map_apr', 'career_map_kd'];

  const table = splitTable(() => ({ spectra, steamId, seeds: SEEDS }));
  const sweep = table.sweep;
  const defs = $derived(table.defs);
  const reads = $derived(table.reads);
  const { cellFor, rawValue } = table;

  // Most matches first, then the map name.
  const maps = $derived(
    dimsOf(reads, SEEDS)
      .map((map) => ({ map, matches: rawValue('career_map_matches', map) }))
      .sort((a, b) => (b.matches ?? -1) - (a.matches ?? -1) || compareAsc(a.map, b.map)),
  );
  const empty = $derived(table.empty);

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
          <th scope="col" class="num" title={defs.get('career_map_matches')?.doc}>{S.profiles.thMatches}</th>
          <th scope="col" class="num" title={defs.get('career_map_win_pct')?.doc}>{S.profiles.thWinRate}</th>
          <th scope="col" class="num" title={defs.get('career_map_adr')?.doc}>{S.profiles.thAdr}</th>
          <th scope="col" class="num" title={defs.get('career_map_kpr')?.doc}>{S.profiles.thKpr}</th>
          <th scope="col" class="num" title={defs.get('career_map_dpr')?.doc}>{S.profiles.thDpr}</th>
          <th scope="col" class="num" title={defs.get('career_map_apr')?.doc}>{S.profiles.thApr}</th>
          <th scope="col" class="num" title={defs.get('career_map_kd')?.doc}>{S.profiles.colKdHead}</th>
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
            {#each [['career_map_matches', fmtInt], ['career_map_win_pct', fmtPercent], ['career_map_adr', fmt1], ['career_map_kpr', fmt2], ['career_map_dpr', fmt2], ['career_map_apr', fmt2], ['career_map_kd', fmt2]] as [name, fmt] (name)}
              {@const p = cellFor(name, m.map)}
              <MetricTd pres={p} format={(v) => fmt(v)} chip={sweep.chip(defs.get(name))} />
            {/each}
          </tr>
        {:else}
          {#if !table.pendingOf(SEEDS)}<EmptyTableRow colspan={8} {empty} text={S.profiles.noMaps} chip={sweep.chip(empty?.def)} />{/if}
        {/each}
      </tbody>
    </table>
  </div>
</div>

<style>
</style>
