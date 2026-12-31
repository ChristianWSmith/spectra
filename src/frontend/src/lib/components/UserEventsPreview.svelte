<script>
  // UserEventsPreview: the rows behind a region of a sideloaded kind (a component's own heatmap or
  // zones statement), in the full-screen table HeatEventsPreview also uses. The rows are the
  // statement's own: match, round, subject, position and the end a polar drill read. A row with a
  // tick opens the replay at it (replayAround, the same navigation the built-in lists offer); a row
  // without one is listed with the dash, never a guessed link.
  import * as S from '../strings/index.js';
  import { DASH, fmt1 } from '../fmt.js';
  import PreviewOverlay from './PreviewOverlay.svelte';
  import DataTable from './DataTable.svelte';
  import { replayAround } from '../helperdefs.js';
  import HeatEventsPreview from './HeatEventsPreview.svelte';

  let {
    open = false,
    spectra,
    kind = '',
    loading = false,
    error = '',
    result = null,
    offset = 0,
    pageSize = 0,
    onPage = null,
    onClose = () => {},
  } = $props();

  const title = $derived(
    open ? S.fill(S.heatmaps.userListTitle, { kind, count: result ? result.total : 0 }) : '',
  );
  const page = $derived(pageSize > 0 ? Math.floor(offset / pageSize) + 1 : 1);
  const pages = $derived(pageSize > 0 && result ? Math.max(1, Math.ceil(result.total / pageSize)) : 1);
  const hasNext = $derived(!!(result && pageSize > 0 && offset + result.rows.length < result.total));
  const sourceWord = (s) =>
    s === 'positive'
      ? S.heatmaps.userListSourcePositive
      : s === 'negative'
        ? S.heatmaps.userListSourceNegative
        : s === 'both'
          ? S.heatmaps.userListSourceBoth
          : DASH;
  const canReplay = (r) => r.tick != null && r.tickRate > 0;
  const at = (r) => (r.x != null && r.y != null ? `${fmt1(r.x)}, ${fmt1(r.y)}` : DASH);
  // Every row names its event (a match and seq the events table holds): the rows are the built-in
  // list's rich rows, and the built-in list renders them. Otherwise the statement's own columns show.
  const allRich = $derived(!!(result && result.rows.length && result.rows.every((r) => r.event)));
  const richResult = $derived(allRich ? { rows: result.rows.map((r) => r.event), total: result.total, truncated: result.truncated } : null);
  const playerName = (r) => (r.event?.attacker?.name ? r.event.attacker.name : r.subject || DASH);
</script>

{#if allRich}
  <HeatEventsPreview {open} {spectra} kind={kind} {loading} {error} result={richResult} {offset} {pageSize} {onPage} {onClose} />
{:else}
<PreviewOverlay {open} {title} {onClose}>
  {#if loading}
    <p class="muted">{S.heatmaps.listLoading}</p>
  {:else if error}
    <p class="error">{error}</p>
  {:else if result && result.rows.length}
    <DataTable wrapClass="sql-results heat-events-results">
      {#snippet thead()}
        <tr>
          <th scope="col"><span class="sr-only">{S.heatmaps.listReplay}</span></th>
          <th scope="col">{S.heatmaps.listColMatch}</th>
          <th scope="col">{S.profiles.thMap}</th>
          <th scope="col">{S.heatmaps.listColRound}</th>
          <th scope="col">{S.heatmaps.userListColTick}</th>
          <th scope="col">{S.heatmaps.userListColPlayer}</th>
          <th scope="col">{S.heatmaps.userListColPosition}</th>
          <th scope="col">{S.heatmaps.userListColSource}</th>
        </tr>
      {/snippet}
      {#snippet tbody()}
        {#each result.rows as r, i (`${r.matchId}:${r.round}:${r.tick ?? ''}:${r.seq ?? ''}:${offset + i}`)}
          <tr>
            <td>
              {#if canReplay(r)}
                <button
                  type="button"
                  class="btn icon"
                  title={S.heatmaps.listReplay}
                  aria-label={S.heatmaps.listReplay}
                  onclick={() => replayAround(spectra, r.matchId, r.tick, r.tickRate)}
                >
                  <span class="codicon codicon-play" aria-hidden="true"></span>
                </button>
              {:else}
                <span class="muted" title={S.heatmaps.userListNoTick}>{DASH}</span>
              {/if}
            </td>
            <td>{r.matchId}</td>
            <td>{r.map || DASH}</td>
            <td>{r.round}</td>
            <td>{r.tick ?? DASH}</td>
            <td>{playerName(r)}</td>
            <td>{at(r)}</td>
            <td>{sourceWord(r.source)}</td>
          </tr>
        {/each}
      {/snippet}
    </DataTable>
    {#if pages > 1 || hasNext}
      <div class="heat-events-pager">
        <button type="button" class="btn" disabled={offset <= 0} onclick={() => onPage?.(-1)}>{S.heatmaps.listPagePrev}</button>
        <span class="muted">{S.fill(S.heatmaps.listPageOf, { n: page, m: pages })}</span>
        <button type="button" class="btn" disabled={!hasNext} onclick={() => onPage?.(1)}>{S.heatmaps.listPageNext}</button>
      </div>
    {/if}
  {:else if result}
    <p class="muted">{S.heatmaps.userListNoRows}</p>
  {/if}
</PreviewOverlay>
{/if}
