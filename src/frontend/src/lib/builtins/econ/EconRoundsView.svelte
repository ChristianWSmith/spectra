<script>
  import { economySource } from 'spectra/helpers';
  // The Economy tab's Rounds subtab: the per-round economy table. A content group: it loads the match's economy
  // for its panel (economySource, standalone) and holds no subtab state. `expandRound` (the ?round=N route
  // state) is the round the URL asks open here. The Overview subtab is EconOverview.
  let { spectra, context, back = '', expandRound = null } = $props();
  const src = economySource(() => ({ spectra, context, given: {} }));
</script>

<div class="view econ-view tab-root">
  <spectra.Child
    name="match-economy-rounds"
    props={{ rows: src.rows, rounds: src.rounds, names: src.names, sideSwitches: src.sideSwitches, maxRounds: src.maxRounds, back, expandRound }}
  />
</div>
