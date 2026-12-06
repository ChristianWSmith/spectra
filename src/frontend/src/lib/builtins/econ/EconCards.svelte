<script>
  import { Slot } from 'spectra/helpers';
  import { economySource, whileCurrent, progressive, errText, S, fmtMetric, teamClass, dimUnitAsReady, cellValue, dimKey, barRow } from 'spectra/helpers';
  import { StatCard, CardPile } from 'spectra/helpers';
  import { verdictRanks, winnerTeamKey } from 'spectra/helpers';
  // The Economy overview cards (the Economy overview sub-tab, under the curve): one paired card per buy
  // class (Pistol, Eco, Hero, Force, Full buy), each with a win-rate bar per team, then the favourite and
  // underdog win rates of the decided rounds. The buy-class values read the stored team-keyed buy-class
  // metrics (team_buy_class_*, dim = class): the bar is the team's win rate in that class, with its
  // A class with no stored value shows a dash for each team. The favourite and underdog rates
  // are split per team (CR3-030): each team's wins as favourite (or underdog) over its rounds as favourite
  // (or underdog), from the economy rows with the curve's own upset logic (verdictRanks in econ.js).
  const BUY_CARDS = [
    { key: 'pistol', label: S.economy.classPistol, dim: 'pistol' },
    { key: 'eco', label: S.economy.classEco, dim: 'eco' },
    { key: 'hero', label: S.economy.classHero, dim: 'hero' },
    { key: 'force', label: S.economy.classForce, dim: 'force' },
    { key: 'full', label: S.economy.cardFullBuyLabel, dim: 'full' },
  ];
  const BUY_METRICS = ['team_buy_class_win_rate', 'team_buy_class_rounds', 'team_buy_class_avg_equip'];

  let { spectra, context, back = '', ...given } = $props();
  const src = economySource(() => ({ spectra, context, given }));
  const rows = $derived(src.rows);
  const names = $derived(src.names);

  // The buy-class reads, each a unit as its read settles (progressive): the cards draw at once, and a
  // card's bars show a pending marker until its metric has arrived.
  let reads = $state({});

  $effect(() =>
    whileCurrent((isCurrent) => {
      const matchId = context.matchId;
      reads = {};
      if (matchId == null || BUY_METRICS.length === 0) return;
      const set = progressive({ isCurrent, errText });
      set.each(BUY_METRICS, (n) => n, (n) => dimUnitAsReady(spectra, n), {
        apply: (u, slot) => {
          reads = { ...reads, [slot.name]: u };
        },
      });
    }),
  );

  // One team's stored value of a team metric in one dim (the buy class; '' for an undimmed row), or null
  // when it is not fresh or absent.
  function teamVal(name, team, dim = '') {
    const u = reads[name];
    const v = u ? cellValue(u, dimKey(team, dim)) : null;
    return v == null ? null : Number(v);
  }

  // A buy-class card's bars: one row per team, the team's stored win rate in the class scaled to the full
  // bar. A missing rate shows a dash and an empty bar.
  // Each team's bar reads as a state object for its Slot: pending until the metric arrives (or while it is
  // calculating), failed when it failed, no data for a team with no stored rate in the class.
  function buyBars(dim) {
    const u = reads.team_buy_class_win_rate;
    return ['ct', 't'].map((team) => {
      const v = teamVal('team_buy_class_win_rate', team, dim);
      const read =
        u === undefined || u.state === 'processing'
          ? { state: 'pending', value: null, error: '' }
          : u.state === 'failed'
            ? { state: 'failed', value: null, error: u.error }
            : v == null
              ? { state: 'nodata', value: null, error: '' }
              : { state: 'value', value: v, error: '' };
      return { team, read, ...barRow(v) };
    });
  }
  const percentText = (v) => fmtMetric(v, 'percent');

  // Each team's rounds as favourite and as underdog, and its wins in each role (CR3-030). A team is the
  // favourite in a decided round when its buy class ranks above the other's, the underdog when below; an
  // even buy has neither. Keyed by the team's final side ('ct' | 't').
  const teamRoles = $derived.by(() => {
    const out = { ct: { fav: 0, favWon: 0, und: 0, undWon: 0 }, t: { fav: 0, favWon: 0, und: 0, undWon: 0 } };
    for (const r of rows) {
      const rr = verdictRanks(r);
      if (!rr || rr[0] === null || rr[1] === null || rr[0] === rr[1]) continue;
      const won = winnerTeamKey(src.rounds, src.sideSwitches, r.round, r.winner);
      const ctTeam = winnerTeamKey(src.rounds, src.sideSwitches, r.round, 'ct');
      if (!won || !ctTeam) continue;
      const tTeam = ctTeam === 'ct' ? 't' : 'ct';
      const ctRank = r.winner === 'ct' ? rr[0] : rr[1];
      const tRank = r.winner === 'ct' ? rr[1] : rr[0];
      const fav = ctRank > tRank ? ctTeam : tTeam;
      const und = fav === ctTeam ? tTeam : ctTeam;
      out[fav].fav += 1;
      if (won === fav) out[fav].favWon += 1;
      out[und].und += 1;
      if (won === und) out[und].undWon += 1;
    }
    return out;
  });

  // A rate card's bars: one row per team, its wins over its rounds in the role, scaled to the full bar. A
  // team with no round in the role shows a dash and an empty bar.
  function rateBars(role) {
    return ['ct', 't'].map((team) => {
      if (src.pending) return { team, read: { state: 'pending', value: null, error: '' }, ...barRow(null), title: '' };
      const c = teamRoles[team];
      const n = role === 'fav' ? c.fav : c.und;
      const won = role === 'fav' ? c.favWon : c.undWon;
      const v = n > 0 ? won / n : null;
      return {
        team,
        read: v == null ? { state: 'nodata', value: null, error: '' } : { state: 'value', value: v, error: '' },
        ...barRow(v),
        title: v == null ? '' : S.fill(S.economy.cardVerdictOf, { won: fmtMetric(won, 'int'), rounds: fmtMetric(n, 'int') }),
      };
    });
  }

  const buyCards = $derived(
    BUY_CARDS.map((c) => ({
      key: c.key,
      label: c.label,
      bars: buyBars(c.dim),
      title: S.economy.cardBuyDoc,
    })),
  );

  const rateCards = $derived([
    { key: 'favorite', label: S.economy.cardFavoriteWinLabel, bars: rateBars('fav'), title: S.economy.cardFavoriteWinDoc },
    { key: 'underdog', label: S.economy.cardUnderdogWinLabel, bars: rateBars('und'), title: S.economy.cardUnderdogWinDoc },
  ]);
