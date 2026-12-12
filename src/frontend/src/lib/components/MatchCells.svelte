<script>
  // MatchCells: the three LEADING IDENTIFYING cells every table that shows a
  // match carries — the score line, the map link and the import date (the
  // owner's match-standard ruling; the table keeps its own stat columns after
  // them). It renders the <td>s only: the table owns its headers, its row and
  // its click handling. Never re-spell this shape at a call site —
  // scoreline (lib/teams.js) is THE score line and mapPath (lib/maps.js) the
  // map route; the map cell navigates to the map's page and stops the row's
  // own match-open click.
  //
  // `slot` renders the pending / no-data marker in all three cells instead of
  // values (a match row still in flight, or one that failed to load).
  import { scoreline } from '../teams.js';
  import { mapPath } from '../maps.js';
  import { DASH, fmtDate } from '../fmt.js';
  import * as S from '../strings/index.js';
  import Slot from './Slot.svelte';

  let {
    ctName = '',
    tName = '',
    scoreCt = null,
    scoreT = null,
    players = [],
    map = '',
    extractedAt = null,
    navigate = () => {},
    slot = null,
  } = $props();

  const line = $derived(scoreline({ ctName, tName, scoreCt, scoreT, players }));
  const path = $derived(mapPath(map));
</script>

{#if slot}
  <td><Slot read={slot} /></td>
  <td><Slot read={slot} /></td>
  <td><Slot read={slot} /></td>
{:else}
  <td class="mc-score">{line}</td>
  <td class="mc-map">
    {#if path}
      <button
        type="button"
        class="btn small ghost"
        title={S.fill(S.maps.openMapTitle, { map })}
        onclick={(e) => {
          e.stopPropagation();
          navigate(path);
        }}>{map}</button
      >
    {:else}
      {map || DASH}
    {/if}
  </td>
  <td class="mc-date" title={S.profiles.importedTitle}>{fmtDate(extractedAt)}</td>
{/if}
