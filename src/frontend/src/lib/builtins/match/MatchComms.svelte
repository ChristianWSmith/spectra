<script>
  import { DataTable } from 'spectra/helpers';
  import { PendingDot, Slot, TeamBlock, MetricTd, ProfileLink, matchReads, unitAsReady, PENDING_UNIT, matchPres } from 'spectra/helpers';
  import { metricCatalog, columnHeader, metricTitle, sortedRoster, teamBlocks, teamClass, isSteam, whileCurrent, progressive, S, fmtMetric } from 'spectra/helpers';
  // Communication (builtin match panel, the Match view's Communication tab): the voice talk of each
  // player in this match, one row per player, grouped by team. Every number is a stored communication
  // metric (the match_comm_* builtins, schema.sql); this panel orders, groups, formats and labels them and
  // computes nothing. Every measure is neutral (more talk is not better or worse), so no cell is marked.
  //
  // The voice status comes from the match's stored voice row (match_voice.status). Only a readable match
  // ('present') shows the table: an absent match and an unknown one (encrypted voice with no key) each
  // read as their own sentence, because a demo without voice does not prove silence. The metrics read
  // no row for an unreadable match, so no table ever shows a zero for it.
  let { spectra, context } = $props();

  // The measures, in column order. The header and the tooltip are the metric catalog's (short name or
  // title, and its doc); the format is the catalog's too.
  const COLUMNS = [
    'match_comm_talk_seconds',
    'match_comm_freeze_talk_seconds',
    'match_comm_after_death_talk_seconds',
    'match_comm_talk_per_round',
    'match_comm_talk_per_round_ct',
    'match_comm_talk_per_round_t',
    'match_comm_share_of_team_talk',
    'match_comm_callouts',
    'match_comm_callouts_per_round',
    'match_comm_callout_seconds',
    'match_comm_talk_over_teammates',
  ];
  const VOICE_SQL = 'SELECT status FROM match_voice WHERE match_id = :match_id';

  const teamReads = matchReads(() => spectra);
  const players = $derived(teamReads.roster ? sortedRoster(teamReads.roster) : []);
  // The voice read: pending until it lands, then the stored status ('present', 'absent' or 'unknown').
  // A match whose row is not stored yet (its import is still running) stays pending.
  let voice = $state({ state: 'pending', status: '', error: '' });
  const readable = $derived(voice.state === 'value' && voice.status === 'present');
  let byMetric = $state(new Map(COLUMNS.map((n) => [n, PENDING_UNIT])));
  let catalog = $state(null);

  $effect(() =>
    whileCurrent((isCurrent) => {
      const matchId = context?.matchId;
      teamReads.reset();
      voice = { state: 'pending', status: '', error: '' };
      byMetric = new Map(COLUMNS.map((n) => [n, PENDING_UNIT]));
      if (matchId == null) return;
      const reads = progressive({ isCurrent });
      teamReads.add(reads);
      reads.add('voice', () => spectra.queryAsReady(VOICE_SQL), {
        apply: (r) => {
          const status = r.rows[0]?.[0];
          if (status) voice = { state: 'value', status: String(status), error: '' };
        },
        fail: (msg) => (voice = { state: 'failed', status: '', error: msg }),
      });
      reads.add('catalog', () => metricCatalog(spectra), { apply: (m) => (catalog = m) });
      for (const n of COLUMNS) {
        reads.add(n, () => unitAsReady(spectra, n), { apply: (u) => (byMetric = new Map(byMetric).set(n, u)) });
      }
    }),
  );

  const headRead = (side) => teamReads.nameRead(side, S.match.rosterOther);
  // A column's format and tooltip: the catalog's, so a cell reads like the same measure anywhere else.
  const defOf = (name) => catalog?.get(name) ?? null;
</script>

<div class="comms-view">
  {#if voice.state === 'pending'}
    <p class="muted"><PendingDot box /></p>
  {:else if voice.state === 'failed'}
    <p class="error" role="alert">{voice.error}</p>
  {:else if voice.status === 'unknown'}
    <p class="muted">{S.match.commVoiceUnknown}</p>
  {:else if !readable}
    <p class="muted">{S.match.commVoiceAbsent}</p>
  {:else if !teamReads.roster}
    <p class="muted"><PendingDot box /></p>
  {:else}
      <DataTable class="freeze-first comms-table">
        {#snippet thead()}
          <tr>
            <th scope="col">{S.match.colName}</th>
            {#each COLUMNS as name (name)}
              <th scope="col" class="num" title={metricTitle(byMetric.get(name), name, '')}>{columnHeader(catalog, { metric: name })}</th>
            {/each}
          </tr>
        {/snippet}
        {#snippet sections()}
        {#each teamBlocks(players) as b (b.side)}
          <TeamBlock side={b.side} colspan={1 + COLUMNS.length}>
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
                {#each COLUMNS as name (name)}
                  <MetricTd
                    pres={matchPres(byMetric.get(name), p.steam)}
                    format={(v) => fmtMetric(v, defOf(name)?.format)}
                    title={byMetric.get(name).error || metricTitle(byMetric.get(name), name)}
                  />
                {/each}
              </tr>
            {/each}
          </TeamBlock>
        {/each}
        {/snippet}
      </DataTable>
  {/if}
</div>
