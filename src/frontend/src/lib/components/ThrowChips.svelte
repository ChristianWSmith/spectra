<script>
  // ThrowChips: the throw-state chips of one grenade throw (stance, strength, jump, movement and
  // the direction glyph), read from the throw contract (throwfacts.js parseThrow). Shared by the
  // utility throw log's rows (UtilLogRow) and the utility library's popup header, so both name a
  // throw's state the same way. Renders the chips only: the caller owns the wrapping cell.
  import * as S from '../strings/index.js';
  import { throwChips, dirGlyph } from '../throwfacts.js';

  let { t = null } = $props();

  const chips = $derived(throwChips(t));

  const CHIP_TEXT = {
    left: S.utility.chipLeft,
    middle: S.utility.chipMiddle,
    right: S.utility.chipRight,
    standing: S.utility.chipStanding,
    crouching: S.utility.chipCrouching,
    jumping: S.utility.chipJumping,
    still: S.utility.chipStill,
    walking: S.utility.chipWalking,
    running: S.utility.chipRunning,
  };
  const DIR_TEXT = {
    f: S.utility.dirForward,
    fl: S.utility.dirForwardLeft,
    l: S.utility.dirLeft,
    bl: S.utility.dirBackLeft,
    b: S.utility.dirBack,
    br: S.utility.dirBackRight,
    r: S.utility.dirRight,
    fr: S.utility.dirForwardRight,
  };
</script>

{#each chips as c (c.aspect)}
  {#if c.aspect === 'direction' && dirGlyph(c.value)}
    {const g = $derived(dirGlyph(c.value))}
    <span class="chip util-dir" title={DIR_TEXT[c.value]} aria-label={DIR_TEXT[c.value]}>
      <span class="codicon codicon-{g.icon}" style:transform={g.transform} aria-hidden="true"></span>
    </span>
  {:else if c.aspect !== 'direction'}
    <span class="chip util-throw-chip">{CHIP_TEXT[c.value]}</span>
  {/if}
{/each}

<style>
  .util-dir .codicon {
    display: inline-block;
    font-size: 0.9em;
  }
</style>