</script>

<CardPile cls="econ-summary">
  {#each [...buyCards, ...rateCards] as c (c.key)}
    {#snippet buyValue()}
      <span class="pair-bars">
        {#each c.bars as t (t.team)}{' '}
          <span class="pair-team">
            <span class="pair-name {teamClass(t.team)}">{names[t.team]}</span>
            <span class="pair-row" title={t.title || undefined}>
              <span class="pair-kind">{S.economy.cardBuyWinKind}</span>
              <span class="pair-track"><span class="pair-fill {teamClass(t.team)}" style:width={t.width}></span></span>
              <span class="pair-num"><Slot read={t.read} format={percentText} /></span>
            </span>
          </span>
        {/each}
      </span>
    {/snippet}
    <StatCard label={c.label} value="" valueSlot={buyValue} title={c.title} cls="no-drill" />
  {/each}
</CardPile>

<style>
  /* The paired card: one block per team, each with a win-rate bar. Each bar is a track with a fill in
     the team's colour (team-a yellow, team-b magenta). */
  .pair-bars {
    display: grid;
    gap: 0.4rem;
    text-align: left;
    font-weight: normal;
  }
  .pair-name {
    font-weight: 600;
  }
  .pair-row {
    display: grid;
    grid-template-columns: 3.2rem 1fr auto;
    align-items: center;
    gap: 0.4rem;
    font-size: 0.85em;
  }
  .pair-track {
    height: 0.5rem;
    background: color-mix(in srgb, currentColor 12%, transparent);
    border-radius: 2px;
    overflow: hidden;
  }
  .pair-fill {
    display: block;
    height: 100%;
    background: currentColor;
  }
  .pair-fill.team-a {
    background: var(--team-a);
  }
  .pair-fill.team-b {
    background: var(--team-b);
  }
  .pair-num {
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
  }
  /* The pending marker (a read still in flight): the MetricCell dot, in the CT side colour. */
</style>
