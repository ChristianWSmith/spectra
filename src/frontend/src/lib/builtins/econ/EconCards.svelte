<script>
  import { openReplay, matchTab, economySource, whileCurrent, S, fmtMetric, teamClass } from 'spectra/helpers';
  import { StatCard } from 'spectra/helpers';
  import {
  DASH,
  roundStartTick,
  roundEndTick,
  entryLoopSpan,
} from 'spectra/helpers';
  // The Economy cards: one paired card for force and pistol (the team values of both teams), the
  // freeze-time equipment gap, the team lost equipment pair, and the two team rate pairs (force win %,
  // eco and force win %). Lost equipment shows once, as a team pair; the Overview team comparison links
  // here for force and pistol (MA-13).
  const ECON_CARDS = [
    {
      key: 'force_pistol',
      label: S.economy.cardPairLabel,
      subject: 'pair',
      metrics: ['team_pistol_won', 'team_force_wins', 'team_force_rounds'],
      drill: 'firstPistol',
      sub: '',
      inferred: false,
      doc: S.economy.cardPairDoc,
    },
    {
      metric: 'avg_equip_gap',
      label: S.economy.cardGapLabel,
      format: 'currency',
      subject: 'match',
      drill: 'gapRound',
      sub: S.economy.cardGapSub,
      inferred: false,
      doc: S.economy.cardGapDoc,
    },
    {
      metric: 'team_lost_equip',
      label: S.economy.cardTeamLostLabel,
      format: 'currency',
      subject: 'team',
      drill: 'lostRound',
      sub: '',
      inferred: true,
      doc: S.economy.cardTeamLostDoc,
    },
    {
      metric: 'team_force_win_rate',
      label: S.economy.cardTeamForceWinLabel,
      format: 'percent',
      subject: 'team',
      drill: '',
      sub: '',
      inferred: false,
      doc: S.economy.cardTeamForceWinDoc,
    },
    {
      metric: 'team_eco_force_win_rate',
      label: S.economy.cardTeamEcoForceLabel,
      format: 'percent',
      subject: 'team',
      drill: '',
      sub: '',
      inferred: false,
      doc: S.economy.cardTeamEcoForceDoc,
    },
  ];

  // Economy summary cards: the stored statistics of the match, each read under the context's match.
  // A card that is not fresh shows a dash.
  // Mounted by a composer, the economy comes from it (the props below). Mounted alone (a component preview),
  // the panel loads the match's economy itself, so it shows the real data either way.
  let { spectra, context, back = '', ...given } = $props();
  const src = economySource(() => ({ spectra, context, given }));
  const rows = $derived(src.rows);
  const rounds = $derived(src.rounds);
  const names = $derived(src.names);

  const CARDS = ECON_CARDS;

  const BADGE_INFERRED = 'inferred';
  const BADGE_COMPUTED = 'computed';

  let reads = $state({});

  $effect(() =>
    whileCurrent((isCurrent) => {
      const matchId = context.matchId;
      if (matchId == null) return;
      spectra.readMetrics(CARDS.flatMap((c) => c.metrics ?? [c.metric])).then((res) => {
        if (!isCurrent()) return;
        reads = Object.fromEntries(res);
      });
    }),
  );

  // The round each drill anchor names: the first decided pistol round, the first
  // force-buy round, the round with the largest winner gap, and the round with
  // the largest loser equipment.
  const anchors = $derived.by(() => {
    let firstPistol = 0;
    for (const r of rows) {
      if (r.pistolRound && (r.wonCT || r.wonT)) {
        firstPistol = r.round;
        break;
      }
    }
    let firstForce = 0;
    let gapRound = 0;
    let gapBest = -Infinity;
    let lostRound = 0;
    let lostBest = -Infinity;
    for (const r of rows) {
      if (!firstForce && (r.classCT === 'force' || r.classT === 'force')) firstForce = r.round;
      let win;
      let lose;
      let loserEquip;
      if (r.winner === 'ct') {
        win = r.equipCT;
        lose = r.equipT;
        loserEquip = r.equipT || 0;
      } else if (r.winner === 't') {
        win = r.equipT;
        lose = r.equipCT;
        loserEquip = r.equipCT || 0;
      } else {
        continue;
      }
      const gap = (win || 0) - (lose || 0);
      if (gap > gapBest) {
        gapBest = gap;
        gapRound = r.round;
      }
      if (loserEquip > lostBest) {
        lostBest = loserEquip;
        lostRound = r.round;
      }
    }
    return { firstPistol, firstForce, gapRound, lostRound };
  });

  // The stored row of a match-subject card, or the team pair (both teams or none).
  function matchValue(name) {
    const m = reads[name];
    if (!m || m.state !== 'fresh') return null;
    const row = m.rows.find((v) => v.subject === '');
    return row ? row.value : null;
  }

  // One team's stored value of a team-subject metric, or null when it is not fresh or absent.
  function teamVal(name, team) {
    const m = reads[name];
    if (!m || m.state !== 'fresh') return null;
    const row = m.rows.find((v) => v.subject === team);
    return row ? row.value : null;
  }

  // The paired card's bars: per team, the pistol rounds won and the force wins (of the team's force
  // rounds). Every bar is scaled to the card's own maximum, the largest of the four values, so the
  // bars compare. Null when a value is missing for either team (the card then shows a dash).
  function pairBars() {
    const vals = [];
    for (const team of ['ct', 't']) {
      const pistol = teamVal('team_pistol_won', team);
      const won = teamVal('team_force_wins', team);
      const rounds = teamVal('team_force_rounds', team);
      if (pistol == null || won == null || rounds == null) return null;
      vals.push({ team, pistol, won, rounds });
    }
    const max = Math.max(1, ...vals.flatMap((v) => [v.pistol, v.won]));
    const width = (n) => `${(n / max) * 100}%`;
    return vals.map((v) => ({
      team: v.team,
      pistol: { text: fmtMetric(v.pistol, 'int'), width: width(v.pistol) },
      force: {
        text: S.fill(S.economy.cardPairForceOf, { won: fmtMetric(v.won, 'int'), rounds: fmtMetric(v.rounds, 'int') }),
        width: width(v.won),
      },
    }));
  }

  // The two teams' values of a team metric, or null when one is missing. The
  // card renders the team names in their team colour (teamClass by final side).
  function teamPair(name, format) {
    const m = reads[name];
    if (!m || m.state !== 'fresh') return null;
    const by = {};
    for (const v of m.rows) by[v.subject] = v.value;
    if (!('ct' in by) || !('t' in by)) return null;
    return { ct: fmtMetric(by.ct, format), t: fmtMetric(by.t, format) };
  }

  const cards = $derived(
    CARDS.map((c) => {
      const drill = anchors[c.drill] || 0;
      const team = c.subject === 'team' ? teamPair(c.metric, c.format) : null;
      const pair = c.subject === 'pair' ? pairBars() : null;
      return {
        key: c.key ?? c.metric,
        label: c.label,
        team,
        pair,
        value:
          c.subject === 'pair'
            ? (pair ? '' : DASH)
            : c.subject === 'team'
              ? (team ? '' : DASH)
              : fmtMetric(matchValue(c.metric), c.format),
        sub: c.sub,
        title: c.inferred ? c.doc : `${BADGE_COMPUTED} · ${c.doc}`,
        inferred: c.inferred,
        drill,
      };
    }),
  );

  // Watch the round: the replay opens at its start with the round's span as the loop.
  function drill(round) {
    if (!round) return;
    const start = roundStartTick(rounds, round);
    const end = roundEndTick(rounds, round);
    openReplay(spectra, context.matchId, {
      tick: start,
      loop: entryLoopSpan(start, end),
      back: back || matchTab(context.matchId, 'economy'),
    });
  }
