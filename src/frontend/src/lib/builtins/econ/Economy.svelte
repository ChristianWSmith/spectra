<script>
  import { economySource } from 'spectra/helpers';
  // Economy view: the economy rows and the team names, loaded once for the panels below. Each panel
  // mounts with this frame's context (the match) and the Match view's back path.
  // `sub` (the Match Economy tab's sub-tab): the one sub-tab to show, 'overview' (the curve and the
  // overview cards together) or 'rounds'. Null shows both.
  let { spectra, context, back = '', sub = null } = $props();
  // The composer loads the match's economy once for the panels below. An empty set
  // shows until it lands: the panels mount with it and reserve their space while it loads.
  const src = economySource(() => ({ spectra, context, given: {} }));
  const view = $derived({
    rows: src.rows,
    rounds: src.rounds,
    names: src.names,
    sideSwitches: src.sideSwitches,
  });
</script>

<div class="view econ-view tab-root">
  {#if sub === null || sub === 'overview'}
    <spectra.Child
      name="match-economy-curve"
      props={{
        rows: view.rows,
        names: view.names,
        sideSwitches: view.sideSwitches,
        back,
      }}
    />
    <spectra.Child
      name="match-economy-cards"
      props={{ rows: view.rows, rounds: view.rounds, names: view.names, sideSwitches: view.sideSwitches, back }}
    />
  {/if}
  {#if sub === null || sub === 'rounds'}
    <spectra.Child
      name="match-economy-rounds"
      props={{ rows: view.rows, rounds: view.rounds, names: view.names, sideSwitches: view.sideSwitches, back }}
    />
  {/if}
</div>
