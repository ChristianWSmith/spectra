<script>
  import { S, DASH, fmtMetric, MetricCell, loadProfile, loadThen, whileCurrent, splitTable, readCell } from 'spectra/helpers';
  // Records (builtin profile panel, DESIGN 5.17 P13): the five all-time record metrics
  // for the context's player, one card each. The holder is the player the profile
  // shows; the value is the stored record read. The view orders and formats only.
  // The observations part is a separate item and is not shown here.

  let { spectra, context } = $props();
  const steamId = $derived(context.steamId);

  const RECORDS = ['record_most_kills', 'record_highest_kd', 'record_most_clutch_wins', 'record_longest_win_streak', 'record_opening_success'];

  const table = splitTable(() => ({ spectra, steamId, seeds: RECORDS }));
  const sweep = table.sweep;
  const defs = $derived(table.defs);
  const reads = $derived(table.reads);

  // The holder's name: the profile's own name (the header reads the same profile).
  let holder = $state('');
  $effect(() =>
    whileCurrent((isCurrent) => {
      const sid = steamId;
      holder = '';
      if (!sid) return;
      loadThen(
        isCurrent,
        loadProfile(spectra, sid),
        ([, profile]) => {
          holder = profile?.name || '';
        },
        (e) => spectra.report(e),
      );
    }),
  );
</script>

<div>
  <h2>{S.profilePanels.recordsHeading}</h2>
  <ul class="prof-records">
    {#each RECORDS as name (name)}
      {@const def = defs.get(name)}
      <li class="prof-record" title={def?.doc || undefined}>
        <span class="prof-record-label" title={def?.doc || name}>{def?.title || name}</span>
        <span class="prof-record-value">
          <MetricCell
            pres={readCell(def, reads.get(name), sweep.progress)}
            format={(v) => fmtMetric(v, def?.format)}
            chip={sweep.chip(def)}
          />
        </span>
        <span class="prof-record-holder">{S.fill(S.profilePanels.heldBy, { name: holder || DASH })}</span>
      </li>
    {/each}
  </ul>
</div>
