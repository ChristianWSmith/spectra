<script>
  import DataTable from '../components/DataTable.svelte';
  import { nextSort } from '../sortstate.js';
  import * as S from '../strings/index.js';
  // Profiles: the sidebar's player directory — every player in the
  // library, searchable by name, one click away from the
  // canonical player profile. Rows come from the one player-list service
  // (listPlayers('') — the same source PlayerProfile's picker uses); the search is a client-side filter over that
  // fetched list AND offers the same suggestion rows (SuggestInput) the
  // profile finder does — picking one opens the profile straight away.
  // A row only navigates when its id is a well-formed
  // 17-digit Steam id (isSteam — bots/rows without one are inert).
  // The TABLE is sortable on every column and defaults to matches DESC
  // (owner ruling: a player seen in many matches is the common case in a
  // single-player import list, so they sit on top). The Matches count is the
  // list read's own `matches` field (no metric read on this screen); the
  // player's profile picture sits inside the Player cell, not in a column.
  import { plural, fmtInt } from '../fmt.js';
  import { listPlayers, onLibraryChanged, errText } from '../services.js';
  import { isSteam, openProfile } from '../nav.js';
  import { listedPlayers } from '../players.js';
  import SuggestInput from '../components/SuggestInput.svelte';
  import { openRow } from '../keys.js';
  import SortTh from '../components/SortTh.svelte';
  import PlayerAvatar from '../components/PlayerAvatar.svelte';
  import { seed, remember } from '../viewstate.svelte.js';
  import { createLoadState } from '../loadstate.svelte.js';
  import LoadBox from '../components/LoadBox.svelte';
  import HelpButton from '../components/HelpButton.svelte';

  let { nav = () => {}, openDocs = () => {} } = $props();

  let players = $state([]);
  // The list’s load: the first load shows the spinner; a refresh keeps the list on screen.
  const load = createLoadState();
  let error = $state('');
  // The search box is view-local state: it restores across navigation
  // through the process-scoped registry (viewstate.svelte.js — flat key;
  // the table sort below stays view-local too but is NOT registered —
  // only the search is in scope for restore).
  const profSeed = seed('profiles', { query: '' });
  let query = $state(profSeed.query);
  $effect(() => remember('profiles', { query }));

  // The one list read (mount AND error's Retry): loading goes back up
  // for the flight so the panel shows "Loading players…" — never a
  // false "No players yet" — and the error clears only on success.
  let playersGen = 0;
  // playersReady: the current list read has settled. Until then the list draws its frame and skeleton rows.
  let playersReady = $state(false);
  function loadPlayers() {
    const my = ++playersGen;
    error = '';
    load.track(listPlayers(''))
      .then((rows) => {
        if (my !== playersGen) return;
        players = listedPlayers(rows) || [];
        error = '';
      })
      .catch((e) => {
        if (my !== playersGen) return;
        error = errText(e);
      })
      .finally(() => {
        if (my === playersGen) playersReady = true;
      });
  }

  // Re-read on library-changed too (the read cache is stale after it, but
  // only a fresh call refetches): an import that lands while this view is
  // open must show its players without a restart.
  $effect(() => {
    loadPlayers();
    const off = onLibraryChanged(() => loadPlayers());
    return () => {
      off?.();
      playersGen++;
    };
  });

  // The search dropdown (SuggestInput) reads its own ADR per suggestion; a
  // failure of that read lands here, in the alert below.
  let adrError = $state('');

  // Client-side name filter (case-insensitive; an empty query keeps the
  // fetched list as-is). The order here is only the FILTER's — the table
  // renders `sorted` below (matches DESC by default), while the search
  // box's SuggestInput keeps `players` in the service order.
  const filtered = $derived.by(() => {
    const q = query.trim().toLowerCase();
    if (!q) return players;
    return players.filter((p) => (p.name || '').toLowerCase().includes(q));
  });

  // Sortable columns (SortTh): the first click on a header applies that
  // column's NATURAL direction from this map — newest/largest first for
  // dates and counts, A→Z for the player name — never a blanket
  // `desc: true` (which would make the first click on Player read Z→A).
  // The table's own default state below is matches DESC (the ruling).
  const SORT_DEFAULT_DESC = {
    name: false,
    matches: true,
    lastSeen: true,
  };
  let sortKey = $state('matches');
  let desc = $state(true);

  // Search first, THEN sort: `filtered` narrows the fetched list and the
  // sort orders what survives it. Sort semantics per column — Player →
  // p.name (localeCompare; an empty name '' sorts first ascending and
  // renders '—'), Matches → p.matches numeric, the import-date column (field
  // `lastSeen`, header "Last import") → p.lastSeen string compare
  // (zero-padded YYYY-MM-DD, so lexicographic = chronological; '' renders '—').
  //
  // Ties are the SERVICE's order: Array#sort is stable (ES2019) over a
  // copy of the service-ordered array, so equal values fall back to
  // last-seen DESC then steam_id ASC — today's `ORDER BY 4 DESC,
  // c.steam_id ASC` in store.ListPlayers (internal/store/analytics.go).
  // The sort is view-local on purpose: `players` itself is NEVER
  // reordered — the SuggestInput above and every other listPlayers
  // consumer keep the service order.
  const sorted = $derived.by(() => {
    const key = sortKey;
    const direction = desc;
    const rows = [...filtered];
    rows.sort((a, b) => {
      const av = a[key];
      const bv = b[key];
      let c;
      if (typeof av === 'string' || typeof bv === 'string') {
        c = String(av ?? '').localeCompare(String(bv ?? ''));
      } else if (av == null || bv == null) {
        if (av == null && bv == null) return 0; // both gaps: keep the service order
        return av == null ? 1 : -1; // gaps last, whichever way the sort points
      } else {
        c = av - bv;
      }
      return direction ? -c : c;
    });
    return rows;
  });

  // First click on an inactive header → the column's natural direction;
  // a second click on the ACTIVE header flips it.
  function toggleSort(key) {
    const next = nextSort({ key: sortKey, desc }, key, SORT_DEFAULT_DESC);
    sortKey = next.key;
    desc = next.desc;
  }

  // Part-2 honesty: this column's value is the IMPORT date of the
  // player's most recent match (CS2 demos record no played time — see
  // CS2.md's played-at entry), never a "saw them playing" timestamp.
  // It doubles as SortTh's `title`, so it keeps the "Sort by" prefix the
  // component would otherwise default to.
  const LAST_IMPORT_TITLE =
    'Sort by Last import — the import date of this player’s most recent match (CS2 demos carry no played time)';

  function fmtLastSeen(p) {
    return p.lastSeen || '—';
  }
