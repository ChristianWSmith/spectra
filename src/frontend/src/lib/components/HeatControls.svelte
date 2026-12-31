<script>
  import * as S from '../strings/index.js';
  import { heatKindLabel, sideloadControls } from '../heatkinds.js';
  import { roundScoreAt, roundScoreLabel } from '../rounds.js';
  import { KIND_GROUPS, heatDefaults } from '../heatmapshared.js';

  // The ONE control group of a heat surface (HM-ZONES items 5 and 2): the
  // heatmap card and the three Zones panels render this component, so the
  // groups are visually identical and behave identically — same ids, same
  // rows, same fields, same order. The `.heat-head` wrapper is the group's
  // positioning context: it is what floats the block at the card's top-right
  // corner (style-m3a.css .heat-controls) instead of letting it sit flush on
  // the panel's padding box.
  //
  // The controls are BOUND state: the host owns every value (its viewstate
  // record, its dirty gate) and this component only renders the fields.
  //
  //   kind, player, team, finalTeam, roundFrom, roundTo, layer, showZones
  //                 bindable control values (the heatmap's own vocabulary:
  //                 `team` is the SIDE at the round on the wire, `finalTeam`
  //                 the team filter's final-side key, `layer` the floor index).
  //                 Every host binds `kind`; the fallback is K/D, the default
  //                 kind the card and the zones panels start on (owner,
  //                 2026-12-11). The showZones fallback reads the card's own
  //                 default (heatmapshared heatDefaults — OFF since 2026-12-12,
  //                 owner: zones start toggled off on every heatmap surface);
  //                 that record is the ONE spelling of the default, and every
  //                 host that renders the zones checkbox binds the value.
  //   kindGroups    the kind selector's groups (default: the shared registry)
  //   players       the Player picker's humans; rounds the match's rounds;
  //                 roundScores the stored running round score rows (match_round_score):
  //                 the round pickers' labels (lib/rounds.js roundScoreLabel; a missing score is a dash)
  //   teamLabels    the team names the Team selector shows
  //   showTeam / showPlayer / showRoundRange   the field rows' gates (the
  //                 Profile and Maps heatmaps and Zones panels pass false:
  //                 kind and Side at round are the fields they share)
  //   showMap       the host draws a map: the zones checkbox is a map's own,
  //                 and the floor/zones row shows for it even on a
  //                 single-floor pack
  //   layers        the pack's radar panels (empty until a pack loads): the
  //                 floor select shows only for a genuinely multi-floor pack
  //   kinds         the sideloaded kinds the view declares (the same config the read takes, see
  //                 heatkinds.js sideloadDef): listed under kindsLabel, with their own labels
  //   kindsLabel    the selector group the sideloaded kinds are listed under
  //   extraControls a snippet rendered as the first field of the group (the
  //                 Profile map select); absent on the Match card
  let {
    kind = $bindable('kd'),
    player = $bindable(''),
    team = $bindable(''),
    finalTeam = $bindable(''),
    roundFrom = $bindable(-1),
    roundTo = $bindable(-1),
    layer = $bindable(0),
    showZones = $bindable(heatDefaults().showZones),
    kindGroups = KIND_GROUPS,
    kinds = [],
    kindsLabel = '',
    players = [],
    rounds = [],
    roundScores = [],
    teamLabels = { ct: '', t: '' },
    showTeam = true,
    showPlayer = true,
    showRoundRange = true,
    showMap = false,
    layers = [],
    extraControls = null,
  } = $props();

  // The pack's radar panels — the same rule HeatmapCard applies to its own:
  // the floor select shows only for a genuinely multi-floor pack (one zone
  // set or raster cannot be split across floors, so there is deliberately no
  // "all floors" option).
  const showLayers = $derived(layers.length >= 2);
  const sideload = $derived(sideloadControls(kinds, kindsLabel));
</script>

