<script>
  import { PendingDot } from 'spectra/helpers';
  import { DataTable } from 'spectra/helpers';
  import { DASH, S, roundClock, entryLoopAround, roundScoreAt, roundScoreLabel, roundsByNumber, matchRecord, KILL_TAG_DIST_DEF, KILL_TAG_KIND_TITLES } from 'spectra/helpers';
  import { EmptyTableRow } from 'spectra/helpers';
  // Combat · Kill tags. The duels of
  // the match: round → time into round → killer vs victim → distance in
  // metres, ONE row per KILL (the kill's kind facts share the row, both chips
  // in its Kind cell). The kind filter is a MULTI-SELECT DROPDOWN whose
  // selections are independent/OR'd; it opens on the opening kind only (R9).
  // The round <select> narrows the same list (all rounds by default, a
  // round on pick). It reads the match from `context` and nothing else.
  import { EventPlay } from 'spectra/helpers';
  import { ProfileLink } from 'spectra/helpers';
  import { combatPanel } from 'spectra/helpers';
  import { KindFilter, KILL_TAG_KINDS, groupKillTags, toggleIn, filterSummary, zoneEpoch } from 'spectra/helpers';

  let { spectra, context } = $props();
  const id = $derived(context.matchId);

  let killTags = $state([]);
  // The read's behind flag (the [rows, behind] tuple): the match's kill-tag
  // analysis is not current for the published rules, so these rows may lag.
  // The flag only marks them — the table still shows every row it has (a
  // staleness flag never hides data; the report refusal is the render
  // path's job, not this read's).
  let tagsBehind = $state(false);
  // The match's kill tags, with its match data (the team colour of each name,
  // the row clock) and the error line.
  const combat = combatPanel(
    () => spectra,
    () => id,
    {
      read: (matchId) => spectra.getKillTags(matchId, ''),
      apply: (value) => {
        const [list, behind] = value || [[], false];
        killTags = list || [];
        tagsBehind = !!behind;
      },
      // A zone-set write re-runs this read: the rows carry the ACTIVE set's zone
      // labels (Go re-links them on read), and this panel stays mounted across
      // navigation — a re-show alone re-runs nothing (Utility.svelte's zoneEpoch
      // rule; the spectra:zone-sets-changed flush of the read cache alone only
      // serves the NEXT read).
      reloadOn: zoneEpoch,
    },
  );
  const error = $derived(combat.error);
  const listPending = $derived(combat.listPending);
  const players = $derived(combat.players);
  const rounds = $derived(combat.rounds);
  const roundScores = $derived(combat.roundScores);
  const tickRate = $derived(combat.tickRate);
  const nameCls = combat.nameCls;

  const rbn = $derived(roundsByNumber(rounds));

  // View-local filter state restores per match through the process-scoped
  // registry (viewstate.svelte.js). The record is shared with the Clutches
  // panel under the same key; remember merges, so each panel writes only its
  // own fields.
  const combDefaults = () => ({
    // An ARRAY of checked kinds. Opens on the opening kind only (R9); [] is
    // the no-filter state a user reaches by unchecking everything.
    engKinds: ['opening'],
    // The round scope: 'all' or a round number as text. Opens on all rounds (R9).
    engRound: 'all',
  });
  const combSeed = matchRecord('combat', () => id, {
    defaults: combDefaults,
    read: () => ({ engKinds, engRound }),
    write: (s) => {
      engKinds = s.engKinds;
      engRound = s.engRound;
    },
  });
  let engKinds = $state(combSeed.engKinds);
  let engRound = $state(combSeed.engRound);

  // One row per kill (see combatdata.js groupKillTags).
  const killTagRows = $derived(groupKillTags(killTags));

  // The round <select> shows the recorded choice while it still exists in the
  // option list, else the first round with a kill, else "All rounds". 'all' is
  // the default and is kept as-is (never coerced to a round).
  const engRoundOptions = $derived([...new Set(killTagRows.map((g) => g.round))].sort((a, b) => a - b));
  const engRoundValue = $derived(
    engRound === 'all'
      ? 'all'
      : engRound !== '' && engRoundOptions.some((n) => String(n) === engRound)
        ? engRound
        : engRoundOptions.length
          ? String(engRoundOptions[0])
          : 'all',
  );
  const visibleKillTags = $derived(
    killTagRows.filter(
      (g) =>
        (engKinds.length === 0 || g.kinds.some((k) => engKinds.includes(k))) &&
        (engRoundValue === 'all' || String(g.round) === engRoundValue),
    ),
  );

  // Each check adds its kind to the selection or removes it; unchecking
  // everything lands back on the no-filter default.
  function toggleEngKind(k) {
    engKinds = toggleIn(engKinds, k);
  }

  // The closed state's wording: the EFFECTIVE filter. No checked kind and all
  // four checked both read "All kinds".
  const kindSummary = $derived(filterSummary(KILL_TAG_KINDS, engKinds, S.combat.allKinds));

  // Deep link into the replay at a tick, with an optional entry-only loop.
  // `follow` is the row's killer: never a filter.
  const replay = combat.replay;
</script>


