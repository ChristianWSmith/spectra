<script>
  import { ProfileLink } from 'spectra/helpers';
  import { namesOf, rosterOf, whileCurrent, S, fmtMetric, sideSwitchesOf, isSteam, DASH } from 'spectra/helpers';
  import { readFrameBase, teamClass, readDimUnit, dimPres, STATE_WORD, MetricTd, groupWeapons, weaponTypeLabel } from 'spectra/helpers';

  // Combat · Weapons (M10, DESIGN 6.12). Grouped by team, then player (R-WEAP). Each player line is
  // an expandable summary (a native details disclosure) that breaks down into that player's weapons,
  // one row per weapon the player has a stored value for. Every per-weapon number is a stored match-scope
  // metric partitioned by weapon; this panel only orders, groups, formats and labels them. The summary row
  // totals the count metrics (damage, kills, headshots, shots, hits) over the player's weapons, summing the
  // per-weapon values shown below it. Two rates are derived from those totals, exactly as their per-weapon
  // formulas define them (HS % = headshot kills / kills, accuracy = hits / shots). Damage per round is not
  // shown: it needs the rounds played, which is not on these rows.
  // An expanded player's weapons are grouped by weapon type (rifle, pistol, and so on), each group sorted by
  // kills, and the grenades left out (CR-081). The summary row still totals every weapon the player has.
  // Best marks are an ordering fact within each weapon: the highest stored value among the players
  // with that weapon, and a tie marks every tied row. The summary row carries no best mark.
  let { spectra, context, back = '' } = $props();

  const COLUMNS = [
    { metric: 'match_weapon_damage', label: S.combat.thWeaponDamage, format: 'int' },
    { metric: 'match_weapon_kills', label: S.combat.thWeaponKills, format: 'int' },
    { metric: 'match_weapon_headshots', label: S.combat.thWeaponHeadshots, format: 'int' },
    { metric: 'match_weapon_hs_pct', label: S.combat.thWeaponHsPct, format: 'percent' },
    { metric: 'match_weapon_shots', label: S.combat.thWeaponShots, format: 'int' },
    { metric: 'match_weapon_hits', label: S.combat.thWeaponHits, format: 'int' },
    { metric: 'match_weapon_accuracy', label: S.combat.thWeaponAccuracy, format: 'percent' },
  ];
  const SIDE_RANK = { ct: 0, t: 1 };

  let data = $state(null);
  // The open state of each player's disclosure, keyed by steam id.
  let open = $state({});

  async function load(matchId) {
    if (matchId == null) return null;
    const names = COLUMNS.map((c) => c.metric);
    const [roster, teamRows, switchRows, ...units] = await Promise.all([
      ...readFrameBase(spectra),
      ...names.map((n) => readDimUnit(spectra, n)),
    ]);
    const byMetric = new Map(names.map((n, i) => [n, units[i]]));
    const players = rosterOf(roster.rows).map((p) => ({ steam: p.steamId, name: p.name, side: p.side }));
    // The players: CT, then T, then anyone with no side; within a side, by name.
    const rank = (s) => (s in SIDE_RANK ? SIDE_RANK[s] : 2);
    players.sort((a, b) => rank(a.side) - rank(b.side) || (a.name < b.name ? -1 : a.name > b.name ? 1 : 0));
    // Each player's weapons: every weapon any column carries for that player, in name order.
    const weaponsOf = new Map();
    for (const u of units) {
      for (const r of u.rows) {
        if (!r.dim) continue;
        if (!weaponsOf.has(r.subject)) weaponsOf.set(r.subject, new Set());
        weaponsOf.get(r.subject).add(r.dim);
      }
    }
    // Rostered players with a weapon, in roster order; then any stored subject not on the roster.
    const known = new Set(players.map((p) => p.steam));
    const rows = [
      ...players,
      ...[...weaponsOf.keys()].filter((s) => !known.has(s)).sort().map((s) => ({ steam: s, name: s, side: '' })),
    ]
      .filter((p) => weaponsOf.has(p.steam))
      .map((p) => ({ ...p, weapons: [...weaponsOf.get(p.steam)].sort() }));
    return {
      switches: sideSwitchesOf(switchRows),
      teams: namesOf(teamRows.rows, rosterOf(roster.rows)),
      players: rows,
      byMetric,
    };
  }

  $effect(() =>
    whileCurrent((isCurrent) => {
      const matchId = context.matchId;
      spectra.loadThen(isCurrent, load(matchId), (d) => {
        open = {};
        data = d;
      });
    }),
  );

  // The best value per column within each weapon: the highest fresh stored value among the
  // (weapon, player) rows of that weapon. A tie marks every tied row.
  const bestByWeapon = $derived.by(() => {
    const out = new Map();
    if (!data) return out;
    for (const c of COLUMNS) {
      const u = data.byMetric.get(c.metric);
      if (u.state !== 'fresh') continue;
      for (const r of u.rows) {
        if (!r.dim || !Number.isFinite(r.value)) continue;
        const k = c.metric + '\u0002' + r.dim;
        if (!out.has(k) || r.value > out.get(k)) out.set(k, r.value);
      }
    }
    return out;
  });
  // A player's stored kills with one weapon, the sort key of its type group (null when not fresh or absent).
  const killsOf = (steam, weapon) => {
    const u = data.byMetric.get('match_weapon_kills');
    return u.state === 'fresh' ? u.map.get(steam + '\u0001' + weapon) ?? null : null;
  };
  // A weapon cell is the best when its stored value is the highest within its weapon. The unit's map
  // is keyed by subject and dim (readDimUnit's dimKey: subject, a \u0001 separator, then dim).
  const isBest = (metric, weapon, steam) => {
    const best = bestByWeapon.get(metric + '\u0002' + weapon);
    return best !== undefined && data.byMetric.get(metric).map.get(steam + '\u0001' + weapon) === best;
  };

  // A metric header's tooltip: its formula (the catalog's doc, else the metric name), plus the engine's error.
  function headerTitle(metric) {
    const u = data.byMetric.get(metric);
    return (u.doc || metric) + (u.error ? S.builtins.couldntCalculate + u.error : '');
  }

  // The team blocks (CT, T, no side) of the player rows, each named by its team in a header row. The
  // rows arrive in that order already, so the blocks keep the table's sort.
  const TEAM_SIDES = ['ct', 't'];
  const teamBlocks = (rows) =>
    [...TEAM_SIDES, ''].map((side) => ({
      side,
      rows: rows.filter((p) => (side === '' ? !TEAM_SIDES.includes(p.side) : p.side === side)),
    })).filter((b) => b.rows.length > 0);
  const headOf = (side) => (side === 'ct' ? data.teams.ct : side === 't' ? data.teams.t : S.match.rosterOther);

  // The summary row. A count metric is the sum of the player's per-weapon values that are present (a
  // weapon with no row for a metric has none to add). A derived rate is the ratio of the totals it is
  // built from, over the weapons the per-weapon formula covers. Each returns null when it has no value.
  const COUNT_METRICS = new Set(['match_weapon_kills', 'match_weapon_headshots', 'match_weapon_damage', 'match_weapon_shots', 'match_weapon_hits']);
  const RATE_PARTS = {
    // headshot kills over kills, over the weapons with kills (a missing headshot row is no headshot).
    match_weapon_hs_pct: { den: 'match_weapon_kills', num: 'match_weapon_headshots', gate: 'match_weapon_kills' },
    // hits over shots, over the weapons with shots (a missing hit row is no hit).
    match_weapon_accuracy: { den: 'match_weapon_shots', num: 'match_weapon_hits', gate: 'match_weapon_shots' },
  };
  const CHIP_STATES = ['processing', 'failed', 'behind'];

  function summaryValue(p, metric) {
    const unit = (m) => data.byMetric.get(m);
    const cell = (m, w) => {
      const v = unit(m).map.get(p.steam + '\u0001' + w);
      return Number.isFinite(v) ? v : null;
    };
    if (COUNT_METRICS.has(metric)) {
      if (unit(metric).state !== 'fresh') return null;
      let sum = null;
      for (const w of p.weapons) {
        const v = cell(metric, w);
        if (v !== null) sum = (sum ?? 0) + v;
      }
      return sum;
    }
    const part = RATE_PARTS[metric];
    if (!part) return null;
    if ([part.den, part.num].some((m) => unit(m).state !== 'fresh')) return null;
    let num = 0;
    let den = 0;
    for (const w of p.weapons) {
      const d = cell(part.gate, w);
      if (d === null || d <= 0) continue;
      den += d;
      num += cell(part.num, w) ?? 0;
    }
    return den > 0 ? num / den : null;
  }

  // One summary cell: its text and tooltip. A total or derived rate says so in its tooltip; a missing
  // value is a dash, or the state word for a unit that is processing, failed or behind.
  function summaryCell(p, c) {
    const u = data.byMetric.get(c.metric);
    const v = summaryValue(p, c.metric);
    if (v !== null) {
      const title = RATE_PARTS[c.metric] ? S.combat.weaponTotalRateTitle : S.combat.weaponTotalTitle;
      return { text: fmtMetric(v, c.format), title };
    }
    const text = CHIP_STATES.includes(u.state) ? STATE_WORD[u.state] || u.state : DASH;
    return { text, title: u.error || '' };
  }
