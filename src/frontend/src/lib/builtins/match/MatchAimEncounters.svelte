<script>
  import { DataTable } from 'spectra/helpers';
  import { Slot, ProfileLink, TeamBlock, MetricTd } from 'spectra/helpers';
  import { markBestFn, directionNames, metricTitle, teamBlocks, sortedRoster, fmtMetric, isSteam, S, matchPres, teamClass, aimSource } from 'spectra/helpers';
  // The Aim tab's Encounters subtab (M11, CR-090): one row per player, grouped by team, with the match-scope aim
  // metrics. Every number is a stored metric; this panel orders, groups, formats and labels them, and computes
  // nothing. Best marks are an ordering fact: the highest stored value, or the lowest where DESIGN 4.8 gives the
  // column a Lower direction. Engagements has no favourable direction, so it carries no mark. The reads go through
  // aimSource; the Weapons subtab is MatchAimWeapons.
  let { spectra, context, back = '' } = $props();

  // format is each metric's own catalog format (the seed rows in schema.sql); a metric read carries no
  // format, so the column names it, as the other Match tables do. `label` is the full name (the tooltip and
  // the accessible name); `short` is the visible heading (CR-091).
  const COLUMNS = [
    { metric: 'match_aim_engagements', label: S.match.aimEngagements, short: S.match.aimEngagements, format: 'int' },
    { metric: 'match_aim_ttd_ms', label: S.match.aimTtd, short: S.match.aimTtdShort, format: 'int' },
    { metric: 'match_aim_ttk_ms', label: S.match.aimTtk, short: S.match.aimTtkShort, format: 'int' },
    { metric: 'match_aim_ttfs_ms', label: S.match.aimTtfs, short: S.match.aimTtfsShort, format: 'int' },
    // unit: a suffix on each value of the column (the degree sign, moved from the heading).
    { metric: 'match_aim_crosshair_median_deg', label: S.match.aimCrosshair, short: S.match.aimCrosshairShort, format: 'float1', unit: '°' },
    { metric: 'match_aim_accuracy', label: S.match.aimAccuracy, short: S.match.aimAccuracyShort, format: 'percent' },
    { metric: 'match_counter_strafe_rate', label: S.match.aimCounterStrafe, short: S.match.aimCounterStrafe, format: 'percent' },
    { metric: 'match_aim_spray_accuracy', label: S.match.aimSpray, short: S.match.aimSpray, format: 'percent' },
    { metric: 'match_aim_spotted_accuracy', label: S.match.aimSpottedAccuracy, short: S.match.aimSpottedAccuracyShort, format: 'percent' },
    { metric: 'match_aim_spotted_head_accuracy', label: S.match.aimSpottedHeadAccuracy, short: S.match.aimSpottedHeadAccuracy, format: 'percent' },
  ];
  const aim = aimSource(() => ({ spectra, context }), { scalars: COLUMNS.map((c) => c.metric) });
  const roster = $derived(aim.teamReads.roster);
  const players = $derived(roster ? sortedRoster(roster) : []);
  const data = $derived({ players, byMetric: aim.byMetric });
  // Best marks: a neutral metric carries none; a tie marks every tied row.
  const isNeutral = (m) => !directionNames(aim.catalog, 'higher').has(m) && !directionNames(aim.catalog, 'lower').has(m);
  const lowerNames = $derived(directionNames(aim.catalog, 'lower'));
  const MARKED = $derived(COLUMNS.map((c) => c.metric).filter((m) => !isNeutral(m)));
  const isBest = $derived(markBestFn(MARKED, data.players, (m) => data.byMetric.get(m), lowerNames));
  // A team block's header name, as the state its Slot reads.
  const headRead = (side) => aim.teamReads.nameRead(side, S.match.rosterOther);
</script>

<div class="aim-view">
      <DataTable class="aim-table">
        {#snippet thead()}
          <tr>
            <th scope="col">{S.match.colName}</th>
            {#each COLUMNS as c (c.metric)}
              <th scope="col" class="num" aria-label={c.label} title={metricTitle(data.byMetric.get(c.metric), c.metric, c.label)}>{c.short}</th>
            {/each}
          </tr>
        {/snippet}
        {#snippet sections()}
        {#each teamBlocks(data.players) as b (b.side)}
          <TeamBlock side={b.side} colspan={COLUMNS.length + 1}>
            {#snippet head()}<Slot read={headRead(b.side)} />{/snippet}
            {#each b.rows as p (p.steam)}
              {const cls = $derived(teamClass(p.side))}
              <tr>
                <td class="name-cell {cls}">
                  {#if isSteam(p.steam)}
                    <ProfileLink steam={p.steam} name={p.name} nav={spectra.navigate} variant="name-link" cls={cls} />
                  {:else}
                    {p.name}
                  {/if}
                </td>
                {#each COLUMNS as c (c.metric)}
                  {const u = $derived(data.byMetric.get(c.metric))}
                  {const best = $derived(isBest(c.metric, p.steam))}
                  <MetricTd
                    pres={matchPres(u, p.steam)}
                    format={(v) => fmtMetric(v, c.format) + (c.unit ?? '')}
                    title={u.error || (best ? S.match.scoreBest : '')}
                    cls={best ? 'best' : ''}
                  />
                {/each}
              </tr>
            {/each}
          </TeamBlock>
        {/each}
        {/snippet}
      </DataTable>
</div>
