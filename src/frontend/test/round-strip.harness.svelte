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
  // The match's regulation length (mp_maxrounds), set by the driver: the golden 24 unless a scenario says otherwise.
  const maxRounds = globalThis.__maxRounds ?? 24;
</script>

<RoundStrip
  {rounds}
  {current}
  teamAbove="Alpha"
  teamBelow="Beta"
  {teams}
  {maxRounds}
  back=""
/>