</script>

<div class="comb-sec">
  <h2>{S.combat.weaponsHeading}</h2>
  <div class="table-scroll">
    {#if data}
      {#if data.players.length === 0}
        <p class="muted">{S.combat.noWeapons}</p>
      {:else}
        <table class="data-table freeze-first weapons-table">
          <thead>
            <tr>
              <th scope="col">{S.match.colName}</th>
              {#each COLUMNS as c (c.metric)}
                <th scope="col" class="num" title={headerTitle(c.metric)}>{c.label}</th>
              {/each}
            </tr>
          </thead>
          {#each teamBlocks(data.players) as b (b.side)}
            <tbody class="team-block">
              <tr class="team-head">
                <th class={teamClass(b.side)} colspan={1 + COLUMNS.length} scope="colgroup">{headOf(b.side)}</th>
              </tr>
              {#each b.rows as p (p.steam)}
                {@const cls = teamClass(p.side)}
                <tr class="player-row">
                  <td class="name-cell {cls}">
                    <details class="player-disclosure" bind:open={open[p.steam]}>
                      <summary>
                        {#if isSteam(p.steam)}
                          <ProfileLink steam={p.steam} name={p.name} nav={spectra.navigate} variant="name-link" cls={cls} />
                        {:else}
                          {p.name}
                        {/if}
                      </summary>
                    </details>
                  </td>
                  {#each COLUMNS as c (c.metric)}
                    {@const s = summaryCell(p, c)}
                    <td class="num summary-cell" title={s.title}>{s.text}</td>
                  {/each}
                </tr>
                {#if open[p.steam]}
                  {#each groupWeapons(p.weapons, (w) => killsOf(p.steam, w)) as g (g.type)}
                    <tr class="weapon-type-head">
                      <th colspan={1 + COLUMNS.length} scope="colgroup">{weaponTypeLabel(g.type)}</th>
                    </tr>
                    {#each g.weapons as w (w)}
                    <tr class="weapon-row">
                      <td class="weapon-cell">{w}</td>
                      {#each COLUMNS as c (c.metric)}
                        {@const u = data.byMetric.get(c.metric)}
                        {@const best = isBest(c.metric, w, p.steam)}
                        <MetricTd
                          pres={dimPres(u, p.steam, w)}
                          format={(v) => fmtMetric(v, c.format)}
                          words={STATE_WORD}
                          title={u.error || (best ? S.match.scoreBest : '')}
                          cls={best ? 'best' : ''}
                        />
                      {/each}
                    </tr>
                    {/each}
                  {/each}
                {/if}
              {/each}
            </tbody>
          {/each}
        </table>
      {/if}
    {/if}
  </div>
</div>

<style>
  .weapons-table tr.team-head th {
    text-align: left;
    font-weight: 600;
  }
  .weapons-table tr.player-row td.name-cell summary {
    cursor: pointer;
  }
  .weapons-table tr.weapon-type-head th {
    text-align: left;
    font-weight: 600;
  }
  .weapons-table tr.weapon-row td.weapon-cell {
    padding-left: 1.25rem;
  }
  .weapons-table td.summary-cell {
    color: var(--muted, currentColor);
  }
  .weapons-table td.best {
    position: relative;
    padding-right: 1.1rem;
  }
  /* The best-in-column dot: 6 px, at the cell's right edge, not a border (as the Match scoreboard). */
  .weapons-table td.best::after {
    content: '';
    position: absolute;
    right: 0.35rem;
    top: 50%;
    width: 6px;
    height: 6px;
    margin-top: -3px;
    border-radius: 50%;
    background: var(--accent);
  }
</style>