<div class="comb-sec">
  <div class="comb-kinds" role="group" aria-label={S.combat.filterKillTagsLabel}>
    <span class="comb-field">
      <span class="field-label">{S.combat.kindFilterLabel}</span>
      <KindFilter
        options={KILL_TAG_KINDS}
        checked={engKinds}
        summary={kindSummary}
        label={S.combat.kindFilterLabel}
        ontoggle={toggleEngKind}
        hostClass="comb-kind-host"
        panelClass="comb-kind-pop"
        popId="comb-kind-pop"
      />
    </span>
    <div class="comb-round-filter">
      <label class="comb-field" for="comb-round-filter">
        <span class="field-label">{S.combat.roundFilterLabel}</span>
        <select
          class="input"
          id="comb-round-filter"
          value={engRoundValue}
          onchange={(e) => (engRound = e.currentTarget.value)}
        >
          <option value="all">{S.combat.allRounds}</option>
          {#each engRoundOptions as n (n)}
            <option value={String(n)}>{roundScoreLabel(n, roundScoreAt(roundScores, n))}</option>
          {/each}
        </select>
      </label>
    </div>
    {#if tagsBehind}
      <!-- The read's behind flag: the stored tags may lag the current rules.
           The metric vocabulary's pending dot, with its word as the tooltip. -->
      <span title={S.builtins.stateOutOfDate}><PendingDot /></span>
    {/if}
  </div>
  <DataTable>
    {#snippet thead()}
      <tr>
        <th scope="col"><span class="sr-only">{S.combat.thReplay}</span></th>
        <th scope="col" class="num">{S.combat.thRound}</th>
        <th scope="col" class="num def" title={S.combat.timeTitle}>{S.combat.thTime}</th>
        <th scope="col">{S.combat.thKind}</th>
        <th scope="col">{S.combat.thKiller}</th>
        <th scope="col">{S.combat.thVictim}</th>
        <th scope="col">{S.combat.thKillerZone}</th>
        <th scope="col">{S.combat.thVictimZone}</th>
        <th scope="col" class="num def" title={KILL_TAG_DIST_DEF}>{S.combat.thDist}</th>
      </tr>
    {/snippet}
    {#snippet tbody()}
      {#each visibleKillTags as g (g.key)}
        <tr>
          <td>
            <!-- Row ▶ follows the KILL TAG's KILLER. -->
            <EventPlay
              tick={g.tick}
              title={g.aSteam
                ? S.fill(S.combat.watchKillFollow, { name: g.aName || g.aSteam }) + S.combat.killerSuffix
                : S.combat.watchKillTag}
              label={g.aSteam
                ? S.fill(S.combat.watchKillFollow, { name: g.aName || g.aSteam })
                : S.combat.watchKillTag}
              onclick={() => replay(g.tick, entryLoopAround(g.tick, tickRate), g.aSteam)}
            />
          </td>
          <!-- The Round cell is TEXT, not a control: the row's ONE ▶ is the
                 event/follow play above. -->
          <td class="num">{g.round}</td>
          <td class="num mono" title={S.fill(S.combat.tickTitle, { tick: g.tick })}>
            {roundClock(g.tick, rbn.get(g.round), tickRate)}
          </td>
          <td>
            <!-- ONE kill, up to FOUR kind facts; each chip keeps its own
                   perspective title, plus an sr-only combined line. -->
            {#each g.kinds as k, i (k)}{#if i > 0}{' · '}{/if}<span
                class="chip comb-kind-chip {k}"
                title={KILL_TAG_KIND_TITLES[k] || k}
              >
                {k}
              </span>{/each}{#if g.kinds.length > 1}{' '}<span class="sr-only">
                {S.combat.oneKillPrefix}{g.kinds.map((k) => KILL_TAG_KIND_TITLES[k] || k).join('; ')}
              </span>{/if}
          </td>
          <td>
            <ProfileLink
              steam={g.aSteam}
              name={g.aName || DASH}
              nav={spectra.navigate}
              variant="name-link"
              cls={nameCls(g.aSteam, g.aName)}
              title={S.fill(S.combat.openProfileName, { name: g.aName })}
            />
          </td>
          <td>
            <ProfileLink
              steam={g.bSteam}
              name={g.bName || DASH}
              nav={spectra.navigate}
              variant="name-link"
              cls={nameCls(g.bSteam, g.bName)}
              title={S.fill(S.combat.openProfileName, { name: g.bName })}
            />
          </td>
          <!-- The kill's stored zones as PLAIN TEXT (the throw-log precedent),
               never chips; the dash when the kill carries no linkage. -->
          <td>{g.killerZone || DASH}</td>
          <td>{g.victimZone || DASH}</td>
          <td class="num" title={KILL_TAG_DIST_DEF}>{g.distance ? Math.round(g.distance) : DASH}</td>
        </tr>
      {:else}
        {#if listPending}
          <tr><td colspan="9"><PendingDot box /></td></tr>
        {:else}
          <EmptyTableRow colspan={9} text={error ? S.combat.killTagsUnavailable : S.combat.noKillTags} />
        {/if}
      {/each}
    {/snippet}
  </DataTable>
</div>

<style>
  /* The pending marker (a read still in flight): the MetricCell dot, in the neutral grey (--muted). */
</style>
