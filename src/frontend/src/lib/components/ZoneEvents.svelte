<script>
  // ZoneEvents — the heat-events list popup a zone click opens on the Profile, Maps and
  // Match Zones panels. It is the list HeatmapCard's region drill opens (the same
  // getCareerHeatmapEvents / getMapHeatmapEvents / getMatchHeatmapEvents read, paged,
  // HeatEventsPreview as the popup), fed a zone's region (zoneDrill / zoneRegion) instead
  // of a drawn box.
  //
  //   scope    { kind:'career', steamId, window, map, side }, { kind:'map', map } or
  //            { kind:'match', matchId }
  //   request  { kind, box, filter } of the click; a NEW object opens the popup at
  //            its first page. null = nothing requested, nothing shown.
  //   spectra  the frame's service handle (the popup's own open-replay path)
  import { untrack } from 'svelte';
  import { errText, getCareerHeatmapEvents, getMapHeatmapEvents, getMatchHeatmapEvents } from '../services.js';
  import HeatEventsPreview from './HeatEventsPreview.svelte';

  let { spectra, scope, request = null } = $props();

  // The page size the heatmap list uses (HeatmapCard's LIST_PAGE_SIZE).
  const PAGE = 50;
  let open = $state(false);
  let loading = $state(false);
  let error = $state('');
  let result = $state(null);
  let offset = $state(0);
  let kindNow = $state('');
  let current = null;
  let seq = 0;

  function read(req, off) {
    const id = ++seq;
    current = req;
    open = true;
    kindNow = req.kind;
    offset = off;
    loading = true;
    error = '';
    result = null;
    const s = scope;
    const rows =
      s.kind === 'match'
        ? getMatchHeatmapEvents(s.matchId, req.kind, req.filter, req.box, PAGE, off)
        : s.kind === 'career'
          ? getCareerHeatmapEvents(s.steamId, s.window, s.map, s.side, req.kind, req.filter, req.box, PAGE, off)
          : getMapHeatmapEvents(s.map, req.filter.team || 'all', req.kind, req.filter, req.box, PAGE, off);
    rows
      .then((r) => {
        if (id === seq) result = r;
      })
      .catch((e) => {
        if (id === seq) error = errText(e);
      })
      .finally(() => {
        if (id === seq) loading = false;
      });
  }

  // A new request opens the popup at its first page. The read is untracked: the scope
  // is read live by read(), and a scope change alone must not re-run a request.
  $effect(() => {
    const req = request;
    if (req) untrack(() => read(req, 0));
  });

  function page(delta) {
    if (!current) return;
    const next = offset + delta * PAGE;
    if (next < 0) return;
    if (result && next >= result.total) return;
    read(current, next);
  }
</script>

{#if request}
  <HeatEventsPreview
    {open}
    {spectra}
    kind={kindNow}
    {loading}
    {error}
    {result}
    {offset}
    pageSize={PAGE}
    onPage={page}
    onClose={() => (open = false)}
  />
{/if}
