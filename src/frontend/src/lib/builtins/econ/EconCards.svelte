<script>
  import { Slot } from 'spectra/helpers';
  import { economySource, whileCurrent, progressive, errText, S, fmtMetric, teamClass, readDimUnitAsReady, cellValue, dimKey, barRow } from 'spectra/helpers';
  import { StatCard, CardPile } from 'spectra/helpers';
  import { verdictRanks, winnerTeamKey } from 'spectra/helpers';
  // The Economy overview cards (the Economy overview sub-tab, under the curve): one paired card per buy
  // class (Pistol, Eco, Hero, Force, Full buy), each with a win-rate bar per team, then, on a line of
  // their own, the favourite, underdog and even win rates of the decided rounds. The buy-class values
  // read the stored team-keyed buy-class metrics (team_buy_class_*, dim = class): the bar is the team's
  // win rate in that class. A class with no stored value shows a dash for each team. The role rates are
  // split per team (CR3-030): each team's wins in the role over its rounds in the role, from the economy
  // rows with the curve's own verdict logic (verdictRanks in econ.js).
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
      set.each(BUY_METRICS, (n) => n, (n) => readDimUnitAsReady(spectra, n), {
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

  // Each team's rounds (n) and wins (won) in each role (CR3-030). A decided round (a winner, both buy
  // classes known) is a favourite round for the team whose class ranks above the other's, an underdog
  // round for the lower one, and an even round for both when the classes are equal. Keyed by the team's
  // final side ('ct' | 't') and the role ('fav' | 'und' | 'even').
  const teamRoles = $derived.by(() => {
    const zero = () => ({ fav: { n: 0, won: 0 }, und: { n: 0, won: 0 }, even: { n: 0, won: 0 } });
    const out = { ct: zero(), t: zero() };
    for (const r of rows) {
      const rr = verdictRanks(r);
      if (!rr || rr[0] === null || rr[1] === null) continue;
      const won = winnerTeamKey(src.rounds, src.sideSwitches, r.round, r.winner);
      const ctTeam = winnerTeamKey(src.rounds, src.sideSwitches, r.round, 'ct');
      if (!won || !ctTeam) continue;
      const tTeam = ctTeam === 'ct' ? 't' : 'ct';
      if (rr[0] === rr[1]) {
        out[ctTeam].even.n += 1;
        out[tTeam].even.n += 1;
        out[won].even.won += 1;
        continue;
      }
      const ctRank = r.winner === 'ct' ? rr[0] : rr[1];
      const tRank = r.winner === 'ct' ? rr[1] : rr[0];
      const fav = ctRank > tRank ? ctTeam : tTeam;
      const und = fav === ctTeam ? tTeam : ctTeam;
      out[fav].fav.n += 1;
      if (won === fav) out[fav].fav.won += 1;
      out[und].und.n += 1;
      if (won === und) out[und].und.won += 1;
    }
    return out;
  });

  // A rate card's bars: one row per team, its wins over its rounds in the role ('fav' | 'und' | 'even'),
  // scaled to the full bar. A team with no round in the role shows a dash and an empty bar.
  function rateBars(role) {
    return ['ct', 't'].map((team) => {
      if (src.pending) return { team, read: { state: 'pending', value: null, error: '' }, ...barRow(null), title: '' };
      const { n, won } = teamRoles[team][role];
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
    { key: 'even', label: S.economy.cardEvenWinLabel, bars: rateBars('even'), title: S.economy.cardEvenWinDoc },
  ]);
</script>

<CardPile cls="econ-summary">
  {#each [buyCards, rateCards] as group, gi (gi)}
    {#if gi > 0}<div class="econ-summary-break" aria-hidden="true"></div>{/if}
    {#each group as c (c.key)}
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
  {/each}
</CardPile>

<style>
  /* The paired card: one block per team, each with a win-rate bar. Each bar is a track with a fill in
     the team's colour (team-a lime, team-b magenta). */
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
  /* The line break between the buy-class cards and the role cards: a full-width zero-height item. */
  :global(.card-pile) > .econ-summary-break {
    flex: 1 0 100%;
    max-width: none;
    height: 0;
    margin: 0;
  }
  /* The pending marker (a read still in flight): the MetricCell dot, in the CT side colour. */
</style>
