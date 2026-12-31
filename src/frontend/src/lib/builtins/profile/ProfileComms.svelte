<script>
  import { S, fmtInt, splitTable, MetricStatCard, CardPile, ProfileBasis } from 'spectra/helpers';
  // Communication (builtin profile panel, the Profile's Communication tab): the player's voice talk across
  // their matches with readable voice, all time. Every number is a stored career communication metric (the
  // career_comm_* builtins, schema.sql); the view orders, labels and formats them and computes nothing.
  // The basis line counts the matches with readable voice out of the matches played. Matches whose voice is
  // absent or unknown are left out of every figure, as the metrics leave them out.
  //
  // The Profile's scope (window, map, side) does not reach these cards, as it does not reach the other
  // all-time cards of the profile (Career, Sides, Trades): the scope controls only the Trend. The CT and T
  // cards are the two sides' own talk and are always both shown, as the Sides panel shows both sides.
  // Neutral measures: no card is marked best or worst.

  let { spectra, context } = $props();
  const steamId = $derived(context.steamId);

  // The cards, in display order (the talk cards first, then freeze-time and after-death talk, then the call-outs).
  const ROWS = [
    'career_comm_talk_per_round',
    'career_comm_talk_per_round_ct',
    'career_comm_talk_per_round_t',
    'career_comm_freeze_talk_per_round',
    'career_comm_after_death_talk_per_round',
    'career_comm_share_of_team_talk',
    'career_comm_callouts_per_round',
    'career_comm_callout_seconds',
    'career_comm_talk_over_teammates',
  ];
  const BASIS = ['career_comm_readable_matches', 'career_matches'];

  const table = splitTable(() => ({ spectra, steamId, seeds: [...ROWS, ...BASIS] }));
  const defs = $derived(table.defs);
  const { cellFor, rawValue } = table;

  // The cell is already on the display scale (cellFor reads through dimValue, which scales a percent to
  // 0..100), so a percent card's ring draws it as it is.
  const presOf = (name) => cellFor(name, '');

  // "N of M matches with readable voice", once both counts have landed. With no readable match the line
  // says so in the same shape; the one-match wording is the singular.
  const basis = $derived.by(() => {
    const n = rawValue('career_comm_readable_matches', '');
    const m = rawValue('career_matches', '');
    if (n == null || m == null) return '';
    if (n === 0) return S.fill(S.profiles.commBasisNone, { m: fmtInt(m) });
    return S.fill(m === 1 ? S.profiles.commBasisOne : S.profiles.commBasis, { n: fmtInt(n), m: fmtInt(m) });
  });
</script>

<div class="prof-comms">
  <ProfileBasis text={basis} />
  <CardPile cls="prof-comms-cards">
    {#each ROWS as name (name)}
      <MetricStatCard name={name} {defs} pres={presOf(name)} />
    {/each}
  </CardPile>
</div>
