<script>
  // The basis line of a Player Profile panel (R-SCOPE, PF-01). A panel that reads
  // stored all-time values shows "All time" (or its own `text`, for a panel whose
  // rows are a fixed recent window). A panel whose comparison uses the Profile's
  // scope shows the scope's window and its baseline, read from the active scope.
  import { S, activeProfileScope, baselineBasis } from '../helperdefs.js';

  let { scoped = false, text = '' } = $props();

  const line = $derived.by(() => {
    if (!scoped) return text || S.profiles.basisAllTime;
    const sc = activeProfileScope.value;
    const windowText = sc.window === 'all' ? S.profiles.scopeWindowAll : S.fill(S.profiles.scopeWindowLast, { n: sc.window });
    return `${windowText} · ${baselineBasis(sc.baseline, sc.window, S.profiles)}`;
  });
</script>

<p class="muted prof-basis">{line}</p>

<style>
  .prof-basis {
    margin: 0 0 6px;
    font-size: 12px;
  }
</style>