</script>

<div class="econ-summary stat-grid">
  {#snippet badge()}
    <span class="chip badge-inferred">{BADGE_INFERRED}</span>
  {/snippet}
  {#each cards as c (c.key)}
    <!-- Only the lost-equipment card is inferred; the others are computed, which the tooltip states. -->
    {#snippet teamValue()}
      <span class={teamClass('ct')}>{names.ct}</span> {c.team.ct} · <span class={teamClass('t')}>{names.t}</span> {c.team.t}
    {/snippet}
    {#snippet pairValue()}
      <span class="pair-bars">
        {#each c.pair as t (t.team)}{' '}
          <span class="pair-team">
            <span class="pair-name {teamClass(t.team)}">{names[t.team]}</span>
            <span class="pair-row">
              <span class="pair-kind">{S.economy.cardPairPistol}</span>
              <span class="pair-track"><span class="pair-fill {teamClass(t.team)}" style:width={t.pistol.width}></span></span>
              <span class="pair-num">{t.pistol.text}</span>
            </span>
            <span class="pair-row">
              <span class="pair-kind">{S.economy.cardPairForce}</span>
              <span class="pair-track"><span class="pair-fill {teamClass(t.team)}" style:width={t.force.width}></span></span>
              <span class="pair-num">{t.force.text}</span>
            </span>
          </span>
        {/each}
      </span>
    {/snippet}
    <StatCard
      label={c.label}
      value={c.value}
      valueSlot={c.pair ? pairValue : c.team ? teamValue : null}
      sub={c.sub}
      title={c.title}
      cls={c.drill ? '' : 'no-drill'}
      badge={c.inferred ? badge : null}
      onclick={c.drill ? () => drill(c.drill) : null}
    />
  {/each}
</div>

<style>
  /* The paired card: one block per team, each with a pistol bar and a force bar. Each bar is a
     track with a fill in the team's colour (team-a yellow, team-b magenta). */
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
</style>
