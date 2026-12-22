<script>
  // HeatEventsPreview: the events inside a heatmap selection (a drag or click on the Profile or
  // Maps heatmap), in a full-screen table over the card. Rows are the list read's (heatevents.go):
  // a grenade row reads like the match throw log (thrower, throw chips, where it landed and its
  // zone); a kill, death or damage row reads as the kill feed — the killer and the victim in
  // their own columns, each with its CT/T chip, the weapon and flags, and each one's stored zone
  // with its point. Each row opens the replay at its tick, following the thrower or the attacker.
  import * as S from '../strings/index.js';
  import { DASH } from '../fmt.js';
  import PreviewOverlay from './PreviewOverlay.svelte';
  import DataTable from './DataTable.svelte';
  import SideChip from './SideChip.svelte';
  import Chip from './Chip.svelte';
  import { replayAround, zoneOf } from '../helperdefs.js';
  import { parseThrow } from '../throwfacts.js';
  import UtilLogRow from './UtilLogRow.svelte';
  import MatchCells from './MatchCells.svelte';

  let {
    open = false,
    spectra,
    kind = '',
    loading = false,
    error = '',
    result = null,
    // The page window the card fetched (offset rows skipped, pageSize per
    // page): onPage(delta) asks the card for the next or previous page.
    offset = 0,
    pageSize = 0,
    onPage = null,
    onClose = () => {},
  } = $props();

  const isGrenade = (k) => /_(thrown|det)$/.test(k);
  const utilOf = (k) => k.replace(/_(thrown|det)$/, '');

  // kindLabel names a row's kind (kills, deaths, damage, kd, or a grenade kind) in the catalog words.
  function kindLabel(k) {
    if (k === 'kills') return S.heatmaps.listKindKills;
    if (k === 'deaths') return S.heatmaps.listKindDeaths;
    if (k === 'damage') return S.heatmaps.listKindDamage;
    if (k === 'kd') return S.heatmaps.listKindKd;
    if (k.endsWith('_thrown')) return S.fill(S.heatmaps.listGrenadeThrown, { util: utilOf(k) });
    if (k.endsWith('_det')) return S.fill(S.heatmaps.listGrenadeDet, { util: utilOf(k) });
    return k;
  }

  const title = $derived(
    open ? S.fill(S.heatmaps.listTitle, { kind: kindLabel(kind), count: result ? result.total : 0 }) : '',
  );

  // Each kill-shaped row carries BOTH parties' stored zones (event_zones: resolved when the
  // match was analyzed) — the killer's and the victim's, each beside that party's stored point,
  // so a cell names exactly the position its label was resolved against. A NULL linkage or a
  // missing point is the honest unknown: zoneOf reads it as null and the cell draws the dash.
  const coords = (p) => (p ? `${Math.round(p.x)}, ${Math.round(p.y)}` : DASH);
  // The match cell: the standard three leading cells (MatchCells) — the score
  // line the Match header shows (team_X 13–7 team_Y), the map link and the
  // import date. The row carries its match's team clan names and import date;
  // a match that recorded no clan name synthesizes `team_<player>` from the
  // page's roster rows through the canonical scoreline (lib/teams.js).
  const rosters = $derived(result ? result.rosters || null : null);
  const leadOf = (r) => ({
    ctName: r.ctName,
    tName: r.tName,
    scoreCt: r.scoreCt,
    scoreT: r.scoreT,
    map: r.map,
    extractedAt: r.extractedAt,
    players: (rosters && rosters[r.matchId]) || [],
  });
  // The page window: which page of the selection is on screen and whether
  // another follows it (the card fetches the offset; the overlay only shows it).
  const page = $derived(pageSize > 0 ? Math.floor(offset / pageSize) + 1 : 1);
  const pages = $derived(pageSize > 0 && result ? Math.max(1, Math.ceil(result.total / pageSize)) : 1);
  const hasNext = $derived(!!(result && pageSize > 0 && offset + result.rows.length < result.total));
  const nameOf = (p) => (p ? p.name || p.steamId : DASH);
  // The grenade list reads as the match throw log: one shared row per grenade, with the match in
  // front. The row's throw and detonation come from the list read (heatevents.go): a throw row
  // is its own origin plus its detonation (detPos), a detonation row is its own blast plus its
  // throw (throwPos, throwDetailJson). Each side's zone is that side's stored linkage (the row's
  // own zone is Go's Zone, read under heatZoneRole's role; the paired side's is ThrowZone /
  // DetZone): a side with no stored zone stays null and the cell draws the dash.
  const thrownOf = (r) => r.kind.endsWith('_thrown');
  const logRowOf = (r) => {
    const thrown = thrownOf(r);
    const own = zoneOf(r);
    return {
      seq: r.eventId,
      tick: r.tick,
      throwTick: thrown ? r.tick : (r.throwTick ?? null),
      round: r.round,
      thrower: r.attacker ? r.attacker.steamId : '',
      throwerName: r.attacker ? r.attacker.name || r.attacker.steamId : '',
      kind: utilOf(r.kind),
      damage: r.damage ?? null,
      flashMsTotal: r.flashMs ?? null,
      affected: r.affected || '[]',
      throw: parseThrow(thrown ? r.detailJson : r.throwDetailJson),
      throwZone: thrown ? own : r.throwZone || null,
      detZone: thrown ? r.detZone || null : own,
    };
  };
  const sideCls = (r) => (r.attacker && r.attacker.side ? 'side-' + r.attacker.side : '');
  const listIsGrenade = $derived(isGrenade(kind));

  // openReplay opens the replay at the row's tick, following the thrower (a grenade), the
  // victim of a death, or the attacker, and returns to the route the list was opened from.
  function openReplay(r) {
    const follow = isGrenade(r.kind) || r.kind !== 'deaths' ? r.attacker : r.victim;
    const back = window.location.hash.replace(/^#/, '');
    const tick = isGrenade(r.kind) && !thrownOf(r) && r.throwTick ? r.throwTick : r.tick;
    replayAround(spectra, r.matchId, tick, r.tickRate, { follow: follow ? follow.steamId : undefined, back });
  }

  // The rows' flags, in the order the kill feed shows them (headshot, wallbang, smoke, blind).
  function flagsOf(r) {
    const out = [];
    if (r.headshot) out.push(S.heatmaps.listFlagHeadshot);
    if (r.wallbang) out.push(S.heatmaps.listFlagWallbang);
    if (r.throughSmoke) out.push(S.heatmaps.listFlagSmoke);
    if (r.attackerBlind) out.push(S.heatmaps.listFlagBlind);
    return out;
  }
</script>

{#snippet chipsRow()}
  {#if result && result.truncated}
    <Chip>{S.fill(S.heatmaps.listShowing, { shown: result.rows.length, total: result.total })}</Chip>
  {/if}
  {#if onPage && result && pageSize > 0 && result.total > pageSize}
    <button type="button" class="btn small" disabled={offset <= 0} onclick={() => onPage(-1)}>
      {S.heatmaps.listPagePrev}
    </button>
    <span class="muted">{S.fill(S.heatmaps.listPageOf, { n: page, m: pages })}</span>
    <button type="button" class="btn small" disabled={!hasNext} onclick={() => onPage(1)}>
      {S.heatmaps.listPageNext}
    </button>
  {/if}
{/snippet}

{#snippet zoneCell(label, pt)}
  {label ?? DASH}{#if pt}{' '}<span class="muted">{coords(pt)}</span>{/if}
{/snippet}

<PreviewOverlay {open} {title} {onClose} chips={chipsRow}>
  {#if loading}
    <p class="muted">{S.heatmaps.listLoading}</p>
  {:else if error}
    <p class="error">{error}</p>
  {:else if result && result.rows.length && listIsGrenade}
    <DataTable wrapClass="sql-results heat-events-results">
      {#snippet thead()}
        <tr>
          <th scope="col"><span class="sr-only">{S.utility.colPlay}</span></th>
          <th scope="col">{S.heatmaps.listColMatch}</th>
          <th scope="col">{S.profiles.thMap}</th>
          <th scope="col" title={S.profiles.importedTitle}>{S.profiles.thImported}</th>
          <th scope="col">{S.heatmaps.listColRound}</th>
          <th scope="col">{S.utility.colKind}</th>
          <th scope="col">{S.utility.colThrower}</th>
          <th scope="col" class="num">{S.utility.colDamage}</th>
          <th scope="col" class="num">{S.utility.colBlind}</th>
          <th scope="col" class="num">{S.utility.colAffected}</th>
          <th scope="col">{S.utility.colDetPosition}</th>
          <th scope="col">{S.utility.colPosition}</th>
        </tr>
      {/snippet}
      {#snippet tbody()}
        {#each result.rows as r (r.eventId + ':' + r.kind)}
          <UtilLogRow
            r={logRowOf(r)}
            tickRate={r.tickRate}
            cls={sideCls(r)}
            matchLead={leadOf(r)}
            matchId={r.matchId}
            showTime={false}
            navigate={spectra.navigate}
            report={spectra.report}
            onReplay={() => openReplay(r)}
          />
        {/each}
      {/snippet}
    </DataTable>
  {:else if result && result.rows.length}
    <DataTable wrapClass="sql-results heat-events-results">
      {#snippet thead()}
        <tr>
          <th scope="col"><span class="sr-only">{S.utility.colPlay}</span></th>
          <th scope="col">{S.heatmaps.listColMatch}</th>
          <th scope="col">{S.profiles.thMap}</th>
          <th scope="col" title={S.profiles.importedTitle}>{S.profiles.thImported}</th>
          <th scope="col">{S.heatmaps.listColRound}</th>
          <th scope="col">{S.match.colKiller}</th>
          <th scope="col">{S.match.colVictim}</th>
          <th scope="col">{S.heatmaps.listColWhat}</th>
          <th scope="col">{S.match.colKillerZone}</th>
          <th scope="col">{S.match.colVictimZone}</th>
        </tr>
      {/snippet}
      {#snippet tbody()}
        {#each result.rows as r (r.eventId + ':' + r.kind)}
          <tr>
            <td class="util-actions">
              <button
                type="button"
                class="btn small"
                title={S.heatmaps.listReplay}
                aria-label={S.heatmaps.listReplay}
                onclick={() => openReplay(r)}
              >
                <span class="codicon codicon-play" aria-hidden="true"></span>
              </button>
            </td>
            <MatchCells {...leadOf(r)} navigate={spectra.navigate} />
            <td>{r.round}</td>
            <td>{#if r.attacker}<SideChip side={r.attacker.side} /> {nameOf(r.attacker)}{:else}{DASH}{/if}</td>
            <td>{#if r.victim}<SideChip side={r.victim.side} /> {nameOf(r.victim)}{:else}{DASH}{/if}</td>
            <td>
              <span class="heat-event-kind">{kindLabel(r.kind)}</span>
              {#if r.weapon}<Chip>{r.weapon}</Chip>{/if}
              {#if r.kind === 'damage'}<Chip>{S.fill(S.heatmaps.listDamage, { dmg: r.damage })}</Chip>{/if}
              {#each flagsOf(r) as f (f)}<Chip>{f}</Chip>{/each}
            </td>
            <td>{@render zoneCell(zoneOf(r, 'attackerZone'), r.attackerPos)}</td>
            <td>{@render zoneCell(zoneOf(r, 'victimZone'), r.victimPos)}</td>
          </tr>
        {/each}
      {/snippet}
    </DataTable>
  {:else}
    <p class="muted">{S.heatmaps.listEmpty}</p>
  {/if}
</PreviewOverlay>
