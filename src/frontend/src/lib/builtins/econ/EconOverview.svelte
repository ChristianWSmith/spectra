<script>
  import { economySource } from 'spectra/helpers';
  // The Economy tab's Overview subtab: the economy curve and the overview cards together. A content group:
  // it loads the match's economy for its two panels (economySource, standalone: no rows given) and holds no
  // subtab state. The Rounds subtab is EconRoundsView.
  let { spectra, context, back = '' } = $props();
  const src = economySource(() => ({ spectra, context, given: {} }));
</script>

<div class="view econ-view tab-root">
  <spectra.Child
    name="match-economy-curve"
    props={{ rows: src.rows, names: src.names, sideSwitches: src.sideSwitches, back }}
  />
  <spectra.Child
    name="match-economy-cards"
    props={{ rows: src.rows, rounds: src.rounds, names: src.names, sideSwitches: src.sideSwitches, back }}
  />
</div>
