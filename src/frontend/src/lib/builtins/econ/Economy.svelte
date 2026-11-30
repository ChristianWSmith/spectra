<script>
  import { plural, economySource, S } from 'spectra/helpers';
  // Economy view: the rounds, the economy rows and the team names, loaded once
  // for the panels below. Each panel mounts with this frame's context
  // (the match) and the Match view's back path.
  // `sub` (owner ruling R-SUB, the Match Economy tab's sub-tab): the one panel to show, 'curve',
  // 'cards', 'rounds' or 'buy' (the buy-class matrix, R-MX). Null shows all four.
  let { spectra, context, back = '', sub = null } = $props();
  // The composer loads the match's economy once for the panels below. An empty set
  // shows until it lands: the panels mount with it and reserve their space while it loads.
  const src = economySource(() => ({ spectra, context, given: {} }));
  const view = $derived({
    rows: src.rows,
    rounds: src.rounds,
    names: src.names,
    sideSwitches: src.sideSwitches,
    matchWinner: src.matchWinner,
  });
</script>

<div class="view econ-view tab-root">
  <div class="econ-head">
    <span class="muted">{view.rows.length}{plural(view.rows.length, ' round', ' rounds')}</span>
    <span class="spacer"></span>
    <span class="muted econ-head-note">{S.economy.headNote}</span>
  </div>

  {#if sub === null || sub === 'curve'}
    <spectra.Child
      name="match-economy-curve"
      props={{
        rows: view.rows,
        names: view.names,
        sideSwitches: view.sideSwitches,
        matchWinner: view.matchWinner,
        back,
      }}
    />
  {/if}
  {#if sub === null || sub === 'cards'}
    <spectra.Child
      name="match-economy-cards"
      props={{ rows: view.rows, rounds: view.rounds, names: view.names, back }}
    />
  {/if}
  {#if sub === null || sub === 'rounds'}
    <spectra.Child
      name="match-economy-rounds"
      props={{ rows: view.rows, rounds: view.rounds, names: view.names, sideSwitches: view.sideSwitches, back }}
    />
  {/if}
  {#if sub === null || sub === 'buy'}
    <spectra.Child name="match-economy-buy" />
  {/if}
</div>
