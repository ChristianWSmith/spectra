<script>
  // The map's utility log (map-utility): the throw logs of the map's ready matches, one block per
  // match, newest first. A page of matches loads at a time (keyset paging, maputility.js); "Load more"
  // appends the next page. Each block is the match throw log (match-utility-log) with that match's
  // context, rounds, teams and roster, so its rows, replay links and zones are the match log's own.
  // The kind and thrower filters are shared by every block.
  import {
    S, fill, PendingDot, EmptyNote, whileCurrent, roundsOf, rosterOf, namesOf, zoneAt, subscribeActiveZones,
    throwsByKey, fmtDate, fmtPatch, openMatch, validMapId, matchPageSql, pageOf, matchOf, SQL_UTIL_BATCH,
    SQL_THROWS_BATCH, SQL_ROUNDS_BATCH, SQL_TEAMS_BATCH, SQL_ROSTER_BATCH, withIds, splitByMatch,
    playersOfPage, openKeyOf, openRoundsOf, MAP_PAGE_SIZE, logRowOf, tickRateOf,
  } from 'spectra/helpers';

  let { spectra, context } = $props();

  // The map is the frame's context (a map surface); no map, no log.
  const mapId = $derived(validMapId(context?.mapName));
  let blocks = $state([]); // loaded matches, newest first: the head, the reads and the throws of each
  let hasMore = $state(false);
  let loading = $state(false);
  let meta = $state(null); // the map's ACTIVE zone set as zone meta (subscribeActiveZones): it names the zones
  let filt = $state({ kindOff: [], throwerF: '' });
  let openKeys = $state([]); // expanded rounds, as "matchId:round"
  // The current load's liveness (whileCurrent): a page that lands after the map changed is dropped.
  let isLive = () => false;

  // One page's reads: the match heads first, then the rows of those matches in one batch per read.
  async function readPage(map, after, live) {
    const head = await spectra.queryAsReady(matchPageSql(map, after));
    if (!live()) return null;
    const { items, more } = pageOf(head.rows, MAP_PAGE_SIZE);
    const heads = items.map(matchOf);
    if (heads.length === 0) return { blocks: [], more: false };
    const ids = heads.map((h) => h.id);
    const [util, throws, rounds, teams, roster] = await Promise.all([
      spectra.queryAsReady(withIds(SQL_UTIL_BATCH, ids)),
      spectra.queryAsReady(withIds(SQL_THROWS_BATCH, ids)),
      spectra.queryAsReady(withIds(SQL_ROUNDS_BATCH, ids)),
      spectra.queryAsReady(withIds(SQL_TEAMS_BATCH, ids)),
      spectra.queryAsReady(withIds(SQL_ROSTER_BATCH, ids)),
    ]);
    if (!live()) return null;
    const utilBy = splitByMatch(util.rows);
    const throwBy = splitByMatch(throws.rows);
    const roundBy = splitByMatch(rounds.rows);
    const teamBy = splitByMatch(teams.rows);
    const rosterBy = splitByMatch(roster.rows);
    return {
      more,
      blocks: heads.map((h) => ({
        ...h,
        raw: utilBy.get(h.id) || [],
        throwMap: throwsByKey(throwBy.get(h.id) || []),
        rounds: roundsOf(roundBy.get(h.id) || []),
        teamRows: teamBy.get(h.id) || [],
        players: rosterOf(rosterBy.get(h.id) || []),
      })),
    };
  }

  // The map's first page when the map changes. Everything resets with the map.
  $effect(() =>
    whileCurrent((isCurrent) => {
      isLive = isCurrent;
      const map = mapId;
      blocks = [];
      hasMore = false;
      openKeys = [];
      loading = false;
      if (!map) return;
      loading = true;
      readPage(map, null, isCurrent)
        .then((res) => {
          if (!res || !isCurrent()) return;
          blocks = res.blocks;
          hasMore = res.more;
        })
        .catch((e) => {
          if (!isCurrent()) return;
          spectra.report(e);
        })
        .finally(() => {
          if (isCurrent()) loading = false;
        });
    }),
  );

  // The map's active zone set names the zones; it follows the zone-set editor's changes.
  $effect(() => {
    const map = mapId;
    meta = null;
    if (!map) return undefined;
    return subscribeActiveZones(map, (m) => {
      meta = m;
    });
  });

  // Load more: the next page, after the last loaded match. One page is in flight at a time.
  function loadMore() {
    const map = mapId;
    const last = blocks.at(-1);
    if (!map || !last || loading || !hasMore) return;
    loading = true;
    readPage(map, last.id, isLive)
      .then((res) => {
        if (!res || !isLive()) return;
        blocks = [...blocks, ...res.blocks];
        hasMore = res.more;
      })
      .catch((e) => {
        if (!isLive()) return;
        spectra.report(e);
      })
      .finally(() => {
        if (isLive()) loading = false;
      });
  }

  const players = $derived(playersOfPage(blocks));
  // Each block's display shape: its names, its tick rate and its rows with the throw and the zones.
  const view = $derived(
    blocks.map((b) => ({
      id: b.id,
      names: namesOf(b.teamRows, b.players),
      tickRate: tickRateOf(b.tickRate),
      sideSwitches: b.sideSwitches,
      scores: { ct: b.scoreCt, t: b.scoreT },
      patch: b.patchVersion,
      when: b.when,
      rounds: b.rounds,
      rows: b.raw.map((r) => logRowOf(r, b.throwMap, meta, zoneAt)),
    })),
  );

  function setFilt(next) {
    filt = next;
  }
  function toggleRound(matchId, round) {
    const k = openKeyOf(matchId, round);
    openKeys = openKeys.includes(k) ? openKeys.filter((x) => x !== k) : [...openKeys, k];
  }
</script>

<div class="map-util">
  {#if loading && blocks.length === 0}
    <PendingDot box />
  {:else if blocks.length === 0}
    <EmptyNote>{S.maps.utilEmpty}</EmptyNote>
  {:else}
    {#each view as b (b.id)}
      <section class="map-util-match">
        <header class="map-util-head">
          <button class="btn small ghost" title={S.maps.openMatchTitle} onclick={() => openMatch(spectra, b.id)}>
            {fill(S.maps.matchHead, { ct: b.names.ct, scoreCt: b.scores.ct, scoreT: b.scores.t, t: b.names.t })}
          </button>
          <span class="muted">
            {fmtDate(b.when)}{b.patch > 0 ? ' · ' + fmtPatch(b.patch) : ''}
          </span>
        </header>
        <spectra.Child
          name="match-utility-log"
          props={{
            matchId: b.id,
            rows: b.rows,
            rounds: b.rounds,
            players,
            names: b.names,
            sideSwitches: b.sideSwitches,
            tickRate: b.tickRate,
            back: 'map/' + mapId,
            filt,
            setFilt,
            open: openRoundsOf(openKeys, b.id),
            ontoggle: (round) => toggleRound(b.id, round),
            focus: null,
            pending: false,
          }}
        />
      </section>
    {/each}
    {#if hasMore}
      <div class="map-util-more">
        <button type="button" class="btn small" disabled={loading} onclick={loadMore}>
          {fill(S.maps.loadMoreMatches, { n: MAP_PAGE_SIZE })}
        </button>
      </div>
    {/if}
  {/if}
</div>

<style>
  .map-util-match + .map-util-match {
    margin-top: 16px;
  }
  .map-util-head {
    display: flex;
    align-items: baseline;
    gap: 12px;
    margin-bottom: 6px;
  }
  .map-util-more {
    display: flex;
    justify-content: center;
    margin-top: 8px;
  }
</style>
