<script>
  // The basis line of a Player Profile panel (R-SCOPE, PF-01). Every panel reads
  // stored all-time values, so the line says "All time" by default. A panel whose
  // rows are a fixed recent window passes its own `text`. The Profile's scope
  // follows only the Trend (CR-112), so this line never reads the scope.
  import { S } from '../helperdefs.js';

  let { text = '' } = $props();
</script>

<p class="muted prof-basis">{text || S.profiles.basisAllTime}</p>

<style>
  .prof-basis {
    margin: 0 0 6px;
    font-size: 12px;
  }
</style>
