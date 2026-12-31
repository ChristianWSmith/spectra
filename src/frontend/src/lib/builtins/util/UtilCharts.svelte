<script>
  import { utilitySource } from 'spectra/helpers';
  // The Utility tab's Charts subtab: the three bar charts (damage, blind, smokes) together. A content group: it
  // reads the rounds, the names and the side switches through utilitySource and holds no subtab state. Its
  // charts read their stored match metrics, so the log's filters leave them alone.
  let { spectra, context } = $props();
  const src = utilitySource(() => ({ spectra, context }), { grenades: false });
</script>

<div class="view util-view tab-root">
  <div class="util-summary">
    <spectra.Child
      name="match-utility-damage"
      props={{ measure: 'damage', rounds: src.rounds, names: src.names, sideSwitches: src.sideSwitches }}
    />
    <spectra.Child
      name="match-utility-blind"
      props={{ measure: 'blind', rounds: src.rounds, names: src.names, sideSwitches: src.sideSwitches }}
    />
    <spectra.Child
      name="match-utility-smokes"
      props={{ measure: 'smokes', rounds: src.rounds, names: src.names, sideSwitches: src.sideSwitches }}
    />
  </div>
</div>