<div class="heat-head">
  <div class="toolbar heat-controls">
    <div class="heat-row">
      {#if extraControls}
        {@render extraControls()}
      {/if}
      <div class="heat-field">
        <label class="field-label" for="heat-kind">{S.heatmaps.kindLabel}</label>
        <select class="input" id="heat-kind" bind:value={kind}>
          {#each [...kindGroups, ...sideload.groups] as group (group.label)}
            <optgroup label={group.label}>
              {#each group.kinds as k (k)}
                <option value={k}>{sideload.labels[k] ?? heatKindLabel(k)}</option>
              {/each}
            </optgroup>
          {/each}
        </select>
      </div>
      <div class="heat-field">
        <!-- The selector is SIDE-AT-ROUND (the exact freeze-end sample via
             GetRoundPlayerSides) — relabelled to Side at round (R3). The option
             VALUES stay ct/t and the generate payload keeps its `team` key
             (HeatmapFilter.Team — the wire is unchanged). -->
        <label class="field-label" for="heat-side">{S.heatmaps.sideLabel}</label>
        <select class="input" id="heat-side" bind:value={team}>
          <option value="">{S.heatmaps.bothSides}</option>
          <option value="ct">{S.match.sideCt}</option>
          <option value="t">{S.match.sideT}</option>
        </select>
      </div>
    </div>
    {#if showTeam || showPlayer}
    <div class="heat-row">
      {#if showTeam}
      <div class="heat-field">
        <!-- The TEAM filter (CR-072): a team is its FINAL side, whatever
             side the players held at a round. Independent of Side and
             Player: it restricts the population, Side still filters the
             side at the round. Values are the final side keys ct/t. -->
        <label class="field-label" for="heat-team">{S.heatmaps.teamLabel}</label>
        <select class="input" id="heat-team" bind:value={finalTeam}>
          <option value="">{S.heatmaps.allTeams}</option>
          <option value="ct">{teamLabels.ct}</option>
          <option value="t">{teamLabels.t}</option>
        </select>
      </div>
      {/if}
      {#if showPlayer}
      <div class="heat-field">
        <label class="field-label" for="heat-player">{S.heatmaps.playerLabel}</label>
        <select class="input" id="heat-player" bind:value={player}>
          <option value="">{S.heatmaps.allPlayers}</option>
          {#each players as p (p.steamId)}
            <option value={p.steamId}>{p.name}</option>
          {/each}
        </select>
      </div>
      {/if}
    </div>
    {/if}
    {#if showRoundRange}
    <div class="heat-row">
      <div class="heat-field">
        <label class="field-label" for="heat-from">{S.heatmaps.roundsFrom}</label>
        <select class="input" id="heat-from" bind:value={roundFrom}>
          <option value={-1}>{S.heatmaps.allRounds}</option>
          {#each rounds as r (r.number)}
            <option value={r.number}>{roundScoreLabel(r.number, roundScoreAt(roundScores, r.number))}</option>
          {/each}
        </select>
      </div>
      <div class="heat-field">
        <label class="field-label" for="heat-to">{S.heatmaps.roundsTo}</label>
        <select class="input" id="heat-to" bind:value={roundTo}>
          <option value={-1}>{S.heatmaps.allRounds}</option>
          {#each rounds as r (r.number)}
            <option value={r.number}>{roundScoreLabel(r.number, roundScoreAt(roundScores, r.number))}</option>
          {/each}
        </select>
      </div>
    </div>
    {/if}
    <!-- The floor/zones row shows nothing before a map is picked (no pack →
         no floors, and the zones checkbox is a map's own): the empty row
         would consume a gap inside the opaque controls box. -->
    {#if showLayers || showMap}
    <div class="heat-row">
      {#if showLayers}
      <!-- Multi-floor pack only (see showLayers): the pack's own panels,
           default first, named as the pack names them. Switching flips the
           RADAR immediately; it is drawn again on Regenerate. -->
      <div class="heat-field">
        <label class="field-label" for="heat-floor">{S.heatmaps.floorLabel}</label>
        <select class="input" id="heat-floor" bind:value={layer}>
          {#each layers as l, i (i)}
            <option value={i}>{l.name || l.id}</option>
          {/each}
        </select>
      </div>
      {/if}
      {#if showMap}
      <!-- T30: the checkbox sits LEFT of its label, on one line. -->
      <div class="heat-field heat-check">
        <input class="input" id="heat-zones" type="checkbox" bind:checked={showZones} />
        <label class="field-label" for="heat-zones">{S.heatmaps.zonesToggle}</label>
      </div>
      {/if}
    </div>
    {/if}
  </div>
</div>
