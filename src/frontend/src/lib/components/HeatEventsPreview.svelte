<script>
  // HeatEventsPreview: the events inside a heatmap selection (a drag or click on the Profile or
  // Maps heatmap), in a full-screen table over the card. Rows are the list read's (heatevents.go):
  // a grenade row reads like the match throw log (thrower, throw chips, where it landed and its
  // zone); a kill, death or damage row reads as the kill feed (attacker to victim, weapon, flags).
  // Each row opens the replay at its tick, following the thrower or the attacker.
  import * as S from '../strings/index.js';
  import { DASH } from '../fmt.js';
  import PreviewOverlay from './PreviewOverlay.svelte';
  import DataTable from './DataTable.svelte';
  import SideChip from './SideChip.svelte';
  import Chip from './Chip.svelte';
  import { replayAround } from '../helperdefs.js';
  import { loadActiveZoneMeta } from '../activezones.js';
  import { zoneAt } from './zonefootprint.js';
  import { parseThrow } from '../throwfacts.js';
  import UtilLogRow from './UtilLogRow.svelte';

  let {
    open = false,
    spectra,
    kind = '',
    loading = false,
    error = '',
    result = null,
    map = '',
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

  // The map's active zone meta names where a point lands (the throw and det zones of the throw log).
  let meta = $state(null);
  $effect(() => {
    if (!open || !map) {
      meta = null;
      return;
    }
    let live = true;
    loadActiveZoneMeta(map).then(
      (m) => {
        if (live) meta = m;
      },
      () => {
        if (live) meta = null;
      },
    );
    return () => {
      live = false;
    };
  });

  const zoneOf = (p) => (meta && p && Number.isFinite(p.x) ? zoneAt(meta, p.x, p.y, p.z ?? null) || '' : '');
  const coords = (p) => (p ? `${Math.round(p.x)}, ${Math.round(p.y)}` : DASH);
  const clock = (tick, rate) => {
    const sec = rate > 0 ? tick / rate : 0;
    const m = Math.floor(sec / 60);
    return `${m}:${String(Math.floor(sec % 60)).padStart(2, '0')}`;
  };
  // The match cell: the map name (the Library and Profile Map cell) and the score the Match header shows (ct–t).
  const matchLabel = (r) => `${r.map} ${r.scoreCt}–${r.scoreT}`;
  const nameOf = (p) => (p ? p.name || p.steamId : DASH);
  // The grenade list reads as the match throw log: one shared row per grenade, with the match in
  // front. The row's throw and detonation come from the list read (heatevents.go): a throw row
  // is its own origin plus its detonation (detPos), a detonation row is its own blast plus its
  // throw (throwPos, throwDetailJson).
  const thrownOf = (r) => r.kind.endsWith('_thrown');
  const logRowOf = (r) => {
    const thrown = thrownOf(r);
    const throwPoint = thrown ? r.pos : r.throwPos;
    const detPoint = thrown ? r.detPos : r.pos;
    return {
      seq: r.eventId,
      tick: r.tick,
      throwTick: thrown ? r.tick : r.throwTick || 0,
      round: r.round,
      thrower: r.attacker ? r.attacker.steamId : '',
      throwerName: r.attacker ? r.attacker.name || r.attacker.steamId : '',
      kind: utilOf(r.kind),
      damage: r.damage || 0,
      flashMsTotal: r.flashMs || 0,
      affected: r.affected || '[]',
      throw: parseThrow(thrown ? r.detailJson : r.throwDetailJson),
      throwZone: zoneOf(throwPoint),
      detZone: zoneOf(detPoint),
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
          <th scope="col">{S.heatmaps.listColMatch}</th>
          <th scope="col"><span class="sr-only">{S.utility.colPlay}</span></th>
          <th scope="col">{S.utility.colKind}</th>
          <th scope="col">{S.utility.colThrower}</th>
          <th scope="col">{S.utility.colTime}</th>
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
            matchLead={{ label: matchLabel(r), round: r.round }}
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
          <th scope="col">{S.heatmaps.listColMatch}</th>
          <th scope="col">{S.heatmaps.listColRound}</th>
          <th scope="col">{S.heatmaps.listColTime}</th>
          <th scope="col">{S.heatmaps.listColWho}</th>
          <th scope="col">{S.heatmaps.listColWhat}</th>
          <th scope="col">{S.heatmaps.listColWhere}</th>
          <th scope="col"></th>
        </tr>
      {/snippet}
      {#snippet tbody()}
        {#each result.rows as r (r.eventId + ':' + r.kind)}
          <tr>
            <td>{matchLabel(r)}</td>
            <td>{r.round}</td>
            <td>{clock(r.tick, r.tickRate)}</td>
            <td>
              {#if r.attacker}<SideChip side={r.attacker.side} /> {nameOf(r.attacker)}{:else}{DASH}{/if}
              <span class="muted">→</span>
              {#if r.victim}<SideChip side={r.victim.side} /> {nameOf(r.victim)}{:else}{DASH}{/if}
            </td>
            <td>
              <span class="heat-event-kind">{kindLabel(r.kind)}</span>
              {#if r.weapon}<Chip>{r.weapon}</Chip>{/if}
              {#if r.kind === 'damage'}<Chip>{S.fill(S.heatmaps.listDamage, { dmg: r.damage })}</Chip>{/if}
              {#each flagsOf(r) as f (f)}<Chip>{f}</Chip>{/each}
            </td>
            <td>
              {#if zoneOf(r.pos)}{zoneOf(r.pos)}{' '}{/if}<span class="muted">{coords(r.pos)}</span>
            </td>
            <td>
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
          </tr>
        {/each}
      {/snippet}
    </DataTable>
  {:else}
    <p class="muted">{S.heatmaps.listEmpty}</p>
  {/if}
</PreviewOverlay>