</script>

<div class="view">
  <header class="view-header">
    <h1>{S.profiles.title}</h1>
    <span class="muted">{S.profiles.subtitle}</span>
    <div class="spacer"></div>
    <!-- The view's help affordance (HelpButton.svelte): the header's `?`,
         opening the guide's profiles section. -->
    <HelpButton section="profiles" {openDocs} />
  </header>

  <div class="toolbar pf-toolbar">
    <SuggestInput
      onerror={(e) => (adrError = errText(e))}
      id="pf-search"
      wrapClass="pf-search"
      ariaLabel={S.common.searchPlayersAria}
      items={players}
      kind="player"
      align="start"
      bind:value={query}
      onselect={(p) => {
        if (isSteam(p.steamId)) openProfile(nav, p.steamId);
      }}
    />
    <span class="muted pf-count" role="status">
      {filtered.length} of {players.length}{S.profiles.playerSuffix}{plural(players.length)}
    </span>
  </div>

  {#if error}
    <p class="error" role="alert">
      {error}
      <button class="btn small" onclick={loadPlayers}>{S.profiles.retry}</button>
    </p>
  {/if}

  {#if adrError}
    <!-- The metric read failing is UNKNOWN, not "no data": the alert
         carries it (the cells keep rendering their honest state). -->
    <p class="error" role="alert">
      {S.profiles.adrErrorLead}{adrError}
      <button class="btn small" aria-label={S.profiles.dismissAdrError} onclick={() => (adrError = '')}>
        <span class="codicon codicon-close"></span>
      </button>
    </p>
  {/if}

  <LoadBox tag="section" class="panel" busy={load.busy && playersReady} key={load.key} name="view:profiles">
    {#if !playersReady}
      <!-- The list is in flight: the frame is drawn and skeleton rows hold the table's shape until it lands. -->
      <div class="pf-skel-list" aria-hidden="true">
        {#each [0, 1, 2, 3, 4] as r (r)}
          <div class="pf-skel-row"><span class="lib-skel-bar"></span></div>
        {/each}
      </div>
    {:else if players.length === 0}
      {#if !error}
        <!-- Gated on error: a failed list read is UNKNOWN, never "no
             players yet" — the alert above carries the failure. -->
        <div class="empty">
          <p class="empty-title" role="status">{S.profiles.noPlayers}</p>
          <p class="muted">{S.profiles.noPlayersHint}</p>
        </div>
      {/if}
    {:else if filtered.length === 0}
      <div class="empty">
        <p class="empty-title" role="status">{S.profiles.noMatchPrefix}{query.trim()}”</p>
        <p class="muted">{S.profiles.tryDifferentName}</p>
      </div>
    {:else}
      <DataTable>
        {#snippet thead()}
          <tr>
            <SortTh label={S.profiles.thPlayer} active={sortKey === 'name'} {desc} onclick={() => toggleSort('name')} />
            <SortTh
              label={S.profiles.thMatchesPlayed}
              cls="num"
              active={sortKey === 'matches'}
              {desc}
              onclick={() => toggleSort('matches')}
            />
            <SortTh
              label={S.profiles.thLastImport}
              title={LAST_IMPORT_TITLE}
              active={sortKey === 'lastSeen'}
              {desc}
              onclick={() => toggleSort('lastSeen')}
            />
          </tr>
        {/snippet}
        {#snippet tbody()}
          {#each sorted as p (p.steamId)}
            <tr
              class={{ clickable: isSteam(p.steamId) }}
              title={isSteam(p.steamId) ? `Open ${p.name || p.steamId}’s profile` : p.steamId}
              {...(isSteam(p.steamId) ? openRow(() => openProfile(nav, p.steamId)) : {})}
              tabindex={isSteam(p.steamId) ? 0 : undefined}
            >
              <td>
                <span class="pf-who">
                  <PlayerAvatar steam={p.steamId} />
                  <span>
                    <span class="pf-name">{p.name || '—'}</span>
                    <span class="muted mono pf-steam">{p.steamId}</span>
                  </span>
                </span>
              </td>
              <td class="num">{fmtInt(p.matches)}</td>
              <td>{fmtLastSeen(p)}</td>
            </tr>
          {/each}
        {/snippet}
      </DataTable>
    {/if}
  </LoadBox>
</div>
