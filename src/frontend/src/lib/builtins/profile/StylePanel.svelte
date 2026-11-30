<script>
  import { ProfileBasis } from 'spectra/helpers';
  import { S, fmtMetric, fmtPercent, splitTable, MetricTd, loadThen, whileCurrent, getProfileScope, activeProfileScope, baselineBasis, formatCellDelta, deltaTone, displayScale } from 'spectra/helpers';
  // Style (builtin profile panel, DESIGN 5.7 P3). The career style metrics (profile scope)
  // for the context's player, in the DESIGN's two groups: frequencies per round, and shares
  // of a stated total. Each value is the stored metric, formatted with its own format; an
  // absent row is the dash. The basis column names each share's denominator from the catalog.
  // The baseline column is the row's window-minus-baseline value, fetched live with the
  // Profile's scope (getProfileScope's cellDeltas); a row with no live delta (NULL, or absent)
  // reads "no baseline yet". Every style row is higher-is-better, so a rise is favourable
  // (the default direction). The view orders, groups, labels and formats the fetched values
  // and colours the fetched delta; it computes nothing (no ratio, no sum, no difference).

  let { spectra, context } = $props();
  const steamId = $derived(context.steamId);

  // The groups, in DESIGN order. Each row is one profile-scope career metric.
  const GROUPS = [
    {
      key: 'frequency',
      label: S.profilePanels.styleFrequencyGroup,
      rows: [
        { name: 'career_opening_attempt_rate', basis: S.profilePanels.styleBasisPerRound },
        { name: 'career_trade_involvement_per_round', basis: S.profilePanels.styleBasisPerRound },
      ],
    },
    {
      key: 'share',
      label: S.profilePanels.styleShareGroup,
      rows: [
        { name: 'career_kill_after_death_share', basis: S.profilePanels.styleBasisOwnKills },
        { name: 'career_utility_enabled_kill_share', basis: S.profilePanels.styleBasisTeamKills },
        { name: 'career_damage_share', basis: S.profilePanels.styleBasisTeamDamage },
        { name: 'career_assist_share', basis: S.profilePanels.styleBasisTeamAssists },
      ],
    },
  ];
  const SEEDS = GROUPS.flatMap((g) => g.rows.map((r) => r.name));

  const table = splitTable(() => ({ spectra, steamId, seeds: SEEDS }));
  const defs = $derived(table.defs);
  const { cellFor } = table;

  // The Profile's scope read, for the cell deltas. A failed read leaves every row at "no baseline yet".
  let deltas = $state({});
  let loadedFor = null;
  $effect(() =>
    whileCurrent((isCurrent) => {
      const sc = activeProfileScope.value;
      const sid = steamId;
      if (sid !== loadedFor) deltas = {};
      loadedFor = sid;
      if (!sid) return;
      loadThen(
        isCurrent,
        getProfileScope(sid, sc),
        (scopeRead) => {
          if (isCurrent()) deltas = scopeRead?.cellDeltas ?? {};
        },
        (e) => spectra.report(e),
      );
    }),
  );

  // The comparison set in words, from the Profile's scope (the baseline and window size).
  const basisText = $derived(baselineBasis(activeProfileScope.value.baseline, activeProfileScope.value.window, S.profiles));

  // A percent cell is already scaled (splitTable's dimValue); other formats go through fmtMetric.
  const cellFormat = (name) => {
    const f = defs.get(name)?.format;
    return f === 'percent' ? fmtPercent : (v) => fmtMetric(v, f);
  };

  // The row's baseline presentation: the fetched delta signed in its own format, and its tone.
  const baselineOf = (name) => {
    const def = defs.get(name);
    const delta = Number.isFinite(deltas[name]) ? deltas[name] : null;
    const fmt = (v) => fmtMetric(v, def?.format);
    return {
      delta,
      text: formatCellDelta(delta, def?.format, S.profiles.compareUnitPts, fmt),
      tone: deltaTone(delta, S.profiles.p1DirectionHigher, displayScale(def?.format)),
    };
  };
</script>

<div class="prof-style">
  <h2>{S.profilePanels.styleHeading}</h2>
  <ProfileBasis scoped />
  <div class="table-scroll">
    <table class="data-table">
      <thead>
        <tr>
          <th scope="col">{S.profilePanels.thStyleMetric}</th>
          <th scope="col" class="num">{S.profilePanels.thStyleValue}</th>
          <th scope="col" class="num">{S.profilePanels.thStyleBaseline}</th>
        </tr>
      </thead>
      <tbody>
        {#each GROUPS as group (group.key)}
          <tr class="prof-style-group">
            <th scope="colgroup" colspan="3">{group.label}</th>
          </tr>
          {#each group.rows as row (row.name)}
            {@const base = baselineOf(row.name)}
            <tr>
              <td title={defs.get(row.name)?.doc}>
                {defs.get(row.name)?.title || row.name}
                <span class="muted prof-style-basis">{row.basis}</span>
              </td>
              <MetricTd pres={cellFor(row.name, '')} format={cellFormat(row.name)} />
              <td class="num">
                {#if base.delta !== null}
                  <span class={base.tone ? `cmp-${base.tone}` : ''}>{base.text}</span>
                {:else}
                  <span class="muted">{S.profilePanels.styleNoBaseline}</span>
                {/if}
              </td>
            </tr>
          {/each}
        {/each}
      </tbody>
    </table>
  </div>
  <p class="muted">{basisText}</p>
</div>

<style>
  .cmp-good {
    color: var(--success);
  }
  .cmp-bad {
    color: var(--danger);
  }
  .prof-style-basis {
    display: block;
    font-size: 12px;
  }
</style>
