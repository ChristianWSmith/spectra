<script>
  import { ProfileBasis } from 'spectra/helpers';
  import { S, fmtMetric, fmtPercent, splitTable, MetricTd, loadThen, whileCurrent, getProfileScope, activeProfileScope, formatCellDelta, deltaTone, displayScale } from 'spectra/helpers';
  // Utility (builtin profile panel, DESIGN 5.11 P7). The career utility metrics (profile
  // scope) for the context's player, in the DESIGN's groups: effect, cost to team, waste,
  // and the thrown counts. Each value is the stored metric, formatted with its own format;
  // an absent row is the dash. The baseline column is the row's window-minus-baseline value,
  // fetched live with the Profile's scope (getProfileScope's cellDeltas); a row with no live
  // delta (NULL, or absent) reads "no baseline yet". The view orders, groups, labels and
  // formats the fetched values and colours the fetched delta by the row's declared direction;
  // it computes nothing (no ratio, no sum, no difference). The team flash count and team
  // flash time are not shown (no profile-scope metric for them on main).

  let { spectra, context } = $props();
  const steamId = $derived(context.steamId);

  // The groups, in DESIGN order. Each row is one profile-scope career metric.
  const GROUPS = [
    {
      key: 'effect',
      label: S.profilePanels.utilityEffectGroup,
      cls: '',
      names: [
        'career_flashes_thrown',
        'career_flash_success_rate',
        'career_enemies_blinded_per_flash',
        'career_enemy_blind_time_per_flash',
        'career_flash_assists',
        'career_blind_kills',
        'career_utility_damage_per_round',
        'career_he_damage_per_he',
      ],
    },
    {
      key: 'cost',
      label: S.profilePanels.utilityCostGroup,
      cls: 'muted',
      names: ['career_self_flashes'],
    },
    {
      key: 'waste',
      label: S.profilePanels.utilityWasteGroup,
      cls: '',
      names: ['career_unused_utility_per_round'],
    },
    {
      key: 'thrown',
      label: S.profilePanels.utilityThrownGroup,
      cls: '',
      names: ['career_smokes_thrown', 'career_he_thrown', 'career_molotovs_thrown', 'career_decoys_thrown'],
    },
  ];
  const SEEDS = GROUPS.flatMap((g) => g.names);

  // The favourable direction of each row with a baseline: a rise is favourable for an
  // effect row (higher), a fall for the waste row and the self-flash cost (lower). The
  // rest of the rows default to higher; a row with no delta shows no colour.
  const BETTER = {
    career_unused_utility_per_round: S.profiles.p1DirectionLower,
    career_self_flashes: S.profiles.p1DirectionLower,
  };

  const table = splitTable(() => ({ spectra, steamId, seeds: SEEDS }));
  const sweep = table.sweep;
  const defs = $derived(table.defs);
  const { cellFor } = table;

  // The Profile's scope read, for the cell deltas. A failed read leaves every row at "no baseline yet".
  let deltas = $state({});
  let loadedFor = null;
  $effect(() =>
    whileCurrent((isCurrent) => {
      sweep.reload;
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
      tone: deltaTone(delta, BETTER[name] ?? S.profiles.p1DirectionHigher, displayScale(def?.format)),
    };
  };
</script>

<div class="prof-utility">
  <h2>{S.profilePanels.utilityHeading}</h2>
  <ProfileBasis scoped />
  <div class="table-scroll">
    <table class="data-table">
      <thead>
        <tr>
          <th scope="col">{S.profilePanels.thUtilityMetric}</th>
          <th scope="col" class="num">{S.profilePanels.thUtilityValue}</th>
          <th scope="col" class="num">{S.profilePanels.thUtilityBaseline}</th>
        </tr>
      </thead>
      <tbody>
        {#each GROUPS as group (group.key)}
          <tr class="prof-utility-group {group.cls}">
            <th scope="colgroup" colspan="3">{group.label}</th>
          </tr>
          {#each group.names as name (name)}
            {@const base = baselineOf(name)}
            <tr>
              <td title={defs.get(name)?.doc}>{defs.get(name)?.title || name}</td>
              <MetricTd pres={cellFor(name, '')} format={cellFormat(name)} chip={sweep.chip(defs.get(name))} />
              <td class="num">
                {#if base.delta !== null}
                  <span class={base.tone ? `cmp-${base.tone}` : ''}>{base.text}</span>
                {:else}
                  <span class="muted">{S.profilePanels.utilityNoBaseline}</span>
                {/if}
              </td>
            </tr>
          {/each}
        {/each}
      </tbody>
    </table>
  </div>
</div>

<style>
  .cmp-good {
    color: var(--success);
  }
  .cmp-bad {
    color: var(--danger);
  }
</style>
