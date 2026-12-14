<script>
  // Test harness for RoundStrip: fixture data comes from globals the
  // driver sets per scenario (the driver re-mounts per scenario so the
  // component re-reads them). RoundStrip reads no preference — the
  // knife/warmup visibility setting is retired.
  import RoundStrip from './roundstrip-bundle.js';

  const rounds = globalThis.__rounds || [];
  const current = globalThis.__current || 0;
  // The stored teams rows (analysis stream teamRows shape), set by the driver per scenario.
  const teams = globalThis.__teams || [];
</script>

<RoundStrip
  {rounds}
  {current}
  matchId={1}
  teamAbove="Alpha"
  teamBelow="Beta"
  {teams}
  back=""
  nav={() => {}}
/>
